package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Provider JSON is untyped until checked. These helpers keep JavaScript's
// distinctions that the wire contract depends on: a missing field is not
// null, and 1.0 is an integer.

type obj = map[string]any

type missing struct{}

// undef is the value of a field that is absent, as opposed to JSON null.
var undef = missing{}

// parseValue decodes one complete JSON document, keeping numbers as written.
func parseValue(data []byte) (any, bool) {
	if !json.Valid(data) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	return v, dec.Decode(&v) == nil
}

// at reads a field. Anything but an object has no fields.
func at(v any, key string) any {
	if o, ok := v.(obj); ok {
		if field, ok := o[key]; ok {
			return field
		}
	}
	return undef
}

// absent is true for a missing field and for JSON null.
func absent(v any) bool { return v == nil || v == undef }

func truthy(v any) bool {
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

// same compares scalars by value. Objects and arrays never match.
func same(a, b any) bool {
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

const maxSafe = 1<<53 - 1

// safeInt accepts a JSON number that is an integer within ±(2^53-1).
func safeInt(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	if err != nil || f != math.Trunc(f) || math.Abs(f) > maxSafe {
		return 0, false
	}
	return int64(f), true
}

// text converts a scalar the way a template would: numbers without a
// trailing ".0", and nothing useful for objects.
func text(v any) string {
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
			if !absent(item) {
				parts[i] = text(item)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// firstValue returns the first value that is neither missing nor null.
func firstValue(values ...any) any {
	for _, v := range values {
		if !absent(v) {
			return v
		}
	}
	return undef
}

// trim removes the whitespace JavaScript's trim does, including a byte order mark.
func trim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

func blank(s string) bool { return trim(s) == "" }

// jsonObject reports whether data is one JSON object.
func jsonObject(data []byte) bool {
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(data)
}

// encode serializes a request body without HTML escaping, so byte limits
// count what a JavaScript client would send.
func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// readDocument fetches one small JSON document. It refuses redirects, bounds
// the body, never echoes it in an error, and applies a 30-second deadline
// when the request's context has none.
func readDocument(client *http.Client, request *http.Request, limit int) ([]byte, error) {
	ctx := request.Context()
	if _, bounded := ctx.Deadline(); !bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	plain := http.Client{}
	if client != nil {
		plain = *client
	}
	plain.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := plain.Do(request.WithContext(ctx))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Message: "cannot reach " + request.URL.Host}
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, &Error{Message: "Document request failed with HTTP " + strconv.Itoa(res.StatusCode), Status: res.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case len(data) > limit:
		return nil, &Error{Message: "Document byte limit exceeded", Code: "response_limit"}
	}
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	switch {
	case err != nil || !utf8.Valid(data) || !json.Valid(data):
		return nil, &Error{Message: "Invalid document JSON", Status: res.StatusCode, Code: "invalid_json"}
	}
	return data, nil
}

// member returns the raw value of an object's key, matched exactly. Decoding
// into a struct would also accept other spellings of the key's case, and so
// could read a different value than the one that was validated.
func member(data []byte, key string) json.RawMessage {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(data, &fields)
	return fields[key]
}

func isObject(v any) bool {
	_, ok := v.(obj)
	return ok
}
