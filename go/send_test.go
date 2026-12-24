package ai

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"aro.computer/ai/internal/fixture"
)

const completed = `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n"

var hello = Turn{Messages: []Message{{Role: "user", Text: "Hello"}}}

func connect(t *testing.T, options Options, transport fixture.RoundTrip) *Client {
	t.Helper()
	options.Protocol = ProtocolResponses
	if options.BaseURL == "" {
		options.BaseURL = "https://example.invalid/v1"
	}
	if transport != nil {
		options.HTTPClient = &http.Client{Transport: transport}
	}
	client, err := Connect("custom/fixture", options)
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

func TestRejectedKeyIsRenewedOnce(t *testing.T) {
	var keys, renewals []string
	client := connect(t, Options{KeyFunc: func(_ context.Context, renew bool) (string, error) {
		if renew {
			renewals = append(renewals, "renewed")
			return "new", nil
		}
		return "old", nil
	}}, func(r *http.Request) (*http.Response, error) {
		keys = append(keys, r.Header.Get("Authorization"))
		if len(keys) == 1 {
			return fixture.Reply(401, "", nil), nil
		}
		return fixture.Reply(200, completed, map[string]string{"x-request-id": "req-2"}), nil
	})
	var stats Stats
	turn := hello
	turn.OnStats = func(d Stats) { stats = d }
	got, err := client.Generate(t.Context(), turn)
	if err != nil || strings.Join(keys, ",") != "Bearer old,Bearer new" || len(renewals) != 1 {
		t.Fatal(keys, renewals, err)
	}
	// Explicit zero usage is known, and the diagnostics cover both requests.
	if got.Usage == nil || got.RequestID != "req-2" || stats.Requests != 2 || stats.RequestID != "req-2" ||
		stats.Outcome != OutcomeText || stats.Sent == 0 || stats.Received != int64(len(completed)) {
		t.Fatalf("%+v %+v", got, stats)
	}
}

func TestSecondRejectionAndFailedRenewalStop(t *testing.T) {
	requests := 0
	transport := func(*http.Request) (*http.Response, error) { requests++; return fixture.Reply(401, "", nil), nil }
	client := connect(t, Options{KeyFunc: func(context.Context, bool) (string, error) { return "k", nil }}, transport)
	var failure *Error
	if _, err := client.Generate(t.Context(), hello); !errors.As(err, &failure) || failure.Status != 401 || requests != 2 {
		t.Fatal(requests, err)
	}
	requests = 0
	refused := errors.New("sign in again")
	client = connect(t, Options{KeyFunc: func(_ context.Context, renew bool) (string, error) {
		if renew {
			return "", refused
		}
		return "k", nil
	}}, transport)
	if _, err := client.Generate(t.Context(), hello); !errors.Is(err, refused) || requests != 1 {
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
			client := connect(t, Options{Limits: c.limits, Retries: 2}, func(*http.Request) (*http.Response, error) {
				requests++
				return fixture.Reply(c.status, c.body, nil), nil
			})
			if _, err := client.Generate(t.Context(), hello); code(err) != name+"_limit" || requests != 1 {
				t.Fatal(requests, err)
			}
		})
	}
	// CRLF bytes count toward the event limit, and a request over budget never asks for a key.
	client := connect(t, Options{Limits: Limits{Event: 8}}, func(*http.Request) (*http.Response, error) {
		return fixture.Reply(200, ": 12345\r\n\r\n"+completed, nil), nil
	})
	if _, err := client.Generate(t.Context(), hello); code(err) != "event_limit" {
		t.Fatal(err)
	}
	client = connect(t, Options{Limits: Limits{Request: 16}, KeyFunc: func(context.Context, bool) (string, error) {
		t.Error("key lookup")
		return "", nil
	}}, nil)
	if _, err := client.Generate(t.Context(), hello); code(err) != "request_limit" {
		t.Fatal(err)
	}
}

func TestDeadlines(t *testing.T) {
	pending := func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	client := connect(t, Options{Timeout: Timeout{FirstByte: 20 * time.Millisecond}}, pending)
	if _, err := client.Generate(t.Context(), hello); code(err) != "first_byte_timeout" {
		t.Fatal(err)
	}
	// Headers alone don't satisfy the first-byte deadline. Data starts the idle one.
	client = connect(t, Options{Timeout: Timeout{FirstByte: 20 * time.Millisecond}}, func(r *http.Request) (*http.Response, error) {
		return fixture.Stalled(r, ""), nil
	})
	if _, err := client.Generate(t.Context(), hello); code(err) != "first_byte_timeout" {
		t.Fatal(err)
	}
	client = connect(t, Options{Timeout: Timeout{FirstByte: time.Minute, Idle: 20 * time.Millisecond}}, func(r *http.Request) (*http.Response, error) {
		return fixture.Stalled(r, ": ping\n\n"), nil
	})
	if _, err := client.Generate(t.Context(), hello); code(err) != "idle_timeout" {
		t.Fatal(err)
	}
	client = connect(t, Options{Timeout: Timeout{Total: 20 * time.Millisecond}, Retries: 3}, pending)
	if _, err := client.Generate(t.Context(), hello); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestCancellationStopsAPendingReadAndKeyLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	client := connect(t, Options{}, func(r *http.Request) (*http.Response, error) {
		return fixture.Stalled(r, `data: {"type":"response.output_text.delta","delta":"Hi"}`+"\n\n"), nil
	})
	if _, err := client.run(ctx, hello, func(string) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	client = connect(t, Options{KeyFunc: func(context.Context, bool) (string, error) {
		cancel()
		select {} // A supplier that ignores cancellation.
	}}, func(*http.Request) (*http.Response, error) {
		t.Error("request sent")
		return nil, errors.New("unreachable")
	})
	if _, err := client.Generate(ctx, hello); !errors.Is(err, context.Canceled) {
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
	client := connect(t, Options{BaseURL: server.URL, Key: "k"}, nil)
	var failure *Error
	if _, err := client.Generate(t.Context(), hello); !errors.As(err, &failure) || failure.Status != 307 || hits.Load() != 1 {
		t.Fatal(hits.Load(), err)
	}
}

func TestRetriesNeverReplayDeliveredText(t *testing.T) {
	requests := 0
	client := connect(t, Options{Retries: 3}, func(*http.Request) (*http.Response, error) {
		requests++
		return fixture.Reply(200, `data: {"type":"response.output_text.delta","delta":"Hi"}`+"\n\n", nil), nil
	})
	var text strings.Builder
	if _, err := client.run(t.Context(), hello, func(delta string) { text.WriteString(delta) }); code(err) != "stream_interrupted" || requests != 1 || text.String() != "Hi" {
		t.Fatal(requests, text.String(), err)
	}
}

func TestRetryWaitsAreBounded(t *testing.T) {
	requests := 0
	var waits []RetryEvent
	client := connect(t, Options{Retries: 2}, func(*http.Request) (*http.Response, error) {
		requests++
		if requests < 3 {
			return fixture.Reply(503, "", map[string]string{"retry-after": "0"}), nil
		}
		return fixture.Reply(200, completed, nil), nil
	})
	turn := hello
	turn.OnRetry = func(e RetryEvent) { waits = append(waits, e) }
	if _, err := client.Generate(t.Context(), turn); err != nil || requests != 3 || len(waits) != 2 || waits[1].Attempt != 2 || waits[0].Status != 503 {
		t.Fatal(requests, waits, err)
	}
	// A zero Retry-After still ends at the attempt limit.
	requests = -100
	if _, err := client.Generate(t.Context(), hello); err == nil || requests != -97 {
		t.Fatal(requests, err)
	}
	// A wait longer than the budget fails at once instead of sleeping.
	slow, err := Retry(Responses(Endpoint{BaseURL: "https://example.invalid/v1", HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(*http.Request) (*http.Response, error) {
		return fixture.Reply(429, "", map[string]string{"retry-after": "3600"}), nil
	})}}, ResponsesOptions{}), RetryPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err = slow.Generate(t.Context(), Request{Model: "fixture", Turn: hello}); err == nil || time.Since(start) > 5*time.Second {
		t.Fatal(err)
	}
}

// brokenBody returns its data and a failure from the same Read, as io.Reader allows.
type brokenBody struct{ data string }

func (b *brokenBody) Read(p []byte) (int, error) {
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, io.ErrUnexpectedEOF
}

func (b *brokenBody) Close() error { return nil }

func TestDataReadWithAFailureIsKept(t *testing.T) {
	requests := 0
	body := `data: {"type":"response.output_text.delta","delta":"Hi"}` + "\n\n"
	client := connect(t, Options{Retries: 2}, func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Body: &brokenBody{body}}, nil
	})
	var text strings.Builder
	_, err := client.run(t.Context(), hello, func(delta string) { text.WriteString(delta) })
	if code(err) != "stream_interrupted" || text.String() != "Hi" || requests != 1 {
		t.Fatal(requests, text.String(), err)
	}
	body = completed
	if _, err := client.Generate(t.Context(), hello); err != nil {
		t.Fatal("a completed turn was lost:", err)
	}
}

func TestFetchKeepsTheKeyOnItsHost(t *testing.T) {
	endpoint := Endpoint{BaseURL: "https://api.example", Key: "k", HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		t.Error("sent to", r.URL.Host)
		return nil, errors.New("unreachable")
	})}}
	if _, err := endpoint.Fetch(t.Context(), ".attacker.example/models", nil); err == nil {
		t.Fatal("accepted a path without a slash")
	}
}

func TestAPIRootMustNameAHost(t *testing.T) {
	endpoint := Endpoint{BaseURL: "https://", KeyFunc: func(context.Context, bool) (string, error) {
		t.Error("key lookup")
		return "k", nil
	}}
	if _, err := endpoint.Fetch(t.Context(), "//elsewhere.invalid/models", nil); err == nil {
		t.Fatal("the path supplied the host")
	}
}

func TestHostedProviderNeedsASuppliedKey(t *testing.T) {
	client, err := Connect("openai/m", Options{
		KeyFunc: func(context.Context, bool) (string, error) { return " ", nil },
		HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(*http.Request) (*http.Response, error) {
			t.Error("request sent")
			return nil, errors.New("unreachable")
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Generate(t.Context(), hello); err == nil || !strings.Contains(err.Error(), "set Key or KeyFunc") {
		t.Fatal(err)
	}
}

func TestCutOffErrorBodyKeepsItsStatusAndWait(t *testing.T) {
	client := connect(t, Options{}, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"120"}}, Body: &brokenBody{`{"error":`}}, nil
	})
	var failure *Error
	if _, err := client.Generate(t.Context(), hello); !errors.As(err, &failure) || failure.Status != 429 ||
		failure.Wait == nil || *failure.Wait != 2*time.Minute {
		t.Fatalf("got %+v", failure)
	}
}

func TestLoopbackHostsMustBeSpelledAsTheProxyBypassExpects(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "127.8.9.10", "[::1]"} {
		if _, err := trustedURL("http://"+host+":8080", "/v1", false); err != nil {
			t.Error(host, err)
		}
	}
	for _, host := range []string{"LOCALHOST", "127.000.000.001", "127.1", "localhost.example.invalid", "128.0.0.1"} {
		if _, err := trustedURL("http://"+host+":8080", "/v1", false); err == nil {
			t.Error("a key could reach", host, "over plain HTTP")
		}
	}
}

func TestAFarRetryAfterCannotOutlastTheRetryBudget(t *testing.T) {
	requests := 0
	provider, err := Retry(providerFunc(func(context.Context, Request) (Reply, error) {
		requests++
		wait := time.Duration(1<<63 - 1)
		return Reply{}, &Error{Message: "busy", Status: 429, Wait: &wait}
	}), RetryPolicy{Attempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err = provider.Generate(ctx, Request{}); code(err) != "" || requests != 1 || ctx.Err() != nil {
		t.Fatal("waited on a delay beyond the budget", requests, err)
	}
}

type providerFunc func(context.Context, Request) (Reply, error)

func (f providerFunc) Generate(ctx context.Context, req Request) (Reply, error) {
	return f(ctx, req)
}

func TestALongEventReadByteByByteIsCheckedOnce(t *testing.T) {
	text := strings.Repeat("é", 400_000)
	body := `data: {"choices":[{"delta":{"content":"` + text + `"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(iotest.OneByteReader(strings.NewReader(body)))}, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	got, err := client.Generate(ctx, Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err != nil || got.Text != text {
		t.Fatal(len(got.Text), err)
	}
	cut := bytes.Replace([]byte(body), []byte("é"), []byte{0xc3, 0x28}, 1)
	client = scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(iotest.OneByteReader(bytes.NewReader(cut)))}, nil
	})
	if _, err = client.Generate(ctx, Turn{Messages: []Message{{Role: "user", Text: "hi"}}}); err == nil {
		t.Fatal("accepted malformed UTF-8")
	}
}

func TestAByteOrderMarkDoesNotHideAnErrorCode(t *testing.T) {
	failure := decodeError(429, []byte("\uFEFF"+`{"error":{"code":"insufficient_quota","message":"Quota exhausted"}}`), nil)
	if failure.Code != "insufficient_quota" || transient(failure) {
		t.Fatalf("%+v", failure)
	}
}

func TestATransportErrorIsNotCopiedIntoTheMessage(t *testing.T) {
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return nil, errors.New("proxy said sk-private") })
	_, err := client.Generate(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
}
