use std::sync::{Mutex, OnceLock};

use aws_lc_rs::rand::SystemRandom;
use aws_lc_rs::rsa::{KeyPair, KeySize};
use aws_lc_rs::signature::{KeyPair as _, RSA_PKCS1_SHA256};
use serde_json::json;

use super::super::oauth::base64url;
use super::*;
use crate::error::BoxError;
use crate::transport::http::Response;

/// A stand-in for OpenAI behind the transport. Tests edit the claims and the
/// token answer before a request arrives. It never holds a real credential.
struct Issuer {
    state: Mutex<State>,
}

struct State {
    forms: Vec<Vec<(String, String)>>,
    paths: Vec<String>,
    claims: Option<Map<String, Value>>,
    answer: Value,
    status: u16,
    alg: &'static str,
    /// Signs with a key the issuer doesn't publish.
    stranger: bool,
    revokes: Vec<u16>,
}

fn signing_key(stranger: bool) -> &'static KeyPair {
    static KEYS: [OnceLock<KeyPair>; 2] = [OnceLock::new(), OnceLock::new()];
    KEYS[usize::from(stranger)].get_or_init(|| KeyPair::generate(KeySize::Rsa2048).unwrap())
}

impl State {
    fn id_token(&self) -> String {
        let head = json!({"alg": self.alg, "kid": "k1"}).to_string();
        let payload = Value::Object(self.claims.clone().unwrap()).to_string();
        let signed = format!(
            "{}.{}",
            base64url(head.as_bytes()),
            base64url(payload.as_bytes())
        );
        let key = signing_key(self.stranger);
        let mut signature = vec![0; key.public_modulus_len()];
        key.sign(
            &RSA_PKCS1_SHA256,
            &SystemRandom::new(),
            signed.as_bytes(),
            &mut signature,
        )
        .unwrap();
        format!("{signed}.{}", base64url(&signature))
    }
}

impl Issuer {
    fn new() -> Arc<Issuer> {
        let answer = json!({"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 60, "scope": SCOPES});
        let state = State {
            forms: Vec::new(),
            paths: Vec::new(),
            claims: None,
            answer,
            status: 200,
            alg: "RS256",
            stranger: false,
            revokes: Vec::new(),
        };
        Arc::new(Issuer {
            state: Mutex::new(state),
        })
    }

    fn edit<T>(&self, change: impl FnOnce(&mut State) -> T) -> T {
        change(&mut self.state.lock().unwrap())
    }

    fn forms(&self) -> usize {
        self.edit(|state| state.forms.len())
    }

    fn answer(&self, request: &Request) -> Result<Response, BoxError> {
        let mut state = self.state.lock().unwrap();
        let path = request
            .url
            .strip_prefix("https://auth.openai.com")
            .or(request.url.strip_prefix("https://api.openai.com"));
        let path = path.ok_or_else(|| format!("unexpected destination {}", request.url))?;
        state.paths.push(path.to_string());
        let form = parse_query(std::str::from_utf8(&request.body)?).0;
        Ok(match (request.method, path) {
            (Method::Post, "/api/accounts/oauth/token") => {
                state.forms.push(form);
                let mut answer = state.answer.clone();
                if state.claims.is_some() {
                    answer["id_token"] = json!(state.id_token());
                }
                Response::new(state.status, answer.to_string())
            }
            (Method::Get, "/.well-known/jwks.json") => {
                let public = signing_key(false).public_key();
                let n = base64url(public.modulus().big_endian_without_leading_zero());
                let e = base64url(public.exponent().big_endian_without_leading_zero());
                let keys = json!({"keys": [{"kid": "k0", "kty": "RSA", "n": "AQAB", "e": "AQAB"}, {"kid": "k1", "kty": "RSA", "n": n, "e": e}]});
                Response::new(200, keys.to_string())
            }
            (Method::Post, "/api/accounts/oauth/revoke") => {
                state.forms.push(form);
                let status = if state.revokes.is_empty() {
                    200
                } else {
                    state.revokes.remove(0)
                };
                Response::new(status, "")
            }
            (Method::Get, "/v1/models")
                if request.header("authorization") != Some("Bearer access-1") =>
            {
                Response::new(401, "")
            }
            (Method::Get, "/v1/models") => Response::new(
                200,
                r#"{"models":[{"slug":"a","display_name":"Model A","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"b","visibility":"list"}]}"#,
            ),
            _ => Response::new(404, ""),
        })
    }

    fn transport(self: &Arc<Self>) -> Option<Arc<dyn Transport>> {
        let issuer = self.clone();
        Some(Arc::new(move |request: Request| {
            let answer = issuer.answer(&request);
            async move { answer }
        }))
    }

    /// Begins an attempt against the issuer and prepares a valid ID token for it.
    async fn start(self: &Arc<Self>, previous: Option<Account>) -> (Attempt, String) {
        let options = Options {
            app: "Reader".into(),
            host_id: "test-host".into(),
            previous,
            transport: self.transport(),
        };
        let attempt = begin(options).await.unwrap();
        let link = parse(&attempt.url);
        let claims = json!({
            "iss": ISSUER, "aud": "client-1", "nonce": first(&link, "nonce"), "sub": "user-1",
            "email": "user@example.invalid", "exp": now() / 1000 + 3600,
        });
        self.edit(|state| state.claims = claims.as_object().cloned());
        let address = format!(
            "{}?code=demo&client_id=client-1&state={}",
            attempt.redirect,
            first(&link, "state")
        );
        (attempt, address)
    }
}

/// Fetches an address from the loopback listener and returns the status.
async fn get(address: &str) -> u16 {
    let rest = address.strip_prefix("http://").unwrap();
    let (host, path) = rest.split_at(rest.find('/').unwrap());
    let mut socket = TcpStream::connect(host).await.unwrap();
    socket
        .write_all(format!("GET {path} HTTP/1.1\r\nhost: {host}\r\n\r\n").as_bytes())
        .await
        .unwrap();
    let mut answer = String::new();
    socket.read_to_string(&mut answer).await.unwrap();
    answer.split(' ').nth(1).unwrap().parse().unwrap()
}

#[tokio::test]
async fn sign_in_from_the_browser_callback_to_an_account() {
    let f = Issuer::new();
    let (attempt, address) = f.start(None).await;
    let query = parse(&attempt.url);
    let param = |key: &str| first(&query, key);
    assert!(
        attempt
            .url
            .starts_with(&format!("{ISSUER}/api/accounts/authorize?")),
        "{}",
        attempt.url
    );
    assert_eq!(
        (
            param("agent_name_hint"),
            param("client_id"),
            param("ext_agent_host_id")
        ),
        ("Reader", DYNAMIC, "test-host")
    );
    assert_eq!(
        (
            param("code_challenge_method"),
            param("redirect_uri"),
            param("scope")
        ),
        ("S256", attempt.redirect.as_str(), SCOPES)
    );

    let browser = async {
        let unrelated = format!("{}?state=unrelated&code=x", attempt.redirect);
        let empty = format!("{}?state={}", attempt.redirect, param("state"));
        let elsewhere = address.replacen("/auth/callback", "/other", 1);
        for (bad, want) in [(unrelated, 400), (empty, 400), (elsewhere, 404)] {
            assert_eq!(get(&bad).await, want, "{bad}");
        }
        assert_eq!(get(&address).await, 200);
    };
    let (landed, ()) = tokio::join!(attempt.callback(), browser);
    let landed = landed.unwrap();

    let empty = format!("{}?state={}", attempt.redirect, param("state"));
    for bad in [
        "?state=unrelated&code=bad",
        "https://auth.openai.com/log-in",
        "nothing",
        empty.as_str(),
    ] {
        assert!(
            matches!(attempt.finish(bad).await, Err(Error::Callback(_))),
            "{bad}"
        );
    }
    assert_eq!(
        f.forms(),
        0,
        "a rejected callback reached the token endpoint"
    );
    let before = now();
    let account = attempt
        .finish(&format!("{} \n{}", &landed[..20], &landed[20..]))
        .await
        .unwrap();
    assert_eq!(
        (
            account.client_id.as_str(),
            account.subject.as_str(),
            account.email.as_str()
        ),
        ("client-1", "user-1", "user@example.invalid")
    );
    assert_eq!(
        (
            account.access_token.as_str(),
            account.refresh_token.as_str(),
            account.scopes.len()
        ),
        ("access-1", "refresh-1", 6)
    );
    assert!(
        !account.id_token.is_empty()
            && (before + 60_000..=before + 70_000).contains(&account.expires_at),
        "{account:?}"
    );
    let form = f.edit(|state| state.forms[0].clone());
    let sent = |key: &str| first(&form, key);
    assert_eq!(
        (
            sent("grant_type"),
            sent("code"),
            sent("client_id"),
            sent("redirect_uri")
        ),
        (
            "authorization_code",
            "demo",
            "client-1",
            attempt.redirect.as_str()
        )
    );
    assert!(
        challenge(sent("code_verifier")) == param("code_challenge")
            && !attempt.url.contains(sent("code_verifier"))
    );
    assert!(
        matches!(attempt.finish(&landed).await, Err(Error::Callback(_))) && f.forms() == 1,
        "an attempt exchanged a second code"
    );
    // The stored form is the other clients', and Debug never shows a token.
    let stored = serde_json::to_string(&account).unwrap();
    assert!(
        stored.contains(r#""client_id":"client-1""#) && stored.contains(r#""expires_at":"#),
        "{stored}"
    );
    assert_eq!(serde_json::from_str::<Account>(&stored).unwrap(), account);
    assert!(!format!("{account:?}").contains("access-1"));
}

#[tokio::test]
async fn finish_rejects_an_id_token_that_does_not_check_out() {
    fn claims(state: &mut State) -> &mut Map<String, Value> {
        state.claims.as_mut().unwrap()
    }
    fn rename(state: &mut State, from: &str, to: &str) {
        let value = claims(state).remove(from).unwrap();
        claims(state).insert(to.into(), value);
    }
    type Spoil = fn(&mut State);
    let cases: [(&str, Spoil); 12] = [
        ("another nonce", |s| {
            drop(claims(s).insert("nonce".into(), json!("other")))
        }),
        ("another audience", |s| {
            drop(claims(s).insert("aud".into(), json!(["client-2"])))
        }),
        ("another issuer", |s| {
            drop(claims(s).insert("iss".into(), json!("http://127.0.0.1:1")))
        }),
        ("expired", |s| {
            drop(claims(s).insert("exp".into(), json!(now() / 1000 - 60)))
        }),
        ("no subject", |s| drop(claims(s).remove("sub"))),
        ("nonce in another case", |s| rename(s, "nonce", "Nonce")),
        ("audience in another case", |s| rename(s, "aud", "AUD")),
        ("unpublished key", |s| s.stranger = true),
        ("unsigned", |s| s.alg = "none"),
        ("no ID token", |s| s.claims = None),
        ("no plan scope", |s| {
            s.answer["scope"] = json!("openid profile")
        }),
        ("no refresh token", |s| {
            drop(s.answer.as_object_mut().unwrap().remove("refresh_token"))
        }),
    ];
    for (name, spoil) in cases {
        let f = Issuer::new();
        let (attempt, address) = f.start(None).await;
        f.edit(spoil);
        let got = attempt.finish(&address).await;
        assert!(
            matches!(got, Err(Error::Failed(_))) && f.forms() == 1,
            "{name}: {got:?}"
        );
    }
    let f = Issuer::new();
    let (attempt, address) = f.start(None).await;
    f.edit(|state| drop(claims(state).insert("aud".into(), json!(["other", "client-1"]))));
    attempt
        .finish(&address)
        .await
        .expect("an audience list naming the client must pass");
}

#[tokio::test]
async fn finish_reports_declined_unregistered_and_switched_accounts() {
    let f = Issuer::new();
    let (attempt, address) = f.start(None).await;
    let state = format!("?state={}", first(&parse(&address), "state"));
    let cases = [
        (format!("{state}&error=access_denied"), "declined"),
        (
            format!("{state}&error=server_error&error_description=Try+later"),
            "the sign-in failed (server_error)",
        ),
        (format!("{state}&code=demo"), "didn't register"),
        (
            format!("{state}&code=demo&client_id={DYNAMIC}"),
            "didn't register",
        ),
    ];
    for (address, want) in cases {
        let error = attempt.finish(&address).await.unwrap_err();
        assert!(
            error.to_string().contains(want) && !matches!(error, Error::Callback(_)),
            "{address}: {error:?}"
        );
        assert!(!format!("{error:?}").contains("Try later"), "{error:?}");
    }
    drop(attempt);

    let previous = Account {
        client_id: "client-1".into(),
        subject: "user-1".into(),
        email: "user@example.invalid".into(),
        id_token: "old".into(),
        ..Default::default()
    };
    let (attempt, address) = f.start(Some(previous.clone())).await;
    let query = parse(&attempt.url);
    assert_eq!(
        (
            first(&query, "client_id"),
            first(&query, "id_token_hint"),
            first(&query, "login_hint")
        ),
        ("client-1", "old", "user@example.invalid")
    );
    assert!(
        !query.iter().any(|(key, _)| key == "agent_name_hint"),
        "{}",
        attempt.url
    );
    let error = attempt
        .finish(&address.replacen("client-1", "client-2", 1))
        .await
        .unwrap_err();
    assert!(
        error.to_string().contains("different registration"),
        "{error}"
    );
    f.edit(|state| {
        drop(
            state
                .claims
                .as_mut()
                .unwrap()
                .insert("sub".into(), json!("user-2")),
        )
    });
    let error = attempt.finish(&address).await.unwrap_err();
    assert!(
        error.to_string().contains("different ChatGPT account"),
        "{error}"
    );
}

#[tokio::test]
async fn refresh_rotates_tokens_and_reports_refusals() {
    let f = Issuer::new();
    let scopes = SCOPES.split(' ').map(str::to_string).collect();
    let account = Account {
        client_id: "client-1".into(),
        subject: "user-1".into(),
        refresh_token: "refresh-0".into(),
        id_token: "old".into(),
        scopes,
        ..Default::default()
    };
    f.edit(|state| state.answer = json!({"access_token": "access-2"}));
    let next = refresh(&account, f.transport()).await.unwrap();
    assert_eq!(
        (
            next.access_token.as_str(),
            next.refresh_token.as_str(),
            next.id_token.as_str(),
            next.scopes.len()
        ),
        ("access-2", "refresh-0", "old", 6)
    );
    assert!(next.expires_at > now());
    let form = f.edit(|state| state.forms[0].clone());
    assert_eq!(
        (
            first(&form, "grant_type"),
            first(&form, "refresh_token"),
            first(&form, "client_id")
        ),
        ("refresh_token", "refresh-0", "client-1")
    );
    f.edit(|state| {
        state.answer =
            json!({"access_token": "access-2", "refresh_token": "refresh-2", "id_token": "new"})
    });
    let next = refresh(&account, f.transport()).await.unwrap();
    assert_eq!(
        (next.refresh_token.as_str(), next.id_token.as_str()),
        ("refresh-2", "new"),
        "a rotated refresh token must replace the stored one"
    );
    f.edit(|state| state.answer = json!({"access_token": "access-2", "refresh_token": ""}));
    let error = refresh(&account, f.transport()).await.unwrap_err();
    assert!(
        error.to_string().contains("not granted"),
        "an emptied refresh token must not fall back to the old one: {error}"
    );
    f.edit(|state| {
        state.answer =
            json!({"access_token": "access-3", "refresh_token": "refresh-3", "scope": "openid"})
    });
    assert!(
        refresh(&account, f.transport())
            .await
            .unwrap_err()
            .to_string()
            .contains("not granted")
    );
    f.edit(|state| {
        (state.status, state.answer) = (
            400,
            json!({"error": "invalid_grant", "error_description": "Token was revoked"}),
        )
    });
    let Err(Error::Refused(refusal)) = refresh(&account, f.transport()).await else {
        panic!("a refusal passed")
    };
    assert_eq!(
        (
            refusal.code.as_str(),
            refusal.status,
            refusal.detail.as_str()
        ),
        ("invalid_grant", 400, "Token was revoked")
    );
    assert_eq!(
        refusal.message,
        "OpenAI refused the renewal: HTTP 400 (invalid_grant)"
    );
    let signed_out = Account {
        client_id: "client-1".into(),
        ..Default::default()
    };
    assert!(
        refresh(&signed_out, f.transport()).await.is_err() && f.forms() == 5,
        "a refresh without a token reached the issuer"
    );
}

#[tokio::test]
async fn revoke_retries_server_errors_only() {
    let f = Issuer::new();
    let account = Account {
        client_id: "client-1".into(),
        refresh_token: "refresh-1".into(),
        ..Default::default()
    };
    let signed_out = Account {
        client_id: "client-1".into(),
        ..Default::default()
    };
    assert!(
        revoke(&signed_out, f.transport()).await && f.forms() == 0,
        "an account without a refresh token has nothing to revoke"
    );
    f.edit(|state| state.revokes = vec![400]);
    assert!(
        !revoke(&account, f.transport()).await && f.forms() == 1,
        "a client error must not be retried"
    );
    f.edit(|state| state.revokes = vec![503]);
    assert!(
        revoke(&account, f.transport()).await && f.forms() == 3,
        "a server error must be retried"
    );
    let form = f.edit(|state| state.forms[2].clone());
    assert_eq!(
        (
            first(&form, "token"),
            first(&form, "token_type_hint"),
            first(&form, "client_id")
        ),
        ("refresh-1", "refresh_token", "client-1")
    );
}

#[tokio::test]
async fn models_lists_only_visible_models_in_order() {
    let f = Issuer::new();
    let listed = models("access-1", f.transport()).await.unwrap();
    assert_eq!(
        listed,
        [
            Model {
                slug: "a".into(),
                name: "Model A".into()
            },
            Model {
                slug: "b".into(),
                name: "b".into()
            }
        ]
    );
    let Err(Error::Refused(refusal)) = models("stale", f.transport()).await else {
        panic!("a stale token listed models")
    };
    assert_eq!(
        (refusal.message.as_str(), refusal.status),
        ("HTTP 401", 401)
    );
}

#[tokio::test]
async fn begin_needs_an_app_name_and_host_id() {
    for (app, host_id) in [(" ", "h"), ("Reader", "")] {
        let options = Options {
            app: app.into(),
            host_id: host_id.into(),
            ..Default::default()
        };
        assert!(
            begin(options).await.is_err(),
            "accepted {app:?} {host_id:?}"
        );
    }
}

#[tokio::test]
async fn every_request_uses_the_supplied_transport() {
    let f = Issuer::new();
    let (attempt, address) = f.start(None).await;
    let account = attempt.finish(&address).await.unwrap();
    models(&account.access_token, f.transport()).await.unwrap();
    refresh(&account, f.transport()).await.unwrap();
    assert!(revoke(&account, f.transport()).await);
    let want = "/api/accounts/oauth/token /.well-known/jwks.json /v1/models /api/accounts/oauth/token /api/accounts/oauth/revoke";
    assert_eq!(f.edit(|state| state.paths.join(" ")), want);
    // A destination that can't be reached names only its host.
    let offline: Option<Arc<dyn Transport>> = Some(Arc::new(|_: Request| async {
        Err::<Response, BoxError>("proxy said sk-secret".into())
    }));
    assert_eq!(
        refresh(&account, offline).await.unwrap_err().to_string(),
        "cannot reach auth.openai.com"
    );
}

#[test]
fn an_openai_page_is_told_from_a_callback() {
    for (address, page) in [
        ("https://auth.openai.com/log-in", true),
        (" CHATGPT.com/auth ", true),
        ("https://example.invalid/openai.com/", false),
        ("http://127.0.0.1:1455/auth/callback?code=x", false),
        ("https://notopenai.com.invalid/", false),
    ] {
        assert_eq!(openai_page(address), page, "{address}");
    }
}
