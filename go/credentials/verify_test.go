package credentials

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type usageTransport func(*http.Request) (*http.Response, error)

func (f usageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoAccessCheck(t *testing.T) {
	const meter = `{"status":"ok","percent":20,"resetsAt":"2027-02-01T00:00:00Z"}`
	full := fmt.Sprintf(`{"usage":{"rolling":%s,"weekly":%s,"monthly":%s}}`, meter, meter, meter)
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{200, full, ""}, {200, `{"usage":{}}`, "unexpected"},
		{200, strings.Replace(full, `"ok"`, `"rate-limited"`, 1), "rolling window"},
		{401, "private", "401"}, {403, "private", "403"}, {429, "private", "429"}, {307, "private", "307"},
	} {
		calls := 0
		err := verify(t.Context(), "opencode-go", "synthetic", usageTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.String() != "https://opencode.ai/inference/go/v1/usage" || r.Header.Get("Authorization") != "Bearer synthetic" || r.Body != nil {
				t.Fatal("unexpected usage request")
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}))
		if calls != 1 || (err == nil) != (tc.want == "") || err != nil && (!strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private")) {
			t.Errorf("status %d: %v", tc.status, err)
		}
	}
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestProtectedModels(t *testing.T) {
	for _, id := range []string{"anthropic", "google", "openai", "deepseek", "xai", "mistral", "openrouter"} {
		t.Run(id, func(t *testing.T) {
			calls := 0
			err := verify(t.Context(), id, "fixture", usageTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.RawQuery != "" || r.Body != nil {
					t.Fatal("unexpected request")
				}
				header, want, reply := "Authorization", "Bearer fixture", `{"data":[{"id":"model"}]}`
				switch id {
				case "google":
					header, want, reply = "x-goog-api-key", "fixture", `{"models":[{"name":"models/model"}]}`
				case "anthropic":
					header, want = "x-api-key", "fixture"
					if r.Header.Get("anthropic-version") == "" {
						t.Fatal("missing API version")
					}
				case "openrouter":
					reply = `{"data":{"usage":0,"limit_remaining":null}}`
				}
				if calls == 1 && id != "openrouter" {
					if strings.Contains(fmt.Sprint(r.Header), "fixture") {
						t.Fatal("authenticated control request")
					}
					return response(403, ""), nil
				}
				if r.Header.Get(header) != want {
					t.Fatal("wrong auth header")
				}
				return response(200, reply), nil
			}))
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUnverified(t *testing.T) {
	for _, tc := range []struct {
		provider, key          string
		control, status, calls int
		want                   error
	}{
		{"custom", "fixture", 0, 0, 0, ErrUnsupported},
		{"openai", "invalid key", 0, 0, 0, nil},
		{"openai", "fixture", 200, 0, 1, ErrUnsupported},
		{"openai", "fixture", 401, 401, 2, ErrRejected},
		{"openai", "fixture", 401, 200, 2, nil},
		{"openrouter", "fixture", 0, 200, 1, nil},
	} {
		calls := 0
		err := verify(context.Background(), tc.provider, tc.key, usageTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 && tc.control != 0 {
				return response(tc.control, `{"data":[{"id":"model"}]}`), nil
			}
			return response(tc.status, `{"error":"fixture"}`), nil
		}))
		if calls != tc.calls || err == nil || strings.Contains(err.Error(), "fixture") || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%+v calls %d error %v", tc, calls, err)
		}
	}
}
