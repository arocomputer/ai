package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// Connection binds a provider, a model and an explicit credential. Only the
// custom, llama.cpp, openai and anthropic providers accept another BaseURL.
// Those and opencode-go accept another Protocol.
type Connection struct {
	// Provider is openai, chatgpt, anthropic, google, openrouter, opencode-go,
	// llama.cpp, ollama, ollama-cloud, azure, amazon-bedrock or custom.
	Provider string
	Model    string
	// APIKey is a fixed credential. Leave APIKey and KeyFunc empty only for
	// anonymous access to your own server.
	APIKey string
	// KeyFunc supplies a credential per request and renews it once after HTTP 401.
	KeyFunc  func(ctx context.Context, renew bool) (string, error)
	BaseURL  string
	Protocol Protocol
	// Namespace wraps tools for ChatGPT plan access, which requires it.
	Namespace  string
	Limits     Limits
	HTTPClient *http.Client
	// UserAgent identifies the application. OpenCode Go requires it.
	UserAgent string
	// Retries is how many times a transient failure may be retried. Zero disables retries.
	Retries int
	// Timeout bounds the whole turn, including retries and key lookup.
	Timeout          time.Duration
	FirstByteTimeout time.Duration
	IdleTimeout      time.Duration
}

// Client is a stateless connection to one model. Pass the complete transcript
// on every turn. It is safe for concurrent use.
type Client struct {
	provider string
	model    string
	timeout  time.Duration
	runner   Provider
}

// Connect validates the destination and returns a client. It sends nothing.
func Connect(settings Connection) (*Client, error) {
	if blank(settings.Model) {
		return nil, errors.New("ai: a model is required")
	}
	if settings.Provider == "chatgpt" && blank(settings.Namespace) {
		return nil, errors.New("ai: ChatGPT requires the public Responses endpoint and an application namespace")
	}
	baseURL, protocol, err := destination(settings.Provider, settings.BaseURL, settings.Protocol)
	if err != nil {
		return nil, err
	}
	if settings.Retries < 0 || settings.Timeout < 0 || settings.FirstByteTimeout < 0 || settings.IdleTimeout < 0 {
		return nil, errors.New("ai: retries and timeouts must not be negative")
	}
	if settings.Provider == "opencode-go" && blank(settings.UserAgent) {
		return nil, errors.New("ai: OpenCode Go requires your application's UserAgent")
	}
	if settings.Provider == "opencode-go" {
		if settings.KeyFunc != nil {
			settings.KeyFunc = goKeyFunc(settings.KeyFunc)
		} else if err := checkGoKey(settings.APIKey); err != nil {
			return nil, err
		}
	}
	if settings.KeyFunc == nil && blank(settings.APIKey) && needsKey(settings.Provider, baseURL) {
		return nil, errors.New("ai: set APIKey or KeyFunc for " + settings.Provider + ", whose public endpoint rejects anonymous requests")
	}
	endpoint := Endpoint{
		BaseURL:          baseURL,
		Key:              settings.APIKey,
		KeyFunc:          settings.KeyFunc,
		UserAgent:        settings.UserAgent,
		FirstByteTimeout: settings.FirstByteTimeout,
		IdleTimeout:      settings.IdleTimeout,
		Limits:           settings.Limits,
		HTTPClient:       settings.HTTPClient,
	}
	var runner Provider
	switch protocol {
	case ProtocolResponses:
		runner = Responses(endpoint, ResponsesOptions{
			Reasoning:        baseURL == openAIRoot,
			Namespace:        settings.Namespace,
			IsolateNamedTool: settings.Provider == "llama.cpp",
		})
	case ProtocolAnthropic:
		runner = Anthropic(endpoint)
	default:
		runner = Chat(endpoint)
	}
	if settings.Retries > 0 {
		if runner, err = WithRetries(runner, RetryPolicy{MaxAttempts: settings.Retries + 1}); err != nil {
			return nil, err
		}
	}
	return &Client{provider: settings.Provider, model: settings.Model, timeout: settings.Timeout, runner: runner}, nil
}

// Complete sends one turn and returns the validated response. It executes no
// tools and replays no delivered text.
func (c *Client) Complete(ctx context.Context, turn Turn) (Response, error) {
	if c.provider == "opencode-go" && blank(turn.Session) {
		return Response{}, errors.New("ai: OpenCode Go requires a stable session ID per conversation")
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	return c.runner.Complete(ctx, Request{Model: c.model, Turn: turn})
}

// Answer describes the JSON value a structured turn must return.
type Answer[T any] struct {
	// Schema is the JSON Schema sent to the model.
	Schema json.RawMessage
	// Prompt asks for the schema in the instructions instead of requiring the
	// provider's native schema support.
	Prompt bool
	// Parse validates the answer's JSON text and must fail on an invalid
	// value. Nil decodes into T and rejects unknown fields.
	Parse func(answer []byte) (T, error)
}

// Structured sends one turn without tools and returns its JSON answer as T.
// It fails unless the turn completed as text holding one JSON document with no
// repeated keys. A native schema is never silently downgraded to a prompt.
func Structured[T any](ctx context.Context, client *Client, turn Turn, answer Answer[T]) (T, Response, error) {
	var zero T
	turn.Tools, turn.ToolChoice, turn.Schema, turn.StrictSchema = nil, ToolChoice{}, nil, false
	if described, _ := parseValue(answer.Schema); !isObject(described) {
		return zero, Response{}, errors.New("ai: an answer needs a JSON Schema object")
	}
	if answer.Prompt {
		var schema bytes.Buffer
		if err := json.Compact(&schema, answer.Schema); err != nil {
			return zero, Response{}, errors.New("ai: invalid answer schema")
		}
		turn.Instructions += "\nReturn only JSON matching " + schema.String()
	} else {
		turn.Schema, turn.StrictSchema = answer.Schema, true
	}
	response, err := client.Complete(ctx, turn)
	if err != nil {
		return zero, Response{}, err
	}
	if response.Outcome != OutcomeText || response.Incomplete != "" || len(response.Message.Calls) > 0 {
		return zero, response, errors.New("ai: expected a complete JSON answer, received " + string(response.Outcome))
	}
	text := []byte(response.Message.Text)
	if parseUnique(text) != nil {
		return zero, response, errors.New("ai: invalid JSON answer")
	}
	parse := answer.Parse
	if parse == nil {
		parse = func(data []byte) (T, error) {
			var value T
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.DisallowUnknownFields()
			return value, dec.Decode(&value)
		}
	}
	value, err := parse(text)
	return value, response, err
}
