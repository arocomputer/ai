package ai

import (
	"strings"

	"aro.computer/ai/internal/js"
)

// draft is a decoded turn before validation. Fields hold raw JSON values
// because a provider can send any type where the contract expects one.
type draft struct {
	text       string
	calls      []looseCall
	native     *Native
	model      any
	stop       any
	incomplete string
	input      any
	output     any
	cached     any
	cacheWrite any
}

type looseCall struct{ id, name, arguments any }

// validateCalls checks the whole batch without rewriting the provider's argument strings.
func validateCalls(calls []looseCall) ([]Call, error) {
	ids := make(map[string]bool, len(calls))
	var batch []Call
	for _, call := range calls {
		id, okID := call.id.(string)
		name, okName := call.name.(string)
		for _, value := range []string{id, name} {
			if !okID || !okName || js.Blank(value) || strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
				return nil, invalid("missing or invalid tool identity")
			}
		}
		if ids[id] {
			return nil, invalid("duplicate tool call ID")
		}
		ids[id] = true
		arguments, ok := call.arguments.(string)
		if !ok {
			return nil, invalid("missing tool arguments")
		}
		value, ok := js.Parse([]byte(arguments))
		if !ok {
			return nil, invalid("invalid JSON tool arguments")
		}
		if _, ok := value.(js.Object); !ok {
			return nil, invalid("expected object tool arguments")
		}
		batch = append(batch, Call{ID: id, Name: name, Arguments: arguments})
	}
	return batch, nil
}

// count reads an optional token count. Absent is allowed; anything else must
// be a non-negative safe integer.
func count(v any) (n int64, known bool, err error) {
	if js.Absent(v) {
		return 0, false, nil
	}
	n, ok := js.Int(v)
	if !ok || n < 0 {
		return 0, false, invalid("invalid token usage")
	}
	return n, true, nil
}

// result normalizes a provider outcome. Incomplete results never carry
// executable calls or native call replay.
func result(d draft) (Reply, error) {
	stop, ok := d.stop.(string)
	model, okModel := d.model.(string)
	if !ok || stop == "" || !js.Absent(d.model) && !okModel {
		return Reply{}, invalid("invalid provider metadata")
	}
	var calls []Call
	if d.incomplete == "" {
		var err error
		if calls, err = validateCalls(d.calls); err != nil {
			return Reply{}, err
		}
	}
	outcome := OutcomeText
	switch {
	case d.incomplete == "refusal" || d.incomplete == "content_filter":
		outcome = OutcomeRefused
	case d.incomplete == "pause_turn":
		outcome = OutcomePaused
	case d.incomplete != "":
		outcome = OutcomeTruncated
	case len(calls) > 0:
		outcome = OutcomeTools
	}
	var counts [4]int64
	var known [4]bool
	for i, v := range []any{d.input, d.output, d.cached, d.cacheWrite} {
		var err error
		if counts[i], known[i], err = count(v); err != nil {
			return Reply{}, err
		}
	}
	input, output, cached, writes := counts[0], counts[1], counts[2], counts[3]
	if d.native != nil && d.native.Protocol == ProtocolAnthropic {
		input += cached + writes
	}
	if input > js.MaxSafe || known[0] && cached > input {
		return Reply{}, invalid("inconsistent token usage")
	}
	message := Message{Role: "assistant", Text: d.text, Calls: calls}
	if d.native != nil && (d.incomplete == "" || outcome == OutcomePaused && len(d.calls) == 0) {
		message.Native = d.native
	}
	var usage *Usage
	if known[0] && known[1] {
		usage = &Usage{Input: input, Output: output, Cached: cached, CacheWrite: writes}
	}
	return Reply{
		Text:    d.text,
		Calls:   calls,
		Message: message,
		Outcome: outcome,
		Stop:    stop,
		Model:   model,
		Usage:   usage,
	}, nil
}
