//! The protocol clients behind [`connect`](crate::connect), for composing your own.

pub(crate) mod anthropic;
pub(crate) mod chat;
pub(crate) mod responses;
pub(crate) mod result;

pub use anthropic::anthropic;
pub use chat::chat;
pub use responses::{ResponsesOptions, responses};
