package sdd

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
)

// heldCall is one provider call waiting for the test to answer it.
type heldCall struct {
	part, model string
	ctx         context.Context
	reply       chan step
}

func (c heldCall) answer(st step) { c.reply <- st }

// held is a fake adapter whose calls block until the test answers them.
type held struct {
	mu                        sync.Mutex
	inflight, peak, cancelled int
	calls                     chan heldCall
}

func (a *held) Execute(ctx context.Context, model, prompt string) (execution.Response, error) {
	c := heldCall{model: model, ctx: ctx, reply: make(chan step, 1)}
	for _, p := range validateParts {
		if strings.Contains(prompt, "You validate one part of a feature spec: "+p+".") {
			c.part = p
		}
	}
	a.mu.Lock()
	a.inflight++
	a.peak = max(a.peak, a.inflight)
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.inflight--
		a.mu.Unlock()
	}()
	a.calls <- c
	select {
	case st := <-c.reply:
		return execution.Response{Text: st.text}, st.err
	case <-ctx.Done():
		a.mu.Lock()
		a.cancelled++
		a.mu.Unlock()
		return execution.Response{}, ctx.Err()
	}
}

// next returns the next n calls by part.
func (a *held) next(t *testing.T, n int) map[string]heldCall {
	t.Helper()
	got := map[string]heldCall{}
	for range n {
		select {
		case c := <-a.calls:
			got[c.part] = c
		case <-time.After(5 * time.Second):
			t.Fatalf("expected %d calls, got %v", n, got)
		}
	}
	return got
}

// none checks that no further call starts, giving the run time to act.
func (a *held) none(t *testing.T) {
	t.Helper()
	select {
	case c := <-a.calls:
		t.Fatalf("unexpected call of %s on %s", c.part, c.model)
	case <-time.After(50 * time.Millisecond):
	}
}

func (e *env) parallel(max string, models ...string) {
	e.cfg.Strategies.SDDMaxParallel = json.RawMessage(max)
	if len(models) > 0 {
		e.cfg.Strategies.Commands["/reason"] = configuration.CommandAssignment{Enabled: true, Failover: true, Models: models}
	}
}

func parallelEnv(t *testing.T, max string, models ...string) (*env, *held) {
	t.Helper()
	e := newEnv(t)
	e.partialProject("draft")
	a := &held{calls: make(chan heldCall, 16)}
	e.svc.Runner = execution.Service{Providers: resolver{a}, History: &history.Service{Store: e.hist}}
	e.parallel(max, models...)
	return e, a
}

type finished struct {
	r   Reply
	err error
}

func (e *env) start(ctx context.Context) chan finished {
	done := make(chan finished, 1)
	go func() {
		r, err := e.svc.Run(ctx, auto, e.out)
		done <- finished{r, err}
	}()
	return done
}

func wait(t *testing.T, done chan finished) Reply {
	t.Helper()
	select {
	case f := <-done:
		if f.err != nil {
			t.Fatal(f.err)
		}
		return f.r
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end")
		return Reply{}
	}
}

func (e *env) histLines(t *testing.T, n int) {
	t.Helper()
	for range 500 {
		b, _ := e.hist.Read(context.Background())
		if strings.Count(string(b), "\n") >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("history lines missing")
}

var (
	errRules500 = &execution.Error{Kind: execution.KindProviderFailure, Failure: execution.FailureServer, Err: errHTTP.Err}
	errLimited  = func() error {
		d := 5 * time.Second
		return &execution.Error{Kind: execution.KindProviderFailure, Failure: execution.FailureRateLimit, Wait: &d, Err: errHTTP.Err}
	}
)

func answered(part string) step { return step{text: "answer of " + part + "\n" + pass} }

func TestSDD188_MaxOneIsUnchanged(t *testing.T) { // AC177
	for name, c := range map[string]struct {
		failover bool
		steps    []step
	}{
		"retry":  {false, []step{{err: errStream}}},
		"switch": {true, []step{{err: errRules500}}},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(max string) string {
				e, a := stagedEnv(t, "draft", c.steps...)
				var models []string
				if c.failover {
					models = []string{"m-reason", "m-fast"}
				}
				e.parallel(max, models...)
				r := e.auto(t)
				h := regexp.MustCompile(`"(id|timestamp)":"[^"]*",?`).ReplaceAllString(string(e.hist.data), "")
				return strings.Join([]string{a.asked(), strings.Join(a.models, " "), e.out.String(), joined(r), r.Prompt, r.Next, h}, "|")
			}
			if absent, one := run(""), run("1"); absent != one || strings.Contains(one, "result:") {
				t.Fatalf("%s\n---\n%s", absent, one)
			}
		})
	}
}

func TestSDD189_Concurrency(t *testing.T) { // AC178
	t.Run("three at once", func(t *testing.T) {
		e, a := parallelEnv(t, "3")
		done := e.start(context.Background())
		calls := a.next(t, 3)
		if a.peak != 3 {
			t.Fatal(a.peak)
		}
		for p, c := range calls {
			c.answer(answered(p))
		}
		wait(t, done)
	})
	t.Run("never more than two, retry included", func(t *testing.T) {
		e, a := parallelEnv(t, "2")
		done := e.start(context.Background())
		calls := a.next(t, 2)
		a.none(t)
		calls["rules"].answer(step{err: errStream})
		retry := a.next(t, 1)
		a.none(t)
		calls["acceptance"].answer(answered("acceptance"))
		last := a.next(t, 1)
		retry["rules"].answer(answered("rules"))
		last["consistency"].answer(answered("consistency"))
		if r := wait(t, done); !r.Waiting || a.peak != 2 {
			t.Fatal(a.peak, joined(r))
		}
		if !strings.Contains(e.out.String(), "rules, attempt 2/2\n") {
			t.Fatal(e.out.String())
		}
	})
}

func TestSDD192_SDD193_BlocksInPartOrder(t *testing.T) { // AC179
	e, a := parallelEnv(t, "3")
	done := e.start(context.Background())
	calls := a.next(t, 3)
	for i, p := range []string{"consistency", "acceptance", "rules"} {
		calls[p].answer(answered(p))
		e.histLines(t, i+1)
	}
	r := wait(t, done)
	out := e.out.String()
	at := -1
	for _, s := range []string{"rules result:", "answer of rules", "── spec-validate AUTH rules: PASS", "acceptance result:",
		"answer of acceptance", "── spec-validate AUTH acceptance: PASS", "consistency result:", "answer of consistency"} {
		i := strings.Index(out, s)
		if i <= at || strings.Count(out, s) != 1 {
			t.Fatalf("%q out of order:\n%s", s, out)
		}
		at = i
	}
	if !r.Waiting || r.Next != "" || !strings.Contains(r.Summary[0], "consistency: PASS") || strings.Contains(out, "consistency: PASS") {
		t.Fatalf("%+v\n%s", r, out)
	}
	if r, _ = e.answer("yes"); r.Next != "next: /sdd implement AUTH" {
		t.Fatal(r.Next)
	}
}

func TestSDD191_FailoverSpread(t *testing.T) { // AC180 AC181
	models := func(calls map[string]heldCall) string {
		var s []string
		for _, p := range validateParts {
			if c, found := calls[p]; found {
				s = append(s, c.model)
			}
		}
		return strings.Join(s, " ")
	}
	finish := func(calls map[string]heldCall) {
		for p, c := range calls {
			c.answer(answered(p))
		}
	}
	t.Run("parts start by their number", func(t *testing.T) {
		e, a := parallelEnv(t, "3", "m-reason", "m-fast")
		done := e.start(context.Background())
		calls := a.next(t, 3)
		if got := models(calls); got != "m-reason m-fast m-reason" {
			t.Fatal(got)
		}
		finish(calls)
		wait(t, done)
	})
	t.Run("a skipped part keeps the numbers", func(t *testing.T) {
		e, a := parallelEnv(t, "3", "m-reason", "m-fast")
		e.svc.record(partialKey("spec-validate", "AUTH"), e.svc.inputFingerprint("specs/features/auth.md", false, nil), []string{"rules"}, true, nil)
		done := e.start(context.Background())
		calls := a.next(t, 2)
		if got := models(calls); got != "m-fast m-reason" {
			t.Fatal(got)
		}
		finish(calls)
		wait(t, done)
	})
	t.Run("without failover the first model", func(t *testing.T) {
		e, a := parallelEnv(t, "3")
		e.cfg.Strategies.Commands["/reason"] = configuration.CommandAssignment{Enabled: true, Models: []string{"m-reason", "m-fast"}}
		done := e.start(context.Background())
		calls := a.next(t, 3)
		if got := models(calls); got != "m-reason m-reason m-reason" {
			t.Fatal(got)
		}
		finish(calls)
		wait(t, done)
	})
	t.Run("the list wraps around, one turn each", func(t *testing.T) {
		e, a := parallelEnv(t, "3", "m-reason", "m-fast")
		done := e.start(context.Background())
		calls := a.next(t, 3)
		calls["acceptance"].answer(step{err: errRules500})
		second := a.next(t, 1)["acceptance"]
		if second.model != "m-reason" {
			t.Fatal(second.model)
		}
		second.answer(step{err: errRules500})
		a.none(t)
		calls["rules"].answer(answered("rules"))
		calls["consistency"].answer(answered("consistency"))
		r := wait(t, done)
		out := e.out.String()
		if !strings.Contains(out, "acceptance: switching to m-reason: m-fast failed: ") || r.Next != "next: /sdd "+auto ||
			!strings.Contains(out, "part acceptance failed") {
			t.Fatal(r.Next, out)
		}
	})
}

func TestSDD194_AFailedPartStopsNewParts(t *testing.T) { // AC182
	e, a := parallelEnv(t, "2")
	done := e.start(context.Background())
	calls := a.next(t, 2)
	calls["acceptance"].answer(step{err: errStream})
	a.next(t, 1)["acceptance"].answer(step{err: errStream})
	a.none(t)
	calls["rules"].answer(answered("rules"))
	r := wait(t, done)
	if r.Next != "next: /sdd "+auto || r.Waiting {
		t.Fatalf("%+v", r)
	}
	if s := e.status("spec-validate AUTH status"); !strings.Contains(s, "rules: passed") || strings.Count(s, "not run") != 2 {
		t.Fatal(s)
	}
	done = e.start(context.Background())
	calls = a.next(t, 2)
	calls["acceptance"].answer(answered("acceptance"))
	calls["consistency"].answer(answered("consistency"))
	if r := wait(t, done); !r.Waiting {
		t.Fatalf("%+v", r)
	}
}

func TestSDD194_SDD195_FailVerdictWinsAndStartedPartsRetry(t *testing.T) { // AC183
	e, a := parallelEnv(t, "3")
	done := e.start(context.Background())
	calls := a.next(t, 3)
	calls["acceptance"].answer(step{text: fail})
	a.none(t)
	calls["rules"].answer(step{err: errStream})
	a.next(t, 1)["rules"].answer(answered("rules"))
	calls["consistency"].answer(answered("consistency"))
	r := wait(t, done)
	if r.Next != "next: /sdd spec AUTH <change>" || strings.Count(joined(r)+e.out.String(), "next:") != 0 {
		t.Fatalf("%+v", r)
	}
	s := e.status("spec-validate AUTH status")
	if !strings.Contains(s, "rules: passed") || !strings.Contains(s, "acceptance: failed") || !strings.Contains(s, "consistency: passed") {
		t.Fatal(s)
	}
}

func TestSDD195_FailVerdictBeatsAFailedCall(t *testing.T) {
	e, a := parallelEnv(t, "3")
	done := e.start(context.Background())
	calls := a.next(t, 3)
	calls["rules"].answer(step{err: errHTTP})
	calls["acceptance"].answer(step{text: fail})
	calls["consistency"].answer(answered("consistency"))
	if r := wait(t, done); r.Next != "next: /sdd spec AUTH <change>" {
		t.Fatalf("%+v", r)
	}
}

func TestSDD188_NoStrategiesFileIsRefused(t *testing.T) {
	e, a := parallelEnv(t, "3")
	e.cfg.Strategies = nil
	if _, err := e.run(auto); err == nil {
		t.Fatal("not refused")
	}
	a.none(t)
}

// onRecord runs then after a history record is written.
type onRecord struct {
	execution.Recorder
	then func()
}

func (o onRecord) Record(ctx context.Context, r execution.Record) error {
	err := o.Recorder.Record(ctx, r)
	o.then()
	return err
}

// A part held behind rules has its block shown only after Ctrl+C.
func TestSDD194_SDD196_FailedPartShownAfterCtrlC(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		failed bool
	}{
		"a part that failed by itself": {errHTTP, true},
		"a retry stopped by Ctrl+C":    {errStream, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, a := parallelEnv(t, "3")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if !c.failed { // Ctrl+C lands between the failed call and its retry
				svc := e.svc.Runner.(execution.Service)
				svc.History = onRecord{svc.History, cancel}
				e.svc.Runner = svc
			}
			done := e.start(ctx)
			calls := a.next(t, 3)
			calls["acceptance"].answer(step{err: c.err})
			if c.failed {
				e.histLines(t, 1)
				cancel()
			}
			wait(t, done)
			if got := strings.Contains(e.out.String(), "part acceptance failed"); got != c.failed {
				t.Fatal(e.out.String())
			}
		})
	}
}

func TestSDD189_AWaitingPartKeepsItsSlot(t *testing.T) { // AC178
	e, a := parallelEnv(t, "2", "m-reason", "m-fast")
	waiting, release := make(chan struct{}, 1), make(chan struct{})
	svc := e.svc.Runner.(execution.Service)
	svc.Sleep = func(context.Context, time.Duration) error {
		waiting <- struct{}{}
		<-release
		return nil
	}
	e.svc.Runner = svc
	done := e.start(context.Background())
	calls := a.next(t, 2)
	calls["rules"].answer(step{err: errLimited()})
	<-waiting
	a.none(t)
	close(release)
	retry := a.next(t, 1)
	retry["rules"].answer(answered("rules"))
	calls["acceptance"].answer(answered("acceptance"))
	a.next(t, 1)["consistency"].answer(answered("consistency"))
	if r := wait(t, done); !r.Waiting {
		t.Fatalf("%+v", r)
	}
}

type brokenHistory struct{}

func (brokenHistory) Record(context.Context, execution.Record) error { return errors.New("disk full") }

func TestSDD192_HistoryWarningsNameTheirPart(t *testing.T) {
	e, a := parallelEnv(t, "3")
	svc := e.svc.Runner.(execution.Service)
	svc.History = brokenHistory{}
	e.svc.Runner = svc
	done := e.start(context.Background())
	for p, c := range a.next(t, 3) {
		c.answer(answered(p))
	}
	wait(t, done)
	for _, p := range validateParts {
		if !strings.Contains(e.out.String(), "ERR "+p+": could not save history") {
			t.Fatal(p, e.out.String())
		}
	}
}

// streaming sends a first line before the call is answered.
type streaming struct{ *held }

func (s streaming) Stream(ctx context.Context, model, prompt string, on func(string)) (execution.Response, error) {
	on("early text\n")
	r, err := s.Execute(ctx, model, prompt)
	on(r.Text)
	return r, err
}

func TestSDD193_StreamedAnswersAreHeld(t *testing.T) {
	e, a := parallelEnv(t, "3")
	e.svc.Runner = execution.Service{Providers: resolver{streaming{a}}, History: &history.Service{Store: e.hist}}
	done := e.start(context.Background())
	calls := a.next(t, 3)
	if strings.Contains(e.out.String(), "early text") {
		t.Fatal(e.out.String())
	}
	for p, c := range calls {
		c.answer(answered(p))
	}
	wait(t, done)
	if n := strings.Count(e.out.String(), "early text"); n != 3 {
		t.Fatal(n, e.out.String())
	}
}

func TestSDD195_DependencyProblemPicksTheNextLine(t *testing.T) {
	e, a := parallelEnv(t, "3")
	e.write("specs/index.md", strings.Replace(e.read("specs/index.md"), "\n| AUTH", "\n| DEP | features/dep.md | ready | V1 | none | src/d |\n| AUTH", 1))
	e.write("specs/features/dep.md", featureText("DEP", "ready", "src/d"))
	e.write("specs/features/auth.md", strings.Replace(e.read("specs/features/auth.md"), "depends_on: []", "depends_on: [DEP]", 1))
	done := e.start(context.Background())
	calls := a.next(t, 3)
	calls["rules"].answer(step{text: fail}) // an own problem, earlier in part order
	calls["acceptance"].answer(step{text: strings.Replace(fail, "AUTH-1 is", "[DEP] DEP-1 is", 1)})
	calls["consistency"].answer(answered("consistency"))
	if r := wait(t, done); r.Next != "next: /sdd spec DEP <change>" {
		t.Fatal(r.Next)
	}
}

// cancelOn cancels the run when a line is shown.
type cancelOn struct {
	*recOut
	line   string
	cancel func()
}

func (o cancelOn) Notice(t string) {
	o.recOut.Notice(t)
	if t == o.line {
		o.cancel()
	}
}

func TestSDD83_SDD194_SDD195_RejectedAnswer(t *testing.T) {
	bad := "=== DECISIONS ===\nx\n=== END DECISIONS ===\nVERDICT: pass\n"
	for _, limit := range []string{"1", "3"} {
		t.Run("SDD-83 sddMaxParallel "+limit, func(t *testing.T) {
			e, a := parallelEnv(t, limit)
			done := e.start(context.Background())
			if limit == "1" {
				a.next(t, 1)["rules"].answer(step{text: bad})
			} else {
				calls := a.next(t, 3)
				calls["rules"].answer(step{text: bad})
				calls["acceptance"].answer(answered("acceptance"))
				calls["consistency"].answer(answered("consistency"))
			}
			var f finished
			select {
			case f = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the run did not end")
			}
			shown := e.out.String() + strings.Join(f.r.Summary, "\n")
			if !strings.Contains(shown, "rules: REJECTED ") || strings.Contains(shown, "rules: PASS") || f.r.Next != "next: /sdd "+auto {
				t.Fatalf("%+v\n%s", f, shown)
			}
			if limit == "3" { // the other parts still pass and are kept
				s := e.status("spec-validate AUTH status")
				if !strings.Contains(shown, "consistency: PASS ") || !strings.Contains(s, "rules: not run") || !strings.Contains(s, "acceptance: passed") {
					t.Fatal(shown, s)
				}
			}
		})
	}
}

func TestSDD196_CtrlCAfterEveryPartPassed(t *testing.T) {
	e, a := parallelEnv(t, "3")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan finished, 1)
	go func() {
		r, err := e.svc.Run(ctx, auto, cancelOn{e.out, "consistency result:", cancel})
		done <- finished{r, err}
	}()
	for p, c := range a.next(t, 3) {
		c.answer(answered(p))
	}
	if r := wait(t, done); !r.Waiting || ctx.Err() == nil {
		t.Fatalf("%+v", r)
	}
}

func TestSDD196_CtrlC(t *testing.T) { // AC184
	t.Run("running calls are cancelled, ended parts stay", func(t *testing.T) {
		e, a := parallelEnv(t, "3")
		ctx, cancel := context.WithCancel(context.Background())
		done := e.start(ctx)
		calls := a.next(t, 3)
		calls["consistency"].answer(answered("consistency"))
		e.histLines(t, 1)
		cancel()
		r := wait(t, done)
		e.histLines(t, 3)
		a.none(t)
		out := e.out.String()
		if r.Next != "next: /sdd "+auto || !strings.Contains(out, "answer of consistency") || strings.Contains(out, "failed") {
			t.Fatal(r.Next, out)
		}
		if h := string(e.hist.data); strings.Count(h, "\n") != 3 || strings.Count(h, `"status":"interrupted"`) != 2 {
			t.Fatal(h)
		}
		for range 100 { // the abandoned calls see their context cancelled
			a.mu.Lock()
			n := a.cancelled
			a.mu.Unlock()
			if n == 2 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.cancelled != 2 {
			t.Fatal(a.cancelled)
		}
	})
	t.Run("waits start no call", func(t *testing.T) {
		e, a := parallelEnv(t, "2", "m-reason", "m-fast")
		waiting := make(chan struct{}, 2)
		svc := e.svc.Runner.(execution.Service)
		svc.Sleep = func(ctx context.Context, _ time.Duration) error {
			waiting <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
		e.svc.Runner = svc
		ctx, cancel := context.WithCancel(context.Background())
		done := e.start(ctx)
		for _, c := range a.next(t, 2) {
			c.answer(step{err: errLimited()})
		}
		<-waiting
		<-waiting
		cancel()
		r := wait(t, done)
		a.none(t)
		if r.Next != "next: /sdd "+auto || !strings.Contains(e.out.String(), "acceptance: rate limited: waiting 5s") {
			t.Fatal(r.Next, e.out.String())
		}
	})
}

func TestSDD197_FileChanged(t *testing.T) { // AC185
	for name, models := range map[string][]string{"retry": nil, "switch": {"m-reason", "m-fast"}} {
		t.Run(name, func(t *testing.T) {
			e, a := parallelEnv(t, "2", models...)
			index := e.read("specs/index.md")
			done := e.start(context.Background())
			calls := a.next(t, 2)
			edited := e.read("specs/features/auth.md") + "\n- AUTH-3 new\n"
			e.write("specs/features/auth.md", edited)
			if models == nil {
				calls["rules"].answer(step{err: errStream})
			} else {
				calls["rules"].answer(step{err: errRules500})
			}
			calls["acceptance"].answer(answered("acceptance"))
			r := wait(t, done)
			a.none(t)
			out := e.out.String()
			if r.Waiting || r.Next != "next: /sdd "+auto || strings.Count(out, changedMsg) != 1 || strings.Contains(out, "switching") ||
				strings.Contains(out, "attempt 2/2") || !strings.Contains(out, "answer of acceptance") {
				t.Fatal(r.Next, out)
			}
			if e.read("specs/features/auth.md") != edited || e.read("specs/index.md") != index {
				t.Fatal("a file was written")
			}
			if len(e.svc.partial) != 0 {
				t.Fatal("a result was kept")
			}
		})
	}
}

func TestSDD188_SDD190_OtherRunsAndSizeCap(t *testing.T) { // AC186
	for _, args := range []string{"spec-validate AUTH", "spec-validate AUTH rules", "spec-review AUTH", "implement AUTH", "spec-staged a pipeline"} {
		t.Run(args+" makes one call at a time", func(t *testing.T) {
			e, a := parallelEnv(t, "3")
			e.partialProject("ready")
			done := make(chan finished, 1)
			go func() {
				r, err := e.svc.Run(context.Background(), args, e.out)
				done <- finished{r, err}
			}()
			calls := a.next(t, 1)
			a.none(t)
			for _, c := range calls {
				c.answer(step{err: errAuth})
			}
			<-done
			if strings.Contains(e.out.String(), "result:") {
				t.Fatal(e.out.String())
			}
		})
	}
	t.Run("over the cap refuses with no call", func(t *testing.T) {
		e, a := parallelEnv(t, "3")
		e.write("specs/features/auth.md", e.read("specs/features/auth.md")+strings.Repeat("x", SizeCap))
		r, err := e.run(auto)
		if err == nil || r.Next != "next: /sdd" {
			t.Fatalf("%v %+v", err, r)
		}
		a.none(t)
	})
}

func TestSDD198_LastResultInPartOrder(t *testing.T) { // AC187
	e, a := parallelEnv(t, "3")
	e.vars["EDITOR"] = "ed"
	done := e.start(context.Background())
	calls := a.next(t, 3)
	for i, p := range []string{"consistency", "rules", "acceptance"} {
		calls[p].answer(answered(p))
		e.histLines(t, i+1)
	}
	wait(t, done)
	e.answer("no")
	if _, err := e.run("last"); err != nil {
		t.Fatal(err)
	}
	if got := e.editor.got; !strings.Contains(got, "answer of consistency") || strings.Contains(got, "answer of acceptance") {
		t.Fatal(got)
	}
}
