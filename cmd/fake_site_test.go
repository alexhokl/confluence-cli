package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/fatih/color"
	"github.com/spf13/viper"

	"github.com/alexhokl/confluence-cli/swagger"
)

// fakeSite is a fake Confluence site. Tests register a handler per
// "METHOD /path", where the path is relative to the site (the /wiki base),
// e.g. "GET /api/v2/pages/123" or "DELETE /rest/api/space/KEY", and read
// back the requests made.
type fakeSite struct {
	t        *testing.T
	server   *httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests []siteRequest
}

// siteRequest is a request received by fakeSite.
type siteRequest struct {
	Key   string // "METHOD /path"
	Query string
	Body  string
	User  string // basic authentication user name
	Pass  string // basic authentication password
}

// useFakeSite points every API call of the commands at a fake Confluence
// site and sets the credentials in viper, for the duration of the test.
func useFakeSite(t *testing.T) *fakeSite {
	t.Helper()
	f := &fakeSite{t: t, handlers: map[string]http.HandlerFunc{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)

	original := siteURL
	siteURL = f.server.URL
	t.Cleanup(func() { siteURL = original })

	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("email", "user@example.com")
	viper.Set("api_key", "secret")
	viper.Set("organization", "example")
	return f
}

// handle registers a handler for "METHOD /path".
func (f *fakeSite) handle(pattern string, handler http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[pattern] = handler
}

// handleJSON registers a handler answering "METHOD /path" with HTTP 200 and
// a JSON body.
func (f *fakeSite) handleJSON(pattern, body string) {
	f.handleStatus(pattern, http.StatusOK, body)
}

// handleStatus registers a handler answering "METHOD /path" with the given
// status and JSON body.
func (f *fakeSite) handleStatus(pattern string, status int, body string) {
	f.handle(pattern, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	})
}

// handleError registers a handler answering "METHOD /path" with HTTP 500.
func (f *fakeSite) handleError(pattern string) {
	f.handleStatus(pattern, http.StatusInternalServerError, `{"errors":[{"title":"boom"}]}`)
}

func (f *fakeSite) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	key := r.Method + " " + r.URL.Path
	user, pass, _ := r.BasicAuth()

	f.mu.Lock()
	f.requests = append(f.requests, siteRequest{Key: key, Query: r.URL.RawQuery, Body: string(body), User: user, Pass: pass})
	handler, ok := f.handlers[key]
	f.mu.Unlock()

	if !ok {
		f.t.Errorf("unexpected request %s?%s", key, r.URL.RawQuery)
		http.Error(w, `{"errors":[{"title":"not found"}]}`, http.StatusNotFound)
		return
	}
	handler(w, r)
}

// requestsTo returns the requests received for "METHOD /path".
func (f *fakeSite) requestsTo(key string) []siteRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []siteRequest
	for _, r := range f.requests {
		if r.Key == key {
			out = append(out, r)
		}
	}
	return out
}

// lastRequestTo returns the last request received for "METHOD /path",
// failing the test if there was none.
func (f *fakeSite) lastRequestTo(key string) siteRequest {
	f.t.Helper()
	requests := f.requestsTo(key)
	if len(requests) == 0 {
		f.mu.Lock()
		defer f.mu.Unlock()
		var keys []string
		for _, r := range f.requests {
			keys = append(keys, r.Key)
		}
		f.t.Fatalf("no request to %s; requests: %v", key, keys)
	}
	return requests[len(requests)-1]
}

// decodeBody decodes the JSON object body of a request.
func decodeBody(t *testing.T, r siteRequest) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
		t.Fatalf("body of %s is not a JSON object: %v (%q)", r.Key, err, r.Body)
	}
	return body
}

// captureOutput returns what fn writes to os.Stdout, including what it
// prints with github.com/fatih/color, and the error fn returns. Colours are
// turned off through noColor, which the print functions apply.
func captureOutput(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}
	originalStdout, originalOutput, originalNoColor, originalFlag := os.Stdout, color.Output, color.NoColor, noColor
	os.Stdout, color.Output, color.NoColor, noColor = w, w, true, true
	defer func() {
		os.Stdout, color.Output, color.NoColor, noColor = originalStdout, originalOutput, originalNoColor, originalFlag
	}()

	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()

	errFn := fn()
	_ = w.Close()
	return <-done, errFn
}

// assertContains fails the test for each of wants missing from out.
func assertContains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
}

// assertErrorContains fails the test unless err is not nil and its message
// contains want.
func assertErrorContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want an error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to contain %q", err, want)
	}
}

// restore saves the value pointed to by p and restores it when the test
// finishes, so tests can set the package-level command options freely.
func restore[T any](t *testing.T, p *T) {
	t.Helper()
	saved := *p
	t.Cleanup(func() { *p = saved })
}

// writeJSON writes body as a JSON response.
func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprint(w, body)
}

// useViperOrganization resets viper with the given organization for the
// duration of the test.
func useViperOrganization(t *testing.T, org string) {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("organization", org)
}

// basicAuthContext returns a context carrying the basic authentication of
// the credentials set by useFakeSite.
func basicAuthContext() context.Context {
	return context.WithValue(context.Background(), swagger.ContextBasicAuth, swagger.BasicAuth{
		UserName: viper.GetString("email"),
		Password: viper.GetString("api_key"),
	})
}
