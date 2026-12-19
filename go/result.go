package ai

import "strings"

// draft is a decoded turn before validation. Fields hold raw JSON values
// because a provider can send any type where the contract expects one.
type draft struct {
	text       string
	calls      []looseCall
	native     *Native
	model      any
	stop       any
	incomplete string // Empty when the turn completed.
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
			if !okID || !okName || blank(value) || strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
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
		value, ok := parseValue([]byte(arguments))
		if !ok {
			return nil, invalid("invalid JSON tool arguments")
		}
		if _, ok := value.(obj); !ok {
			return nil, invalid("expected object tool arguments")
		}
		batch = append(batch, Call{ID: id, Name: name, Arguments: arguments})
	}
	return batch, nil
}

// count reads an optional token count. Absent is allowed; anything else must
// be a non-negative safe integer.
func count(v any) (n int64, known bool, err error) {
	if absent(v) {
		return 0, false, nil
	}
	n, ok := safeInt(v)
	if !ok || n < 0 {
		return 0, false, invalid("invalid token usage")
	}
	return n, true, nil
}

// result normalizes a provider outcome. Incomplete results never carry
// executable calls or native call replay.
func result(d draft) (Response, error) {
	stop, ok := d.stop.(string)
	model, okModel := d.model.(string)
	if !ok || stop == "" || !absent(d.model) && !okModel {
		return Response{}, invalid("invalid provider metadata")
	}
	var calls []Call
	if d.incomplete == "" {
		var err error
		if calls, err = validateCalls(d.calls); err != nil {
			return Response{}, err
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
			return Response{}, err
		}
	}
	input, output, cached, writes := counts[0], counts[1], counts[2], counts[3]
	if d.native != nil && d.native.Protocol == ProtocolAnthropic {
		input += cached + writes
	}
	if input > maxSafe || known[0] && cached > input {
		return Response{}, invalid("inconsistent token usage")
	}
	message := Message{Role: "assistant", Text: d.text, Calls: calls}
	if d.native != nil && (d.incomplete == "" || outcome == OutcomePaused && len(d.calls) == 0) {
		message.Native = d.native
	}
	return Response{
		Message:    message,
		Outcome:    outcome,
		StopReason: stop,
		Incomplete: d.incomplete,
		Model:      model,
		UsageKnown: known[0] && known[1],
		Usage:      Usage{Input: input, Output: output, Cached: cached, CacheWrite: writes},
	}, nil
}
