package openrouter

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"aro.computer/ai/internal/fixture"
)

func TestTiesTheCallbackVerifierAndOneExchangeToAnAttempt(t *testing.T) {
	calls := 0
	var attempt *Attempt
	client := &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		link, _ := url.Parse(attempt.URL)
		if r.Method != http.MethodPost || r.URL.String() != "https://openrouter.ai/api/v1/auth/keys" || body["code"] != "demo" ||
			body["code_challenge_method"] != "S256" || challenge(body["code_verifier"]) != link.Query().Get("code_challenge") ||
			strings.Contains(attempt.URL, body["code_verifier"]) {
			t.Error(r.Method, r.URL, body)
		}
		return fixture.Reply(200, `{"key":"issued"}`, nil), nil
	})}
	attempt, err := Begin(Options{CallbackURL: "http://localhost:5678/login", Label: "Reader", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	link, _ := url.Parse(attempt.URL)
	if link.Query().Get("callback_url") != "http://localhost:5678/login" || link.Query().Get("key_label") != "Reader" {
		t.Fatal(attempt.URL)
	}
	address := "http://localhost:5678/login?code=demo&state=" + link.Query().Get("state")
	for _, bad := range []string{address + "x", address + "&code=other", strings.Replace(address, "/login", "/wrong", 1), address + "&error=denied", address + "#x", strings.Replace(address, "localhost", "me@localhost", 1), "demo"} {
		if _, err := attempt.Finish(t.Context(), bad); err == nil || !strings.Contains(err.Error(), "callback") {
			t.Error("accepted", bad, err)
		}
	}
	if calls != 0 {
		t.Fatal("a rejected callback reached the network")
	}
	if key, err := attempt.Finish(t.Context(), " "+address+"\n"); err != nil || key != "issued" {
		t.Fatal(key, err)
	}
	if _, err := attempt.Finish(t.Context(), address); err == nil || !strings.Contains(err.Error(), "already used") || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestPastedCodesAndCallbackRules(t *testing.T) {
	client := &http.Client{Transport: fixture.RoundTrip(func(*http.Request) (*http.Response, error) { return fixture.Reply(403, "sensitive", nil), nil })}
	attempt, err := Begin(Options{HTTPClient: client})
	link, _ := url.Parse(attempt.URL)
	if err != nil || link.Query().Has("callback_url") || link.Query().Has("state") {
		t.Fatal(attempt.URL, err)
	}
	if _, err := attempt.Finish(t.Context(), "two words"); err == nil || !strings.Contains(err.Error(), "authorization code") {
		t.Fatal(err)
	}
	if _, err := attempt.Finish(t.Context(), "code"); err == nil || err.Error() != "Document request failed with HTTP 403" {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://example.invalid/login", "https://example.invalid/login?x=1", "https://example.invalid/#x", "https://me@example.invalid/", "ftp://localhost/", "login"} {
		if _, err := Begin(Options{CallbackURL: bad}); err == nil {
			t.Error("accepted callback", bad)
		}
	}
}

func TestBeginKeepsAnEscapedCallbackPath(t *testing.T) {
	attempt, err := Begin(Options{CallbackURL: "https://example.invalid/auth%20done"})
	if err != nil || !strings.Contains(attempt.URL, "callback_url=https%3A%2F%2Fexample.invalid%2Fauth%2520done&") {
		t.Fatal(attempt, err)
	}
}
