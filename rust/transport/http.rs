//! The seam between Ai and the network. Replace the transport to count a
//! budget, to record requests or to answer offline in a test.

use std::collections::VecDeque;
use std::fmt;
use std::future::Future;
use std::pin::Pin;
use std::sync::OnceLock;
use std::task::{Context, Poll};

use futures_core::Stream;

use crate::error::BoxError;
use crate::turn::BoxFuture;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
#[non_exhaustive]
pub enum Method {
    Get,
    Post,
}

/// One HTTP request, complete. Header names are lowercase, and nothing else is sent.
/// Its debug form leaves out header values and the body, which hold the key and the prompt.
#[derive(Clone)]
pub struct Request {
    pub method: Method,
    pub url: String,
    pub headers: Vec<(String, String)>,
    pub body: Vec<u8>,
}

impl Request {
    /// The value of a header, by its lowercase name.
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .iter()
            .find(|(key, _)| key.eq_ignore_ascii_case(name))
            .map(|(_, value)| value.as_str())
    }
}

impl fmt::Debug for Request {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let names: Vec<&str> = self.headers.iter().map(|(name, _)| name.as_str()).collect();
        f.debug_struct("Request")
            .field("method", &self.method)
            .field("url", &self.url)
            .field("headers", &names)
            .field("body", &format_args!("{} bytes", self.body.len()))
            .finish()
    }
}

/// A response body as it arrives. Dropping it must stop the transfer.
pub type Body = Pin<Box<dyn Stream<Item = Result<Vec<u8>, BoxError>> + Send>>;

pub struct Response {
    pub status: u16,
    pub headers: Vec<(String, String)>,
    pub body: Body,
}

impl Response {
    /// A response whose body arrives in one piece.
    pub fn new(status: u16, body: impl Into<Vec<u8>>) -> Response {
        Response::chunks(status, [body.into()])
    }

    /// A response whose body arrives in these pieces.
    pub fn chunks(status: u16, chunks: impl IntoIterator<Item = Vec<u8>>) -> Response {
        Response {
            status,
            headers: Vec::new(),
            body: Box::pin(Chunks(chunks.into_iter().collect())),
        }
    }

    /// Adds a header.
    pub fn with_header(mut self, name: impl Into<String>, value: impl Into<String>) -> Response {
        self.headers.push((name.into(), value.into()));
        self
    }

    /// The value of a header, whatever the case of its name.
    pub fn header(&self, name: &str) -> Option<&str> {
        self.headers
            .iter()
            .find(|(key, _)| key.eq_ignore_ascii_case(name))
            .map(|(_, value)| value.as_str())
    }
}

impl fmt::Debug for Response {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Response")
            .field("status", &self.status)
            .field("headers", &self.headers)
            .finish_non_exhaustive()
    }
}

struct Chunks(VecDeque<Vec<u8>>);

impl Stream for Chunks {
    type Item = Result<Vec<u8>, BoxError>;
    fn poll_next(mut self: Pin<&mut Self>, _: &mut Context<'_>) -> Poll<Option<Self::Item>> {
        Poll::Ready(self.0.pop_front().map(Ok))
    }
}

/// Sends one request and returns the response as soon as its headers arrive.
/// It must not follow redirects, and dropping the returned future or the
/// response body must cancel the request. A closure taking a [`Request`]
/// is a transport.
pub trait Transport: Send + Sync {
    fn send(&self, request: Request) -> BoxFuture<'_, Result<Response, BoxError>>;
}

impl<F, Fut> Transport for F
where
    F: Fn(Request) -> Fut + Send + Sync,
    Fut: Future<Output = Result<Response, BoxError>> + Send + 'static,
{
    fn send(&self, request: Request) -> BoxFuture<'_, Result<Response, BoxError>> {
        Box::pin(self(request))
    }
}

impl fmt::Debug for dyn Transport + '_ {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("Transport")
    }
}

/// The transport a client uses when it is given none: one shared HTTP client
/// that follows no redirects and sets no deadlines of its own.
pub(crate) struct Network;

fn client() -> Result<&'static reqwest::Client, BoxError> {
    static CLIENT: OnceLock<Result<reqwest::Client, String>> = OnceLock::new();
    CLIENT
        .get_or_init(|| {
            reqwest::Client::builder()
                .redirect(reqwest::redirect::Policy::none())
                .build()
                .map_err(|error| error.to_string())
        })
        .as_ref()
        .map_err(|message| message.clone().into())
}

impl Transport for Network {
    fn send(&self, request: Request) -> BoxFuture<'_, Result<Response, BoxError>> {
        Box::pin(async move {
            let method = match request.method {
                Method::Get => reqwest::Method::GET,
                Method::Post => reqwest::Method::POST,
            };
            let mut builder = client()?.request(method, &request.url);
            for (name, value) in &request.headers {
                builder = builder.header(name, value);
            }
            if request.method == Method::Post {
                builder = builder.body(request.body);
            }
            let response = builder.send().await?;
            let headers = response
                .headers()
                .iter()
                .filter_map(|(name, value)| {
                    Some((name.as_str().to_string(), value.to_str().ok()?.to_string()))
                })
                .collect();
            Ok(Response {
                status: response.status().as_u16(),
                headers,
                body: Box::pin(Received::Idle(response)),
            })
        })
    }
}

type Reading = Pin<
    Box<dyn Future<Output = (reqwest::Response, Result<Option<Vec<u8>>, reqwest::Error>)> + Send>,
>;

/// A network body read one chunk at a time.
enum Received {
    Idle(reqwest::Response),
    Reading(Reading),
    Done,
}

impl Stream for Received {
    type Item = Result<Vec<u8>, BoxError>;
    fn poll_next(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Option<Self::Item>> {
        loop {
            match std::mem::replace(&mut *self, Received::Done) {
                Received::Done => return Poll::Ready(None),
                Received::Idle(mut response) => {
                    *self = Received::Reading(Box::pin(async move {
                        let chunk = response
                            .chunk()
                            .await
                            .map(|chunk| chunk.map(|bytes| bytes.to_vec()));
                        (response, chunk)
                    }));
                }
                Received::Reading(mut reading) => match reading.as_mut().poll(cx) {
                    Poll::Pending => {
                        *self = Received::Reading(reading);
                        return Poll::Pending;
                    }
                    Poll::Ready((response, Ok(Some(chunk)))) => {
                        *self = Received::Idle(response);
                        return Poll::Ready(Some(Ok(chunk)));
                    }
                    Poll::Ready((_, Ok(None))) => return Poll::Ready(None),
                    Poll::Ready((_, Err(error))) => return Poll::Ready(Some(Err(error.into()))),
                },
            }
        }
    }
}
