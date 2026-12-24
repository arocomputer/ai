use std::time::Duration;

use tokio::time::{Instant, timeout_at};

use crate::error::{Error, ProviderError, timed_out};
use crate::transport::http::{self, Method, Network, Transport};
use crate::transport::js;
use crate::transport::send::{Reader, credential, unreachable};
use crate::transport::url::trusted_url;
use crate::turn::{Endpoint, Key};

impl Endpoint {
    /// Reads one JSON document at `path`, such as `"/models"`, under the
    /// endpoint's base URL, and returns its text. Without a body it sends
    /// GET, and a body is posted as JSON. It applies the endpoint's key,
    /// response limit and timeouts, asks a key supplier to renew once on
    /// HTTP 401, and refuses redirects. Without a total timeout it stops
    /// after 30 seconds. Errors never quote the response.
    pub async fn fetch(&self, path: &str, body: Option<Vec<u8>>) -> Result<String, Error> {
        // Without the slash, path could extend the host name and send the key elsewhere.
        if !path.starts_with('/') {
            return Err(Error::config("path must start with a slash"));
        }
        let target = trusted_url(&self.base_url, path, self.key.anonymous())?;
        self.timeout.check()?;
        let limits = self.limits.resolved();
        let total = self.timeout.total.unwrap_or(Duration::from_secs(30));
        let network: &dyn Transport = &Network;
        let transport = self.transport.as_deref().unwrap_or(network);
        let run = async {
            let mut attempt = 0;
            loop {
                let key = credential(&self.key, attempt > 0).await?;
                let mut headers = vec![
                    ("accept".to_string(), "application/json".to_string()),
                    (
                        "user-agent".to_string(),
                        if self.app.is_empty() {
                            "arocomputer-ai".into()
                        } else {
                            self.app.clone()
                        },
                    ),
                ];
                if body.is_some() {
                    headers.push(("content-type".into(), "application/json".into()));
                }
                if !key.is_empty() {
                    headers.push(("authorization".into(), format!("Bearer {key}")));
                }
                let method = if body.is_some() {
                    Method::Post
                } else {
                    Method::Get
                };
                let deadline = self.timeout.first_byte.map(|limit| Instant::now() + limit);
                let sending = transport.send(http::Request {
                    method,
                    url: target.url.clone(),
                    headers,
                    body: body.clone().unwrap_or_default(),
                });
                let response = match deadline {
                    Some(deadline) => timeout_at(deadline, sending)
                        .await
                        .map_err(|_| timed_out("first_byte"))?,
                    None => sending.await,
                }
                .map_err(|error| unreachable(&target.host, error))?;
                let status = response.status;
                if !(200..=299).contains(&status) {
                    if status == 401 && attempt == 0 && matches!(self.key, Key::Supplied(_)) {
                        attempt += 1;
                        continue;
                    }
                    return Err(ProviderError::new(
                        format!("Document request failed with HTTP {status}"),
                        status,
                        "",
                    )
                    .into());
                }
                let (data, error) =
                    Reader::new(response.body, deadline, self.timeout.idle, limits, false, 0)
                        .all()
                        .await;
                match error {
                    Some(Error::Provider(mut failure)) if failure.code == "response_limit" => {
                        failure.message = "Document byte limit exceeded".into();
                        return Err(failure.into());
                    }
                    Some(error) => return Err(error),
                    None => {}
                }
                let text = String::from_utf8(data).ok();
                let document = text
                    .as_deref()
                    .map(|text| text.strip_prefix('\u{feff}').unwrap_or(text));
                return match document.filter(|document| js::parse(document).is_some()) {
                    Some(document) => Ok(document.to_string()),
                    None => {
                        Err(
                            ProviderError::new("Invalid document JSON", status, "invalid_json")
                                .into(),
                        )
                    }
                };
            }
        };
        timeout_at(Instant::now() + total, run)
            .await
            .unwrap_or(Err(Error::Deadline))
    }
}
