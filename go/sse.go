package ai

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"aro.computer/ai/internal/js"
)

// frame is one dispatched server-sent event whose data is a JSON object.
type frame struct {
	event string
	data  js.Object
	raw   []byte
}

// events reads server-sent events. Dispatch requires a blank line, so EOF
// never flushes a pending frame. Lines end in CR, LF or CRLF.
type events struct {
	ctx   context.Context
	body  io.Reader
	limit int

	buf    *[32 << 10]byte
	pos, n int
	line   []byte
	valid  int // bytes of line already checked as whole UTF-8 sequences
	data   []string
	event  string
	size   int
	cr     bool
	begun  bool
	done   bool
}

// buffers lends each response its read buffer, which would otherwise be most
// of what a short turn allocates.
var buffers = sync.Pool{New: func() any { return new([32 << 10]byte) }}

var malformedUTF8 = &Error{Message: "invalid UTF-8 in event", Status: 200}

// wellFormed returns how many leading bytes are whole UTF-8 sequences. It
// stops before a sequence cut short at the end, which the next read may
// complete, and reports false for bytes that can never be valid.
func wellFormed(b []byte) (int, bool) {
	checked := 0
	for checked < len(b) {
		r, size := utf8.DecodeRune(b[checked:])
		if r == utf8.RuneError && size == 1 {
			return checked, !utf8.FullRune(b[checked:])
		}
		checked += size
	}
	return checked, true
}

// next returns the following frame, or false at a clean end of stream.
func (e *events) next() (frame, bool, error) {
	if err := cause(e.ctx); err != nil {
		return frame{}, false, err
	}
	for !e.done {
		if e.pos == e.n {
			if err := cause(e.ctx); err != nil {
				return frame{}, false, err
			}
			checked, ok := wellFormed(e.line[e.valid:])
			if e.valid += checked; !ok {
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
		if b != '\r' && b != '\n' {
			text := e.buf[e.pos:e.n]
			if end := bytes.IndexAny(text, "\r\n"); end >= 0 {
				text = text[:end]
			}
			e.cr = false
			if e.size += len(text); e.size > e.limit {
				return frame{}, false, exceeded("event")
			}
			e.line = append(e.line, text...)
			e.pos += len(text)
			continue
		}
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
		if !utf8.Valid(e.line[e.valid:]) {
			return frame{}, false, malformedUTF8
		}
		line := string(e.line)
		e.line, e.valid = e.line[:0], 0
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
			value, ok := js.Parse(raw)
			object, isObject := value.(js.Object)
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
	v := js.At(f.data, "type")
	if js.Absent(v) {
		return f.event
	}
	s, _ := v.(string)
	return s
}
