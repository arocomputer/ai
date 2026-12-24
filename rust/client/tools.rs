use std::any::Any;
use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use serde::de::DeserializeOwned;

use crate::error::Error;
use crate::transport::js::{self, Rejected, Value};
use crate::turn::{Call, Tool};

impl Tool {
    /// A tool whose arguments [`decode`] reads into `T`. Add
    /// `#[serde(deny_unknown_fields)]` to reject arguments the schema doesn't
    /// name, and your own range and permission checks to the decoded value.
    pub fn typed<T: DeserializeOwned + Send + 'static>(
        name: impl Into<String>,
        description: impl Into<String>,
        schema: serde_json::Value,
    ) -> Tool {
        let mut tool = Tool::new(name, description, schema);
        tool.parse = Some(Arc::new(|arguments| {
            Ok(Box::new(serde_json::from_str::<T>(arguments)?) as Box<dyn Any + Send>)
        }));
        tool
    }
}

/// A call whose arguments passed its tool's decoder. Pass `call` to
/// [`answer`](crate::answer) to return the result.
#[derive(Debug)]
pub struct ParsedCall {
    pub call: Call,
    args: Box<dyn Any + Send>,
}

impl ParsedCall {
    /// The decoded arguments, when the call's tool was defined for `T`.
    pub fn args<T: 'static>(&self) -> Option<&T> {
        self.args.downcast_ref()
    }

    /// Takes the decoded arguments, or gives the call back when its tool was
    /// defined for another type.
    pub fn into_args<T: 'static>(self) -> Result<T, ParsedCall> {
        match self.args.downcast() {
            Ok(args) => Ok(*args),
            Err(args) => Err(ParsedCall {
                call: self.call,
                args,
            }),
        }
    }
}

/// Decodes a whole batch before the caller acts on any of it. It fails on an
/// unknown tool, a repeated or blank call ID, a repeated JSON key or arguments
/// the tool's type rejects. Plain callers can skip this and use
/// `Call::arguments` directly.
pub fn decode(calls: &[Call], tools: &[Tool]) -> Result<Vec<ParsedCall>, Error> {
    let mut parsers = HashMap::new();
    for tool in tools {
        let Some(parse) = &tool.parse else {
            return Err(Error::config(format!(
                "tool {} has no decoder, define it with tool or Tool::typed",
                tool.name
            )));
        };
        if parsers.insert(tool.name.as_str(), parse).is_some() {
            return Err(Error::config("duplicate tool name"));
        }
    }
    let rejected = |message: &str| Error::Call {
        message: message.into(),
        source: None,
    };
    let mut ids = HashSet::new();
    let mut parsed = Vec::with_capacity(calls.len());
    for call in calls {
        let Some(parse) = parsers
            .get(call.name.as_str())
            .filter(|_| !js::blank(&call.id) && ids.insert(&call.id))
        else {
            return Err(rejected("unknown tool or invalid call ID"));
        };
        match js::parse_unique(&call.arguments) {
            Ok(Value::Object(_)) => {}
            Ok(_) => return Err(rejected("expected object arguments")),
            Err(Rejected::Duplicate) => return Err(rejected("duplicate JSON key")),
            Err(Rejected::Invalid) => return Err(rejected("invalid JSON")),
        }
        let args = parse(&call.arguments).map_err(|source| Error::Call {
            message: source.to_string(),
            source: Some(source),
        })?;
        parsed.push(ParsedCall {
            call: call.clone(),
            args,
        });
    }
    Ok(parsed)
}
