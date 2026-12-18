package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

var malformed = errors.New("ai: invalid Responses stream")

// splitLine accepts CR, LF and CRLF, even when CRLF straddles two reads.
func splitLine(data []byte, eof bool) (int, []byte, error) {
	i := bytes.IndexAny(data, "\r\n")
	if i < 0 {
		return 0, nil, nil
	}
	n := i + 1
	if data[i] == '\r' {
		if n == len(data) && !eof {
			return 0, nil, nil
		}
		if n < len(data) && data[n] == '\n' {
			n++
		}
	}
	return n, data[:i], nil
}

func decode(ctx context.Context, body io.Reader, onText func(string)) (Response, error) {
	reader := &io.LimitedReader{R: body, N: maxResponse}
	lines := bufio.NewScanner(reader)
	lines.Buffer(make([]byte, 4096), maxEvent+2)
	lines.Split(splitLine)
	var data bytes.Buffer
	var kind string
	state := stream{pending: make(map[int]*pending), finished: make(map[int]bool)}
	size := 0
	for lines.Scan() {
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		line := lines.Bytes()
		size += len(line) + 1
		if size > maxEvent || !utf8.Valid(line) {
			return Response{}, malformed
		}
		if len(line) > 0 {
			field, value, _ := bytes.Cut(line, []byte(":"))
			value = bytes.TrimPrefix(value, []byte(" "))
			switch string(field) {
			case "event":
				kind = string(value)
			case "data":
				data.Write(value)
				data.WriteByte('\n')
			}
			continue
		}
		if data.Len() != 0 {
			var e event
			if json.Unmarshal(data.Bytes(), &e) != nil {
				return Response{}, malformed
			}
			if e.Type == "" {
				e.Type = kind
			}
			switch e.Type {
			case "response.completed", "response.incomplete":
				return state.complete(e)
			case "error", "response.failed":
				return Response{}, errors.New("ai: provider failed during response")
			default:
				if err := state.add(e, onText); err != nil {
					return Response{}, err
				}
			}
		}
		kind = ""
		size = 0
		data.Reset()
	}
	if err := lines.Err(); err != nil {
		return Response{}, err
	}
	if reader.N == 0 {
		return Response{}, errors.New("ai: response byte limit exceeded")
	}
	return Response{}, io.ErrUnexpectedEOF
}

type event struct {
	Type      string
	Delta     *string
	Item      json.RawMessage
	Index     *int   `json:"output_index"`
	ItemID    string `json:"item_id"`
	Arguments *string
	Response  *envelope
}

type item struct {
	Type, ID, Name, Status, Namespace string
	CallID                            string `json:"call_id"`
	Arguments                         *string
	Encrypted                         string `json:"encrypted_content"`
	Content                           []struct {
		Type string
		Text *string
	}
}

type envelope struct {
	Status, Model string
	Output        json.RawMessage
	Error         *json.RawMessage
	Incomplete    struct{ Reason string } `json:"incomplete_details"`
	Usage         *struct {
		Input   *int64 `json:"input_tokens"`
		Output  *int64 `json:"output_tokens"`
		Details struct {
			Cached int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}
}

type pending struct {
	item          item
	args          strings.Builder
	hasArgs, done bool
}

type stream struct {
	items    []json.RawMessage
	pending  map[int]*pending
	finished map[int]bool
	refused  bool
}

func (s *stream) add(e event, onText func(string)) error {
	index := -1
	if e.Index != nil {
		index = *e.Index
		if index < 0 {
			return malformed
		}
	}
	switch e.Type {
	case "response.output_text.delta":
		if e.Delta == nil {
			return malformed
		}
		if onText != nil && *e.Delta != "" {
			onText(*e.Delta)
		}
	case "response.refusal.delta", "response.refusal.done":
		s.refused = true
	case "response.output_item.added", "response.output_item.done":
		var it item
		if json.Unmarshal(e.Item, &it) != nil || it.Type == "" || s.finished[index] {
			return malformed
		}
		if e.Type == "response.output_item.added" {
			if it.Type != "function_call" {
				return nil
			}
			if index < 0 || s.pending[index] != nil {
				return malformed
			}
			p := &pending{item: it}
			if it.Arguments != nil && *it.Arguments != "" {
				p.args.WriteString(*it.Arguments)
				p.hasArgs = true
			}
			s.pending[index] = p
			return nil
		}
		if p := s.pending[index]; p != nil {
			if it.Type != "function_call" || it.ID != p.item.ID || it.CallID != p.item.CallID || it.Name != p.item.Name || it.Namespace != p.item.Namespace ||
				p.hasArgs && (it.Arguments == nil || p.args.String() != *it.Arguments) {
				return malformed
			}
			delete(s.pending, index)
		}
		if index >= 0 {
			s.finished[index] = true
		}
		s.items = append(s.items, e.Item)
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		p := s.pending[index]
		if p == nil || p.done || e.ItemID != "" && p.item.ID != "" && p.item.ID != e.ItemID {
			return malformed
		}
		if e.Type == "response.function_call_arguments.delta" {
			if e.Delta == nil {
				return malformed
			}
			p.args.WriteString(*e.Delta)
		} else {
			if e.Arguments == nil || p.hasArgs && p.args.String() != *e.Arguments {
				return malformed
			}
			if !p.hasArgs {
				p.args.WriteString(*e.Arguments)
			}
			p.done = true
		}
		p.hasArgs = true
	}
	return nil
}
