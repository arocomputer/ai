package opencode

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"aro.computer/ai"
	"aro.computer/ai/internal/fixture"
)

func TestUsageReportsThreeWindowsOrFails(t *testing.T) {
	body := `{"usage":{"rolling":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"},"weekly":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"},"monthly":{"status":"rate-limited","percent":100,"resetsAt":"2027-02-01T12:00:00Z"}}}`
	serve := func(body string) *http.Client {
		return &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://opencode.ai/inference/go/v1/usage" || r.Header.Get("Authorization") != "Bearer test" {
				t.Error(r.URL, r.Header)
			}
			return fixture.Reply(200, body, nil), nil
		})}
	}
	usage, err := Usage(t.Context(), Account{Key: "test", HTTPClient: serve(body)})
	if err != nil || usage.Rolling != (Meter{"ok", 5, "2027-02-01T12:00:00Z"}) || usage.Monthly.Status != "rate-limited" || usage.Monthly.Percent != 100 {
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
		if _, err := Usage(t.Context(), Account{Key: "test", HTTPClient: serve(bad)}); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestUsageRenewsOnceAndChecksTheKeyFirst(t *testing.T) {
	var seen []string
	client := &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.Header.Get("Authorization"))
		return fixture.Reply(401, "private", nil), nil
	})}
	_, err := Usage(t.Context(), Account{HTTPClient: client, KeyFunc: func(_ context.Context, renew bool) (string, error) {
		if renew {
			return "changed", nil
		}
		return "original", nil
	}})
	var failure *ai.Error
	if !errors.As(err, &failure) || failure.Status != 401 || strings.Join(seen, ",") != "Bearer original,Bearer changed" {
		t.Fatal(seen, err)
	}
	for _, account := range []Account{{Key: " "}, {Key: "two words"}, {KeyFunc: func(context.Context, bool) (string, error) { return "", nil }}} {
		account.HTTPClient = client
		if _, err := Usage(t.Context(), account); err == nil || len(seen) != 2 {
			t.Fatal("a malformed key reached the network", seen, err)
		}
	}
}

func TestUsageAcceptsAnyWholeNumberSpelling(t *testing.T) {
	meter := `{"status":"ok","percent":5e0,"resetsAt":"2027-02-01T12:00:00Z"}`
	client := &http.Client{Transport: fixture.RoundTrip(func(*http.Request) (*http.Response, error) {
		return fixture.Reply(200, `{"usage":{"rolling":`+meter+`,"weekly":`+meter+`,"monthly":`+meter+`}}`, nil), nil
	})}
	if usage, err := Usage(t.Context(), Account{Key: "test", HTTPClient: client}); err != nil || usage.Weekly.Percent != 5 {
		t.Fatal(usage, err)
	}
}
