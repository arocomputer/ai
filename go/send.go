package ai

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

var defaultLimits = Limits{Request: 8 << 20, Response: 16 << 20, Event: 2 << 20, Error: 64 << 10}

func (l Limits) resolved() (Limits, error) {
	for _, pair := range [][2]*int{{&l.Request, &defaultLimits.Request}, {&l.Response, &defaultLimits.Response},
		{&l.Event, &defaultLimits.Event}, {&l.Error, &defaultLimits.Error}} {
		if *pair[0] < 0 {
			return l, errors.New("ai: byte limits must be positive")
		}
		if *pair[0] == 0 {
			*pair[0] = *pair[1]
		}
	}
	return l, nil
}

// clock cancels a request when a first-byte or idle deadline passes, with an
// Error as the cancellation cause. A nil clock does nothing.
type clock struct {
	cancel context.CancelCauseFunc
	timer  *time.Timer
}

func (c *clock) start(d time.Duration, phase string) {
	if c == nil {
		return
	}
	c.clear()
	if d > 0 {
		c.timer = time.AfterFunc(d, func() {
			c.cancel(&Error{Message: "provider " + strings.ReplaceAll(phase, "_", " ") + " timeout", Code: phase + "_timeout"})
		})
	}
}

func (c *clock) clear() {
	if c != nil && c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// cause returns why ctx ended: this package's timeout Error, or ctx.Err().
func cause(ctx context.Context) error {
	if ctx.Err() == nil {
		return nil
	}
	var timeout *Error
	if errors.As(context.Cause(ctx), &timeout) {
		return timeout
	}
	return ctx.Err()
}

// supply asks for a credential and stops waiting when ctx ends, even if the
// supplier ignores cancellation.
func supply(ctx context.Context, key func(context.Context, bool) (string, error), renew bool) (string, error) {
	type answer struct {
		key string
		err error
	}
	done := make(chan answer, 1)
	go func() {
		k, err := key(ctx, renew)
		done <- answer{k, err}
	}()
	select {
	case a := <-done:
		return a.key, a.err
	case <-ctx.Done():
		return "", cause(ctx)
	}
}

// counted enforces byte limits and the idle deadline on a response body.
type counted struct {
	ctx      context.Context
	body     io.Reader
	limits   Limits
	stats    *Diagnostics
	clock    *clock
	idle     time.Duration
	failed   bool // An error response, bounded by limits.Error.
	received int
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.body.Read(p)
	if stopped := cause(c.ctx); stopped != nil {
		return 0, stopped
	}
	if n > 0 {
		c.clock.start(c.idle, "idle")
		c.received += n
		c.stats.ResponseBytes += int64(n)
		if c.stats.ResponseBytes > int64(c.limits.Response) {
			return 0, exceeded("response")
		}
		if c.failed && c.received > c.limits.Error {
			return 0, exceeded("error")
		}
	}
	if err != nil && err != io.EOF {
		return 0, &Error{Message: "the response stream was interrupted", Code: "stream_interrupted"}
	}
	return n, err
}

// send performs one bounded HTTP exchange, including at most one renewal
// after a 401. It replays nothing else.
func send(ctx context.Context, endpoint Endpoint, path string, auth func(key string) map[string]string,
	req Request, body any, decode func(*events, func(string)) (Response, error)) (reply Response, err error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	checkTools, err := toolPolicy(req)
	if err != nil {
		return Response{}, err
	}
	if endpoint.FirstByteTimeout < 0 || endpoint.IdleTimeout < 0 {
		return Response{}, errors.New("ai: timeouts must be positive")
	}
	if req.MaxOutput < 0 {
		return Response{}, errors.New("ai: max output must be positive")
	}
	limits, err := endpoint.Limits.resolved()
	if err != nil {
		return Response{}, err
	}
	target := strings.TrimRight(endpoint.BaseURL, "/") + path
	parsed, err := trustedURL(target, endpoint.Key == "" && endpoint.KeyFunc == nil)
	if err != nil {
		return Response{}, err
	}
	var timer *clock
	if endpoint.FirstByteTimeout > 0 || endpoint.IdleTimeout > 0 {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		timer = &clock{cancel: cancel}
		defer timer.clear()
	}
	client := http.Client{}
	if endpoint.HTTPClient != nil {
		client = *endpoint.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	start := time.Now()
	var stats Diagnostics
	outputTokens := int64(-1)
	defer func() {
		timer.clear()
		stats.Elapsed = time.Since(start)
		if outputTokens >= 0 && stats.Elapsed > 0 {
			stats.TokensPerSecond = float64(outputTokens) / stats.Elapsed.Seconds()
		}
		if req.OnDiagnostics != nil {
			req.OnDiagnostics(stats)
		}
	}()
	onText := func(delta string) {
		if delta == "" || ctx.Err() != nil {
			return
		}
		if stats.FirstText == 0 {
			stats.FirstText = max(time.Since(start), 1)
		}
		if req.OnText != nil {
			req.OnText(delta)
		}
	}
	payload, err := encode(body)
	if err != nil {
		return Response{}, err
	}
	if len(payload) > limits.Request {
		return Response{}, exceeded("request")
	}
	for attempt := 0; ; attempt++ {
		if err := cause(ctx); err != nil {
			return Response{}, err
		}
		key := endpoint.Key
		if endpoint.KeyFunc != nil {
			if key, err = supply(ctx, endpoint.KeyFunc, attempt > 0); err != nil {
				return Response{}, err
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
		if err != nil {
			return Response{}, err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "text/event-stream")
		request.Header.Set("User-Agent", first(endpoint.UserAgent, "arocomputer-ai"))
		if key != "" {
			for name, value := range auth(key) {
				request.Header.Set(name, value)
			}
		}
		if req.Session != "" {
			request.Header.Set("X-Opencode-Session", req.Session)
		}
		timer.start(endpoint.FirstByteTimeout, "first_byte")
		stats.Requests++
		stats.RequestBytes += int64(len(payload))
		res, err := client.Do(request)
		if err != nil {
			if stopped := cause(ctx); stopped != nil {
				return Response{}, stopped
			}
			return Response{}, &Error{Message: "cannot reach " + parsed.Host + ": " + err.Error()}
		}
		stats.RequestID = first(res.Header.Get("X-Request-Id"), res.Header.Get("Request-Id"))
		ok := res.StatusCode >= 200 && res.StatusCode <= 299
		stream := &counted{ctx: ctx, body: res.Body, limits: limits, stats: &stats, clock: timer, idle: endpoint.IdleTimeout, failed: !ok}
		if !ok {
			text, err := io.ReadAll(stream)
			res.Body.Close()
			if err != nil {
				return Response{}, err
			}
			timer.clear()
			if res.StatusCode == http.StatusUnauthorized && attempt == 0 && endpoint.KeyFunc != nil {
				continue
			}
			return Response{}, decodeError(res.StatusCode, text, retryAfter(res.Header.Get("Retry-After")))
		}
		reply, err := decode(&events{ctx: ctx, body: stream, limit: limits.Event}, onText)
		res.Body.Close()
		if stopped := cause(ctx); stopped != nil {
			return Response{}, stopped
		}
		if err != nil {
			return Response{}, err
		}
		if checkTools != nil {
			if err := checkTools(reply); err != nil {
				return Response{}, err
			}
		}
		if reply.UsageKnown {
			outputTokens = reply.Usage.Output
		}
		stats.Outcome = reply.Outcome
		reply.RequestID = stats.RequestID
		return reply, nil
	}
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var (
	digits   = regexp.MustCompile(`^\d+$`)
	httpDate = regexp.MustCompile(`(?i)^[a-z]+,? .*\d\d:\d\d:\d\d`)
)

// retryAfter reads delta seconds or an HTTP date. Anything else is ignored,
// so a malformed number can't be misread as a date.
func retryAfter(value string) *time.Duration {
	var wait time.Duration
	switch {
	case digits.MatchString(value):
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil || seconds > int64(time.Duration(1<<63-1)/time.Second) {
			seconds = int64(time.Duration(1<<63-1) / time.Second)
		}
		wait = time.Duration(seconds) * time.Second
	case httpDate.MatchString(value):
		when, err := http.ParseTime(value)
		if err != nil {
			return nil
		}
		wait = max(0, time.Until(when))
	default:
		return nil
	}
	return &wait
}

// decodeError reads the common provider error shapes without failing on any body.
func decodeError(status int, body []byte, wait *time.Duration) *Error {
	e := &Error{Message: "HTTP " + strconv.Itoa(status), Status: status, RetryAfter: wait}
	content := strings.ToValidUTF8(string(body), "\uFFFD")
	if v, ok := parseValue([]byte(content)); ok && v != nil {
		detail := v
		if nested, ok := at(v, "error").(obj); ok {
			detail = nested
		}
		if message, ok := at(detail, "message").(string); ok && message != "" {
			e.Message = message
		} else if message, ok := at(v, "error").(string); ok {
			e.Message = message
		} else if message, ok := at(v, "detail").(string); ok && message != "" {
			e.Message = message
		}
		if code := firstValue(at(detail, "code"), at(detail, "type")); code != undef {
			e.Code = text(code)
		}
		return e
	}
	if trimmed := trim(content); trimmed != "" {
		units := utf16.Encode([]rune(trimmed))
		if len(units) > 300 {
			units = units[:300]
		}
		e.Message += ": " + string(utf16.Decode(units))
	}
	return e
}
