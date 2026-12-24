//! What every request goes through: HTTP, server-sent events, JSON as the
//! other clients read it, deadlines and byte limits.

pub(crate) mod fetch;
pub mod http;
pub(crate) mod js;
pub(crate) mod send;
pub(crate) mod url;
