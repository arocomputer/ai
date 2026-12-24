use std::future::poll_fn;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll};

use futures_core::Stream;

use crate::error::Error;
use crate::turn::{BoxFuture, Callback, Reply};

/// Provisional text, or the validated turn that ends the stream.
#[derive(Clone, Debug, PartialEq)]
pub enum StreamEvent {
    /// Text as it arrives. Text not read yet is joined into one event.
    Text(String),
    /// The validated turn. Only this carries tool calls.
    Reply(Box<Reply>),
}

/// One turn in progress. It yields text as it arrives and then the reply, or
/// the failure as its last item. Dropping it cancels the request. It starts
/// no task of its own, so nothing happens until it is polled.
pub struct ReplyStream {
    turn: Option<BoxFuture<'static, Result<Reply, Error>>>,
    unread: Arc<Mutex<String>>,
    settled: Option<Result<Reply, Error>>,
}

impl ReplyStream {
    pub(crate) fn new(
        start: impl FnOnce(Callback<str>) -> BoxFuture<'static, Result<Reply, Error>>,
    ) -> ReplyStream {
        let unread = Arc::new(Mutex::new(String::new()));
        let sink = unread.clone();
        let on_text = Callback::new(move |delta: &str| {
            sink.lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner())
                .push_str(delta)
        });
        ReplyStream {
            turn: Some(start(on_text)),
            unread,
            settled: None,
        }
    }

    /// Waits for the next event. Returns `None` after the reply or the failure.
    pub async fn next(&mut self) -> Option<Result<StreamEvent, Error>> {
        poll_fn(|cx| Pin::new(&mut *self).poll_next(cx)).await
    }
}

impl Stream for ReplyStream {
    type Item = Result<StreamEvent, Error>;

    fn poll_next(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Option<Self::Item>> {
        if let Some(turn) = self.turn.as_mut() {
            if let Poll::Ready(result) = turn.as_mut().poll(cx) {
                self.turn = None;
                self.settled = Some(result);
            }
        }
        let text = std::mem::take(
            &mut *self
                .unread
                .lock()
                .unwrap_or_else(|poisoned| poisoned.into_inner()),
        );
        if !text.is_empty() {
            return Poll::Ready(Some(Ok(StreamEvent::Text(text))));
        }
        match self.settled.take() {
            Some(result) => Poll::Ready(Some(
                result.map(|reply| StreamEvent::Reply(Box::new(reply))),
            )),
            None if self.turn.is_none() => Poll::Ready(None),
            None => Poll::Pending,
        }
    }
}

impl std::fmt::Debug for ReplyStream {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ReplyStream")
            .field("finished", &self.turn.is_none())
            .finish_non_exhaustive()
    }
}
