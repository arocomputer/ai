package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"aro.computer/ai/internal/js"
)

// ResponsesOptions adjusts the Responses request for a server.
type ResponsesOptions struct {
	// Reasoning asks for encrypted reasoning, which stateless turns replay.
	Reasoning bool
	// Namespace groups the tools under this name, which ChatGPT plans require.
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

func (c responsesClient) Generate(ctx context.Context, req Request) (Reply, error) {
	namespace := c.options.Namespace
	var input []any
	for _, m := range req.Messages {
		switch m.Role {
		case "user":
			input = append(input, js.Object{"type": "message", "role": "user", "content": []js.Object{{"type": "input_text", "text": m.Text}}})
		case "tool":
			input = append(input, js.Object{"type": "function_call_output", "call_id": m.ID, "output": m.Output})
		case "assistant":
			if m.Native != nil && m.Native.Protocol == ProtocolResponses {
				for _, item := range m.Native.Items {
					input = append(input, item)
				}
				continue
			}
			if m.Text != "" {
				input = append(input, js.Object{"type": "message", "role": "assistant", "content": []js.Object{{"type": "output_text", "text": m.Text}}})
			}
			for _, call := range m.Calls {
				input = append(input, js.Object{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments})
			}
		default:
			return Reply{}, errors.New("ai: invalid message role")
		}
	}
	if input == nil {
		input = []any{}
	}
	body := js.Object{"model": req.Model, "input": input, "stream": true, "store": false}
	if req.MaxTokens > 0 {
		body["max_output_tokens"] = req.MaxTokens
	}
	if req.Instructions != "" {
		body["instructions"] = req.Instructions
	}
	if c.options.Reasoning {
		body["include"] = []string{"reasoning.encrypted_content"}
	}
	if req.Effort != "" {
		body["reasoning"] = js.Object{"effort": req.Effort}
	}
	if len(req.Tools) > 0 {
		choice := req.Choice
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
				body["tool_choice"] = js.Object{"type": "function", "name": choice.Name}
			}
		} else if choice.Mode != "" {
			body["tool_choice"] = choice.Mode
		}
		functions := make([]js.Object, 0, len(tools))
		for _, tool := range tools {
			functions = append(functions, function(tool, "parameters"))
		}
		if namespace != "" {
			body["tools"] = []js.Object{{"type": "namespace", "name": namespace, "description": "Application tools.", "tools": functions}}
		} else {
			body["tools"] = functions
		}
	}
	if req.Schema != nil {
		format := js.Object{"type": "json_schema", "name": "answer", "schema": req.Schema}
		if req.Strict {
			format["strict"] = true
		}
		body["text"] = js.Object{"format": format}
	}
	return send(ctx, c.endpoint, "/responses", bearer, req, body, func(stream *events, onText func(string)) (Reply, error) {
		return decodeResponses(stream, onText, namespace)
	})
}

// function encodes a tool with its schema under the protocol's field name.
func function(tool Tool, schema string) js.Object {
	f := js.Object{"type": "function", "name": tool.Name, "description": tool.Description}
	if tool.Schema != nil {
		f[schema] = tool.Schema
	}
	return f
}

// item pairs a decoded output item with the provider's bytes, which replay keeps.
type item struct {
	value any
	raw   json.RawMessage
}

func checkStatus(it any, partial bool) error {
	status := js.At(it, "status")
	if js.Absent(status) || status == "completed" {
		return nil
	}
	if status == "incomplete" {
		if !partial {
			return invalid("incomplete response item")
		}
	} else if kind := js.At(it, "type"); kind == "message" || kind == "function_call" {
		return invalid("unexpected item status")
	}
	return nil
}

func decodeResponses(stream *events, onText func(string), namespace string) (Reply, error) {
	type announced struct {
		item any
		args *strings.Builder // Nil until the stream sends any.
		done bool
	}
	var streamed []item
	pending := map[int64]*announced{}
	finished := map[int64]bool{}
	refusal, shown := false, false
	for {
		f, ok, err := stream.next()
		if err != nil {
			return Reply{}, err
		}
		if !ok {
			return Reply{}, interrupted()
		}
		data := f.data
		switch kind := f.kind(); kind {
		case "response.output_text.delta":
			delta, ok := js.At(data, "delta").(string)
			if !ok {
				return Reply{}, invalid("invalid response text delta")
			}
			shown = shown || delta != ""
			onText(delta)
		case "response.refusal.delta", "response.refusal.done":
			refusal = true
		case "response.output_item.added":
			call := js.At(data, "item")
			if js.At(call, "type") != "function_call" {
				break
			}
			index, ok := js.Int(js.At(data, "output_index"))
			if !ok || index < 0 || pending[index] != nil || finished[index] {
				return Reply{}, invalid("invalid tool announcement")
			}
			entry := &announced{item: call}
			if args := js.At(call, "arguments"); args != js.Undefined {
				s, ok := args.(string)
				if !ok {
					return Reply{}, invalid("invalid initial tool arguments")
				}
				if s != "" {
					entry.args = &strings.Builder{}
					entry.args.WriteString(s)
				}
			}
			pending[index] = entry
		case "response.function_call_arguments.delta", "response.function_call_arguments.done":
			index, ok := js.Int(js.At(data, "output_index"))
			call := pending[index]
			if !ok || call == nil || call.done {
				return Reply{}, invalid("unexpected tool arguments")
			}
			if id, itemID := js.At(call.item, "id"), js.At(data, "item_id"); js.Truthy(id) && js.Truthy(itemID) && !js.Same(id, itemID) {
				return Reply{}, invalid("unexpected tool arguments")
			}
			if kind == "response.function_call_arguments.delta" {
				delta, ok := js.At(data, "delta").(string)
				if !ok {
					return Reply{}, invalid("invalid tool delta")
				}
				if call.args == nil {
					call.args = &strings.Builder{}
				}
				call.args.WriteString(delta)
			} else {
				arguments, ok := js.At(data, "arguments").(string)
				if !ok || call.args != nil && arguments != call.args.String() {
					return Reply{}, invalid("conflicting tool arguments")
				}
				if call.args == nil {
					call.args = &strings.Builder{}
					call.args.WriteString(arguments)
				}
				call.done = true
			}
		case "response.output_item.done":
			index, known := int64(-1), false
			if v := js.At(data, "output_index"); v != js.Undefined {
				var ok bool
				if index, ok = js.Int(v); !ok || index < 0 || finished[index] {
					return Reply{}, invalid("invalid output index")
				}
				finished[index] = true
				known = true
			}
			done := js.At(data, "item")
			if call := pending[index]; known && call != nil {
				conflict := js.At(done, "type") != "function_call" ||
					call.args != nil && !js.Same(call.args.String(), js.At(done, "arguments"))
				for _, key := range []string{"id", "call_id", "name", "namespace"} {
					conflict = conflict || !js.Same(js.At(call.item, key), js.At(done, key))
				}
				if conflict {
					return Reply{}, invalid("conflicting announced tool call")
				}
				delete(pending, index)
			}
			if _, ok := js.At(done, "type").(string); !ok {
				return Reply{}, invalid("invalid response item")
			}
			if js.At(done, "type") == "message" {
				if parts, ok := js.At(done, "content").([]any); ok {
					for _, part := range parts {
						refusal = refusal || js.At(part, "type") == "refusal"
					}
				}
			}
			streamed = append(streamed, item{done, bytes.Clone(js.Member(f.raw, "item"))})
		case "response.completed", "response.incomplete":
			r, ok := js.At(data, "response").(js.Object)
			status := js.At(r, "status")
			if !ok || status != js.Undefined && status != "completed" && status != "incomplete" {
				return Reply{}, invalid("unexpected response status")
			}
			output, listed := js.At(r, "output").([]any)
			if js.At(r, "output") != js.Undefined && !listed {
				return Reply{}, invalid("invalid response output")
			}
			partial := kind == "response.incomplete" || status == "incomplete"
			if !partial && len(pending) > 0 {
				return Reply{}, invalid("unfinished tool call")
			}
			reason := js.At(js.At(r, "incomplete_details"), "reason")
			if !js.Absent(js.At(r, "error")) || !partial && !js.Absent(reason) {
				return Reply{}, invalid("conflicting response status")
			}
			final := streamed
			if listed {
				var raw []json.RawMessage
				if json.Unmarshal(js.Member(js.Member(f.raw, "response"), "output"), &raw) != nil || len(raw) != len(output) {
					return Reply{}, invalid("invalid response output")
				}
				final = make([]item, len(output))
				for i := range output {
					final[i] = item{output[i], raw[i]}
				}
			}
			var kept []item
			var calls []looseCall
			var text strings.Builder
			for _, it := range final {
				kind, ok := js.At(it.value, "type").(string)
				if !ok {
					return Reply{}, invalid("invalid response item")
				}
				if err := checkStatus(it.value, partial); err != nil {
					return Reply{}, err
				}
				if kind == "reasoning" && !js.Truthy(js.At(it.value, "encrypted_content")) {
					continue
				}
				kept = append(kept, it)
				switch kind {
				case "function_call":
					name, ok := js.At(it.value, "name").(string)
					if !ok {
						return Reply{}, invalid("invalid tool name")
					}
					if space := js.At(it.value, "namespace"); js.Truthy(space) && space != namespace {
						return Reply{}, invalid("unexpected tool namespace")
					}
					if namespace != "" {
						for _, separator := range []string{".", ":", "/"} {
							if strings.HasPrefix(name, namespace+separator) {
								name = name[len(namespace)+1:]
								break
							}
						}
					}
					calls = append(calls, looseCall{js.At(it.value, "call_id"), name, js.At(it.value, "arguments")})
				case "message":
					// The item is replayed as it came, so another role would speak for the user or the app.
					if role := js.At(it.value, "role"); !js.Absent(role) && role != "assistant" {
						return Reply{}, invalid("unexpected message role")
					}
					parts, ok := js.At(it.value, "content").([]any)
					if !ok {
						return Reply{}, invalid("invalid message")
					}
					for _, part := range parts {
						switch js.At(part, "type") {
						case "refusal":
							refusal = true
						case "output_text":
							s, ok := js.At(part, "text").(string)
							if !ok {
								return Reply{}, invalid("invalid output text")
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
						return Reply{}, err
					}
					if js.At(it.value, "type") == "function_call" {
						proposed = append(proposed, it.value)
					}
				}
				for _, it := range kept {
					if js.At(it.value, "type") == "function_call" {
						settled = append(settled, it.value)
					}
				}
				conflict := len(proposed) != len(settled)
				for i := 0; !conflict && i < len(proposed); i++ {
					for _, key := range []string{"call_id", "name", "namespace", "arguments"} {
						conflict = conflict || !js.Same(js.At(proposed[i], key), js.At(settled[i], key))
					}
				}
				if conflict {
					return Reply{}, invalid("conflicting tool calls in final response")
				}
			}
			if shown && text.Len() == 0 && !partial {
				return Reply{}, invalid("completed response lost its streamed text")
			}
			incomplete := ""
			switch {
			case refusal:
				incomplete = "refusal"
			case partial:
				incomplete = "incomplete"
				// A reason of another type is also the stop reason, which result rejects.
				if s, ok := reason.(string); ok && s != "" {
					incomplete = s
				}
			}
			fallback := "completed"
			if partial {
				fallback = "incomplete"
			}
			usage := js.At(r, "usage")
			native := &Native{Protocol: ProtocolResponses, Items: make([]json.RawMessage, len(kept))}
			for i, it := range kept {
				native.Items[i] = it.raw
			}
			return result(draft{
				text:       text.String(),
				calls:      calls,
				model:      js.At(r, "model"),
				stop:       js.First(reason, status, fallback),
				incomplete: incomplete,
				native:     native,
				input:      js.At(usage, "input_tokens"),
				output:     js.At(usage, "output_tokens"),
				cached:     js.At(js.At(usage, "input_tokens_details"), "cached_tokens"),
			})
		case "response.failed":
			failure := js.At(js.At(data, "response"), "error")
			return Reply{}, streamError(js.At(failure, "message"), "the response failed", js.At(failure, "code"))
		case "error":
			return Reply{}, streamError(firstTruthy(js.At(data, "message"), js.At(js.At(data, "error"), "message")),
				"the provider reported an error", js.First(js.At(data, "code"), js.At(js.At(data, "error"), "code")))
		}
	}
}

// streamError reports a failure the provider sent inside an HTTP 200 stream.
func streamError(message any, summary string, code any) *Error {
	var id, detail string
	if js.Truthy(message) {
		detail = js.Text(message)
	}
	if !js.Absent(code) {
		id = js.Text(code)
	}
	return failed(summary, 200, id, detail)
}

func firstTruthy(values ...any) any {
	for _, v := range values {
		if js.Truthy(v) {
			return v
		}
	}
	return js.Undefined
}
