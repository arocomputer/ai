package ai

import (
	"bytes"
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
)

// OpenRouterOptions configures one sign-in. Leave CallbackURL empty when the
// user will paste the authorization code. Label names the key in OpenRouter.
type OpenRouterOptions struct {
	CallbackURL string
	Label       string
	HTTPClient  *http.Client
}

// OpenRouterSignIn is one PKCE attempt. Open URL in a browser, then pass
// Finish the address the browser came back to, or the pasted code.
type OpenRouterSignIn struct {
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

// BeginOpenRouter starts one OpenRouter PKCE exchange. The callback must be
// a plain HTTPS or http://localhost URL, without query, fragment or credentials.
func BeginOpenRouter(options OpenRouterOptions) (*OpenRouterSignIn, error) {
	signIn := &OpenRouterSignIn{state: random(32), verifier: random(32), client: options.HTTPClient}
	query := url.Values{"code_challenge": {challenge(signIn.verifier)}, "code_challenge_method": {"S256"}}
	if options.CallbackURL != "" {
		callback, err := url.Parse(options.CallbackURL)
		if err != nil || callback.Host == "" || callback.Fragment != "" || callback.RawQuery != "" || callback.ForceQuery || callback.User != nil ||
			callback.Scheme != "https" && !(callback.Scheme == "http" && callback.Hostname() == "localhost") {
			return nil, errors.New("ai: expected a plain HTTPS or localhost callback URL")
		}
		callback.Path, callback.RawPath = pathOf(callback), ""
		signIn.callback = callback
		query.Set("callback_url", callback.String())
		query.Set("state", signIn.state)
	}
	if options.Label != "" {
		query.Set("key_label", options.Label)
	}
	signIn.URL = "https://openrouter.ai/auth?" + query.Encode()
	return signIn, nil
}

// Finish exchanges the authorization code for an API key. With a callback
// URL, input is the full address the browser returned to and must carry this
// attempt's state. An attempt exchanges at most one code.
func (s *OpenRouterSignIn) Finish(ctx context.Context, input string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.used {
		return "", errors.New("ai: sign-in attempt already used")
	}
	code := trim(input)
	if s.callback != nil {
		invalid := errors.New("ai: invalid OpenRouter callback")
		returned, err := url.Parse(code)
		if err != nil {
			return "", invalid
		}
		params, err := url.ParseQuery(returned.RawQuery)
		if err != nil || returned.Scheme != s.callback.Scheme || !strings.EqualFold(returned.Host, s.callback.Host) ||
			pathOf(returned) != pathOf(s.callback) || returned.User != nil || returned.Fragment != "" || params.Has("error") ||
			len(params["state"]) != 1 || params.Get("state") != s.state || len(params["code"]) != 1 {
			return "", invalid
		}
		code = params.Get("code")
	}
	if code == "" || strings.ContainsFunc(code, unicode.IsSpace) {
		return "", errors.New("ai: expected an authorization code")
	}
	s.used = true
	body, _ := json.Marshal(map[string]string{"code": code, "code_verifier": s.verifier, "code_challenge_method": "S256"})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://openrouter.ai/api/v1/auth/keys", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	data, err := readDocument(s.client, request, 64<<10)
	if err != nil {
		return "", err
	}
	var issued struct{ Key any }
	_ = json.Unmarshal(data, &issued)
	if key, ok := issued.Key.(string); ok && !blank(key) {
		return key, nil
	}
	return "", errors.New("ai: missing OpenRouter key")
}
