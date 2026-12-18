package execution

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/domain"
)

// scripted answers each call with the next step.
type scripted struct {
	steps []scriptStep
	calls []string // "model|prompt"
}

type scriptStep struct {
	chunk string
	err   error
}

func (s *scripted) Execute(ctx context.Context, m, p string) (Response, error) {
	return s.Stream(ctx, m, p, func(string) {})
}

func (s *scripted) Stream(_ context.Context, m, p string, on func(string)) (Response, error) {
	s.calls = append(s.calls, m+"|"+p)
	st := s.steps[0]
	s.steps = s.steps[1:]
	if st.chunk != "" {
		on(st.chunk)
	}
	return Response{Text: st.chunk}, st.err
}

func failure(f Failure, reason string) error {
	return &Error{Kind: KindProviderFailure, Failure: f, Err: errors.New(reason)}
}

func limited(wait time.Duration) error {
	return &Error{Kind: KindProviderFailure, Failure: FailureRateLimit, Wait: &wait, Err: errors.New("rate limited")}
}

func foDec() routing.Decision {
	d := dec("m1")
	d.Models = []domain.ModelRef{"m1", "m2"}
	d.Failover, d.MaxWait = true, 30*time.Second
	return d
}

type run struct {
	a     *scripted
	out   *out
	hist  *history
	waits []time.Duration
	rec   Record
}

func drive(d routing.Decision, steps ...scriptStep) *run {
	r := &run{a: &scripted{steps: steps}, out: &out{}, hist: &history{}}
	s := Service{Providers: resolver{"p1": r.a, "p2": r.a}, History: r.hist,
		Sleep: func(_ context.Context, w time.Duration) error { r.waits = append(r.waits, w); return nil }}
	r.rec = s.Run(context.Background(), cfg(), d, r.out)
	return r
}

func (r *run) models() string {
	var m []string
	for _, c := range r.a.calls {
		name, _, _ := strings.Cut(c, "|")
		m = append(m, name)
	}
	return strings.Join(m, " ")
}

func (r *run) text() string {
	return strings.Join(append(append([]string(nil), r.out.notices...), r.out.errs...), "\n")
}

var ok = scriptStep{chunk: "done"}

func TestEXEC19_EXEC16_WaitsThenRetriesTheSameModel(t *testing.T) { // AC9
	r := drive(foDec(), scriptStep{err: limited(4500 * time.Millisecond)}, ok)
	if r.models() != "m1 m1" || r.a.calls[0] != r.a.calls[1] || len(r.hist.recs) != 2 || len(r.waits) != 1 {
		t.Fatalf("%v %v %v", r.a.calls, r.waits, r.hist.recs)
	}
	if !strings.Contains(r.text(), "rate limited: waiting 5s before retrying m1 (Ctrl+C to cancel)") || r.rec.Status != StatusSuccess {
		t.Fatal(r.text())
	}
}

func TestEXEC19_SecondRateLimitMovesOnWithoutWaiting(t *testing.T) { // AC10
	r := drive(foDec(), scriptStep{err: limited(time.Second)}, scriptStep{err: limited(time.Second)}, ok)
	if r.models() != "m1 m1 m2" || len(r.waits) != 1 || !strings.Contains(r.text(), "model: m2") {
		t.Fatal(r.models(), r.waits, r.text())
	}
}

func TestEXEC19_NoWaitWhenLongMissingOrDisabled(t *testing.T) { // AC11
	off := foDec()
	off.MaxWait = 0
	for name, c := range map[string]struct {
		d   routing.Decision
		err error
	}{
		"long": {foDec(), limited(31 * time.Second)}, "missing": {foDec(), failure(FailureRateLimit, "429")},
		"disabled": {off, limited(0)},
	} {
		r := drive(c.d, scriptStep{err: c.err}, ok)
		if r.models() != "m1 m2" || len(r.waits) != 0 {
			t.Errorf("%s: %s %v", name, r.models(), r.waits)
		}
	}
}

func TestEXEC18_EXEC21_EXEC23_FailoverBeforeText(t *testing.T) { // AC12
	for _, f := range []Failure{FailureServer, FailureTimeout, FailureUnreachable, FailureStream} {
		r := drive(foDec(), scriptStep{err: failure(f, "boom "+secretKey)}, ok)
		if r.models() != "m1 m2" || r.rec.Model != "m2" || r.rec.Status != StatusSuccess {
			t.Fatal(f, r.models(), r.rec)
		}
		if !strings.Contains(r.text(), "switching to m2: m1 failed: boom [redacted]") || strings.Contains(r.text(), secretKey) {
			t.Fatal(r.text())
		}
	}
}

func TestEXEC18_OtherOutcomesEndTheRequest(t *testing.T) { // AC13
	cases := map[string]scriptStep{
		"after text":   {chunk: "Hel", err: failure(FailureStream, "cut")},
		"auth":         {err: &Error{Kind: KindAuth}},
		"unavailable":  {err: &Error{Kind: KindModelUnavailable, Failure: FailureServer}},
		"other http":   {err: failure(FailureNone, "HTTP 400")},
		"output limit": {err: &Error{Kind: KindProviderFailure, OutputLimit: true}},
		"cancel":       {err: &Error{Kind: KindInterrupted}},
	}
	for name, st := range cases {
		if r := drive(foDec(), st); r.models() != "m1" || len(r.hist.recs) != 1 {
			t.Errorf("%s: %s", name, r.models())
		}
	}
}

func TestEXEC22_AllModelsFailed(t *testing.T) { // AC14
	r := drive(foDec(), scriptStep{err: failure(FailureServer, "first 500")}, scriptStep{err: failure(FailureServer, "second 500")})
	if !strings.Contains(r.text(), "all models failed:\nm1: first 500\nm2: second 500") {
		t.Fatal(r.text())
	}
	one := foDec()
	one.Models = one.Models[:1]
	if r := drive(one, scriptStep{err: failure(FailureServer, "x")}); strings.Contains(r.text(), "all models failed") {
		t.Fatal(r.text())
	}
}

func TestEXEC20_CancelDuringWait(t *testing.T) { // AC15
	ctx, cancel := context.WithCancel(context.Background())
	a, o, h := &scripted{steps: []scriptStep{{err: limited(20 * time.Second)}}}, &out{}, &history{}
	time.AfterFunc(20*time.Millisecond, cancel) // the real timer of EXEC-19 is interrupted
	rec := Service{Providers: resolver{"p1": a, "p2": a}, History: h}.Run(ctx, cfg(), foDec(), o)
	if len(a.calls) != 1 || len(h.recs) != 1 || rec.Status != StatusInterrupted || rec.ErrorKind != KindInterrupted {
		t.Fatal(a.calls, h.recs, rec)
	}
	if !strings.Contains(strings.Join(o.errs, "\n"), "error (interrupted): request stopped") {
		t.Fatal(o.errs)
	}
}

func TestEXEC15_WithoutFailoverOneCallAndSameOutput(t *testing.T) { // AC16
	d := foDec()
	d.Failover = false
	r := drive(d, scriptStep{err: limited(5 * time.Second)})
	plain := drive(dec("m1"), scriptStep{err: limited(5 * time.Second)})
	if r.models() != "m1" || len(r.waits) != 0 || r.text() != plain.text() {
		t.Fatal(r.models(), r.text(), plain.text())
	}
}

func TestEXEC17_EXEC24_TypedValuesDecide(t *testing.T) {
	// Error text that reads like a rate limit, with no typed value, changes nothing.
	r := drive(foDec(), scriptStep{err: failure(FailureNone, "HTTP 429 retry after 1")})
	if r.models() != "m1" || len(r.waits) != 0 || r.rec.Retryable {
		t.Fatal(r.models(), r.waits)
	}
}

func TestEXEC24_SameBehaviorWhateverTheProvider(t *testing.T) {
	var shown []string
	for _, providers := range [][2]string{{"p1", "p2"}, {"p2", "p1"}, {"p1", "p1"}} {
		c := cfg()
		c.Models.Models[0].Provider, c.Models.Models[1].Provider = providers[0], providers[1]
		a := &scripted{steps: []scriptStep{{err: limited(time.Second)}, {err: failure(FailureServer, "x")}, ok}}
		o := &out{}
		s := Service{Providers: resolver{"p1": a, "p2": a}, Sleep: func(context.Context, time.Duration) error { return nil }}
		s.Run(context.Background(), c, foDec(), o)
		shown = append(shown, strings.Join(append(o.notices, o.errs...), "\n"))
	}
	if shown[0] != shown[1] || shown[0] != shown[2] {
		t.Fatal(shown)
	}
}

func TestEXEC19_SingleModelWaitsAndRetries(t *testing.T) {
	one := foDec()
	one.Models = one.Models[:1]
	r := drive(one, scriptStep{err: limited(time.Second)}, ok)
	if r.models() != "m1 m1" || len(r.waits) != 1 || r.rec.Status != StatusSuccess {
		t.Fatal(r.models(), r.waits, r.text())
	}
}
