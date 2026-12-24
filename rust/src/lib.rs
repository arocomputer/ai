//! The building blocks for AI: stream one model turn over Responses, Chat
//! Completions or Anthropic Messages.
//!
//! The application owns the conversation, the credentials, the permissions
//! and every tool call. A [`Client`] is stateless: pass the complete
//! transcript on every turn, and append [`Reply::message`] to continue.
//!
//! ```no_run
//! use ai::{Options, StreamEvent, Turn, connect, user};
//!
//! # async fn demo() -> Result<(), ai::Error> {
//! let client = connect("openai/gpt-5", Options { key: "sk-...".into(), ..Default::default() })?;
//! let mut stream = client.stream(Turn { messages: vec![user("What is a mutex?")], ..Default::default() });
//! while let Some(event) = stream.next().await {
//!     match event? {
//!         StreamEvent::Text(text) => print!("{text}"),
//!         StreamEvent::Reply(reply) => println!("\n{}", reply.outcome),
//!     }
//! }
//! # Ok(())
//! # }
//! ```
//!
//! This crate mirrors the TypeScript package `@arocomputer/ai` and the Go
//! module `aro.computer/ai`. All three are held to the same portable fixtures.

mod anthropic;
mod chat;
mod connect;
pub mod credentials;
mod endpoints;
mod error;
mod fetch;
pub mod http;
mod js;
pub mod models;
mod probe;
pub mod providers;
mod responses;
mod result;
mod retry;
#[cfg(feature = "schema")]
mod schema;
mod send;
mod stream;
#[cfg(feature = "testing")]
pub mod testing;
mod tools;
mod turn;
mod url;

/// The protocol clients behind [`connect`], for composing your own.
pub mod protocols {
    pub use crate::anthropic::anthropic;
    pub use crate::chat::chat;
    pub use crate::responses::{ResponsesOptions, responses};
}

pub use connect::{Client, Json, Options, connect};
pub use error::{AnswerError, BoxError, Error, ProviderError, overflowed};
pub use probe::{ProbeCheck, ProbeOptions, ProbeReason, ProbeResult, ProbeStatus};
pub use retry::{RetryPolicy, retry};
#[cfg(feature = "schema")]
pub use schema::tool;
pub use stream::{ReplyStream, StreamEvent};
pub use tools::{ParsedCall, decode};
pub use turn::{
    BoxFuture, Call, Callback, Choice, Endpoint, Key, Limits, Message, Native, Outcome, Protocol,
    Provider, Reply, Request, RetryEvent, Stats, Timeout, Tool, Turn, Usage, answer, user,
};
