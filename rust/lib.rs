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

mod client;
pub mod credentials;
mod error;
pub mod models;
pub mod protocols;
pub mod providers;
#[cfg(feature = "schema")]
mod schema;
#[cfg(feature = "test")]
#[path = "script.rs"]
pub mod test;
mod transport;
mod turn;

pub use client::connect::{Client, Json, Options, connect};
pub use client::probe::{ProbeCheck, ProbeOptions, ProbeReason, ProbeResult, ProbeStatus};
pub use client::retry::{RetryPolicy, retry};
pub use client::stream::{ReplyStream, StreamEvent};
pub use client::tools::{ParsedCall, decode};
pub use error::{AnswerError, BoxError, Error, ProviderError, overflowed};
#[cfg(feature = "schema")]
pub use schema::tool;
pub use transport::http;
pub use turn::{
    BoxFuture, Call, Callback, Choice, Endpoint, Key, Limits, Message, Native, Outcome, Protocol,
    Provider, Reply, Request, RetryEvent, Stats, Timeout, Tool, Turn, Usage, answer, user,
};
