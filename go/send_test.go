package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const completed = `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n"

var hello = Turn{Messages: []Message{{Role: "user", Text: "Hello"}}}

func connect(t *testing.T, settings Connection, transport roundTrip) *Client {
	t.Helper()
	settings.Provider, settings.Model, settings.Protocol = "custom", "fixture", ProtocolResponses
	if settings.BaseURL == "" {
		settings.BaseURL = "https://example.invalid/v1"
	}
	if transport != nil {
		settings.HTTPClient = &http.Client{Transport: transport}
	}
	client, err := Connect(settings)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func code(err error) string {
	var failure *Error
	if errors.As(err, &failure) {
		return failure.Code
	}
	return ""
}

// stalled is a body that delivers a prefix and then blocks until the request ends.
func stalled(r *http.Request, prefix string) *http.Response {
	reader, writer := io.Pipe()
	go func() {
		io.WriteString(writer, prefix)
		<-r.Context().Done()
		writer.CloseWithError(r.Context().Err())
	}()
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: reader}
}

func TestRejectedKeyIsRenewedOnce(t *testing.T) {
	var keys, renewals []string
	client := connect(t, Connection{KeyFunc: func(_ context.Context, renew bool) (string, error) {
		if renew {
			renewals = append(renewals, "renewed")
			return "new", nil
		}
		return "old", nil
	}}, func(r *http.Request) (*http.Response, error) {
		keys = append(keys, r.Header.Get("Authorization"))
		if len(keys) == 1 {
			return reply(401, "", nil), nil
		}
		return reply(200, completed, map[string]string{"x-request-id": "req-2"}), nil
	})
	var stats Diagnostics
	turn := hello
	turn.OnDiagnostics = func(d Diagnostics) { stats = d }
	got, err := client.Complete(t.Context(), turn)
	if err != nil || strings.Join(keys, ",") != "Bearer old,Bearer new" || len(renewals) != 1 {
		t.Fatal(keys, renewals, err)
	}
	// Explicit zero usage is known, and the diagnostics cover both requests.
	if !got.UsageKnown || got.RequestID != "req-2" || stats.Requests != 2 || stats.RequestID != "req-2" ||
		stats.Outcome != OutcomeText || stats.RequestBytes == 0 || stats.ResponseBytes != int64(len(completed)) {
		t.Fatalf("%+v %+v", got, stats)
	}
}

func TestSecondRejectionAndFailedRenewalStop(t *testing.T) {
	requests := 0
	transport := func(*http.Request) (*http.Response, error) { requests++; return reply(401, "", nil), nil }
	client := connect(t, Connection{KeyFunc: func(context.Context, bool) (string, error) { return "k", nil }}, transport)
	var failure *Error
	if _, err := client.Complete(t.Context(), hello); !errors.As(err, &failure) || failure.Status != 401 || requests != 2 {
		t.Fatal(requests, err)
	}
	requests = 0
	refused := errors.New("sign in again")
	client = connect(t, Connection{KeyFunc: func(_ context.Context, renew bool) (string, error) {
		if renew {
			return "", refused
		}
		return "k", nil
	}}, transport)
	if _, err := client.Complete(t.Context(), hello); !errors.Is(err, refused) || requests != 1 {
		t.Fatal(requests, err)
	}
}

func TestByteLimitsStopWithoutRetrying(t *testing.T) {
	for name, c := range map[string]struct {
		limits Limits
		status int
		body   string
	}{
		"event":    {Limits{Event: 64}, 200, "data: " + strings.Repeat("x", 64)},
		"response": {Limits{Response: 64}, 200, strings.Repeat(": keep-alive\n\n", 8)},
		"error":    {Limits{Error: 64}, 503, strings.Repeat("x", 65)},
	} {
		t.Run(name, func(t *testing.T) {
			requests := 0
			client := connect(t, Connection{Limits: c.limits, Retries: 2}, func(*http.Request) (*http.Response, error) {
				requests++
				return reply(c.status, c.body, nil), nil
			})
			if _, err := client.Complete(t.Context(), hello); code(err) != name+"_limit" || requests != 1 {
				t.Fatal(requests, err)
			}
		})
	}
	// CRLF bytes count toward the event limit, and a request over budget never asks for a key.
	client := connect(t, Connection{Limits: Limits{Event: 8}}, func(*http.Request) (*http.Response, error) {
		return reply(200, ": 12345\r\n\r\n"+completed, nil), nil
	})
	if _, err := client.Complete(t.Context(), hello); code(err) != "event_limit" {
		t.Fatal(err)
	}
	client = connect(t, Connection{Limits: Limits{Request: 16}, KeyFunc: func(context.Context, bool) (string, error) {
		t.Error("key lookup")
		return "", nil
	}}, nil)
	if _, err := client.Complete(t.Context(), hello); code(err) != "request_limit" {
		t.Fatal(err)
	}
}

func TestDeadlines(t *testing.T) {
	pending := func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	client := connect(t, Connection{FirstByteTimeout: 20 * time.Millisecond}, pending)
	if _, err := client.Complete(t.Context(), hello); code(err) != "first_byte_timeout" {
		t.Fatal(err)
	}
	// Headers alone don't satisfy the first-byte deadline. Data starts the idle one.
	client = connect(t, Connection{FirstByteTimeout: 20 * time.Millisecond}, func(r *http.Request) (*http.Response, error) {
		return stalled(r, ""), nil
	})
	if _, err := client.Complete(t.Context(), hello); code(err) != "first_byte_timeout" {
		t.Fatal(err)
	}
	client = connect(t, Connection{FirstByteTimeout: time.Minute, IdleTimeout: 20 * time.Millisecond}, func(r *http.Request) (*http.Response, error) {
		return stalled(r, ": ping\n\n"), nil
	})
	if _, err := client.Complete(t.Context(), hello); code(err) != "idle_timeout" {
		t.Fatal(err)
	}
	client = connect(t, Connection{Timeout: 20 * time.Millisecond, Retries: 3}, pending)
	if _, err := client.Complete(t.Context(), hello); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestCancellationStopsAPendingReadAndKeyLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	client := connect(t, Connection{}, func(r *http.Request) (*http.Response, error) {
		return stalled(r, `data: {"type":"response.output_text.delta","delta":"Hi"}`+"\n\n"), nil
	})
	turn := hello
	turn.OnText = func(string) { cancel() }
	if _, err := client.Complete(ctx, turn); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	client = connect(t, Connection{KeyFunc: func(context.Context, bool) (string, error) {
		cancel()
		select {} // A supplier that ignores cancellation.
	}}, func(*http.Request) (*http.Response, error) {
		t.Error("request sent")
		return nil, errors.New("unreachable")
	})
	if _, err := client.Complete(ctx, hello); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := connect(t, Connection{BaseURL: server.URL, APIKey: "k"}, nil)
	var failure *Error
	if _, err := client.Complete(t.Context(), hello); !errors.As(err, &failure) || failure.Status != 307 || hits.Load() != 1 {
		t.Fatal(hits.Load(), err)
	}
}

func TestRetriesNeverReplayDeliveredText(t *testing.T) {
	requests := 0
	client := connect(t, Connection{Retries: 3}, func(*http.Request) (*http.Response, error) {
		requests++
		return reply(200, `data: {"type":"response.output_text.delta","delta":"Hi"}`+"\n\n", nil), nil
	})
	var text strings.Builder
	turn := hello
	turn.OnText = func(delta string) { text.WriteString(delta) }
	if _, err := client.Complete(t.Context(), turn); code(err) != "stream_interrupted" || requests != 1 || text.String() != "Hi" {
		t.Fatal(requests, text.String(), err)
	}
}

func TestRetryWaitsAreBounded(t *testing.T) {
	requests := 0
	var waits []RetryEvent
	client := connect(t, Connection{Retries: 2}, func(*http.Request) (*http.Response, error) {
		requests++
		if requests < 3 {
			return reply(503, "", map[string]string{"retry-after": "0"}), nil
		}
		return reply(200, completed, nil), nil
	})
	turn := hello
	turn.OnRetry = func(e RetryEvent) { waits = append(waits, e) }
	if _, err := client.Complete(t.Context(), turn); err != nil || requests != 3 || len(waits) != 2 || waits[1].Attempt != 2 || waits[0].Status != 503 {
		t.Fatal(requests, waits, err)
	}
	// A zero Retry-After still ends at the attempt limit.
	requests = -100
	if _, err := client.Complete(t.Context(), hello); err == nil || requests != -97 {
		t.Fatal(requests, err)
	}
	// A wait longer than the budget fails at once instead of sleeping.
	slow, err := WithRetries(Responses(Endpoint{BaseURL: "https://example.invalid/v1", HTTPClient: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return reply(429, "", map[string]string{"retry-after": "3600"}), nil
	})}}, ResponsesOptions{}), RetryPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err = slow.Complete(t.Context(), Request{Model: "fixture", Turn: hello}); err == nil || time.Since(start) > 5*time.Second {
		t.Fatal(err)
	}
}
