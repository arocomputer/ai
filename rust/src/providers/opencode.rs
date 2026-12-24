//! Reads what is left of an OpenCode Go subscription.

use std::sync::Arc;

use serde::{Deserialize, Serialize};

use crate::client::connect::go_key;
use crate::credentials::timestamp;
use crate::error::{Error, ProviderError};
use crate::transport::http::Transport;
use crate::transport::js;
use crate::turn::{Endpoint, Key, Limits};

/// One usage window.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Meter {
    /// `"ok"` or `"rate-limited"`.
    pub status: String,
    /// Percent of the window used, from 0 to 100.
    pub percent: u8,
    /// The RFC 3339 time the window resets, as the service sent it.
    #[serde(rename = "resetsAt")]
    pub resets_at: String,
}

/// The three usage windows of a subscription.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Windows {
    pub rolling: Meter,
    pub weekly: Meter,
    pub monthly: Meter,
}

/// Reads the subscriber's three usage windows. A key supplier is asked to
/// renew once on HTTP 401. `None` uses the default transport. The request is
/// limited to 30 seconds.
pub async fn usage(key: Key, transport: Option<Arc<dyn Transport>>) -> Result<Windows, Error> {
    let key = match &key {
        Key::None => return Err(Error::config("missing OpenCode Go key")),
        Key::Fixed(fixed) => go_key(fixed)
            .map(|_| key)
            .map_err(|error| Error::config(error.to_string()))?,
        Key::Supplied(_) => key.checked(go_key),
    };
    let endpoint = Endpoint {
        base_url: "https://opencode.ai/inference/go/v1".into(),
        key,
        limits: Limits {
            response: 64 << 10,
            ..Default::default()
        },
        transport,
        ..Default::default()
    };
    let data = endpoint.fetch("/usage", None).await?;
    let document = js::parse(&data).unwrap_or(js::Value::Null);
    let meter = |name: &str| {
        let m = document.at("usage").at(name);
        let status = m
            .at("status")
            .str()
            .filter(|status| matches!(*status, "ok" | "rate-limited"))?;
        let percent = m.at("percent").index().filter(|percent| *percent <= 100)?;
        let resets = m.at("resetsAt").str().filter(|resets| timestamp(resets))?;
        Some(Meter {
            status: status.into(),
            percent: percent as u8,
            resets_at: resets.into(),
        })
    };
    match (meter("rolling"), meter("weekly"), meter("monthly")) {
        (Some(rolling), Some(weekly), Some(monthly)) => Ok(Windows {
            rolling,
            weekly,
            monthly,
        }),
        _ => Err(ProviderError::new("Invalid OpenCode Go usage", 200, "invalid_usage").into()),
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Mutex;

    use super::*;
    use crate::error::BoxError;
    use crate::transport::http::{Request, Response};

    const BODY: &str = r#"{"usage":{"rolling":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"},"weekly":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"},"monthly":{"status":"rate-limited","percent":100,"resetsAt":"2027-02-01T12:00:00Z"}}}"#;

    fn serve(body: String) -> Option<Arc<dyn Transport>> {
        Some(Arc::new(move |request: Request| {
            assert_eq!(
                (request.url.as_str(), request.header("authorization")),
                (
                    "https://opencode.ai/inference/go/v1/usage",
                    Some("Bearer test")
                )
            );
            let response = Response::new(200, body.clone());
            async move { Ok::<_, BoxError>(response) }
        }))
    }

    #[tokio::test]
    async fn usage_reports_three_windows_or_fails() {
        let windows = usage("test".into(), serve(BODY.into())).await.unwrap();
        assert_eq!(
            windows.rolling,
            Meter {
                status: "ok".into(),
                percent: 5,
                resets_at: "2027-02-01T12:00:00Z".into()
            }
        );
        assert_eq!(
            (windows.monthly.status.as_str(), windows.monthly.percent),
            ("rate-limited", 100)
        );
        // Any spelling of a whole number is one.
        assert_eq!(
            usage(
                "test".into(),
                serve(BODY.replace("\"percent\":5", "\"percent\":5e0"))
            )
            .await
            .unwrap()
            .weekly
            .percent,
            5
        );
        let bad = [
            r#"{"usage":{"rolling":{"status":"ok","percent":5,"resetsAt":"2027-02-01T12:00:00Z"}}}"#.to_string(),
            BODY.replacen("\"percent\":5", "\"percent\":5.5", 1),
            BODY.replacen("\"percent\":100", "\"percent\":101", 1),
            BODY.replacen("\"status\":\"ok\"", "\"status\":\"fine\"", 1),
            BODY.replacen("\"2027-02-01T12:00:00Z\"", "\"soon\"", 1),
            "[]".to_string(),
        ];
        for body in bad {
            assert!(
                usage("test".into(), serve(body.clone())).await.is_err(),
                "accepted {body}"
            );
        }
    }

    #[tokio::test]
    async fn usage_renews_once_and_checks_the_key_first() {
        let seen = Arc::new(Mutex::new(Vec::new()));
        let sink = seen.clone();
        let transport: Option<Arc<dyn Transport>> = Some(Arc::new(move |request: Request| {
            sink.lock()
                .unwrap()
                .push(request.header("authorization").unwrap().to_string());
            async { Ok::<_, BoxError>(Response::new(401, "private")) }
        }));
        let key = Key::supply(|renew| async move {
            Ok(if renew { "changed" } else { "original" }.to_string())
        });
        let error = usage(key, transport.clone()).await.unwrap_err();
        assert_eq!(
            (error.status(), seen.lock().unwrap().join(",").as_str()),
            (401, "Bearer original,Bearer changed")
        );
        for key in [
            Key::None,
            " ".into(),
            "two words".into(),
            Key::supply(|_| async { Ok(String::new()) }),
        ] {
            assert!(usage(key, transport.clone()).await.is_err());
            assert_eq!(
                seen.lock().unwrap().len(),
                2,
                "a malformed key reached the network"
            );
        }
    }
}
