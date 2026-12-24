package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"aro.computer/ai/internal/fixture"
	"aro.computer/ai/internal/js"
)

func textDelta(text string) string {
	return `data: {"type":"response.output_text.delta","delta":` + strconv.Quote(text) + `}` + "\n\n"
}

func chatAnswer(content, finish string) *http.Response {
	chunk, _ := json.Marshal(js.Object{"choices": []js.Object{{"delta": js.Object{"content": content}, "finish_reason": finish}}})
	return fixture.Reply(200, "data: "+string(chunk)+"\n\n", nil)
}

func TestStreamYieldsTextThenTheValidatedTurn(t *testing.T) {
	client := connect(t, Options{}, func(*http.Request) (*http.Response, error) {
		item := `data: {"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":"Preview port 4173"}]}}` + "\n\n"
		return fixture.Reply(200, textDelta("Preview ")+textDelta("port 4173")+item+completed, nil), nil
	})
	var text strings.Builder
	var final *Reply
	for event, err := range client.Stream(t.Context(), hello) {
		if err != nil || final != nil {
			t.Fatal(event, err)
		}
		text.WriteString(event.Text)
		final = event.Reply
	}
	if text.String() != "Preview port 4173" || final == nil || final.Outcome != OutcomeText || final.Text != text.String() {
		t.Fatal(text.String(), final)
	}
}

func TestStreamDeliversTextBeforeAFailure(t *testing.T) {
	client := connect(t, Options{}, func(*http.Request) (*http.Response, error) {
		return fixture.Reply(200, textDelta("Hi"), nil), nil
	})
	var text strings.Builder
	var last error
	for event, err := range client.Stream(t.Context(), hello) {
		text.WriteString(event.Text)
		last = err
	}
	if text.String() != "Hi" || code(last) != "stream_interrupted" {
		t.Fatal(text.String(), last)
	}
}

func TestBreakingAStreamCancelsTheRequestAndWaitsForIt(t *testing.T) {
	cancelled := make(chan struct{})
	client := connect(t, Options{}, func(r *http.Request) (*http.Response, error) {
		go func() { <-r.Context().Done(); close(cancelled) }()
		return fixture.Stalled(r, textDelta("Hi")), nil
	})
	// Unsynchronized on purpose: a caller may read it as soon as the loop ends.
	reported := false
	turn := hello
	turn.OnStats = func(Stats) { reported = true }
	for range client.Stream(t.Context(), turn) {
		break
	}
	if !reported {
		t.Error("the request outlived the loop")
	}
	<-cancelled
}

func TestCancelledStreamHidesTheBufferedResult(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := connect(t, Options{}, func(*http.Request) (*http.Response, error) {
		return fixture.Reply(200, textDelta("Hi")+completed, nil), nil
	})
	for event, err := range client.Stream(ctx, hello) {
		cancel()
		if event.Reply != nil {
			t.Fatal("result after cancellation")
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestPortableAnswers(t *testing.T) {
	var cases []struct {
		Name, Text string
		Accepted   bool
	}
	fixture.Load(t, "answers", &cases)
	for _, f := range cases {
		t.Run(f.Name, func(t *testing.T) {
			client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return chatAnswer(f.Text, "stop"), nil })
			parsed := false
			_, _, err := client.Parse(t.Context(), hello, JSON[bool]{Schema: json.RawMessage(`{}`), Parse: func([]byte) (bool, error) {
				parsed = true
				return true, nil
			}})
			if (err == nil) != f.Accepted || parsed != f.Accepted {
				t.Fatal(parsed, err)
			}
		})
	}
}

func TestStructuredNeverDowngradesANativeSchema(t *testing.T) {
	var body map[string]any
	client := scripted(t, ProtocolAnthropic, func(r *http.Request) (*http.Response, error) {
		body = sent(t, r)
		return fixture.Reply(200, `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"{\"port\":4173}"}}`+"\n\n"+
			`data: {"type":"content_block_stop","index":0}`+"\n\n"+terminal["messages"], nil), nil
	})
	type preview struct{ Port int }
	schema := json.RawMessage(`{"type":"object","properties":{"port":{"type":"integer"}},"required":["port"],"additionalProperties":false}`)
	turn := hello
	turn.Tools, turn.Choice = []Tool{{Name: "lookup"}}, Required
	value, _, err := client.Parse(t.Context(), turn, JSON[preview]{Schema: schema})
	if err != nil || value.Port != 4173 || body["output_config"] == nil || body["tools"] != nil || body["tool_choice"] != nil {
		t.Fatal(value, body, err)
	}
	invalid := errors.New("invalid result")
	_, _, err = client.Parse(t.Context(), hello, JSON[preview]{Schema: schema, Prompt: true, Parse: func([]byte) (preview, error) { return preview{}, invalid }})
	system := fmt.Sprint(body["system"])
	if !errors.Is(err, invalid) || body["output_config"] != nil || !strings.Contains(system, `"port"`) {
		t.Fatal(body, err)
	}
	// The default decoder rejects a field the type doesn't declare.
	if _, _, err = client.Parse(t.Context(), hello, JSON[struct{ Host string }]{Schema: schema}); err == nil {
		t.Fatal("accepted an unknown field")
	}
}

func TestStructuredRejectsARefusal(t *testing.T) {
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		return fixture.Reply(200, `data: {"choices":[{"delta":{"refusal":"declined"},"finish_reason":"stop"}]}`+"\n\n", nil), nil
	})
	_, response, err := client.Parse(t.Context(), hello, JSON[any]{Schema: json.RawMessage(`{}`), Parse: func([]byte) (any, error) {
		t.Error("parsed a refusal")
		return nil, nil
	}})
	if err == nil || response.Outcome != OutcomeRefused {
		t.Fatal(response, err)
	}
}

func TestDecodeValidatesTheWholeBatch(t *testing.T) {
	type port struct{ Port int }
	lookup := JSONTool[port](Tool{Name: "lookup", Description: "Look up the port", Schema: json.RawMessage(`{"type":"object"}`)})
	stop := Tool{Name: "stop", Parse: func([]byte) (any, error) { return true, nil }}
	call := Call{ID: "one", Name: "lookup", Arguments: `{"port":4173}`}
	parsed, err := Decode([]Call{call}, []Tool{lookup, stop})
	if err != nil || len(parsed) != 1 || parsed[0].Args != (port{4173}) || parsed[0].ID != "one" {
		t.Fatal(parsed, err)
	}
	for _, arguments := range []string{`{"port":3,"nested":{"a":1,"\u0061":2}}`, `{"port":"text"}`, `{"port":1,"extra":2}`, `[]`, `7`} {
		if _, err := Decode([]Call{call, {ID: "two", Name: "lookup", Arguments: arguments}}, []Tool{lookup}); err == nil {
			t.Fatal("accepted", arguments)
		}
	}
	for name, attempt := range map[string]func() ([]ParsedCall, error){
		"repeated call ID": func() ([]ParsedCall, error) { return Decode([]Call{call, call}, []Tool{lookup}) },
		"unknown tool":     func() ([]ParsedCall, error) { return Decode([]Call{call}, []Tool{stop}) },
		"blank call ID": func() ([]ParsedCall, error) {
			return Decode([]Call{{ID: " ", Name: "lookup", Arguments: "{}"}}, []Tool{lookup})
		},
		"repeated tool name": func() ([]ParsedCall, error) { return Decode(nil, []Tool{lookup, lookup}) },
	} {
		if _, err := attempt(); err == nil {
			t.Fatal("accepted", name)
		}
	}
}

var number = regexp.MustCompile(`\d+`)

// local connects to an anonymous llama.cpp preset over Chat Completions.
func local(t *testing.T, transport func(body map[string]any, messages []any) *http.Response) *Client {
	t.Helper()
	client, err := Connect("llama.cpp/fixture", Options{HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		body := sent(t, r)
		return transport(body, body["messages"].([]any)), nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func content(message any) string {
	text, _ := message.(map[string]any)["content"].(string)
	return text
}

func portCall(revision, name string) *http.Response {
	return fixture.Reply(200, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"`+name+`","arguments":"{\"revision\":`+revision+`}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n", nil)
}

func TestProbeRequiresExplicitWork(t *testing.T) {
	client := local(t, func(map[string]any, []any) *http.Response {
		t.Error("request sent")
		return chatAnswer("unrequested", "stop")
	})
	if _, err := client.Probe(t.Context(), ProbeOptions{}); err == nil {
		t.Fatal("ran without a selection")
	}
	if _, err := client.Probe(t.Context(), ProbeOptions{Tools: true, Context: 16385}); err == nil {
		t.Fatal("accepted an oversized context")
	}
}

func TestProbesCheckContentTruncationAndDuplicateFields(t *testing.T) {
	client := local(t, func(body map[string]any, messages []any) *http.Response {
		text := content(messages[len(messages)-1])
		found := number.FindString(text)
		switch n, _ := strconv.Atoi(found); {
		case body["response_format"] != nil:
			return chatAnswer(`{"revision":1,"revision":`+found+`}`, "stop")
		case len(messages) == 2:
			return chatAnswer(strconv.Itoa(n+1), "stop")
		case strings.Contains(text, "padding"):
			return chatAnswer(found, "length")
		}
		return chatAnswer(found, "stop")
	})
	got, err := client.Probe(t.Context(), ProbeOptions{Streaming: true, Instructions: true, Structured: true, Context: 20})
	if err != nil || len(got) != 4 || got[ProbeStreaming].Status != "pass" || got[ProbeStreaming].UsageKnown || got[ProbeStreaming].FirstText == 0 ||
		got[ProbeInstructions].Reason != "text" || got[ProbeStructured].Reason != "json" || got[ProbeContext].Reason != "incomplete" {
		t.Fatal(got, err)
	}
}

func TestProbeRejectsTheDistractorAndAStaleRetry(t *testing.T) {
	step := 0
	client := local(t, func(_ map[string]any, messages []any) *http.Response {
		step++
		name := "read_port"
		if step == 1 {
			name = "read_size"
		}
		return portCall(number.FindString(content(messages[0])), name)
	})
	got, err := client.Probe(t.Context(), ProbeOptions{Tools: true, Recovery: true})
	if err != nil || got[ProbeTools].Reason != "call" || got[ProbeRecovery].Turns != 2 || got[ProbeRecovery].Reason != "call" {
		t.Fatal(got, err)
	}
}

func TestProbeReplaysTheToolOutputAndCorrectsArguments(t *testing.T) {
	client := local(t, func(_ map[string]any, messages []any) *http.Response {
		last := messages[len(messages)-1].(map[string]any)
		text := content(last)
		switch {
		case last["role"] == "user":
			return portCall(number.FindString(text), "read_port")
		case last["role"] != "tool" || last["tool_call_id"] != "a":
			return chatAnswer("missing replay", "stop")
		case strings.HasPrefix(text, "Error"):
			return portCall(number.FindString(text), "read_port")
		}
		return chatAnswer(number.FindString(text), "stop")
	})
	got, err := client.Probe(t.Context(), ProbeOptions{MultiTurn: true, Recovery: true})
	if err != nil || got[ProbeMultiTurn].Status != "pass" || got[ProbeRecovery].Status != "pass" || got[ProbeMultiTurn].Turns != 2 || got[ProbeRecovery].Turns != 2 {
		t.Fatal(got, err)
	}
}

func TestProbeKeepsRequestErrorsApartAndPrivate(t *testing.T) {
	client := local(t, func(map[string]any, []any) *http.Response { return fixture.Reply(503, "private response", nil) })
	got, err := client.Probe(t.Context(), ProbeOptions{Tools: true})
	if result := got[ProbeTools]; err != nil || result.Status != "error" || result.Reason != "request" || result.HTTPStatus != 503 || strings.Contains(fmt.Sprint(got), "private") {
		t.Fatal(got, err)
	}
}

func TestProbeStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	attempts := 0
	client := local(t, func(map[string]any, []any) *http.Response {
		attempts++
		cancel()
		return chatAnswer("ignored", "stop")
	})
	if _, err := client.Probe(ctx, ProbeOptions{Streaming: true, Tools: true}); !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatal(attempts, err)
	}
}

func TestNativeReplayHoldsTheItemsThatWereValidated(t *testing.T) {
	call := func(name string) string {
		return `{"type":"function_call","id":"fc_1","call_id":"c1","name":"` + name + `","arguments":"{}","status":"completed"}`
	}
	body := `data: {"type":"response.completed","response":{"status":"completed","output":[` + call("lookup") + `],"Output":[` + call("other") + `]}}` + "\n\n"
	client := scripted(t, ProtocolResponses, func(*http.Request) (*http.Response, error) { return fixture.Reply(200, body, nil), nil })
	got, err := client.Generate(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err != nil || len(got.Calls) != 1 || got.Calls[0].Name != "lookup" ||
		len(got.Message.Native.Items) != 1 || !strings.Contains(string(got.Message.Native.Items[0]), `"lookup"`) {
		t.Fatalf("%+v %v", got.Message, err)
	}
}

func TestChoiceRoundTripsAndAnEmptyNameIsNotAnOmittedChoice(t *testing.T) {
	for _, choice := range []Choice{{}, Auto, Required, None, Named("lookup"), Named("")} {
		data, err := json.Marshal(Turn{Choice: choice})
		var back Turn
		if err != nil || json.Unmarshal(data, &back) != nil || back.Choice != choice {
			t.Errorf("%+v became %s then %+v (%v)", choice, data, back.Choice, err)
		}
	}
	for _, bad := range []string{`""`, `"sometimes"`, `{"name":1}`, `{}`, `[]`, `1`} {
		if json.Unmarshal([]byte(bad), new(Choice)) == nil {
			t.Error("accepted", bad)
		}
	}
	tools := []Tool{{Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}}
	for _, choice := range []Choice{Named(""), {Name: "lookup"}} {
		if _, err := toolPolicy(Request{Turn: Turn{Tools: tools, Choice: choice}}); err == nil {
			t.Errorf("%+v was treated as no choice", choice)
		}
	}
}

func TestARepliedChoiceIsEnforced(t *testing.T) {
	prose := `data: {"choices":[{"delta":{"content":"No."},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	called := func(names ...string) string {
		var calls []string
		for i, name := range names {
			calls = append(calls, `{"index":`+string(rune('0'+i))+`,"id":"c`+string(rune('0'+i))+`","type":"function","function":{"name":"`+name+`","arguments":"{}"}}`)
		}
		return `data: {"choices":[{"delta":{"tool_calls":[` + strings.Join(calls, ",") + `]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"
	}
	tools := []Tool{{Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}, {Name: "finish", Schema: json.RawMessage(`{"type":"object"}`)}}
	for name, c := range map[string]struct {
		choice Choice
		body   string
	}{
		"prose when a call is required": {Required, prose},
		"a call when none is allowed":   {None, called("lookup")},
		"another tool than the named":   {Named("lookup"), called("finish")},
		"a batch beyond the named tool": {Named("lookup"), called("lookup", "finish")},
		"a tool that was never offered": {Auto, called("delete")},
	} {
		client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return fixture.Reply(200, c.body, nil), nil })
		got, err := client.Generate(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}, Tools: tools, Choice: c.choice})
		if code(err) != "invalid_turn" || len(got.Calls) != 0 {
			t.Errorf("%s: %+v %v", name, got.Message, err)
		}
	}
}

func TestChatCountsAnImpliedToolIndexAgainstTheLimit(t *testing.T) {
	var body strings.Builder
	body.WriteString(`data: {"choices":[{"delta":{"tool_calls":[{"index":4095,"id":"a","function":{"name":"lookup","arguments":"{}"}}]}}]}` + "\n\n")
	body.WriteString(`data: {"choices":[{"delta":{"tool_calls":[{"id":"b","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n")
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return fixture.Reply(200, body.String(), nil), nil })
	_, err := client.Generate(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	var failure *Error
	if !errors.As(err, &failure) || failure.Message != "invalid tool index" {
		t.Fatal(err)
	}
}

func TestGuardsForAMissingDecoderAndAMissingSchema(t *testing.T) {
	tool := Tool{Name: "lookup"}
	if _, err := Decode([]Call{{ID: "c1", Name: "lookup", Arguments: "{}"}}, []Tool{tool}); err == nil {
		t.Fatal("a tool without a decoder parsed a call")
	}
	requests := 0
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		requests++
		return fixture.Reply(200, "", nil), nil
	})
	for _, schema := range []string{"", "null", "[]", `"object"`} {
		for _, prompt := range []bool{false, true} {
			_, _, err := client.Parse(t.Context(), Turn{}, JSON[map[string]any]{Schema: json.RawMessage(schema), Prompt: prompt})
			if err == nil || requests != 0 {
				t.Fatal("sent an unconstrained request for schema", schema)
			}
		}
	}
}
