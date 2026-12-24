//! Provider endpoints and accounts: sign-in for OpenRouter and ChatGPT, and
//! what is left of an OpenCode Go subscription. Ai stores nothing: the application keeps the
//! key or account these return.

#[cfg(feature = "chatgpt")]
pub mod chatgpt;
pub(crate) mod endpoints;
#[cfg(any(feature = "chatgpt", feature = "openrouter"))]
mod oauth;
pub mod opencode;
#[cfg(feature = "openrouter")]
pub mod openrouter;
