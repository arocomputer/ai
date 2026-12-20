package ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"

	"aro.computer/ai/internal/js"
)

type chatClient struct {
	endpoint Endpoint
	google   bool
}

// Chat returns a client for Chat Completions, which delivers tool calls in
// fragments keyed by index. On the Gemini endpoint it also replays thought
// signatures with their calls.
func Chat(endpoint Endpoint) Provider {
	return chatClient{endpoint, strings.TrimRight(endpoint.BaseURL, "/") == googleRoot}
}

func (c chatClient) Generate(ctx context.Context, req Request) (Reply, error) {
	messages := []any{}
	if req.Instructions != "" {
		messages = append(messages, js.Object{"role": "system", "content": req.Instructions})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case "user":
			messages = append(messages, js.Object{"role": "user", "content": m.Text})
		case "tool":
			messages = append(messages, js.Object{"role": "tool", "tool_call_id": m.ID, "content": m.Output})
		case "assistant":
			signatures := map[string]string{}
			if c.google && m.Native != nil && m.Native.Protocol == ProtocolChat {
				for _, raw := range m.Native.Items {
					var signed struct{ ID, Signature *string }
					if json.Unmarshal(raw, &signed) == nil && signed.ID != nil && signed.Signature != nil {
						signatures[*signed.ID] = *signed.Signature
					}
				}
			}
			message := js.Object{"role": "assistant", "content": nil}
			if m.Text != "" {
				message["content"] = m.Text
			}
			if len(m.Calls) > 0 {
				calls := make([]js.Object, len(m.Calls))
				for i, call := range m.Calls {
					calls[i] = js.Object{"id": call.ID, "type": "function", "function": js.Object{"name": call.Name, "arguments": call.Arguments}}
					if signature, ok := signatures[call.ID]; ok {
						calls[i]["extra_content"] = js.Object{"google": js.Object{"thought_signature": signature}}
					}
				}
				message["tool_calls"] = calls
			}
			messages = append(messages, message)
		default:
			return Reply{}, errors.New("ai: invalid message role")
		}
	}
	body := js.Object{"model": req.Model, "messages": messages, "stream": true, "stream_options": js.Object{"include_usage": true}}
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if len(req.Tools) > 0 {
		tools := make([]js.Object, len(req.Tools))
		for i, tool := range req.Tools {
			f := function(tool, "parameters")
			delete(f, "type")
			tools[i] = js.Object{"type": "function", "function": f}
		}
		body["tools"] = tools
		if choice := req.Choice; choice.Name != "" {
			body["tool_choice"] = js.Object{"type": "function", "function": js.Object{"name": choice.Name}}
			body["parallel_tool_calls"] = false
		} else if choice.Mode != "" {
			body["tool_choice"] = choice.Mode
		}
	}
	if req.Schema != nil {
		schema := js.Object{"name": "answer", "schema": req.Schema}
		if req.Strict {
			schema["strict"] = true
		}
		body["response_format"] = js.Object{"type": "json_schema", "json_schema": schema}
	}
	return send(ctx, c.endpoint, "/chat/completions", bearer, req, body, func(stream *events, onText func(string)) (Reply, error) {
		return decodeChat(stream, onText, c.google)
	})
}

func decodeChat(stream *events, onText func(string), google bool) (Reply, error) {
	type fragment struct {
		id        any
		name      string
		arguments strings.Builder
	}
	parts := map[int64]*fragment{}
	length := int64(0)
	signatures := map[int64]string{}
	var signed []int64
	var text strings.Builder
	var finish any
	var model, input, output, cached any = js.Undefined, js.Undefined, js.Undefined, js.Undefined
	refusal := false
	for {
		f, ok, err := stream.next()
		if err != nil {
			return Reply{}, err
		}
		if !ok {
			break
		}
		data := f.data
		if failure := js.At(data, "error"); js.Truthy(failure) {
			return Reply{}, streamError(js.At(failure, "message"), "the provider reported an error",
				js.First(js.At(failure, "code"), js.At(failure, "type")))
		}
		model = js.First(js.At(data, "model"), model)
		if usage := js.At(data, "usage"); js.Truthy(usage) {
			input = js.First(js.At(usage, "prompt_tokens"), input)
			output = js.First(js.At(usage, "completion_tokens"), output)
			cached = js.First(js.At(js.At(usage, "prompt_tokens_details"), "cached_tokens"), cached)
		}
		// A string indexes like a list of characters, as in the TypeScript client.
		var choice any
		count := 0
		switch choices := js.At(data, "choices").(type) {
		case []any:
			if count = len(choices); count > 0 {
				choice = choices[0]
			}
		case string:
			if count = len(utf16.Encode([]rune(choices))); count > 0 {
				choice = choices
			}
		}
		if !js.Truthy(choice) {
			continue
		}
		if index := js.At(choice, "index"); count != 1 || !js.Absent(index) && !js.Same(index, json.Number("0")) {
			return Reply{}, invalid("unexpected Chat choice")
		}
		if finish != nil {
			return Reply{}, invalid("choice after terminal event")
		}
		delta := js.At(choice, "delta")
		refusal = refusal || js.Truthy(js.At(delta, "refusal"))
		if js.Truthy(js.At(delta, "function_call")) {
			return Reply{}, invalid("legacy function call is unsupported")
		}
		if content := js.At(delta, "content"); !js.Absent(content) {
			s, ok := content.(string)
			if !ok {
				return Reply{}, invalid("invalid Chat text delta")
			}
			text.WriteString(s)
			onText(s)
		}
		fragments, listed := js.At(delta, "tool_calls").([]any)
		if !js.Absent(js.At(delta, "tool_calls")) && !listed {
			return Reply{}, invalid("invalid tool fragments")
		}
		for _, t := range fragments {
			if _, list := t.([]any); !list {
				if _, ok := t.(js.Object); !ok {
					return Reply{}, invalid("invalid tool fragment")
				}
			}
			i := length
			if index := js.At(t, "index"); !js.Absent(index) {
				var ok bool
				if i, ok = js.Int(index); !ok {
					i = -1
				}
			}
			if i < 0 || i > 4095 {
				return Reply{}, &Error{Message: "invalid tool index", Status: 200}
			}
			p := parts[i]
			if p == nil {
				p = &fragment{id: ""}
				parts[i] = p
				length = max(length, i+1)
			}
			if signature := js.At(js.At(js.At(t, "extra_content"), "google"), "thought_signature"); google && !js.Absent(signature) {
				s, ok := signature.(string)
				previous, seen := signatures[i]
				if !ok || s == "" || seen && previous != s {
					return Reply{}, invalid("invalid tool signature")
				}
				if !seen {
					signed = append(signed, i)
				}
				signatures[i] = s
			}
			if kind := js.At(t, "type"); js.Truthy(kind) && kind != "function" {
				return Reply{}, invalid("unsupported tool call type")
			}
			if id := js.At(t, "id"); js.Truthy(id) {
				if js.Truthy(p.id) && !js.Same(id, p.id) {
					return Reply{}, invalid("conflicting tool call IDs")
				}
				p.id = id
			}
			name, arguments := js.At(js.At(t, "function"), "name"), js.At(js.At(t, "function"), "arguments")
			nameText, okName := name.(string)
			argumentsText, okArguments := arguments.(string)
			if !js.Absent(name) && !okName || !js.Absent(arguments) && !okArguments {
				return Reply{}, invalid("invalid tool fragment")
			}
			p.name += nameText
			p.arguments.WriteString(argumentsText)
		}
		if reason := js.At(choice, "finish_reason"); js.Truthy(reason) {
			finish = reason
		}
	}
	if finish == nil {
		return Reply{}, interrupted()
	}
	stop, _ := finish.(string)
	if !slices.Contains([]string{"stop", "tool_calls", "length", "content_filter"}, stop) {
		return Reply{}, invalid("unknown Chat finish reason")
	}
	if int64(len(parts)) != length {
		return Reply{}, invalid("missing tool index")
	}
	calls := make([]looseCall, length)
	for i, p := range parts {
		calls[i] = looseCall{p.id, p.name, p.arguments.String()}
	}
	if stop == "tool_calls" && len(calls) == 0 {
		return Reply{}, invalid("missing tool calls")
	}
	if stop == "stop" && len(calls) > 0 && !refusal {
		return Reply{}, invalid("tool calls with a text stop")
	}
	var native *Native
	if len(signed) > 0 {
		native = &Native{Protocol: ProtocolChat}
		for _, i := range signed {
			raw, err := js.Encode(js.Object{"id": calls[i].id, "signature": signatures[i]})
			if err != nil {
				return Reply{}, err
			}
			native.Items = append(native.Items, raw)
		}
	}
	incomplete := ""
	switch {
	case refusal:
		incomplete = "refusal"
	case stop == "length":
		incomplete = "max_output_tokens"
	case stop == "content_filter":
		incomplete = stop
	}
	return result(draft{text: text.String(), calls: calls, native: native, stop: stop, model: model,
		input: input, output: output, cached: cached, incomplete: incomplete})
}
