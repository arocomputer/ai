package ai

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

// The portable fixtures in ../fixtures hold this client to the same behavior
// as the TypeScript one. See ../fixtures/README.md for the rules.

func load(t *testing.T, name string, dst any) {
	t.Helper()
	data, err := os.ReadFile("../fixtures/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, dst); err != nil {
		t.Fatal(name, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// reply builds a response whose body arrives one byte at a time.
func reply(status int, body string, headers map[string]string) *http.Response {
	res := &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(iotest.OneByteReader(strings.NewReader(body)))}
	for name, value := range headers {
		res.Header.Set(name, value)
	}
	return res
}

func wire(events ...json.RawMessage) string {
	var s strings.Builder
	for _, event := range events {
		fmt.Fprintf(&s, "data: %s\r\n\r\n", event)
	}
	return s.String()
}

// scripted connects to a custom endpoint whose transport is the given function.
func scripted(t *testing.T, protocol Protocol, transport roundTrip) *Client {
	t.Helper()
	client, err := Connect(Connection{
		Provider: "custom", BaseURL: "https://example.invalid/v1", Model: "fixture", Protocol: protocol,
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func sent(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

type contract struct {
	Request  Turn
	Expected struct {
		Text  string
		Calls []Call
		Usage Usage
	}
}

type turnFixture struct {
	Protocol    Protocol
	Path, Limit string
	Events      []json.RawMessage
}

func TestPortableTurns(t *testing.T) {
	var c contract
	var cases []turnFixture
	load(t, "contract", &c)
	load(t, "turns", &cases)
	for _, f := range cases {
		t.Run(string(f.Protocol), func(t *testing.T) {
			frames := f.Events
			client := scripted(t, f.Protocol, func(r *http.Request) (*http.Response, error) {
				if body := sent(t, r); r.URL.Path != f.Path || body[f.Limit] != float64(c.Request.MaxOutput) {
					t.Error(r.URL.Path, body)
				}
				return reply(200, wire(frames...), nil), nil
			})
			turn := c.Request
			var deltas strings.Builder
			turn.OnText = func(delta string) { deltas.WriteString(delta) }
			got, err := client.Complete(t.Context(), turn)
			if err != nil || got.Incomplete != "" || deltas.String() != c.Expected.Text || got.Message.Text != c.Expected.Text ||
				!reflect.DeepEqual(got.Message.Calls, c.Expected.Calls) || got.Usage != c.Expected.Usage {
				t.Fatal(got, err)
			}
			frames = f.Events[:len(f.Events)-1]
			var failure *Error
			if got, err = client.Complete(t.Context(), c.Request); !errors.As(err, &failure) || failure.Code != "stream_interrupted" || len(got.Message.Calls) > 0 {
				t.Fatal("premature call", got, err)
			}
		})
	}
}

func TestPortableBoundaries(t *testing.T) {
	var c contract
	var cases []struct {
		Name       string
		Protocol   Protocol
		Events     []json.RawMessage
		Chunks     []string
		Expected   string
		NoReplay   bool
		UsageKnown *bool
		Usage      *Usage
	}
	load(t, "contract", &c)
	load(t, "boundaries", &cases)
	for _, f := range cases {
		t.Run(string(f.Protocol)+"/"+f.Name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			turn := c.Request
			if f.Expected == "cancelled" {
				turn.OnText = func(string) { cancel() }
			}
			client := scripted(t, f.Protocol, func(*http.Request) (*http.Response, error) {
				return reply(200, strings.Join(f.Chunks, "")+wire(f.Events...), nil), nil
			})
			got, err := client.Complete(ctx, turn)
			var failure *Error
			switch f.Expected {
			case "cancelled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal("expected cancellation", got, err)
				}
				return
			case "error":
				if !errors.As(err, &failure) {
					t.Fatal("expected a provider error", got, err)
				}
				return
			}
			calls := 0
			if f.Expected == "tools" {
				calls = 1
			}
			incomplete := f.Expected == "refused" || f.Expected == "paused" || f.Expected == "truncated"
			if err != nil || string(got.Outcome) != f.Expected || len(got.Message.Calls) != calls || incomplete != (got.Incomplete != "") {
				t.Fatal(got, err)
			}
			if f.NoReplay && got.Message.Native != nil {
				t.Fatal("unsafe replay", got.Message.Native)
			}
			if f.UsageKnown != nil && *f.UsageKnown != got.UsageKnown {
				t.Fatal("usage availability", got.Usage)
			}
			if f.Usage != nil && *f.Usage != got.Usage {
				t.Fatal("usage", got.Usage)
			}
		})
	}
}

func TestPortableReplay(t *testing.T) {
	var c contract
	var turns []turnFixture
	var cases []struct {
		Protocol       Protocol
		Prefix, Suffix []json.RawMessage
		Field          string
	}
	load(t, "contract", &c)
	load(t, "turns", &turns)
	load(t, "replay", &cases)
	for _, f := range cases {
		t.Run(string(f.Protocol), func(t *testing.T) {
			var frames []json.RawMessage
			for _, turn := range turns {
				if turn.Protocol == f.Protocol {
					frames = turn.Events
				}
			}
			if f.Protocol == ProtocolAnthropic {
				// The prefix goes after message_start, ahead of renumbered blocks.
				shifted := []json.RawMessage{frames[0]}
				shifted = append(shifted, f.Prefix...)
				for _, raw := range frames[1:] {
					var event map[string]any
					if err := json.Unmarshal(raw, &event); err != nil {
						t.Fatal(err)
					}
					if index, ok := event["index"].(float64); ok {
						event["index"] = index + 1
					}
					raw, _ = json.Marshal(event)
					shifted = append(shifted, raw)
				}
				frames = shifted
			} else {
				frames = append(append([]json.RawMessage{}, f.Prefix...), frames...)
			}
			var body map[string]any
			client := scripted(t, f.Protocol, func(r *http.Request) (*http.Response, error) {
				body = sent(t, r)
				return reply(200, wire(frames...), nil), nil
			})
			first, err := client.Complete(t.Context(), c.Request)
			if err != nil {
				t.Fatal(err)
			}
			turn := c.Request
			turn.Messages = append(append([]Message{}, turn.Messages...), first.Message, Message{Role: "tool", ID: "a", Name: "lookup", Output: "ok"})
			if _, err = client.Complete(t.Context(), turn); err != nil {
				t.Fatal(err)
			}
			var want []any
			data, _ := json.Marshal(f.Suffix)
			if err := json.Unmarshal(data, &want); err != nil {
				t.Fatal(err)
			}
			if got := body[f.Field].([]any)[1:]; !reflect.DeepEqual(got, want) {
				t.Fatalf("replayed %v\nwant %v", got, want)
			}
		})
	}
}

var terminal = map[string]string{
	"responses":   `data: {"type":"response.completed","response":{"status":"completed"}}` + "\n\n",
	"completions": `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\n",
	"messages":    `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\n" + `data: {"type":"message_stop"}` + "\n\n",
}

func TestPortableRequests(t *testing.T) {
	var cases []struct {
		Name       string
		Connection json.RawMessage
		Turn       json.RawMessage
		Rejected   bool
		URL        string
		Headers    map[string]string
		Body       any
	}
	load(t, "requests", &cases)
	// Go's zero MaxOutput means "unset", so an explicit zero can't be expressed.
	inexpressible := map[string]bool{"output budget of zero": true}
	for _, f := range cases {
		t.Run(f.Name, func(t *testing.T) {
			if inexpressible[f.Name] {
				t.Skip("not expressible in Go")
			}
			requests := 0
			var settings Connection
			var turn Turn
			err := json.Unmarshal(f.Connection, &settings)
			if err == nil {
				err = json.Unmarshal(f.Turn, &turn)
			}
			var client *Client
			if err == nil {
				settings.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					requests++
					headers := map[string]string{}
					for name, values := range r.Header {
						headers[strings.ToLower(name)] = strings.Join(values, ", ")
					}
					if body := any(sent(t, r)); r.URL.String() != f.URL || !reflect.DeepEqual(headers, f.Headers) || !reflect.DeepEqual(body, f.Body) {
						got, _ := json.Marshal(body)
						want, _ := json.Marshal(f.Body)
						t.Errorf("sent %s %v\n%s\nwant %s %v\n%s", r.URL, headers, got, f.URL, f.Headers, want)
					}
					return reply(200, terminal[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]], nil), nil
				})}
				client, err = Connect(settings)
			}
			if err == nil {
				// Only the request is compared. A forced tool choice rejects this text reply.
				_, err = client.Complete(t.Context(), turn)
			}
			if f.Rejected && (err == nil || requests != 0) || !f.Rejected && requests != 1 {
				t.Fatal(requests, err)
			}
		})
	}
}

func TestPortableErrors(t *testing.T) {
	var cases []struct {
		Name     string
		Protocol Protocol
		Status   int
		Headers  map[string]string
		Body     string
		Chunks   []string
		Hex      string
		Expected struct {
			Status     int
			Code       string
			Message    string
			RetryAfter *float64
			Retried    bool
			Overflowed bool
		}
	}
	load(t, "errors", &cases)
	for _, f := range cases {
		protocol := f.Protocol
		if protocol == "" {
			protocol = ProtocolChat
		}
		t.Run(f.Name, func(t *testing.T) {
			connect := func(retries int) *Client {
				client, err := Connect(Connection{
					Provider: "custom", BaseURL: "https://example.invalid/v1", Model: "fixture", APIKey: "k", Protocol: protocol, Retries: retries,
					HTTPClient: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
						if f.Status != 0 {
							return reply(f.Status, f.Body, f.Headers), nil
						}
						raw, _ := hex.DecodeString(f.Hex)
						return reply(200, strings.Join(f.Chunks, "")+string(raw), nil), nil
					})},
				})
				if err != nil {
					t.Fatal(err)
				}
				return client
			}
			turn := Turn{Messages: []Message{{Role: "user", Text: "Look it up"}}}
			_, err := connect(0).Complete(t.Context(), turn)
			var failure *Error
			if !errors.As(err, &failure) {
				t.Fatal("expected a provider error", err)
			}
			want := f.Expected
			var wait *float64
			if failure.RetryAfter != nil {
				seconds := failure.RetryAfter.Seconds()
				wait = &seconds
			}
			if failure.Status != want.Status || failure.Code != want.Code || failure.Message != want.Message ||
				!reflect.DeepEqual(wait, want.RetryAfter) || Overflowed(err) != want.Overflowed {
				t.Fatalf("got %+v wait %v, want %+v", failure, wait, want)
			}
			// A transient failure reaches OnRetry, where cancelling skips the backoff.
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			retried := false
			turn.OnRetry = func(RetryEvent) { retried = true; cancel() }
			if _, err = connect(1).Complete(ctx, turn); err == nil || retried != want.Retried {
				t.Fatal("retried", retried, err)
			}
		})
	}
}

// TestFragmentation replays each portable turn across 1,200 reproducible
// network splits. Seeds use the generator in ../test/fragmentation.test.ts, so
// both clients see the same bytes. A third of the streams are whole, a third
// are cut short and a third carry one invalid byte.
func TestFragmentation(t *testing.T) {
	var c contract
	var cases []turnFixture
	load(t, "contract", &c)
	load(t, "turns", &cases)
	for _, f := range cases {
		t.Run(string(f.Protocol), func(t *testing.T) {
			seed := uint32(1)
			client := scripted(t, f.Protocol, func(*http.Request) (*http.Response, error) {
				state := seed
				next := func(n int) int {
					state = state*1664525 + 1013904223
					return int(float64(state) / (1 << 32) * float64(n))
				}
				var stream bytes.Buffer
				for _, event := range f.Events {
					newline := []string{"\n", "\r", "\r\n"}[next(3)]
					stream.WriteString(": keepalive" + newline + "data: ")
					if err := json.Compact(&stream, event); err != nil {
						t.Fatal(err)
					}
					stream.WriteString(newline + newline)
				}
				data := stream.Bytes()
				end := len(data)
				switch seed % 3 {
				case 2:
					data[next(len(data)-4)] = 0xff
				case 1:
					end = next(len(data) - 3)
				}
				var chunks []io.Reader
				for i := 0; i < end; {
					j := min(i+1+next(63), end)
					chunks = append(chunks, bytes.NewReader(data[i:j]))
					i = j
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(io.MultiReader(chunks...))}, nil
			})
			for ; seed <= 1200; seed++ {
				var text strings.Builder
				turn := c.Request
				turn.OnText = func(delta string) { text.WriteString(delta) }
				got, err := client.Complete(t.Context(), turn)
				var failure *Error
				if seed%3 != 0 {
					if !errors.As(err, &failure) {
						t.Fatal("seed", seed, got, err)
					}
				} else if err != nil || text.String() != c.Expected.Text || !reflect.DeepEqual(got.Message.Calls, c.Expected.Calls) || got.Usage != c.Expected.Usage {
					t.Fatal("seed", seed, got, err)
				}
			}
		})
	}
}
