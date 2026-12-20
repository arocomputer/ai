package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Fetch reads one JSON document at path, such as "/models", under the
// endpoint's BaseURL. A nil body
// sends GET, and any other body is posted as JSON. It applies the endpoint's
// key, response limit and timeouts, asks a KeyFunc to renew once on HTTP 401,
// and refuses redirects. Without a deadline it stops after 30 seconds. Errors
// never quote the response.
func (e Endpoint) Fetch(ctx context.Context, path string, body []byte) ([]byte, error) {
	// Without the slash, path could extend the host name and send the key elsewhere.
	if !strings.HasPrefix(path, "/") {
		return nil, errors.New("ai: path must start with a slash")
	}
	target, err := trustedURL(strings.TrimRight(e.BaseURL, "/")+path, e.Key == "" && e.KeyFunc == nil)
	if err != nil {
		return nil, err
	}
	if err := e.Timeout.check(); err != nil {
		return nil, err
	}
	limits, err := e.Limits.resolved()
	if err != nil {
		return nil, err
	}
	if _, bounded := ctx.Deadline(); !bounded && e.Timeout.Total == 0 {
		e.Timeout.Total = 30 * time.Second
	}
	ctx, stop := e.Timeout.bound(ctx)
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := &clock{cancel: cancel}
	defer timer.clear()
	client := http.Client{}
	if e.HTTPClient != nil {
		client = *e.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	for attempt := 0; ; attempt++ {
		if err := cause(ctx); err != nil {
			return nil, err
		}
		key := e.Key
		if e.KeyFunc != nil {
			if key, err = supply(ctx, e.KeyFunc, attempt > 0); err != nil {
				return nil, err
			}
		}
		request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", first(e.App, "arocomputer-ai"))
		if body != nil {
			request.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			request.Header.Set("Authorization", "Bearer "+key)
		}
		timer.start(e.Timeout.FirstByte, "first_byte")
		res, err := client.Do(request)
		if err != nil {
			if stopped := cause(ctx); stopped != nil {
				return nil, stopped
			}
			return nil, &Error{Message: "cannot reach " + target.Host, Detail: err.Error()}
		}
		if res.StatusCode < 200 || res.StatusCode > 299 {
			res.Body.Close()
			timer.clear()
			if res.StatusCode == http.StatusUnauthorized && attempt == 0 && e.KeyFunc != nil {
				continue
			}
			return nil, &Error{Message: "Document request failed with HTTP " + strconv.Itoa(res.StatusCode), Status: res.StatusCode}
		}
		var stats Stats
		data, err := io.ReadAll(&counted{ctx: ctx, body: res.Body, limits: limits, stats: &stats, clock: timer, idle: e.Timeout.Idle})
		res.Body.Close()
		if err != nil {
			var failure *Error
			if errors.As(err, &failure) && failure.Code == "response_limit" {
				failure.Message = "Document byte limit exceeded"
			}
			return nil, err
		}
		data = bytes.TrimPrefix(data, []byte("\uFEFF"))
		if !utf8.Valid(data) || !json.Valid(data) {
			return nil, &Error{Message: "Invalid document JSON", Status: res.StatusCode, Code: "invalid_json"}
		}
		return data, nil
	}
}
