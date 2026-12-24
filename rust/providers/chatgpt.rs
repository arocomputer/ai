//! Authorizes a local application to use a ChatGPT plan.
//!
//! The caller owns account storage, refresh serialization and the
//! per-installation host ID. This module reads and writes no files. Pass the
//! account's access token to [`connect`](crate::connect) with the `chatgpt`
//! provider.

use std::fmt;
use std::future::{Future, poll_fn};
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::task::Poll;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use aws_lc_rs::signature::{RSA_PKCS1_2048_8192_SHA256, RsaPublicKeyComponents};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::time::timeout;

use super::oauth::{base64url_decode, challenge, first, parse_query, query, random};
use crate::transport::http::{Method, Network, Request, Transport};

const ISSUER: &str = "https://auth.openai.com";
const SCOPES: &str =
    "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct";
const PLAN_SCOPE: &str = "chatgpt.tokens.use.direct";
const RESOURCE: &str = "https://api.openai.com/v1";
const DYNAMIC: &str = "dynamic_agent_client";

/// Where a subscriber sees their plan usage.
pub const USAGE_PAGE: &str = "https://chatgpt.com/settings/usage";

/// A signed-in registration. Persist it apart from the lifetime of its access
/// token. Its JSON form matches the TypeScript and Go clients' account.
/// `Debug` leaves the tokens out.
#[derive(Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Account {
    pub client_id: String,
    pub subject: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub email: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub id_token: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub access_token: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub refresh_token: String,
    /// In milliseconds since the Unix epoch.
    #[serde(skip_serializing_if = "is_zero")]
    pub expires_at: u64,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub scopes: Vec<String>,
}

fn is_zero(n: &u64) -> bool {
    *n == 0
}

impl fmt::Debug for Account {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Account")
            .field("client_id", &self.client_id)
            .field("subject", &self.subject)
            .field("email", &self.email)
            .field("expires_at", &self.expires_at)
            .field("scopes", &self.scopes)
            .finish_non_exhaustive()
    }
}

/// Why a sign-in, a renewal or a model list failed.
#[derive(Clone, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub enum Error {
    /// A pasted callback that can be corrected without replacing the active
    /// attempt. Any other error from [`Attempt::finish`] ends the attempt.
    Callback(String),
    /// A refusal from OpenAI.
    Refused(Refusal),
    /// Anything else, in words safe to show the user.
    Failed(String),
}

/// A refusal from OpenAI. `message` repeats only `code`, OpenAI's error code
/// such as `invalid_grant`, so it's safe to log. `detail` is OpenAI's own
/// explanation, which `Debug` leaves out. `status` is zero for a sign-in
/// refused in the browser.
#[derive(Clone, PartialEq, Eq)]
pub struct Refusal {
    pub message: String,
    pub code: String,
    pub detail: String,
    pub status: u16,
}

impl fmt::Debug for Refusal {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Refusal")
            .field("message", &self.message)
            .field("code", &self.code)
            .field("status", &self.status)
            .finish_non_exhaustive()
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            Error::Callback(message) | Error::Failed(message) => message,
            Error::Refused(refusal) => &refusal.message,
        })
    }
}

impl std::error::Error for Error {}

fn failed(message: impl Into<String>) -> Error {
    Error::Failed(message.into())
}

fn refused(summary: String, status: u16, code: &str, detail: &str) -> Error {
    let identifier = (1..=64).contains(&code.len())
        && code
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'_' | b'.' | b'-'));
    let message = if identifier {
        format!("{summary} ({code})")
    } else {
        summary
    };
    Error::Refused(Refusal {
        message,
        code: code.into(),
        detail: detail.into(),
        status,
    })
}

/// Starts a sign-in. `app` names the application to the user. `host_id` is a
/// stable identifier for this installation. `previous` renews an existing
/// registration instead of creating one.
#[derive(Clone, Debug, Default)]
pub struct Options {
    pub app: String,
    pub host_id: String,
    pub previous: Option<Account>,
    /// Replaces the default HTTP client, for example to control proxies.
    pub transport: Option<Arc<dyn Transport>>,
}

/// One sign-in in progress. Open `url` in a browser, wait for
/// [`Attempt::callback`] or a pasted address, and pass it to
/// [`Attempt::finish`]. Dropping the attempt stops the loopback listener.
pub struct Attempt {
    pub url: String,
    /// The loopback port the browser returns to.
    pub port: u16,
    redirect: String,
    state: String,
    nonce: String,
    verifier: String,
    previous: Option<Account>,
    transport: Option<Arc<dyn Transport>>,
    listener: TcpListener,
    used: AtomicBool,
}

impl fmt::Debug for Attempt {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Attempt")
            .field("url", &self.url)
            .field("port", &self.port)
            .finish_non_exhaustive()
    }
}

/// Reads the query of a callback address. Pasted addresses may contain
/// whitespace from terminal wrapping.
fn parse(address: &str) -> Vec<(String, String)> {
    let joined: String = address
        .chars()
        .filter(|c| !c.is_ascii_whitespace())
        .collect();
    let text = joined.split('#').next().unwrap_or_default();
    parse_query(text.split_once('?').map_or(text, |(_, query)| query)).0
}

/// Whether a pasted address is a page of OpenAI's rather than the callback.
fn openai_page(address: &str) -> bool {
    let lower = address.trim().to_ascii_lowercase();
    let rest = lower.strip_prefix("https://").unwrap_or(&lower);
    let end = rest
        .find(|c: char| !(c.is_ascii_alphanumeric() || matches!(c, '_' | '.' | '-')))
        .unwrap_or(rest.len());
    rest[end..].starts_with('/')
        && (rest[..end].ends_with("openai.com") || rest[..end].ends_with("chatgpt.com"))
}

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |since| since.as_millis() as u64)
}

/// Starts a sign-in: it listens on a loopback port and builds the
/// authorization address. It prefers port 1455 and falls back to a free one.
pub async fn begin(options: Options) -> Result<Attempt, Error> {
    if options.app.trim().is_empty() || options.host_id.trim().is_empty() {
        return Err(failed(
            "an application name and stable host ID are required",
        ));
    }
    let listener = match TcpListener::bind(("127.0.0.1", 1455)).await {
        Ok(listener) => listener,
        Err(_) => TcpListener::bind(("127.0.0.1", 0))
            .await
            .map_err(|_| failed("cannot listen on a loopback port"))?,
    };
    let port = listener
        .local_addr()
        .map_err(|_| failed("cannot listen on a loopback port"))?
        .port();
    let redirect = format!("http://127.0.0.1:{port}/auth/callback");
    let (state, nonce, verifier) = (random(24), random(24), random(48));
    let code_challenge = challenge(&verifier);
    let mut params = vec![
        ("client_id", DYNAMIC),
        ("ext_agent_host_id", options.host_id.as_str()),
        ("response_type", "code"),
        ("redirect_uri", redirect.as_str()),
        ("scope", SCOPES),
        ("resource", RESOURCE),
        ("state", state.as_str()),
        ("nonce", nonce.as_str()),
        ("code_challenge_method", "S256"),
        ("code_challenge", code_challenge.as_str()),
    ];
    match &options.previous {
        None => params.push(("agent_name_hint", &options.app)),
        Some(previous) => {
            params[0].1 = &previous.client_id;
            if !previous.id_token.is_empty() {
                params.push(("id_token_hint", &previous.id_token));
            }
            if !previous.email.is_empty() {
                params.push(("login_hint", &previous.email));
            }
        }
    }
    let url = format!("{ISSUER}/api/accounts/authorize?{}", query(&params));
    Ok(Attempt {
        url,
        port,
        redirect,
        state,
        nonce,
        verifier,
        previous: options.previous,
        transport: options.transport,
        listener,
        used: AtomicBool::new(false),
    })
}

/// Reads a request's head, at most 16 KiB of it.
async fn head(socket: &mut TcpStream) -> Option<String> {
    let mut data = Vec::new();
    let mut buffer = [0; 2048];
    while !data.windows(4).any(|window| window == b"\r\n\r\n") {
        let n = socket.read(&mut buffer).await.ok().filter(|n| *n > 0)?;
        data.extend_from_slice(&buffer[..n]);
        if data.len() > 16 << 10 {
            return None;
        }
    }
    String::from_utf8(data).ok()
}

/// Answers one browser request. It returns the address when it is the
/// callback of the attempt with this state.
async fn serve(mut socket: TcpStream, state: &str) -> Option<String> {
    let head = timeout(Duration::from_secs(10), head(&mut socket))
        .await
        .ok()??;
    let mut words = head.lines().next()?.split(' ');
    let (method, target) = (words.next()?, words.next()?);
    let q = parse(target);
    let (status, kind, body, landed) = if method != "GET"
        || target.split(['?', '#']).next() != Some("/auth/callback")
    {
        ("404 Not Found", "text/plain; charset=utf-8", "", None)
    } else if first(&q, "state") != state
        || first(&q, "code").is_empty() && first(&q, "error").is_empty()
    {
        let body = "This callback does not match the active login. Return to the application and use its login link.\n";
        ("400 Bad Request", "text/plain; charset=utf-8", body, None)
    } else {
        let body = "<p>Callback received. You can close this tab and return to the application to check the sign-in result.</p>";
        (
            "200 OK",
            "text/html; charset=utf-8",
            body,
            Some(format!("http://127.0.0.1{target}")),
        )
    };
    let response = format!(
        "HTTP/1.1 {status}\r\ncontent-type: {kind}\r\ncontent-length: {}\r\nconnection: close\r\n\r\n{body}",
        body.len()
    );
    let _ = socket.write_all(response.as_bytes()).await;
    let _ = socket.shutdown().await;
    landed
}

enum Event {
    Accepted(std::io::Result<TcpStream>),
    Served(Option<String>),
}

impl Attempt {
    /// Serves the loopback listener until the browser returns with this
    /// attempt's state, and gives the address it landed on. The listener
    /// answers only while this is awaited, so race it against a pasted
    /// address rather than waiting for one after the other.
    pub async fn callback(&self) -> Result<String, Error> {
        let mut serving: Vec<Pin<Box<dyn Future<Output = Option<String>> + Send + '_>>> =
            Vec::new();
        loop {
            let event = poll_fn(|cx| {
                if serving.len() < 16 {
                    if let Poll::Ready(accepted) = self.listener.poll_accept(cx) {
                        return Poll::Ready(Event::Accepted(accepted.map(|(socket, _)| socket)));
                    }
                }
                for i in 0..serving.len() {
                    if let Poll::Ready(landed) = serving[i].as_mut().poll(cx) {
                        drop(serving.swap_remove(i));
                        return Poll::Ready(Event::Served(landed));
                    }
                }
                Poll::Pending
            })
            .await;
            match event {
                Event::Accepted(Ok(socket)) => serving.push(Box::pin(serve(socket, &self.state))),
                Event::Accepted(Err(_)) => return Err(failed("the callback listener stopped")),
                Event::Served(Some(address)) => return Ok(address),
                Event::Served(None) => {}
            }
        }
    }

    /// Completes the sign-in with the address the browser landed on, from
    /// [`Attempt::callback`] or pasted by the user. It exchanges the code,
    /// verifies the ID token and checks that plan access was granted. An
    /// attempt exchanges at most one code.
    pub async fn finish(&self, address: &str) -> Result<Account, Error> {
        let used = || Error::Callback("This attempt has already completed".into());
        if self.used.load(Ordering::SeqCst) {
            return Err(used());
        }
        let q = parse(address);
        let get = |key: &str| first(&q, key);
        let client = self
            .previous
            .as_ref()
            .map_or(get("client_id"), |previous| &previous.client_id);
        let correctable = |message: String| Err(Error::Callback(message));
        if get("state").is_empty() && openai_page(address) {
            return correctable(format!(
                "that is OpenAI's own page, where the sign-in isn't finished yet; approve there first. The address to paste starts with {}",
                self.redirect
            ));
        } else if get("state").is_empty() {
            return correctable("that address has no sign-in state; copy the full callback URL from the browser's address bar".into());
        } else if get("state") != self.state {
            return correctable(
                "that callback does not match this login; this login is still active, so use its link above and paste the complete callback URL".into(),
            );
        } else if get("error") == "access_denied" {
            return Err(failed(
                "the sign-in was declined, so this app can't use your ChatGPT plan",
            ));
        } else if !get("error").is_empty() {
            return Err(refused(
                "the sign-in failed".into(),
                0,
                get("error"),
                get("error_description"),
            ));
        } else if get("code").is_empty() {
            return correctable(
                "that address has no sign-in code; paste the whole address the browser landed on"
                    .into(),
            );
        } else if client.is_empty() || client == DYNAMIC {
            return Err(failed(
                "OpenAI didn't register this app; try signing in again",
            ));
        } else if self.previous.is_some()
            && !get("client_id").is_empty()
            && get("client_id") != client
        {
            return Err(failed(
                "the sign-in came back for a different registration; try again",
            ));
        }
        if self.used.swap(true, Ordering::SeqCst) {
            return Err(used());
        }
        let form = [
            ("grant_type", "authorization_code"),
            ("client_id", client),
            ("code", get("code")),
            ("code_verifier", &self.verifier),
            ("redirect_uri", &self.redirect),
            ("resource", RESOURCE),
        ];
        let granted = exchange(&self.transport, &form).await?;
        let id_token = granted.id_token.clone().unwrap_or_default();
        let (subject, email) =
            check_id_token(&self.transport, &id_token, client, &self.nonce).await?;
        if self
            .previous
            .as_ref()
            .is_some_and(|previous| previous.subject != subject)
        {
            return Err(failed(
                "that is a different ChatGPT account; sign out first to switch accounts",
            ));
        }
        let account = Account {
            client_id: client.to_string(),
            subject,
            email,
            id_token,
            expires_at: granted.expiry(),
            scopes: granted.scopes().unwrap_or_default(),
            access_token: granted.access_token.unwrap_or_default(),
            refresh_token: granted.refresh_token.unwrap_or_default(),
        };
        check_grant(&account)?;
        Ok(account)
    }
}

/// A token endpoint answer. A `None` field was absent, which differs from an
/// empty one: an empty refresh token replaces the stored one.
struct Tokens {
    access_token: Option<String>,
    refresh_token: Option<String>,
    id_token: Option<String>,
    scope: Option<String>,
    expires_in: Option<f64>,
}

impl Tokens {
    /// When the access token lapses, an hour from now unless OpenAI says otherwise.
    fn expiry(&self) -> u64 {
        now().saturating_add_signed((self.expires_in.unwrap_or(3600.0) * 1000.0) as i64)
    }

    fn scopes(&self) -> Option<Vec<String>> {
        Some(
            self.scope
                .as_ref()?
                .split_whitespace()
                .map(str::to_string)
                .collect(),
        )
    }
}

/// Decodes a JSON object. Its keys match exactly, as JWT and OAuth names are
/// case-sensitive.
fn fields(data: &[u8]) -> Option<Map<String, Value>> {
    match serde_json::from_slice(data) {
        Ok(Value::Object(fields)) => Some(fields),
        _ => None,
    }
}

fn text(fields: &Map<String, Value>, key: &str) -> Option<String> {
    fields.get(key)?.as_str().map(str::to_string)
}

/// Sends a request, with a form when one is given, and returns the status and
/// up to 1 MiB of the body. The whole exchange is bounded by `limit`.
async fn call(
    transport: &Option<Arc<dyn Transport>>,
    limit: Duration,
    address: &str,
    form: Option<&[(&str, &str)]>,
    bearer: &str,
) -> Result<(u16, Vec<u8>), Error> {
    let mut headers = Vec::new();
    if form.is_some() {
        headers.push((
            "content-type".to_string(),
            "application/x-www-form-urlencoded".to_string(),
        ));
    }
    if !bearer.is_empty() {
        headers.push(("authorization".to_string(), format!("Bearer {bearer}")));
    }
    let request = Request {
        method: if form.is_some() {
            Method::Post
        } else {
            Method::Get
        },
        url: address.to_string(),
        headers,
        body: form
            .map(|form| query(form).into_bytes())
            .unwrap_or_default(),
    };
    let network: &dyn Transport = &Network;
    let transport = transport.as_deref().unwrap_or(network);
    let run = async {
        let mut response = transport.send(request).await.ok()?;
        let mut body = Vec::new();
        while body.len() < 1 << 20 {
            match poll_fn(|cx| response.body.as_mut().poll_next(cx)).await {
                Some(chunk) => body.extend_from_slice(&chunk.ok()?),
                None => break,
            }
        }
        body.truncate(1 << 20);
        Some((response.status, body))
    };
    let host = address.split('/').nth(2).unwrap_or_default();
    timeout(limit, run)
        .await
        .ok()
        .flatten()
        .ok_or_else(|| failed(format!("cannot reach {host}")))
}

fn ok(status: u16) -> bool {
    (200..=299).contains(&status)
}

/// Posts a grant to the token endpoint.
async fn exchange(
    transport: &Option<Arc<dyn Transport>>,
    form: &[(&str, &str)],
) -> Result<Tokens, Error> {
    let address = format!("{ISSUER}/api/accounts/oauth/token");
    let (status, data) = call(transport, Duration::from_secs(30), &address, Some(form), "").await?;
    let answer = fields(&data);
    if !ok(status) {
        let answer = answer.unwrap_or_default();
        let action = if form.contains(&("grant_type", "refresh_token")) {
            "renewal"
        } else {
            "sign-in"
        };
        let (code, detail) = (
            text(&answer, "error").unwrap_or_default(),
            text(&answer, "error_description").unwrap_or_default(),
        );
        return Err(refused(
            format!("OpenAI refused the {action}: HTTP {status}"),
            status,
            &code,
            &detail,
        ));
    }
    let answer = answer.ok_or_else(|| failed("OpenAI's answer wasn't valid JSON"))?;
    Ok(Tokens {
        access_token: text(&answer, "access_token"),
        refresh_token: text(&answer, "refresh_token"),
        id_token: text(&answer, "id_token"),
        scope: text(&answer, "scope"),
        expires_in: answer.get("expires_in").and_then(Value::as_f64),
    })
}

/// Verifies the RS256 signature against the issuer's published keys, then
/// the issuer, audience, nonce and expiry. It returns the subject and the
/// email, if any.
async fn check_id_token(
    transport: &Option<Arc<dyn Transport>>,
    jwt: &str,
    client: &str,
    nonce: &str,
) -> Result<(String, String), Error> {
    let parts: Vec<&str> = jwt.split('.').collect();
    let [head, payload, signature] = parts.as_slice() else {
        return Err(failed("OpenAI's answer had no ID token"));
    };
    let invalid = || failed("the ID token didn't check out; try signing in again");
    let decoded = |part: &str| base64url_decode(part).ok_or_else(invalid);
    let signature = decoded(signature)?;
    let (header, claims) = (
        fields(&decoded(head)?).ok_or_else(invalid)?,
        fields(&decoded(payload)?).ok_or_else(invalid)?,
    );
    if header.get("alg").and_then(Value::as_str) != Some("RS256") {
        return Err(failed("the ID token isn't signed as expected"));
    }
    let address = format!("{ISSUER}/.well-known/jwks.json");
    let (status, data) = call(transport, Duration::from_secs(30), &address, None, "").await?;
    let published =
        fields(&data)
            .filter(|_| ok(status))
            .and_then(|mut keys| match keys.remove("keys") {
                Some(Value::Array(keys)) => Some(keys),
                _ => None,
            });
    let published = published.ok_or_else(|| failed("OpenAI's signing keys couldn't be read"))?;
    let jwk = published
        .iter()
        .filter_map(Value::as_object)
        .find(|key| key.get("kid") == header.get("kid"));
    let jwk =
        jwk.ok_or_else(|| failed("the ID token is signed with a key OpenAI doesn't publish"))?;
    let component = |name: &str| {
        text(jwk, name)
            .and_then(|encoded| base64url_decode(&encoded))
            .ok_or_else(invalid)
    };
    let (n, e) = (component("n")?, component("e")?);
    if jwk.get("kty").and_then(Value::as_str) != Some("RSA") || e.is_empty() || e.len() > 4 {
        return Err(invalid());
    }
    let signed = &jwt[..head.len() + 1 + payload.len()];
    let verified = RsaPublicKeyComponents { n, e }
        .verify(&RSA_PKCS1_2048_8192_SHA256, signed.as_bytes(), &signature)
        .is_ok();
    let named = match claims.get("aud") {
        Some(Value::Array(audience)) => audience.iter().any(|entry| entry.as_str() == Some(client)),
        audience => audience.and_then(Value::as_str) == Some(client),
    };
    let claim = |name: &str| claims.get(name).and_then(Value::as_str);
    let current = claims
        .get("exp")
        .and_then(Value::as_f64)
        .is_some_and(|expires| expires * 1000.0 > now() as f64);
    match claim("sub") {
        Some(subject)
            if verified
                && named
                && current
                && claim("iss") == Some(ISSUER)
                && claim("nonce") == Some(nonce) =>
        {
            Ok((
                subject.to_string(),
                claim("email").unwrap_or_default().to_string(),
            ))
        }
        _ => Err(invalid()),
    }
}

fn check_grant(account: &Account) -> Result<(), Error> {
    if !account.scopes.iter().any(|scope| scope == PLAN_SCOPE)
        || account.access_token.is_empty()
        || account.refresh_token.is_empty()
    {
        return Err(failed("ChatGPT plan access was not granted"));
    }
    Ok(())
}

/// Renews the access token. Call it under the caller's account lock and
/// persist the returned account before reusing it, because the refresh token
/// rotates. `None` uses the default transport.
pub async fn refresh(
    account: &Account,
    transport: Option<Arc<dyn Transport>>,
) -> Result<Account, Error> {
    if account.refresh_token.is_empty() {
        return Err(failed("ChatGPT sign-in is required"));
    }
    let form = [
        ("grant_type", "refresh_token"),
        ("client_id", account.client_id.as_str()),
        ("refresh_token", account.refresh_token.as_str()),
        ("resource", RESOURCE),
    ];
    let granted = exchange(&transport, &form).await?;
    let mut next = account.clone();
    next.expires_at = granted.expiry();
    if let Some(scopes) = granted.scopes() {
        next.scopes = scopes;
    }
    next.access_token = granted.access_token.unwrap_or_default();
    if let Some(token) = granted.refresh_token {
        next.refresh_token = token;
    }
    if let Some(token) = granted.id_token {
        next.id_token = token;
    }
    check_grant(&next)?;
    Ok(next)
}

/// Revokes the rotating refresh token, retrying server errors twice. It
/// reports whether OpenAI confirmed. The caller should discard its stored
/// tokens either way.
pub async fn revoke(account: &Account, transport: Option<Arc<dyn Transport>>) -> bool {
    if account.refresh_token.is_empty() {
        return true;
    }
    let form = [
        ("token", account.refresh_token.as_str()),
        ("token_type_hint", "refresh_token"),
        ("client_id", account.client_id.as_str()),
    ];
    let address = format!("{ISSUER}/api/accounts/oauth/revoke");
    for attempt in 0..3 {
        if attempt > 0 {
            tokio::time::sleep(Duration::from_millis(250 << attempt)).await;
        }
        match call(
            &transport,
            Duration::from_secs(15),
            &address,
            Some(&form),
            "",
        )
        .await
        {
            Ok((status, _)) if ok(status) => return true,
            Ok((status, _)) if status < 500 => return false,
            _ => {}
        }
    }
    false
}

/// One model the account may use.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Model {
    pub slug: String,
    pub name: String,
}

/// Lists the models visible to this account, in the service's order.
pub async fn models(
    access_token: &str,
    transport: Option<Arc<dyn Transport>>,
) -> Result<Vec<Model>, Error> {
    #[derive(Deserialize)]
    struct Listed {
        #[serde(default)]
        slug: String,
        #[serde(default)]
        visibility: String,
        display_name: Option<String>,
    }
    #[derive(Deserialize)]
    struct Body {
        #[serde(default)]
        models: Vec<Listed>,
    }
    let (status, data) = call(
        &transport,
        Duration::from_secs(30),
        "https://api.openai.com/v1/models",
        None,
        access_token,
    )
    .await?;
    if !ok(status) {
        return Err(refused(format!("HTTP {status}"), status, "", ""));
    }
    let body: Body = serde_json::from_slice(&data)
        .map_err(|_| failed("OpenAI's model list wasn't valid JSON"))?;
    let visible = body
        .models
        .into_iter()
        .filter(|model| model.visibility == "list");
    Ok(visible
        .map(|model| Model {
            name: model.display_name.unwrap_or_else(|| model.slug.clone()),
            slug: model.slug,
        })
        .collect())
}

#[cfg(test)]
mod tests;
