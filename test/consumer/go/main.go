// An application outside the Go module: one offline tool turn through the
// public packages, as a consumer would import them. bun run go builds and
// runs it from a separate module.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"aro.computer/ai"
	"aro.computer/ai/aitest"
	"aro.computer/ai/chatgpt"
	"aro.computer/ai/credentials"
	"aro.computer/ai/models"
	"aro.computer/ai/opencode"
	"aro.computer/ai/openrouter"
)

func main() {
	model := aitest.Script(aitest.Reply{
		Calls: []ai.Call{{Name: "port", Arguments: `{"service":"preview"}`}},
		Usage: &ai.Usage{Input: 12, Output: 5},
	})
	client, err := ai.Connect("custom/fixture", ai.Options{BaseURL: "https://example.invalid/v1", Key: "offline", HTTPClient: model.Client()})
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
		Tools:    []ai.Tool{tool},
		Choice:   ai.Named("port"),
	})
	if err != nil {
		log.Fatal(err)
	}
	calls, err := ai.Decode(reply.Calls, []ai.Tool{tool})
	if err != nil {
		log.Fatal(err)
	}
	// The other public packages must import from outside the module too.
	_, _ = chatgpt.UsagePage, credentials.ErrRejected
	_, _, _ = models.Source, opencode.Usage, openrouter.Begin
	fmt.Println(reply.Outcome, calls[0].Name, calls[0].Args.(lookup).Service, reply.Usage.Input)
}
