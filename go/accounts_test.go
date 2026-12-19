package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestOpenCodeGoUsageReportsThreeWindowsOrFails(t *testing.T) {
	body := `{"usage":{"rolling":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"},"weekly":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"},"monthly":{"status":"rate-limited","percent":100,"resetsAt":"2027-02-01T12:00:00Z"}}}`
	serve := func(body string) *http.Client {
		return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://opencode.ai/inference/go/v1/usage" || r.Header.Get("Authorization") != "Bearer test" {
				t.Error(r.URL, r.Header)
			}
			return reply(200, body, nil), nil
		})}
	}
	usage, err := OpenCodeGoUsage(t.Context(), GoAccount{APIKey: "test", HTTPClient: serve(body)})
	if err != nil || usage.Rolling != (GoMeter{"ok", 5, "2027-02-01T12:00:00Z"}) || usage.Monthly.Status != "rate-limited" || usage.Monthly.Percent != 100 {
		t.Fatal(usage, err)
	}
	for _, bad := range []string{
		`{"usage":{"rolling":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"}}}`,
		strings.Replace(body, `"percent":5`, `"percent":5.5`, 1),
		strings.Replace(body, `"percent":100`, `"percent":101`, 1),
		strings.Replace(body, `"status":"ok"`, `"status":"fine"`, 1),
		strings.Replace(body, `"2027-02-01T12:00:00Z"`, `"soon"`, 1),
		`[]`,
	} {
		if _, err := OpenCodeGoUsage(t.Context(), GoAccount{APIKey: "test", HTTPClient: serve(bad)}); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestOpenCodeGoUsageRenewsOnceAndChecksTheKeyFirst(t *testing.T) {
	var seen []string
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.Header.Get("Authorization"))
		return reply(401, "private", nil), nil
	})}
	_, err := OpenCodeGoUsage(t.Context(), GoAccount{HTTPClient: client, KeyFunc: func(_ context.Context, renew bool) (string, error) {
		if renew {
			return "changed", nil
		}
		return "original", nil
	}})
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 401 || strings.Join(seen, ",") != "Bearer original,Bearer changed" {
		t.Fatal(seen, err)
	}
	for _, account := range []GoAccount{{APIKey: " "}, {APIKey: "two words"}, {KeyFunc: func(context.Context, bool) (string, error) { return "", nil }}} {
		account.HTTPClient = client
		if _, err := OpenCodeGoUsage(t.Context(), account); err == nil || len(seen) != 2 {
			t.Fatal("a malformed key reached the network", seen, err)
		}
	}
}

func TestOpenRouterTiesTheCallbackVerifierAndOneExchangeToAnAttempt(t *testing.T) {
	calls := 0
	var signIn *OpenRouterSignIn
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		link, _ := url.Parse(signIn.URL)
		if r.Method != http.MethodPost || r.URL.String() != "https://openrouter.ai/api/v1/auth/keys" || body["code"] != "demo" ||
			body["code_challenge_method"] != "S256" || challenge(body["code_verifier"]) != link.Query().Get("code_challenge") ||
			strings.Contains(signIn.URL, body["code_verifier"]) {
			t.Error(r.Method, r.URL, body)
		}
		return reply(200, `{"key":"issued"}`, nil), nil
	})}
	signIn, err := BeginOpenRouter(OpenRouterOptions{CallbackURL: "http://localhost:5678/login", Label: "Reader", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	link, _ := url.Parse(signIn.URL)
	if link.Query().Get("callback_url") != "http://localhost:5678/login" || link.Query().Get("key_label") != "Reader" {
		t.Fatal(signIn.URL)
	}
	address := "http://localhost:5678/login?code=demo&state=" + link.Query().Get("state")
	for _, bad := range []string{address + "x", address + "&code=other", strings.Replace(address, "/login", "/wrong", 1), address + "&error=denied", address + "#x", strings.Replace(address, "localhost", "me@localhost", 1), "demo"} {
		if _, err := signIn.Finish(t.Context(), bad); err == nil || !strings.Contains(err.Error(), "callback") {
			t.Error("accepted", bad, err)
		}
	}
	if calls != 0 {
		t.Fatal("a rejected callback reached the network")
	}
	if key, err := signIn.Finish(t.Context(), " "+address+"\n"); err != nil || key != "issued" {
		t.Fatal(key, err)
	}
	if _, err := signIn.Finish(t.Context(), address); err == nil || !strings.Contains(err.Error(), "already used") || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestOpenRouterPastedCodesAndCallbackRules(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(403, "sensitive", nil), nil })}
	signIn, err := BeginOpenRouter(OpenRouterOptions{HTTPClient: client})
	link, _ := url.Parse(signIn.URL)
	if err != nil || link.Query().Has("callback_url") || link.Query().Has("state") {
		t.Fatal(signIn.URL, err)
	}
	if _, err := signIn.Finish(t.Context(), "two words"); err == nil || !strings.Contains(err.Error(), "authorization code") {
		t.Fatal(err)
	}
	if _, err := signIn.Finish(t.Context(), "code"); err == nil || err.Error() != "Document request failed with HTTP 403" {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://example.invalid/login", "https://example.invalid/login?x=1", "https://example.invalid/#x", "https://me@example.invalid/", "ftp://localhost/", "login"} {
		if _, err := BeginOpenRouter(OpenRouterOptions{CallbackURL: bad}); err == nil {
			t.Error("accepted callback", bad)
		}
	}
}
