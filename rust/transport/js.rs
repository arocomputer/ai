//! Untyped provider JSON, read with the distinctions JavaScript makes and the
//! wire contract depends on: a missing field is not null, and 1.0 is an
//! integer. Every client must accept and reject the same documents.

use std::collections::BTreeMap;

pub(crate) type Object = BTreeMap<String, Value>;

/// One JSON value. `Undefined` is a field that is absent, as opposed to null.
/// `Raw` is JSON text an encoder writes as it is and a parser never produces.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Value {
    Undefined,
    Null,
    Bool(bool),
    /// A number as the document wrote it.
    Number(String),
    String(String),
    Array(Vec<Value>),
    Object(Object),
    Raw(String),
}

/// The largest integer JavaScript holds exactly.
pub(crate) const MAX_SAFE: u64 = (1 << 53) - 1;

const MAX_DEPTH: usize = 512;

static UNDEFINED: Value = Value::Undefined;

impl Value {
    /// Reads a field. Anything but an object has no fields.
    pub(crate) fn at(&self, key: &str) -> &Value {
        match self {
            Value::Object(fields) => fields.get(key).unwrap_or(&UNDEFINED),
            _ => &UNDEFINED,
        }
    }

    /// True for a missing field and for JSON null.
    pub(crate) fn absent(&self) -> bool {
        matches!(self, Value::Undefined | Value::Null)
    }

    pub(crate) fn undefined(&self) -> bool {
        matches!(self, Value::Undefined)
    }

    pub(crate) fn str(&self) -> Option<&str> {
        match self {
            Value::String(s) => Some(s),
            _ => None,
        }
    }

    pub(crate) fn is(&self, text: &str) -> bool {
        self.str() == Some(text)
    }

    pub(crate) fn array(&self) -> Option<&[Value]> {
        match self {
            Value::Array(items) => Some(items),
            _ => None,
        }
    }

    pub(crate) fn object(&self) -> Option<&Object> {
        match self {
            Value::Object(fields) => Some(fields),
            _ => None,
        }
    }

    pub(crate) fn number(&self) -> Option<f64> {
        match self {
            Value::Number(n) => n.parse().ok(),
            _ => None,
        }
    }

    /// Converts to a boolean as JavaScript does.
    pub(crate) fn truthy(&self) -> bool {
        match self {
            Value::Undefined | Value::Null => false,
            Value::Bool(b) => *b,
            Value::String(s) => !s.is_empty(),
            Value::Number(_) => self.number().is_some_and(|f| f != 0.0 && !f.is_nan()),
            _ => true,
        }
    }

    /// Compares scalars by value. Objects and arrays never match.
    pub(crate) fn same(&self, other: &Value) -> bool {
        match (self, other) {
            (Value::Undefined, Value::Undefined) | (Value::Null, Value::Null) => true,
            (Value::Bool(a), Value::Bool(b)) => a == b,
            (Value::String(a), Value::String(b)) => a == b,
            (Value::Number(_), Value::Number(_)) => {
                self.number() == other.number() && self.number().is_some()
            }
            _ => false,
        }
    }

    /// Accepts a number that is an integer within the safe range, and not negative.
    pub(crate) fn index(&self) -> Option<u64> {
        let f = self.number()?;
        (f >= 0.0 && f.trunc() == f && f <= MAX_SAFE as f64).then_some(f as u64)
    }

    /// Converts a scalar the way a template would: numbers without a trailing
    /// ".0", and nothing useful for objects.
    pub(crate) fn text(&self) -> String {
        match self {
            Value::String(s) => s.clone(),
            Value::Bool(b) => b.to_string(),
            Value::Number(n) => self.number().map_or_else(|| n.clone(), |f| f.to_string()),
            Value::Null => "null".into(),
            Value::Undefined => "undefined".into(),
            Value::Array(items) => {
                let parts: Vec<String> = items
                    .iter()
                    .map(|v| if v.absent() { String::new() } else { v.text() })
                    .collect();
                parts.join(",")
            }
            Value::Object(_) | Value::Raw(_) => "[object Object]".into(),
        }
    }

    /// Serializes a request body the way `JSON.stringify` would, so byte
    /// limits count what a JavaScript client would send.
    pub(crate) fn encode(&self) -> String {
        let mut out = String::new();
        self.write(&mut out);
        out
    }

    fn write(&self, out: &mut String) {
        match self {
            Value::Undefined | Value::Null => out.push_str("null"),
            Value::Bool(b) => out.push_str(if *b { "true" } else { "false" }),
            Value::Number(n) | Value::Raw(n) => out.push_str(n),
            Value::String(s) => quote(s, out),
            Value::Array(items) => {
                out.push('[');
                for (i, item) in items.iter().enumerate() {
                    if i > 0 {
                        out.push(',');
                    }
                    item.write(out);
                }
                out.push(']');
            }
            Value::Object(fields) => {
                out.push('{');
                let mut first = true;
                for (key, value) in fields {
                    if value.undefined() {
                        continue;
                    }
                    if !first {
                        out.push(',');
                    }
                    first = false;
                    quote(key, out);
                    out.push(':');
                    value.write(out);
                }
                out.push('}');
            }
        }
    }
}

fn quote(s: &str, out: &mut String) {
    out.push('"');
    let mut rest = s;
    while let Some(at) = rest.find(|c: char| c < ' ' || c == '"' || c == '\\') {
        out.push_str(&rest[..at]);
        match rest.as_bytes()[at] {
            b'"' => out.push_str("\\\""),
            b'\\' => out.push_str("\\\\"),
            b'\n' => out.push_str("\\n"),
            b'\r' => out.push_str("\\r"),
            b'\t' => out.push_str("\\t"),
            8 => out.push_str("\\b"),
            12 => out.push_str("\\f"),
            c => out.push_str(&format!("\\u{c:04x}")),
        }
        rest = &rest[at + 1..];
    }
    out.push_str(rest);
    out.push('"');
}

impl From<&str> for Value {
    fn from(s: &str) -> Self {
        Value::String(s.into())
    }
}
impl From<String> for Value {
    fn from(s: String) -> Self {
        Value::String(s)
    }
}
impl From<&String> for Value {
    fn from(s: &String) -> Self {
        Value::String(s.clone())
    }
}
impl From<bool> for Value {
    fn from(b: bool) -> Self {
        Value::Bool(b)
    }
}
impl From<u64> for Value {
    fn from(n: u64) -> Self {
        Value::Number(n.to_string())
    }
}
impl From<u32> for Value {
    fn from(n: u32) -> Self {
        Value::Number(n.to_string())
    }
}
impl From<usize> for Value {
    fn from(n: usize) -> Self {
        Value::Number(n.to_string())
    }
}
impl From<Vec<Value>> for Value {
    fn from(items: Vec<Value>) -> Self {
        Value::Array(items)
    }
}
impl From<Object> for Value {
    fn from(fields: Object) -> Self {
        Value::Object(fields)
    }
}

/// Builds an object value from `"key" => value` pairs.
macro_rules! object {
    ($($key:literal => $value:expr),* $(,)?) => {{
        #[allow(unused_mut)]
        let mut fields = $crate::transport::js::Object::new();
        $(fields.insert($key.to_string(), $crate::transport::js::Value::from($value));)*
        $crate::transport::js::Value::Object(fields)
    }};
}
pub(crate) use object;

/// Sets a field on an object value. Other values are left alone.
pub(crate) fn set(target: &mut Value, key: &str, value: impl Into<Value>) {
    if let Value::Object(fields) = target {
        fields.insert(key.into(), value.into());
    }
}

/// Removes the whitespace JavaScript's `trim` does, including a byte order mark.
pub(crate) fn trim(s: &str) -> &str {
    s.trim_matches(|c: char| c.is_whitespace() || c == '\u{feff}')
}

/// Whether `s` is empty after `trim`.
pub(crate) fn blank(s: &str) -> bool {
    trim(s).is_empty()
}

/// Why a document was rejected.
#[derive(Debug, PartialEq)]
pub(crate) enum Rejected {
    Invalid,
    Duplicate,
}

/// Decodes one complete JSON document, keeping numbers as written. A repeated
/// key keeps its last value, as `JSON.parse` does.
pub(crate) fn parse(data: &str) -> Option<Value> {
    let mut parser = Parser {
        s: data.as_bytes(),
        i: 0,
        repeated: false,
    };
    parser.document()
}

/// Accepts one JSON document whose objects never repeat a key. A decoder
/// would silently keep the last value, hiding the earlier one from the
/// application's validator.
pub(crate) fn parse_unique(data: &str) -> Result<Value, Rejected> {
    let mut parser = Parser {
        s: data.as_bytes(),
        i: 0,
        repeated: false,
    };
    let value = parser.document().ok_or(Rejected::Invalid)?;
    if parser.repeated {
        Err(Rejected::Duplicate)
    } else {
        Ok(value)
    }
}

/// Returns the text of an object's member exactly as the document wrote it.
/// Replay sends these bytes back, so a signed item survives unchanged. Like
/// `elements` and `members`, it reads only a document `parse` accepted.
pub(crate) fn member<'a>(data: &'a str, key: &str) -> Option<&'a str> {
    let mut found = None;
    for (name, text) in members(data)? {
        if name == key {
            found = Some(text);
        }
    }
    found
}

/// Returns the text of each element of an array document.
pub(crate) fn elements(data: &str) -> Option<Vec<&str>> {
    let mut parser = Parser {
        s: data.as_bytes(),
        i: 0,
        repeated: false,
    };
    parser.space();
    if parser.next()? != b'[' {
        return None;
    }
    let mut items = Vec::new();
    parser.space();
    if parser.peek() == Some(b']') {
        return Some(items);
    }
    loop {
        parser.space();
        let start = parser.i;
        parser.skip()?;
        items.push(&data[start..parser.i]);
        parser.space();
        match parser.next()? {
            b',' => {}
            b']' => return Some(items),
            _ => return None,
        }
    }
}

/// Returns each member of an object document with its text, in document order.
pub(crate) fn members(data: &str) -> Option<Vec<(String, &str)>> {
    let mut parser = Parser {
        s: data.as_bytes(),
        i: 0,
        repeated: false,
    };
    parser.space();
    if parser.next()? != b'{' {
        return None;
    }
    let mut fields = Vec::new();
    parser.space();
    if parser.peek() == Some(b'}') {
        return Some(fields);
    }
    loop {
        parser.space();
        let name = parser.string()?;
        parser.space();
        if parser.next()? != b':' {
            return None;
        }
        parser.space();
        let start = parser.i;
        parser.skip()?;
        fields.push((name, &data[start..parser.i]));
        parser.space();
        match parser.next()? {
            b',' => {}
            b'}' => return Some(fields),
            _ => return None,
        }
    }
}

/// Removes the whitespace between the tokens of a valid JSON document and
/// changes nothing else.
pub(crate) fn compact(data: &str) -> String {
    let mut out = String::with_capacity(data.len());
    let (mut quoted, mut escaped) = (false, false);
    for c in data.chars() {
        if quoted {
            out.push(c);
            (quoted, escaped) = (escaped || c != '"', !escaped && c == '\\');
        } else if !matches!(c, ' ' | '\t' | '\n' | '\r') {
            quoted = c == '"';
            out.push(c);
        }
    }
    out
}
struct Parser<'a> {
    s: &'a [u8],
    i: usize,
    repeated: bool,
}

impl Parser<'_> {
    fn peek(&self) -> Option<u8> {
        self.s.get(self.i).copied()
    }

    fn next(&mut self) -> Option<u8> {
        let b = self.peek()?;
        self.i += 1;
        Some(b)
    }

    fn space(&mut self) {
        while matches!(self.peek(), Some(b' ' | b'\t' | b'\n' | b'\r')) {
            self.i += 1;
        }
    }

    fn document(&mut self) -> Option<Value> {
        self.space();
        let value = self.value(0)?;
        self.space();
        (self.i == self.s.len()).then_some(value)
    }

    fn literal(&mut self, word: &str, value: Value) -> Option<Value> {
        if self.s[self.i..].starts_with(word.as_bytes()) {
            self.i += word.len();
            Some(value)
        } else {
            None
        }
    }

    fn value(&mut self, depth: usize) -> Option<Value> {
        if depth > MAX_DEPTH {
            return None;
        }
        match self.peek()? {
            b'n' => self.literal("null", Value::Null),
            b't' => self.literal("true", Value::Bool(true)),
            b'f' => self.literal("false", Value::Bool(false)),
            b'"' => self.string().map(Value::String),
            b'[' => {
                self.i += 1;
                let mut items = Vec::new();
                self.space();
                if self.peek() == Some(b']') {
                    self.i += 1;
                    return Some(Value::Array(items));
                }
                loop {
                    self.space();
                    items.push(self.value(depth + 1)?);
                    self.space();
                    match self.next()? {
                        b',' => {}
                        b']' => return Some(Value::Array(items)),
                        _ => return None,
                    }
                }
            }
            b'{' => {
                self.i += 1;
                let mut fields = Object::new();
                self.space();
                if self.peek() == Some(b'}') {
                    self.i += 1;
                    return Some(Value::Object(fields));
                }
                loop {
                    self.space();
                    let key = self.string()?;
                    self.space();
                    if self.next()? != b':' {
                        return None;
                    }
                    self.space();
                    let value = self.value(depth + 1)?;
                    if fields.insert(key, value).is_some() {
                        self.repeated = true;
                    }
                    self.space();
                    match self.next()? {
                        b',' => {}
                        b'}' => return Some(Value::Object(fields)),
                        _ => return None,
                    }
                }
            }
            b'-' | b'0'..=b'9' => self.number(),
            _ => None,
        }
    }

    /// Passes one value of a document `parse` accepted, without building it.
    fn skip(&mut self) -> Option<()> {
        let mut depth = 0usize;
        loop {
            match self.next()? {
                b'{' | b'[' => depth += 1,
                b'}' | b']' => depth = depth.checked_sub(1)?,
                b'"' => loop {
                    match self.next()? {
                        b'"' => break,
                        b'\\' => self.i += 1,
                        _ => {}
                    }
                },
                b',' | b':' | b' ' | b'\t' | b'\n' | b'\r' => continue,
                _ => {
                    while !matches!(
                        self.peek(),
                        None | Some(b',' | b']' | b'}' | b' ' | b'\t' | b'\n' | b'\r')
                    ) {
                        self.i += 1;
                    }
                }
            }
            if depth == 0 {
                return Some(());
            }
        }
    }

    fn digits(&mut self) -> usize {
        let start = self.i;
        while matches!(self.peek(), Some(b'0'..=b'9')) {
            self.i += 1;
        }
        self.i - start
    }

    fn number(&mut self) -> Option<Value> {
        let start = self.i;
        if self.peek() == Some(b'-') {
            self.i += 1;
        }
        if self.peek()? == b'0' {
            self.i += 1;
        } else if self.digits() == 0 {
            return None;
        }
        if self.peek() == Some(b'.') {
            self.i += 1;
            if self.digits() == 0 {
                return None;
            }
        }
        if matches!(self.peek(), Some(b'e' | b'E')) {
            self.i += 1;
            if matches!(self.peek(), Some(b'+' | b'-')) {
                self.i += 1;
            }
            if self.digits() == 0 {
                return None;
            }
        }
        Some(Value::Number(
            String::from_utf8_lossy(&self.s[start..self.i]).into_owned(),
        ))
    }

    fn hex(&mut self) -> Option<u32> {
        let digits = self.s.get(self.i..self.i + 4)?;
        let unit = u32::from_str_radix(std::str::from_utf8(digits).ok()?, 16).ok()?;
        if !digits.iter().all(u8::is_ascii_hexdigit) {
            return None;
        }
        self.i += 4;
        Some(unit)
    }

    fn string(&mut self) -> Option<String> {
        if self.next()? != b'"' {
            return None;
        }
        let mut out = Vec::new();
        loop {
            match self.next()? {
                b'"' => return String::from_utf8(out).ok(),
                b'\\' => {
                    let c = match self.next()? {
                        b'"' => '"',
                        b'\\' => '\\',
                        b'/' => '/',
                        b'b' => '\u{8}',
                        b'f' => '\u{c}',
                        b'n' => '\n',
                        b'r' => '\r',
                        b't' => '\t',
                        b'u' => {
                            let unit = self.hex()?;
                            let mut point = unit;
                            if (0xd800..0xdc00).contains(&unit)
                                && self.s[self.i..].starts_with(b"\\u")
                            {
                                let saved = self.i;
                                self.i += 2;
                                match self.hex() {
                                    Some(low) if (0xdc00..0xe000).contains(&low) => {
                                        point = 0x10000 + ((unit - 0xd800) << 10) + (low - 0xdc00);
                                    }
                                    _ => self.i = saved,
                                }
                            }
                            // A lone surrogate has no place in a Rust string.
                            char::from_u32(point).unwrap_or('\u{fffd}')
                        }
                        _ => return None,
                    };
                    out.extend_from_slice(c.encode_utf8(&mut [0; 4]).as_bytes());
                }
                b if b < 0x20 => return None,
                _ => {
                    let start = self.i - 1;
                    while self
                        .peek()
                        .is_some_and(|b| b >= 0x20 && b != b'"' && b != b'\\')
                    {
                        self.i += 1;
                    }
                    out.extend_from_slice(&self.s[start..self.i]);
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn keeps_missing_apart_from_null_and_numbers_as_written() {
        let v = parse(r#"{"a":null,"n":1.0,"big":12345678901234567890}"#).unwrap();
        assert!(v.at("a").absent() && !v.at("a").undefined());
        assert!(v.at("b").undefined());
        assert_eq!(v.at("n").index(), Some(1));
        assert_eq!(v.at("big").index(), None);
        assert_eq!(v.at("n").text(), "1");
    }

    #[test]
    fn rejects_what_a_strict_parser_rejects() {
        for bad in [
            "",
            "{",
            "01",
            "1.",
            "[1,]",
            "{\"a\":1,}",
            "\"\u{1}\"",
            "nul",
            "1 2",
            "'a'",
            "\"\\x\"",
            "-",
        ] {
            assert_eq!(parse(bad), None, "{bad}");
        }
        let deep = "[".repeat(600) + &"]".repeat(600);
        assert_eq!(parse(&deep), None);
    }

    #[test]
    fn finds_repeated_keys_through_escapes_only_at_one_depth() {
        assert_eq!(
            parse_unique(r#"{"id":1,"\u0069d":2}"#),
            Err(Rejected::Duplicate)
        );
        assert!(parse_unique(r#"{"a":{"a":1},"b":["a","a"]}"#).is_ok());
        assert_eq!(parse_unique("{} x"), Err(Rejected::Invalid));
    }

    #[test]
    fn member_text_is_untouched() {
        let doc = r#"{"item" : {"b":1, "a":"\u00e9"} ,"item2":[1 ,2]}"#;
        assert_eq!(member(doc, "item"), Some(r#"{"b":1, "a":"\u00e9"}"#));
        assert_eq!(
            elements(member(doc, "item2").unwrap()),
            Some(vec!["1", "2"])
        );
        assert_eq!(member(doc, "none"), None);
        let doc = r#"{"a":{"b":"]}\"\\"},"n":[ -1e2 , ",", [] ],"t":true}"#;
        assert_eq!(member(doc, "a"), Some(r#"{"b":"]}\"\\"}"#));
        assert_eq!(
            elements(member(doc, "n").unwrap()),
            Some(vec!["-1e2", r#"",""#, "[]"])
        );
        assert_eq!(member(doc, "t"), Some("true"));
    }

    #[test]
    fn encodes_like_json_stringify() {
        let v = object! {"text" => "a\"b\n<\u{1}é", "raw" => Value::Raw("{\"k\": 1}".into()), "gone" => Value::Undefined};
        assert_eq!(
            v.encode(),
            "{\"raw\":{\"k\": 1},\"text\":\"a\\\"b\\n<\\u0001é\"}"
        );
    }

    #[test]
    fn pairs_surrogates_and_replaces_lone_ones() {
        assert_eq!(parse(r#""\ud83c\udf0d""#), Some(Value::String("🌍".into())));
        assert_eq!(
            parse(r#""\ud83cx""#),
            Some(Value::String("\u{fffd}x".into()))
        );
    }
}
