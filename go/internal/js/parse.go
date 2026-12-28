// Package js: the JSON reader. encoding/json spends several microseconds
// building reflection state for each small document, and a stream is hundreds
// of them, so this reads the grammar directly. It accepts and rejects what
// encoding/json does: numbers stay as written, a repeated key keeps its last
// value, and invalid UTF-8 or a lone surrogate becomes U+FFFD.
package js

import (
	"encoding/json"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// maxDepth is encoding/json's nesting limit.
const maxDepth = 10000

type parser struct {
	data  []byte
	pos   int
	depth int
}

// Parse decodes one complete JSON document, keeping numbers as written.
func Parse(data []byte) (any, bool) {
	p := parser{data: data}
	p.space()
	v, ok := p.value()
	if !ok {
		return nil, false
	}
	p.space()
	if p.pos != len(data) {
		return nil, false
	}
	return v, true
}

func (p *parser) space() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) literal(word string) bool {
	if len(p.data)-p.pos < len(word) || string(p.data[p.pos:p.pos+len(word)]) != word {
		return false
	}
	p.pos += len(word)
	return true
}

func (p *parser) value() (any, bool) {
	if p.pos == len(p.data) {
		return nil, false
	}
	switch c := p.data[p.pos]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		return p.text()
	case c == 't':
		return true, p.literal("true")
	case c == 'f':
		return false, p.literal("false")
	case c == 'n':
		return nil, p.literal("null")
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	}
	return nil, false
}

func (p *parser) object() (any, bool) {
	if p.depth++; p.depth > maxDepth {
		return nil, false
	}
	p.pos++
	object := Object{}
	if p.space(); p.pos < len(p.data) && p.data[p.pos] == '}' {
		p.pos++
		p.depth--
		return object, true
	}
	for {
		if p.space(); p.pos == len(p.data) || p.data[p.pos] != '"' {
			return nil, false
		}
		key, ok := p.text()
		if !ok {
			return nil, false
		}
		if p.space(); p.pos == len(p.data) || p.data[p.pos] != ':' {
			return nil, false
		}
		p.pos++
		p.space()
		value, ok := p.value()
		if !ok {
			return nil, false
		}
		object[key] = value
		if p.space(); p.pos == len(p.data) {
			return nil, false
		}
		switch p.data[p.pos] {
		case ',':
			p.pos++
		case '}':
			p.pos++
			p.depth--
			return object, true
		default:
			return nil, false
		}
	}
}

func (p *parser) array() (any, bool) {
	if p.depth++; p.depth > maxDepth {
		return nil, false
	}
	p.pos++
	items := []any{}
	if p.space(); p.pos < len(p.data) && p.data[p.pos] == ']' {
		p.pos++
		p.depth--
		return items, true
	}
	for {
		p.space()
		value, ok := p.value()
		if !ok {
			return nil, false
		}
		items = append(items, value)
		if p.space(); p.pos == len(p.data) {
			return nil, false
		}
		switch p.data[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			p.depth--
			return items, true
		default:
			return nil, false
		}
	}
}

func (p *parser) number() (any, bool) {
	start := p.pos
	digits := func() bool {
		from := p.pos
		for p.pos < len(p.data) && p.data[p.pos] >= '0' && p.data[p.pos] <= '9' {
			p.pos++
		}
		return p.pos > from
	}
	if p.data[p.pos] == '-' {
		p.pos++
	}
	// A leading zero stands alone.
	if p.pos < len(p.data) && p.data[p.pos] == '0' {
		p.pos++
	} else if !digits() {
		return nil, false
	}
	if p.pos < len(p.data) && p.data[p.pos] == '.' {
		if p.pos++; !digits() {
			return nil, false
		}
	}
	if p.pos < len(p.data) && (p.data[p.pos] == 'e' || p.data[p.pos] == 'E') {
		if p.pos++; p.pos < len(p.data) && (p.data[p.pos] == '+' || p.data[p.pos] == '-') {
			p.pos++
		}
		if !digits() {
			return nil, false
		}
	}
	return json.Number(p.data[start:p.pos]), true
}

// text reads a string, which most often has nothing to unescape.
func (p *parser) text() (string, bool) {
	p.pos++
	start := p.pos
	for p.pos < len(p.data) {
		switch c := p.data[p.pos]; {
		case c == '"':
			p.pos++
			return string(p.data[start : p.pos-1]), true
		case c == '\\' || c >= utf8.RuneSelf:
			return p.escaped(start)
		case c < ' ':
			return "", false
		}
		p.pos++
	}
	return "", false
}

// skip passes one value of a document Parse accepted, without building it.
func (p *parser) skip() {
	for depth := 0; p.pos < len(p.data); {
		c := p.data[p.pos]
		p.pos++
		switch c {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case '"':
			for p.pos < len(p.data) && p.data[p.pos] != '"' {
				if p.data[p.pos] == '\\' {
					p.pos++
				}
				p.pos++
			}
			p.pos++
		case ',', ':', ' ', '\t', '\n', '\r':
			continue
		default:
			for p.pos < len(p.data) && !strings.ContainsRune(",]} \t\n\r", rune(p.data[p.pos])) {
				p.pos++
			}
		}
		if depth == 0 {
			return
		}
	}
}

func (p *parser) hex() (rune, bool) {
	if len(p.data)-p.pos < 4 {
		return 0, false
	}
	var r rune
	for _, c := range p.data[p.pos : p.pos+4] {
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	p.pos += 4
	return r, true
}

// escaped finishes a string that has an escape or a byte beyond ASCII.
func (p *parser) escaped(start int) (string, bool) {
	out := append(make([]byte, 0, len(p.data[start:p.pos])+32), p.data[start:p.pos]...)
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		switch {
		case c == '"':
			p.pos++
			return string(out), true
		case c < ' ':
			return "", false
		case c < utf8.RuneSelf && c != '\\':
			out = append(out, c)
			p.pos++
		case c != '\\':
			r, size := utf8.DecodeRune(p.data[p.pos:])
			out = utf8.AppendRune(out, r)
			p.pos += size
		default:
			if p.pos++; p.pos == len(p.data) {
				return "", false
			}
			c = p.data[p.pos]
			p.pos++
			switch c {
			case '"', '\\', '/':
				out = append(out, c)
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'u':
				r, ok := p.hex()
				if !ok {
					return "", false
				}
				if utf16.IsSurrogate(r) {
					// A pair is one character, and half of one is unreadable.
					paired := utf8.RuneError
					if at := p.pos; len(p.data)-at >= 6 && p.data[at] == '\\' && p.data[at+1] == 'u' {
						p.pos += 2
						if low, ok := p.hex(); ok {
							if paired = utf16.DecodeRune(r, low); paired == utf8.RuneError {
								p.pos = at
							}
						} else {
							p.pos = at
						}
					}
					r = paired
				}
				out = utf8.AppendRune(out, r)
			default:
				return "", false
			}
		}
	}
	return "", false
}
