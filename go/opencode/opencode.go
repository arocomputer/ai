// Package opencode reads what is left of an OpenCode Go subscription.
package opencode

import (
	"context"
	"errors"
	"net/http"
	"time"

	"aro.computer/ai"
	"aro.computer/ai/internal/js"
	"aro.computer/ai/internal/opencodekey"
)

// Meter is one usage window.
type Meter struct {
	// Status is "ok" or "rate-limited".
	Status string `json:"status"`
	// Percent of the window used, from 0 to 100.
	Percent int `json:"percent"`
	// ResetsAt is the RFC 3339 time the window resets, as the service sent it.
	ResetsAt string `json:"resetsAt"`
}

// Windows holds the three usage windows of a subscription.
type Windows struct {
	Rolling Meter `json:"rolling"`
	Weekly  Meter `json:"weekly"`
	Monthly Meter `json:"monthly"`
}

// Account names the credential to read usage for. Set Key or KeyFunc. A nil
// HTTPClient uses the default one.
type Account struct {
	Key        string
	KeyFunc    func(ctx context.Context, renew bool) (string, error)
	HTTPClient *http.Client
}

// Usage reads the subscriber's three usage windows. A KeyFunc is asked to
// renew once on HTTP 401. The request is limited to 30 seconds when ctx has
// no deadline.
func Usage(ctx context.Context, account Account) (Windows, error) {
	endpoint := ai.Endpoint{
		BaseURL: "https://opencode.ai/inference/go/v1", HTTPClient: account.HTTPClient, Limits: ai.Limits{Response: 64 << 10},
	}
	if account.KeyFunc != nil {
		endpoint.KeyFunc = opencodekey.Func(account.KeyFunc)
	} else if err := opencodekey.Check(account.Key); err != nil {
		return Windows{}, err
	} else {
		endpoint.Key = account.Key
	}
	data, err := endpoint.Fetch(ctx, "/usage", nil)
	if err != nil {
		return Windows{}, err
	}
	document, _ := js.Parse(data)
	var windows Windows
	for name, meter := range map[string]*Meter{"rolling": &windows.Rolling, "weekly": &windows.Weekly, "monthly": &windows.Monthly} {
		m := js.At(js.At(document, "usage"), name)
		status, _ := js.At(m, "status").(string)
		percent, whole := js.Int(js.At(m, "percent"))
		resets, _ := js.At(m, "resetsAt").(string)
		if _, err := time.Parse(time.RFC3339, resets); err != nil || !whole || percent < 0 || percent > 100 ||
			status != "ok" && status != "rate-limited" {
			return Windows{}, errors.New("ai: invalid OpenCode Go usage")
		}
		*meter = Meter{status, int(percent), resets}
	}
	return windows, nil
}
