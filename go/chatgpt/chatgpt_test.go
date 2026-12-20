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
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeIssuer is a loopback stand-in for OpenAI. Tests edit claims and the
// token answer before a request arrives. It never holds a real credential.
type fakeIssuer struct {
	*httptest.Server
	key *rsa.PrivateKey

	mu      sync.Mutex
	forms   []url.Values
	claims  map[string]any
	answer  map[string]any
	status  int
	signer  *rsa.PrivateKey
	alg     string
	revokes []int
}

var signingKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (f *fakeIssuer) idToken() string {
	head, _ := json.Marshal(map[string]string{"alg": f.alg, "kid": "k1"})
	payload, _ := json.Marshal(f.claims)
	signed := b64(head) + "." + b64(payload)
	digest := sha256.Sum256([]byte(signed))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, f.signer, crypto.SHA256, digest[:])
	return signed + "." + b64(signature)
}

func newIssuer(t *testing.T) *fakeIssuer {
	f := &fakeIssuer{key: signingKey(), status: 200, alg: "RS256"}
	f.signer = f.key
	f.answer = map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 60, "scope": scopes}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/accounts/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		r.ParseForm()
		f.forms = append(f.forms, r.PostForm)
		answer := map[string]any{}
		for k, v := range f.answer {
			answer[k] = v
		}
		if f.claims != nil {
			answer["id_token"] = f.idToken()
		}
		w.WriteHeader(f.status)
		json.NewEncoder(w).Encode(answer)
	})
	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		public := f.key.PublicKey
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{
			{"kid": "k0", "kty": "RSA", "n": "AQAB", "e": "AQAB"},
			{"kid": "k1", "kty": "RSA", "n": b64(public.N.Bytes()), "e": b64(big.NewInt(int64(public.E)).Bytes())},
		}})
	})
	mux.HandleFunc("POST /api/accounts/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		status := 200
		if len(f.revokes) > 0 {
			status, f.revokes = f.revokes[0], f.revokes[1:]
		}
		r.ParseForm()
		f.forms = append(f.forms, r.PostForm)
		w.WriteHeader(status)
	})
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"models":[{"slug":"a","display_name":"Model A","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"b","visibility":"list"}]}`)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// serveOpenAI sends requests for OpenAI's fixed addresses to a loopback server
// and refuses any other destination.
func serveOpenAI(target string) roundTrip {
	return func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "auth.openai.com" && r.URL.Host != "api.openai.com" {
			return nil, errors.New("unexpected destination " + r.URL.String())
		}
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(target, "http://")
		return http.DefaultTransport.RoundTrip(r)
	}
}

// context carries a client whose OpenAI is this issuer.
func (f *fakeIssuer) context(t *testing.T) context.Context {
	return WithHTTPClient(t.Context(), &http.Client{Transport: serveOpenAI(f.URL)})
}

// start begins an attempt against the issuer and prepares a valid ID token for it.
func (f *fakeIssuer) start(t *testing.T, previous *Account) (*Attempt, string) {
	t.Helper()
	attempt, err := Begin(Options{App: "Reader", HostID: "test-host", Previous: previous})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { attempt.Close() })
	link, _ := url.Parse(attempt.URL)
	f.claims = map[string]any{
		"iss": issuer, "aud": "client-1", "nonce": link.Query().Get("nonce"), "sub": "user-1",
		"email": "user@example.invalid", "exp": time.Now().Add(time.Hour).Unix(),
	}
	return attempt, attempt.redirect + "?code=demo&client_id=client-1&state=" + link.Query().Get("state")
}

func TestSignInFromTheBrowserCallbackToAnAccount(t *testing.T) {
	f := newIssuer(t)
	attempt, address := f.start(t, nil)
	link, _ := url.Parse(attempt.URL)
	query := link.Query()
	if !strings.HasPrefix(attempt.URL, issuer+"/api/accounts/authorize?") || query.Get("agent_name_hint") != "Reader" ||
		query.Get("client_id") != dynamic || query.Get("ext_agent_host_id") != "test-host" || query.Get("code_challenge_method") != "S256" ||
		query.Get("redirect_uri") != attempt.redirect || query.Get("scope") != scopes {
		t.Fatal(attempt.URL)
	}
	for bad, want := range map[string]int{attempt.redirect + "?state=unrelated&code=x": 400, attempt.redirect + "?state=" + query.Get("state"): 400, strings.Replace(address, "/auth/callback", "/other", 1): 404} {
		res, err := http.Get(bad)
		if err != nil || res.StatusCode != want {
			t.Fatal(bad, res, err)
		}
		res.Body.Close()
	}
	res, err := http.Get(address)
	if err != nil || res.StatusCode != 200 {
		t.Fatal(res, err)
	}
	res.Body.Close()
	landed := <-attempt.Callback

	var correctable *CallbackError
	for _, bad := range []string{"?state=unrelated&code=bad", "https://auth.openai.com/log-in", "nothing", attempt.redirect + "?state=" + query.Get("state")} {
		if _, err := attempt.Finish(f.context(t), bad); !errors.As(err, &correctable) {
			t.Fatal(bad, err)
		}
	}
	if len(f.forms) != 0 {
		t.Fatal("a rejected callback reached the token endpoint")
	}
	before := time.Now().UnixMilli()
	account, err := attempt.Finish(f.context(t), landed[:20]+" \n"+landed[20:])
	if err != nil {
		t.Fatal(err)
	}
	if account.ClientID != "client-1" || account.Subject != "user-1" || account.Email != "user@example.invalid" ||
		account.AccessToken != "access-1" || account.RefreshToken != "refresh-1" || account.IDToken == "" ||
		account.ExpiresAt < before+60_000 || account.ExpiresAt > before+70_000 || len(account.Scopes) != 6 {
		t.Fatalf("%+v", account)
	}
	form := f.forms[0]
	sum := sha256.Sum256([]byte(form.Get("code_verifier")))
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "demo" || form.Get("client_id") != "client-1" ||
		form.Get("redirect_uri") != attempt.redirect || b64(sum[:]) != query.Get("code_challenge") || strings.Contains(attempt.URL, form.Get("code_verifier")) {
		t.Fatal(form)
	}
	if _, err := attempt.Finish(f.context(t), landed); !errors.As(err, &correctable) || len(f.forms) != 1 {
		t.Fatal("an attempt exchanged a second code", err)
	}
	stored, _ := json.Marshal(account)
	if !strings.Contains(string(stored), `"client_id":"client-1"`) || !strings.Contains(string(stored), `"expires_at":`) {
		t.Fatal(string(stored))
	}
}

func TestFinishRejectsAnIDTokenThatDoesNotCheckOut(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*fakeIssuer){
		"another nonce":            func(f *fakeIssuer) { f.claims["nonce"] = "other" },
		"another audience":         func(f *fakeIssuer) { f.claims["aud"] = []string{"client-2"} },
		"another issuer":           func(f *fakeIssuer) { f.claims["iss"] = f.URL },
		"expired":                  func(f *fakeIssuer) { f.claims["exp"] = time.Now().Add(-time.Minute).Unix() },
		"no subject":               func(f *fakeIssuer) { delete(f.claims, "sub") },
		"nonce in another case":    func(f *fakeIssuer) { f.claims["Nonce"] = f.claims["nonce"]; delete(f.claims, "nonce") },
		"audience in another case": func(f *fakeIssuer) { f.claims["AUD"] = f.claims["aud"]; delete(f.claims, "aud") },
		"unpublished key":          func(f *fakeIssuer) { f.signer = other },
		"unsigned":                 func(f *fakeIssuer) { f.alg = "none" },
		"no ID token":              func(f *fakeIssuer) { f.claims = nil },
		"no plan scope":            func(f *fakeIssuer) { f.answer["scope"] = "openid profile" },
		"no refresh token":         func(f *fakeIssuer) { delete(f.answer, "refresh_token") },
	} {
		f := newIssuer(t)
		attempt, address := f.start(t, nil)
		spoil(f)
		if account, err := attempt.Finish(f.context(t), address); err == nil {
			t.Errorf("%s: signed in as %+v", name, account)
		}
		attempt.Close()
	}
	f := newIssuer(t)
	attempt, address := f.start(t, nil)
	f.claims["aud"] = []string{"other", "client-1"}
	if _, err := attempt.Finish(f.context(t), address); err != nil {
		t.Fatal("an audience list naming the client must pass:", err)
	}
}

func TestFinishReportsDeclinedUnregisteredAndSwitchedAccounts(t *testing.T) {
	f := newIssuer(t)
	attempt, address := f.start(t, nil)
	state := "?state=" + parse(address).Get("state")
	var correctable *CallbackError
	for address, want := range map[string]string{
		state + "&error=access_denied":                            "declined",
		state + "&error=server_error&error_description=Try+later": "the sign-in failed (server_error)",
		state + "&code=demo":                                      "didn't register",
		state + "&code=demo&client_id=" + dynamic:                 "didn't register",
	} {
		if _, err := attempt.Finish(f.context(t), address); err == nil || !strings.Contains(err.Error(), want) || errors.As(err, &correctable) {
			t.Error(address, err)
		}
	}
	attempt.Close()

	previous := &Account{ClientID: "client-1", Subject: "user-1", Email: "user@example.invalid", IDToken: "old"}
	attempt, address = f.start(t, previous)
	query := parse(attempt.URL)
	if query.Get("client_id") != "client-1" || query.Has("agent_name_hint") || query.Get("id_token_hint") != "old" || query.Get("login_hint") != "user@example.invalid" {
		t.Fatal(attempt.URL)
	}
	if _, err := attempt.Finish(f.context(t), strings.Replace(address, "client-1", "client-2", 1)); err == nil || !strings.Contains(err.Error(), "different registration") {
		t.Fatal(err)
	}
	f.claims["sub"] = "user-2"
	if _, err := attempt.Finish(f.context(t), address); err == nil || !strings.Contains(err.Error(), "different ChatGPT account") {
		t.Fatal(err)
	}
}

func TestRefreshRotatesTokensAndReportsRefusals(t *testing.T) {
	f := newIssuer(t)
	account := Account{ClientID: "client-1", Subject: "user-1", RefreshToken: "refresh-0", IDToken: "old", Scopes: strings.Fields(scopes)}
	f.answer = map[string]any{"access_token": "access-2"}
	next, err := Refresh(f.context(t), account)
	if err != nil || next.AccessToken != "access-2" || next.RefreshToken != "refresh-0" || next.IDToken != "old" || len(next.Scopes) != 6 || next.ExpiresAt <= time.Now().UnixMilli() {
		t.Fatalf("%+v %v", next, err)
	}
	if form := f.forms[0]; form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "refresh-0" || form.Get("client_id") != "client-1" {
		t.Fatal(form)
	}
	f.answer = map[string]any{"access_token": "access-2", "refresh_token": "refresh-2", "id_token": "new"}
	if next, err = Refresh(f.context(t), account); err != nil || next.RefreshToken != "refresh-2" || next.IDToken != "new" {
		t.Fatalf("a rotated refresh token must replace the stored one: %+v %v", next, err)
	}
	f.answer = map[string]any{"access_token": "access-2", "refresh_token": ""}
	if _, err = Refresh(f.context(t), account); err == nil || !strings.Contains(err.Error(), "not granted") {
		t.Fatal("an emptied refresh token must not fall back to the old one:", err)
	}
	f.answer = map[string]any{"access_token": "access-3", "refresh_token": "refresh-3", "scope": "openid"}
	if _, err = Refresh(f.context(t), account); err == nil || !strings.Contains(err.Error(), "not granted") {
		t.Fatal(err)
	}
	f.status, f.answer = 400, map[string]any{"error": "invalid_grant", "error_description": "Token was revoked"}
	var refusal *Error
	if _, err = Refresh(f.context(t), account); !errors.As(err, &refusal) || refusal.Code != "invalid_grant" || refusal.Status != 400 || refusal.Detail != "Token was revoked" ||
		refusal.Message != "OpenAI refused the renewal: HTTP 400 (invalid_grant)" {
		t.Fatal(err)
	}
	if _, err = Refresh(f.context(t), Account{ClientID: "client-1"}); err == nil || len(f.forms) != 5 {
		t.Fatal("a refresh without a token reached the issuer", err)
	}
}

func TestRevokeRetriesServerErrorsOnly(t *testing.T) {
	f := newIssuer(t)
	account := Account{ClientID: "client-1", RefreshToken: "refresh-1"}
	if !Revoke(f.context(t), Account{ClientID: "client-1"}) || len(f.forms) != 0 {
		t.Fatal("an account without a refresh token has nothing to revoke")
	}
	f.revokes = []int{400}
	if Revoke(f.context(t), account) || len(f.forms) != 1 {
		t.Fatal("a client error must not be retried", len(f.forms))
	}
	f.revokes = []int{503}
	if !Revoke(f.context(t), account) || len(f.forms) != 3 {
		t.Fatal("a server error must be retried", len(f.forms))
	}
	if form := f.forms[2]; form.Get("token") != "refresh-1" || form.Get("token_type_hint") != "refresh_token" || form.Get("client_id") != "client-1" {
		t.Fatal(form)
	}
}

func TestModelsListsOnlyVisibleModelsInOrder(t *testing.T) {
	f := newIssuer(t)
	models, err := Models(f.context(t), "access-1")
	if err != nil || len(models) != 2 || models[0] != (Model{"a", "Model A"}) || models[1] != (Model{"b", "b"}) {
		t.Fatal(models, err)
	}
	if _, err = Models(f.context(t), "stale"); err == nil || err.Error() != "HTTP 401" {
		t.Fatal(err)
	}
}

func TestBeginNeedsAnAppNameAndHostID(t *testing.T) {
	for _, options := range []Options{{App: " ", HostID: "h"}, {App: "Reader"}} {
		if attempt, err := Begin(options); err == nil {
			attempt.Close()
			t.Errorf("accepted %+v", options)
		}
	}
}

func TestEveryRequestUsesTheContextClientWithoutFollowingRedirects(t *testing.T) {
	f := newIssuer(t)
	var paths []string
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		return serveOpenAI(f.URL).RoundTrip(r)
	})}
	ctx := WithHTTPClient(t.Context(), client)
	attempt, address := f.start(t, nil)
	account, err := attempt.Finish(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Models(ctx, account.AccessToken); err != nil {
		t.Fatal(err)
	}
	if _, err = Refresh(ctx, account); err != nil {
		t.Fatal(err)
	}
	if !Revoke(ctx, account) {
		t.Fatal("not revoked")
	}
	want := "/api/accounts/oauth/token /.well-known/jwks.json /v1/models /api/accounts/oauth/token /api/accounts/oauth/revoke"
	if got := strings.Join(paths, " "); got != want {
		t.Fatal("requests bypassed the supplied client:", got)
	}

	followed := false
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed = followed || r.URL.Path == "/elsewhere"
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	client.Transport = serveOpenAI(redirect.URL)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
	if _, err = Refresh(ctx, account); err == nil || followed {
		t.Fatal("followed a redirect with a refresh token", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
