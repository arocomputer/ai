// Package chatgpt authorizes a local application to use a ChatGPT plan.
//
// The caller owns account storage, refresh serialization and the
// per-installation host ID. This package reads and writes no files. Pass the
// account's access token to ai.Connect with the "chatgpt" provider.
package chatgpt

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	issuer    = "https://auth.openai.com"
	scopes    = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
	planScope = "chatgpt.tokens.use.direct"
	resource  = "https://api.openai.com/v1"
	dynamic   = "dynamic_agent_client"

	// UsagePage is where a subscriber sees their plan usage.
	UsagePage = "https://chatgpt.com/settings/usage"
)

// Account is a signed-in registration. Persist it apart from the lifetime of
// its access token. Its JSON form matches the TypeScript package's Account.
type Account struct {
	ClientID     string `json:"client_id"`
	Subject      string `json:"subject"`
	Email        string `json:"email,omitempty"`
	IDToken      string `json:"id_token,omitempty"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	// ExpiresAt is in milliseconds since the Unix epoch.
	ExpiresAt int64    `json:"expires_at,omitempty"`
	Scopes    []string `json:"scopes,omitempty"`
}

// CallbackError reports a pasted callback that can be corrected without
// replacing the active attempt. Any other error from Finish ends the attempt.
type CallbackError struct{ Message string }

func (e *CallbackError) Error() string { return e.Message }

// Error is a refusal from OpenAI's token endpoint. Code is OpenAI's error
// code, such as "invalid_grant", or empty when it sent none.
type Error struct{ Message, Code string }

func (e *Error) Error() string { return e.Message }

// Options starts a sign-in. App names the application to the user. HostID is
// a stable identifier for this installation. Previous renews an existing
// registration instead of creating one. TestOrigin replaces OpenAI with a
// loopback issuer, for tests only.
type Options struct {
	App, HostID string
	Previous    *Account
	TestOrigin  string
}

// Attempt is one sign-in in progress. Open URL in a browser, wait for
// Callback or a pasted address, pass it to Finish, then Close.
type Attempt struct {
	URL  string
	Port int
	// Callback receives the address once, when the browser returns to the
	// loopback listener with this attempt's state.
	Callback <-chan string

	origin, redirect       string
	state, nonce, verifier string
	previous               *Account
	server                 *http.Server
	mu                     sync.Mutex
	used                   bool
}

type clientKey struct{}

// WithHTTPClient returns a context whose requests from Finish, Refresh, Revoke
// and Models use client, for example to control proxies. The default client
// honors the proxy environment variables. Redirects are never followed.
func WithHTTPClient(ctx context.Context, client *http.Client) context.Context {
	return context.WithValue(ctx, clientKey{}, client)
}

func authority(testOrigin string) (string, error) {
	if testOrigin == "" {
		return issuer, nil
	}
	origin, err := url.Parse(testOrigin)
	if err != nil || origin.Scheme != "http" || origin.Hostname() != "127.0.0.1" || origin.Scheme+"://"+origin.Host != testOrigin {
		return "", errors.New("the test issuer must be a loopback origin")
	}
	return testOrigin, nil
}

func random(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

var spaces = regexp.MustCompile(`\s+`)

// parse reads the query of a callback address. Pasted addresses may contain
// whitespace from terminal wrapping.
func parse(address string) url.Values {
	text, _, _ := strings.Cut(spaces.ReplaceAllString(address, ""), "#")
	if _, query, found := strings.Cut(text, "?"); found {
		text = query
	}
	values, _ := url.ParseQuery(text)
	return values
}

// Begin starts a sign-in: it listens on a loopback port and builds the
// authorization address. It prefers port 1455 and falls back to a free one.
func Begin(options Options) (*Attempt, error) {
	if strings.TrimSpace(options.App) == "" || strings.TrimSpace(options.HostID) == "" {
		return nil, errors.New("an application name and stable host ID are required")
	}
	origin, err := authority(options.TestOrigin)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:1455")
	if err != nil {
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	landed := make(chan string, 1)
	a := &Attempt{
		Port: listener.Addr().(*net.TCPAddr).Port, Callback: landed, origin: origin,
		state: random(24), nonce: random(24), verifier: random(48), previous: options.Previous,
	}
	a.redirect = fmt.Sprintf("http://127.0.0.1:%d/auth/callback", a.Port)
	a.server = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/auth/callback" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		q := parse(r.URL.RequestURI())
		if q.Get("state") != a.state || q.Get("code") == "" && q.Get("error") == "" {
			http.Error(w, "This callback does not match the active login. Return to the application and use its login link.", http.StatusBadRequest)
			return
		}
		select {
		case landed <- "http://127.0.0.1" + r.URL.RequestURI():
		default:
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<p>Callback received. You can close this tab and return to the application to check the sign-in result.</p>")
	})}
	go a.server.Serve(listener)

	sum := sha256.Sum256([]byte(a.verifier))
	params := url.Values{
		"client_id": {dynamic}, "ext_agent_host_id": {options.HostID}, "response_type": {"code"},
		"redirect_uri": {a.redirect}, "scope": {scopes}, "resource": {resource}, "state": {a.state}, "nonce": {a.nonce},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	if previous := options.Previous; previous == nil {
		params.Set("agent_name_hint", options.App)
	} else {
		params.Set("client_id", previous.ClientID)
		if previous.IDToken != "" {
			params.Set("id_token_hint", previous.IDToken)
		}
		if previous.Email != "" {
			params.Set("login_hint", previous.Email)
		}
	}
	a.URL = origin + "/api/accounts/authorize?" + params.Encode()
	return a, nil
}

// Close stops the loopback listener.
func (a *Attempt) Close() error { return a.server.Close() }

var openAIPage = regexp.MustCompile(`(?i)^(https://)?[\w.-]*(openai|chatgpt)\.com/`)

// Finish completes the sign-in with the address the browser landed on, from
// Callback or pasted by the user. It exchanges the code, verifies the ID
// token and checks that plan access was granted. An attempt exchanges at
// most one code.
func (a *Attempt) Finish(ctx context.Context, address string) (Account, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.used {
		return Account{}, &CallbackError{"This attempt has already completed"}
	}
	q := parse(address)
	client := q.Get("client_id")
	if a.previous != nil {
		client = a.previous.ClientID
	}
	switch {
	case q.Get("state") == "" && openAIPage.MatchString(strings.TrimSpace(address)):
		return Account{}, &CallbackError{"that is OpenAI's own page, where the sign-in isn't finished yet; approve there first. The address to paste starts with " + a.redirect}
	case q.Get("state") == "":
		return Account{}, &CallbackError{"that address has no sign-in state; copy the full callback URL from the browser's address bar"}
	case q.Get("state") != a.state:
		return Account{}, &CallbackError{"that callback does not match this login; this login is still active, so use its link above and paste the complete callback URL"}
	case q.Get("error") == "access_denied":
		return Account{}, errors.New("the sign-in was declined, so this app can't use your ChatGPT plan")
	case q.Get("error") != "":
		reason := q.Get("error")
		if q.Has("error_description") {
			reason = q.Get("error_description")
		}
		return Account{}, errors.New("the sign-in failed: " + reason)
	case q.Get("code") == "":
		return Account{}, &CallbackError{"that address has no sign-in code; paste the whole address the browser landed on"}
	case client == "" || client == dynamic:
		return Account{}, errors.New("OpenAI didn't register this app; try signing in again")
	case a.previous != nil && q.Get("client_id") != "" && q.Get("client_id") != client:
		return Account{}, errors.New("the sign-in came back for a different registration; try again")
	}
	a.used = true
	granted, err := exchange(ctx, a.origin, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {client}, "code": {q.Get("code")},
		"code_verifier": {a.verifier}, "redirect_uri": {a.redirect}, "resource": {resource},
	})
	if err != nil {
		return Account{}, err
	}
	subject, email, err := checkIDToken(ctx, a.origin, value(granted.IDToken), client, a.nonce)
	if err != nil {
		return Account{}, err
	}
	if a.previous != nil && a.previous.Subject != subject {
		return Account{}, errors.New("that is a different ChatGPT account; sign out first to switch accounts")
	}
	account := Account{
		ClientID: client, Subject: subject, Email: email, IDToken: value(granted.IDToken),
		AccessToken: value(granted.AccessToken), RefreshToken: value(granted.RefreshToken),
		ExpiresAt: granted.expiry(), Scopes: strings.Fields(value(granted.Scope)),
	}
	return account, checkGrant(account)
}

// tokens is a token endpoint answer. A nil field was absent, which differs
// from an empty one: an empty refresh token replaces the stored one.
type tokens struct {
	AccessToken, RefreshToken, IDToken, Scope *string
	ExpiresIn                                 *float64
}

// fields decodes a JSON object with its keys matched exactly, as JWT and
// OAuth names are case-sensitive.
func fields(data []byte) map[string]any {
	var object map[string]any
	_ = json.Unmarshal(data, &object)
	return object
}

func text(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// expiry is when the access token lapses, an hour from now unless OpenAI says otherwise.
func (t tokens) expiry() int64 {
	seconds := 3600.0
	if t.ExpiresIn != nil {
		seconds = *t.ExpiresIn
	}
	return time.Now().UnixMilli() + int64(seconds*1000)
}

// do sends a request, with a form when one is given, and returns the status and up to 1 MiB of the body. It
// refuses redirects and applies timeout when ctx has no deadline.
func do(ctx context.Context, timeout time.Duration, method, address string, form url.Values, bearer string) (int, []byte, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return 0, nil, err
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	client := http.Client{}
	if supplied, _ := ctx.Value(clientKey{}).(*http.Client); supplied != nil {
		client = *supplied
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, errors.New("cannot reach " + request.URL.Host)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, data, err
}

func ok(status int) bool { return status >= 200 && status <= 299 }

// exchange posts a grant to the token endpoint.
func exchange(ctx context.Context, origin string, form url.Values) (tokens, error) {
	status, data, err := do(ctx, 30*time.Second, http.MethodPost, origin+"/api/accounts/oauth/token", form, "")
	if err != nil {
		return tokens{}, err
	}
	if !ok(status) {
		answer := fields(data)
		refusal := struct{ Error, Description string }{value(text(answer["error"])), value(text(answer["error_description"]))}
		action := "sign-in"
		if form.Get("grant_type") == "refresh_token" {
			action = "renewal"
		}
		reason := fmt.Sprintf("HTTP %d", status)
		if refusal.Description != "" {
			reason = refusal.Description
		} else if refusal.Error != "" {
			reason = refusal.Error
		}
		return tokens{}, &Error{Message: "OpenAI refused the " + action + ": " + reason, Code: refusal.Error}
	}
	answer := fields(data)
	if answer == nil {
		return tokens{}, errors.New("OpenAI's answer wasn't valid JSON")
	}
	granted := tokens{
		AccessToken: text(answer["access_token"]), RefreshToken: text(answer["refresh_token"]),
		IDToken: text(answer["id_token"]), Scope: text(answer["scope"]),
	}
	if seconds, ok := answer["expires_in"].(float64); ok {
		granted.ExpiresIn = &seconds
	}
	return granted, nil
}

// checkIDToken verifies the RS256 signature against the issuer's published
// keys, then the issuer, audience, nonce and expiry. It returns the subject
// and the email, if any.
func checkIDToken(ctx context.Context, origin, jwt, client, nonce string) (subject, email string, err error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return "", "", errors.New("OpenAI's answer had no ID token")
	}
	failed := errors.New("the ID token didn't check out; try signing in again")
	head, errHead := base64.RawURLEncoding.DecodeString(parts[0])
	payload, errPayload := base64.RawURLEncoding.DecodeString(parts[1])
	signature, errSignature := base64.RawURLEncoding.DecodeString(parts[2])
	if errHead != nil || errPayload != nil || errSignature != nil {
		return "", "", failed
	}
	header, claims := fields(head), fields(payload)
	if header == nil || claims == nil {
		return "", "", failed
	}
	if header["alg"] != "RS256" {
		return "", "", errors.New("the ID token isn't signed as expected")
	}
	status, data, err := do(ctx, 30*time.Second, http.MethodGet, origin+"/.well-known/jwks.json", nil, "")
	if err != nil {
		return "", "", err
	}
	published, listed := fields(data)["keys"].([]any)
	if !ok(status) || !listed {
		return "", "", errors.New("OpenAI's signing keys couldn't be read")
	}
	var jwk map[string]any
	for _, key := range published {
		if candidate, _ := key.(map[string]any); candidate != nil && candidate["kid"] == header["kid"] {
			jwk = candidate
			break
		}
	}
	if jwk == nil {
		return "", "", errors.New("the ID token is signed with a key OpenAI doesn't publish")
	}
	modulus, errN := base64.RawURLEncoding.DecodeString(value(text(jwk["n"])))
	exponent, errE := base64.RawURLEncoding.DecodeString(value(text(jwk["e"])))
	if jwk["kty"] != "RSA" || errN != nil || errE != nil || len(exponent) == 0 || len(exponent) > 4 {
		return "", "", failed
	}
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(new(big.Int).SetBytes(exponent).Int64())}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	audience, _ := claims["aud"].([]any)
	if audience == nil {
		audience = []any{claims["aud"]}
	}
	expires, _ := claims["exp"].(float64)
	subject, isText := claims["sub"].(string)
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil || claims["iss"] != issuer || !slices.Contains(audience, any(client)) ||
		claims["nonce"] != nonce || !(expires*1000 > float64(time.Now().UnixMilli())) || !isText {
		return "", "", failed
	}
	email = value(text(claims["email"]))
	return subject, email, nil
}

func checkGrant(account Account) error {
	if !slices.Contains(account.Scopes, planScope) || account.AccessToken == "" || account.RefreshToken == "" {
		return errors.New("ChatGPT plan access was not granted")
	}
	return nil
}

// Refresh renews the access token. Call it under the caller's account lock
// and persist the returned account before reusing it, because the refresh
// token rotates. An empty testOrigin means OpenAI.
func Refresh(ctx context.Context, account Account, testOrigin string) (Account, error) {
	if account.RefreshToken == "" {
		return Account{}, errors.New("ChatGPT sign-in is required")
	}
	origin, err := authority(testOrigin)
	if err != nil {
		return Account{}, err
	}
	granted, err := exchange(ctx, origin, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {account.ClientID},
		"refresh_token": {account.RefreshToken}, "resource": {resource},
	})
	if err != nil {
		return Account{}, err
	}
	next := account
	next.AccessToken, next.ExpiresAt = value(granted.AccessToken), granted.expiry()
	if granted.RefreshToken != nil {
		next.RefreshToken = *granted.RefreshToken
	}
	if granted.IDToken != nil {
		next.IDToken = *granted.IDToken
	}
	if granted.Scope != nil {
		next.Scopes = strings.Fields(*granted.Scope)
	}
	return next, checkGrant(next)
}

// Revoke revokes the rotating refresh token, retrying server errors twice.
// It reports whether OpenAI confirmed. The caller should discard its stored
// tokens either way.
func Revoke(ctx context.Context, account Account, testOrigin string) bool {
	origin, err := authority(testOrigin)
	if err != nil {
		return false
	}
	if account.RefreshToken == "" {
		return true
	}
	form := url.Values{"token": {account.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {account.ClientID}}
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(250 * time.Millisecond << attempt):
			}
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		status, _, err := do(attemptCtx, 0, http.MethodPost, origin+"/api/accounts/oauth/revoke", form, "")
		cancel()
		if err == nil && ok(status) {
			return true
		}
		if err == nil && status < 500 {
			return false
		}
	}
	return false
}

// Model is one model the account may use.
type Model struct{ Slug, Name string }

// Models lists the models visible to this account, in the service's order.
// An empty testOrigin means OpenAI.
func Models(ctx context.Context, accessToken, testOrigin string) ([]Model, error) {
	base := "https://api.openai.com"
	if testOrigin != "" {
		var err error
		if base, err = authority(testOrigin); err != nil {
			return nil, err
		}
	}
	status, data, err := do(ctx, 30*time.Second, http.MethodGet, base+"/v1/models", nil, accessToken)
	if err != nil {
		return nil, err
	}
	if !ok(status) {
		return nil, fmt.Errorf("HTTP %d", status)
	}
	var body struct {
		Models []struct {
			Slug, Visibility string
			DisplayName      *string `json:"display_name"`
		}
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, errors.New("OpenAI's model list wasn't valid JSON")
	}
	models := []Model{}
	for _, m := range body.Models {
		if m.Visibility == "list" {
			name := m.Slug
			if m.DisplayName != nil {
				name = *m.DisplayName
			}
			models = append(models, Model{m.Slug, name})
		}
	}
	return models, nil
}
