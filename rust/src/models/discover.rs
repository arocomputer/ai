use std::collections::BTreeMap;

use serde::Serialize;
use serde_json::value::RawValue;

use super::budget::TokenLimits;
use crate::error::{Error, ProviderError};
use crate::transport::js::{self, Value};
use crate::turn::Endpoint;

/// A server's model ID with any limits it advertises.
#[derive(Clone, Debug, Serialize)]
pub struct DiscoveredModel {
    pub id: String,
    #[serde(flatten)]
    pub limits: TokenLimits,
    /// The server's entry verbatim, including capabilities and limits Ai
    /// does not interpret.
    pub reported: Box<RawValue>,
}

/// What one server said it serves, apart from catalog metadata.
#[derive(Clone, Debug, Serialize)]
pub struct Discovery {
    /// The API root without trailing slashes.
    #[serde(rename = "baseURL")]
    pub base_url: String,
    /// Always `"server"`: an observation, not catalog metadata.
    pub source: &'static str,
    pub models: Vec<DiscoveredModel>,
    /// The top-level response fields other than `data`, verbatim.
    pub reported: BTreeMap<String, Box<RawValue>>,
}

/// Lists the models at an explicit API root. A key supplier is asked to renew
/// once on HTTP 401. The response is limited to 4 MiB unless
/// `Limits::response` says otherwise, and to 30 seconds unless
/// `Timeout::total` does.
pub async fn discover(mut endpoint: Endpoint) -> Result<Discovery, Error> {
    if js::blank(&endpoint.base_url) || endpoint.base_url != js::trim(&endpoint.base_url) {
        return Err(Error::config(
            "a base URL is required without surrounding whitespace",
        ));
    }
    if endpoint.limits.response == 0 {
        endpoint.limits.response = 4 << 20;
    }
    let data = endpoint.fetch("/models", None).await?;
    let mut list = read_models(&data)
        .ok_or_else(|| ProviderError::new("Invalid model list", 200, "invalid_model_list"))?;
    list.base_url = endpoint.base_url.trim_end_matches('/').to_string();
    Ok(list)
}

fn raw(text: &str) -> Option<Box<RawValue>> {
    RawValue::from_string(text.to_string()).ok()
}

/// A limit that is absent or a whole number of tokens. `Err` is anything else.
fn limit(value: &Value) -> Result<Option<u64>, ()> {
    if value.undefined() {
        Ok(None)
    } else {
        value.index().map(Some).ok_or(())
    }
}

/// Validates a model list: unique non-blank IDs and well-formed limits.
fn read_models(data: &str) -> Option<Discovery> {
    let value = js::parse(data)?;
    let entries = value.at("data").array()?;
    let texts = js::elements(js::member(data, "data")?)?;
    let mut reported = BTreeMap::new();
    for (name, text) in js::members(data)? {
        reported.insert(name, raw(text)?);
    }
    reported.remove("data");
    let mut models: Vec<DiscoveredModel> = Vec::new();
    for (entry, text) in entries.iter().zip(texts) {
        entry.object()?;
        let id = entry
            .at("id")
            .str()
            .filter(|id| !js::blank(id) && models.iter().all(|model| model.id != *id))?;
        let reported = entry.at("limit");
        if !reported.undefined() {
            reported.object()?;
        }
        let mut limits = TokenLimits {
            context: limit(reported.at("context")).ok()?,
            input: limit(reported.at("input")).ok()?,
            output: limit(reported.at("output")).ok()?,
        };
        // llama.cpp reports the window in use as n_ctx. Its n_ctx_train is not a limit.
        if limits.context.is_none() {
            limits.context = limit(entry.at("meta").at("n_ctx")).ok()?;
        }
        models.push(DiscoveredModel {
            id: id.to_string(),
            limits,
            reported: raw(text)?,
        });
    }
    Some(Discovery {
        base_url: String::new(),
        source: "server",
        models,
        reported,
    })
}
