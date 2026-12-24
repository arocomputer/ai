// Package bench measures the Go client from outside its module, the way an
// application uses it.
package bench

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"

	"aro.computer/ai"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// BenchmarkDecode decodes one short tool turn per protocol, with no network.
// The TypeScript and Rust benchmarks beside this one decode the same bytes.
// Compare revisions with go test -bench Decode -count 10 and benchstat.
func BenchmarkDecode(b *testing.B) {
	data, err := os.ReadFile("../../fixtures/turns.json")
	if err != nil {
		b.Fatal(err)
	}
	var cases []struct {
		Protocol ai.Protocol
		Events   []json.RawMessage
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		b.Fatal(err)
	}
	turn := ai.Turn{
		Messages:  []ai.Message{ai.User("Say hello, then look up item 7.")},
		MaxTokens: 128,
		Tools: []ai.Tool{{
			Name:        "lookup",
			Description: "Look up one item",
			Schema:      json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer"}},"required":["id"]}`),
		}},
	}
	for _, c := range cases {
		var body bytes.Buffer
		for _, event := range c.Events {
			body.WriteString("data: ")
			if err := json.Compact(&body, event); err != nil {
				b.Fatal(err)
			}
			body.WriteString("\n\n")
		}
		b.Run(string(c.Protocol), func(b *testing.B) {
			client, err := ai.Connect("custom/fixture", ai.Options{
				Key:      "fixture",
				BaseURL:  "https://example.invalid/v1",
				Protocol: c.Protocol,
				HTTPClient: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body.Bytes()))}, nil
				})},
			})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if reply, err := client.Generate(b.Context(), turn); err != nil || len(reply.Calls) != 1 {
					b.Fatal(reply.Outcome, err)
				}
			}
		})
	}
}
