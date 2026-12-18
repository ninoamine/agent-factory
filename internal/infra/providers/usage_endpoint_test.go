package providers

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/usage"
)

func usageBase(url, key string) *base {
	return newBase("a", url, key, 300*time.Second, "1.0", nil, http.DefaultTransport)
}

func spec(items string, fields map[string]string) configuration.UsageSpec {
	m := configuration.UsageMapping{Fields: fields}
	if items != "" {
		m.Items = &items
	}
	return configuration.UsageSpec{Path: "/u", Mappings: []configuration.UsageMapping{m}}
}

var used = map[string]string{"tokensUsed": "tokens.used"}

func server(t *testing.T, h http.HandlerFunc) *httptest.Server {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func get(t *testing.T, h http.HandlerFunc, s configuration.UsageSpec) (usage.EndpointData, error) {
	t.Helper()
	b := usageBase(server(t, h).URL, "")
	return b.fetchUsage(context.Background(), s, func(*http.Request) {})
}

func body(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, s) }
}

func TestPROV48_Request(t *testing.T) { // AC30
	var got *http.Request
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		if b, _ := io.ReadAll(r.Body); len(b) != 0 {
			t.Error("has a body")
		}
		_, _ = io.WriteString(w, `{}`)
	})
	for _, typ := range []string{"anthropic", "openai", "ollama"} {
		for _, key := range []string{"k", ""} {
			r := NewRegistry()
			r.Version = "1.0"
			r.Configure(configuration.Config{Models: &configuration.ModelsFile{Providers: map[string]configuration.ProviderEntry{
				"a": {Type: typ, BaseURL: srv.URL + "/api/v1", APIKey: key}}}})
			s := spec("", used)
			s.Path = "/v1/usage?period=day"
			if _, err := r.FetchUsage(context.Background(), "a", s); err != nil {
				t.Fatal(err)
			}
			wantAuth, wantKey := "Bearer "+key, ""
			if typ == "anthropic" {
				wantAuth, wantKey = "", key
			}
			if key == "" {
				wantAuth = ""
			}
			if got.Method != "GET" || got.URL.String() != "/v1/usage?period=day" || got.Header.Get("User-Agent") != "agent-factory/1.0" ||
				got.Header.Get("Authorization") != wantAuth || got.Header.Get("x-api-key") != wantKey ||
				(typ == "anthropic") != (got.Header.Get("anthropic-version") != "") {
				t.Errorf("%s %q: %s %s %v", typ, key, got.Method, got.URL, got.Header)
			}
		}
	}
}

func TestPROV48_PROV51_StatusAndRedirect(t *testing.T) { // AC31
	var other atomic.Int32
	second := server(t, func(http.ResponseWriter, *http.Request) { other.Add(1) })
	_, err := get(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL, http.StatusFound)
	}, spec("", used))
	if err == nil || err.Error() != "HTTP 302 (redirects are not followed)" || other.Load() != 0 {
		t.Fatal(err, other.Load())
	}
	for code, want := range map[int]string{401: "HTTP 401", 404: "HTTP 404", 429: "HTTP 429", 500: "HTTP 500"} {
		var calls atomic.Int32
		_, err := get(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(code)
			_, _ = io.WriteString(w, "BODYTEXT")
		}, spec("", used))
		if err == nil || err.Error() != want || calls.Load() != 1 {
			t.Errorf("%d: %v", code, err)
		}
	}
	b := usageBase("http://127.0.0.1:1", "")
	if _, err := b.fetchUsage(context.Background(), spec("", used), func(*http.Request) {}); err == nil ||
		!strings.HasPrefix(err.Error(), "cannot read it: ") {
		t.Error(err)
	}
}

func TestPROV51_BadLocation(t *testing.T) {
	for _, loc := range []string{"http://[bad", "%zz-HEADERTEXT"} {
		for _, code := range []int{301, 302, 307, 308} {
			_, err := get(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", loc)
				w.WriteHeader(code)
			}, spec("", used))
			if want := fmt.Sprintf("HTTP %d (redirects are not followed)", code); err == nil || err.Error() != want {
				t.Errorf("%q: %v", loc, err)
			}
		}
	}
}

func TestPROV49_TimeLimitAndCancel(t *testing.T) { // AC32
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	silent := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}
	trickle := func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			_, _ = io.WriteString(w, " ")
			w.(http.Flusher).Flush()
			time.Sleep(10 * time.Millisecond)
		}
	}
	for _, h := range []http.HandlerFunc{silent, trickle} {
		b := usageBase(server(t, h).URL, "") // timeoutSeconds is 300 and changes nothing
		b.usageLimit = 100 * time.Millisecond
		_, err := b.fetchUsage(context.Background(), spec("", used), func(*http.Request) {})
		if err == nil || err.Error() != "no complete answer within 10s" {
			t.Fatal(err)
		}
	}
	gone := make(chan struct{})
	b := usageBase(server(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(gone)
	}).URL, "")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := b.fetchUsage(ctx, spec("", used), func(*http.Request) {}); err != context.Canceled {
		t.Fatal(err)
	}
	select {
	case <-gone:
	case <-time.After(2 * time.Second):
		t.Fatal("connection not closed")
	}
}

func TestPROV50_PROV51_BodySizeAndJSON(t *testing.T) { // AC33
	exact := `{}` + strings.Repeat(" ", maxUsageBody-2)
	if _, err := get(t, body(exact), spec("", used)); err != nil {
		t.Fatal(err)
	}
	zipped := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		_, _ = io.WriteString(z, exact+" ")
		_ = z.Close()
	}
	for _, h := range []http.HandlerFunc{body(exact + " "), zipped} {
		if _, err := get(t, h, spec("", used)); err == nil || err.Error() != "answer larger than 1 MiB" {
			t.Error(err)
		}
	}
	for _, bad := range []string{`{"a":`, "", "<html>", "{} {}"} {
		if _, err := get(t, body(bad), spec("", used)); err == nil || err.Error() != "answer is not valid JSON" {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func readOne(t *testing.T, field, doc string) usage.Value {
	t.Helper()
	d, err := get(t, body(`{"v":`+doc+`}`), spec("", map[string]string{field: "v"}))
	if err != nil {
		t.Fatal(err)
	}
	return d.Mappings[0].Items[0][field]
}

func TestPROV52_ValueTypes(t *testing.T) { // AC34
	for doc, want := range map[string]int64{"0": 0, "12": 12, "1.2e3": 1200, "9223372036854775807": 9223372036854775807,
		"9223372036854775807.0": 9223372036854775807, "9007199254740993.0": 9007199254740993, "-0.0": 0} {
		if v := readOne(t, "tokensUsed", doc); v.State != usage.Present || v.Count != want {
			t.Errorf("%s: %+v", doc, v)
		}
	}
	for _, doc := range []string{"-1", "1.5", `"12"`, "true", "{}", "1e30", "9223372036854775808",
		"0.99999999999999999999", "4503599627370497.5", "1e-400", "1e999999999"} {
		if v := readOne(t, "tokensUsed", doc); v.State != usage.WrongType {
			t.Errorf("%s: %+v", doc, v)
		}
	}
	if v := readOne(t, "tokensUsed", "null"); v.State != usage.Missing {
		t.Error(v)
	}
	if v := readOne(t, "model", `""`); v.State != usage.WrongType {
		t.Error(v)
	}
	for doc, want := range map[string]usage.ValueState{`{"tokens":5}`: usage.WrongType, `{}`: usage.Missing} {
		d, _ := get(t, body(doc), spec("", used))
		if got := d.Mappings[0].Items[0]["tokensUsed"].State; got != want {
			t.Errorf("%s: %v", doc, got)
		}
	}
}

func TestPROV52_ResetTimes(t *testing.T) { // AC35
	want := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	for _, doc := range []string{`"2026-12-18T14:00:00Z"`, `"2026-12-18T15:00:00+01:00"`, "1797602400"} {
		if v := readOne(t, "resetAt", doc); v.State != usage.Present || !v.Time.Equal(want) {
			t.Errorf("%s: %+v", doc, v)
		}
	}
	for _, doc := range []string{`"tomorrow"`, `"1797602400"`, "1797602400000"} {
		if v := readOne(t, "resetAt", doc); v.State != usage.WrongType {
			t.Errorf("%s: %+v", doc, v)
		}
	}
}

func TestPROV53_Items(t *testing.T) { // AC36
	count := func(items, doc string) int {
		d, err := get(t, body(doc), spec(items, used))
		if err != nil {
			t.Fatal(err)
		}
		return len(d.Mappings[0].Items)
	}
	for _, c := range []struct {
		items, doc string
		want       int
	}{{"data.rows", `{"data":{"rows":[{},{}]}}`, 2}, {"", `[{},{}]`, 2}, {"", `{}`, 1}, {"data", `{"data":[]}`, 0}} {
		if got := count(c.items, c.doc); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
	d, _ := get(t, body(`[5]`), spec("", used))
	if d.Mappings[0].Items[0]["tokensUsed"].State != usage.WrongType {
		t.Error("a non-object element has wrong-type values")
	}
	s := spec("data", used)
	if _, err := get(t, body(`{"data":5}`), s); err == nil || err.Error() != "no list at mappings[0].items" {
		t.Fatal(err)
	}
	other := "rows"
	s.Mappings = append(s.Mappings, configuration.UsageMapping{Items: &other, Fields: used})
	d, err := get(t, body(`{"data":5,"rows":[]}`), s)
	if err != nil || d.Mappings[0].Found || !d.Mappings[1].Found {
		t.Fatal(d, err)
	}
}
