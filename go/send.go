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

	"aro.computer/ai/internal/js"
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
	stats    *Stats
	clock    *clock
	idle     time.Duration
	failed   bool
	received int
	err      error // An interruption to report once the bytes before it are read.
}

func (c *counted) Read(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.body.Read(p)
	if stopped := cause(c.ctx); stopped != nil {
		return 0, stopped
	}
	if n > 0 {
		c.clock.start(c.idle, "idle")
		c.received += n
		c.stats.Received += int64(n)
		if c.stats.Received > int64(c.limits.Response) {
			return 0, exceeded("response")
		}
		if c.failed && c.received > c.limits.Error {
			return 0, exceeded("error")
		}
	}
	if err != nil && err != io.EOF {
		c.err = &Error{Message: "the response stream was interrupted", Code: "stream_interrupted"}
		if n == 0 {
			return 0, c.err
		}
		return n, nil
	}
	return n, err
}

// send performs one bounded HTTP exchange, including at most one renewal
// after a 401. It replays nothing else.
func send(ctx context.Context, endpoint Endpoint, path string, auth func(key string) map[string]string,
	req Request, body any, decode func(*events, func(string)) (Reply, error)) (reply Reply, err error) {
	if err := ctx.Err(); err != nil {
		return Reply{}, err
	}
	checkTools, err := toolPolicy(req)
	if err != nil {
		return Reply{}, err
	}
	if err := endpoint.Timeout.check(); err != nil {
		return Reply{}, err
	}
	if req.MaxTokens < 0 {
		return Reply{}, errors.New("ai: MaxTokens must not be negative")
	}
	limits, err := endpoint.Limits.resolved()
	if err != nil {
		return Reply{}, err
	}
	target, err := trustedURL(endpoint.BaseURL, path, endpoint.Key == "" && endpoint.KeyFunc == nil)
	if err != nil {
		return Reply{}, err
	}
	ctx, stop := endpoint.Timeout.bound(ctx)
	defer stop()
	var timer *clock
	if endpoint.Timeout.FirstByte > 0 || endpoint.Timeout.Idle > 0 {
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
	var stats Stats
	outputTokens := int64(-1)
	defer func() {
		timer.clear()
		stats.Elapsed = time.Since(start)
		if outputTokens >= 0 && stats.Elapsed > 0 {
			stats.Speed = float64(outputTokens) / stats.Elapsed.Seconds()
		}
		if req.OnStats != nil {
			req.OnStats(stats)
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
	payload, err := js.Encode(body)
	if err != nil {
		return Reply{}, err
	}
	if len(payload) > limits.Request {
		return Reply{}, exceeded("request")
	}
	for attempt := 0; ; attempt++ {
		if err := cause(ctx); err != nil {
			return Reply{}, err
		}
		key := endpoint.Key
		if endpoint.KeyFunc != nil {
			if key, err = supply(ctx, endpoint.KeyFunc, attempt > 0); err != nil {
				return Reply{}, err
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(payload))
		if err != nil {
			return Reply{}, err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "text/event-stream")
		request.Header.Set("User-Agent", first(endpoint.App, "arocomputer-ai"))
		if key != "" {
			for name, value := range auth(key) {
				request.Header.Set(name, value)
			}
		}
		if req.Session != "" {
			request.Header.Set("X-Opencode-Session", req.Session)
		}
		timer.start(endpoint.Timeout.FirstByte, "first_byte")
		stats.Requests++
		stats.Sent += int64(len(payload))
		res, err := client.Do(request)
		if err != nil {
			if stopped := cause(ctx); stopped != nil {
				return Reply{}, stopped
			}
			return Reply{}, &Error{Message: "cannot reach " + target.Host, Detail: err.Error()}
		}
		stats.RequestID = first(res.Header.Get("X-Request-Id"), res.Header.Get("Request-Id"))
		ok := res.StatusCode >= 200 && res.StatusCode <= 299
		stream := &counted{ctx: ctx, body: res.Body, limits: limits, stats: &stats, clock: timer, idle: endpoint.Timeout.Idle, failed: !ok}
		if !ok {
			text, err := io.ReadAll(stream)
			res.Body.Close()
			// The status and Retry-After still count when the explanation is cut off.
			var cut *Error
			if err != nil && !(errors.As(err, &cut) && cut.Code == "stream_interrupted") {
				return Reply{}, err
			}
			timer.clear()
			if res.StatusCode == http.StatusUnauthorized && attempt == 0 && endpoint.KeyFunc != nil {
				continue
			}
			return Reply{}, decodeError(res.StatusCode, text, retryAfter(res.Header.Get("Retry-After")))
		}
		buf := buffers.Get().(*[32 << 10]byte)
		reply, err := decode(&events{ctx: ctx, body: stream, limit: limits.Event, buf: buf}, onText)
		buffers.Put(buf)
		res.Body.Close()
		if stopped := cause(ctx); stopped != nil {
			return Reply{}, stopped
		}
		if err != nil {
			return Reply{}, err
		}
		if checkTools != nil {
			if err := checkTools(reply); err != nil {
				return Reply{}, err
			}
		}
		if reply.Usage != nil {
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
	var id, explanation string
	content := strings.TrimPrefix(strings.ToValidUTF8(string(body), "\uFFFD"), "\uFEFF")
	if v, ok := js.Parse([]byte(content)); ok && v != nil {
		detail := v
		if nested, ok := js.At(v, "error").(js.Object); ok {
			detail = nested
		}
		if message, ok := js.At(detail, "message").(string); ok && message != "" {
			explanation = message
		} else if message, ok := js.At(v, "error").(string); ok && message != "" {
			explanation = message
		} else if message, ok := js.At(v, "detail").(string); ok {
			explanation = message
		}
		if code := js.First(js.At(detail, "code"), js.At(detail, "type")); code != js.Undefined {
			id = js.Text(code)
		}
	} else {
		units := utf16.Encode([]rune(js.Trim(content)))
		explanation = string(utf16.Decode(units[:min(len(units), 300)]))
	}
	e := failed("HTTP "+strconv.Itoa(status), status, id, explanation)
	e.Wait = wait
	return e
}
