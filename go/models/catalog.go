// Package models finds a model, checks what it supports, plans a token budget
// and estimates what a turn costs.
package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"aro.computer/ai"
	"aro.computer/ai/internal/js"
)

// Source is the public models.dev catalog that Load fetches.
const Source = "https://models.dev/api.json"

// Catalog is a validated models.dev document: providers by ID, each with its
// models by ID. It marshals back to the document it was parsed from, so a
// snapshot can be stored and passed to Parse later. A catalog entry
// never authorizes sending credentials.
type Catalog struct {
	raw       json.RawMessage
	providers []catalogProvider
}

// A route field that is present but empty still overrides its fallback, so
// presence is tracked apart from the value.
type catalogProvider struct {
	id, npm, api string
	hasAPI       bool
	env          []string
	models       []catalogModel
}

type catalogModel struct {
	id, name, npm, api string
	hasNPM, hasAPI     bool
	textOutput         bool
	limits             TokenLimits
	cost               json.RawMessage
	tools, structured  *bool
	reasoning          bool
}

func (c Catalog) MarshalJSON() ([]byte, error) {
	if c.raw == nil {
		return []byte("{}"), nil
	}
	return c.raw, nil
}

// Model is one usable catalog route.
type Model struct {
	Provider string      `json:"provider"`
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Protocol ai.Protocol `json:"protocol"`
	BaseURL  string      `json:"baseURL"`
	// Env lists environment variables that may hold the provider's credential, in order.
	Env []string `json:"env"`
	TokenLimits
	// Prices is the models.dev price object, verbatim. See Cost.
	Prices json.RawMessage `json:"cost,omitempty"`
	// Tools and Structured are nil when the catalog doesn't say.
	Tools      *bool `json:"tools,omitempty"`
	Structured *bool `json:"structured,omitempty"`
	Reasoning  bool  `json:"reasoning"`
}

// fallbackURLs serve models.dev entries that only name the SDK.
var fallbackURLs = map[string]string{
	"@ai-sdk/google":     "https://generativelanguage.googleapis.com/v1beta/openai",
	"@ai-sdk/openai":     "https://api.openai.com/v1",
	"@ai-sdk/anthropic":  "https://api.anthropic.com/v1",
	"@ai-sdk/xai":        "https://api.x.ai/v1",
	"@ai-sdk/mistral":    "https://api.mistral.ai/v1",
	"@ai-sdk/groq":       "https://api.groq.com/openai/v1",
	"@ai-sdk/togetherai": "https://api.together.xyz/v1",
	"@ai-sdk/cerebras":   "https://api.cerebras.ai/v1",
	"@ai-sdk/deepinfra":  "https://api.deepinfra.com/v1/openai",
	"@ai-sdk/perplexity": "https://api.perplexity.ai",
}

var unsupportedSDK = regexp.MustCompile(`^@ai-sdk/(google|google-vertex|azure|amazon-bedrock|gateway)$`)

// Load fetches the public catalog. Pass a stored snapshot to
// Parse instead. A nil client uses the default one.
func Load(ctx context.Context, client *http.Client) (Catalog, error) {
	endpoint := ai.Endpoint{BaseURL: strings.TrimSuffix(Source, "/api.json"), HTTPClient: client, Limits: ai.Limits{Response: 32 << 20}}
	data, err := endpoint.Fetch(ctx, "/api.json", nil)
	if err != nil {
		return Catalog{}, err
	}
	return Parse(data)
}

// keys returns an object's keys in document order.
func keys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var names []string
	if _, err := dec.Token(); err != nil {
		return nil
	}
	for dec.More() {
		key, err := dec.Token()
		var skip json.RawMessage
		if name, ok := key.(string); err == nil && ok && dec.Decode(&skip) == nil {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
			continue
		}
		return nil
	}
	return names
}

func optionalString(v any) (string, bool) {
	if v == js.Undefined {
		return "", true
	}
	s, ok := v.(string)
	return s, ok
}

func optionalBool(v any) (*bool, bool) {
	if v == js.Undefined {
		return nil, true
	}
	b, ok := v.(bool)
	return &b, ok
}

func stringList(v any) ([]string, bool) {
	list, ok := v.([]any)
	out := make([]string, len(list))
	for i, item := range list {
		if out[i], ok = item.(string); !ok {
			return nil, false
		}
	}
	return out, ok
}

// amounts checks that each named field is absent or a non-negative number.
func amounts(v any, integer bool, names ...string) bool {
	if v == js.Undefined {
		return true
	}
	if _, ok := v.(js.Object); !ok {
		return false
	}
	for _, name := range names {
		field := js.At(v, name)
		if field == js.Undefined {
			continue
		}
		number, ok := field.(json.Number)
		f, err := number.Float64()
		if _, whole := js.Int(field); !ok || err != nil || f < 0 || integer && !whole {
			return false
		}
	}
	return true
}

func limit(v any, name string) *int64 {
	if n, ok := js.Int(js.At(v, name)); ok {
		return &n
	}
	return nil
}

// Parse validates a models.dev document from a caller-selected source.
func Parse(data []byte) (Catalog, error) {
	malformed := errors.New("ai: invalid model catalog")
	value, _ := js.Parse(data)
	root, ok := value.(js.Object)
	if !ok {
		return Catalog{}, malformed
	}
	var texts map[string]json.RawMessage
	if json.Unmarshal(data, &texts) != nil {
		return Catalog{}, malformed
	}
	catalog := Catalog{raw: slices.Clone(data)}
	for _, id := range keys(data) {
		p := root[id]
		npm, okNPM := optionalString(js.At(p, "npm"))
		api, okAPI := optionalString(js.At(p, "api"))
		_, okName := js.At(p, "name").(string)
		models, okModels := js.At(p, "models").(js.Object)
		entry := catalogProvider{id: id, npm: npm, api: api, hasAPI: js.At(p, "api") != js.Undefined, env: []string{}}
		okEnv := true
		if env := js.At(p, "env"); env != js.Undefined {
			entry.env, okEnv = stringList(env)
		}
		if js.At(p, "id") != id || !okNPM || !okAPI || !okName || !okModels || !okEnv {
			return Catalog{}, errors.New("ai: invalid catalog provider")
		}
		for _, key := range keys(js.Member(texts[id], "models")) {
			m := models[key]
			bad := errors.New("ai: invalid catalog model")
			name, ok := js.At(m, "name").(string)
			if !ok || js.At(m, "id") != key {
				return Catalog{}, bad
			}
			model := catalogModel{id: key, name: name, textOutput: true}
			var okTools, okStructured, okReasoning bool
			var reasoning *bool
			model.tools, okTools = optionalBool(js.At(m, "tool_call"))
			model.structured, okStructured = optionalBool(js.At(m, "structured_output"))
			reasoning, okReasoning = optionalBool(js.At(m, "reasoning"))
			model.reasoning = reasoning != nil && *reasoning
			if !okTools || !okStructured || !okReasoning {
				return Catalog{}, bad
			}
			if modalities := js.At(m, "modalities"); modalities != js.Undefined {
				if _, ok := modalities.(js.Object); !ok {
					return Catalog{}, bad
				}
				if output := js.At(modalities, "output"); output != js.Undefined {
					kinds, ok := stringList(output)
					if !ok {
						return Catalog{}, bad
					}
					model.textOutput = slices.Contains(kinds, "text")
				}
			}
			if route := js.At(m, "provider"); route != js.Undefined {
				_, isObject := route.(js.Object)
				var okNPM, okAPI bool
				model.npm, okNPM = optionalString(js.At(route, "npm"))
				model.api, okAPI = optionalString(js.At(route, "api"))
				model.hasNPM, model.hasAPI = js.At(route, "npm") != js.Undefined, js.At(route, "api") != js.Undefined
				if !isObject || !okNPM || !okAPI {
					return Catalog{}, bad
				}
			}
			if !amounts(js.At(m, "limit"), true, "context", "input", "output") ||
				!amounts(js.At(m, "cost"), false, "input", "output", "cache_read", "cache_write", "reasoning") {
				return Catalog{}, bad
			}
			model.limits = TokenLimits{limit(js.At(m, "limit"), "context"), limit(js.At(m, "limit"), "input"), limit(js.At(m, "limit"), "output")}
			if cost := js.At(m, "cost"); cost != js.Undefined {
				if model.cost, _ = js.Encode(cost); model.cost == nil {
					return Catalog{}, bad
				}
			}
			entry.models = append(entry.models, model)
		}
		catalog.providers = append(catalog.providers, entry)
	}
	return catalog, nil
}

// resolve returns the route for a model, or false when it needs an SDK or
// endpoint this client doesn't speak.
func (p catalogProvider) resolve(m catalogModel) (Model, bool) {
	npm := p.npm
	if m.hasNPM {
		npm = m.npm
	}
	google := p.id == "google" && npm == "@ai-sdk/google" && m.api == "" && p.api == ""
	api := fallbackURLs[npm]
	if m.hasAPI {
		api = m.api
	} else if p.hasAPI {
		api = p.api
	}
	root := strings.TrimRight(api, "/")
	protocol := ai.ProtocolChat
	switch npm {
	case "@ai-sdk/openai":
		protocol = ai.ProtocolResponses
	case "@ai-sdk/anthropic":
		protocol = ai.ProtocolAnthropic
	}
	if !google && unsupportedSDK.MatchString(npm) || root == "" {
		return Model{}, false
	}
	return Model{Provider: p.id, ID: m.id, Name: m.name, Protocol: protocol, BaseURL: root, Env: p.env,
		TokenLimits: m.limits, Prices: m.cost, Tools: m.tools, Structured: m.structured, Reasoning: m.reasoning}, true
}

// Find resolves "provider/model", including nested model IDs.
func (c Catalog) Find(name string) (Model, error) {
	providerID, modelID, found := strings.Cut(name, "/")
	if !found || providerID == "" || modelID == "" {
		return Model{}, errors.New("ai: expected provider/model")
	}
	for _, p := range c.providers {
		if p.id != providerID {
			continue
		}
		for _, m := range p.models {
			if m.id != modelID {
				continue
			}
			if model, ok := p.resolve(m); ok {
				return model, nil
			}
			return Model{}, errors.New("ai: " + name + " needs an unsupported provider SDK or endpoint")
		}
	}
	return Model{}, errors.New("ai: no model " + name + " in the catalog")
}

// Requirements are what a turn needs from a model. Zero fields ask for nothing.
type Requirements struct {
	Tools, Structured, Reasoning bool
	Context, Input, Output       int64
}

// Filter narrows List to a provider, a protocol and requirements.
type Filter struct {
	Requirements
	Provider string
	Protocol ai.Protocol
}

// List returns the usable text models that meet the filter, in catalog
// order. It sends nothing and selects no credentials.
func (c Catalog) List(filter Filter) ([]Model, error) {
	matches := []Model{}
	for _, p := range c.providers {
		if filter.Provider != "" && p.id != filter.Provider {
			continue
		}
		for _, entry := range p.models {
			model, ok := p.resolve(entry)
			if !entry.textOutput || !ok || filter.Protocol != "" && model.Protocol != filter.Protocol {
				continue
			}
			reasons, err := model.Unsupported(filter.Requirements)
			if err != nil {
				return nil, err
			}
			if len(reasons) == 0 {
				matches = append(matches, model)
			}
		}
	}
	return matches, nil
}

// Unsupported explains each unmet requirement. An empty result means the
// model qualifies. It never picks another provider or route.
func (m Model) Unsupported(needs Requirements) ([]string, error) {
	reasons := []string{}
	for _, feature := range []struct {
		name string
		need bool
		has  *bool
	}{{"tools", needs.Tools, m.Tools}, {"structured", needs.Structured, m.Structured}, {"reasoning", needs.Reasoning, &m.Reasoning}} {
		switch {
		case !feature.need || feature.has != nil && *feature.has:
		case feature.has == nil:
			reasons = append(reasons, feature.name+" unknown")
		default:
			reasons = append(reasons, feature.name+" unsupported")
		}
	}
	if needs.Input < 0 || needs.Context < 0 || needs.Output < 0 || needs.Input > js.MaxSafe || needs.Context > js.MaxSafe ||
		needs.Output > js.MaxSafe || needs.Input+needs.Output > js.MaxSafe {
		return nil, errors.New("ai: invalid token requirement")
	}
	below := func(name string, limit, requested int64) string {
		return name + " limit " + strconv.FormatInt(limit, 10) + " below " + strconv.FormatInt(requested, 10)
	}
	if needs.Input > 0 && m.Input != nil && *m.Input < needs.Input {
		reasons = append(reasons, below("input", *m.Input, needs.Input))
	}
	for _, bound := range []struct {
		name      string
		limit     *int64
		requested int64
	}{{"context", m.Context, max(needs.Input+needs.Output, needs.Context)}, {"output", m.Output, needs.Output}} {
		switch {
		case bound.requested == 0:
		case bound.limit == nil || *bound.limit == 0:
			reasons = append(reasons, bound.name+" limit unknown")
		case *bound.limit < bound.requested:
			reasons = append(reasons, below(bound.name, *bound.limit, bound.requested))
		}
	}
	return reasons, nil
}
