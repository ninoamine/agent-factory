package usage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/domain"
)

var noon = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

type hist struct {
	entries  []history.Entry
	warnings []string
	err      error
}

func (h hist) List(context.Context) ([]history.Entry, []string, error) {
	return h.entries, h.warnings, h.err
}

func n(v int) *int       { return &v }
func n64(v int64) *int64 { return &v }

func entry(model string, age time.Duration, in, out *int) history.Entry {
	return history.Entry{ID: "i", Model: model, Timestamp: noon.Add(-age).Format(time.RFC3339), InputTokens: in, OutputTokens: out, Status: "error"}
}

func limit(unit string, max, window int64) configuration.Limit {
	return configuration.Limit{Unit: unit, Max: &max, WindowSeconds: &window}
}

func config(models ...configuration.ModelEntry) configuration.Config {
	return configuration.Config{Models: &configuration.ModelsFile{
		Providers: map[string]configuration.ProviderEntry{"p": {APIKey: "sk-test-SECRET"}},
		Models:    models,
	}}
}

func model(id string, limits ...configuration.Limit) configuration.ModelEntry {
	return configuration.ModelEntry{ID: id, Provider: "p", Limits: limits}
}

func service(h hist, now *time.Time) *Service {
	return &Service{History: h, Now: func() time.Time { return *now }}
}

func report(t *testing.T, s *Service, cfg configuration.Config) Report {
	t.Helper()
	r, err := s.Command(context.Background(), cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// rows returns the data rows, each joined with "|".
func rows(r Report) []string {
	var out []string
	for _, row := range r.Rows[1:] {
		out = append(out, strings.Join(row, "|"))
	}
	return out
}

func check(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestUSAGE3_USAGE7_USAGE8_SlidingWindow(t *testing.T) { // AC1
	var es []history.Entry
	for _, age := range []time.Duration{time.Hour + time.Second, time.Hour, time.Hour - time.Second, -time.Second} {
		es = append(es, entry("a", age, n(10), n(5)))
	}
	es = append(es, entry("other", time.Second, n(100), n(100)))
	now := noon
	r := report(t, service(hist{entries: es}, &now), config(model("a", limit("tokens", 100, 3600))))
	check(t, rows(r), []string{"a|15 tokens / 1h|100|unknown|unknown"})
	check(t, r.Rows[0], []string{"model", "your use", "limit", "remaining", "status"}) // USAGE-3
}

func TestUSAGE5_USAGE8_RowsPerLimit(t *testing.T) { // AC2
	now := noon
	h := hist{entries: []history.Entry{entry("a", 10*time.Second, nil, nil)}}
	r := report(t, service(h, &now), config(model("a", limit("tokens", 1000000, 3600), limit("requests", 60, 60)), model("b")))
	check(t, rows(r), []string{
		"a|unknown tokens / 1h (+1 call without full token counts)|1M|unknown|unknown",
		"a|1 requests / 1m|60|unknown|unknown",
		"b|0 tokens / 1h|not set|unknown|unknown",
	})
}

func TestUSAGE9_MissingCounts(t *testing.T) { // AC3
	now := noon
	for want, es := range map[string][]history.Entry{
		"22 tokens / 1h (+2 calls without full token counts)": {
			entry("a", 1, n(10), n(5)), entry("a", 2, nil, nil), entry("a", 3, n(7), nil)},
		"unknown tokens / 1h (+1 call without full token counts)": {entry("a", 1, nil, nil)},
		"0 tokens / 1h": nil,
	} {
		r := report(t, service(hist{entries: es}, &now), config(model("a")))
		if got := r.Rows[1][1]; got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func status(t *testing.T, s *Service) string {
	t.Helper()
	return report(t, s, config(model("a"))).Rows[1][4]
}

func TestUSAGE17_Status(t *testing.T) { // AC4, AC5
	now := noon
	s := service(hist{}, &now)
	wait := 40 * time.Second
	step := func(d time.Duration, want string) {
		t.Helper()
		now = noon.Add(d)
		if got := status(t, s); got != want {
			t.Fatalf("after %s: got %q want %q", d, got, want)
		}
	}
	step(0, "unknown")
	s.Report(execution.Observation{Model: "a", At: noon, RateLimited: true, Wait: &wait})
	step(0, "limited, retry in 40s")
	step(39500*time.Millisecond, "limited, retry in 1s")
	step(40*time.Second, "ok")
	s.Report(execution.Observation{Model: "a", At: noon, Success: true})
	s.Report(execution.Observation{Model: "a", At: noon}) // a timeout
	step(0, "ok")
	s.Report(execution.Observation{Model: "a", At: noon, RateLimited: true})
	step(5*time.Minute, "limited 5m ago, retry time unknown")
	s.Report(execution.Observation{Model: "a", At: now, Success: true})
	step(5*time.Minute, "ok")
}

func TestUSAGE14_USAGE15_USAGE16_Remaining(t *testing.T) { // AC6, AC7
	now := noon
	cfg := config(model("a", limit("requests", 60, 60)))
	var es []history.Entry
	for range 15 {
		es = append(es, entry("a", time.Second, n(1), n(1)))
	}
	s := service(hist{entries: es}, &now)
	r := report(t, s, cfg)
	if r.Rows[1][3] != "unknown" || r.Message != "" || strings.Contains(strings.Join(rows(r), " "), "45") {
		t.Fatalf("USAGE-16: %+v", r)
	}
	s.Report(execution.Observation{Model: "a", At: noon, Success: true,
		Limits: execution.RateLimits{Requests: execution.RateLimit{Remaining: n64(49), Limit: n64(60)}}})
	now = noon.Add(12 * time.Second)
	r = report(t, s, cfg)
	if r.Rows[1][3] != "49 of 60 (12s ago)" || r.Message != remainingNote {
		t.Fatalf("%+v", r)
	}
	// A later attempt without headers keeps the value.
	s.Report(execution.Observation{Model: "a", At: now})
	if got := report(t, s, cfg).Rows[1][3]; got != "49 of 60 (12s ago)" {
		t.Fatal(got)
	}
	s.Report(execution.Observation{Model: "a", At: now,
		Limits: execution.RateLimits{Requests: execution.RateLimit{Remaining: n64(49)}}})
	if got := report(t, s, cfg).Rows[1][3]; got != "49 (0s ago)" {
		t.Fatal(got)
	}
}

func TestUSAGE6_ProviderRows(t *testing.T) { // AC8
	now := noon
	var es []history.Entry
	for i := range 7 {
		es = append(es, entry([]string{"a", "b"}[min(i/3, 1)], time.Second, n(1), n(1)))
	}
	cfg := config(model("a"), model("b"))
	cfg.Models.Providers["p"] = configuration.ProviderEntry{Limits: []configuration.Limit{limit("requests", 500, 86400)}}
	cfg.Models.Providers["o"] = configuration.ProviderEntry{Limits: []configuration.Limit{limit("tokens", 5, 60)}}
	got := rows(report(t, service(hist{entries: es}, &now), cfg))
	check(t, got, []string{
		"a|6 tokens / 1h|not set|unknown|unknown",
		"b|8 tokens / 1h|not set|unknown|unknown",
		"o (all models)|0 tokens / 1m|5|unknown|-",
		"p (all models)|7 requests / 1d|500|unknown|-",
	})
}

func TestUSAGE2_USAGE4_ArgumentsAndNoModels(t *testing.T) { // AC10
	s := &Service{History: hist{}}
	if _, err := s.Command(context.Background(), config(model("a")), "all"); err == nil || err.Error() != "usage: /usage" {
		t.Fatal(err)
	}
	r := report(t, s, configuration.Config{})
	if r.Message != "no models configured" || len(r.Rows) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestUSAGE10_USAGE11_Formats(t *testing.T) { // AC11
	for v, want := range map[int64]string{999: "999", 1000: "1k", 1250: "1.2k", 999999: "999.9k", 1000000: "1M"} {
		if got := count(v); got != want {
			t.Errorf("count(%d)=%s", v, got)
		}
	}
	for v, want := range map[int64]string{60: "1m", 90: "90s", 86400: "1d"} {
		if got := windowText(v); got != want {
			t.Errorf("window(%d)=%s", v, got)
		}
	}
}

func TestUSAGE12_HistoryProblems(t *testing.T) { // AC12
	now := noon
	h := hist{warnings: []string{"history.jsonl line 1 skipped: x"}, entries: []history.Entry{
		{Model: "a", Timestamp: "soon"}, entry("a", 1, n(1), n(1))}}
	r := report(t, service(h, &now), config(model("a")))
	if len(r.Warnings) != 2 || r.Rows[1][1] != "2 tokens / 1h" {
		t.Fatalf("%+v", r)
	}
	s := service(hist{err: errors.New("denied")}, &now)
	s.Report(execution.Observation{Model: "a", At: noon, Success: true})
	r = report(t, s, config(model("a", limit("tokens", 7, 60))))
	if len(r.Warnings) != 1 {
		t.Fatal(r.Warnings)
	}
	check(t, rows(r), []string{"a|unknown|7|unknown|ok"})
}

func TestUSAGE13_Reset(t *testing.T) {
	now := noon
	s := service(hist{}, &now)
	s.Report(execution.Observation{Model: "a", At: noon, Success: true})
	s.Reset()
	if got := status(t, s); got != "unknown" {
		t.Fatal(got)
	}
}

func TestUSAGE19_NoKeyOrCost(t *testing.T) { // AC15
	now := noon
	r := report(t, service(hist{}, &now), config(model("a")))
	all := strings.ToLower(strings.Join(rows(r), " "))
	if strings.Contains(all, "secret") || strings.Contains(all, "$") || strings.Contains(all, "cost") {
		t.Fatal(all)
	}
}

type caller struct{ models []string }

func (c *caller) Execute(_ context.Context, m, _ string) (execution.Response, error) {
	c.models = append(c.models, m)
	return execution.Response{}, nil
}
func (c *caller) Executor(string) (execution.Adapter, bool) { return c, true }

type silent struct{}

func (silent) Chunk(string)  {}
func (silent) Final(string)  {}
func (silent) Notice(string) {}
func (silent) Error(string)  {}

func TestUSAGE18_LimitedModelStillCalled(t *testing.T) { // AC14
	now := noon
	cfg := config(model("a", limit("requests", 1, 60)), model("b"))
	s := service(hist{entries: []history.Entry{entry("a", 1, nil, nil), entry("a", 2, nil, nil)}}, &now)
	wait := time.Hour
	s.Report(execution.Observation{Model: "a", At: noon, RateLimited: true, Wait: &wait})
	c := &caller{}
	exec := execution.Service{Providers: c, Usage: s}
	exec.Run(context.Background(), cfg, routing.Decision{Kind: routing.Routed, Command: domain.CmdCode,
		Model: "a", Models: []domain.ModelRef{"a", "b"}, Failover: true, Prompt: "hi"}, silent{})
	if !slices.Equal(c.models, []string{"a"}) {
		t.Fatal(c.models)
	}
}
