// Package ai streams one stateless Responses turn. Callers own history,
// credentials, permissions and all tool execution.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxRequest  = 8 << 20
	maxResponse = 16 << 20
	maxEvent    = 2 << 20
)

// Client binds a trusted API root and model. A nil HTTPClient uses a 90-second timeout.
type Client struct {
	BaseURL    string
	Model      string
	APIKey     string
	HTTPClient *http.Client
	LlamaCPP   bool // Limit named choices to one offered function on llama.cpp.
}

// Message preserves opaque assistant items for replay with the same provider.
type Message struct {
	Role   string
	Text   string
	Calls  []Call
	Native []json.RawMessage
	ID     string
	Output string
}

// Call contains the original JSON argument string. Validate it against the tool's contract before use.
type Call struct{ ID, Name, Arguments string }

// Tool describes an application function with a JSON Schema.
type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// Turn contains the complete history. OnText receives provisional text only.
type Turn struct {
	Instructions string
	Messages     []Message
	Tools        []Tool
	ToolChoice   string // Empty for the server default, or auto, required, none.
	ToolName     string // Require one call to this tool. Mutually exclusive with ToolChoice.
	MaxOutput    int
	Schema       json.RawMessage
	OnText       func(string) `json:"-"`
}

// Usage includes cached input in Input. A nil Response.Usage means counts are unavailable.
type Usage struct{ Input, Output, Cached int64 }

// Response exposes calls only after validation of a completed tools turn.
type Response struct {
	Message    Message
	Outcome    string // text, tools, refused or truncated
	StopReason string
	Model      string
	Usage      *Usage
}

// HTTPError reports the provider's status without exposing its response body.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("ai: HTTP %d", e.Status) }

type object = map[string]any

func input(messages []Message) ([]any, error) {
	result := make([]any, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case "user":
			result = append(result, object{"type": "message", "role": "user", "content": []object{{"type": "input_text", "text": m.Text}}})
		case "assistant":
			if len(m.Native) > 0 {
				for _, item := range m.Native {
					result = append(result, item)
				}
				continue
			}
			if m.Text != "" {
				result = append(result, object{"type": "message", "role": "assistant", "content": []object{{"type": "output_text", "text": m.Text}}})
			}
			for _, c := range m.Calls {
				result = append(result, object{"type": "function_call", "call_id": c.ID, "name": c.Name, "arguments": c.Arguments})
			}
		case "tool":
			if m.ID == "" {
				return nil, errors.New("ai: missing tool call ID")
			}
			result = append(result, object{"type": "function_call_output", "call_id": m.ID, "output": m.Output})
		default:
			return nil, errors.New("ai: invalid message role")
		}
	}
	return result, nil
}

type choice struct {
	mode, name string
	allowed    map[string]bool
}

func (c Client) encode(t Turn) ([]byte, choice, error) {
	policy := choice{t.ToolChoice, t.ToolName, make(map[string]bool)}
	items, err := input(t.Messages)
	if err != nil {
		return nil, policy, err
	}
	if strings.TrimSpace(c.Model) == "" || t.MaxOutput < 0 {
		return nil, policy, errors.New("ai: invalid model or output limit")
	}
	body := object{"model": c.Model, "input": items, "stream": true, "store": false}
	if t.Instructions != "" {
		body["instructions"] = t.Instructions
	}
	if t.MaxOutput > 0 {
		body["max_output_tokens"] = t.MaxOutput
	}
	if t.Schema != nil {
		if !jsonObject(t.Schema) {
			return nil, policy, errors.New("ai: invalid answer schema")
		}
		body["text"] = object{"format": object{"type": "json_schema", "name": "answer", "strict": true, "schema": t.Schema}}
	}
	var functions []object
	for _, tool := range t.Tools {
		if !identity(tool.Name) || policy.allowed[tool.Name] || !jsonObject(tool.Parameters) {
			return nil, policy, errors.New("ai: invalid or duplicate tool")
		}
		policy.allowed[tool.Name] = true
		if !c.LlamaCPP || t.ToolName == "" || tool.Name == t.ToolName {
			functions = append(functions, object{"type": "function", "name": tool.Name, "description": tool.Description, "parameters": tool.Parameters})
		}
	}
	if len(functions) > 0 {
		body["tools"] = functions
	}
	if t.ToolName != "" {
		if !policy.allowed[t.ToolName] || t.ToolChoice != "" {
			return nil, policy, errors.New("ai: invalid named tool choice")
		}
		body["parallel_tool_calls"] = false
		body["tool_choice"] = object{"type": "function", "name": t.ToolName}
		if c.LlamaCPP {
			body["tool_choice"] = "required"
		}
	} else if t.ToolChoice != "" {
		if t.ToolChoice != "auto" && t.ToolChoice != "none" && !(t.ToolChoice == "required" && len(functions) > 0) {
			return nil, policy, errors.New("ai: invalid tool choice")
		}
		if len(functions) > 0 {
			body["tool_choice"] = t.ToolChoice
		}
	}
	data, err := json.Marshal(body)
	if err != nil || len(data) > maxRequest {
		return nil, policy, errors.New("ai: invalid or oversized request")
	}
	return data, policy, nil
}

// Complete sends one request without following redirects or replaying partial output.
func (c Client) Complete(ctx context.Context, turn Turn) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	target, err := url.Parse(strings.TrimRight(c.BaseURL, "/") + "/responses")
	if err != nil || target.Hostname() == "" || target.User != nil || strings.ContainsAny(c.BaseURL, "?#") {
		return Response{}, errors.New("ai: invalid API root")
	}
	host := target.Hostname()
	local := strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
	if target.Scheme != "https" && !(target.Scheme == "http" && (local || c.APIKey == "")) {
		return Response{}, errors.New("ai: use HTTPS for remote credentials")
	}
	body, policy, err := c.encode(turn)
	if err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", target.String(), bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	client := http.Client{Timeout: 90 * time.Second}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return Response{}, &HTTPError{res.StatusCode}
	}
	reply, err := decode(ctx, res.Body, turn.OnText)
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
	}
	if err != nil {
		return Response{}, err
	}
	if reply.Outcome == "text" || reply.Outcome == "tools" {
		calls := reply.Message.Calls
		if policy.name != "" && (len(calls) != 1 || calls[0].Name != policy.name) || policy.mode == "required" && len(calls) == 0 || policy.mode == "none" && len(calls) != 0 {
			return Response{}, errors.New("ai: tool choice ignored")
		}
		for _, call := range calls {
			if policy.mode != "" && !policy.allowed[call.Name] {
				return Response{}, errors.New("ai: unexpected tool")
			}
		}
	}
	return reply, nil
}
