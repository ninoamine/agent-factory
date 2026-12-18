package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/metadata"
	"github.com/ninoamine/agent-factory/internal/app/usage"
	"github.com/ninoamine/agent-factory/internal/infra/providers"
	"github.com/ninoamine/agent-factory/internal/infra/storage"
)

type silent struct{}

func (silent) Chunk(string)  {}
func (silent) Final(string)  {}
func (silent) Notice(string) {}
func (silent) Error(string)  {}

// realBackend wires the services as main does, on the files of dir.
func realBackend(dir string) *backend {
	files := storage.Files{}
	hist := &history.Service{Store: storage.HistoryFile{Path: filepath.Join(dir, "history.jsonl"), Writer: storage.Writer{}}}
	registry := providers.NewRegistry()
	limits := &usage.Service{History: hist, Endpoints: registry}
	return &backend{dir: dir, reader: files, registry: registry, usage: limits, history: hist,
		metadata: metadata.Service{Reader: files, Writer: storage.Writer{}, Fetcher: registry},
		exec:     execution.Service{Providers: registry, History: hist, Usage: limits}}
}

// AC17 and AC25 with the real adapters and wiring.
func TestUSAGE20_USAGE32_EndToEnd(t *testing.T) {
	const key = "sk-test-SECRET"
	var calls atomic.Int32
	var reply atomic.Value
	var code atomic.Int32
	code.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/quota" {
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		calls.Add(1)
		w.WriteHeader(int(code.Load()))
		_, _ = io.WriteString(w, reply.Load().(string))
	}))
	defer srv.Close()

	dir := t.TempDir()
	put := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("models.json", `{"providers":{"p":{"type":"openai","baseUrl":"`+srv.URL+`/v1","apiKey":"`+key+`",
		"usage":{"path":"/quota","mappings":[{"fields":{"model":"m","tokensUsed":"u","resetAt":"r"}}]}}},
		"models":[{"id":"p/x","provider":"p"}]}`)
	put("strategies.json", `{"strategy":"cost","commands":{"/code":{"enabled":true,"models":["p/x"]}}}`)

	b := realBackend(dir)
	ctx := context.Background()
	if _, err := b.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	b.Execute(ctx, b.Route("/code hi"), silent{})
	if calls.Load() != 0 || !b.UsageCallsEndpoints("") {
		t.Fatal("startup, refresh or a request called the endpoint", calls.Load())
	}

	for _, c := range []struct {
		status int
		body   string
	}{
		{200, `{"m":"` + key + `","u":"` + key + `","r":"` + key + `"}`},
		{200, `{"m":"x","u":"` + key + `","r":"` + key + `"}`},
		{200, key},
		{401, key},
	} {
		code.Store(int32(c.status))
		reply.Store(c.body)
		r, err := b.Usage(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		all = append(all, r.Warnings...)
		all = append(all, r.EndpointNotes...)
		for _, row := range append(r.Rows, r.EndpointRows...) {
			all = append(all, row...)
		}
		if strings.Contains(strings.Join(all, " "), key) {
			t.Fatalf("%s: %q", c.body, all)
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}

// AC16, AC26 and AC9: two JSON formats, through models.json only.
func TestUSAGE20_USAGE33_TwoFormatsByConfiguration(t *testing.T) {
	var limited atomic.Bool
	var callsA, callsB atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage-a" {
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		callsA.Add(1)
		if limited.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, `{"data": [{"model_id": "x", "tokens": {"used": 1200000, "limit": 5000000}, "requests": {"used": 230, "limit": 1000}}]}`)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/usage-b" {
			callsB.Add(1)
		}
		_, _ = io.WriteString(w, `{"quota": {"spent": 40000, "left": 460000}}`)
	}))
	defer b.Close()

	setup := func(usageA, usageB string) (*backend, string) {
		dir := t.TempDir()
		for name, content := range map[string]string{
			"models.json": `{"providers":{"a":{"type":"openai","baseUrl":"` + a.URL + `/v1"` + usageA + `},"b":{"type":"ollama","baseUrl":"` + b.URL + `"` + usageB + `}},
				"models":[{"id":"a/x","provider":"a","model":"x"},{"id":"b/y","provider":"b"}]}`,
			"strategies.json": `{"strategy":"cost","commands":{"/code":{"enabled":true,"models":["a/x"]}}}`,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		be := realBackend(dir)
		if s, err := be.Load(context.Background()); err != nil || len(s.Problems) != 0 {
			t.Fatal(s.Problems, err)
		}
		return be, dir
	}
	table := func(rows [][]string) string {
		var out []string
		for _, r := range rows {
			out = append(out, strings.Join(r, "|"))
		}
		return strings.Join(out, "\n")
	}
	ctx := context.Background()

	plain, _ := setup("", "")
	without, err := plain.Usage(ctx, "")
	if err != nil || callsA.Load()+callsB.Load() != 0 || without.EndpointRows != nil || plain.UsageCallsEndpoints("") {
		t.Fatalf("AC9: %+v %v", without, err)
	}

	be, dir := setup(
		`,"usage":{"path":"/usage-a","mappings":[{"items":"data","fields":{"model":"model_id","tokensUsed":"tokens.used","tokensLimit":"tokens.limit","requestsUsed":"requests.used","requestsLimit":"requests.limit"}}]}`,
		`,"usage":{"path":"/usage-b","mappings":[{"fields":{"tokensUsed":"quota.spent","tokensRemaining":"quota.left"}}]}`)
	r, err := be.Usage(ctx, "")
	want := `provider|model|window|unit|used|limit|remaining|resets
a|a/x|unknown|tokens|1.2M|5M|unknown|unknown
a|a/x|unknown|requests|230|1k|unknown|unknown
b|(all models)|unknown|tokens|40k|unknown|460k|unknown`
	if err != nil || table(r.EndpointRows) != want || table(r.Rows) != table(without.Rows) || callsA.Load() != 1 || callsB.Load() != 1 {
		t.Fatalf("AC16: %v\n%s\n%s", err, table(r.EndpointRows), table(r.Rows))
	}

	be.Execute(ctx, be.Route("/code hi"), silent{})
	limited.Store(true)
	r, err = be.Usage(ctx, "")
	raw, _ := os.ReadFile(filepath.Join(dir, "history.jsonl"))
	if err != nil || r.Rows[1][3] != "unknown" || r.Rows[1][4] != "ok" || strings.Count(string(raw), "\n") != 1 || callsA.Load() != 2 {
		t.Fatalf("AC26: %v %q history %q", err, r.Rows, raw)
	}
}
