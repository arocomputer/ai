use std::net::IpAddr;

use crate::error::Error;

/// The parts of an absolute URL that decide where a credential goes.
pub(crate) struct Parts<'a> {
    /// In lowercase.
    pub scheme: String,
    /// Everything between the scheme and the path.
    pub authority: &'a str,
    /// The host without its port. An IPv6 address keeps its brackets.
    pub hostname: &'a str,
    pub path: &'a str,
}

pub(crate) fn parts(raw: &str) -> Option<Parts<'_>> {
    let (scheme, rest) = raw.split_once("://")?;
    if scheme.is_empty() || !scheme.bytes().all(|b| b.is_ascii_alphabetic()) {
        return None;
    }
    let end = rest.find(['/', '?', '#']).unwrap_or(rest.len());
    let (authority, path) = rest.split_at(end);
    let host = authority
        .rsplit_once('@')
        .map_or(authority, |(_, host)| host);
    let hostname = match host.strip_prefix('[') {
        // Only a port may follow the address, or the host would be another one.
        Some(_) => {
            let (address, port) = host.split_at(host.find(']')? + 1);
            let port = port.strip_prefix(':').unwrap_or(port);
            if !port.bytes().all(|b| b.is_ascii_digit()) {
                return None;
            }
            address
        }
        None => match host.rsplit_once(':') {
            Some((name, port)) if port.bytes().all(|b| b.is_ascii_digit()) => name,
            Some(_) => return None,
            None => host,
        },
    };
    Some(Parts {
        scheme: scheme.to_ascii_lowercase(),
        authority,
        hostname,
        path,
    })
}

/// A validated destination.
pub(crate) struct Target {
    pub url: String,
    /// The host and port, for messages.
    pub host: String,
}

/// Joins a route to an API root and validates the destination before a key
/// supplier can run. The root must name a host itself, or the route could
/// become one. Plain HTTP is allowed only for loopback hosts or anonymous
/// requests. A loopback host must be spelled the way a proxy bypass
/// recognizes: lowercase localhost or a loopback address.
pub(crate) fn trusted_url(root: &str, path: &str, anonymous: bool) -> Result<Target, Error> {
    let invalid = || Error::config("invalid base URL");
    let named = |raw: &str| parts(raw).is_some_and(|p| !p.hostname.is_empty());
    let raw = format!("{}{path}", root.trim_end_matches('/'));
    if !named(root)
        || raw
            .chars()
            .any(|c| c.is_whitespace() || c.is_control() || c == '\\')
    {
        return Err(invalid());
    }
    let target = parts(&raw)
        .filter(|p| !p.hostname.is_empty())
        .ok_or_else(invalid)?;
    let credentials = target.authority.contains('@');
    if !credentials
        && !target
            .authority
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b".-:[]".contains(&b))
    {
        return Err(invalid());
    }
    let address = target
        .hostname
        .trim_start_matches('[')
        .trim_end_matches(']')
        .parse::<IpAddr>();
    let local = target.hostname == "localhost" || address.is_ok_and(|ip| ip.is_loopback());
    let scheme = target.scheme.as_str();
    if credentials
        || raw.contains(['?', '#'])
        || (scheme != "https" && !(scheme == "http" && (local || anonymous)))
    {
        return Err(Error::config(
            "use a trusted HTTPS endpoint or a local HTTP server without URL credentials",
        ));
    }
    Ok(Target {
        host: target.authority.to_string(),
        url: raw,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_root_must_name_a_host_itself() {
        for root in [
            "https://",
            "https:///example.invalid/v1",
            "https://:8443/v1",
            "example.invalid/v1",
            " https://example.invalid",
        ] {
            assert!(
                trusted_url(root, "/chat/completions", false).is_err(),
                "{root}"
            );
        }
        assert_eq!(
            trusted_url("https://example.invalid/v1//", "/models", false)
                .unwrap()
                .url,
            "https://example.invalid/v1/models"
        );
    }

    #[test]
    fn plain_http_is_for_loopback_or_anonymous_requests() {
        assert!(trusted_url("http://example.invalid/v1", "/x", false).is_err());
        assert!(trusted_url("http://example.invalid/v1", "/x", true).is_ok());
        for root in [
            "http://localhost:8080/v1",
            "http://127.0.0.1:8080/v1",
            "http://[::1]:8080/v1",
        ] {
            assert!(trusted_url(root, "/x", false).is_ok(), "{root}");
        }
        for root in ["http://[::1]junk.example/v1", "http://[::1]:80evil/v1"] {
            assert!(trusted_url(root, "/x", false).is_err(), "{root}");
        }
        // A proxy bypass would not recognize this spelling as loopback.
        assert!(trusted_url("http://LOCALHOST:8080/v1", "/x", false).is_err());
    }

    #[test]
    fn credentials_queries_and_fragments_are_refused() {
        for root in [
            "https://u:p@example.invalid/v1",
            "https://example.invalid/v1?x=1",
            "https://example.invalid/v1#x",
        ] {
            assert!(trusted_url(root, "/x", false).is_err(), "{root}");
        }
    }
}
