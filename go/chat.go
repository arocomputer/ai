package ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"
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

func (c chatClient) Complete(ctx context.Context, req Request) (Response, error) {
	messages := []any{}
	if req.Instructions != "" {
		messages = append(messages, obj{"role": "system", "content": req.Instructions})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case "user":
			messages = append(messages, obj{"role": "user", "content": m.Text})
		case "tool":
			messages = append(messages, obj{"role": "tool", "tool_call_id": m.ID, "content": m.Output})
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
			message := obj{"role": "assistant", "content": nil}
			if m.Text != "" {
				message["content"] = m.Text
			}
			if len(m.Calls) > 0 {
				calls := make([]obj, len(m.Calls))
				for i, call := range m.Calls {
					calls[i] = obj{"id": call.ID, "type": "function", "function": obj{"name": call.Name, "arguments": call.Arguments}}
					if signature, ok := signatures[call.ID]; ok {
						calls[i]["extra_content"] = obj{"google": obj{"thought_signature": signature}}
					}
				}
				message["tool_calls"] = calls
			}
			messages = append(messages, message)
		default:
			return Response{}, errors.New("ai: invalid message role")
		}
	}
	body := obj{"model": req.Model, "messages": messages, "stream": true, "stream_options": obj{"include_usage": true}}
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
	}
	if req.MaxOutput > 0 {
		body["max_tokens"] = req.MaxOutput
	}
	if len(req.Tools) > 0 {
		tools := make([]obj, len(req.Tools))
		for i, tool := range req.Tools {
			f := function(tool, "parameters")
			delete(f, "type")
			tools[i] = obj{"type": "function", "function": f}
		}
		body["tools"] = tools
		if choice := req.ToolChoice; choice.Name != "" {
			body["tool_choice"] = obj{"type": "function", "function": obj{"name": choice.Name}}
			body["parallel_tool_calls"] = false
		} else if choice.Mode != "" {
			body["tool_choice"] = choice.Mode
		}
	}
	if req.Schema != nil {
		schema := obj{"name": "answer", "schema": req.Schema}
		if req.StrictSchema {
			schema["strict"] = true
		}
		body["response_format"] = obj{"type": "json_schema", "json_schema": schema}
	}
	return send(ctx, c.endpoint, "/chat/completions", bearer, req, body, func(stream *events, onText func(string)) (Response, error) {
		return decodeChat(stream, onText, c.google)
	})
}

func decodeChat(stream *events, onText func(string), google bool) (Response, error) {
	type fragment struct {
		id              any
		name, arguments string
	}
	parts := map[int64]*fragment{}
	length := int64(0) // One past the highest index seen.
	signatures := map[int64]string{}
	var signed []int64
	var text strings.Builder
	var finish any
	var model, input, output, cached any = undef, undef, undef, undef
	refusal := false
	for {
		f, ok, err := stream.next()
		if err != nil {
			return Response{}, err
		}
		if !ok {
			break
		}
		data := f.data
		if failure := at(data, "error"); truthy(failure) {
			return Response{}, streamError(at(failure, "message"), "the provider reported an error",
				firstValue(at(failure, "code"), at(failure, "type")))
		}
		model = firstValue(at(data, "model"), model)
		if usage := at(data, "usage"); truthy(usage) {
			input = firstValue(at(usage, "prompt_tokens"), input)
			output = firstValue(at(usage, "completion_tokens"), output)
			cached = firstValue(at(at(usage, "prompt_tokens_details"), "cached_tokens"), cached)
		}
		// A string indexes like a list of characters, as in the TypeScript client.
		var choice any
		count := 0
		switch choices := at(data, "choices").(type) {
		case []any:
			if count = len(choices); count > 0 {
				choice = choices[0]
			}
		case string:
			if count = len(utf16.Encode([]rune(choices))); count > 0 {
				choice = choices
			}
		}
		if !truthy(choice) {
			continue
		}
		if index := at(choice, "index"); count != 1 || !absent(index) && !same(index, json.Number("0")) {
			return Response{}, invalid("unexpected Chat choice")
		}
		if finish != nil {
			return Response{}, invalid("choice after terminal event")
		}
		delta := at(choice, "delta")
		refusal = refusal || truthy(at(delta, "refusal"))
		if truthy(at(delta, "function_call")) {
			return Response{}, invalid("legacy function call is unsupported")
		}
		if content := at(delta, "content"); !absent(content) {
			s, ok := content.(string)
			if !ok {
				return Response{}, invalid("invalid Chat text delta")
			}
			text.WriteString(s)
			onText(s)
		}
		fragments, listed := at(delta, "tool_calls").([]any)
		if !absent(at(delta, "tool_calls")) && !listed {
			return Response{}, invalid("invalid tool fragments")
		}
		for _, t := range fragments {
			if _, list := t.([]any); !list {
				if _, ok := t.(obj); !ok {
					return Response{}, invalid("invalid tool fragment")
				}
			}
			i := length
			if index := at(t, "index"); !absent(index) {
				var ok bool
				if i, ok = safeInt(index); !ok || i < 0 || i > 4095 {
					return Response{}, &Error{Message: "invalid tool index", Status: 200}
				}
			}
			p := parts[i]
			if p == nil {
				p = &fragment{id: ""}
				parts[i] = p
				length = max(length, i+1)
			}
			if signature := at(at(at(t, "extra_content"), "google"), "thought_signature"); google && !absent(signature) {
				s, ok := signature.(string)
				previous, seen := signatures[i]
				if !ok || s == "" || seen && previous != s {
					return Response{}, invalid("invalid tool signature")
				}
				if !seen {
					signed = append(signed, i)
				}
				signatures[i] = s
			}
			if kind := at(t, "type"); truthy(kind) && kind != "function" {
				return Response{}, invalid("unsupported tool call type")
			}
			if id := at(t, "id"); truthy(id) {
				if truthy(p.id) && !same(id, p.id) {
					return Response{}, invalid("conflicting tool call IDs")
				}
				p.id = id
			}
			name, arguments := at(at(t, "function"), "name"), at(at(t, "function"), "arguments")
			nameText, okName := name.(string)
			argumentsText, okArguments := arguments.(string)
			if !absent(name) && !okName || !absent(arguments) && !okArguments {
				return Response{}, invalid("invalid tool fragment")
			}
			p.name += nameText
			p.arguments += argumentsText
		}
		if reason := at(choice, "finish_reason"); truthy(reason) {
			finish = reason
		}
	}
	if finish == nil {
		return Response{}, interrupted()
	}
	stop, _ := finish.(string)
	if !slices.Contains([]string{"stop", "tool_calls", "length", "content_filter"}, stop) {
		return Response{}, invalid("unknown Chat finish reason")
	}
	if int64(len(parts)) != length {
		return Response{}, invalid("missing tool index")
	}
	calls := make([]looseCall, length)
	for i, p := range parts {
		calls[i] = looseCall{p.id, p.name, p.arguments}
	}
	if stop == "tool_calls" && len(calls) == 0 {
		return Response{}, invalid("missing tool calls")
	}
	if stop == "stop" && len(calls) > 0 && !refusal {
		return Response{}, invalid("tool calls with a text stop")
	}
	var native *Native
	if len(signed) > 0 {
		native = &Native{Protocol: ProtocolChat}
		for _, i := range signed {
			raw, err := encode(obj{"id": calls[i].id, "signature": signatures[i]})
			if err != nil {
				return Response{}, err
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
