use std::sync::Arc;

use serde::{Deserialize, Serialize, Serializer};
use serde_json::value::RawValue;

use super::budget::TokenLimits;
use crate::error::Error;
use crate::transport::http::Transport;
use crate::transport::js::{self, MAX_SAFE, Value};
use crate::turn::{Endpoint, Limits, Protocol};

/// The public models.dev catalog that [`load`] fetches.
pub const SOURCE: &str = "https://models.dev/api.json";

/// A validated models.dev document: providers by ID, each with its models by
/// ID. It serializes back to the document it was parsed from, so a snapshot
/// can be stored and passed to [`Catalog::parse`] later. A catalog entry
/// never authorizes sending credentials.
#[derive(Clone, Debug, Default)]
pub struct Catalog {
    raw: Option<Box<RawValue>>,
    providers: Vec<ProviderEntry>,
}

/// A route field that is present but empty still overrides its fallback, so
/// `api` and a model's `npm` are `None` only when absent.
#[derive(Clone, Debug)]
struct ProviderEntry {
    id: String,
    npm: String,
    api: Option<String>,
    env: Vec<String>,
    models: Vec<ModelEntry>,
}

#[derive(Clone, Debug)]
struct ModelEntry {
    id: String,
    name: String,
    npm: Option<String>,
    api: Option<String>,
    text_output: bool,
    limits: TokenLimits,
    cost: Option<Box<RawValue>>,
    tools: Option<bool>,
    structured: Option<bool>,
    reasoning: bool,
}

impl Serialize for Catalog {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        match &self.raw {
            Some(raw) => raw.serialize(serializer),
            None => serde_json::Map::new().serialize(serializer),
        }
    }
}

/// One usable catalog route.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct Model {
    pub provider: String,
    pub id: String,
    pub name: String,
    pub protocol: Protocol,
    #[serde(rename = "baseURL")]
    pub base_url: String,
    /// Environment variables that may hold the provider's credential, in order.
    pub env: Vec<String>,
    #[serde(flatten)]
    pub limits: TokenLimits,
    /// The models.dev price object, verbatim. See [`Model::cost`].
    #[serde(default, rename = "cost", skip_serializing_if = "Option::is_none")]
    pub prices: Option<Box<RawValue>>,
    /// `None` when the catalog doesn't say.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub tools: Option<bool>,
    /// `None` when the catalog doesn't say.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub structured: Option<bool>,
    pub reasoning: bool,
}

/// What a turn needs from a model. Default fields ask for nothing.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Requirements {
    pub tools: bool,
    pub structured: bool,
    pub reasoning: bool,
    pub context: u64,
    pub input: u64,
    pub output: u64,
}

/// Narrows [`Catalog::list`] to a provider, a protocol and requirements.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Filter {
    pub needs: Requirements,
    /// A provider ID, or empty for every provider.
    pub provider: String,
    pub protocol: Option<Protocol>,
}

/// Serves models.dev entries that only name the SDK.
fn fallback_url(npm: &str) -> Option<&'static str> {
    Some(match npm {
        "@ai-sdk/google" => "https://generativelanguage.googleapis.com/v1beta/openai",
        "@ai-sdk/openai" => "https://api.openai.com/v1",
        "@ai-sdk/anthropic" => "https://api.anthropic.com/v1",
        "@ai-sdk/xai" => "https://api.x.ai/v1",
        "@ai-sdk/mistral" => "https://api.mistral.ai/v1",
        "@ai-sdk/groq" => "https://api.groq.com/openai/v1",
        "@ai-sdk/togetherai" => "https://api.together.xyz/v1",
        "@ai-sdk/cerebras" => "https://api.cerebras.ai/v1",
        "@ai-sdk/deepinfra" => "https://api.deepinfra.com/v1/openai",
        "@ai-sdk/perplexity" => "https://api.perplexity.ai",
        _ => return None,
    })
}

const UNSUPPORTED_SDKS: [&str; 5] = [
    "@ai-sdk/google",
    "@ai-sdk/google-vertex",
    "@ai-sdk/azure",
    "@ai-sdk/amazon-bedrock",
    "@ai-sdk/gateway",
];

/// Fetches the public catalog. Pass a stored snapshot to [`Catalog::parse`]
/// instead. `None` uses the default transport.
pub async fn load(transport: Option<Arc<dyn Transport>>) -> Result<Catalog, Error> {
    let endpoint = Endpoint {
        base_url: SOURCE.trim_end_matches("/api.json").into(),
        limits: Limits {
            response: 32 << 20,
            ..Default::default()
        },
        transport,
        ..Default::default()
    };
    Catalog::parse(&endpoint.fetch("/api.json", None).await?)
}

/// An object's members in document order, each key once with its last value.
fn fields(data: &str) -> Vec<(String, &str)> {
    let mut out: Vec<(String, &str)> = Vec::new();
    for (name, text) in js::members(data).unwrap_or_default() {
        match out.iter_mut().find(|(seen, _)| *seen == name) {
            Some(entry) => entry.1 = text,
            None => out.push((name, text)),
        }
    }
    out
}

/// Reads a field that is absent or of one type. `Err` is any other type.
fn optional<'a, T>(
    value: &'a Value,
    read: impl Fn(&'a Value) -> Option<T>,
) -> Result<Option<T>, ()> {
    if value.undefined() {
        Ok(None)
    } else {
        read(value).map(Some).ok_or(())
    }
}

fn text(value: &Value) -> Option<String> {
    value.str().map(str::to_string)
}

fn boolean(value: &Value) -> Option<bool> {
    match value {
        Value::Bool(b) => Some(*b),
        _ => None,
    }
}

fn string_list(value: &Value) -> Option<Vec<String>> {
    value.array()?.iter().map(text).collect()
}

/// Checks that each named field is absent or a non-negative number.
fn amounts(value: &Value, integer: bool, names: &[&str]) -> bool {
    if value.undefined() {
        return true;
    }
    value.object().is_some()
        && names
            .iter()
            .map(|name| value.at(name))
            .filter(|field| !field.undefined())
            .all(|field| {
                let whole = field.index().is_some();
                field.number().is_some_and(|f| f.is_finite() && f >= 0.0) && (whole || !integer)
            })
}

impl Catalog {
    /// Validates a models.dev document from a caller-selected source.
    pub fn parse(data: &str) -> Result<Catalog, Error> {
        let malformed = || Error::config("invalid model catalog");
        let root = js::parse(data)
            .filter(|root| root.object().is_some())
            .ok_or_else(malformed)?;
        let raw = RawValue::from_string(data.to_string()).map_err(|_| malformed())?;
        let mut providers = Vec::new();
        for (id, provider_text) in fields(data) {
            providers.push({
                let entry = root.at(&id);
                provider(id, entry, provider_text)
                    .ok_or_else(|| Error::config("invalid catalog provider"))??
            });
        }
        Ok(Catalog {
            raw: Some(raw),
            providers,
        })
    }

    /// Resolves `provider/model`, including nested model IDs.
    pub fn find(&self, name: &str) -> Result<Model, Error> {
        let (provider_id, model_id) = name.split_once('/').unwrap_or_default();
        if provider_id.is_empty() || model_id.is_empty() {
            return Err(Error::config("expected provider/model"));
        }
        let entry = self.providers.iter().find(|p| p.id == provider_id);
        match entry.and_then(|p| {
            p.models
                .iter()
                .find(|m| m.id == model_id)
                .map(|m| p.resolve(m))
        }) {
            Some(Some(model)) => Ok(model),
            Some(None) => Err(Error::config(format!(
                "{name} needs an unsupported provider SDK or endpoint"
            ))),
            None => Err(Error::config(format!("no model {name} in the catalog"))),
        }
    }

    /// The usable text models that meet the filter, in catalog order. It
    /// sends nothing and selects no credentials.
    pub fn list(&self, filter: &Filter) -> Result<Vec<Model>, Error> {
        let mut matches = Vec::new();
        for provider in self
            .providers
            .iter()
            .filter(|p| filter.provider.is_empty() || p.id == filter.provider)
        {
            for entry in provider.models.iter().filter(|entry| entry.text_output) {
                let Some(model) = provider.resolve(entry) else {
                    continue;
                };
                if filter
                    .protocol
                    .is_some_and(|protocol| protocol != model.protocol)
                {
                    continue;
                }
                if model.unsupported(&filter.needs)?.is_empty() {
                    matches.push(model);
                }
            }
        }
        Ok(matches)
    }
}

/// Reads one provider. `None` is a malformed provider, and the inner error a
/// malformed model.
fn provider(id: String, entry: &Value, entry_text: &str) -> Option<Result<ProviderEntry, Error>> {
    let npm = optional(entry.at("npm"), text).ok()?.unwrap_or_default();
    let api = optional(entry.at("api"), text).ok()?;
    let env = optional(entry.at("env"), string_list)
        .ok()?
        .unwrap_or_default();
    entry.at("name").str()?;
    let listed = entry.at("models");
    listed.object()?;
    if !entry.at("id").is(&id) {
        return None;
    }
    let mut models = Vec::new();
    for (key, model_text) in fields(js::member(entry_text, "models")?) {
        match model(key, listed, model_text) {
            Some(model) => models.push(model),
            None => return Some(Err(Error::config("invalid catalog model"))),
        }
    }
    Some(Ok(ProviderEntry {
        id,
        npm,
        api,
        env,
        models,
    }))
}

fn model(id: String, listed: &Value, model_text: &str) -> Option<ModelEntry> {
    let m = listed.at(&id);
    let name = text(m.at("name"))?;
    if !m.at("id").is(&id) {
        return None;
    }
    let tools = optional(m.at("tool_call"), boolean).ok()?;
    let structured = optional(m.at("structured_output"), boolean).ok()?;
    let reasoning = optional(m.at("reasoning"), boolean).ok()?.unwrap_or(false);
    let mut text_output = true;
    let modalities = m.at("modalities");
    if !modalities.undefined() {
        modalities.object()?;
        if let Some(kinds) = optional(modalities.at("output"), string_list).ok()? {
            text_output = kinds.iter().any(|kind| kind == "text");
        }
    }
    let route = m.at("provider");
    if !route.undefined() {
        route.object()?;
    }
    let npm = optional(route.at("npm"), text).ok()?;
    let api = optional(route.at("api"), text).ok()?;
    let (limit, cost) = (m.at("limit"), m.at("cost"));
    if !amounts(limit, true, &["context", "input", "output"])
        || !amounts(
            cost,
            false,
            &["input", "output", "cache_read", "cache_write", "reasoning"],
        )
    {
        return None;
    }
    let limits = TokenLimits {
        context: limit.at("context").index(),
        input: limit.at("input").index(),
        output: limit.at("output").index(),
    };
    let cost = match js::member(model_text, "cost") {
        Some(raw) => Some(RawValue::from_string(raw.to_string()).ok()?),
        None => None,
    };
    Some(ModelEntry {
        id,
        name,
        npm,
        api,
        text_output,
        limits,
        cost,
        tools,
        structured,
        reasoning,
    })
}

impl ProviderEntry {
    /// The route for a model, or `None` when it needs an SDK or endpoint this
    /// client doesn't speak.
    fn resolve(&self, m: &ModelEntry) -> Option<Model> {
        let npm = m.npm.as_deref().unwrap_or(&self.npm);
        let unset = |api: &Option<String>| api.as_deref().unwrap_or_default().is_empty();
        let google =
            self.id == "google" && npm == "@ai-sdk/google" && unset(&m.api) && unset(&self.api);
        let api = m
            .api
            .as_deref()
            .or(self.api.as_deref())
            .or(fallback_url(npm))
            .unwrap_or_default();
        let root = api.trim_end_matches('/');
        if !google && UNSUPPORTED_SDKS.contains(&npm) || root.is_empty() {
            return None;
        }
        let protocol = match npm {
            "@ai-sdk/openai" => Protocol::Responses,
            "@ai-sdk/anthropic" => Protocol::Anthropic,
            _ => Protocol::Chat,
        };
        Some(Model {
            provider: self.id.clone(),
            id: m.id.clone(),
            name: m.name.clone(),
            protocol,
            base_url: root.to_string(),
            env: self.env.clone(),
            limits: m.limits,
            prices: m.cost.clone(),
            tools: m.tools,
            structured: m.structured,
            reasoning: m.reasoning,
        })
    }
}

impl Model {
    /// Explains each unmet requirement. An empty result means the model
    /// qualifies. It never picks another provider or route.
    pub fn unsupported(&self, needs: &Requirements) -> Result<Vec<String>, Error> {
        let mut reasons = Vec::new();
        let features = [
            ("tools", needs.tools, self.tools),
            ("structured", needs.structured, self.structured),
            ("reasoning", needs.reasoning, Some(self.reasoning)),
        ];
        for (name, need, has) in features {
            match has {
                _ if !need => {}
                Some(true) => {}
                Some(false) => reasons.push(format!("{name} unsupported")),
                None => reasons.push(format!("{name} unknown")),
            }
        }
        let sum = needs.input.saturating_add(needs.output);
        if [needs.input, needs.context, needs.output, sum]
            .iter()
            .any(|n| *n > MAX_SAFE)
        {
            return Err(Error::config("invalid token requirement"));
        }
        if let Some(limit) = self
            .limits
            .input
            .filter(|limit| needs.input > 0 && *limit < needs.input)
        {
            reasons.push(format!("input limit {limit} below {}", needs.input));
        }
        for (name, limit, requested) in [
            ("context", self.limits.context, sum.max(needs.context)),
            ("output", self.limits.output, needs.output),
        ] {
            match limit {
                _ if requested == 0 => {}
                None | Some(0) => reasons.push(format!("{name} limit unknown")),
                Some(limit) if limit < requested => {
                    reasons.push(format!("{name} limit {limit} below {requested}"))
                }
                Some(_) => {}
            }
        }
        Ok(reasons)
    }
}
