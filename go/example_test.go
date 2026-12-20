package ai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"aro.computer/ai"
)

// offline answers each request with the next scripted event stream, so the
// examples run without a provider. A real program leaves HTTPClient unset.
type offline []string

func (o *offline) RoundTrip(*http.Request) (*http.Response, error) {
	events := (*o)[0]
	*o = (*o)[1:]
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(events))}, nil
}

func connect(streams ...string) *ai.Client {
	script := offline(streams)
	client, err := ai.Connect("openai/example", ai.Options{Key: "example",
		HTTPClient: &http.Client{Transport: &script},
	})
	if err != nil {
		panic(err)
	}
	return client
}

// Validate a proposed call, run it yourself, then send the result back with
// the same call ID.
func ExampleClient_Generate() {
	client := connect(
		`data: {"type":"response.completed","response":{"output":[{"type":"function_call","call_id":"call_1","name":"preview_port","arguments":"{\"service\":\"web\"}"}]}}`+"\n\n",
		`data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"Preview port 4173"}]}]}}`+"\n\n",
	)
	type lookup struct{ Service string }
	port := ai.JSONTool[lookup](ai.Tool{
		Name: "preview_port", Description: "Find a service's preview port.",
		Schema: json.RawMessage(`{"type":"object","properties":{"service":{"type":"string"}},"required":["service"]}`),
	})
	turn := ai.Turn{
		Messages: []ai.Message{{Role: "user", Text: "Which port serves the web preview?"}},
		Tools:    []ai.Tool{port.Tool},
	}
	ctx := context.Background()
	reply, err := client.Generate(ctx, turn)
	if err != nil {
		panic(err)
	}
	calls, err := ai.Decode(reply.Calls, []ai.TypedTool{port})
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
	client := connect(
		`data: {"type":"response.output_text.delta","delta":"Ready"}` + "\n\n" +
			`data: {"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":"Ready"}]}}` + "\n\n" +
			`data: {"type":"response.completed","response":{"usage":{"input_tokens":9,"output_tokens":1}}}` + "\n\n",
	)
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
	client := connect(
		`data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"port\":4173}"}]}]}}` + "\n\n",
	)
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
