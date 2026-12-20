// Package openrouter lets a user authorize an OpenRouter API key for your app.
package openrouter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"unicode"

	"aro.computer/ai"
	"aro.computer/ai/internal/js"
)

// Options configures one sign-in. Leave CallbackURL empty when the
// user will paste the authorization code. Label names the key in OpenRouter.
type Options struct {
	CallbackURL string
	Label       string
	HTTPClient  *http.Client
}

// Attempt is one PKCE attempt. Open URL in a browser, then pass
// Finish the address the browser came back to, or the pasted code.
type Attempt struct {
	URL string

	callback        *url.URL
	state, verifier string
	client          *http.Client
	mu              sync.Mutex
	used            bool
}

func random(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func pathOf(u *url.URL) string {
	if path := u.EscapedPath(); path != "" {
		return path
	}
	return "/"
}

// Begin starts one OpenRouter PKCE exchange. The callback must be
// a plain HTTPS or http://localhost URL, without query, fragment or credentials.
func Begin(options Options) (*Attempt, error) {
	attempt := &Attempt{state: random(32), verifier: random(32), client: options.HTTPClient}
	query := url.Values{"code_challenge": {challenge(attempt.verifier)}, "code_challenge_method": {"S256"}}
	if options.CallbackURL != "" {
		callback, err := url.Parse(options.CallbackURL)
		if err != nil || callback.Host == "" || callback.Fragment != "" || callback.RawQuery != "" || callback.ForceQuery || callback.User != nil ||
			callback.Scheme != "https" && !(callback.Scheme == "http" && callback.Hostname() == "localhost") {
			return nil, errors.New("ai: expected a plain HTTPS or localhost callback URL")
		}
		if callback.Path == "" {
			callback.Path = "/"
		}
		attempt.callback = callback
		query.Set("callback_url", callback.String())
		query.Set("state", attempt.state)
	}
	if options.Label != "" {
		query.Set("key_label", options.Label)
	}
	attempt.URL = "https://openrouter.ai/auth?" + query.Encode()
	return attempt, nil
}

// Finish exchanges the authorization code for an API key. With a callback
// URL, input is the full address the browser returned to and must carry this
// attempt's state. An attempt exchanges at most one code.
func (a *Attempt) Finish(ctx context.Context, input string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.used {
		return "", errors.New("ai: sign-in attempt already used")
	}
	code := js.Trim(input)
	if a.callback != nil {
		invalid := errors.New("ai: invalid OpenRouter callback")
		returned, err := url.Parse(code)
		if err != nil {
			return "", invalid
		}
		params, err := url.ParseQuery(returned.RawQuery)
		if err != nil || returned.Scheme != a.callback.Scheme || !strings.EqualFold(returned.Host, a.callback.Host) ||
			pathOf(returned) != pathOf(a.callback) || returned.User != nil || returned.Fragment != "" || params.Has("error") ||
			len(params["state"]) != 1 || params.Get("state") != a.state || len(params["code"]) != 1 {
			return "", invalid
		}
		code = params.Get("code")
	}
	if code == "" || strings.ContainsFunc(code, unicode.IsSpace) {
		return "", errors.New("ai: expected an authorization code")
	}
	a.used = true
	body, _ := json.Marshal(map[string]string{"code": code, "code_verifier": a.verifier, "code_challenge_method": "S256"})
	endpoint := ai.Endpoint{BaseURL: "https://openrouter.ai/api/v1", HTTPClient: a.client, Limits: ai.Limits{Response: 64 << 10}}
	data, err := endpoint.Fetch(ctx, "/auth/keys", body)
	if err != nil {
		return "", err
	}
	issued, _ := js.Parse(data)
	if key, ok := js.At(issued, "key").(string); ok && !js.Blank(key) {
		return key, nil
	}
	return "", errors.New("ai: missing OpenRouter key")
}
