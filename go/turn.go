// Package ai streams one stateless model turn over Responses, Chat Completions
// or Anthropic Messages. Callers own history, credentials, permissions and all
// tool execution. It mirrors the TypeScript package @arocomputer/ai, and both
// are held to the same portable fixtures.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"aro.computer/ai/internal/js"
)

// Protocol names a wire format. Replay native data only with its own protocol.
type Protocol string

const (
	ProtocolResponses Protocol = "responses"
	ProtocolChat      Protocol = "chat"
	ProtocolAnthropic Protocol = "anthropic"
)

// Message is one transcript entry. Role is user, assistant or tool. A user
// message has Text. An assistant message has Text, Calls and optional Native.
// A tool message answers the call with the same ID through Output.
type Message struct {
	Role   string  `json:"role"`
	Text   string  `json:"text,omitempty"`
	Calls  []Call  `json:"calls,omitempty"`
	Native *Native `json:"native,omitempty"`
	ID     string  `json:"id,omitempty"`
	Name   string  `json:"name,omitempty"`
	Output string  `json:"output,omitempty"`
}

// Call is a tool call the model proposed. Arguments is the JSON text it
// produced, unchanged. Validate it against the tool's contract before use.
type Call struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Native holds signed or encrypted provider items for replay. Keep it with
// the assistant message it arrived on and send it back unchanged.
type Native struct {
	Protocol Protocol          `json:"protocol"`
	Items    []json.RawMessage `json:"items"`
}

// User returns a user message.
func User(text string) Message { return Message{Role: "user", Text: text} }

// Answer returns the tool message that answers call with its output, or with
// a description of why it failed.
func Answer(call Call, output string) Message {
	return Message{Role: "tool", ID: call.ID, Name: call.Name, Output: output}
}

// Tool describes an application function. Schema is a JSON Schema object.
// Parse, which Decode needs, receives a call's JSON object and must return an
// error for invalid arguments. It should have no side effects. See JSONTool.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`

	Parse func(arguments []byte) (any, error) `json:"-"`
}

// Choice constrains tool use for one turn. The zero value leaves the
// choice to the server. Use Auto, Required, None or Named.
type Choice struct {
	// Mode is "auto", "required", "none" or "named".
	Mode string
	// Name is the tool a named choice requires.
	Name string
}

var (
	Auto     = Choice{Mode: "auto"}
	Required = Choice{Mode: "required"}
	None     = Choice{Mode: "none"}
)

// Named requires exactly one call to the named tool.
func Named(name string) Choice { return Choice{Mode: "named", Name: name} }

// MarshalJSON writes the TypeScript form: "auto", "required", "none" or
// {"name": "..."}. The zero value is null.
func (c Choice) MarshalJSON() ([]byte, error) {
	switch {
	case c == Choice{}:
		return []byte("null"), nil
	case c.Mode == "named":
		return json.Marshal(map[string]string{"name": c.Name})
	}
	return json.Marshal(c.Mode)
}

// UnmarshalJSON reads the form MarshalJSON writes. An empty name stays a
// named choice, which a turn then rejects.
func (c *Choice) UnmarshalJSON(data []byte) error {
	switch value, _ := js.Parse(data); v := value.(type) {
	case nil:
		*c = Choice{}
	case string:
		if v != "auto" && v != "required" && v != "none" {
			return errors.New("ai: invalid tool choice")
		}
		*c = Choice{Mode: v}
	case js.Object:
		name, ok := v["name"].(string)
		if !ok {
			return errors.New("ai: invalid tool choice")
		}
		*c = Named(name)
	default:
		return errors.New("ai: invalid tool choice")
	}
	return nil
}

// Usage counts tokens. Cached is the part of Input served from the provider's cache.
type Usage struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	Cached     int64 `json:"cached"`
	CacheWrite int64 `json:"cacheWrite,omitempty"`
}

// Outcome classifies a completed turn.
type Outcome string

const (
	OutcomeText      Outcome = "text"
	OutcomeTools     Outcome = "tools"
	OutcomeRefused   Outcome = "refused"
	OutcomePaused    Outcome = "paused"
	OutcomeTruncated Outcome = "truncated"
)

// Limits bounds one serialized request and the decoded response bodies, in
// bytes. A zero field uses the default: 8 MiB, 16 MiB, 2 MiB and 64 KiB.
type Limits struct{ Request, Response, Event, Error int }

// Stats describes one Generate call on a protocol client. Counts exclude
// HTTP headers. It never carries credentials, prompts or response text.
type Stats struct {
	Outcome  Outcome // Empty when the attempt fails before a valid response.
	Requests int
	Sent     int64
	Received int64
	Elapsed  time.Duration
	// FirstText is zero when no text arrived.
	FirstText time.Duration
	// Reported output tokens per second including connection time. Zero when unknown.
	Speed     float64
	RequestID string
}

// RetryEvent reports a failed attempt that will be retried after Wait.
type RetryEvent struct {
	Attempt int // Starts at one.
	Wait    time.Duration
	Status  int
	Code    string
}

// Turn carries the complete transcript and the tools offered for one request.
type Turn struct {
	Instructions string
	Messages     []Message
	Tools        []Tool
	Choice       Choice
	Effort       string
	// Schema requests a JSON answer. Use Client.Parse to validate it locally.
	Schema json.RawMessage
	// Strict requires native schema support for Schema.
	Strict bool
	// MaxTokens is the most tokens to generate, including thinking. Zero leaves it to
	// the provider. ChatGPT plans set their own and reject this.
	MaxTokens int
	// Session is a stable conversation ID that gateways use to route and cache.
	Session string
	OnRetry func(RetryEvent) `json:"-"`
	OnStats func(Stats)      `json:"-"`
}

// Request is a Turn bound to a model, as a Provider receives it.
type Request struct {
	Model string
	Turn
	// OnText receives provisional text. Only the returned Reply has tool calls.
	OnText func(delta string)
}

// Reply is one validated turn. Only OutcomeText and OutcomeTools are complete.
type Reply struct {
	Text string
	// Calls is empty unless Outcome is OutcomeTools.
	Calls []Call
	// Message belongs at the end of the conversation. It carries what the
	// provider needs to continue.
	Message Message
	Outcome Outcome
	// Stop is the provider's own reason for stopping.
	Stop string
	// Usage is nil when the provider omitted token counts, which is different
	// from reporting zero.
	Usage     *Usage
	Model     string
	RequestID string
}

// complete reports whether the model finished its turn.
func (r Reply) complete() bool { return r.Outcome == OutcomeText || r.Outcome == OutcomeTools }

// Timeout bounds a turn's phases. A zero field sets no limit.
type Timeout struct {
	// Total covers the whole turn, including key lookup and retries.
	Total time.Duration
	// FirstByte covers the wait for each response to start.
	FirstByte time.Duration
	// Idle covers each gap between received data.
	Idle time.Duration
}

func (t Timeout) check() error {
	if t.Total < 0 || t.FirstByte < 0 || t.Idle < 0 {
		return errors.New("ai: timeouts must not be negative")
	}
	return nil
}

// bound applies Total to ctx.
func (t Timeout) bound(ctx context.Context) (context.Context, context.CancelFunc) {
	if t.Total == 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, t.Total)
}

// Provider generates one model turn. Implementations retry nothing; see Retry.
type Provider interface {
	Generate(ctx context.Context, req Request) (Reply, error)
}

// Endpoint is a trusted API root and how to reach it.
type Endpoint struct {
	BaseURL string
	// Key is a fixed credential. Leave Key and KeyFunc empty for anonymous access.
	Key string
	// KeyFunc supplies a credential per request. It receives renew=true once,
	// after the provider rejects the previous token with HTTP 401.
	KeyFunc func(ctx context.Context, renew bool) (string, error)
	// App is your application's name and version, sent as the user agent.
	App     string
	Timeout Timeout
	Limits  Limits
	// HTTPClient replaces the default client, for budgets or offline tests.
	// Redirects are never followed. Its transport must honor request
	// cancellation, as net/http's does, or deadlines can't stop it.
	HTTPClient *http.Client
}

// toolPolicy validates the requested choice before any key lookup and returns
// the check to run on the reply. It returns nil when no choice was made.
func toolPolicy(req Request) (func(Reply) error, error) {
	choice := req.Choice
	if choice == (Choice{}) {
		return nil, nil
	}
	offered := make(map[string]bool, len(req.Tools))
	for _, tool := range req.Tools {
		offered[tool.Name] = true
	}
	if len(offered) != len(req.Tools) {
		return nil, errors.New("ai: duplicate tool name")
	}
	if choice.Mode == "required" && len(offered) == 0 {
		return nil, errors.New("ai: required tool choice needs tools")
	}
	named := choice.Mode == "named"
	if named && (js.Blank(choice.Name) || !offered[choice.Name]) ||
		!named && (choice.Name != "" || choice.Mode != "required" && choice.Mode != "auto" && choice.Mode != "none") {
		return nil, errors.New("ai: invalid tool choice or unknown tool")
	}
	return func(reply Reply) error {
		if !reply.complete() {
			return nil
		}
		calls := reply.Calls
		ignored := choice.Mode == "required" && len(calls) == 0 ||
			choice.Mode == "none" && len(calls) != 0 ||
			named && (len(calls) != 1 || calls[0].Name != choice.Name)
		for _, call := range calls {
			ignored = ignored || !offered[call.Name]
		}
		if ignored {
			return &Error{Message: "provider ignored tool choice", Status: 200, Code: "invalid_turn"}
		}
		return nil
	}, nil
}
