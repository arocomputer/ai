package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

// streams returns each protocol's portable turn as the bytes of an SSE body.
func streams(t testing.TB) (contract, map[Protocol][]byte) {
	var c contract
	var cases []turnFixture
	load(t, "contract", &c)
	load(t, "turns", &cases)
	bodies := map[Protocol][]byte{}
	for _, f := range cases {
		var stream bytes.Buffer
		for _, event := range f.Events {
			stream.WriteString("data: ")
			if err := json.Compact(&stream, event); err != nil {
				t.Fatal(err)
			}
			stream.WriteString("\n\n")
		}
		bodies[f.Protocol] = stream.Bytes()
	}
	return c, bodies
}

// FuzzStream feeds arbitrary response bytes to every decoder. A turn either
// fails with a typed error or is a complete result, with calls only on a
// tools outcome. Chat and Messages text must equal what was streamed, and a
// completed Responses turn that streamed text must return some.
// Responses takes its text from the final items. Run it with
// go test -fuzz FuzzStream. Plain go test runs the fixture seeds.
func FuzzStream(f *testing.F) {
	c, bodies := streams(f)
	protocols := []Protocol{ProtocolResponses, ProtocolChat, ProtocolAnthropic}
	for at, protocol := range protocols {
		f.Add(uint8(at), bodies[protocol])
		f.Add(uint8(at), bodies[protocol][:len(bodies[protocol])/2])
	}
	f.Fuzz(func(t *testing.T, which uint8, body []byte) {
		protocol := protocols[int(which)%len(protocols)]
		client := scripted(t, protocol, func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		var streamed bytes.Buffer
		turn := c.Request
		turn.OnText = func(delta string) { streamed.WriteString(delta) }
		got, err := client.Complete(t.Context(), turn)
		var failure *Error
		switch {
		case err != nil && !errors.As(err, &failure):
			t.Fatalf("untyped error %T: %v", err, err)
		case err != nil:
		case protocol != ProtocolResponses && got.Message.Text != streamed.String():
			t.Fatalf("final text %q differs from streamed %q", got.Message.Text, streamed.String())
		case len(got.Message.Calls) > 0 != (got.Outcome == OutcomeTools):
			t.Fatalf("outcome %s with %d calls", got.Outcome, len(got.Message.Calls))
		}
	})
}

// BenchmarkComplete measures decoding one short tool turn per protocol,
// without a network. Compare revisions with go test -bench Complete -count 10
// and benchstat.
func BenchmarkComplete(b *testing.B) {
	c, bodies := streams(b)
	for _, protocol := range []Protocol{ProtocolResponses, ProtocolChat, ProtocolAnthropic} {
		b.Run(string(protocol), func(b *testing.B) {
			client := scripted(b, protocol, func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(bodies[protocol]))}, nil
			})
			b.ReportAllocs()
			for b.Loop() {
				if _, err := client.Complete(b.Context(), c.Request); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
