package ai

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

func identity(s string) bool {
	return strings.TrimSpace(s) != "" && strings.IndexFunc(s, unicode.IsControl) < 0
}

func jsonObject(data []byte) bool {
	b := bytes.TrimSpace(data)
	return len(b) > 0 && b[0] == '{' && json.Valid(b)
}

// collect preserves encrypted reasoning for replay and checks the whole batch before returning it.
func collect(items []json.RawMessage, partial bool) (Message, bool, error) {
	msg := Message{Role: "assistant"}
	var text strings.Builder
	refused := false
	ids := map[string]bool{}
	for _, raw := range items {
		var it item
		if json.Unmarshal(raw, &it) != nil || it.Type == "" {
			return Message{}, false, malformed
		}
		if it.Status != "" && it.Status != "completed" && !(partial && it.Status == "incomplete") {
			return Message{}, false, malformed
		}
		switch it.Type {
		case "reasoning":
			if it.Encrypted == "" {
				continue
			}
		case "message":
			if it.Content == nil {
				return Message{}, false, malformed
			}
			for _, part := range it.Content {
				switch part.Type {
				case "refusal":
					refused = true
				case "output_text":
					if part.Text == nil {
						return Message{}, false, malformed
					}
					text.WriteString(*part.Text)
				}
			}
		case "function_call":
			if partial {
				continue
			}
			if !identity(it.Name) || !identity(it.CallID) || ids[it.CallID] || it.Namespace != "" || it.Arguments == nil || !jsonObject([]byte(*it.Arguments)) {
				return Message{}, false, malformed
			}
			ids[it.CallID] = true
			msg.Calls = append(msg.Calls, Call{it.CallID, it.Name, *it.Arguments})
		}
		msg.Native = append(msg.Native, raw)
	}
	msg.Text = text.String()
	return msg, refused, nil
}

func (s *stream) complete(e event) (Response, error) {
	r := e.Response
	if r == nil || r.Error != nil || r.Status != "" && r.Status != "completed" && r.Status != "incomplete" {
		return Response{}, malformed
	}
	partial := e.Type == "response.incomplete" || r.Status == "incomplete"
	if !partial && (len(s.pending) != 0 || r.Incomplete.Reason != "") {
		return Response{}, malformed
	}
	msg, refused, err := collect(s.items, partial)
	if err != nil {
		return Response{}, err
	}
	if r.Output != nil {
		var final []json.RawMessage
		if json.Unmarshal(r.Output, &final) != nil || final == nil {
			return Response{}, malformed
		}
		full, denied, err := collect(final, partial)
		if err != nil || len(s.items) > 0 && !slices.Equal(msg.Calls, full.Calls) {
			return Response{}, malformed
		}
		msg = full
		refused = refused || denied
	}
	result := Response{Outcome: "text", StopReason: "completed", Model: r.Model}
	if partial {
		result.Outcome = "truncated"
		result.StopReason = "incomplete"
	}
	if r.Incomplete.Reason != "" {
		result.StopReason = r.Incomplete.Reason
	}
	if refused || s.refused || result.StopReason == "content_filter" || result.StopReason == "refusal" {
		result.Outcome = "refused"
		result.StopReason = "refusal"
	}
	if result.Outcome != "text" {
		msg.Calls = nil
		msg.Native = nil
	} else if len(msg.Calls) > 0 {
		result.Outcome = "tools"
	}
	if u := r.Usage; u != nil {
		cached := u.Details.Cached
		if cached < 0 || u.Input != nil && *u.Input < cached || u.Output != nil && *u.Output < 0 {
			return Response{}, malformed
		}
		if u.Input != nil && u.Output != nil {
			result.Usage = &Usage{*u.Input, *u.Output, cached}
		}
	}
	result.Message = msg
	return result, nil
}
