use crate::error::Error;
use crate::transport::url::parts;
use crate::turn::Protocol;

pub(crate) const OPENAI_ROOT: &str = "https://api.openai.com/v1";
const ANTHROPIC_ROOT: &str = "https://api.anthropic.com/v1";
pub(crate) const GOOGLE_ROOT: &str = "https://generativelanguage.googleapis.com/v1beta/openai";

/// Each provider with its public API root and default protocol. An empty root
/// means the caller must supply one.
const PRESETS: [(&str, &str, Protocol); 12] = [
    ("openai", OPENAI_ROOT, Protocol::Responses),
    ("chatgpt", OPENAI_ROOT, Protocol::Responses),
    ("anthropic", ANTHROPIC_ROOT, Protocol::Anthropic),
    ("google", GOOGLE_ROOT, Protocol::Chat),
    ("openrouter", "https://openrouter.ai/api/v1", Protocol::Chat),
    (
        "opencode-go",
        "https://opencode.ai/inference/go/openai/v1",
        Protocol::Chat,
    ),
    ("llama.cpp", "http://127.0.0.1:8080/v1", Protocol::Chat),
    ("ollama", "http://127.0.0.1:11434/v1", Protocol::Chat),
    ("ollama-cloud", "https://ollama.com/v1", Protocol::Chat),
    ("azure", "", Protocol::Responses),
    ("amazon-bedrock", "", Protocol::Chat),
    ("custom", "", Protocol::Chat),
];

/// Whether `root` is OpenAI's own API root, however it is spelled.
pub(crate) fn is_openai(root: &str) -> bool {
    parts(root).is_some_and(|p| {
        let authority = p.authority.to_ascii_lowercase();
        let host = authority.strip_suffix(":443").unwrap_or(&authority);
        format!("{}://{host}{}", p.scheme, p.path.trim_end_matches('/')) == OPENAI_ROOT
    })
}

/// Whether `root` is a hosted service's own address. A caller's own server
/// may allow anonymous requests.
pub(crate) fn needs_key(provider: &str, root: &str) -> bool {
    let public = match provider {
        "custom" | "llama.cpp" | "ollama" => return false,
        "openai" => "api.openai.com",
        "anthropic" => "api.anthropic.com",
        _ => return true,
    };
    // A wrong path still reaches the provider, so the host alone decides.
    parts(root).is_some_and(|p| {
        let host = p.hostname.to_ascii_lowercase();
        host.strip_suffix('.').unwrap_or(&host) == public
    })
}

fn label(text: &str) -> bool {
    !text.is_empty()
        && text
            .bytes()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
}

fn azure(root: &str) -> bool {
    root.strip_prefix("https://")
        .and_then(|rest| rest.strip_suffix(".openai.azure.com/openai/v1"))
        .is_some_and(label)
}

fn bedrock(root: &str) -> bool {
    let Some(rest) = root
        .strip_prefix("https://")
        .and_then(|rest| rest.strip_suffix("/v1"))
    else {
        return false;
    };
    let runtime = rest
        .strip_prefix("bedrock-runtime.")
        .and_then(|rest| rest.strip_suffix(".amazonaws.com/openai"));
    let mantle = rest
        .strip_prefix("bedrock-mantle.")
        .and_then(|rest| rest.strip_suffix(".api.aws"));
    runtime.or(mantle).is_some_and(label)
}

/// Resolves where a provider's requests go. Only custom, llama.cpp, openai
/// and anthropic accept another root, and only those and opencode-go another
/// protocol, so a credential for any other named service can't be redirected.
pub(crate) fn destination(
    provider: &str,
    url: &str,
    change: Option<Protocol>,
) -> Result<(String, Protocol), Error> {
    let Some(&(_, root, protocol)) = PRESETS.iter().find(|(name, _, _)| *name == provider) else {
        let mut names: Vec<&str> = PRESETS.iter().map(|(name, _, _)| *name).collect();
        names.sort_unstable();
        return Err(Error::config(format!(
            "unknown provider {provider:?}, use {}",
            names.join(", ")
        )));
    };
    let trimmed = url.trim_end_matches('/');
    match provider {
        "opencode-go" => {
            let root = if change == Some(Protocol::Anthropic) {
                "https://opencode.ai/inference/go/anthropic/v1"
            } else {
                root
            };
            if !url.is_empty() && trimmed != root {
                return Err(Error::config(
                    "OpenCode Go requires its public endpoint for this protocol",
                ));
            }
            return Ok((root.into(), change.unwrap_or(protocol)));
        }
        "custom" | "llama.cpp" | "openai" | "anthropic" => {
            let root = if url.is_empty() { root } else { trimmed };
            if root.is_empty() {
                return Err(Error::config("a custom provider requires a base_url"));
            }
            return Ok((root.into(), change.unwrap_or(protocol)));
        }
        "chatgpt" if (!url.is_empty() && url != root) || change.is_some_and(|p| p != protocol) => {
            return Err(Error::config(
                "ChatGPT requires the public Responses endpoint",
            ));
        }
        _ => {}
    }
    let base = if url.is_empty() { root } else { trimmed };
    match provider {
        "azure" if !azure(base) => {
            return Err(Error::config(
                "use the Azure resource URL ending in .openai.azure.com/openai/v1",
            ));
        }
        "amazon-bedrock" if !bedrock(base) => {
            return Err(Error::config(
                "use a regional Bedrock Runtime or Mantle OpenAI endpoint",
            ));
        }
        "azure" | "amazon-bedrock" => {}
        _ if base != root => {
            return Err(Error::config(format!("use the public {provider} endpoint")));
        }
        _ => {}
    }
    if change.is_some_and(|p| p != protocol) {
        return Err(Error::config(format!(
            "unsupported protocol for {provider}"
        )));
    }
    Ok((base.into(), protocol))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn openai_is_recognized_however_it_is_spelled() {
        for root in [
            "https://api.openai.com/v1",
            "https://API.openai.com:443/v1/",
            "HTTPS://api.openai.com/v1",
        ] {
            assert!(is_openai(root), "{root}");
        }
        assert!(!is_openai("https://api.openai.com.example.invalid/v1"));
        assert!(!is_openai("https://api.openai.com/v2"));
    }

    #[test]
    fn cloud_roots_must_match_their_own_domains() {
        assert!(azure("https://demo.openai.azure.com/openai/v1"));
        assert!(!azure("https://demo.example.openai.azure.com/openai/v1"));
        assert!(bedrock(
            "https://bedrock-runtime.us-east-1.amazonaws.com/openai/v1"
        ));
        assert!(bedrock("https://bedrock-mantle.us-east-1.api.aws/v1"));
        assert!(!bedrock(
            "https://bedrock-runtime.us-east-1.amazonaws.com.example.invalid/openai/v1"
        ));
    }
}
