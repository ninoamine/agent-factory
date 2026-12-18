package providers_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

func TestPROV46_TypedFailures(t *testing.T) { // AC27
	typed := func(t *testing.T, typ, url string, timeout *int) *execution.Error {
		t.Helper()
		_, _, err := run(t, opts{typ: typ, baseURL: url, apiKey: "k", timeout: timeout}, "hi")
		var e *execution.Error
		if !errors.As(err, &e) {
			t.Fatalf("no typed error: %v", err)
		}
		return e
	}
	for _, typ := range []string{"anthropic", "openai", "ollama"} {
		status := func(code int, retryAfter string) *execution.Error {
			s := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if retryAfter != "" {
					w.Header().Set("Retry-After", retryAfter)
				}
				w.WriteHeader(code)
			})
			return typed(t, typ, s.URL, nil)
		}
		if e := status(429, "5"); e.Failure != execution.FailureRateLimit || e.Wait == nil || *e.Wait != 5*time.Second || e.Retryable {
			t.Fatal(typ, e)
		}
		date := time.Now().Add(5 * time.Second).UTC().Format(http.TimeFormat)
		if e := status(429, date); e.Wait == nil || *e.Wait < 3*time.Second || *e.Wait > 5*time.Second {
			t.Fatal(typ, "date", e.Wait)
		}
		if e := status(429, "Mon, 02 Jan 2006 15:04:05 GMT"); e.Wait == nil || *e.Wait != 0 {
			t.Fatal(typ, "past date", e.Wait)
		}
		for _, bad := range []string{"", "soon", "-1", "+5"} {
			if e := status(429, bad); e.Wait != nil {
				t.Fatal(typ, bad, *e.Wait)
			}
		}
		if e := status(500, ""); e.Failure != execution.FailureServer {
			t.Fatal(typ, e)
		}
		for _, code := range []int{400, 401, 404} {
			if e := status(code, ""); e.Failure != execution.FailureNone {
				t.Fatal(typ, code, e.Failure)
			}
		}
		if e := typed(t, typ, "http://127.0.0.1:1", nil); e.Failure != execution.FailureUnreachable {
			t.Fatal(typ, e)
		}
		block := make(chan struct{})
		slow := newServer(t, func(w http.ResponseWriter, _ *http.Request) { <-block })
		if e := typed(t, typ, slow.URL, intp(1)); e.Failure != execution.FailureTimeout {
			t.Fatal(typ, e)
		}
		close(block)
		empty := newServer(t, func(w http.ResponseWriter, _ *http.Request) {})
		if e := typed(t, typ, empty.URL, nil); e.Failure != execution.FailureStream {
			t.Fatal(typ, e)
		}
	}
}

func TestPROV46_StalledBodyKeepsTheStatus(t *testing.T) {
	for _, typ := range []string{"anthropic", "openai", "ollama"} {
		for code, want := range map[int]struct {
			kind    execution.ErrorKind
			failure execution.Failure
		}{
			401: {execution.KindAuth, execution.FailureNone},
			404: {execution.KindModelUnavailable, execution.FailureNone},
			429: {execution.KindProviderFailure, execution.FailureRateLimit},
		} {
			block := make(chan struct{})
			s := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(code)
				w.(http.Flusher).Flush()
				<-block
			})
			_, _, err := run(t, opts{typ: typ, baseURL: s.URL, apiKey: "k", timeout: intp(1)}, "hi")
			close(block)
			var e *execution.Error
			if !errors.As(err, &e) || e.Kind != want.kind || e.Failure != want.failure || (code == 429 && e.Wait == nil) {
				t.Errorf("%s %d: %v", typ, code, err)
			}
		}
	}
}
