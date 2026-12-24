//! JSON Schema derived from a Rust type, and its adaptation to what
//! providers accept in a strict answer.

use schemars::JsonSchema;
use serde::de::DeserializeOwned;
use serde_json::{Map, Value, json};

use crate::client::connect::Json;
use crate::turn::Tool;

/// Formats that name a Rust number type. They are not JSON Schema, some
/// providers reject them and the bounds beside them say the same.
const NUMBER_FORMATS: [&str; 14] = [
    "int8", "int16", "int32", "int64", "int128", "int", "uint8", "uint16", "uint32", "uint64",
    "uint128", "uint", "float", "double",
];

fn clean(value: &mut Value) {
    match value {
        Value::Object(fields) => {
            if fields
                .get("format")
                .and_then(Value::as_str)
                .is_some_and(|format| NUMBER_FORMATS.contains(&format))
            {
                fields.remove("format");
            }
            fields.values_mut().for_each(clean);
        }
        Value::Array(items) => items.iter_mut().for_each(clean),
        _ => {}
    }
}

/// The JSON Schema of `T`, as the model should write it.
pub(crate) fn derived<T: JsonSchema>() -> Value {
    let mut schema = schemars::SchemaGenerator::default()
        .into_root_schema_for::<T>()
        .to_value();
    if let Value::Object(fields) = &mut schema {
        fields.remove("$schema");
    }
    clean(&mut schema);
    schema
}

/// Defines a tool whose arguments [`decode`](crate::decode) checks and reads
/// into `T`. The schema comes from the type, so document its fields: the
/// model reads those comments.
pub fn tool<T: DeserializeOwned + JsonSchema + Send + 'static>(
    name: impl Into<String>,
    description: impl Into<String>,
) -> Tool {
    Tool::typed::<T>(name, description, derived::<T>())
}

impl<T: DeserializeOwned + JsonSchema> Json<T> {
    /// Asks for the JSON Schema of `T` and decodes the answer into it. A
    /// native schema is adapted to what providers accept: every object is
    /// closed and all its fields required, so make an optional field an
    /// `Option`. Limits Claude rejects, such as `minimum`, move into the
    /// field's description. Check ranges on the decoded value yourself.
    pub fn derive() -> Json<T> {
        let mut want = Json::schema(derived::<T>());
        want.derived = true;
        want
    }
}

const ANTHROPIC_LIMITS: [&str; 7] = [
    "minimum",
    "maximum",
    "exclusiveMinimum",
    "exclusiveMaximum",
    "multipleOf",
    "minLength",
    "maxLength",
];
const ANTHROPIC_FORMATS: [&str; 10] = [
    "date-time",
    "time",
    "date",
    "duration",
    "email",
    "hostname",
    "uri",
    "ipv4",
    "ipv6",
    "uuid",
];

/// Whether Claude, which compiles a strict schema into a grammar, answers
/// this keyword with HTTP 400.
fn rejected(keyword: &str, value: &Value) -> bool {
    match keyword {
        "format" => !value
            .as_str()
            .is_some_and(|format| ANTHROPIC_FORMATS.contains(&format)),
        "minItems" => value.as_f64().is_some_and(|n| n > 1.0),
        "maxItems" => true,
        // Lookarounds, word boundaries and backreferences.
        "pattern" => value.as_str().is_some_and(|pattern| {
            pattern.contains("(?")
                || pattern
                    .as_bytes()
                    .windows(2)
                    .any(|pair| pair[0] == b'\\' && matches!(pair[1], b'b' | b'B' | b'1'..=b'9'))
        }),
        _ => ANTHROPIC_LIMITS.contains(&keyword),
    }
}

fn truthy(value: Option<&Value>) -> bool {
    !matches!(value, None | Some(Value::Null) | Some(Value::Bool(false)))
}

/// Forbids extra fields, requires the declared ones, prefers anyOf to oneOf
/// and, for Claude, turns rejected keywords into a description.
fn adapt_node(node: &mut Map<String, Value>, anthropic: bool, close: bool) {
    let visit = |value: &mut Value, open: bool| {
        if let Value::Object(fields) = value {
            adapt_node(fields, anthropic, !open);
        }
    };
    if !truthy(node.get("anyOf")) {
        if let Some(one) = node.remove("oneOf").filter(|one| truthy(Some(one))) {
            node.insert("anyOf".into(), one);
        }
    }
    for key in ["properties", "$defs"] {
        if let Some(Value::Object(fields)) = node.get_mut(key) {
            fields.values_mut().for_each(|field| visit(field, !close));
        }
    }
    // Closing any object inside an intersection could forbid a field that another part requires.
    for key in ["anyOf", "oneOf", "allOf", "prefixItems"] {
        if let Some(Value::Array(parts)) = node.get_mut(key) {
            parts
                .iter_mut()
                .for_each(|part| visit(part, !close || key == "allOf"));
        }
    }
    if let Some(items) = node.get_mut("items") {
        visit(items, !close);
    }
    if close {
        if let Some(Value::Object(fields)) = node.get("properties") {
            let names: Vec<Value> = fields.keys().map(|name| json!(name)).collect();
            node.entry("additionalProperties")
                .or_insert(Value::Bool(false));
            node.insert("required".into(), Value::Array(names));
        }
    }
    if !anthropic {
        return;
    }
    let mut notes = Vec::new();
    node.retain(|keyword, value| {
        if !rejected(keyword, value) {
            return true;
        }
        // Libraries bound every integer to the safe range, which tells the model nothing.
        if value.as_f64().map(f64::abs) != Some(9007199254740991.0) {
            notes.push(format!("{keyword}: {value}"));
        }
        false
    });
    if !notes.is_empty() {
        let note = format!("{{{}}}", notes.join(", "));
        let described = match node
            .get("description")
            .and_then(Value::as_str)
            .filter(|text| !text.is_empty())
        {
            Some(text) => format!("{text} {note}"),
            None => note,
        };
        node.insert("description".into(), Value::String(described));
    }
}

/// Adapts a derived schema for a strict answer. The answer's own decoder
/// still enforces the type.
pub(crate) fn adapt(mut schema: Value, anthropic: bool) -> Value {
    if let Value::Object(fields) = &mut schema {
        adapt_node(fields, anthropic, true);
    }
    schema
}

#[cfg(test)]
mod tests {
    use super::*;

    #[derive(serde::Deserialize, JsonSchema)]
    #[allow(dead_code)]
    struct Preview {
        /// The port the preview listens on.
        port: u16,
        host: Option<String>,
        routes: Vec<Route>,
    }

    #[derive(serde::Deserialize, JsonSchema)]
    #[allow(dead_code)]
    struct Route {
        path: String,
    }

    #[test]
    fn a_derived_schema_drops_what_only_rust_understands() {
        let schema = derived::<Preview>();
        assert_eq!(schema.get("$schema"), None);
        assert_eq!(
            schema["properties"]["port"],
            json!({"description": "The port the preview listens on.", "type": "integer", "minimum": 0, "maximum": 65535})
        );
        assert_eq!(schema["required"], json!(["port", "routes"]));
    }

    #[test]
    fn a_strict_answer_closes_every_object_and_requires_its_fields() {
        let schema = adapt(derived::<Preview>(), false);
        assert_eq!(schema["additionalProperties"], false);
        assert_eq!(schema["required"], json!(["port", "host", "routes"]));
        assert_eq!(schema["$defs"]["Route"]["additionalProperties"], false);
        assert_eq!(schema["properties"]["port"]["maximum"], 65535);
    }

    #[test]
    fn claude_gets_rejected_limits_as_a_description() {
        let schema = adapt(derived::<Preview>(), true);
        let port = &schema["properties"]["port"];
        assert_eq!(port.get("maximum"), None);
        assert_eq!(
            port["description"],
            "The port the preview listens on. {minimum: 0, maximum: 65535}"
        );
    }

    #[test]
    fn an_intersection_stays_open_and_one_of_becomes_any_of() {
        let schema = json!({"allOf": [{"type": "object", "properties": {"a": {}}}], "properties": {"b": {"oneOf": [{"type": "object", "properties": {"c": {}}}]}}});
        let adapted = adapt(schema, false);
        assert_eq!(adapted["allOf"][0].get("additionalProperties"), None);
        assert_eq!(
            adapted["properties"]["b"]["anyOf"][0]["additionalProperties"],
            false
        );
        assert_eq!(adapted["properties"]["b"].get("oneOf"), None);
    }
}
