package providers_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

func TestPROV47_RateLimitHeaders(t *testing.T) { // AC28
	openaiH := map[string]string{"x-ratelimit-remaining-requests": "49", "x-ratelimit-limit-requests": "60"}
	anthropicH := map[string]string{"anthropic-ratelimit-requests-remaining": "49", "anthropic-ratelimit-requests-limit": "60"}
	bodies := map[string]func(http.ResponseWriter){
		"openai": func(w http.ResponseWriter) { sse(w, `data: [DONE]`) },
		"anthropic": func(w http.ResponseWriter) {
			sse(w, `data: {"type":"message_stop"}`)
		},
		"ollama": func(w http.ResponseWriter) { nd(w, `{"done":true}`) },
	}
	call := func(t *testing.T, typ string, headers map[string]string, code int) (execution.RateLimits, error) {
		t.Helper()
		srv := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
			for k, v := range headers {
				w.Header().Set(k, v)
			}
			if code != 200 {
				w.WriteHeader(code)
				return
			}
			bodies[typ](w)
		})
		a, _ := adapter(t, opts{typ: typ, baseURL: srv.URL})
		var got execution.RateLimits
		ctx := execution.WithHeaders(context.Background(), func(l execution.RateLimits) { got = l })
		_, err := a.(execution.Streamer).Stream(ctx, "p/x", "hi", func(string) {})
		return got, err
	}
	for typ, h := range map[string]map[string]string{"openai": openaiH, "anthropic": anthropicH} {
		for _, code := range []int{200, 429} {
			l, _ := call(t, typ, h, code)
			r := l.Requests
			if r.Remaining == nil || *r.Remaining != 49 || r.Limit == nil || *r.Limit != 60 || l.Tokens != (execution.RateLimit{}) {
				t.Fatalf("%s %d: %+v", typ, code, l)
			}
		}
	}
	for _, bad := range []string{"", "many", "-1"} {
		l, err := call(t, "openai", map[string]string{"x-ratelimit-remaining-requests": bad}, 200)
		if err != nil || l != (execution.RateLimits{}) {
			t.Fatalf("%q: %+v %v", bad, l, err)
		}
	}
	if l, err := call(t, "ollama", openaiH, 200); err != nil || l != (execution.RateLimits{}) {
		t.Fatalf("ollama: %+v %v", l, err)
	}
}

func TestPROV47_PROV46_ReportedBeforeASlowBody(t *testing.T) { // AC29
	const stall = 1500 * time.Millisecond
	for _, typ := range []string{"anthropic", "openai", "ollama"} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			srv := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", time.Now().Add(5*time.Second).UTC().Format(http.TimeFormat))
				w.WriteHeader(429)
				w.(http.Flusher).Flush()
				time.Sleep(stall)
			})
			a, _ := adapter(t, opts{typ: typ, baseURL: srv.URL})
			start := time.Now()
			var reported time.Duration
			ctx := execution.WithHeaders(context.Background(), func(execution.RateLimits) { reported = time.Since(start) })
			_, err := a.(execution.Streamer).Stream(ctx, "p/x", "hi", func(string) {})
			if reported == 0 || reported >= stall {
				t.Fatalf("headers reported after %s", reported)
			}
			// The date is 4s to 5s ahead; read after the body it would be under 3.5s.
			var e *execution.Error
			if !errors.As(err, &e) || e.Wait == nil || *e.Wait < 3750*time.Millisecond {
				t.Fatalf("wait %+v", e)
			}
		})
	}
}
