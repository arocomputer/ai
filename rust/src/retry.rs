use std::hash::{BuildHasher, Hasher};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tokio::time::{Instant, sleep};

use crate::error::{Error, ProviderError};
use crate::turn::{BoxFuture, Callback, Provider, Reply, Request, RetryEvent};

/// Bounds retries. `budget` is how long they may take in total. `slow` is how
/// long a failed attempt may run and still be retried. Zero fields use 60
/// seconds, 20 seconds and 4 attempts.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct RetryPolicy {
    pub budget: Duration,
    pub slow: Duration,
    pub attempts: u32,
}

struct Retrying {
    provider: Arc<dyn Provider>,
    policy: RetryPolicy,
}

/// Wraps a provider for callers that can replay an entire turn. It honors
/// Retry-After within the budget and never retries once text has reached
/// `on_text`.
pub fn retry(provider: Arc<dyn Provider>, policy: RetryPolicy) -> Arc<dyn Provider> {
    let or = |value: Duration, default: u64| {
        if value.is_zero() {
            Duration::from_secs(default)
        } else {
            value
        }
    };
    let policy = RetryPolicy {
        budget: or(policy.budget, 60),
        slow: or(policy.slow, 20),
        attempts: if policy.attempts == 0 {
            4
        } else {
            policy.attempts
        },
    };
    Arc::new(Retrying { provider, policy })
}

/// An unpredictable number, from the seed the standard library draws for each hash map.
pub(crate) fn random() -> u64 {
    std::collections::hash_map::RandomState::new()
        .build_hasher()
        .finish()
}

/// A random duration below `limit`, to spread out clients that failed together.
fn jitter(limit: Duration) -> Duration {
    limit.mul_f64(random() as f64 / (u64::MAX as f64 + 1.0))
}

impl Provider for Retrying {
    fn generate(&self, request: Request) -> BoxFuture<'_, Result<Reply, Error>> {
        Box::pin(async move {
            let policy = self.policy;
            let start = Instant::now();
            let delivered = Arc::new(AtomicBool::new(false));
            let mut input = request.clone();
            if let Some(on_text) = request.on_text.clone() {
                let delivered = delivered.clone();
                input.on_text = Some(Callback::new(move |delta: &str| {
                    delivered.store(true, Ordering::Relaxed);
                    on_text.call(delta);
                }));
            }
            let mut attempt = 1;
            loop {
                let began = Instant::now();
                let error = match self.provider.generate(input.clone()).await {
                    Ok(reply) => return Ok(reply),
                    Err(error) => error,
                };
                let failure = match &error {
                    Error::Provider(failure)
                        if attempt < policy.attempts
                            && !delivered.load(Ordering::Relaxed)
                            && transient(failure) =>
                    {
                        failure
                    }
                    _ => return Err(error),
                };
                let backoff = if attempt <= 5 {
                    Duration::from_secs(1 << (attempt - 1))
                } else {
                    Duration::from_secs(30)
                };
                let wait = failure
                    .wait
                    .unwrap_or_else(|| backoff / 2 + jitter(backoff / 2));
                if began.elapsed() > policy.slow
                    || wait > policy.budget.saturating_sub(start.elapsed())
                {
                    return Err(error);
                }
                if let Some(on_retry) = &request.turn.on_retry {
                    on_retry.call(&RetryEvent {
                        attempt,
                        wait,
                        status: failure.status,
                        code: failure.code.clone(),
                    });
                }
                sleep(wait).await;
                if start.elapsed() > policy.budget {
                    return Err(error);
                }
                attempt += 1;
            }
        })
    }
}

/// Decides whether replaying the turn could help. Stream errors can arrive
/// after HTTP 200, where only some provider codes are temporary.
fn transient(e: &ProviderError) -> bool {
    let code = e.code.as_str();
    if code.ends_with("_limit") && e.status == 0 {
        return false;
    }
    if code.starts_with("subscription_sharing_") {
        return code.ends_with("_unavailable");
    }
    if [
        "insufficient_quota",
        "billing_hard_limit_reached",
        "usage_limit_reached",
    ]
    .contains(&code)
    {
        return false;
    }
    if e.status == 200 {
        let code = code.to_ascii_lowercase();
        return ["overloaded", "server_error", "rate_limit", "timeout"]
            .iter()
            .any(|part| code.contains(part));
    }
    e.status == 0 || e.status == 408 || e.status == 429 || e.status >= 500
}
