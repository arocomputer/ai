package models

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"aro.computer/ai"
	"aro.computer/ai/internal/js"
)

// DiscoveredModel is a server's model ID with any limits it advertises.
type DiscoveredModel struct {
	ID string `json:"id"`
	TokenLimits
	// Reported is the server's entry verbatim, including capabilities and
	// limits Ai does not interpret.
	Reported json.RawMessage `json:"reported"`
}

// Discovery is what one server said it serves, apart from catalog metadata.
type Discovery struct {
	// BaseURL is the API root without trailing slashes.
	BaseURL string `json:"baseURL"`
	// Source is always "server": an observation, not catalog metadata.
	Source string            `json:"source"`
	Models []DiscoveredModel `json:"models"`
	// Reported holds the top-level response fields other than data, verbatim.
	Reported map[string]json.RawMessage `json:"reported"`
}

// Discover lists the models at an explicit API root. A KeyFunc is asked to
// renew once on HTTP 401. The response is limited to 4 MiB unless
// Limits.Response says otherwise, and to 30 seconds when ctx has no deadline.
func Discover(ctx context.Context, endpoint ai.Endpoint) (Discovery, error) {
	if js.Blank(endpoint.BaseURL) || endpoint.BaseURL != js.Trim(endpoint.BaseURL) {
		return Discovery{}, errors.New("ai: a BaseURL is required without surrounding whitespace")
	}
	if endpoint.Limits.Response == 0 {
		endpoint.Limits.Response = 4 << 20
	}
	data, err := endpoint.Fetch(ctx, "/models", nil)
	if err != nil {
		return Discovery{}, err
	}
	list, err := readModels(data)
	if err != nil {
		return Discovery{}, &ai.Error{Message: "Invalid model list", Status: 200, Code: "invalid_model_list"}
	}
	list.BaseURL = strings.TrimRight(endpoint.BaseURL, "/")
	return list, nil
}

// readModels validates a model list: unique non-blank IDs and well-formed limits.
func readModels(data []byte) (Discovery, error) {
	malformed := errors.New("invalid model list")
	value, _ := js.Parse(data)
	entries, ok := js.At(value, "data").([]any)
	var raw []json.RawMessage
	list := Discovery{Source: "server", Models: []DiscoveredModel{}}
	if _, isObject := value.(js.Object); !isObject || !ok || json.Unmarshal(js.Member(data, "data"), &raw) != nil ||
		json.Unmarshal(data, &list.Reported) != nil || len(raw) != len(entries) {
		return Discovery{}, malformed
	}
	delete(list.Reported, "data")
	ids := map[string]bool{}
	for i, entry := range entries {
		id, ok := js.At(entry, "id").(string)
		if _, isObject := entry.(js.Object); !isObject || !ok || js.Blank(id) || ids[id] {
			return Discovery{}, malformed
		}
		ids[id] = true
		model := DiscoveredModel{ID: id, Reported: raw[i]}
		if reported := js.At(entry, "limit"); reported != js.Undefined {
			if _, ok := reported.(js.Object); !ok {
				return Discovery{}, malformed
			}
			for name, field := range map[string]**int64{"context": &model.Context, "input": &model.Input, "output": &model.Output} {
				if v := js.At(reported, name); v != js.Undefined {
					n, ok := js.Int(v)
					if !ok || n < 0 {
						return Discovery{}, malformed
					}
					*field = &n
				}
			}
		}
		// llama.cpp reports the window in use as n_ctx. Its n_ctx_train is not a limit.
		if window := js.At(js.At(entry, "meta"), "n_ctx"); model.Context == nil && window != js.Undefined {
			n, ok := js.Int(window)
			if !ok || n < 0 {
				return Discovery{}, malformed
			}
			model.Context = &n
		}
		list.Models = append(list.Models, model)
	}
	return list, nil
}
