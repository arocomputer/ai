package models

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"aro.computer/ai"
	"aro.computer/ai/internal/fixture"
)

// plain round-trips a value through JSON, so it compares with fixture data.
func plain(t *testing.T, v any) any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

type catalogFixture struct {
	Catalog json.RawMessage
	Find    []struct {
		Name     string
		Model    any
		Rejected bool
	}
	List []struct {
		Filter Filter
		Models []string
	}
	Unsupported []struct {
		Model   string
		Needs   Requirements
		Reasons []string
	}
	Cost []struct {
		Model string
		Usage *ai.Usage
		Cost  *Cost
	}
	Budget []struct {
		Limits   TokenLimits
		Need     TokenNeed
		Budget   any
		Rejected bool
	}
	Invalid []struct {
		Name    string
		Catalog json.RawMessage
	}
	Discover []struct {
		Name, Body string
		Discovery  any
		Rejected   bool
	}
}

func TestPortableCatalog(t *testing.T) {
	var f catalogFixture
	fixture.Load(t, "catalog", &f)
	catalog, err := Parse(f.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	if stored, _ := json.Marshal(catalog); !reflect.DeepEqual(plain(t, json.RawMessage(stored)), plain(t, f.Catalog)) {
		t.Fatal("a catalog must marshal back to its document")
	}
	for _, c := range f.Find {
		model, err := catalog.Find(c.Name)
		if c.Rejected != (err != nil) || !c.Rejected && !reflect.DeepEqual(plain(t, model), c.Model) {
			t.Errorf("find %s: %v %v", c.Name, plain(t, model), err)
		}
	}
	for _, c := range f.List {
		models, err := catalog.List(c.Filter)
		names := []string{}
		for _, m := range models {
			names = append(names, m.Provider+"/"+m.ID)
		}
		if err != nil || !reflect.DeepEqual(names, c.Models) {
			t.Errorf("list %+v: %v %v, want %v", c.Filter, names, err, c.Models)
		}
	}
	for _, c := range f.Unsupported {
		model, _ := catalog.Find(c.Model)
		if reasons, err := model.Unsupported(c.Needs); err != nil || !reflect.DeepEqual(reasons, c.Reasons) {
			t.Errorf("unsupported %s: %v %v, want %v", c.Model, reasons, err, c.Reasons)
		}
	}
	for _, c := range f.Invalid {
		if _, err := Parse(c.Catalog); err == nil {
			t.Error("accepted a catalog with", c.Name)
		}
	}
	close := func(a, b float64) bool { return math.Abs(a-b) <= 1e-12*math.Max(math.Abs(a), math.Abs(b)) }
	for _, c := range f.Cost {
		model, _ := catalog.Find(c.Model)
		reply := ai.Reply{Usage: c.Usage}
		got, ok := model.Cost(reply)
		if ok != (c.Cost != nil) {
			t.Errorf("cost %s %+v: %+v %v", c.Model, c.Usage, got, ok)
		} else if want := c.Cost; ok && !(close(got.Input, want.Input) && close(got.Output, want.Output) &&
			close(got.Cached, want.Cached) && close(got.CacheWrite, want.CacheWrite) && close(got.Total, want.Total)) {
			t.Errorf("cost %s %+v: %+v, want %+v", c.Model, c.Usage, got, *want)
		}
	}
	for _, c := range f.Budget {
		budget, err := c.Limits.Budget(c.Need)
		if c.Rejected != (err != nil) || !c.Rejected && !reflect.DeepEqual(plain(t, budget), c.Budget) {
			t.Errorf("budget %v %v: %v %v, want %v", plain(t, c.Limits), plain(t, c.Need), plain(t, budget), err, c.Budget)
		}
	}
	for _, c := range f.Discover {
		list, err := Discover(t.Context(), ai.Endpoint{BaseURL: "https://example.invalid/v1/", HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.String() != "https://example.invalid/v1/models" || r.Header.Get("Authorization") != "" {
				t.Error(r.Method, r.URL, r.Header)
			}
			return fixture.Reply(200, c.Body, nil), nil
		})}})
		if c.Rejected {
			if code(err) != "invalid_model_list" {
				t.Errorf("discover %s: %v %v", c.Name, list, err)
			}
		} else if err != nil || !reflect.DeepEqual(plain(t, list), c.Discovery) {
			t.Errorf("discover %s: %v %v", c.Name, plain(t, list), err)
		}
	}
}

func TestDiscoveryRefusesUnsafeDestinationsBeforeAKey(t *testing.T) {
	for _, url := range []string{"http://example.invalid", "https://example.invalid/v1?x=1", "https://example.invalid/v1#x", "https://me@example.invalid", " https://example.invalid", ""} {
		_, err := Discover(t.Context(), ai.Endpoint{BaseURL: url, KeyFunc: func(context.Context, bool) (string, error) {
			t.Error("credential lookup for", url)
			return "", nil
		}})
		if err == nil {
			t.Error("accepted", url)
		}
	}
}

func TestDiscoveryRenewsOnceOnTheSameEndpoint(t *testing.T) {
	var seen []string
	_, err := Discover(t.Context(), ai.Endpoint{
		BaseURL: "https://example.invalid/v1",
		KeyFunc: func(_ context.Context, renew bool) (string, error) {
			if renew {
				return "renewed", nil
			}
			return "first", nil
		},
		HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
			seen = append(seen, r.Header.Get("Authorization"))
			return fixture.Reply(401, "private", nil), nil
		})},
	})
	var failure *ai.Error
	if !errors.As(err, &failure) || failure.Status != 401 || strings.Contains(failure.Message, "private") || strings.Join(seen, ",") != "Bearer first,Bearer renewed" {
		t.Fatal(seen, err)
	}
}

func TestDiscoveryBoundsTheBodyAndItsDeadlines(t *testing.T) {
	endpoint := ai.Endpoint{BaseURL: "https://example.invalid/v1", Limits: ai.Limits{Response: 4}, HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		return fixture.Stalled(r, `{"data":`), nil
	})}}
	if _, err := Discover(t.Context(), endpoint); code(err) != "response_limit" {
		t.Fatal(err)
	}
	endpoint.Limits, endpoint.Timeout = ai.Limits{Response: 64}, ai.Timeout{Idle: 20 * time.Millisecond}
	if _, err := Discover(t.Context(), endpoint); code(err) != "idle_timeout" {
		t.Fatal(err)
	}
	endpoint.HTTPClient = &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	endpoint.Timeout = ai.Timeout{FirstByte: 20 * time.Millisecond}
	if _, err := Discover(t.Context(), endpoint); code(err) != "first_byte_timeout" {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Discover(ctx, endpoint); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	endpoint.HTTPClient = &http.Client{Transport: fixture.RoundTrip(func(*http.Request) (*http.Response, error) { return fixture.Reply(200, "\xff", nil), nil })}
	if _, err := Discover(t.Context(), endpoint); code(err) != "invalid_json" {
		t.Fatal(err)
	}
}

func TestAByteOrderMarkDoesNotHideAModelList(t *testing.T) {
	list, err := Discover(t.Context(), ai.Endpoint{BaseURL: "https://example.invalid/v1", HTTPClient: &http.Client{Transport: fixture.RoundTrip(func(*http.Request) (*http.Response, error) {
		return fixture.Reply(200, "\uFEFF"+`{"data":[{"id":"a"}]}`, nil), nil
	})}})
	if err != nil || len(list.Models) != 1 {
		t.Fatal(list, err)
	}
}

func TestLoadFetchesOnlyThePublicSource(t *testing.T) {
	var f catalogFixture
	fixture.Load(t, "catalog", &f)
	status := 200
	client := &http.Client{Transport: fixture.RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != Source || r.Header.Get("Authorization") != "" {
			t.Error(r.URL, r.Header)
		}
		return fixture.Reply(status, string(f.Catalog), nil), nil
	})}
	catalog, err := Load(t.Context(), client)
	if _, missing := catalog.Find("openai/gpt-small"); err != nil || missing != nil {
		t.Fatal(err, missing)
	}
	status = 503
	var failure *ai.Error
	if _, err = Load(t.Context(), client); !errors.As(err, &failure) || failure.Status != 503 || strings.Contains(failure.Message, "gpt") {
		t.Fatal(err)
	}
}

func code(err error) string {
	var failure *ai.Error
	if errors.As(err, &failure) {
		return failure.Code
	}
	return ""
}
