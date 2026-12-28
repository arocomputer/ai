use std::future::poll_fn;
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use tokio::time::{Instant, timeout_at};

use crate::error::{BoxError, Error, ProviderError, exceeded, failed, timed_out};
use crate::protocols::anthropic::decode_anthropic;
use crate::protocols::chat::decode_chat;
use crate::protocols::responses::decode_responses;
use crate::transport::http::{self, Body, Method, Network, Transport};
use crate::transport::js::{self, Value};
use crate::transport::url::trusted_url;
use crate::turn::{Callback, Endpoint, Key, Limits, Reply, Request, Stats, tool_policy};

/// Which protocol's decoder reads the response.
pub(crate) enum Decoder {
    Responses { namespace: String },
    Chat { google: bool },
    Anthropic,
}

/// One dispatched server-sent event whose data is a JSON object.
pub(crate) struct Frame {
    event: String,
    pub data: Value,
    pub raw: String,
}

impl Frame {
    /// The event's type field, falling back to the SSE event name.
    pub(crate) fn kind(&self) -> &str {
        match self.data.at("type") {
            kind if kind.absent() => &self.event,
            kind => kind.str().unwrap_or(""),
        }
    }
}

/// When a limit that starts now runs out. A limit too long to count sets no deadline.
pub(crate) fn after(limit: Duration) -> Option<Instant> {
    Instant::now().checked_add(limit)
}

/// A response body with its byte limits and its first-byte and idle deadlines.
pub(crate) struct Reader {
    body: Body,
    deadline: Option<Instant>,
    phase: &'static str,
    idle: Option<Duration>,
    limits: Limits,
    /// An error response, which the smaller error limit also bounds.
    failed: bool,
    received: usize,
    /// Bytes received over every response of this exchange.
    pub total: u64,
}

impl Reader {
    pub(crate) fn new(
        body: Body,
        deadline: Option<Instant>,
        idle: Option<Duration>,
        limits: Limits,
        failed: bool,
        total: u64,
    ) -> Reader {
        Reader {
            body,
            deadline,
            phase: "first_byte",
            idle,
            limits,
            failed,
            received: 0,
            total,
        }
    }

    /// Returns the next bytes, or nothing at the end of the body.
    pub(crate) async fn chunk(&mut self) -> Result<Option<Vec<u8>>, Error> {
        loop {
            let next = poll_fn(|cx| self.body.as_mut().poll_next(cx));
            let item = match self.deadline {
                Some(deadline) => timeout_at(deadline, next)
                    .await
                    .map_err(|_| timed_out(self.phase))?,
                None => next.await,
            };
            let bytes = match item {
                None => return Ok(None),
                Some(Err(_)) => {
                    return Err(ProviderError::new(
                        "the response stream was interrupted",
                        0,
                        "stream_interrupted",
                    )
                    .into());
                }
                Some(Ok(bytes)) => bytes,
            };
            if bytes.is_empty() {
                continue;
            }
            self.phase = "idle";
            self.deadline = self.idle.and_then(after);
            self.received += bytes.len();
            self.total += bytes.len() as u64;
            if self.total > self.limits.response as u64 {
                return Err(exceeded("response"));
            }
            if self.failed && self.received > self.limits.error {
                return Err(exceeded("error"));
            }
            return Ok(Some(bytes));
        }
    }

    /// Reads to the end. Bytes that arrived before a failure come back with it.
    pub(crate) async fn all(&mut self) -> (Vec<u8>, Option<Error>) {
        let mut data = Vec::new();
        loop {
            match self.chunk().await {
                Ok(Some(bytes)) => data.extend_from_slice(&bytes),
                Ok(None) => return (data, None),
                Err(error) => return (data, Some(error)),
            }
        }
    }
}

/// Server-sent event state for one response. Dispatch requires a blank line,
/// so the end of the body never flushes a pending frame. Lines end in CR, LF
/// or CRLF.
#[derive(Default)]
struct Events {
    buf: Vec<u8>,
    pos: usize,
    line: Vec<u8>,
    /// Bytes of `line` already checked as whole UTF-8 sequences.
    valid: usize,
    data: Option<Vec<String>>,
    event: String,
    size: usize,
    cr: bool,
    begun: bool,
    done: bool,
}

fn malformed() -> Error {
    ProviderError::new("invalid UTF-8 in event", 200, "").into()
}

/// Returns how many leading bytes are whole UTF-8 sequences. It stops before
/// a sequence cut short at the end, which the next read may complete, and
/// reports false for bytes that can never be valid.
fn well_formed(bytes: &[u8]) -> (usize, bool) {
    match std::str::from_utf8(bytes) {
        Ok(_) => (bytes.len(), true),
        Err(error) => (error.valid_up_to(), error.error_len().is_none()),
    }
}

/// One bounded HTTP exchange: its response, its statistics and where its text goes.
pub(crate) struct Exchange {
    reader: Option<Reader>,
    events: Events,
    event_limit: usize,
    stats: Stats,
    start: Instant,
    output: Option<u64>,
    on_text: Option<Callback<str>>,
    on_stats: Option<Callback<Stats>>,
}

impl Exchange {
    /// Passes provisional text to the caller.
    pub(crate) fn text(&mut self, delta: &str) {
        if delta.is_empty() {
            return;
        }
        if self.stats.first_text.is_none() {
            self.stats.first_text = Some(self.start.elapsed().max(Duration::from_nanos(1)));
        }
        if let Some(on_text) = &self.on_text {
            on_text.call(delta);
        }
    }

    /// Returns the following frame, or nothing at a clean end of stream.
    pub(crate) async fn next(&mut self) -> Result<Option<Frame>, Error> {
        let limit = self.event_limit;
        let e = &mut self.events;
        while !e.done {
            if e.pos == e.buf.len() {
                let (checked, ok) = well_formed(&e.line[e.valid..]);
                e.valid += checked;
                if !ok {
                    return Err(malformed());
                }
                let Some(reader) = self.reader.as_mut() else {
                    break;
                };
                match reader.chunk().await? {
                    Some(bytes) => (e.buf, e.pos) = (bytes, 0),
                    None => break,
                }
                continue;
            }
            let b = e.buf[e.pos];
            if !matches!(b, b'\r' | b'\n') {
                let text = &e.buf[e.pos..];
                let end = text.iter().position(|b| matches!(b, b'\r' | b'\n'));
                let text = &text[..end.unwrap_or(text.len())];
                e.cr = false;
                e.size += text.len();
                if e.size > limit {
                    return Err(exceeded("event"));
                }
                e.line.extend_from_slice(text);
                e.pos += text.len();
                continue;
            }
            e.pos += 1;
            if e.cr && b == b'\n' {
                e.cr = false;
                if e.size > 0 {
                    e.size += 1;
                    if e.size > limit {
                        return Err(exceeded("event"));
                    }
                }
                continue;
            }
            e.cr = b == b'\r';
            e.size += 1;
            if e.size > limit {
                return Err(exceeded("event"));
            }
            let mut line =
                String::from_utf8(std::mem::take(&mut e.line)).map_err(|_| malformed())?;
            e.valid = 0;
            if !e.begun {
                e.begun = true;
                if let Some(rest) = line.strip_prefix('\u{feff}') {
                    line = rest.to_string();
                }
            }
            if line.is_empty() {
                e.size = 0;
                let event = std::mem::take(&mut e.event);
                let Some(data) = e.data.take() else { continue };
                let raw = data.join("\n");
                if raw == "[DONE]" {
                    e.done = true;
                    return Ok(None);
                }
                return match js::parse(&raw) {
                    Some(data @ Value::Object(_)) => Ok(Some(Frame { event, data, raw })),
                    _ => Err(ProviderError::new("invalid event data", 200, "").into()),
                };
            } else if let Some(name) = line.strip_prefix("event:") {
                e.event = name.trim().to_string();
            } else if line == "data" {
                e.data.get_or_insert_default().push(String::new());
            } else if let Some(data) = line.strip_prefix("data:") {
                e.data
                    .get_or_insert_default()
                    .push(data.strip_prefix(' ').unwrap_or(data).to_string());
            }
        }
        if e.done {
            return Ok(None);
        }
        e.done = true;
        if e.size > 0 || !e.line.is_empty() || e.data.is_some() {
            return Err(ProviderError::new("truncated event data", 0, "stream_interrupted").into());
        }
        Ok(None)
    }
}

impl Drop for Exchange {
    /// Reports the statistics however the exchange ended, including a cancelled one.
    fn drop(&mut self) {
        let Some(on_stats) = self.on_stats.take() else {
            return;
        };
        if let Some(reader) = &self.reader {
            self.stats.received = reader.total;
        }
        self.stats.elapsed = self.start.elapsed();
        if let Some(tokens) = self.output {
            if !self.stats.elapsed.is_zero() {
                self.stats.speed = Some(tokens as f64 / self.stats.elapsed.as_secs_f64());
            }
        }
        on_stats.call(&self.stats);
    }
}

fn transport(endpoint: &Endpoint) -> Arc<dyn Transport> {
    endpoint
        .transport
        .clone()
        .unwrap_or_else(|| Arc::new(Network))
}

/// Asks for the credential of one attempt. An anonymous request has none.
pub(crate) async fn credential(key: &Key, renew: bool) -> Result<String, Error> {
    match key {
        Key::None => Ok(String::new()),
        Key::Fixed(key) => Ok(key.clone()),
        Key::Supplied(supply) => supply(renew).await.map_err(Error::Key),
    }
}

pub(crate) fn unreachable(host: &str, error: BoxError) -> Error {
    let mut failure = ProviderError::new(format!("cannot reach {host}"), 0, "");
    failure.detail = Some(error.to_string());
    failure.into()
}

/// Performs one bounded HTTP exchange, including at most one renewal after a
/// 401. It replays nothing else.
pub(crate) async fn send(
    endpoint: &Endpoint,
    path: &str,
    auth: fn(&str) -> Vec<(&'static str, String)>,
    request: &Request,
    body: Value,
    decoder: Decoder,
) -> Result<Reply, Error> {
    let turn = &request.turn;
    let policy = tool_policy(turn)?;
    endpoint.timeout.check()?;
    if turn.max_tokens == Some(0) {
        return Err(Error::config("max_tokens must be positive"));
    }
    let limits = endpoint.limits.resolved();
    let target = trusted_url(&endpoint.base_url, path, endpoint.key.anonymous())?;
    let transport = transport(endpoint);
    let start = Instant::now();
    let mut exchange = Exchange {
        reader: None,
        events: Events::default(),
        event_limit: limits.event,
        stats: Stats::default(),
        start,
        output: None,
        on_text: request.on_text.clone(),
        on_stats: turn.on_stats.clone(),
    };
    let run = async {
        let mut payload = body.encode().into_bytes();
        if payload.len() > limits.request {
            return Err(exceeded("request"));
        }
        let mut attempt = 0;
        loop {
            let key = credential(&endpoint.key, attempt > 0).await?;
            let mut headers = vec![
                ("content-type".to_string(), "application/json".to_string()),
                ("accept".to_string(), "text/event-stream".to_string()),
                (
                    "user-agent".to_string(),
                    if endpoint.app.is_empty() {
                        "arocomputer-ai".into()
                    } else {
                        endpoint.app.clone()
                    },
                ),
            ];
            if !key.is_empty() {
                headers.extend(
                    auth(&key)
                        .into_iter()
                        .map(|(name, value)| (name.to_string(), value)),
                );
            }
            if !turn.session.is_empty() {
                headers.push(("x-opencode-session".into(), turn.session.clone()));
            }
            let deadline = endpoint.timeout.first_byte.and_then(after);
            exchange.stats.requests += 1;
            exchange.stats.sent += payload.len() as u64;
            let sending = transport.send(http::Request {
                method: Method::Post,
                url: target.url.clone(),
                headers,
                // Only a refused supplied key sends the body again.
                body: if attempt == 0 && matches!(endpoint.key, Key::Supplied(_)) {
                    payload.clone()
                } else {
                    std::mem::take(&mut payload)
                },
            });
            let response = match deadline {
                Some(deadline) => timeout_at(deadline, sending)
                    .await
                    .map_err(|_| timed_out("first_byte"))?,
                None => sending.await,
            }
            .map_err(|error| unreachable(&target.host, error))?;
            exchange.stats.request_id = response
                .header("x-request-id")
                .or(response.header("request-id"))
                .filter(|id| !id.is_empty())
                .map(str::to_string);
            let ok = (200..=299).contains(&response.status);
            let wait = retry_after(response.header("retry-after").unwrap_or(""));
            let total = exchange.reader.as_ref().map_or(0, |reader| reader.total);
            let reader = exchange.reader.insert(Reader::new(
                response.body,
                deadline,
                endpoint.timeout.idle,
                limits,
                !ok,
                total,
            ));
            if !ok {
                let (text, error) = reader.all().await;
                // The status and Retry-After still count when the explanation is cut off.
                if let Some(error) = error.filter(|error| error.code() != "stream_interrupted") {
                    return Err(error);
                }
                if response.status == 401
                    && attempt == 0
                    && matches!(endpoint.key, Key::Supplied(_))
                {
                    attempt += 1;
                    continue;
                }
                let mut failure = decode_error(response.status, &text);
                failure.wait = wait;
                return Err(failure.into());
            }
            exchange.events = Events::default();
            let mut reply = match &decoder {
                Decoder::Responses { namespace } => {
                    decode_responses(&mut exchange, namespace).await?
                }
                Decoder::Chat { google } => decode_chat(&mut exchange, *google).await?,
                Decoder::Anthropic => decode_anthropic(&mut exchange).await?,
            };
            if let Some(policy) = &policy {
                policy(&reply)?;
            }
            exchange.output = reply.usage.map(|usage| usage.output);
            exchange.stats.outcome = Some(reply.outcome);
            reply.request_id = exchange.stats.request_id.clone();
            return Ok(reply);
        }
    };
    match endpoint
        .timeout
        .total
        .and_then(|limit| start.checked_add(limit))
    {
        Some(deadline) => timeout_at(deadline, run)
            .await
            .unwrap_or(Err(Error::Deadline)),
        None => run.await,
    }
}

fn days_from_civil(year: i64, month: i64, day: i64) -> i64 {
    let y = if month <= 2 { year - 1 } else { year };
    let era = y.div_euclid(400);
    let yoe = y.rem_euclid(400);
    let doy = (153 * (month + if month > 2 { -3 } else { 9 }) + 2) / 5 + day - 1;
    era * 146097 + yoe * 365 + yoe / 4 - yoe / 100 + doy - 719468
}

/// Reads the three date formats HTTP allows, as seconds since 1970.
fn http_date(value: &str) -> Option<i64> {
    let tokens: Vec<&str> = value
        .split([' ', ',', '-'])
        .filter(|token| !token.is_empty())
        .collect();
    let (day, month, year, time) = match tokens.as_slice() {
        [_, day, month, year, time, "GMT"] => (day, month, year, time),
        [_, month, day, time, year] => (day, month, year, time),
        _ => return None,
    };
    let month = [
        "jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec",
    ]
    .iter()
    .position(|name| name.eq_ignore_ascii_case(month))? as i64
        + 1;
    let number = |text: &str| {
        text.bytes()
            .all(|b| b.is_ascii_digit())
            .then(|| text.parse::<i64>().ok())
            .flatten()
    };
    let day = number(day)?;
    // HTTP writes a year in four digits, or two in its oldest format. Longer ones would overflow.
    if !matches!(year.len(), 2 | 4) {
        return None;
    }
    let mut year_number = number(year)?;
    if year.len() == 2 {
        year_number += if year_number >= 69 { 1900 } else { 2000 };
    }
    let clock: Vec<i64> = time.split(':').map(number).collect::<Option<_>>()?;
    let [hour, minute, second] = clock.as_slice() else {
        return None;
    };
    if !(1..=31).contains(&day) || *hour > 23 || *minute > 59 || *second > 60 {
        return None;
    }
    Some(days_from_civil(year_number, month, day) * 86400 + hour * 3600 + minute * 60 + second)
}

/// Reads delta seconds or an HTTP date. Anything else is ignored, so a
/// malformed number can't be misread as a date.
pub(crate) fn retry_after(value: &str) -> Option<Duration> {
    if !value.is_empty() && value.bytes().all(|b| b.is_ascii_digit()) {
        return Some(Duration::from_secs(
            value
                .parse()
                .unwrap_or(u64::MAX)
                .min(i64::MAX as u64 / 1_000_000_000),
        ));
    }
    let when = http_date(value)?;
    let now = SystemTime::now().duration_since(UNIX_EPOCH).ok()?;
    Some(Duration::from_secs(when.max(0) as u64).saturating_sub(now))
}

/// Reads the common provider error shapes without failing on any body.
pub(crate) fn decode_error(status: u16, body: &[u8]) -> ProviderError {
    let text = String::from_utf8_lossy(body);
    let content = text.strip_prefix('\u{feff}').unwrap_or(&text);
    let (mut code, mut explanation) = (String::new(), String::new());
    match js::parse(content) {
        Some(value) if !matches!(value, Value::Null) => {
            let nested = value.at("error");
            let detail = if nested.object().is_some() {
                nested
            } else {
                &value
            };
            if let Some(message) = detail
                .at("message")
                .str()
                .filter(|message| !message.is_empty())
            {
                explanation = message.into();
            } else if let Some(message) = nested.str().filter(|message| !message.is_empty()) {
                explanation = message.into();
            } else if let Some(message) = value.at("detail").str() {
                explanation = message.into();
            }
            let id = [detail.at("code"), detail.at("type")]
                .into_iter()
                .find(|v| !v.absent());
            if let Some(id) = id {
                code = id.text();
            }
        }
        _ => {
            // Cut at 300 UTF-16 units, as a JavaScript client slices its strings.
            let mut units = 0;
            for c in js::trim(content).chars() {
                units += c.len_utf16();
                if units > 300 {
                    if units == 301 && c.len_utf16() == 2 {
                        explanation.push('\u{fffd}');
                    }
                    break;
                }
                explanation.push(c);
            }
        }
    }
    failed(&format!("HTTP {status}"), status, code, explanation)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_every_http_date_format() {
        for date in [
            "Sun, 06 Nov 1994 08:49:37 GMT",
            "Sunday, 06-Nov-94 08:49:37 GMT",
            "Sun Nov  6 08:49:37 1994",
        ] {
            assert_eq!(http_date(date), Some(784111777), "{date}");
        }
        assert_eq!(http_date("Sun, 06 Nov 1994 08:49:37 PST"), None);
        assert_eq!(http_date("1e3"), None);
        assert_eq!(http_date("Sun, 06 Nov 99999999999999 08:49:37 GMT"), None);
    }

    #[test]
    fn retry_after_ignores_what_is_neither_seconds_nor_a_date() {
        assert_eq!(retry_after("7"), Some(Duration::from_secs(7)));
        assert_eq!(retry_after("0"), Some(Duration::ZERO));
        assert_eq!(
            retry_after("Thu, 01 Jan 1970 00:00:00 GMT"),
            Some(Duration::ZERO)
        );
        for value in ["", "-5", "1e3", "soon", " 7"] {
            assert_eq!(retry_after(value), None, "{value:?}");
        }
    }
}
