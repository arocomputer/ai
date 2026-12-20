package ai_test

import (
	"context"
	"encoding/json"
	"fmt"

	"aro.computer/ai"
	"aro.computer/ai/aitest"
)

// connect returns a client with scripted replies, so the examples run without
// a provider. A real program leaves HTTPClient unset.
func connect(replies ...aitest.Reply) *ai.Client {
	client, err := ai.Connect("openai/example", ai.Options{Key: "example", HTTPClient: aitest.Script(replies...).Client()})
	if err != nil {
		panic(err)
	}
	return client
}

// Validate a proposed call, run it yourself, then send the result back with
// the same call ID.
func ExampleClient_Generate() {
	client := connect(
		aitest.Reply{Calls: []ai.Call{{Name: "preview_port", Arguments: `{"service":"web"}`}}},
		aitest.Reply{Text: "Preview port 4173"},
	)
	type lookup struct{ Service string }
	port := ai.JSONTool[lookup](ai.Tool{
		Name: "preview_port", Description: "Find a service's preview port.",
		Schema: json.RawMessage(`{"type":"object","properties":{"service":{"type":"string"}},"required":["service"]}`),
	})
	turn := ai.Turn{
		Messages: []ai.Message{{Role: "user", Text: "Which port serves the web preview?"}},
		Tools:    []ai.Tool{port},
	}
	ctx := context.Background()
	reply, err := client.Generate(ctx, turn)
	if err != nil {
		panic(err)
	}
	calls, err := ai.Decode(reply.Calls, []ai.Tool{port})
	if err != nil {
		panic(err)
	}
	turn.Messages = append(turn.Messages, reply.Message)
	for _, call := range calls {
		output := "unknown service"
		if call.Args.(lookup).Service == "web" {
			output = "4173"
		}
		turn.Messages = append(turn.Messages, ai.Answer(call.Call, output))
	}
	if reply, err = client.Generate(ctx, turn); err != nil {
		panic(err)
	}
	fmt.Println(reply.Outcome, reply.Text)
	// Output: text Preview port 4173
}

// Print text as it arrives. The final event carries the validated turn.
func ExampleClient_Stream() {
	client := connect(aitest.Reply{Text: "Ready", Usage: &ai.Usage{Input: 9, Output: 1}})
	turn := ai.Turn{Messages: []ai.Message{{Role: "user", Text: "Are you ready?"}}}
	for event, err := range client.Stream(context.Background(), turn) {
		if err != nil {
			panic(err)
		}
		fmt.Print(event.Text)
		if event.Reply != nil {
			fmt.Println("\nOutput tokens", event.Reply.Usage.Output)
		}
	}
	// Output:
	// Ready
	// Output tokens 1
}

// Ask for a JSON answer and check its range locally.
func ExampleClient_Parse() {
	client := connect(aitest.Reply{Text: `{"port":4173}`})
	type preview struct{ Port int }
	turn := ai.Turn{Messages: []ai.Message{{Role: "user", Text: "Which port serves the preview?"}}}
	value, _, err := client.Parse(context.Background(), turn, ai.JSON[preview]{
		Schema: json.RawMessage(`{"type":"object","properties":{"port":{"type":"integer"}},"required":["port"],"additionalProperties":false}`),
		Parse: func(answer []byte) (preview, error) {
			var p preview
			if err := json.Unmarshal(answer, &p); err != nil {
				return p, err
			}
			if p.Port < 1024 || p.Port > 65535 {
				return p, fmt.Errorf("port %d is out of range", p.Port)
			}
			return p, nil
		},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(value.Port)
	// Output: 4173
}
