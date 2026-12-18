package usage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
)

type endpoints struct {
	mu    sync.Mutex
	calls []string
	fetch func(ctx context.Context, provider string) (EndpointData, error)
}

func (e *endpoints) FetchUsage(ctx context.Context, p string, _ configuration.UsageSpec) (EndpointData, error) {
	e.mu.Lock()
	e.calls = append(e.calls, p)
	e.mu.Unlock()
	return e.fetch(ctx, p)
}

func num(n int64) Value  { return Value{State: Present, Count: n} }
func txt(s string) Value { return Value{State: Present, Text: s} }
func found(items ...Item) EndpointData {
	return EndpointData{Mappings: []MappingData{{Found: true, Items: items}}}
}

func mapping(fields ...string) configuration.UsageMapping {
	m := configuration.UsageMapping{Fields: map[string]string{}}
	for _, f := range fields {
		m.Fields[f] = f
	}
	return m
}

// cfg has providers a and b, each with a usage block, and one model each.
func epConfig(a, b []configuration.UsageMapping, models ...configuration.ModelEntry) configuration.Config {
	c := configuration.Config{Models: &configuration.ModelsFile{Models: models, Providers: map[string]configuration.ProviderEntry{
		"a": {Usage: &configuration.UsageSpec{Mappings: slices.Clone(a)}, APIKey: "sk-test-SECRET"},
		"b": {Usage: &configuration.UsageSpec{Mappings: b}},
	}}}
	return c
}

func pm(id, provider string) configuration.ModelEntry {
	return configuration.ModelEntry{ID: id, Provider: provider}
}

var both = []configuration.UsageMapping{mapping("model", "tokensUsed", "tokensLimit", "requestsUsed", "requestsLimit")}

func run(t *testing.T, cfg configuration.Config, f func(context.Context, string) (EndpointData, error)) (Report, *endpoints) {
	t.Helper()
	e := &endpoints{fetch: f}
	now := noon
	s := service(hist{}, &now)
	s.Endpoints = e
	return report(t, s, cfg), e
}

func epRows(r Report) []string {
	var out []string
	for i, row := range r.EndpointRows {
		if i > 0 {
			out = append(out, strings.Join(row, "|"))
		}
	}
	return out
}

func static(a, b EndpointData) func(context.Context, string) (EndpointData, error) {
	return func(_ context.Context, p string) (EndpointData, error) {
		if p == "a" {
			return a, nil
		}
		return b, nil
	}
}

func TestUSAGE20_USAGE22_USAGE23_USAGE25_Table(t *testing.T) { // AC16
	cfg := epConfig(both, []configuration.UsageMapping{mapping("tokensUsed", "tokensRemaining")}, pm("x", "a"), pm("y", "b"))
	r, e := run(t, cfg, static(
		found(Item{"model": txt("x"), "tokensUsed": num(1200000), "tokensLimit": num(5000000), "requestsUsed": num(230), "requestsLimit": num(1000)}),
		found(Item{"tokensUsed": num(40000), "tokensRemaining": num(460000)})))
	want := []string{
		"a|x|unknown|tokens|1.2M|5M|unknown|unknown",
		"a|x|unknown|requests|230|1k|unknown|unknown",
		"b|(all models)|unknown|tokens|40k|unknown|460k|unknown",
	}
	slices.Sort(e.calls)
	if !slices.Equal(epRows(r), want) || !slices.Equal(e.calls, []string{"a", "b"}) || r.EndpointTitle != endpointTitle ||
		strings.Join(r.EndpointRows[0], " ") != "provider model window unit used limit remaining resets" {
		t.Fatalf("%q %v %q", epRows(r), e.calls, r.EndpointRows)
	}
	plain := cfg
	plain.Models = &configuration.ModelsFile{Models: cfg.Models.Models, Providers: map[string]configuration.ProviderEntry{}}
	without, _ := run(t, plain, static(found(), found()))
	if len(without.Rows) != len(r.Rows) || without.EndpointRows != nil || without.EndpointTitle != "" {
		t.Fatalf("%+v", without)
	}
	for i := range r.Rows {
		if !slices.Equal(r.Rows[i], without.Rows[i]) {
			t.Fatal("USAGE-22: the main table changed")
		}
	}
	window := "1d"
	cfg.Models.Providers["a"].Usage.Mappings[0].Window = &window
	r, _ = run(t, cfg, static(found(Item{"model": txt("x")}), found()))
	if got := epRows(r); len(got) != 2 || got[0] != "a|x|1d|tokens|unknown|unknown|unknown|unknown" {
		t.Fatalf("USAGE-23, USAGE-25: %q", got)
	}
}

func TestUSAGE20_OnlyWhenNeeded(t *testing.T) { // AC17
	cfg := epConfig(both, both, pm("x", "a"))
	_, e := run(t, cfg, static(found(), found()))
	if !slices.Equal(e.calls, []string{"a"}) {
		t.Fatal(e.calls)
	}
	s := &Service{History: hist{}, Endpoints: e}
	if _, err := s.Command(context.Background(), cfg, "all"); err == nil || len(e.calls) != 1 || s.CallsEndpoints(cfg, "all") {
		t.Fatal(err, e.calls)
	}
	if !s.CallsEndpoints(cfg, "") || s.CallsEndpoints(epConfig(both, both), "") {
		t.Fatal("CallsEndpoints")
	}
}

func TestUSAGE27_UnknownValues(t *testing.T) { // AC18
	cfg := epConfig(both, nil, pm("x", "a"))
	item := Item{"model": txt("x"), "tokensUsed": {State: WrongType}}
	r, _ := run(t, cfg, static(found(item, item), found()))
	want := `usage endpoint of "a": mappings[0].fields.tokensUsed has an unusable value in 2 items, shown as unknown`
	if !slices.Equal(r.Warnings, []string{want}) || epRows(r)[0] != "a|x|unknown|tokens|unknown|unknown|unknown|unknown" {
		t.Fatalf("%q %q", r.Warnings, epRows(r))
	}
}

func TestUSAGE24_USAGE28_ModelMatching(t *testing.T) { // AC19
	s5 := "s-5"
	m1 := configuration.ModelEntry{ID: "or/s", Provider: "a", Model: &s5}
	m2 := configuration.ModelEntry{ID: "or/s2", Provider: "a", Model: &s5}
	cfg := epConfig([]configuration.UsageMapping{mapping("model", "tokensUsed")}, nil, m1, m2)
	r, _ := run(t, cfg, static(found(Item{"model": txt("s-5")}, Item{"model": txt("other-1")}, Item{"model": txt("other-2")}, Item{}), found()))
	got := epRows(r)
	if len(got) != 3 || !strings.HasPrefix(got[0], "a|or/s|") || !strings.HasPrefix(got[1], "a|or/s2|") || !strings.HasPrefix(got[2], "a|unknown|") ||
		!slices.Equal(r.EndpointNotes, []string{`"a": 2 items for models not in models.json not shown`}) {
		t.Fatalf("%q %q", got, r.EndpointNotes)
	}
	r, _ = run(t, cfg, static(found(Item{"model": txt("zz")}), found()))
	if r.EndpointRows != nil || r.EndpointTitle != "" || r.EndpointNotes[0] != `"a": 1 item for models not in models.json not shown` {
		t.Fatalf("%+v", r)
	}
}

func TestUSAGE28_RowCap(t *testing.T) { // AC20
	cfg := epConfig([]configuration.UsageMapping{mapping("tokensUsed")}, nil, pm("x", "a"))
	r, _ := run(t, cfg, static(found(make([]Item, 130)...), found()))
	if len(epRows(r)) != 100 || !slices.Equal(r.EndpointNotes, []string{`"a": 30 more rows not shown`}) {
		t.Fatal(len(epRows(r)), r.EndpointNotes)
	}
}

func TestUSAGE26_USAGE29_ResetsAndNoComputedValues(t *testing.T) { // AC21, AC22
	cfg := epConfig([]configuration.UsageMapping{mapping("tokensUsed", "tokensLimit", "resetAt")}, nil, pm("x", "a"))
	at := func(d time.Duration) Item {
		return Item{"tokensUsed": num(10), "tokensLimit": num(60), "resetAt": {State: Present, Time: noon.Add(d)}}
	}
	r, _ := run(t, cfg, static(found(at(2*time.Hour+59*time.Minute), at(0)), found()))
	want := []string{"a|(all models)|unknown|tokens|10|60|unknown|in 2h", "a|(all models)|unknown|tokens|10|60|unknown|passed"}
	if !slices.Equal(epRows(r), want) {
		t.Fatalf("%q", epRows(r))
	}
}

func TestUSAGE30_Failures(t *testing.T) { // AC23
	cfg := epConfig(both, both, pm("x", "a"), pm("y", "b"))
	for _, reason := range []string{"HTTP 401", "HTTP 404", "HTTP 500", "answer is not valid JSON", "answer larger than 1 MiB", "no complete answer within 10s"} {
		r, _ := run(t, cfg, func(_ context.Context, p string) (EndpointData, error) {
			if p == "a" {
				return EndpointData{}, errors.New(reason)
			}
			return found(Item{"model": txt("y")}), nil
		})
		if !slices.Equal(r.Warnings, []string{`usage endpoint of "a" failed: ` + reason}) || len(r.Rows) != 3 ||
			len(epRows(r)) != 2 || !strings.HasPrefix(epRows(r)[0], "b|y|") {
			t.Fatalf("%s: %q %q", reason, r.Warnings, epRows(r))
		}
	}
}

func TestUSAGE31_Cancel(t *testing.T) { // AC24
	cfg := epConfig(both, both, pm("x", "a"), pm("y", "b"))
	ctx, cancel := context.WithCancel(context.Background())
	answered := make(chan struct{})
	now := noon
	s := service(hist{}, &now)
	s.Endpoints = &endpoints{fetch: func(ctx context.Context, p string) (EndpointData, error) {
		if p == "b" {
			defer close(answered)
			return found(Item{"model": txt("y")}), nil
		}
		<-answered
		cancel()
		<-ctx.Done()
		return EndpointData{}, ctx.Err()
	}}
	r, err := s.Command(ctx, cfg, "")
	if err != nil || len(r.Rows) != 3 || len(epRows(r)) != 2 || !slices.Equal(r.Warnings, []string{`usage endpoint of "a" cancelled`}) {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestUSAGE32_NoResponseText(t *testing.T) { // AC25
	const key = "sk-test-SECRET"
	cfg := epConfig(both, nil, pm("x", "a"))
	r, _ := run(t, cfg, static(found(Item{"model": txt(key), "tokensUsed": {State: WrongType, Text: key}}), found()))
	if all := strings.Join(append(append(r.Warnings, r.EndpointNotes...), epRows(r)...), " "); strings.Contains(all, key) {
		t.Fatal(all)
	}
}

func TestUSAGE33_USAGE13_NoStateChange(t *testing.T) { // AC26
	cfg := epConfig(both, nil, pm("x", "a"))
	now := noon
	s := service(hist{}, &now)
	e := &endpoints{fetch: func(context.Context, string) (EndpointData, error) { return EndpointData{}, errors.New("HTTP 429") }}
	s.Endpoints = e
	s.Report(execution.Observation{Model: "x", Success: true, At: noon})
	for range 2 {
		if r := report(t, s, cfg); r.Rows[1][4] != "ok" || r.Rows[1][3] != "unknown" {
			t.Fatal(r.Rows)
		}
	}
	if len(e.calls) != 2 {
		t.Fatal(e.calls)
	}
}

func TestUSAGE21_ComputedAfterTheCalls(t *testing.T) { // AC27
	cfg := epConfig(both, nil, pm("x", "a"))
	now := noon
	s := service(hist{}, &now)
	wait := 40 * time.Second
	s.Report(execution.Observation{Model: "x", RateLimited: true, Wait: &wait, At: noon})
	s.Endpoints = &endpoints{fetch: func(context.Context, string) (EndpointData, error) {
		now = now.Add(5 * time.Second)
		return found(), nil
	}}
	if r := report(t, s, cfg); r.Rows[1][4] != "limited, retry in 35s" {
		t.Fatal(r.Rows)
	}
}

func TestUSAGE23_OrderAcrossProvidersAndMappings(t *testing.T) {
	w1, w2 := "1m", "1d"
	first, second := mapping("tokensUsed"), mapping("tokensUsed", "requestsUsed")
	first.Window, second.Window = &w1, &w2
	cfg := epConfig([]configuration.UsageMapping{first, second}, []configuration.UsageMapping{mapping("tokensUsed")}, pm("x", "a"), pm("y", "b"))
	two := MappingData{Found: true, Items: []Item{{"tokensUsed": num(1)}, {"tokensUsed": num(2)}}}
	r, _ := run(t, cfg, static(EndpointData{Mappings: []MappingData{two, two}}, found(Item{"tokensUsed": num(3)})))
	var got []string
	for _, row := range r.EndpointRows[1:] {
		got = append(got, strings.Join([]string{row[0], row[2], row[3], row[4]}, " "))
	}
	want := []string{"a 1m tokens 1", "a 1m tokens 2", "a 1d tokens 1", "a 1d requests unknown",
		"a 1d tokens 2", "a 1d requests unknown", "b unknown tokens 3"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}
