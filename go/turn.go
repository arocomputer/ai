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

// Tool describes an application function. Parameters is a JSON Schema object.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ToolChoice constrains tool use for one turn. The zero value leaves the
// choice to the server. Use Auto, Required, None or Named.
type ToolChoice struct {
	// Mode is "auto", "required", "none" or "named".
	Mode string
	// Name is the tool a named choice requires.
	Name string
}

var (
	Auto     = ToolChoice{Mode: "auto"}
	Required = ToolChoice{Mode: "required"}
	None     = ToolChoice{Mode: "none"}
)

// Named requires exactly one call to the named tool.
func Named(name string) ToolChoice { return ToolChoice{Mode: "named", Name: name} }

// MarshalJSON writes the TypeScript form: "auto", "required", "none" or
// {"name": "..."}. The zero value is null.
func (c ToolChoice) MarshalJSON() ([]byte, error) {
	switch {
	case c == ToolChoice{}:
		return []byte("null"), nil
	case c.Mode == "named":
		return json.Marshal(map[string]string{"name": c.Name})
	}
	return json.Marshal(c.Mode)
}

// UnmarshalJSON reads the form MarshalJSON writes. An empty name stays a
// named choice, which a turn then rejects.
func (c *ToolChoice) UnmarshalJSON(data []byte) error {
	switch value, _ := parseValue(data); v := value.(type) {
	case nil:
		*c = ToolChoice{}
	case string:
		if v != "auto" && v != "required" && v != "none" {
			return errors.New("ai: invalid tool choice")
		}
		*c = ToolChoice{Mode: v}
	case obj:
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

// Diagnostics describes one Complete call on a protocol client. Counts exclude
// HTTP headers. It never carries credentials, prompts or response text.
type Diagnostics struct {
	Outcome       Outcome // Empty when the attempt fails before a valid response.
	Requests      int
	RequestBytes  int64
	ResponseBytes int64
	Elapsed       time.Duration
	FirstText     time.Duration // Zero when no text arrived.
	// Reported output tokens per second including connection time. Zero when unknown.
	TokensPerSecond float64
	RequestID       string
}

// RetryEvent reports a failed attempt that will be retried after Delay.
type RetryEvent struct {
	Attempt int // Starts at one.
	Delay   time.Duration
	Status  int
	Code    string
}

// Turn carries the complete transcript and the tools offered for one request.
type Turn struct {
	Instructions string
	Messages     []Message
	Tools        []Tool
	ToolChoice   ToolChoice
	Effort       string
	// Schema requests a JSON answer. Use Structured to validate it locally.
	Schema json.RawMessage
	// StrictSchema requires native schema support for Schema.
	StrictSchema bool
	// MaxOutput is the requested output token budget. Zero leaves it to the
	// provider. Anthropic thinking can raise the minimum, and namespaced
	// Responses omits it.
	MaxOutput int
	// Session is a stable conversation ID that gateways use to route and cache.
	Session string
	// OnText receives provisional text. Only the returned Response has tool calls.
	OnText        func(delta string) `json:"-"`
	OnRetry       func(RetryEvent)   `json:"-"`
	OnDiagnostics func(Diagnostics)  `json:"-"`
}

// Request is a Turn bound to a model, as a Provider receives it.
type Request struct {
	Model string
	Turn
}

// Response is one completed turn. An incomplete turn carries the provider's
// stop reason in Incomplete and never exposes calls.
type Response struct {
	Message Message
	Usage   Usage
	// UsageKnown is false when the provider omitted token counts, which is
	// different from reporting zero.
	UsageKnown bool
	Outcome    Outcome
	StopReason string
	Model      string
	RequestID  string
	Incomplete string
}

// Provider completes one model turn. Implementations retry nothing; see WithRetries.
type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// Endpoint is a trusted API root and how to reach it.
type Endpoint struct {
	BaseURL string
	// Key is a fixed credential. Leave Key and KeyFunc empty for anonymous access.
	Key string
	// KeyFunc supplies a credential per request. It receives renew=true once,
	// after the provider rejects the previous token with HTTP 401.
	KeyFunc          func(ctx context.Context, renew bool) (string, error)
	UserAgent        string
	FirstByteTimeout time.Duration
	IdleTimeout      time.Duration
	Limits           Limits
	// HTTPClient replaces the default client, for budgets or offline tests.
	// Redirects are never followed. Its transport must honor request
	// cancellation, as net/http's does, or deadlines can't stop it.
	HTTPClient *http.Client
}

// toolPolicy validates the requested choice before any key lookup and returns
// the check to run on the reply. It returns nil when no choice was made.
func toolPolicy(req Request) (func(Response) error, error) {
	choice := req.ToolChoice
	if choice == (ToolChoice{}) {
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
	if named && (blank(choice.Name) || !offered[choice.Name]) ||
		!named && (choice.Name != "" || choice.Mode != "required" && choice.Mode != "auto" && choice.Mode != "none") {
		return nil, errors.New("ai: invalid tool choice or unknown tool")
	}
	return func(reply Response) error {
		if reply.Incomplete != "" {
			return nil
		}
		calls := reply.Message.Calls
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
