package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"aro.computer/ai/internal/js"
	"aro.computer/ai/internal/opencodekey"
)

// Options says how to reach a provider. Only the custom, llama.cpp, openai and
// anthropic providers accept another BaseURL. Those and opencode-go accept another
// Protocol.
type Options struct {
	// Key is a fixed credential. Leave Key and KeyFunc empty only for
	// anonymous access to your own server.
	Key string
	// KeyFunc supplies a credential per request and renews it once after HTTP 401.
	KeyFunc func(ctx context.Context, renew bool) (string, error)
	// BaseURL is the API root. A custom provider needs one you trust.
	BaseURL  string
	Protocol Protocol
	// Namespace groups the tools under this name, which ChatGPT plans require.
	Namespace  string
	Limits     Limits
	HTTPClient *http.Client
	// App is your application's name and version, sent as the user agent.
	// OpenCode Go requires it.
	App string
	// Retries is how many times a transient failure may be retried. Zero disables retries.
	Retries int
	Timeout Timeout
}

// Client is a stateless connection to one model. Pass the complete transcript
// on every turn. It is safe for concurrent use.
type Client struct {
	provider string
	model    string
	plan     bool // A ChatGPT plan, which sets its own output limit.
	timeout  Timeout
	runner   Provider
}

// Connect returns a client for one model, such as "openai/gpt-5". Everything
// after the first slash is the model ID. The provider is openai, chatgpt,
// anthropic, google, openrouter, opencode-go, llama.cpp, ollama, ollama-cloud,
// azure, amazon-bedrock or custom. Connect sends nothing.
func Connect(id string, options Options) (*Client, error) {
	provider, model, _ := strings.Cut(id, "/")
	if provider == "" || js.Blank(model) {
		return nil, errors.New(`ai: name a provider and model, such as "openai/gpt-5"`)
	}
	if provider == "chatgpt" && js.Blank(options.Namespace) {
		return nil, errors.New("ai: ChatGPT requires the public Responses endpoint and an application namespace")
	}
	root, protocol, err := destination(provider, options.BaseURL, options.Protocol)
	if err != nil {
		return nil, err
	}
	if options.Namespace != "" && protocol != ProtocolResponses {
		return nil, errors.New("ai: only Responses accepts a Namespace")
	}
	if options.Retries < 0 {
		return nil, errors.New("ai: Retries must not be negative")
	}
	if err := options.Timeout.check(); err != nil {
		return nil, err
	}
	if provider == "opencode-go" {
		if js.Blank(options.App) {
			return nil, errors.New("ai: OpenCode Go requires your application's name in App")
		}
		if options.KeyFunc != nil {
			options.KeyFunc = opencodekey.Func(options.KeyFunc)
		} else if err := opencodekey.Check(options.Key); err != nil {
			return nil, err
		}
	}
	if needsKey(provider, root) {
		missing := errors.New("ai: set Key or KeyFunc for " + provider + ", whose public endpoint rejects anonymous requests")
		if options.KeyFunc == nil && js.Blank(options.Key) {
			return nil, missing
		}
		if supplied := options.KeyFunc; supplied != nil {
			options.KeyFunc = func(ctx context.Context, renew bool) (string, error) {
				key, err := supplied(ctx, renew)
				if err == nil && js.Blank(key) {
					err = missing
				}
				return key, err
			}
		}
	}
	endpoint := Endpoint{
		BaseURL:    root,
		Key:        options.Key,
		KeyFunc:    options.KeyFunc,
		App:        options.App,
		Timeout:    Timeout{FirstByte: options.Timeout.FirstByte, Idle: options.Timeout.Idle},
		Limits:     options.Limits,
		HTTPClient: options.HTTPClient,
	}
	var runner Provider
	switch protocol {
	case ProtocolResponses:
		runner = Responses(endpoint, ResponsesOptions{
			Reasoning:        isOpenAI(root),
			Namespace:        options.Namespace,
			IsolateNamedTool: provider == "llama.cpp",
		})
	case ProtocolAnthropic:
		runner = Anthropic(endpoint)
	default:
		runner = Chat(endpoint)
	}
	if options.Retries > 0 {
		if runner, err = Retry(runner, RetryPolicy{Attempts: options.Retries + 1}); err != nil {
			return nil, err
		}
	}
	return &Client{provider: provider, model: model, plan: provider == "chatgpt", timeout: options.Timeout, runner: runner}, nil
}

// Generate sends one turn and waits for the validated reply. It executes no
// tools. Use Stream to read text as it arrives.
func (c *Client) Generate(ctx context.Context, turn Turn) (Reply, error) {
	return c.run(ctx, turn, nil)
}

func (c *Client) run(ctx context.Context, turn Turn, onText func(string)) (Reply, error) {
	if c.provider == "opencode-go" && js.Blank(turn.Session) {
		return Reply{}, errors.New("ai: OpenCode Go requires a stable session ID per conversation")
	}
	if c.plan && turn.MaxTokens != 0 {
		return Reply{}, errors.New("ai: ChatGPT plans set their own output limit, so leave out MaxTokens")
	}
	ctx, cancel := c.timeout.bound(ctx)
	defer cancel()
	return c.runner.Generate(ctx, Request{Model: c.model, Turn: turn, OnText: onText})
}

// JSON describes the value Client.Parse asks for.
type JSON[T any] struct {
	// Schema is the JSON Schema sent to the model.
	Schema json.RawMessage
	// Prompt asks for the schema in the instructions instead of requiring the
	// provider's native schema support.
	Prompt bool
	// Parse validates the answer's JSON text and must fail on an invalid
	// value. Nil decodes into T and rejects unknown fields.
	Parse func(answer []byte) (T, error)
}

// Parse sends one turn without tools and returns its JSON answer as T. It
// fails unless the turn completed as text holding one JSON document with no
// repeated keys. A rejected answer still returns its Reply. A native schema is
// never silently downgraded to a prompt.
func (c *Client) Parse[T any](ctx context.Context, turn Turn, want JSON[T]) (T, Reply, error) {
	var zero T
	turn.Tools, turn.Choice, turn.Schema, turn.Strict = nil, Choice{}, nil, false
	if described, _ := js.Parse(want.Schema); !js.IsObject(described) {
		return zero, Reply{}, errors.New("ai: an answer needs a JSON Schema object")
	}
	if want.Prompt {
		var schema bytes.Buffer
		if err := json.Compact(&schema, want.Schema); err != nil {
			return zero, Reply{}, errors.New("ai: invalid answer schema")
		}
		turn.Instructions += "\nReturn only JSON matching " + schema.String()
	} else {
		turn.Schema, turn.Strict = want.Schema, true
	}
	reply, err := c.Generate(ctx, turn)
	if err != nil {
		return zero, Reply{}, err
	}
	if reply.Outcome != OutcomeText {
		return zero, reply, errors.New("ai: expected a complete JSON answer, received " + string(reply.Outcome))
	}
	text := []byte(reply.Text)
	if parseUnique(text) != nil {
		return zero, reply, errors.New("ai: invalid JSON answer")
	}
	parse := want.Parse
	if parse == nil {
		parse = func(data []byte) (T, error) {
			var value T
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.DisallowUnknownFields()
			return value, dec.Decode(&value)
		}
	}
	value, err := parse(text)
	return value, reply, err
}
