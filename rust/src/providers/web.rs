//! What a browser sign-in needs: URL-safe base64, random secrets, the PKCE
//! challenge and query strings.

use aws_lc_rs::digest;

const ALPHABET: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";

/// Encodes without padding, as OAuth and JWT write base64.
pub(crate) fn base64url(data: &[u8]) -> String {
    let mut out = String::with_capacity(data.len().div_ceil(3) * 4);
    for chunk in data.chunks(3) {
        let bits = chunk
            .iter()
            .fold(0u32, |bits, byte| bits << 8 | u32::from(*byte))
            << (8 * (3 - chunk.len()));
        for i in 0..=chunk.len() {
            out.push(ALPHABET[(bits >> (18 - 6 * i) & 63) as usize] as char);
        }
    }
    out
}

/// Decodes unpadded URL-safe base64. `None` for any other text.
#[cfg_attr(not(feature = "chatgpt"), allow(dead_code))]
pub(crate) fn base64url_decode(text: &str) -> Option<Vec<u8>> {
    let mut out = Vec::with_capacity(text.len() * 3 / 4);
    for chunk in text.as_bytes().chunks(4) {
        if chunk.len() == 1 {
            return None;
        }
        let mut bits = 0u32;
        for byte in chunk {
            bits = bits << 6 | ALPHABET.iter().position(|letter| letter == byte)? as u32;
        }
        bits <<= 6 * (4 - chunk.len());
        out.extend_from_slice(&bits.to_be_bytes()[1..chunk.len()]);
    }
    Some(out)
}

/// A secret of `size` random bytes, as text.
pub(crate) fn random(size: usize) -> String {
    let mut bytes = vec![0; size];
    aws_lc_rs::rand::fill(&mut bytes).expect("the system random source failed");
    base64url(&bytes)
}

/// The S256 PKCE challenge for a verifier.
pub(crate) fn challenge(verifier: &str) -> String {
    base64url(digest::digest(&digest::SHA256, verifier.as_bytes()).as_ref())
}

fn escape(text: &str, out: &mut String) {
    for byte in text.bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                out.push(byte as char)
            }
            b' ' => out.push('+'),
            _ => out.push_str(&format!("%{byte:02X}")),
        }
    }
}

/// Encodes a query string or form, sorted by key.
pub(crate) fn query(pairs: &[(&str, &str)]) -> String {
    let mut pairs = pairs.to_vec();
    pairs.sort_by_key(|(key, _)| *key);
    let mut out = String::new();
    for (key, value) in pairs {
        if !out.is_empty() {
            out.push('&');
        }
        escape(key, &mut out);
        out.push('=');
        escape(value, &mut out);
    }
    out
}

fn unescape(text: &str) -> Option<String> {
    let bytes = text.as_bytes();
    let (mut out, mut i) = (Vec::with_capacity(bytes.len()), 0);
    while i < bytes.len() {
        match bytes[i] {
            b'%' => {
                let hex = std::str::from_utf8(bytes.get(i + 1..i + 3)?).ok()?;
                out.push(
                    u8::from_str_radix(hex, 16)
                        .ok()
                        .filter(|_| hex.bytes().all(|b| b.is_ascii_hexdigit()))?,
                );
                i += 2;
            }
            b'+' => out.push(b' '),
            byte => out.push(byte),
        }
        i += 1;
    }
    String::from_utf8(out).ok()
}

/// Decodes a query string. Malformed pairs are left out, and the flag says
/// whether there were any.
pub(crate) fn parse_query(text: &str) -> (Vec<(String, String)>, bool) {
    let (mut pairs, mut clean) = (Vec::new(), true);
    for piece in text.split('&').filter(|piece| !piece.is_empty()) {
        let (key, value) = piece.split_once('=').unwrap_or((piece, ""));
        match (unescape(key), unescape(value)) {
            (Some(key), Some(value)) if !piece.contains(';') => pairs.push((key, value)),
            _ => clean = false,
        }
    }
    (pairs, clean)
}

/// The first value of a key, or "" without one.
pub(crate) fn first<'a>(pairs: &'a [(String, String)], key: &str) -> &'a str {
    pairs
        .iter()
        .find(|(name, _)| name == key)
        .map_or("", |(_, value)| value)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn base64url_round_trips_every_length() {
        assert_eq!(base64url(b"\xfb\xff\xfe"), "-__-");
        for (text, encoded) in [
            ("", ""),
            ("f", "Zg"),
            ("fo", "Zm8"),
            ("foo", "Zm9v"),
            ("foob", "Zm9vYg"),
        ] {
            assert_eq!(base64url(text.as_bytes()), encoded);
            assert_eq!(base64url_decode(encoded).as_deref(), Some(text.as_bytes()));
        }
        for bad in ["Z", "Zg==", "Zm+v", "Zm9vY"] {
            assert_eq!(base64url_decode(bad), None, "{bad}");
        }
    }

    #[test]
    fn a_query_survives_encoding() {
        let encoded = query(&[
            ("scope", "a b"),
            ("redirect", "http://x/?y=1&z"),
            ("name", "é~"),
        ]);
        assert_eq!(
            encoded,
            "name=%C3%A9~&redirect=http%3A%2F%2Fx%2F%3Fy%3D1%26z&scope=a+b"
        );
        let (pairs, clean) = parse_query(&encoded);
        assert!(
            clean
                && first(&pairs, "scope") == "a b"
                && first(&pairs, "redirect") == "http://x/?y=1&z"
                && first(&pairs, "name") == "é~"
        );
        let (pairs, clean) = parse_query("a=1&b=%zz&c=%4&d");
        assert!(
            !clean
                && pairs
                    == [
                        ("a".to_string(), "1".to_string()),
                        ("d".to_string(), String::new())
                    ]
        );
    }
}
