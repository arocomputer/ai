package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestLoopbackHostsMustBeSpelledAsTheProxyBypassExpects(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "127.8.9.10", "[::1]"} {
		if _, err := trustedURL("http://"+host+":8080/v1", false); err != nil {
			t.Error(host, err)
		}
	}
	for _, host := range []string{"LOCALHOST", "127.000.000.001", "127.1", "localhost.example.invalid", "128.0.0.1"} {
		if _, err := trustedURL("http://"+host+":8080/v1", false); err == nil {
			t.Error("a key could reach", host, "over plain HTTP")
		}
	}
}

func TestNativeReplayHoldsTheItemsThatWereValidated(t *testing.T) {
	call := func(name string) string {
		return `{"type":"function_call","id":"fc_1","call_id":"c1","name":"` + name + `","arguments":"{}","status":"completed"}`
	}
	body := `data: {"type":"response.completed","response":{"status":"completed","output":[` + call("lookup") + `],"Output":[` + call("other") + `]}}` + "\n\n"
	client := scripted(t, ProtocolResponses, func(*http.Request) (*http.Response, error) { return reply(200, body, nil), nil })
	got, err := client.Complete(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err != nil || len(got.Message.Calls) != 1 || got.Message.Calls[0].Name != "lookup" ||
		len(got.Message.Native.Items) != 1 || !strings.Contains(string(got.Message.Native.Items[0]), `"lookup"`) {
		t.Fatalf("%+v %v", got.Message, err)
	}
}

func TestToolChoiceRoundTripsAndAnEmptyNameIsNotAnOmittedChoice(t *testing.T) {
	for _, choice := range []ToolChoice{{}, Auto, Required, None, Named("lookup"), Named("")} {
		data, err := json.Marshal(Turn{ToolChoice: choice})
		var back Turn
		if err != nil || json.Unmarshal(data, &back) != nil || back.ToolChoice != choice {
			t.Errorf("%+v became %s then %+v (%v)", choice, data, back.ToolChoice, err)
		}
	}
	for _, bad := range []string{`""`, `"sometimes"`, `{"name":1}`, `{}`, `[]`, `1`} {
		if json.Unmarshal([]byte(bad), new(ToolChoice)) == nil {
			t.Error("accepted", bad)
		}
	}
	tools := []Tool{{Name: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}}
	for _, choice := range []ToolChoice{Named(""), {Name: "lookup"}} {
		if _, err := toolPolicy(Request{Turn: Turn{Tools: tools, ToolChoice: choice}}); err == nil {
			t.Errorf("%+v was treated as no choice", choice)
		}
	}
}

func TestARepliedToolChoiceIsEnforced(t *testing.T) {
	prose := `data: {"choices":[{"delta":{"content":"No."},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	called := func(names ...string) string {
		var calls []string
		for i, name := range names {
			calls = append(calls, `{"index":`+string(rune('0'+i))+`,"id":"c`+string(rune('0'+i))+`","type":"function","function":{"name":"`+name+`","arguments":"{}"}}`)
		}
		return `data: {"choices":[{"delta":{"tool_calls":[` + strings.Join(calls, ",") + `]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"
	}
	tools := []Tool{{Name: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}, {Name: "finish", Parameters: json.RawMessage(`{"type":"object"}`)}}
	for name, c := range map[string]struct {
		choice ToolChoice
		body   string
	}{
		"prose when a call is required": {Required, prose},
		"a call when none is allowed":   {None, called("lookup")},
		"another tool than the named":   {Named("lookup"), called("finish")},
		"a batch beyond the named tool": {Named("lookup"), called("lookup", "finish")},
		"a tool that was never offered": {Auto, called("delete")},
	} {
		client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return reply(200, c.body, nil), nil })
		got, err := client.Complete(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}, Tools: tools, ToolChoice: c.choice})
		if code(err) != "invalid_turn" || len(got.Message.Calls) != 0 {
			t.Errorf("%s: %+v %v", name, got.Message, err)
		}
	}
}

func TestAFarRetryAfterCannotOutlastTheRetryBudget(t *testing.T) {
	requests := 0
	provider, err := WithRetries(providerFunc(func(context.Context, Request) (Response, error) {
		requests++
		wait := time.Duration(1<<63 - 1)
		return Response{}, &Error{Message: "busy", Status: 429, RetryAfter: &wait}
	}), RetryPolicy{MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err = provider.Complete(ctx, Request{}); code(err) != "" || requests != 1 || ctx.Err() != nil {
		t.Fatal("waited on a delay beyond the budget", requests, err)
	}
}

type providerFunc func(context.Context, Request) (Response, error)

func (f providerFunc) Complete(ctx context.Context, req Request) (Response, error) {
	return f(ctx, req)
}

func TestChatCountsAnImpliedToolIndexAgainstTheLimit(t *testing.T) {
	var body strings.Builder
	body.WriteString(`data: {"choices":[{"delta":{"tool_calls":[{"index":4095,"id":"a","function":{"name":"lookup","arguments":"{}"}}]}}]}` + "\n\n")
	body.WriteString(`data: {"choices":[{"delta":{"tool_calls":[{"id":"b","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n")
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return reply(200, body.String(), nil), nil })
	_, err := client.Complete(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	var failure *Error
	if !errors.As(err, &failure) || failure.Message != "invalid tool index" {
		t.Fatal(err)
	}
}

func TestALongEventReadByteByByteIsCheckedOnce(t *testing.T) {
	text := strings.Repeat("é", 400_000)
	body := `data: {"choices":[{"delta":{"content":"` + text + `"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(iotest.OneByteReader(strings.NewReader(body)))}, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	got, err := client.Complete(ctx, Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err != nil || got.Message.Text != text {
		t.Fatal(len(got.Message.Text), err)
	}
	cut := bytes.Replace([]byte(body), []byte("é"), []byte{0xc3, 0x28}, 1)
	client = scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(iotest.OneByteReader(bytes.NewReader(cut)))}, nil
	})
	if _, err = client.Complete(ctx, Turn{Messages: []Message{{Role: "user", Text: "hi"}}}); err == nil {
		t.Fatal("accepted malformed UTF-8")
	}
}

func TestAByteOrderMarkDoesNotHideAnErrorCodeOrAModelList(t *testing.T) {
	failure := decodeError(429, []byte("\uFEFF"+`{"error":{"code":"insufficient_quota","message":"Quota exhausted"}}`), nil)
	if failure.Code != "insufficient_quota" || transient(failure) {
		t.Fatalf("%+v", failure)
	}
	list, err := Discover(t.Context(), Endpoint{BaseURL: "https://example.invalid/v1", HTTPClient: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return reply(200, "\uFEFF"+`{"data":[{"id":"a"}]}`, nil), nil
	})}})
	if err != nil || len(list.Models) != 1 {
		t.Fatal(list, err)
	}
}

func TestATransportErrorIsNotCopiedIntoTheMessage(t *testing.T) {
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) { return nil, errors.New("proxy said sk-private") })
	_, err := client.Complete(t.Context(), Turn{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
}

func TestGuardsForAMissingDecoderAndAMissingSchema(t *testing.T) {
	tool := TypedTool{Tool: Tool{Name: "lookup"}}
	if _, err := ParseCalls([]Call{{ID: "c1", Name: "lookup", Arguments: "{}"}}, []TypedTool{tool}); err == nil {
		t.Fatal("a tool without a decoder parsed a call")
	}
	requests := 0
	client := scripted(t, ProtocolChat, func(*http.Request) (*http.Response, error) {
		requests++
		return reply(200, "", nil), nil
	})
	for _, schema := range []string{"", "null", "[]", `"object"`} {
		for _, prompt := range []bool{false, true} {
			_, _, err := Structured(t.Context(), client, Turn{}, Answer[map[string]any]{Schema: json.RawMessage(schema), Prompt: prompt})
			if err == nil || requests != 0 {
				t.Fatal("sent an unconstrained request for schema", schema)
			}
		}
	}
}

func TestOpenCodeGoAcceptsAnyWholeNumberSpelling(t *testing.T) {
	meter := `{"status":"ok","percent":5e0,"resetsAt":"2027-02-01T12:00:00Z"}`
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return reply(200, `{"usage":{"rolling":`+meter+`,"weekly":`+meter+`,"monthly":`+meter+`}}`, nil), nil
	})}
	if usage, err := OpenCodeGoUsage(t.Context(), GoAccount{APIKey: "test", HTTPClient: client}); err != nil || usage.Weekly.Percent != 5 {
		t.Fatal(usage, err)
	}
}

func TestOpenRouterKeepsAnEscapedCallbackPath(t *testing.T) {
	signIn, err := BeginOpenRouter(OpenRouterOptions{CallbackURL: "https://example.invalid/auth%20done"})
	if err != nil || !strings.Contains(signIn.URL, "callback_url=https%3A%2F%2Fexample.invalid%2Fauth%2520done&") {
		t.Fatal(signIn, err)
	}
}
