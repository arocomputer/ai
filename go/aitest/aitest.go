// Package aitest answers an Ai client with scripted replies, so an application
// can test its own code offline. It stands in for the HTTP transport, so Ai's
// encoding and validation still run.
package aitest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"aro.computer/ai"
)

// Reply is one scripted answer.
type Reply struct {
	Text string
	// Calls may leave out Arguments, which default to {}, and ID, which
	// defaults to call_1, call_2 and so on.
	Calls []ai.Call
	// Usage is nil for a reply that reports none. CacheWrite is ignored.
	Usage *ai.Usage
	// Outcome may be OutcomeRefused or OutcomeTruncated to end the reply early.
	Outcome ai.Outcome
	// Status fails the request with this HTTP status instead. A client with
	// retries tries again at once.
	Status int
}

// Request is what the client sent, without its credentials.
type Request struct {
	URL  string
	Body map[string]any
}

// Model is an http.RoundTripper that plays a script. It is safe for
// concurrent use, though concurrent turns take replies in arrival order.
type Model struct {
	mu       sync.Mutex
	replies  []Reply
	requests []Request
	ids      int
}

// Script answers each request with the next reply, in the protocol the client
// speaks. A request beyond the last reply fails with the code script_ended.
func Script(replies ...Reply) *Model { return &Model{replies: slices.Clone(replies)} }

// Client returns an HTTP client for ai.Options.HTTPClient.
func (m *Model) Client() *http.Client { return &http.Client{Transport: m} }

// Requests returns what the client has sent so far.
func (m *Model) Requests() []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.requests)
}

func (m *Model) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	sent := Request{URL: r.URL.String()}
	if err := json.NewDecoder(r.Body).Decode(&sent.Body); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, sent)
	if len(m.requests) > len(m.replies) {
		return failed(400, "script_ended"), nil
	}
	reply := m.replies[len(m.requests)-1]
	if reply.Status != 0 {
		return failed(reply.Status, "scripted"), nil
	}
	reply.Calls = slices.Clone(reply.Calls)
	for i := range reply.Calls {
		call := &reply.Calls[i]
		if call.ID == "" {
			m.ids++
			call.ID = fmt.Sprint("call_", m.ids)
		}
		if call.Arguments == "" {
			call.Arguments = "{}"
		}
	}
	events := reply.chat
	switch {
	case strings.HasSuffix(r.URL.Path, "/responses"):
		events = reply.responses
	case strings.HasSuffix(r.URL.Path, "/messages"):
		events = reply.messages
	}
	var body bytes.Buffer
	for _, event := range events() {
		data, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&body, "data: %s\n\n", data)
	}
	return response(200, "text/event-stream", body.Bytes()), nil
}

type object = map[string]any

func response(status int, kind string, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(bytes.NewReader(body))}
}

func failed(status int, code string) *http.Response {
	body, _ := json.Marshal(object{"error": object{"type": code, "code": code, "message": "The test script returned this failure"}})
	res := response(status, "application/json", body)
	res.Header.Set("Retry-After", "0")
	return res
}

func (r Reply) chat() []object {
	delta, last := object{}, object{}
	if r.Text != "" {
		delta["content"] = r.Text
	}
	finish := "stop"
	if len(r.Calls) > 0 {
		finish = "tool_calls"
		var calls []object
		for i, call := range r.Calls {
			calls = append(calls, object{"index": i, "id": call.ID, "type": "function",
				"function": object{"name": call.Name, "arguments": call.Arguments}})
		}
		delta["tool_calls"] = calls
	}
	switch r.Outcome {
	case ai.OutcomeRefused:
		last["refusal"] = "Refused"
	case ai.OutcomeTruncated:
		finish = "length"
	}
	final := object{"choices": []object{{"delta": last, "finish_reason": finish}}}
	if r.Usage != nil {
		final["usage"] = object{"prompt_tokens": r.Usage.Input, "completion_tokens": r.Usage.Output,
			"prompt_tokens_details": object{"cached_tokens": r.Usage.Cached}}
	}
	return []object{{"choices": []object{{"delta": delta}}}, final}
}

func (r Reply) responses() []object {
	var events, content []object
	output := []object{}
	if r.Text != "" {
		events = append(events, object{"type": "response.output_text.delta", "delta": r.Text})
		content = append(content, object{"type": "output_text", "text": r.Text})
	}
	if r.Outcome == ai.OutcomeRefused {
		content = append(content, object{"type": "refusal", "refusal": "Refused"})
	}
	if len(content) > 0 {
		output = append(output, object{"type": "message", "role": "assistant", "content": content})
	}
	for _, call := range r.Calls {
		output = append(output, object{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments})
	}
	kind, done := "response.completed", object{"status": "completed", "output": output}
	if r.Outcome == ai.OutcomeTruncated {
		kind, done["status"] = "response.incomplete", "incomplete"
		done["incomplete_details"] = object{"reason": "max_output_tokens"}
	}
	if r.Usage != nil {
		done["usage"] = object{"input_tokens": r.Usage.Input, "output_tokens": r.Usage.Output,
			"input_tokens_details": object{"cached_tokens": r.Usage.Cached}}
	}
	return append(events, object{"type": kind, "response": done})
}

func (r Reply) messages() []object {
	var events []object
	blocks := 0
	add := func(block, delta object) {
		events = append(events,
			object{"type": "content_block_start", "index": blocks, "content_block": block},
			object{"type": "content_block_delta", "index": blocks, "delta": delta},
			object{"type": "content_block_stop", "index": blocks})
		blocks++
	}
	if r.Text != "" {
		add(object{"type": "text", "text": ""}, object{"type": "text_delta", "text": r.Text})
	}
	for _, call := range r.Calls {
		add(object{"type": "tool_use", "id": call.ID, "name": call.Name, "input": object{}},
			object{"type": "input_json_delta", "partial_json": call.Arguments})
	}
	stop := "end_turn"
	switch {
	case r.Outcome == ai.OutcomeRefused:
		stop = "refusal"
	case r.Outcome == ai.OutcomeTruncated:
		stop = "max_tokens"
	case len(r.Calls) > 0:
		stop = "tool_use"
	}
	final := object{"type": "message_delta", "delta": object{"stop_reason": stop}}
	if r.Usage != nil {
		// Anthropic counts cached tokens apart from the rest of the input.
		final["usage"] = object{"input_tokens": r.Usage.Input - r.Usage.Cached, "output_tokens": r.Usage.Output,
			"cache_read_input_tokens": r.Usage.Cached}
	}
	return append(events, final, object{"type": "message_stop"})
}
