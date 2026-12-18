// Package credentials checks provider access without running inference or storing keys.
package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrUnsupported means there is no known protected check for this provider.
var ErrUnsupported = errors.New("no protected credential check available")

// ErrRejected indicates the provider rejected the supplied key (HTTP 401).
var ErrRejected = errors.New("provider rejected the key (401)")

var endpoints = map[string]string{
	"openai":      "https://api.openai.com/v1/models",
	"anthropic":   "https://api.anthropic.com/v1/models",
	"google":      "https://generativelanguage.googleapis.com/v1beta/models",
	"deepseek":    "https://api.deepseek.com/models",
	"xai":         "https://api.x.ai/v1/models",
	"mistral":     "https://api.mistral.ai/v1/models",
	"openrouter":  "https://openrouter.ai/api/v1/key",
	"opencode-go": "https://opencode.ai/inference/go/v1/usage",
}

// Verify checks a key at a fixed provider URL. Success does not imply that a
// particular model is accessible or that the account can pay for a request.
func Verify(ctx context.Context, provider, key string) error {
	return verify(ctx, provider, key, &http.Transport{DisableKeepAlives: true})
}

func verify(ctx context.Context, provider, key string, transport http.RoundTripper) error {
	url, ok := endpoints[provider]
	if !ok {
		return ErrUnsupported
	}
	if len(key) == 0 || len(key) > 8192 || strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
		return errors.New("invalid API key")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if provider == "anthropic" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	// Public model lists can return identical results for every key.
	if provider != "openrouter" && provider != "opencode-go" {
		res, err := client.Do(req.Clone(ctx))
		if err != nil {
			return requestError(ctx)
		}
		res.Body.Close()
		switch res.StatusCode {
		case 401, 403:
		case 200:
			return ErrUnsupported
		default:
			return fmt.Errorf("could not establish that the model list requires a key (HTTP %d)", res.StatusCode)
		}
	}
	switch provider {
	case "anthropic":
		req.Header.Set("x-api-key", key)
	case "google":
		req.Header.Set("x-goog-api-key", key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := client.Do(req)
	if err != nil {
		return requestError(ctx)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 401:
		return ErrRejected
	case 403:
		return errors.New("access denied (403). Check permissions and plan")
	case 429:
		return errors.New("provider rate limit (429). Try again later")
	default:
		return fmt.Errorf("could not verify access (HTTP %d)", res.StatusCode)
	}
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit {
		return errors.New("could not read verification response")
	}
	return validate(provider, body)
}

func requestError(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New("could not reach provider")
}

func validate(provider string, body []byte) error {
	invalid := errors.New("unexpected verification response")
	switch provider {
	case "opencode-go":
		return usage(body)
	case "openrouter":
		var result struct {
			Data struct {
				LimitRemaining *float64 `json:"limit_remaining"`
				Usage          *float64
			}
		}
		if json.Unmarshal(body, &result) != nil || result.Data.Usage == nil || *result.Data.Usage < 0 {
			return invalid
		}
		if left := result.Data.LimitRemaining; left != nil && *left <= 0 {
			return errors.New("OpenRouter accepted the key, but its limit is exhausted")
		}
	case "google":
		var result struct{ Models []struct{ Name string } }
		if json.Unmarshal(body, &result) != nil || len(result.Models) == 0 || strings.TrimSpace(result.Models[0].Name) == "" {
			return invalid
		}
	default:
		var result struct{ Data []struct{ ID string } }
		if json.Unmarshal(body, &result) != nil || len(result.Data) == 0 || strings.TrimSpace(result.Data[0].ID) == "" {
			return invalid
		}
	}
	return nil
}

func usage(body []byte) error {
	var payload struct {
		Usage map[string]struct {
			Status   string
			Percent  *int
			ResetsAt time.Time
		}
	}
	invalid := errors.New("unexpected OpenCode Go usage response")
	if json.Unmarshal(body, &payload) != nil {
		return invalid
	}
	for _, name := range []string{"rolling", "weekly", "monthly"} {
		meter := payload.Usage[name]
		if meter.Percent == nil || *meter.Percent < 0 || *meter.Percent > 100 || meter.ResetsAt.IsZero() {
			return invalid
		}
		switch meter.Status {
		case "ok":
		case "rate-limited":
			return fmt.Errorf("OpenCode accepted the key, but the %s window is rate-limited until %s", name, meter.ResetsAt.Format(time.RFC3339))
		default:
			return invalid
		}
	}
	return nil
}
