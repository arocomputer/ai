// Package js reads untyped provider JSON with the distinctions JavaScript makes
// and the wire contract depends on: a missing field is not null, and 1.0 is an
// integer. Both clients must accept and reject the same documents.
package js

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Object is a decoded JSON object.
type Object = map[string]any

type missing struct{}

// Undefined is the value of a field that is absent, as opposed to JSON null.
var Undefined = missing{}

// At reads a field. Anything but an object has no fields.
func At(v any, key string) any {
	if o, ok := v.(Object); ok {
		if field, ok := o[key]; ok {
			return field
		}
	}
	return Undefined
}

// Absent is true for a missing field and for JSON null.
func Absent(v any) bool { return v == nil || v == Undefined }

// Truthy converts a value to a boolean as JavaScript does.
func Truthy(v any) bool {
	switch v := v.(type) {
	case nil, missing:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		f, err := v.Float64()
		return err == nil && f != 0
	}
	return true
}

// Same compares scalars by value. Objects and arrays never match.
func Same(a, b any) bool {
	switch a := a.(type) {
	case nil, missing, bool, string:
		return a == b
	case json.Number:
		other, ok := b.(json.Number)
		if !ok {
			return false
		}
		x, errX := a.Float64()
		y, errY := other.Float64()
		return errX == nil && errY == nil && x == y
	}
	return false
}

// MaxSafe is the largest integer JavaScript holds exactly.
const MaxSafe = 1<<53 - 1

// Int accepts a JSON number that is an integer within ±(2^53-1).
func Int(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	if err != nil || f != math.Trunc(f) || math.Abs(f) > MaxSafe {
		return 0, false
	}
	return int64(f), true
}

// Text converts a scalar the way a template would: numbers without a
// trailing ".0", and nothing useful for objects.
func Text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		return v.String()
	case nil:
		return "null"
	case missing:
		return "undefined"
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			if !Absent(item) {
				parts[i] = Text(item)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// First returns the first value that is neither missing nor null.
func First(values ...any) any {
	for _, v := range values {
		if !Absent(v) {
			return v
		}
	}
	return Undefined
}

// Trim removes the whitespace JavaScript's trim does, including a byte order mark.
func Trim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

// Blank reports whether s is empty after Trim.
func Blank(s string) bool { return Trim(s) == "" }

// Encode serializes a request body without HTML escaping, so byte limits
// count what a JavaScript client would send.
func Encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Member returns the raw value of an object's key, matched exactly, from a
// document Parse accepted. It shares data's memory. Decoding into a struct
// would also accept other spellings of the key's case, and so could read a
// different value than the one that was validated.
func Member(data []byte, key string) json.RawMessage {
	p := parser{data: data}
	var found json.RawMessage
	if p.space(); !p.literal("{") {
		return nil
	}
	for p.space(); p.pos < len(data) && data[p.pos] == '"'; p.space() {
		name, _ := p.text()
		p.space()
		p.literal(":")
		p.space()
		start := p.pos
		p.skip()
		if name == key {
			found = data[start:p.pos]
		}
		p.space()
		p.literal(",")
	}
	return found
}

// IsObject reports whether v is a decoded JSON object.
func IsObject(v any) bool {
	_, ok := v.(Object)
	return ok
}
