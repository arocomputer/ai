package ai

import (
	"context"
	"io"
	"strings"
	"unicode/utf8"
)

// frame is one dispatched server-sent event whose data is a JSON object.
type frame struct {
	event string
	data  obj
	raw   []byte
}

// events reads server-sent events. Dispatch requires a blank line, so EOF
// never flushes a pending frame. Lines end in CR, LF or CRLF.
type events struct {
	ctx   context.Context
	body  io.Reader
	limit int

	buf    [32 << 10]byte
	pos, n int
	line   []byte
	data   []string
	event  string
	size   int
	cr     bool
	begun  bool
	done   bool
}

var malformedUTF8 = &Error{Message: "invalid UTF-8 in event", Status: 200}

// wellFormed accepts valid UTF-8. With partial set, it also accepts a
// sequence cut short at the end, which the next read may complete.
func wellFormed(b []byte, partial bool) bool {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			return partial && !utf8.FullRune(b)
		}
		b = b[size:]
	}
	return true
}

// next returns the following frame, or false at a clean end of stream.
func (e *events) next() (frame, bool, error) {
	for !e.done {
		if err := cause(e.ctx); err != nil {
			return frame{}, false, err
		}
		if e.pos == e.n {
			if !wellFormed(e.line, true) {
				return frame{}, false, malformedUTF8
			}
			n, err := e.body.Read(e.buf[:])
			e.pos, e.n = 0, n
			if n == 0 {
				if err == io.EOF {
					break
				}
				if err != nil {
					return frame{}, false, err
				}
			}
			continue
		}
		b := e.buf[e.pos]
		e.pos++
		if e.cr && b == '\n' {
			e.cr = false
			if e.size > 0 {
				if e.size++; e.size > e.limit {
					return frame{}, false, exceeded("event")
				}
			}
			continue
		}
		e.cr = b == '\r'
		if e.size++; e.size > e.limit {
			return frame{}, false, exceeded("event")
		}
		if !e.cr && b != '\n' {
			e.line = append(e.line, b)
			continue
		}
		if !utf8.Valid(e.line) {
			return frame{}, false, malformedUTF8
		}
		line := string(e.line)
		e.line = e.line[:0]
		if !e.begun {
			line = strings.TrimPrefix(line, "\uFEFF")
			e.begun = true
		}
		switch {
		case line == "":
			e.size = 0
			data, event := e.data, e.event
			e.data, e.event = nil, ""
			if data == nil {
				continue
			}
			payload := strings.Join(data, "\n")
			if payload == "[DONE]" {
				e.done = true
				return frame{}, false, nil
			}
			raw := []byte(payload)
			value, ok := parseValue(raw)
			object, isObject := value.(obj)
			if !ok || !isObject {
				return frame{}, false, &Error{Message: "invalid event data", Status: 200}
			}
			return frame{event: event, data: object, raw: raw}, true, nil
		case strings.HasPrefix(line, "event:"):
			e.event = strings.TrimSpace(line[6:])
		case line == "data":
			e.data = append(e.data, "")
		case strings.HasPrefix(line, "data:"):
			e.data = append(e.data, strings.TrimPrefix(line[5:], " "))
		}
	}
	if e.done {
		return frame{}, false, nil
	}
	e.done = true
	if e.size > 0 || len(e.line) > 0 || e.data != nil {
		return frame{}, false, &Error{Message: "truncated event data", Code: "stream_interrupted"}
	}
	return frame{}, false, nil
}

// kind is the event's type field, falling back to the SSE event name.
func (f frame) kind() string {
	v := at(f.data, "type")
	if absent(v) {
		return f.event
	}
	s, _ := v.(string)
	return s
}
