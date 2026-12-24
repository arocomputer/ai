//! Checks provider access without running inference or storing keys.

use std::fmt;
use std::future::poll_fn;
use std::time::Duration;

use serde_json::Value;

use crate::transport::http::{Method, Network, Request, Response, Transport};

/// Why a key could not be verified.
#[derive(Clone, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub enum VerifyError {
    /// There is no known protected check for this provider.
    Unsupported,
    /// The provider rejected the key with HTTP 401.
    Rejected,
    /// The check could not be completed, or the key is valid but unusable.
    /// The message never quotes the response.
    Failed(String),
}

impl fmt::Display for VerifyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            VerifyError::Unsupported => "no protected credential check available",
            VerifyError::Rejected => "provider rejected the key (401)",
            VerifyError::Failed(message) => message,
        })
    }
}

impl std::error::Error for VerifyError {}

fn failed(message: impl Into<String>) -> VerifyError {
    VerifyError::Failed(message.into())
}

fn endpoint(provider: &str) -> Option<&'static str> {
    Some(match provider {
        "openai" => "https://api.openai.com/v1/models",
        "anthropic" => "https://api.anthropic.com/v1/models",
        "google" => "https://generativelanguage.googleapis.com/v1beta/models",
        "deepseek" => "https://api.deepseek.com/models",
        "xai" => "https://api.x.ai/v1/models",
        "mistral" => "https://api.mistral.ai/v1/models",
        "openrouter" => "https://openrouter.ai/api/v1/key",
        "opencode-go" => "https://opencode.ai/inference/go/v1/usage",
        _ => return None,
    })
}

/// Checks a key at a fixed provider URL. Success does not imply that a
/// particular model is accessible or that the account can pay for a request.
/// It gives up after 15 seconds.
pub async fn verify(provider: &str, key: &str) -> Result<(), VerifyError> {
    check(provider, key, &Network).await
}

async fn check(provider: &str, key: &str, transport: &dyn Transport) -> Result<(), VerifyError> {
    let url = endpoint(provider).ok_or(VerifyError::Unsupported)?;
    if key.is_empty() || key.len() > 8192 || !key.bytes().all(|byte| (b'!'..=b'~').contains(&byte))
    {
        return Err(failed("invalid API key"));
    }
    let unreachable = || failed("could not reach provider");
    let run = async {
        let mut headers = Vec::new();
        if provider == "anthropic" {
            headers.push(("anthropic-version".to_string(), "2023-06-01".to_string()));
        }
        let request = |headers: &[(String, String)]| Request {
            method: Method::Get,
            url: url.to_string(),
            headers: headers.to_vec(),
            body: Vec::new(),
        };
        // Public model lists can return identical results for every key.
        if provider != "openrouter" && provider != "opencode-go" {
            match transport
                .send(request(&headers))
                .await
                .map_err(|_| unreachable())?
                .status
            {
                401 | 403 => {}
                200 => return Err(VerifyError::Unsupported),
                status => {
                    return Err(failed(format!(
                        "could not establish that the model list requires a key (HTTP {status})"
                    )));
                }
            }
        }
        headers.push(match provider {
            "anthropic" => ("x-api-key".to_string(), key.to_string()),
            "google" => ("x-goog-api-key".to_string(), key.to_string()),
            _ => ("authorization".to_string(), format!("Bearer {key}")),
        });
        let response = transport
            .send(request(&headers))
            .await
            .map_err(|_| unreachable())?;
        match response.status {
            200 => {}
            401 => return Err(VerifyError::Rejected),
            403 => return Err(failed("access denied (403). Check permissions and plan")),
            429 => return Err(failed("provider rate limit (429). Try again later")),
            status => return Err(failed(format!("could not verify access (HTTP {status})"))),
        }
        let body = read(response)
            .await
            .ok_or_else(|| failed("could not read verification response"))?;
        validate(provider, &body)
    };
    tokio::time::timeout(Duration::from_secs(15), run)
        .await
        .unwrap_or_else(|_| Err(unreachable()))
}

/// Reads a body of at most 2 MiB.
async fn read(mut response: Response) -> Option<Vec<u8>> {
    let mut body = Vec::new();
    while let Some(chunk) = poll_fn(|cx| response.body.as_mut().poll_next(cx)).await {
        body.extend_from_slice(&chunk.ok()?);
        if body.len() > 2 << 20 {
            return None;
        }
    }
    Some(body)
}

fn validate(provider: &str, body: &[u8]) -> Result<(), VerifyError> {
    let invalid = || failed("unexpected verification response");
    let result: Value = serde_json::from_slice(body).map_err(|_| invalid())?;
    let named = |list: &str, field: &str| {
        result[list][0][field]
            .as_str()
            .is_some_and(|name| !name.trim().is_empty())
    };
    match provider {
        "opencode-go" => return usage(&result),
        "openrouter" => {
            if !result["data"]["usage"]
                .as_f64()
                .is_some_and(|usage| usage >= 0.0)
            {
                return Err(invalid());
            }
            if result["data"]["limit_remaining"]
                .as_f64()
                .is_some_and(|left| left <= 0.0)
            {
                return Err(failed(
                    "OpenRouter accepted the key, but its limit is exhausted",
                ));
            }
        }
        "google" if !named("models", "name") => return Err(invalid()),
        "google" => {}
        _ if !named("data", "id") => return Err(invalid()),
        _ => {}
    }
    Ok(())
}

/// Whether `text` is an RFC 3339 time, such as 2027-02-01T00:00:00Z. It checks
/// each field's range but not the length of the month.
pub(crate) fn timestamp(text: &str) -> bool {
    let bytes = text.as_bytes();
    let shaped = |part: &[u8], shape: &str| {
        part.len() == shape.len()
            && part.iter().zip(shape.bytes()).all(|(byte, want)| {
                if want == b'0' {
                    byte.is_ascii_digit()
                } else {
                    *byte == want
                }
            })
    };
    if bytes.len() < 20 || !shaped(&bytes[..19], "0000-00-00T00:00:00") {
        return false;
    }
    let field = |at: usize| (bytes[at] - b'0') * 10 + bytes[at + 1] - b'0';
    let clock = |at: usize| field(at) <= 23 && field(at + 3) <= 59;
    if !(1..=12).contains(&field(5))
        || !(1..=31).contains(&field(8))
        || !clock(11)
        || field(17) > 59
    {
        return false;
    }
    let mut rest = &bytes[19..];
    if let [b'.', fraction @ ..] = rest {
        let digits = fraction
            .iter()
            .take_while(|byte| byte.is_ascii_digit())
            .count();
        if digits == 0 {
            return false;
        }
        rest = &fraction[digits..];
    }
    rest == b"Z"
        || ((shaped(rest, "+00:00") || shaped(rest, "-00:00"))
            && (rest[1] - b'0') * 10 + rest[2] - b'0' <= 23
            && (rest[4] - b'0') * 10 + rest[5] - b'0' <= 59)
}

fn usage(payload: &Value) -> Result<(), VerifyError> {
    let invalid = || failed("unexpected OpenCode Go usage response");
    for name in ["rolling", "weekly", "monthly"] {
        let meter = &payload["usage"][name];
        let resets = meter["resetsAt"]
            .as_str()
            .filter(|resets| timestamp(resets))
            .ok_or_else(invalid)?;
        if !meter["percent"]
            .as_u64()
            .is_some_and(|percent| percent <= 100)
        {
            return Err(invalid());
        }
        match meter["status"].as_str() {
            Some("ok") => {}
            Some("rate-limited") => {
                return Err(failed(format!(
                    "OpenCode accepted the key, but the {name} window is rate-limited until {resets}"
                )));
            }
            _ => return Err(invalid()),
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;
    use crate::error::BoxError;

    #[tokio::test]
    async fn the_opencode_go_check_reads_every_usage_window() {
        let meter = r#"{"status":"ok","percent":20,"resetsAt":"2027-02-01T00:00:00Z"}"#;
        let full =
            format!(r#"{{"usage":{{"rolling":{meter},"weekly":{meter},"monthly":{meter}}}}}"#);
        let limited = full.replacen("\"ok\"", "\"rate-limited\"", 1);
        let cases = [
            (200, full.as_str(), ""),
            (200, r#"{"usage":{}}"#, "unexpected"),
            (200, limited.as_str(), "rolling window"),
            (401, "private", "401"),
            (403, "private", "403"),
            (429, "private", "429"),
            (307, "private", "307"),
        ];
        for (status, body, want) in cases {
            let calls = AtomicUsize::new(0);
            let transport = |request: Request| {
                calls.fetch_add(1, Ordering::SeqCst);
                assert_eq!(request.method, Method::Get);
                assert_eq!(
                    (request.url.as_str(), request.header("authorization")),
                    (
                        "https://opencode.ai/inference/go/v1/usage",
                        Some("Bearer synthetic")
                    )
                );
                assert!(request.body.is_empty());
                let response =
                    Response::new(status, body).with_header("location", "https://example.invalid/");
                async move { Ok::<_, BoxError>(response) }
            };
            let message = check("opencode-go", "synthetic", &transport)
                .await
                .err()
                .map(|error| error.to_string())
                .unwrap_or_default();
            assert_eq!(calls.load(Ordering::SeqCst), 1);
            assert!(
                message.is_empty() == want.is_empty()
                    && message.contains(want)
                    && !message.contains("private"),
                "{status}: {message}"
            );
        }
    }

    #[tokio::test]
    async fn a_key_is_sent_only_after_the_list_proves_protected() {
        for id in [
            "anthropic",
            "google",
            "openai",
            "deepseek",
            "xai",
            "mistral",
            "openrouter",
        ] {
            let calls = AtomicUsize::new(0);
            let transport = |request: Request| {
                let call = calls.fetch_add(1, Ordering::SeqCst);
                assert!(
                    request.url.starts_with("https://")
                        && !request.url.contains('?')
                        && request.body.is_empty(),
                    "{id}"
                );
                let (header, want, reply) = match id {
                    "google" => (
                        "x-goog-api-key",
                        "fixture",
                        r#"{"models":[{"name":"models/model"}]}"#,
                    ),
                    "anthropic" => ("x-api-key", "fixture", r#"{"data":[{"id":"model"}]}"#),
                    "openrouter" => (
                        "authorization",
                        "Bearer fixture",
                        r#"{"data":{"usage":0,"limit_remaining":null}}"#,
                    ),
                    _ => (
                        "authorization",
                        "Bearer fixture",
                        r#"{"data":[{"id":"model"}]}"#,
                    ),
                };
                assert_eq!(
                    request.header("anthropic-version").is_some(),
                    id == "anthropic"
                );
                let response = if call == 0 && id != "openrouter" {
                    assert!(
                        !format!("{:?}", request.headers).contains("fixture"),
                        "{id}: authenticated control request"
                    );
                    Response::new(403, "")
                } else {
                    assert_eq!(request.header(header), Some(want), "{id}");
                    Response::new(200, reply)
                };
                async move { Ok::<_, BoxError>(response) }
            };
            assert_eq!(check(id, "fixture", &transport).await, Ok(()), "{id}");
        }
    }

    #[tokio::test]
    async fn an_unverified_key_says_why_without_quoting_the_response() {
        let cases = [
            ("custom", "fixture", 0, 0, 0, Some(VerifyError::Unsupported)),
            ("openai", "invalid key", 0, 0, 0, None),
            (
                "openai",
                "fixture",
                200,
                0,
                1,
                Some(VerifyError::Unsupported),
            ),
            (
                "openai",
                "fixture",
                401,
                401,
                2,
                Some(VerifyError::Rejected),
            ),
            ("openai", "fixture", 401, 200, 2, None),
            ("openrouter", "fixture", 0, 200, 1, None),
        ];
        for (provider, key, control, status, expected, want) in cases {
            let calls = AtomicUsize::new(0);
            let transport = |_: Request| {
                let first = calls.fetch_add(1, Ordering::SeqCst) == 0;
                let response = if first && control != 0 {
                    Response::new(control, r#"{"data":[{"id":"model"}]}"#)
                } else {
                    Response::new(status, r#"{"error":"fixture"}"#)
                };
                async move { Ok::<_, BoxError>(response) }
            };
            let error = check(provider, key, &transport).await.expect_err(provider);
            assert_eq!(calls.load(Ordering::SeqCst), expected, "{provider} {key}");
            assert!(
                !error.to_string().contains("fixture") && want.is_none_or(|want| want == error),
                "{provider} {key}: {error}"
            );
        }
    }

    #[test]
    fn a_reset_time_must_be_a_timestamp() {
        for (text, valid) in [
            ("2027-02-01T00:00:00Z", true),
            ("2027-02-01T00:00:00.5+02:00", true),
            ("soon", false),
            ("2027-02-01T00:00:00", false),
            ("2027-02-01T00:00:00.Z", false),
            ("2027-13-01T00:00:00Z", false),
            ("2027-02-00T00:00:00Z", false),
            ("2027-02-01T24:00:00Z", false),
            ("2027-02-01T00:00:60Z", false),
            ("2027-02-01T00:00:00+24:00", false),
        ] {
            assert_eq!(timestamp(text), valid, "{text}");
        }
    }
}
