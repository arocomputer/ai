package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
)

type fixture struct {
	Name, Protocol, Expected, Path, Limit string
	Chunks                                []string
	Events, Prefix, Suffix                []json.RawMessage
	UsageKnown                            *bool
}

func load(t *testing.T, name string, dst any) {
	t.Helper()
	data, err := os.ReadFile("../test/fixtures/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, dst); err != nil {
		t.Fatal(err)
	}
}

func cases(t *testing.T, name string) []fixture {
	var fixtures []fixture
	load(t, name, &fixtures)
	var selected []fixture
	for _, f := range fixtures {
		if f.Protocol == "responses" {
			selected = append(selected, f)
		}
	}
	if len(selected) == 0 {
		t.Fatal("missing Responses cases", name)
	}
	return selected
}

func events(items []json.RawMessage) string {
	var s strings.Builder
	for _, item := range items {
		fmt.Fprintf(&s, "data: %s\r\n\r\n", item)
	}
	return s.String()
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func scripted(t *testing.T, wire string, check func(*http.Request, object)) Client {
	t.Helper()
	return Client{BaseURL: "https://example.invalid/v1", Model: "fixture", HTTPClient: &http.Client{
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			var body object
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if check != nil {
				check(r, body)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(iotest.OneByteReader(strings.NewReader(wire)))}, nil
		}),
	}}
}

func TestPortableTurnAndReplay(t *testing.T) {
	var contract struct {
		Request  Turn
		Expected struct {
			Text  string
			Calls []Call
			Usage Usage
		}
	}
	load(t, "contract", &contract)
	f := cases(t, "turns")[0]
	replay := cases(t, "replay")[0]
	turn := contract.Request
	var text strings.Builder
	turn.OnText = func(delta string) { text.WriteString(delta) }
	client := scripted(t, events(append(replay.Prefix, f.Events...)), func(r *http.Request, b object) {
		if r.URL.Path != f.Path || b[f.Limit] != float64(turn.MaxOutput) || b["store"] != false || b["stream"] != true {
			t.Fatal(b)
		}
	})
	result, err := client.Complete(t.Context(), turn)
	want := contract.Expected
	if err != nil || result.Outcome != "tools" || text.String() != want.Text || result.Message.Text != want.Text || !reflect.DeepEqual(result.Message.Calls, want.Calls) || !reflect.DeepEqual(result.Usage, &want.Usage) {
		t.Fatal(result, err)
	}
	turn.Messages = append(turn.Messages, result.Message, Message{Role: "tool", ID: "a", Output: "ok"})
	client = scripted(t, "data: {\"type\":\"response.completed\",\"response\":{}}\n\n", func(_ *http.Request, b object) {
		data, err := json.Marshal(replay.Suffix)
		var suffix []any
		if err != nil || json.Unmarshal(data, &suffix) != nil || !reflect.DeepEqual(b["input"].([]any)[1:], suffix) {
			t.Fatal(b)
		}
	})
	if _, err = client.Complete(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	client = scripted(t, events(f.Events[:len(f.Events)-1]), nil)
	if got, err := client.Complete(t.Context(), contract.Request); err == nil || len(got.Message.Calls) > 0 {
		t.Fatal("premature call", got)
	}
}

func TestPortableBoundaries(t *testing.T) {
	for _, f := range cases(t, "boundaries") {
		t.Run(f.Name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var turn Turn
			if f.Expected == "cancelled" {
				turn.OnText = func(string) { cancel() }
			}
			client := scripted(t, strings.Join(f.Chunks, "")+events(f.Events), nil)
			result, err := client.Complete(ctx, turn)
			if f.Expected != "tools" && (len(result.Message.Calls) != 0 || len(result.Message.Native) > 0 && result.Outcome != "text") {
				t.Fatal("unsafe replay", result)
			}
			switch f.Expected {
			case "error":
				if err == nil {
					t.Fatal("expected failure", result)
				}
			case "cancelled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal("expected cancellation", err)
				}
			default:
				if err != nil || result.Outcome != f.Expected {
					t.Fatal(result, err)
				}
			}
			if f.UsageKnown != nil && *f.UsageKnown != (result.Usage != nil) {
				t.Fatal("usage availability", result.Usage)
			}
		})
	}
}

func TestNamedTool(t *testing.T) {
	f := cases(t, "turns")[0]
	var turn Turn
	for _, name := range []string{"other", "lookup"} {
		turn.Tools = append(turn.Tools, Tool{Name: name, Parameters: json.RawMessage(`{"type":"object"}`)})
	}
	turn.ToolName = "lookup"
	client := scripted(t, events(f.Events), func(_ *http.Request, b object) {
		tools := b["tools"].([]any)
		if b["tool_choice"] != "required" || b["parallel_tool_calls"] != false || len(tools) != 1 || tools[0].(object)["name"] != "lookup" {
			t.Fatal(b)
		}
	})
	client.LlamaCPP = true
	if _, err := client.Complete(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	client = scripted(t, events(f.Events), nil)
	turn.ToolName = "other"
	if got, err := client.Complete(t.Context(), turn); err == nil || len(got.Message.Calls) > 0 {
		t.Fatal(got, err)
	}
}

func TestRedirectAndLimits(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.Redirect(w, r, "/elsewhere", 307) }))
	defer server.Close()
	client := Client{BaseURL: server.URL, APIKey: "fixture", Model: "demo"}
	_, err := client.Complete(t.Context(), Turn{})
	var status *HTTPError
	if !errors.As(err, &status) || status.Status != 307 || hits.Load() != 1 {
		t.Fatal(hits.Load(), err)
	}
	client.BaseURL = "http://example.invalid/v1"
	client.HTTPClient = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("sent credential"); return nil, nil })}
	if _, err = client.Complete(t.Context(), Turn{}); err == nil {
		t.Fatal("accepted remote HTTP")
	}
	if _, err = decode(t.Context(), bytes.NewReader(bytes.Repeat([]byte("x"), maxEvent+10)), nil); err == nil {
		t.Fatal("accepted oversized event")
	}
}
