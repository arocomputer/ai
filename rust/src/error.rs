use std::fmt;
use std::sync::OnceLock;
use std::time::Duration;

use crate::turn::Reply;

/// What a key supplier, a transport or an application's validator may fail with.
pub type BoxError = Box<dyn std::error::Error + Send + Sync>;

/// Why a turn failed.
#[derive(Debug)]
#[non_exhaustive]
pub enum Error {
    /// The options or the turn were wrong. Nothing was sent.
    Config(String),
    /// The provider or the connection failed.
    Provider(ProviderError),
    /// The application's key supplier failed.
    Key(BoxError),
    /// `Timeout::total` passed before the turn finished.
    Deadline,
    /// A finished reply that isn't the JSON answer requested.
    Answer(Box<AnswerError>),
    /// The model's tool calls failed `decode`. None of them should run.
    Call {
        message: String,
        source: Option<BoxError>,
    },
}

/// A provider or transport failure. Local failures use status 0, and a
/// failure reported inside an HTTP 200 stream uses status 200. The message
/// repeats only the provider's error code, so it is safe to log.
#[derive(Clone, PartialEq)]
pub struct ProviderError {
    pub message: String,
    pub status: u16,
    pub code: String,
    /// The provider's own explanation. It can echo the prompt, so treat it as
    /// untrusted and private. `Debug` and `Display` leave it out.
    pub detail: Option<String>,
    /// How long the provider asked to wait before retrying, from Retry-After.
    pub wait: Option<Duration>,
}

/// A finished reply that `Client::parse` rejected. `reply` keeps it and its usage.
#[derive(Debug)]
pub struct AnswerError {
    pub message: String,
    pub reply: Reply,
    /// What the answer's own decoder or validator said.
    pub source: Option<BoxError>,
}

impl Error {
    /// The provider failure, when this is one.
    pub fn provider(&self) -> Option<&ProviderError> {
        match self {
            Error::Provider(failure) => Some(failure),
            _ => None,
        }
    }

    /// The provider's error code, or "" when this isn't a provider failure.
    pub fn code(&self) -> &str {
        self.provider().map_or("", |failure| &failure.code)
    }

    /// The HTTP status, or 0 for a failure that never reached the provider.
    pub fn status(&self) -> u16 {
        self.provider().map_or(0, |failure| failure.status)
    }

    pub(crate) fn config(message: impl Into<String>) -> Error {
        Error::Config(message.into())
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Config(message) => f.write_str(message),
            Error::Provider(failure) => f.write_str(&failure.message),
            Error::Key(_) => f.write_str("the key supplier failed"),
            Error::Deadline => f.write_str("turn deadline exceeded"),
            Error::Answer(answer) => f.write_str(&answer.message),
            Error::Call { message, .. } => f.write_str(message),
        }
    }
}

impl std::error::Error for Error {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Error::Key(source) => Some(source.as_ref()),
            Error::Answer(answer) => answer.source.as_deref().map(|source| source as _),
            Error::Call { source, .. } => source.as_deref().map(|source| source as _),
            _ => None,
        }
    }
}

impl From<ProviderError> for Error {
    fn from(failure: ProviderError) -> Self {
        Error::Provider(failure)
    }
}

impl fmt::Debug for ProviderError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("ProviderError")
            .field("message", &self.message)
            .field("status", &self.status)
            .field("code", &self.code)
            .field("detail", &self.detail.as_ref().map(|_| "<private>"))
            .field("wait", &self.wait)
            .finish()
    }
}

impl fmt::Display for ProviderError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for ProviderError {}

impl ProviderError {
    pub(crate) fn new(
        message: impl Into<String>,
        status: u16,
        code: impl Into<String>,
    ) -> ProviderError {
        ProviderError {
            message: message.into(),
            status,
            code: code.into(),
            detail: None,
            wait: None,
        }
    }
}

/// Describes a provider failure without quoting its explanation. The code
/// appears only when it looks like an identifier.
pub(crate) fn failed(summary: &str, status: u16, code: String, detail: String) -> ProviderError {
    let identifier = (1..=64).contains(&code.len())
        && code
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'_' | b'.' | b'-'));
    let message = if identifier {
        format!("{summary} ({code})")
    } else {
        summary.to_string()
    };
    ProviderError {
        message,
        status,
        code,
        detail: (!detail.is_empty()).then_some(detail),
        wait: None,
    }
}

/// Reports a stream that completed but broke the turn contract.
pub(crate) fn invalid(message: &str) -> Error {
    ProviderError::new(message, 200, "invalid_turn").into()
}

pub(crate) fn exceeded(kind: &str) -> Error {
    ProviderError::new(
        format!("provider {kind} byte limit exceeded"),
        0,
        format!("{kind}_limit"),
    )
    .into()
}

pub(crate) fn interrupted() -> Error {
    ProviderError::new(
        "the response stream ended before the response completed",
        0,
        "stream_interrupted",
    )
    .into()
}

pub(crate) fn timed_out(phase: &str) -> Error {
    ProviderError::new(
        format!("provider {} timeout", phase.replace('_', " ")),
        0,
        format!("{phase}_timeout"),
    )
    .into()
}

/// Every phrase a provider uses to say the conversation is too long, in lowercase.
fn overflow_phrases() -> &'static [String] {
    static PHRASES: OnceLock<Vec<String>> = OnceLock::new();
    PHRASES.get_or_init(|| {
        let patterns: [&[&[&str]]; 5] = [
            &[&["maximum context length"]],
            &[
                &["context "],
                &["length", "window"],
                &[" "],
                &["", "is "],
                &["exceeded"],
            ],
            &[
                &["exceed", "exceeds"],
                &[" "],
                &["", "the "],
                &["", "model's ", "model\u{2019}s "],
                &["", "maximum "],
                &["context "],
                &["length", "window"],
            ],
            &[
                &["input", "prompt", "conversation", "message", "messages"],
                &[" "],
                &["", "is ", "are "],
                &["too long"],
            ],
            &[
                &["too many tokens "],
                &["in", "for"],
                &[" "],
                &["", "the "],
                &["prompt", "input", "conversation"],
            ],
        ];
        let mut phrases = Vec::new();
        for slots in patterns {
            let mut built = vec![String::new()];
            for choices in slots {
                built = built
                    .iter()
                    .flat_map(|prefix| {
                        choices
                            .iter()
                            .map(move |choice| format!("{prefix}{choice}"))
                    })
                    .collect();
            }
            phrases.extend(built);
        }
        phrases
    })
}

fn word(c: char) -> bool {
    c.is_ascii_alphanumeric() || c == '_'
}

/// Whether `text` holds `phrase` as whole words.
fn mentions(text: &str, phrase: &str) -> bool {
    text.match_indices(phrase).any(|(start, _)| {
        let before = text[..start].chars().next_back();
        let after = text[start + phrase.len()..].chars().next();
        !before.is_some_and(word) && !after.is_some_and(word)
    })
}

/// Whether an error says the conversation no longer fits the model's context window.
pub fn overflowed(error: &Error) -> bool {
    let Some(failure) = error.provider() else {
        return false;
    };
    if failure.code == "context_length_exceeded" {
        return true;
    }
    if failure.status != 400 {
        return false;
    }
    let text = failure
        .detail
        .as_deref()
        .unwrap_or(&failure.message)
        .to_ascii_lowercase();
    overflow_phrases()
        .iter()
        .any(|phrase| mentions(&text, phrase))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn bad_request(detail: &str) -> Error {
        failed("HTTP 400", 400, String::new(), detail.into()).into()
    }

    #[test]
    fn overflow_needs_whole_words() {
        assert!(overflowed(&bad_request(
            "This model's maximum context length is 8192 tokens"
        )));
        assert!(overflowed(&bad_request(
            "Request exceeds the model\u{2019}s maximum context window."
        )));
        assert!(overflowed(&bad_request("PROMPT IS TOO LONG")));
        assert!(!overflowed(&bad_request("the prompt is too longer")));
        assert!(!overflowed(&bad_request("subcontext length exceeded")));
    }

    #[test]
    fn debug_never_prints_the_providers_explanation() {
        let printed = format!(
            "{:?} {}",
            bad_request("secret prompt"),
            bad_request("secret prompt")
        );
        assert!(!printed.contains("secret"), "{printed}");
    }

    #[test]
    fn a_code_appears_only_when_it_looks_like_an_identifier() {
        assert_eq!(
            failed("HTTP 400", 400, "bad_request".into(), String::new()).message,
            "HTTP 400 (bad_request)"
        );
        assert_eq!(
            failed("HTTP 400", 400, "two words".into(), String::new()).message,
            "HTTP 400"
        );
    }
}
