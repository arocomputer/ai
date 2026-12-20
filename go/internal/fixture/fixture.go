// Package fixture gives this module's tests the shared fixtures and offline
// transports. It must not import ai, whose own tests use it.
package fixture

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

// Load decodes ../fixtures/name.json at the repository root into dst.
func Load(t testing.TB, name string, dst any) {
	t.Helper()
	data, err := os.ReadFile("../fixtures/" + name + ".json")
	if os.IsNotExist(err) {
		data, err = os.ReadFile("../../fixtures/" + name + ".json")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, dst); err != nil {
		t.Fatal(name, err)
	}
}

// RoundTrip is an http.RoundTripper that answers in process.
type RoundTrip func(*http.Request) (*http.Response, error)

func (f RoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Reply builds a response whose body arrives one byte at a time.
func Reply(status int, body string, headers map[string]string) *http.Response {
	res := &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(iotest.OneByteReader(strings.NewReader(body)))}
	for name, value := range headers {
		res.Header.Set(name, value)
	}
	return res
}

// Stalled is a body that delivers a prefix and then blocks until the request ends.
func Stalled(r *http.Request, prefix string) *http.Response {
	reader, writer := io.Pipe()
	go func() {
		io.WriteString(writer, prefix)
		<-r.Context().Done()
		writer.CloseWithError(r.Context().Err())
	}()
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: reader}
}
