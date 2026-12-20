package aitest

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"aro.computer/ai"
	"aro.computer/ai/internal/fixture"
)

var hello = ai.Turn{Messages: []ai.Message{ai.User("hello")}}

func TestPortableScripts(t *testing.T) {
	var rows []struct {
		Name     string
		Step     Reply
		Expected struct {
			Outcome ai.Outcome
			Text    string
			Calls   []ai.Call
			Usage   *ai.Usage
			Status  int
			Code    string
		}
	}
	fixture.Load(t, "script", &rows)
	for _, protocol := range []ai.Protocol{ai.ProtocolResponses, ai.ProtocolChat, ai.ProtocolAnthropic} {
		for _, row := range rows {
			t.Run(string(protocol)+"/"+row.Name, func(t *testing.T) {
				client, err := ai.Connect("openai/test", ai.Options{Key: "test", Protocol: protocol, HTTPClient: Script(row.Step).Client()})
				if err != nil {
					t.Fatal(err)
				}
				got, err := client.Generate(t.Context(), hello)
				want := row.Expected
				if want.Status != 0 {
					var failure *ai.Error
					if !errors.As(err, &failure) || failure.Status != want.Status || failure.Code != want.Code {
						t.Fatal(err)
					}
					return
				}
				if err != nil || got.Outcome != want.Outcome || got.Text != want.Text || !reflect.DeepEqual(got.Usage, want.Usage) ||
					len(got.Calls) != len(want.Calls) || len(want.Calls) > 0 && !reflect.DeepEqual(got.Calls, want.Calls) {
					t.Fatalf("%+v %v", got, err)
				}
			})
		}
	}
}

func TestScriptPlaysInOrderRecordsRequestsAndEnds(t *testing.T) {
	model := Script(Reply{Status: 503}, Reply{Text: "4173"})
	client, err := ai.Connect("openai/test", ai.Options{Key: "secret", Retries: 1, HTTPClient: model.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := client.Generate(t.Context(), hello); err != nil || reply.Text != "4173" {
		t.Fatal(reply, err)
	}
	sent := model.Requests()
	if len(sent) != 2 || sent[1].Body["model"] != "test" || strings.Contains(fmt.Sprint(sent), "secret") {
		t.Fatal(sent)
	}
	var failure *ai.Error
	if _, err := client.Generate(t.Context(), hello); !errors.As(err, &failure) || failure.Code != "script_ended" {
		t.Fatal(err)
	}
}
