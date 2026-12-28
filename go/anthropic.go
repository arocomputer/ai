package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"aro.computer/ai/internal/js"
)

type anthropicClient struct{ endpoint Endpoint }

// Anthropic returns a client for Anthropic Messages. It replays signed
// thinking blocks and groups tool results into user turns.
func Anthropic(endpoint Endpoint) Provider { return anthropicClient{endpoint} }

func (c anthropicClient) Generate(ctx context.Context, req Request) (Reply, error) {
	system := req.Instructions
	if req.Schema != nil && !req.Strict {
		var schema bytes.Buffer
		if err := json.Compact(&schema, req.Schema); err != nil {
			return Reply{}, errors.New("ai: invalid answer schema")
		}
		system += "\n\nThe required schema:\n" + schema.String()
	}
	limit := 32000
	if req.MaxTokens > 0 {
		limit = req.MaxTokens
	}
	messages, err := anthropicMessages(req.Messages)
	if err != nil {
		return Reply{}, err
	}
	body := js.Object{"model": req.Model, "max_tokens": limit, "stream": true, "messages": messages}
	output := js.Object{}
	if req.Schema != nil && req.Strict {
		output["format"] = js.Object{"type": "json_schema", "schema": req.Schema}
	}
	if req.Effort != "" {
		output["effort"] = req.Effort
		// Opus 4.6 to 4.8 think only when asked. Later models always accept adaptive thinking.
		body["thinking"] = js.Object{"type": "adaptive"}
	}
	if len(output) > 0 {
		body["output_config"] = output
	}
	if system != "" {
		body["system"] = []js.Object{{"type": "text", "text": system, "cache_control": js.Object{"type": "ephemeral"}}}
	}
	if len(req.Tools) > 0 {
		tools := make([]js.Object, len(req.Tools))
		for i, tool := range req.Tools {
			tools[i] = function(tool, "input_schema")
			delete(tools[i], "type")
		}
		body["tools"] = tools
		choice := req.Choice
		switch {
		case choice.Name != "":
			body["tool_choice"] = js.Object{"type": "tool", "name": choice.Name, "disable_parallel_tool_use": true}
		case choice.Mode == "required":
			body["tool_choice"] = js.Object{"type": "any"}
		case choice.Mode != "":
			body["tool_choice"] = js.Object{"type": choice.Mode}
		}
	}
	auth := func(key string) map[string]string {
		return map[string]string{"X-Api-Key": key, "Anthropic-Version": "2023-06-01"}
	}
	return send(ctx, c.endpoint, "/messages", auth, req, body, decodeAnthropic)
}

// object parses tool arguments for replay. Anything but a JSON object becomes {}.
func object(arguments string) js.Object {
	value, _ := js.Parse([]byte(arguments))
	if o, ok := value.(js.Object); ok {
		return o
	}
	return js.Object{}
}

// anthropicMessages merges consecutive messages of one role into a turn and
// marks the final block as the cache breakpoint.
func anthropicMessages(messages []Message) ([]js.Object, error) {
	turns := []js.Object{}
	add := func(role string, blocks ...any) {
		if n := len(turns); n > 0 && turns[n-1]["role"] == role {
			turns[n-1]["content"] = append(turns[n-1]["content"].([]any), blocks...)
			return
		}
		turns = append(turns, js.Object{"role": role, "content": append([]any{}, blocks...)})
	}
	for _, m := range messages {
		switch {
		case m.Role == "user":
			add("user", js.Object{"type": "text", "text": m.Text})
		case m.Role == "tool":
			add("user", js.Object{"type": "tool_result", "tool_use_id": m.ID, "content": m.Output})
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
				blocks = append(blocks, js.Object{"type": "text", "text": m.Text})
			}
			for _, call := range m.Calls {
				blocks = append(blocks, js.Object{"type": "tool_use", "id": call.ID, "name": call.Name, "input": object(call.Arguments)})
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
		last, _ = js.Parse(raw)
	}
	if block, ok := last.(js.Object); ok {
		block["cache_control"] = js.Object{"type": "ephemeral"}
		content[len(content)-1] = block
	}
	return turns, nil
}

func decodeAnthropic(stream *events, onText func(string)) (Reply, error) {
	var blocks []js.Object
	var fragments []*strings.Builder
	var grown []map[string]*strings.Builder // Streamed fields of each block, joined when it stops.
	var initial []any
	open := map[int64]bool{}
	var model any = js.Undefined
	usage := js.Object{}
	var stop any
	repeated := false
	grow := func(index int64, field, fragment string) {
		b := grown[index][field]
		if b == nil {
			b = &strings.Builder{}
			initial, _ := blocks[index][field].(string)
			b.WriteString(initial)
			grown[index][field] = b
		}
		b.WriteString(fragment)
	}
	assign := func(source any) {
		if fields, ok := source.(js.Object); ok {
			for key, value := range fields {
				usage[key] = value
			}
		}
	}
	for {
		f, ok, err := stream.next()
		if err != nil {
			return Reply{}, err
		}
		if !ok {
			return Reply{}, interrupted()
		}
		data := f.data
		kind, _ := js.At(data, "type").(string)
		block := strings.HasPrefix(kind, "content_block_")
		index, okIndex := js.Int(js.At(data, "index"))
		if (js.At(data, "index") != js.Undefined || block) && (!okIndex || index < 0 || index > 4095) {
			return Reply{}, &Error{Message: "invalid block index", Status: 200}
		}
		if stop != nil && block {
			return Reply{}, invalid("content after stop reason")
		}
		switch kind {
		case "message_start":
			model = js.At(js.At(data, "message"), "model")
			assign(js.At(js.At(data, "message"), "usage"))
		case "content_block_start":
			started, _ := js.At(data, "content_block").(js.Object)
			if kind, _ := js.At(started, "type").(string); index != int64(len(blocks)) || kind == "" {
				return Reply{}, invalid("invalid block start")
			}
			if started["type"] == "text" {
				s, ok := js.At(started, "text").(string)
				if !ok {
					return Reply{}, invalid("invalid initial text")
				}
				onText(s)
			}
			var input any = js.Undefined
			if started["type"] == "tool_use" {
				if sent := js.Member(js.Member(f.raw, "content_block"), "input"); sent != nil {
					var compact bytes.Buffer
					if json.Compact(&compact, sent) != nil {
						return Reply{}, invalid("invalid block start")
					}
					input = compact.String()
				}
				// Parsing the event kept only the last of any repeated argument.
				repeated = repeated || parseUnique(f.raw) != nil
			}
			open[index] = true
			blocks = append(blocks, started)
			fragments = append(fragments, &strings.Builder{})
			grown = append(grown, map[string]*strings.Builder{})
			initial = append(initial, input)
		case "content_block_delta":
			if !open[index] {
				return Reply{}, invalid("delta outside of open block")
			}
			b, d := blocks[index], js.At(data, "delta")
			switch js.At(d, "type") {
			case "text_delta":
				s, ok := js.At(d, "text").(string)
				if b["type"] != "text" || !ok {
					return Reply{}, invalid("invalid text delta")
				}
				grow(index, "text", s)
				onText(s)
			case "input_json_delta":
				s, ok := js.At(d, "partial_json").(string)
				if b["type"] != "tool_use" || !ok {
					return Reply{}, invalid("invalid tool delta")
				}
				if input := js.At(b, "input"); input != js.Undefined {
					if fields, ok := input.(js.Object); !ok || len(fields) > 0 {
						return Reply{}, invalid("conflicting initial and streamed tool input")
					}
				}
				fragments[index].WriteString(s)
			case "thinking_delta", "signature_delta":
				field := strings.TrimSuffix(js.At(d, "type").(string), "_delta")
				s, _ := js.At(d, field).(string)
				grow(index, field, s)
			}
		case "content_block_stop":
			if !open[index] {
				return Reply{}, invalid("unexpected block stop")
			}
			delete(open, index)
			for field, text := range grown[index] {
				blocks[index][field] = text.String()
			}
			if b := blocks[index]; b["type"] == "tool_use" && fragments[index].Len() > 0 {
				b["input"] = object(fragments[index].String())
			}
		case "message_delta":
			if stop != nil {
				return Reply{}, invalid("unexpected message after stop reason")
			}
			if reason := js.At(js.At(data, "delta"), "stop_reason"); js.Truthy(reason) {
				stop = reason
			}
			assign(js.At(data, "usage"))
		case "error":
			failure := js.At(data, "error")
			return Reply{}, streamError(js.At(failure, "message"), "the provider reported an error", js.At(failure, "type"))
		case "message_stop":
			if len(open) > 0 {
				return Reply{}, invalid("unfinished content block")
			}
			if repeated && stop == "tool_use" {
				return Reply{}, invalid("duplicate JSON key in tool input")
			}
			reason, _ := stop.(string)
			if !slices.Contains([]string{"end_turn", "tool_use", "stop_sequence", "max_tokens", "refusal", "pause_turn", "model_context_window_exceeded"}, reason) {
				return Reply{}, invalid("missing or unknown Messages stop reason")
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
					if fragments[i].Len() > 0 {
						arguments = fragments[i].String()
					}
					calls = append(calls, looseCall{js.At(b, "id"), js.At(b, "name"), arguments})
				}
				if native.Items[i], err = js.Encode(b); err != nil {
					return Reply{}, err
				}
			}
			finished := reason == "end_turn" || reason == "stop_sequence"
			if reason == "tool_use" && len(calls) == 0 || finished && len(calls) > 0 {
				return Reply{}, invalid("inconsistent Messages stop reason")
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
				input:      js.At(usage, "input_tokens"),
				output:     js.At(usage, "output_tokens"),
				cached:     js.At(usage, "cache_read_input_tokens"),
				cacheWrite: js.At(usage, "cache_creation_input_tokens"),
			})
		}
	}
}
