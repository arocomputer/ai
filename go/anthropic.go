package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// thinkingBudgets maps an effort to Anthropic's thinking token budget.
var thinkingBudgets = map[string]int{"minimal": 1024, "low": 4096, "medium": 16384, "high": 32768}

type anthropicClient struct{ endpoint Endpoint }

// Anthropic returns a client for Anthropic Messages. It replays signed
// thinking blocks and groups tool results into user turns.
func Anthropic(endpoint Endpoint) Provider { return anthropicClient{endpoint} }

func (c anthropicClient) Complete(ctx context.Context, req Request) (Response, error) {
	system := req.Instructions
	if req.Schema != nil && !req.StrictSchema {
		var schema bytes.Buffer
		if err := json.Compact(&schema, req.Schema); err != nil {
			return Response{}, errors.New("ai: invalid answer schema")
		}
		system += "\n\nThe required schema:\n" + schema.String()
	}
	budget := thinkingBudgets[req.Effort]
	limit := 32000
	if req.MaxOutput > 0 {
		limit = req.MaxOutput
	}
	if budget > 0 {
		limit = max(limit, budget+4096)
	}
	messages, err := anthropicMessages(req.Messages)
	if err != nil {
		return Response{}, err
	}
	body := obj{"model": req.Model, "max_tokens": limit, "stream": true, "messages": messages}
	if req.Schema != nil && req.StrictSchema {
		body["output_config"] = obj{"format": obj{"type": "json_schema", "schema": req.Schema}}
	}
	if system != "" {
		body["system"] = []obj{{"type": "text", "text": system, "cache_control": obj{"type": "ephemeral"}}}
	}
	if budget > 0 {
		body["thinking"] = obj{"type": "enabled", "budget_tokens": budget}
	}
	if len(req.Tools) > 0 {
		tools := make([]obj, len(req.Tools))
		for i, tool := range req.Tools {
			tools[i] = function(tool, "input_schema")
			delete(tools[i], "type")
		}
		body["tools"] = tools
		choice := req.ToolChoice
		if budget > 0 && (choice.Mode == "required" || choice.Name != "") {
			return Response{}, errors.New("ai: Messages cannot force tool use with extended thinking")
		}
		switch {
		case choice.Name != "":
			body["tool_choice"] = obj{"type": "tool", "name": choice.Name, "disable_parallel_tool_use": true}
		case choice.Mode == "required":
			body["tool_choice"] = obj{"type": "any"}
		case choice.Mode != "":
			body["tool_choice"] = obj{"type": choice.Mode}
		}
	}
	auth := func(key string) map[string]string {
		return map[string]string{"X-Api-Key": key, "Anthropic-Version": "2023-06-01"}
	}
	return send(ctx, c.endpoint, "/messages", auth, req, body, decodeAnthropic)
}

// object parses tool arguments for replay. Anything but a JSON object becomes {}.
func object(arguments string) obj {
	value, _ := parseValue([]byte(arguments))
	if o, ok := value.(obj); ok {
		return o
	}
	return obj{}
}

// anthropicMessages merges consecutive messages of one role into a turn and
// marks the final block as the cache breakpoint.
func anthropicMessages(messages []Message) ([]obj, error) {
	turns := []obj{}
	add := func(role string, blocks ...any) {
		if n := len(turns); n > 0 && turns[n-1]["role"] == role {
			turns[n-1]["content"] = append(turns[n-1]["content"].([]any), blocks...)
			return
		}
		turns = append(turns, obj{"role": role, "content": append([]any{}, blocks...)})
	}
	for _, m := range messages {
		switch {
		case m.Role == "user":
			add("user", obj{"type": "text", "text": m.Text})
		case m.Role == "tool":
			add("user", obj{"type": "tool_result", "tool_use_id": m.ID, "content": m.Output})
		case m.Role != "assistant":
			return nil, errors.New("ai: invalid message role")
		case m.Native != nil && m.Native.Protocol == ProtocolAnthropic:
			blocks := make([]any, len(m.Native.Items))
			for i, item := range m.Native.Items {
				blocks[i] = item
			}
			add("assistant", blocks...)
		default:
			var blocks []any
			if m.Text != "" {
				blocks = append(blocks, obj{"type": "text", "text": m.Text})
			}
			for _, call := range m.Calls {
				blocks = append(blocks, obj{"type": "tool_use", "id": call.ID, "name": call.Name, "input": object(call.Arguments)})
			}
			add("assistant", blocks...)
		}
	}
	if len(turns) == 0 {
		return turns, nil
	}
	content := turns[len(turns)-1]["content"].([]any)
	if len(content) == 0 {
		return turns, nil
	}
	last := content[len(content)-1]
	if raw, ok := last.(json.RawMessage); ok {
		last, _ = parseValue(raw)
	}
	if block, ok := last.(obj); ok {
		block["cache_control"] = obj{"type": "ephemeral"}
		content[len(content)-1] = block
	}
	return turns, nil
}

func decodeAnthropic(stream *events, onText func(string)) (Response, error) {
	var blocks []obj
	var fragments []string // Streamed tool input per block.
	var initial []any      // The tool input each block started with, as sent.
	open := map[int64]bool{}
	var model any = undef
	usage := obj{}
	var stop any
	assign := func(source any) {
		if fields, ok := source.(obj); ok {
			for key, value := range fields {
				usage[key] = value
			}
		}
	}
	for {
		f, ok, err := stream.next()
		if err != nil {
			return Response{}, err
		}
		if !ok {
			return Response{}, interrupted()
		}
		data := f.data
		kind, _ := at(data, "type").(string)
		block := strings.HasPrefix(kind, "content_block_")
		index, okIndex := safeInt(at(data, "index"))
		if (at(data, "index") != undef || block) && (!okIndex || index < 0 || index > 4095) {
			return Response{}, &Error{Message: "invalid block index", Status: 200}
		}
		if stop != nil && block {
			return Response{}, invalid("content after stop reason")
		}
		switch kind {
		case "message_start":
			model = at(at(data, "message"), "model")
			assign(at(at(data, "message"), "usage"))
		case "content_block_start":
			started, _ := at(data, "content_block").(obj)
			if kind, _ := at(started, "type").(string); index != int64(len(blocks)) || kind == "" {
				return Response{}, invalid("invalid block start")
			}
			if started["type"] == "text" {
				s, ok := at(started, "text").(string)
				if !ok {
					return Response{}, invalid("invalid initial text")
				}
				onText(s)
			}
			var raw struct {
				Block struct{ Input json.RawMessage } `json:"content_block"`
			}
			if json.Unmarshal(f.raw, &raw) != nil {
				return Response{}, invalid("invalid block start")
			}
			var input any = undef
			if raw.Block.Input != nil {
				var compact bytes.Buffer
				if json.Compact(&compact, raw.Block.Input) != nil {
					return Response{}, invalid("invalid block start")
				}
				input = compact.String()
			}
			open[index] = true
			blocks = append(blocks, started)
			fragments = append(fragments, "")
			initial = append(initial, input)
		case "content_block_delta":
			if !open[index] {
				return Response{}, invalid("delta outside of open block")
			}
			b, d := blocks[index], at(data, "delta")
			switch at(d, "type") {
			case "text_delta":
				s, ok := at(d, "text").(string)
				if b["type"] != "text" || !ok {
					return Response{}, invalid("invalid text delta")
				}
				previous, _ := b["text"].(string)
				b["text"] = previous + s
				onText(s)
			case "input_json_delta":
				s, ok := at(d, "partial_json").(string)
				if b["type"] != "tool_use" || !ok {
					return Response{}, invalid("invalid tool delta")
				}
				if input := at(b, "input"); input != undef {
					if fields, ok := input.(obj); !ok || len(fields) > 0 {
						return Response{}, invalid("conflicting initial and streamed tool input")
					}
				}
				fragments[index] += s
			case "thinking_delta", "signature_delta":
				field := strings.TrimSuffix(at(d, "type").(string), "_delta")
				previous, _ := b[field].(string)
				s, _ := at(d, field).(string)
				b[field] = previous + s
			}
		case "content_block_stop":
			if !open[index] {
				return Response{}, invalid("unexpected block stop")
			}
			delete(open, index)
			if b := blocks[index]; b["type"] == "tool_use" && fragments[index] != "" {
				b["input"] = object(fragments[index])
			}
		case "message_delta":
			if stop != nil {
				return Response{}, invalid("unexpected message after stop reason")
			}
			if reason := at(at(data, "delta"), "stop_reason"); truthy(reason) {
				stop = reason
			}
			assign(at(data, "usage"))
		case "error":
			failure := at(data, "error")
			return Response{}, streamError(at(failure, "message"), "the provider reported an error", at(failure, "type"))
		case "message_stop":
			if len(open) > 0 {
				return Response{}, invalid("unfinished content block")
			}
			reason, _ := stop.(string)
			if !slices.Contains([]string{"end_turn", "tool_use", "stop_sequence", "max_tokens", "refusal", "pause_turn", "model_context_window_exceeded"}, reason) {
				return Response{}, invalid("missing or unknown Messages stop reason")
			}
			var text strings.Builder
			var calls []looseCall
			native := &Native{Protocol: ProtocolAnthropic, Items: make([]json.RawMessage, len(blocks))}
			for i, b := range blocks {
				switch b["type"] {
				case "text":
					s, _ := b["text"].(string)
					text.WriteString(s)
				case "tool_use":
					arguments := initial[i]
					if fragments[i] != "" {
						arguments = fragments[i]
					}
					calls = append(calls, looseCall{at(b, "id"), at(b, "name"), arguments})
				}
				if native.Items[i], err = encode(b); err != nil {
					return Response{}, err
				}
			}
			finished := reason == "end_turn" || reason == "stop_sequence"
			if reason == "tool_use" && len(calls) == 0 || finished && len(calls) > 0 {
				return Response{}, invalid("inconsistent Messages stop reason")
			}
			incomplete := reason
			switch {
			case finished || reason == "tool_use":
				incomplete = ""
			case reason == "max_tokens":
				incomplete = "max_output_tokens"
			}
			return result(draft{
				text:       text.String(),
				calls:      calls,
				stop:       reason,
				model:      model,
				incomplete: incomplete,
				native:     native,
				input:      at(usage, "input_tokens"),
				output:     at(usage, "output_tokens"),
				cached:     at(usage, "cache_read_input_tokens"),
				cacheWrite: at(usage, "cache_creation_input_tokens"),
			})
		}
	}
}
