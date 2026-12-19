package ai

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ProbeCheck names one behavior Probe can exercise.
type ProbeCheck string

const (
	ProbeStreaming    ProbeCheck = "streaming"
	ProbeInstructions ProbeCheck = "instructions"
	ProbeStructured   ProbeCheck = "structured"
	ProbeTools        ProbeCheck = "tools"
	ProbeMultiTurn    ProbeCheck = "multiTurn"
	ProbeRecovery     ProbeCheck = "recovery"
	ProbeContext      ProbeCheck = "context"
)

// ProbeOptions selects checks. Each sends one synthetic turn, or two for
// MultiTurn and Recovery. Context is the number of filler words between a
// marker and the question, from 1 to 16384; zero skips that check.
type ProbeOptions struct {
	Streaming, Instructions, Structured, Tools, MultiTurn, Recovery bool
	Context                                                         int
	Session                                                         string
}

// ProbeResult is what one check observed. It never holds response text or
// provider error messages.
type ProbeResult struct {
	Status string // pass, fail or error
	// Reason is text, stream, json, call, incomplete, invalid_turn or request. Empty on pass.
	Reason     string
	HTTPStatus int
	Turns      int
	Elapsed    time.Duration
	FirstText  time.Duration // Zero when no text arrived.
	// UsageKnown is true when every turn reported the token counts summed here.
	UsageKnown                bool
	InputTokens, OutputTokens int64
}

func marker() int {
	var b [4]byte
	rand.Read(b[:])
	return 10000 + int(binary.LittleEndian.Uint32(b[:])%90000)
}

// matches reports whether text is a JSON object with exactly this integer field.
func matches(text, key string, expected int) bool {
	if parseUnique([]byte(text)) != nil {
		return false
	}
	value, _ := parseValue([]byte(text))
	fields, ok := value.(obj)
	return ok && len(fields) == 1 && same(at(fields, key), json.Number(strconv.Itoa(expected)))
}

func integerField(key string) json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"` + key + `":{"type":"integer"}},"required":["` + key + `"],"additionalProperties":false}`)
}

type completer func(Turn) (Response, error)

// probeTools checks a tool choice without executing any proposed call or
// sending application data. It returns the failure reason, or "".
func probeTools(check ProbeCheck, complete completer, revision int) (string, error) {
	actions := []Tool{
		{Name: "read_size", Description: "Get the build size in bytes.", Parameters: integerField("revision")},
		{Name: "read_port", Description: "Get the preview port number.", Parameters: integerField("revision")},
	}
	messages := []Message{{Role: "user", Text: fmt.Sprintf("Look up the preview port for revision %d. Use the matching tool exactly once. If a revision is stale, retry with the replacement. After success reply only with the port number.", revision)}}
	reply, err := complete(Turn{Messages: messages, Tools: actions, ToolChoice: Required})
	if err != nil {
		return "", err
	}
	if reply.Incomplete != "" {
		return "incomplete", nil
	}
	calls := reply.Message.Calls
	if reply.Outcome != OutcomeTools || len(calls) != 1 || calls[0].Name != "read_port" || !matches(calls[0].Arguments, "revision", revision) {
		return "call", nil
	}
	if check == ProbeTools {
		return "", nil
	}
	call := calls[0]
	retry := check == ProbeRecovery
	answer := 1024 + marker()%8000
	output := fmt.Sprintf(`{"port":%d}`, answer)
	choice := None
	if retry {
		answer = revision + 1
		output = fmt.Sprintf("Error: stale revision. Retry with revision %d.", answer)
		choice = Required
	}
	messages = append(messages, reply.Message, Message{Role: "tool", ID: call.ID, Name: call.Name, Output: output})
	next, err := complete(Turn{Messages: messages, Tools: actions, ToolChoice: choice})
	if err != nil {
		return "", err
	}
	if next.Incomplete != "" {
		return "incomplete", nil
	}
	if !retry {
		if next.Outcome == OutcomeText && trim(next.Message.Text) == strconv.Itoa(answer) {
			return "", nil
		}
		return "text", nil
	}
	corrected := next.Message.Calls
	if next.Outcome != OutcomeTools || len(corrected) != 1 || corrected[0].Name != call.Name || !matches(corrected[0].Arguments, "revision", answer) {
		return "call", nil
	}
	return "", nil
}

func exercise(check ProbeCheck, complete completer, padding int) (string, error) {
	value := marker()
	if check == ProbeTools || check == ProbeMultiTurn || check == ProbeRecovery {
		return probeTools(check, complete, value)
	}
	turn := Turn{Messages: []Message{{Role: "user", Text: fmt.Sprintf("Reply with only this number: %d", value)}}}
	switch check {
	case ProbeInstructions:
		turn.Instructions = "Reply only with the first number from the user, without explanation."
		turn.Messages[0].Text = fmt.Sprintf("%d and %d", value, value+1)
	case ProbeStructured:
		turn.Messages[0].Text = fmt.Sprintf(`Return a JSON object containing only the integer revision %d under the key "revision".`, value)
		turn.Schema, turn.StrictSchema = integerField("revision"), true
	case ProbeContext:
		turn.Messages[0].Text = fmt.Sprintf("The reference number is %d.\n%s\nReturn just the reference number from the start.", value, strings.Repeat("padding ", padding))
	}
	var deltas strings.Builder
	turn.OnText = func(delta string) { deltas.WriteString(delta) }
	reply, err := complete(turn)
	switch {
	case err != nil:
		return "", err
	case reply.Outcome != OutcomeText || reply.Incomplete != "":
		return "incomplete", nil
	case check == ProbeStreaming && (deltas.Len() == 0 || deltas.String() != reply.Message.Text):
		return "stream", nil
	case turn.Schema != nil:
		if !matches(reply.Message.Text, "revision", value) {
			return "json", nil
		}
	case trim(reply.Message.Text) != strconv.Itoa(value):
		return "text", nil
	}
	return "", nil
}

// Probe exercises the selected behaviors against the connected model with
// synthetic turns of at most 256 output tokens. Results describe this run
// only. It returns an error for invalid options or a cancelled context; a
// failed check is a result, not an error.
func (c *Client) Probe(ctx context.Context, options ProbeOptions) (map[ProbeCheck]ProbeResult, error) {
	if options.Context < 0 || options.Context > 16384 {
		return nil, errors.New("ai: context must be 1 to 16384 filler words")
	}
	var selected []ProbeCheck
	for _, check := range []struct {
		name ProbeCheck
		on   bool
	}{
		{ProbeStreaming, options.Streaming}, {ProbeInstructions, options.Instructions}, {ProbeStructured, options.Structured},
		{ProbeTools, options.Tools}, {ProbeMultiTurn, options.MultiTurn}, {ProbeRecovery, options.Recovery}, {ProbeContext, options.Context > 0},
	} {
		if check.on {
			selected = append(selected, check.name)
		}
	}
	if len(selected) == 0 {
		return nil, errors.New("ai: select at least one probe")
	}
	results := make(map[ProbeCheck]ProbeResult, len(selected))
	for _, check := range selected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start := time.Now()
		result := ProbeResult{Status: "pass", UsageKnown: true}
		reason, err := exercise(check, func(turn Turn) (Response, error) {
			if err := ctx.Err(); err != nil {
				return Response{}, err
			}
			result.Turns++
			onText := turn.OnText
			turn.Session, turn.MaxOutput = options.Session, 256
			turn.OnText = func(delta string) {
				if result.FirstText == 0 {
					result.FirstText = max(time.Since(start), 1)
				}
				if onText != nil {
					onText(delta)
				}
			}
			reply, err := c.Complete(ctx, turn)
			if err == nil {
				result.UsageKnown = result.UsageKnown && reply.UsageKnown
				result.InputTokens += reply.Usage.Input
				result.OutputTokens += reply.Usage.Output
			}
			return reply, err
		}, options.Context)
		var failure *Error
		switch {
		case err == nil && reason != "":
			result.Status, result.Reason = "fail", reason
		case errors.As(err, &failure) && failure.Code == "invalid_turn":
			result.Status, result.Reason = "fail", "invalid_turn"
		case err != nil:
			result.Status, result.Reason = "error", "request"
		}
		if failure != nil {
			result.HTTPStatus = failure.Status
		}
		if err != nil || !result.UsageKnown {
			result.UsageKnown, result.InputTokens, result.OutputTokens = false, 0, 0
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result.Elapsed = time.Since(start)
		results[check] = result
	}
	return results, nil
}
