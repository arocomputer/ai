package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// checkGoKey rejects a missing or malformed OpenCode Go credential before
// the user's prompt is sent anywhere.
func checkGoKey(key string) error {
	if blank(key) {
		return errors.New("ai: missing OpenCode Go key")
	}
	if strings.ContainsFunc(key, func(r rune) bool { return r < '!' || r > '~' }) {
		return errors.New("ai: invalid OpenCode Go key")
	}
	return nil
}

// goKeyFunc applies checkGoKey to every credential a supplier returns.
func goKeyFunc(supplier func(context.Context, bool) (string, error)) func(context.Context, bool) (string, error) {
	return func(ctx context.Context, renew bool) (string, error) {
		key, err := supplier(ctx, renew)
		if err == nil {
			err = checkGoKey(key)
		}
		return key, err
	}
}

// GoMeter is one OpenCode Go usage window.
type GoMeter struct {
	// Status is "ok" or "rate-limited".
	Status string `json:"status"`
	// Percent of the window used, from 0 to 100.
	Percent int `json:"percent"`
	// ResetsAt is the RFC 3339 time the window resets, as the service sent it.
	ResetsAt string `json:"resetsAt"`
}

// GoUsage holds the three usage windows of an OpenCode Go subscription.
type GoUsage struct {
	Rolling GoMeter `json:"rolling"`
	Weekly  GoMeter `json:"weekly"`
	Monthly GoMeter `json:"monthly"`
}

// GoAccount names the OpenCode Go credential to read usage for. Set APIKey
// or KeyFunc. A nil HTTPClient uses the default one.
type GoAccount struct {
	APIKey     string
	KeyFunc    func(ctx context.Context, renew bool) (string, error)
	HTTPClient *http.Client
}

// OpenCodeGoUsage reads the subscriber's three usage windows. A KeyFunc is
// asked to renew once on HTTP 401. The request is limited to 30 seconds when
// ctx has no deadline.
func OpenCodeGoUsage(ctx context.Context, account GoAccount) (GoUsage, error) {
	if account.KeyFunc == nil {
		if err := checkGoKey(account.APIKey); err != nil {
			return GoUsage{}, err
		}
	}
	if _, bounded := ctx.Deadline(); !bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	var data []byte
	for renew := false; ; renew = true {
		if err := ctx.Err(); err != nil {
			return GoUsage{}, err
		}
		key := account.APIKey
		if account.KeyFunc != nil {
			var err error
			if key, err = supply(ctx, goKeyFunc(account.KeyFunc), renew); err != nil {
				return GoUsage{}, err
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://opencode.ai/inference/go/v1/usage", nil)
		if err != nil {
			return GoUsage{}, err
		}
		request.Header.Set("Authorization", "Bearer "+key)
		data, err = readDocument(account.HTTPClient, request, 64<<10)
		var failure *Error
		if !renew && account.KeyFunc != nil && errors.As(err, &failure) && failure.Status == http.StatusUnauthorized {
			continue
		}
		if err != nil {
			return GoUsage{}, err
		}
		break
	}
	var body struct{ Usage map[string]json.RawMessage }
	_ = json.Unmarshal(data, &body)
	var usage GoUsage
	for name, meter := range map[string]*GoMeter{"rolling": &usage.Rolling, "weekly": &usage.Weekly, "monthly": &usage.Monthly} {
		dec := json.NewDecoder(bytes.NewReader(body.Usage[name]))
		var m struct {
			Status   *string
			Percent  *int
			ResetsAt *string
		}
		if dec.Decode(&m) != nil || m.Status == nil || m.Percent == nil || m.ResetsAt == nil ||
			*m.Status != "ok" && *m.Status != "rate-limited" || *m.Percent < 0 || *m.Percent > 100 {
			return GoUsage{}, errors.New("ai: invalid OpenCode Go usage")
		}
		if _, err := time.Parse(time.RFC3339, *m.ResetsAt); err != nil {
			return GoUsage{}, errors.New("ai: invalid OpenCode Go usage")
		}
		*meter = GoMeter{*m.Status, *m.Percent, *m.ResetsAt}
	}
	return usage, nil
}
