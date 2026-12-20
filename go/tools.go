package ai

import (
	"bytes"
	"encoding/json"
	"errors"

	"aro.computer/ai/internal/js"
)

// TypedTool pairs a wire schema with a local decoder. Parse receives the
// call's JSON object and must return an error for invalid arguments. It
// should have no side effects.
type TypedTool struct {
	Tool
	Parse func(arguments []byte) (any, error)
}

// JSONTool decodes arguments into T and rejects unknown fields. Add your own
// range and permission checks to the decoded value.
func JSONTool[T any](tool Tool) TypedTool {
	return TypedTool{Tool: tool, Parse: func(arguments []byte) (any, error) {
		var value T
		dec := json.NewDecoder(bytes.NewReader(arguments))
		dec.DisallowUnknownFields()
		err := dec.Decode(&value)
		return value, err
	}}
}

// ParsedCall is a call whose arguments passed its tool's decoder. Pass its
// Call to Answer to return the result.
type ParsedCall struct {
	Call
	Args any
}

// Decode decodes a whole batch before the caller acts on any of it. It
// fails on an unknown tool, a repeated or blank call ID, a repeated JSON key
// or arguments the tool's decoder rejects. Plain callers can skip this and
// use Call.Arguments directly.
func Decode(calls []Call, tools []TypedTool) ([]ParsedCall, error) {
	byName := make(map[string]TypedTool, len(tools))
	for _, tool := range tools {
		if tool.Parse == nil {
			return nil, errors.New("ai: tool " + tool.Name + " has no decoder")
		}
		byName[tool.Name] = tool
	}
	if len(byName) != len(tools) {
		return nil, errors.New("ai: duplicate tool name")
	}
	ids := make(map[string]bool, len(calls))
	parsed := make([]ParsedCall, 0, len(calls))
	for _, call := range calls {
		tool, ok := byName[call.Name]
		if !ok || js.Blank(call.ID) || ids[call.ID] {
			return nil, errors.New("ai: unknown tool or invalid call ID")
		}
		ids[call.ID] = true
		arguments := []byte(call.Arguments)
		if err := parseUnique(arguments); err != nil {
			return nil, err
		}
		if !jsonObject(arguments) {
			return nil, errors.New("ai: expected object arguments")
		}
		args, err := tool.Parse(arguments)
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, ParsedCall{Call: call, Args: args})
	}
	return parsed, nil
}

// jsonObject reports whether data is one JSON object.
func jsonObject(data []byte) bool {
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(data)
}
