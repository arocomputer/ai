package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// parseUnique accepts one JSON document whose objects never repeat a key.
// A decoder would silently keep the last value, hiding the earlier one from
// the application's validator.
func parseUnique(data []byte) error {
	if !json.Valid(data) {
		return errors.New("ai: invalid JSON")
	}
	type level struct {
		keys    map[string]bool // Nil inside an array.
		wantKey bool
	}
	var stack []level
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'):
			stack = append(stack, level{keys: map[string]bool{}, wantKey: true})
			continue
		case json.Delim('['):
			stack = append(stack, level{})
			continue
		case json.Delim('}'), json.Delim(']'):
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			continue
		}
		top := &stack[len(stack)-1]
		if key, ok := token.(string); ok && top.wantKey {
			if top.keys[key] {
				return errors.New("ai: duplicate JSON key")
			}
			top.keys[key] = true
			top.wantKey = false
		} else {
			top.wantKey = top.keys != nil
		}
	}
}
