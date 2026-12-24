use serde::{Deserialize, Serialize};

use crate::error::Error;
use crate::transport::js::MAX_SAFE;

/// The token limits a catalog or a server reports. `None` is unknown, which
/// is different from zero.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct TokenLimits {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub context: Option<u64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub input: Option<u64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub output: Option<u64>,
}

/// Counts supplied by the caller. Ai never estimates tokens from characters
/// or text.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct TokenNeed {
    /// The prompt tokens counted by the caller. `None` when unknown.
    pub input: Option<u64>,
    /// The reply tokens to request, matching `Turn::max_tokens`.
    pub output: u64,
    /// Context to keep free, for example for a follow-up turn.
    pub reserve: u64,
}

/// The headroom left under every reported limit.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize)]
pub struct TokenBudget {
    /// How many more prompt tokens fit. `None` when no known limit bounds input.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub input: Option<u64>,
    /// How many more reply tokens fit beyond the requested output. `None`
    /// when no known limit bounds output.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub output: Option<u64>,
    /// `Some(true)` when the request fits every reported limit,
    /// `Some(false)` when one is exceeded and `None` when that can't be known.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub fits: Option<bool>,
    /// The reported limits exceeded, in the order context, input, output.
    pub exceeded: Vec<&'static str>,
}

/// The smaller of two limits, where `None` is no limit.
fn smaller(a: Option<u64>, b: Option<u64>) -> Option<u64> {
    match (a, b) {
        (Some(a), Some(b)) => Some(a.min(b)),
        _ => a.or(b),
    }
}

impl TokenLimits {
    /// Computes token headroom from caller-supplied counts. Missing limits or
    /// a missing input count leave the affected headroom `None` instead of
    /// guessing.
    pub fn budget(&self, need: &TokenNeed) -> Result<TokenBudget, Error> {
        let counts = [
            self.context,
            self.input,
            self.output,
            need.input,
            Some(need.output),
            Some(need.reserve),
        ];
        if counts.iter().flatten().any(|n| *n > MAX_SAFE) {
            return Err(Error::config("invalid token count or limit"));
        }
        let input = need.input.unwrap_or(0);
        let sum = input + need.output + need.reserve;
        let room = |limit: Option<u64>, used: u64| limit.map(|limit| limit.saturating_sub(used));
        let mut budget = TokenBudget::default();
        if self.context.is_some_and(|limit| sum > limit) {
            budget.exceeded.push("context");
        }
        if need.input.is_some() && self.input.is_some_and(|limit| input > limit) {
            budget.exceeded.push("input");
        }
        if self.output.is_some_and(|limit| need.output > limit) {
            budget.exceeded.push("output");
        }
        let context_room = room(self.context, sum);
        if need.input.is_some() {
            budget.input = smaller(room(self.input, input), context_room);
        }
        budget.output = smaller(room(self.output, need.output), context_room);
        // Without an input count, the context only bounds output when nothing is left.
        if self.context.is_some() && need.input.is_none() && budget.output != Some(0) {
            budget.output = None;
        }
        let fits = budget.exceeded.is_empty();
        if !fits || self.context.is_some() && need.input.is_some() {
            budget.fits = Some(fits);
        }
        Ok(budget)
    }
}
