use serde::{Deserialize, Serialize};

use super::catalog::Model;
use crate::transport::js::{self, MAX_SAFE, Value};
use crate::turn::Reply;

/// An estimate in USD for the text tokens of one turn, by component.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Cost {
    pub input: f64,
    pub output: f64,
    pub cached: f64,
    #[serde(rename = "cacheWrite")]
    pub cache_write: f64,
    pub total: f64,
}

/// Whether the rates price reasoning as any other output token.
fn flat(rates: &Value) -> bool {
    rates.at("reasoning").absent() || rates.at("reasoning").same(rates.at("output"))
}

/// Picks the price tier for an input size. `None` when the prices can't be
/// applied to flat text tokens, such as a separate reasoning rate.
fn rates_for(price: &Value, input: u64) -> Option<&Value> {
    if !flat(price) {
        return None;
    }
    let mut rates = price;
    let (tiers, over) = (price.at("tiers"), price.at("context_over_200k"));
    if !tiers.undefined() {
        let list = tiers.array().filter(|list| !list.is_empty())?;
        let (mut threshold, mut seen) = (0, Vec::new());
        for tier in list {
            let bound = tier.at("tier");
            let size = bound
                .at("size")
                .index()
                .filter(|size| *size >= 1 && !seen.contains(size))?;
            if !bound.at("type").is("context") {
                return None;
            }
            seen.push(size);
            if input > size && size > threshold {
                (threshold, rates) = (size, tier);
            }
        }
    } else if input > 200_000 && !over.undefined() {
        over.object()?;
        rates = over;
    }
    flat(rates).then_some(rates)
}

impl Model {
    /// Estimates what the turn's text tokens cost under the model's catalog
    /// prices. `None` when usage or a needed rate is unknown, which is
    /// different from a free turn.
    pub fn cost(&self, reply: &Reply) -> Option<Cost> {
        let usage = reply.usage?;
        let price = js::parse(self.prices.as_ref()?.get()).filter(|price| !price.absent())?;
        let cache_write = usage.cache_write.unwrap_or(0);
        if [usage.input, usage.output, usage.cached, cache_write]
            .iter()
            .any(|n| *n > MAX_SAFE)
        {
            return None;
        }
        let rates = rates_for(&price, usage.input)?;
        let fresh = usage
            .input
            .checked_sub(usage.cached)?
            .checked_sub(cache_write)?;
        let mut costs = [0.0; 4];
        let mut total = 0.0;
        for (i, (name, n)) in [
            ("input", fresh),
            ("output", usage.output),
            ("cache_read", usage.cached),
            ("cache_write", cache_write),
        ]
        .into_iter()
        .enumerate()
        {
            if n == 0 {
                continue;
            }
            let rate = rates
                .at(name)
                .number()
                .filter(|rate| rate.is_finite() && *rate >= 0.0)?;
            costs[i] = n as f64 * rate;
            total += costs[i];
        }
        total.is_finite().then(|| Cost {
            input: costs[0] / 1e6,
            output: costs[1] / 1e6,
            cached: costs[2] / 1e6,
            cache_write: costs[3] / 1e6,
            total: total / 1e6,
        })
    }
}
