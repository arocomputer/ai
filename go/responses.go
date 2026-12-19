package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ResponsesOptions adjusts the Responses request for a server.
type ResponsesOptions struct {
	// Reasoning asks for encrypted reasoning, which stateless turns replay.
	Reasoning bool
	// Namespace wraps the tools for ChatGPT plan access.
	Namespace string
	// IsolateNamedTool offers only the named tool and requires a call, for
	// servers that reject the standard function selector.
	IsolateNamedTool bool
}

type responsesClient struct {
	endpoint Endpoint
	options  ResponsesOptions
}

// Responses returns a client for the Responses protocol. Stateless turns
// replay encrypted reasoning from the caller's transcript.
func Responses(endpoint Endpoint, options ResponsesOptions) Provider {
	return responsesClient{endpoint, options}
}

func bearer(key string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + key}
}

func (c responsesClient) Complete(ctx context.Context, req Request) (Response, error) {
	namespace := c.options.Namespace
	var input []any
	for _, m := range req.Messages {
		switch m.Role {
		case "user":
			input = append(input, obj{"type": "message", "role": "user", "content": []obj{{"type": "input_text", "text": m.Text}}})
		case "tool":
			input = append(input, obj{"type": "function_call_output", "call_id": m.ID, "output": m.Output})
		case "assistant":
			if m.Native != nil && m.Native.Protocol == ProtocolResponses {
				for _, item := range m.Native.Items {
					input = append(input, item)
				}
				continue
			}
			if m.Text != "" {
				input = append(input, obj{"type": "message", "role": "assistant", "content": []obj{{"type": "output_text", "text": m.Text}}})
			}
			for _, call := range m.Calls {
				input = append(input, obj{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments})
			}
		default:
			return Response{}, errors.New("ai: invalid message role")
		}
	}
	if input == nil {
		input = []any{}
	}
	body := obj{"model": req.Model, "input": input, "stream": true, "store": false}
	// Namespaced plan requests keep their provider-managed output budget.
	if namespace == "" && req.MaxOutput > 0 {
		body["max_output_tokens"] = req.MaxOutput
	}
	if req.Instructions != "" {
		body["instructions"] = req.Instructions
	}
	if c.options.Reasoning {
		body["include"] = []string{"reasoning.encrypted_content"}
	}
	if req.Effort != "" {
		body["reasoning"] = obj{"effort": req.Effort}
	}
	if len(req.Tools) > 0 {
		choice := req.ToolChoice
		tools := req.Tools
		if choice.Name != "" {
			body["parallel_tool_calls"] = false
			// llama.cpp parses named choices as Chat Completions objects even on /responses.
			if namespace != "" || c.options.IsolateNamedTool {
				tools = nil
				for _, tool := range req.Tools {
					if tool.Name == choice.Name {
						tools = append(tools, tool)
					}
				}
				body["tool_choice"] = "required"
			} else {
				body["tool_choice"] = obj{"type": "function", "name": choice.Name}
			}
		} else if choice.Mode != "" {
			body["tool_choice"] = choice.Mode
		}
		functions := make([]obj, 0, len(tools))
		for _, tool := range tools {
			functions = append(functions, function(tool, "parameters"))
		}
		if namespace != "" {
			body["tools"] = []obj{{"type": "namespace", "name": namespace, "description": "Application tools.", "tools": functions}}
		} else {
			body["tools"] = functions
		}
	}
	if req.Schema != nil {
		format := obj{"type": "json_schema", "name": "answer", "schema": req.Schema}
		if req.StrictSchema {
			format["strict"] = true
		}
		body["text"] = obj{"format": format}
	}
	return send(ctx, c.endpoint, "/responses", bearer, req, body, func(stream *events, onText func(string)) (Response, error) {
		return decodeResponses(stream, onText, namespace)
	})
}

// function encodes a tool with its schema under the protocol's field name.
func function(tool Tool, schema string) obj {
	f := obj{"type": "function", "name": tool.Name, "description": tool.Description}
	if tool.Parameters != nil {
		f[schema] = tool.Parameters
	}
	return f
}

// item pairs a decoded output item with the provider's bytes, which replay keeps.
type item struct {
	value any
	raw   json.RawMessage
}

func checkStatus(it any, partial bool) error {
	status := at(it, "status")
	if absent(status) || status == "completed" {
		return nil
	}
	if status == "incomplete" {
		if !partial {
			return invalid("incomplete response item")
		}
	} else if kind := at(it, "type"); kind == "message" || kind == "function_call" {
		return invalid("unexpected item status")
	}
	return nil
}

func decodeResponses(stream *events, onText func(string), namespace string) (Response, error) {
	type announced struct {
		item any
		args *string
		done bool
	}
	var streamed []item
	pending := map[int64]*announced{}
	finished := map[int64]bool{}
	refusal := false
	for {
		f, ok, err := stream.next()
		if err != nil {
			return Response{}, err
		}
		if !ok {
			return Response{}, interrupted()
		}
		data := f.data
		switch kind := f.kind(); kind {
		case "response.output_text.delta":
			delta, ok := at(data, "delta").(string)
			if !ok {
				return Response{}, invalid("invalid response text delta")
			}
			onText(delta)
		case "response.refusal.delta", "response.refusal.done":
			refusal = true
		case "response.output_item.added":
			call := at(data, "item")
			if at(call, "type") != "function_call" {
				break
			}
			index, ok := safeInt(at(data, "output_index"))
			if !ok || index < 0 || pending[index] != nil || finished[index] {
				return Response{}, invalid("invalid tool announcement")
			}
			entry := &announced{item: call}
			if args := at(call, "arguments"); args != undef {
				s, ok := args.(string)
				if !ok {
					return Response{}, invalid("invalid initial tool arguments")
				}
				if s != "" {
					entry.args = &s
				}
			}
			pending[index] = entry
		case "response.function_call_arguments.delta", "response.function_call_arguments.done":
			index, ok := safeInt(at(data, "output_index"))
			call := pending[index]
			if !ok || call == nil || call.done {
				return Response{}, invalid("unexpected tool arguments")
			}
			if id, itemID := at(call.item, "id"), at(data, "item_id"); truthy(id) && truthy(itemID) && !same(id, itemID) {
				return Response{}, invalid("unexpected tool arguments")
			}
			if kind == "response.function_call_arguments.delta" {
				delta, ok := at(data, "delta").(string)
				if !ok {
					return Response{}, invalid("invalid tool delta")
				}
				if call.args != nil {
					delta = *call.args + delta
				}
				call.args = &delta
			} else {
				arguments, ok := at(data, "arguments").(string)
				if !ok || call.args != nil && arguments != *call.args {
					return Response{}, invalid("conflicting tool arguments")
				}
				call.args = &arguments
				call.done = true
			}
		case "response.output_item.done":
			index, known := int64(-1), false
			if v := at(data, "output_index"); v != undef {
				var ok bool
				if index, ok = safeInt(v); !ok || index < 0 || finished[index] {
					return Response{}, invalid("invalid output index")
				}
				finished[index] = true
				known = true
			}
			done := at(data, "item")
			if call := pending[index]; known && call != nil {
				conflict := at(done, "type") != "function_call" ||
					call.args != nil && !same(*call.args, at(done, "arguments"))
				for _, key := range []string{"id", "call_id", "name", "namespace"} {
					conflict = conflict || !same(at(call.item, key), at(done, key))
				}
				if conflict {
					return Response{}, invalid("conflicting announced tool call")
				}
				delete(pending, index)
			}
			if _, ok := at(done, "type").(string); !ok {
				return Response{}, invalid("invalid response item")
			}
			if at(done, "type") == "message" {
				if parts, ok := at(done, "content").([]any); ok {
					for _, part := range parts {
						refusal = refusal || at(part, "type") == "refusal"
					}
				}
			}
			var raw struct{ Item json.RawMessage }
			if json.Unmarshal(f.raw, &raw) != nil {
				return Response{}, invalid("invalid response item")
			}
			streamed = append(streamed, item{done, raw.Item})
		case "response.completed", "response.incomplete":
			r, ok := at(data, "response").(obj)
			status := at(r, "status")
			if !ok || status != undef && status != "completed" && status != "incomplete" {
				return Response{}, invalid("unexpected response status")
			}
			output, listed := at(r, "output").([]any)
			if at(r, "output") != undef && !listed {
				return Response{}, invalid("invalid response output")
			}
			partial := kind == "response.incomplete" || status == "incomplete"
			if !partial && len(pending) > 0 {
				return Response{}, invalid("unfinished tool call")
			}
			reason := at(at(r, "incomplete_details"), "reason")
			if !absent(at(r, "error")) || !partial && !absent(reason) {
				return Response{}, invalid("conflicting response status")
			}
			final := streamed
			if listed {
				var raw struct {
					Response struct{ Output []json.RawMessage }
				}
				if json.Unmarshal(f.raw, &raw) != nil || len(raw.Response.Output) != len(output) {
					return Response{}, invalid("invalid response output")
				}
				final = make([]item, len(output))
				for i := range output {
					final[i] = item{output[i], raw.Response.Output[i]}
				}
			}
			var kept []item
			var calls []looseCall
			var text strings.Builder
			for _, it := range final {
				kind, ok := at(it.value, "type").(string)
				if !ok {
					return Response{}, invalid("invalid response item")
				}
				if err := checkStatus(it.value, partial); err != nil {
					return Response{}, err
				}
				if kind == "reasoning" && !truthy(at(it.value, "encrypted_content")) {
					continue
				}
				kept = append(kept, it)
				switch kind {
				case "function_call":
					name, ok := at(it.value, "name").(string)
					if !ok {
						return Response{}, invalid("invalid tool name")
					}
					if space := at(it.value, "namespace"); truthy(space) && space != namespace {
						return Response{}, invalid("unexpected tool namespace")
					}
					if namespace != "" {
						for _, separator := range []string{".", ":", "/"} {
							if strings.HasPrefix(name, namespace+separator) {
								name = name[len(namespace)+1:]
								break
							}
						}
					}
					calls = append(calls, looseCall{at(it.value, "call_id"), name, at(it.value, "arguments")})
				case "message":
					parts, ok := at(it.value, "content").([]any)
					if !ok {
						return Response{}, invalid("invalid message")
					}
					for _, part := range parts {
						switch at(part, "type") {
						case "refusal":
							refusal = true
						case "output_text":
							s, ok := at(part, "text").(string)
							if !ok {
								return Response{}, invalid("invalid output text")
							}
							text.WriteString(s)
						}
					}
				}
			}
			if listed && len(streamed) > 0 {
				var proposed, settled []any
				for _, it := range streamed {
					if err := checkStatus(it.value, partial); err != nil {
						return Response{}, err
					}
					if at(it.value, "type") == "function_call" {
						proposed = append(proposed, it.value)
					}
				}
				for _, it := range kept {
					if at(it.value, "type") == "function_call" {
						settled = append(settled, it.value)
					}
				}
				conflict := len(proposed) != len(settled)
				for i := 0; !conflict && i < len(proposed); i++ {
					for _, key := range []string{"call_id", "name", "namespace", "arguments"} {
						conflict = conflict || !same(at(proposed[i], key), at(settled[i], key))
					}
				}
				if conflict {
					return Response{}, invalid("conflicting tool calls in final response")
				}
			}
			incomplete := ""
			switch {
			case refusal:
				incomplete = "refusal"
			case partial:
				incomplete = "incomplete"
				if s, ok := reason.(string); ok && s != "" {
					incomplete = s
				} else if truthy(reason) {
					return Response{}, invalid("invalid stop reason")
				}
			}
			fallback := "completed"
			if partial {
				fallback = "incomplete"
			}
			usage := at(r, "usage")
			native := &Native{Protocol: ProtocolResponses, Items: make([]json.RawMessage, len(kept))}
			for i, it := range kept {
				native.Items[i] = it.raw
			}
			return result(draft{
				text:       text.String(),
				calls:      calls,
				model:      at(r, "model"),
				stop:       firstValue(reason, status, fallback),
				incomplete: incomplete,
				native:     native,
				input:      at(usage, "input_tokens"),
				output:     at(usage, "output_tokens"),
				cached:     at(at(usage, "input_tokens_details"), "cached_tokens"),
			})
		case "response.failed":
			failure := at(at(data, "response"), "error")
			return Response{}, streamError(at(failure, "message"), "the response failed", at(failure, "code"))
		case "error":
			return Response{}, streamError(firstTruthy(at(data, "message"), at(at(data, "error"), "message")),
				"the provider reported an error", firstValue(at(data, "code"), at(at(data, "error"), "code")))
		}
	}
}

// streamError reports a failure the provider sent inside an HTTP 200 stream.
func streamError(message any, fallback string, code any) *Error {
	e := &Error{Message: fallback, Status: 200}
	if truthy(message) {
		e.Message = text(message)
	}
	if !absent(code) {
		e.Code = text(code)
	}
	return e
}

func firstTruthy(values ...any) any {
	for _, v := range values {
		if truthy(v) {
			return v
		}
	}
	return undef
}
