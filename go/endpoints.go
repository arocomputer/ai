package ai

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	openAIRoot    = "https://api.openai.com/v1"
	anthropicRoot = "https://api.anthropic.com/v1"
	googleRoot    = "https://generativelanguage.googleapis.com/v1beta/openai"
)

// presets maps each provider to its public API root and default protocol. An
// empty root means the caller must supply one.
var presets = map[string]struct {
	root     string
	protocol Protocol
}{
	"openai":         {openAIRoot, ProtocolResponses},
	"chatgpt":        {openAIRoot, ProtocolResponses},
	"anthropic":      {anthropicRoot, ProtocolAnthropic},
	"google":         {googleRoot, ProtocolChat},
	"openrouter":     {"https://openrouter.ai/api/v1", ProtocolChat},
	"opencode-go":    {"https://opencode.ai/inference/go/openai/v1", ProtocolChat},
	"llama.cpp":      {"http://127.0.0.1:8080/v1", ProtocolChat},
	"ollama":         {"http://127.0.0.1:11434/v1", ProtocolChat},
	"ollama-cloud":   {"https://ollama.com/v1", ProtocolChat},
	"azure":          {"", ProtocolResponses},
	"amazon-bedrock": {"", ProtocolChat},
	"custom":         {"", ProtocolChat},
}

var (
	azureRoot   = regexp.MustCompile(`^https://[a-z0-9-]+\.openai\.azure\.com/openai/v1$`)
	bedrockRoot = regexp.MustCompile(`^https://(bedrock-runtime\.[a-z0-9-]+\.amazonaws\.com/openai|bedrock-mantle\.[a-z0-9-]+\.api\.aws)/v1$`)
)

// isOpenAI reports whether root is OpenAI's own API root, however it is spelled.
func isOpenAI(root string) bool {
	u, err := url.Parse(root)
	return err == nil && strings.ToLower(u.Scheme)+"://"+strings.TrimSuffix(strings.ToLower(u.Host), ":443")+strings.TrimRight(u.Path, "/") == openAIRoot
}

// needsKey reports whether root is a hosted service's own address. A caller's
// own server may allow anonymous requests.
func needsKey(provider, root string) bool {
	switch provider {
	case "custom", "llama.cpp", "ollama":
		return false
	case "openai", "anthropic":
		// A wrong path still reaches the provider, so the host alone decides.
		public, _ := url.Parse(presets[provider].root)
		u, err := url.Parse(root)
		return err == nil && strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") == public.Hostname()
	}
	return true
}

// destination resolves where a provider's requests go. Only custom,
// llama.cpp, openai and anthropic accept another root, and only those and
// opencode-go another protocol, so a credential for any other named service
// can't be redirected.
func destination(provider, url string, override Protocol) (string, Protocol, error) {
	preset, ok := presets[provider]
	if !ok {
		return "", "", fmt.Errorf("ai: unknown provider %q, use %s", provider, strings.Join(slices.Sorted(maps.Keys(presets)), ", "))
	}
	switch override {
	case "", ProtocolResponses, ProtocolChat, ProtocolAnthropic:
	default:
		return "", "", errors.New("ai: unknown protocol")
	}
	root, protocol := preset.root, preset.protocol
	switch provider {
	case "opencode-go":
		if override == ProtocolAnthropic {
			root = "https://opencode.ai/inference/go/anthropic/v1"
		}
		if url != "" && strings.TrimRight(url, "/") != root {
			return "", "", errors.New("ai: OpenCode Go requires its public endpoint for this protocol")
		}
		if override != "" {
			protocol = override
		}
		return root, protocol, nil
	case "custom", "llama.cpp", "openai", "anthropic":
		if url != "" {
			root = strings.TrimRight(url, "/")
		}
		if root == "" {
			return "", "", errors.New("ai: a custom provider requires a BaseURL")
		}
		if override != "" {
			protocol = override
		}
		return root, protocol, nil
	case "chatgpt":
		if url != "" && url != root || override != "" && override != protocol {
			return "", "", errors.New("ai: ChatGPT requires the public Responses endpoint")
		}
	}
	base := root
	if url != "" {
		base = strings.TrimRight(url, "/")
	}
	switch {
	case provider == "azure":
		if !azureRoot.MatchString(base) {
			return "", "", errors.New("ai: use the Azure resource URL ending in .openai.azure.com/openai/v1")
		}
	case provider == "amazon-bedrock":
		if !bedrockRoot.MatchString(base) {
			return "", "", errors.New("ai: use a regional Bedrock Runtime or Mantle OpenAI endpoint")
		}
	case base != root:
		return "", "", errors.New("ai: use the public " + provider + " endpoint")
	}
	if override != "" && override != protocol {
		return "", "", errors.New("ai: unsupported protocol for " + provider)
	}
	return base, protocol, nil
}
