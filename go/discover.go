package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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
func Discover(ctx context.Context, endpoint Endpoint) (Discovery, error) {
	if blank(endpoint.BaseURL) || endpoint.BaseURL != trim(endpoint.BaseURL) {
		return Discovery{}, errors.New("ai: a base URL is required without surrounding whitespace")
	}
	root := strings.TrimRight(endpoint.BaseURL, "/")
	target, err := trustedURL(root+"/models", endpoint.Key == "" && endpoint.KeyFunc == nil)
	if err != nil {
		return Discovery{}, err
	}
	if endpoint.FirstByteTimeout < 0 || endpoint.IdleTimeout < 0 {
		return Discovery{}, errors.New("ai: timeouts must be positive")
	}
	limits := endpoint.Limits
	if limits.Response == 0 {
		limits.Response = 4 << 20
	}
	if limits, err = limits.resolved(); err != nil {
		return Discovery{}, err
	}
	if _, bounded := ctx.Deadline(); !bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := &clock{cancel: cancel}
	defer timer.clear()
	if err := ctx.Err(); err != nil {
		return Discovery{}, err
	}
	client := http.Client{}
	if endpoint.HTTPClient != nil {
		client = *endpoint.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for attempt := 0; ; attempt++ {
		if err := cause(ctx); err != nil {
			return Discovery{}, err
		}
		key := endpoint.Key
		if endpoint.KeyFunc != nil {
			if key, err = supply(ctx, endpoint.KeyFunc, attempt > 0); err != nil {
				return Discovery{}, err
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/models", nil)
		if err != nil {
			return Discovery{}, err
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", first(endpoint.UserAgent, "arocomputer-ai"))
		if key != "" {
			request.Header.Set("Authorization", "Bearer "+key)
		}
		timer.start(endpoint.FirstByteTimeout, "first_byte")
		res, err := client.Do(request)
		if err != nil {
			if stopped := cause(ctx); stopped != nil {
				return Discovery{}, stopped
			}
			return Discovery{}, &Error{Message: "cannot reach " + target.Host}
		}
		if res.StatusCode < 200 || res.StatusCode > 299 {
			res.Body.Close()
			timer.clear()
			if res.StatusCode == http.StatusUnauthorized && attempt == 0 && endpoint.KeyFunc != nil {
				continue
			}
			return Discovery{}, &Error{Message: "Model discovery failed with HTTP " + strconv.Itoa(res.StatusCode), Status: res.StatusCode}
		}
		var stats Diagnostics
		data, err := io.ReadAll(&counted{ctx: ctx, body: res.Body, limits: limits, stats: &stats, clock: timer, idle: endpoint.IdleTimeout})
		res.Body.Close()
		if err != nil {
			var failure *Error
			if errors.As(err, &failure) && failure.Code == "response_limit" {
				failure.Message = "Document byte limit exceeded"
			}
			return Discovery{}, err
		}
		data = bytes.TrimPrefix(data, []byte("\uFEFF"))
		if !utf8.Valid(data) || !json.Valid(data) {
			return Discovery{}, &Error{Message: "Invalid document JSON", Status: res.StatusCode, Code: "invalid_json"}
		}
		list, err := readModels(data)
		if err != nil {
			return Discovery{}, &Error{Message: "Invalid model list", Status: res.StatusCode, Code: "invalid_model_list"}
		}
		list.BaseURL = root
		return list, nil
	}
}

// readModels validates a model list: unique non-blank IDs and well-formed limits.
func readModels(data []byte) (Discovery, error) {
	malformed := errors.New("invalid model list")
	value, _ := parseValue(data)
	entries, ok := at(value, "data").([]any)
	var raw []json.RawMessage
	list := Discovery{Source: "server", Models: []DiscoveredModel{}}
	if _, isObject := value.(obj); !isObject || !ok || json.Unmarshal(member(data, "data"), &raw) != nil ||
		json.Unmarshal(data, &list.Reported) != nil || len(raw) != len(entries) {
		return Discovery{}, malformed
	}
	delete(list.Reported, "data")
	ids := map[string]bool{}
	for i, entry := range entries {
		id, ok := at(entry, "id").(string)
		if _, isObject := entry.(obj); !isObject || !ok || blank(id) || ids[id] {
			return Discovery{}, malformed
		}
		ids[id] = true
		model := DiscoveredModel{ID: id, Reported: raw[i]}
		if reported := at(entry, "limit"); reported != undef {
			if _, ok := reported.(obj); !ok {
				return Discovery{}, malformed
			}
			for name, field := range map[string]**int64{"context": &model.Context, "input": &model.Input, "output": &model.Output} {
				if v := at(reported, name); v != undef {
					n, ok := safeInt(v)
					if !ok || n < 0 {
						return Discovery{}, malformed
					}
					*field = &n
				}
			}
		}
		// llama.cpp reports the window in use as n_ctx. Its n_ctx_train is not a limit.
		if window := at(at(entry, "meta"), "n_ctx"); model.Context == nil && window != undef {
			n, ok := safeInt(window)
			if !ok || n < 0 {
				return Discovery{}, malformed
			}
			model.Context = &n
		}
		list.Models = append(list.Models, model)
	}
	return list, nil
}
