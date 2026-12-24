//! Lets a user authorize an OpenRouter API key for your application.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use serde_json::json;

use super::oauth::{challenge, first, parse_query, query, random};
use crate::error::{Error, ProviderError};
use crate::transport::http::Transport;
use crate::transport::js;
use crate::transport::url::parts;
use crate::turn::{Endpoint, Limits};

/// Configures one sign-in. Leave `callback_url` empty when the user will
/// paste the authorization code. `label` names the key in OpenRouter.
#[derive(Clone, Debug, Default)]
pub struct Options {
    pub callback_url: String,
    pub label: String,
    /// Replaces the default HTTP client.
    pub transport: Option<Arc<dyn Transport>>,
}

/// One PKCE attempt. Open `url` in a browser, then pass [`Attempt::finish`]
/// the address the browser came back to, or the pasted code.
#[derive(Debug)]
pub struct Attempt {
    pub url: String,
    callback: Option<Address>,
    state: String,
    verifier: String,
    transport: Option<Arc<dyn Transport>>,
    used: AtomicBool,
}

/// Where a callback lands: the parts of its URL that must match.
#[derive(Debug, PartialEq)]
struct Address {
    scheme: String,
    /// The host and port.
    host: String,
    /// As written, percent-encoded. Never empty.
    path: String,
}

/// Splits a callback address into what must match, its query and its
/// fragment. `None` when it names no host or carries credentials.
fn address(raw: &str) -> Option<(Address, &str, &str)> {
    let url = parts(raw)?;
    let (rest, fragment) = url.path.split_once('#').unwrap_or((url.path, ""));
    let (path, query) = rest.split_once('?').unwrap_or((rest, ""));
    if url.hostname.is_empty()
        || url.authority.contains('@')
        || raw.chars().any(|c| c.is_whitespace() || c.is_control())
    {
        return None;
    }
    let path = if path.is_empty() { "/" } else { path };
    Some((
        Address {
            scheme: url.scheme,
            host: url.authority.to_string(),
            path: path.to_string(),
        },
        query,
        fragment,
    ))
}

/// Starts one OpenRouter PKCE exchange. The callback must be a plain HTTPS or
/// `http://localhost` URL, without query, fragment or credentials.
pub fn begin(options: Options) -> Result<Attempt, Error> {
    let (state, verifier) = (random(32), random(32));
    let code_challenge = challenge(&verifier);
    let mut pairs = vec![
        ("code_challenge", code_challenge.as_str()),
        ("code_challenge_method", "S256"),
    ];
    let callback = match options.callback_url.as_str() {
        "" => None,
        raw => {
            let invalid = || Error::config("expected a plain HTTPS or localhost callback URL");
            let (parsed, _, _) = address(raw)
                .filter(|_| !raw.contains(['?', '#']))
                .ok_or_else(invalid)?;
            let local = parsed.scheme == "http"
                && parts(raw).is_some_and(|url| url.hostname == "localhost");
            if parsed.scheme != "https" && !local {
                return Err(invalid());
            }
            Some(parsed)
        }
    };
    let callback_url = callback
        .as_ref()
        .map(|to| format!("{}://{}{}", to.scheme, to.host, to.path));
    if let Some(callback_url) = &callback_url {
        pairs.push(("callback_url", callback_url));
        pairs.push(("state", &state));
    }
    if !options.label.is_empty() {
        pairs.push(("key_label", &options.label));
    }
    let url = format!("https://openrouter.ai/auth?{}", query(&pairs));
    Ok(Attempt {
        url,
        callback,
        state,
        verifier,
        transport: options.transport,
        used: AtomicBool::new(false),
    })
}

impl Attempt {
    /// Reads the authorization code out of the address the browser returned
    /// to, which must be this attempt's callback and carry its state.
    fn returned(&self, callback: &Address, input: &str) -> Option<String> {
        let (returned, query, fragment) = address(input)?;
        let (params, clean) = parse_query(query);
        let values = |key: &str| -> Vec<&str> {
            params
                .iter()
                .filter(|(name, _)| name == key)
                .map(|(_, value)| value.as_str())
                .collect()
        };
        let matches = returned.scheme == callback.scheme
            && returned.host.eq_ignore_ascii_case(&callback.host)
            && returned.path == callback.path;
        if !matches
            || !clean
            || !fragment.is_empty()
            || !values("error").is_empty()
            || values("state") != [self.state.as_str()]
            || values("code").len() != 1
        {
            return None;
        }
        Some(first(&params, "code").to_string())
    }

    /// Exchanges the authorization code for an API key. With a callback URL,
    /// `input` is the full address the browser returned to and must carry
    /// this attempt's state. An attempt exchanges at most one code.
    pub async fn finish(&self, input: &str) -> Result<String, Error> {
        let used = || Error::config("sign-in attempt already used");
        if self.used.load(Ordering::SeqCst) {
            return Err(used());
        }
        let mut code = js::trim(input).to_string();
        if let Some(callback) = &self.callback {
            code = self
                .returned(callback, &code)
                .ok_or_else(|| Error::config("invalid OpenRouter callback"))?;
        }
        if code.is_empty() || code.chars().any(char::is_whitespace) {
            return Err(Error::config("expected an authorization code"));
        }
        if self.used.swap(true, Ordering::SeqCst) {
            return Err(used());
        }
        let body =
            json!({"code": code, "code_verifier": self.verifier, "code_challenge_method": "S256"});
        let endpoint = Endpoint {
            base_url: "https://openrouter.ai/api/v1".into(),
            limits: Limits {
                response: 64 << 10,
                ..Default::default()
            },
            transport: self.transport.clone(),
            ..Default::default()
        };
        let data = endpoint
            .fetch("/auth/keys", Some(body.to_string().into_bytes()))
            .await?;
        let issued = js::parse(&data).unwrap_or(js::Value::Null);
        match issued.at("key").str().filter(|key| !js::blank(key)) {
            Some(key) => Ok(key.to_string()),
            None => Err(ProviderError::new("Missing OpenRouter key", 200, "missing_key").into()),
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Mutex;

    use super::*;
    use crate::error::BoxError;
    use crate::transport::http::{Method, Request, Response};

    fn link(attempt: &Attempt) -> Vec<(String, String)> {
        parse_query(attempt.url.split_once('?').unwrap().1).0
    }

    #[tokio::test]
    async fn ties_the_callback_verifier_and_one_exchange_to_an_attempt() {
        let sent = Arc::new(Mutex::new(Vec::new()));
        let sink = sent.clone();
        let transport: Arc<dyn Transport> = Arc::new(move |request: Request| {
            sink.lock().unwrap().push(request);
            async { Ok::<_, BoxError>(Response::new(200, r#"{"key":"issued"}"#)) }
        });
        let options = Options {
            callback_url: "http://localhost:5678/login".into(),
            label: "Reader".into(),
            transport: Some(transport),
        };
        let attempt = begin(options).unwrap();
        let query = link(&attempt);
        assert_eq!(
            (first(&query, "callback_url"), first(&query, "key_label")),
            ("http://localhost:5678/login", "Reader")
        );
        let address = format!(
            "http://localhost:5678/login?code=demo&state={}",
            first(&query, "state")
        );
        let bad = [
            format!("{address}x"),
            format!("{address}&code=other"),
            address.replacen("/login", "/wrong", 1),
            format!("{address}&error=denied"),
            format!("{address}#x"),
            address.replacen("localhost", "me@localhost", 1),
            "demo".to_string(),
        ];
        for bad in bad {
            let error = attempt.finish(&bad).await.unwrap_err();
            assert!(
                error.to_string().contains("callback"),
                "accepted {bad}: {error}"
            );
        }
        assert!(
            sent.lock().unwrap().is_empty(),
            "a rejected callback reached the network"
        );
        assert_eq!(
            attempt.finish(&format!(" {address}\n")).await.unwrap(),
            "issued"
        );
        assert!(
            attempt
                .finish(&address)
                .await
                .unwrap_err()
                .to_string()
                .contains("already used")
        );
        let sent = sent.lock().unwrap();
        let body: serde_json::Value = serde_json::from_slice(&sent[0].body).unwrap();
        let verifier = body["code_verifier"].as_str().unwrap();
        assert_eq!(
            (sent.len(), sent[0].method, sent[0].url.as_str()),
            (1, Method::Post, "https://openrouter.ai/api/v1/auth/keys")
        );
        assert_eq!(
            (&body["code"], &body["code_challenge_method"]),
            (&json!("demo"), &json!("S256"))
        );
        assert!(
            challenge(verifier) == first(&query, "code_challenge")
                && !attempt.url.contains(verifier)
        );
    }

    #[tokio::test]
    async fn pasted_codes_and_callback_rules() {
        let transport: Arc<dyn Transport> =
            Arc::new(|_: Request| async { Ok::<_, BoxError>(Response::new(403, "sensitive")) });
        let attempt = begin(Options {
            transport: Some(transport),
            ..Default::default()
        })
        .unwrap();
        let query = link(&attempt);
        assert!(
            first(&query, "callback_url").is_empty() && first(&query, "state").is_empty(),
            "{}",
            attempt.url
        );
        assert!(
            attempt
                .finish("two words")
                .await
                .unwrap_err()
                .to_string()
                .contains("authorization code")
        );
        assert_eq!(
            attempt.finish("code").await.unwrap_err().to_string(),
            "Document request failed with HTTP 403"
        );
        for bad in [
            "http://example.invalid/login",
            "https://example.invalid/login?x=1",
            "https://example.invalid/#x",
            "https://me@example.invalid/",
            "ftp://localhost/",
            "login",
        ] {
            assert!(
                begin(Options {
                    callback_url: bad.into(),
                    ..Default::default()
                })
                .is_err(),
                "accepted callback {bad}"
            );
        }
        // An escaped path stays as written, and a bare host gets its slash.
        let attempt = begin(Options {
            callback_url: "https://example.invalid/auth%20done".into(),
            ..Default::default()
        })
        .unwrap();
        assert!(
            attempt
                .url
                .contains("callback_url=https%3A%2F%2Fexample.invalid%2Fauth%2520done&"),
            "{}",
            attempt.url
        );
        let attempt = begin(Options {
            callback_url: "https://example.invalid".into(),
            ..Default::default()
        })
        .unwrap();
        assert_eq!(
            first(&link(&attempt), "callback_url"),
            "https://example.invalid/"
        );
    }
}
