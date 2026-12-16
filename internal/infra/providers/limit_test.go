package providers_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

const limitReason = `provider_failure: "p" stopped at the output limit; raise maxOutputTokens for this model or use a model with a larger context`

// ending writes "Hel" and then ends the stream of one provider type.
func ending(typ, reason string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		switch typ {
		case "anthropic":
			sse(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"Hel"}}`,
				`data: {"type":"message_delta","delta":{"stop_reason":"`+reason+`"}}`, `data: {"type":"message_stop"}`)
		case "openai":
			sse(w, `data: {"choices":[{"delta":{"content":"Hel"}}]}`,
				`data: {"choices":[{"delta":{},"finish_reason":"`+reason+`"}]}`, "data: [DONE]")
		case "ollama":
			nd(w, `{"message":{"content":"Hel"}}`, `{"done":true,"done_reason":"`+reason+`"}`)
		}
	}
}

func retry(err error) bool {
	var e *execution.Error
	return errors.As(err, &e) && e.Retryable
}

func TestPROV39to41OutputLimit(t *testing.T) {
	for typ, reason := range map[string]string{"anthropic": "max_tokens", "openai": "length", "ollama": "length"} {
		t.Run("PROV-39 PROV-40 PROV-41 EXEC-13 "+typ+" limit is a failure (AC21)", func(t *testing.T) {
			srv := newServer(t, ending(typ, reason))
			shown, resp, err := run(t, opts{typ: typ, baseURL: srv.URL}, "hi")
			if err == nil || err.Error() != limitReason || retry(err) {
				t.Fatalf("err = %v, retryable %v", err, retry(err))
			}
			var ee *execution.Error
			if !errors.As(err, &ee) || !ee.OutputLimit { // EXEC-14 (AC8)
				t.Fatal("EXEC-14: the output limit is not reported")
			}
			if shown != "Hel" || resp.Text != "Hel" || len(srv.requests()) != 1 {
				t.Fatalf("shown %q, %d requests", shown, len(srv.requests()))
			}
		})
	}
	for typ, reason := range map[string]string{"anthropic": "end_turn", "openai": "stop", "ollama": "stop"} {
		t.Run("PROV-39 "+typ+" normal ending succeeds (AC22)", func(t *testing.T) {
			srv := newServer(t, ending(typ, reason))
			_, resp, err := run(t, opts{typ: typ, baseURL: srv.URL}, "hi")
			if err != nil || resp.Text != "Hel" {
				t.Fatalf("%q %v", resp.Text, err)
			}
		})
	}
}

func TestPROV43to45OpenAIEnd(t *testing.T) {
	const (
		text  = `data: {"choices":[{"delta":{"content":"Hel"}}]}`
		stop  = `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`
		usage = `data: {"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`
	)
	serve := func(t *testing.T, lines ...string) (execution.Response, error) {
		srv := newServer(t, func(w http.ResponseWriter, _ *http.Request) { sse(w, lines...) })
		_, resp, err := run(t, opts{typ: "openai", baseURL: srv.URL}, "hi")
		return resp, err
	}
	t.Run("PROV-43 a clean close after stop ends the stream (AC23)", func(t *testing.T) {
		if resp, err := serve(t, text, stop); err != nil || resp.Text != "Hel" {
			t.Fatalf("%q %v", resp.Text, err)
		}
	})
	t.Run("PROV-44 usage after the finish reason is kept (AC24)", func(t *testing.T) {
		for _, lines := range [][]string{{text, stop, usage}, {text, stop, usage, "data: [DONE]"}} {
			resp, err := serve(t, lines...)
			if err != nil || n(resp.Usage.Input) != 3 || n(resp.Usage.Output) != 4 || n(resp.Usage.Total) != 7 {
				t.Fatalf("%+v %v", resp.Usage, err)
			}
		}
	})
	t.Run("PROV-43 PROV-45 no stop reason and no DONE ends early (AC25)", func(t *testing.T) {
		for _, reason := range []string{"", `,"finish_reason":null`, `,"finish_reason":""`, `,"finish_reason":"content_filter"`, `,"finish_reason":"error"`} {
			_, err := serve(t, `data: {"choices":[{"delta":{"content":"Hel"}`+reason+`}]}`)
			if err == nil || err.Error() != `provider_failure: "p" stream failed: ended early` || !retry(err) {
				t.Fatalf("%q: %v", reason, err)
			}
		}
	})
	t.Run("PROV-43 a dropped connection is still a failure", func(t *testing.T) {
		srv := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
			sse(w, text, stop)
			panic(http.ErrAbortHandler)
		})
		_, _, err := run(t, opts{typ: "openai", baseURL: srv.URL}, "hi")
		if err == nil || !retry(err) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestPROV42LimitWins(t *testing.T) {
	const length = `data: {"choices":[{"delta":{"content":"Hel"},"finish_reason":"length"}]}`
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"close without DONE": func(w http.ResponseWriter, _ *http.Request) { sse(w, length) },
		"error chunk":        func(w http.ResponseWriter, _ *http.Request) { sse(w, length, `data: {"error":{"message":"boom"}}`) },
		"invalid data":       func(w http.ResponseWriter, _ *http.Request) { sse(w, length, `data: {not json`) },
		"dropped connection": func(w http.ResponseWriter, _ *http.Request) { sse(w, length); panic(http.ErrAbortHandler) },
		"idle timeout":       func(w http.ResponseWriter, r *http.Request) { sse(w, length); <-r.Context().Done() },
	}
	for name, h := range cases {
		t.Run("PROV-42 "+name+" (AC26)", func(t *testing.T) {
			srv := newServer(t, h)
			_, _, err := run(t, opts{typ: "openai", baseURL: srv.URL, timeout: intp(1)}, "hi")
			if err == nil || err.Error() != limitReason || retry(err) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	t.Run("PROV-42 a cancel stays interrupted (AC26)", func(t *testing.T) {
		srv := newServer(t, func(w http.ResponseWriter, r *http.Request) { sse(w, length); <-r.Context().Done() })
		a, _ := adapter(t, opts{typ: "openai", baseURL: srv.URL})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err := a.(execution.Streamer).Stream(ctx, "p/x", "hi", func(string) { cancel() })
		if kindOf(err) != execution.KindInterrupted {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestPROV42LimitWinsAnthropic(t *testing.T) {
	const limit = `data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"close without message_stop": func(w http.ResponseWriter, _ *http.Request) { sse(w, limit) },
		"error event": func(w http.ResponseWriter, _ *http.Request) {
			sse(w, limit, `data: {"type":"error","error":{"message":"boom"}}`)
		},
		"invalid data": func(w http.ResponseWriter, _ *http.Request) { sse(w, limit, `data: {not json`) },
		"idle timeout": func(w http.ResponseWriter, r *http.Request) { sse(w, limit); <-r.Context().Done() },
	}
	for name, h := range cases {
		t.Run("PROV-42 anthropic "+name, func(t *testing.T) {
			srv := newServer(t, h)
			_, _, err := run(t, opts{typ: "anthropic", baseURL: srv.URL, timeout: intp(1)}, "hi")
			if err == nil || err.Error() != limitReason || retry(err) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
