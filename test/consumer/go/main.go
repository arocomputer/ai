// An application outside the Go module: one offline tool turn through the
// public packages, as a consumer would import them. bun run go builds and
// runs it from a separate module.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"aro.computer/ai"
	"aro.computer/ai/chatgpt"
	"aro.computer/ai/credentials"
	"aro.computer/ai/models"
	"aro.computer/ai/opencode"
	"aro.computer/ai/openrouter"
)

// scripted answers every request with one synthetic Chat Completions stream.
type scripted string

func (s scripted) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(s)))}, nil
}

const stream = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"port","arguments":"{\"service\":\"preview\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":5}}

data: [DONE]

`

func main() {
	client, err := ai.Connect("custom/fixture", ai.Options{URL: "https://example.invalid/v1", Key: "offline",
		HTTPClient: &http.Client{Transport: scripted(stream)},
	})
	if err != nil {
		log.Fatal(err)
	}
	type lookup struct {
		Service string `json:"service"`
	}
	tool := ai.JSONTool[lookup](ai.Tool{
		Name: "port", Description: "Find a service's port",
		Schema: json.RawMessage(`{"type":"object","properties":{"service":{"type":"string"}},"required":["service"]}`),
	})
	reply, err := client.Generate(context.Background(), ai.Turn{
		Messages: []ai.Message{{Role: "user", Text: "Which port is the preview on?"}},
		Tools:    []ai.Tool{tool.Tool},
		Choice:   ai.Named("port"),
	})
	if err != nil {
		log.Fatal(err)
	}
	calls, err := ai.Decode(reply.Calls, []ai.TypedTool{tool})
	if err != nil {
		log.Fatal(err)
	}
	// The other public packages must import from outside the module too.
	_, _ = chatgpt.UsagePage, credentials.ErrRejected
	_, _, _ = models.Source, opencode.Usage, openrouter.Begin
	fmt.Println(reply.Outcome, calls[0].Name, calls[0].Args.(lookup).Service, reply.Usage.Input)
}
