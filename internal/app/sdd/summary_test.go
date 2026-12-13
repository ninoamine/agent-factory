package sdd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/app/routing"
)

// chunker streams the given chunks, then fails with err when set. With sent
// set, it then closes it and waits for the user's cancel.
type chunker struct {
	chunks []string
	err    error
	sent   chan struct{}
}

func (c chunker) Execute(ctx context.Context, m, p string) (execution.Response, error) {
	return c.Stream(ctx, m, p, func(string) {})
}

func (c chunker) Stream(ctx context.Context, _, _ string, on func(string)) (execution.Response, error) {
	for _, s := range c.chunks {
		on(s)
	}
	if c.sent != nil {
		close(c.sent)
		<-ctx.Done()
		return execution.Response{}, ctx.Err()
	}
	n3, n2, n5 := 3, 2, 5
	return execution.Response{Text: strings.Join(c.chunks, ""), Usage: execution.Usage{Input: &n3, Output: &n2, Total: &n5}}, c.err
}

// screen concatenates chunks as the TUI does.
type screen struct{ strings.Builder }

func (s *screen) Chunk(t string)  { s.WriteString(t) }
func (s *screen) Final(t string)  { s.WriteString(t) }
func (s *screen) Notice(t string) { s.WriteString("\n" + t + "\n") }
func (s *screen) Error(t string)  { s.WriteString("\nERR " + t + "\n") }

func stream(t *testing.T, args string, err error, chunks ...string) (*env, string, Reply, error) {
	t.Helper()
	e := newEnv(t)
	status := "draft"
	if strings.HasPrefix(args, "spec-review") || strings.HasPrefix(args, "implement") {
		status = "ready"
	}
	e.project(status)
	e.git.diff = "diff --git a/src/auth/login.go b/src/auth/login.go\n"
	e.svc.Runner = execution.Service{Providers: resolver{chunker{chunks: chunks, err: err}}, History: &history.Service{Store: e.hist}}
	out := &screen{}
	r, rerr := e.svc.Run(context.Background(), args, out)
	return e, out.String(), r, rerr
}

func want(t *testing.T, text string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(text[at:], p)
		if i < 0 {
			t.Fatalf("missing (in order) %q in:\n%s", p, text)
		}
		at += i + len(p)
	}
}

func wantNot(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(text, p) {
			t.Fatalf("unexpected %q in:\n%s", p, text)
		}
	}
}

const problems = "=== PROBLEMS ===\n1. no criteria\nnote\n2. unclear rule\n=== END PROBLEMS ===\n"

func fixedAuth() string {
	return block("specs/features/auth.md", featureText("AUTH", "draft", "src/auth")+"- AUTH-2 corrected-line\n")
}

func TestSDD81_InstructionsAskForProblemList(t *testing.T) {
	all := []string{instructions["spec-validate"], instructions["spec-review"], instructions["review"],
		partialInstruction("spec-validate", []string{"rules"}), partialInstruction("spec-review", []string{"AUTH-1"})}
	for _, i := range all {
		want(t, i, "=== PROBLEMS ===", "=== END PROBLEMS ===", "VERDICT:")
	}
	for _, sub := range []string{"roadmap", "spec", "implement"} {
		wantNot(t, instructions[sub], "PROBLEMS")
	}
}

func TestSDD82_ReadProblems(t *testing.T) {
	for text, n := range map[string]int{
		problems: 2, "no block": 0, "=== PROBLEMS ===\n1. x\n": 0,
		"=== PROBLEMS ===\nnone\n=== END PROBLEMS ===":               0,
		problems + "=== PROBLEMS ===\n1. last\n=== END PROBLEMS ===": 1,
		problems + "=== PROBLEMS ===\n1. open":                       0,
	} {
		if got := readProblems(text); len(got) != n {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestSDD83_84_85_87_90_SummaryBeforePrompt(t *testing.T) {
	_, shown, r, err := stream(t, "spec-validate AUTH", nil, "Found.\n"+fixedAuth()+problems+"VERDICT: fail\n")
	if err != nil || !r.Waiting || r.Pass {
		t.Fatalf("%v %+v", err, r)
	}
	want(t, joined(r), "+ - AUTH-2 corrected-line", "── spec-validate AUTH: FAIL ─", "Problems:", "  1. no criteria", "  2. unclear rule",
		"Proposed changes:", "  specs/features/auth.md", strings.Repeat("─", summaryWidth)+"\nWrite these files?")
	wantNot(t, joined(r), "verdict:")
	want(t, shown, "=== FILE: specs/features/auth.md === (content hidden; see the diff)", "VERDICT: fail")
	wantNot(t, shown, "corrected-line", "=== END FILE ===", "verdict:")
}

func TestSDD83_PassUnreadableAndNoMarker(t *testing.T) {
	_, shown, r, _ := stream(t, "spec-validate AUTH", nil, problems+"VERDICT: pass\n")
	want(t, joined(r), "AUTH: PASS")
	wantNot(t, joined(r), "Problems:", "verdict:")
	want(t, shown, "VERDICT: pass")

	_, _, r, _ = stream(t, "spec-review AUTH", nil, "=== PROBLEMS ===\n1. x\n")
	want(t, strings.Join(r.Summary, "\n"), "spec-review AUTH: FAIL", "no VERDICT marker found; counted as fail",
		"Problems: could not be extracted; see the answer above")
}

func TestSDD83_84_PartialReviewAndRejection(t *testing.T) {
	_, _, r, _ := stream(t, "spec-validate AUTH rules", nil, "=== PROBLEMS ===\n1. x\n=== END PROBLEMS ===\nVERDICT: fail\n")
	want(t, strings.Join(r.Summary, "\n"), "── spec-validate AUTH rules: FAIL", "  1. x")
	wantNot(t, strings.Join(r.Summary, "\n"), "Proposed changes:")

	_, _, r, _ = stream(t, "review", nil, problems+"VERDICT: fail\n")
	want(t, joined(r), "review writes nothing")
	want(t, strings.Join(r.Summary, "\n"), "── review: FAIL", "  2. unclear rule")

	_, shown, r, err := stream(t, "spec-validate AUTH", nil, block("README.md", "secret\n")+"VERDICT: fail\n")
	if err == nil || len(r.Summary) == 0 {
		t.Fatalf("a rejection keeps the summary: %v %+v", err, r)
	}
	wantNot(t, shown+joined(r), "secret")
}

func TestSDD86_91_CancelledOrFailedRun(t *testing.T) {
	for _, kind := range []execution.ErrorKind{execution.KindInterrupted, execution.KindProviderFailure} {
		_, shown, r, _ := stream(t, "spec-validate AUTH", &execution.Error{Kind: kind, Err: errors.New("x")},
			"=== FILE: a ===\ns1\ns2\n=== END FILE ===\n=== FILE: b ===\ns3\ns4")
		want(t, joined(r), "4 lines of file content were hidden and not shown", "nothing was written")
		wantNot(t, shown+joined(r), "s1", "s4", "──")
		if r.Summary != nil {
			t.Fatal("no summary")
		}
	}
	_, _, r, _ := stream(t, "spec-validate AUTH", errors.New("x"), "=== FILE: a ===\n")
	wantNot(t, joined(r), "hidden")
}

func TestSDD87_89_Filter(t *testing.T) {
	for name, c := range map[string]struct {
		chunks []string
		want   string
	}{
		"split markers": {[]string{"=== FI", "LE: a.md ===\nsecret\n=== END", " FILE ===\ndone"}, "=== FILE: a.md ===" + hiddenNote + "\ndone"},
		"crlf":          {[]string{"=== FILE: a ===  \r\nsecret\r\n=== END FILE ===  \r\nok"}, "=== FILE: a ===" + hiddenNote + "\nok"},
		"not a marker":  {[]string{"=== FILE: a.md\nbody\n== not a marker"}, "=== FILE: a.md\nbody\n== not a marker"},
		"held at end":   {[]string{"=== FI"}, "=== FI"},
		"delete":        {[]string{"=== DELETE: a ===\n"}, "=== DELETE: a ===\n"},
		"nested":        {[]string{"=== FILE: a ===\n=== FILE: b ===\nsecret\n"}, "=== FILE: a ===" + hiddenNote + "\n"},
	} {
		var h hider
		got := ""
		for _, ch := range c.chunks {
			got += h.feed(ch)
		}
		if got += h.flush(); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
		// one byte at a time gives the same result
		h, got = hider{}, ""
		for _, b := range []byte(strings.Join(c.chunks, "")) {
			got += h.feed(string([]byte{b}))
		}
		if got += h.flush(); got != c.want {
			t.Errorf("%s bytewise: %q", name, got)
		}
	}
}

func TestSDD87_ImplementHidden(t *testing.T) {
	_, shown, r, err := stream(t, "implement AUTH", nil, block("src/auth/x.go", "package auth // new\n"))
	if err != nil || r.Report == nil {
		t.Fatal(err)
	}
	want(t, shown, "src/auth/x.go ==="+hiddenNoDiffNote)
	wantNot(t, shown, hiddenNote)
	wantNot(t, shown, "// new")
	if r.Summary != nil {
		t.Fatal("SDD-109: no summary")
	}
}

func TestSDD90_RawAnswer(t *testing.T) {
	e, _, r, _ := stream(t, "spec-validate AUTH", nil, "=== FILE: specs/features/auth.md ===\nsecret\nVERDICT: fail\n")
	want(t, joined(r), rawHeader, "secret")
	if r.Waiting || e.read("specs/features/auth.md") != featureText("AUTH", "draft", "src/auth") {
		t.Fatal("nothing may be written")
	}
	_, _, r, _ = stream(t, "spec-validate AUTH", nil, "just text\nVERDICT: fail\n")
	wantNot(t, joined(r), rawHeader, "just text")
}

func TestSDD88_UsageAndHistoryUnchanged(t *testing.T) {
	e, shown, _, _ := stream(t, "spec-validate AUTH", nil, fixedAuth()+problems+"VERDICT: fail\n")
	want(t, shown, "input tokens: 3 | output tokens: 2 | total tokens: 5")
	h := string(e.hist.data)
	if strings.Count(h, "\n") != 1 {
		t.Fatal(h)
	}
	want(t, h, `"id":`, `"timestamp":`, `"command":"/reason"`, `"model":"m-reason"`, `"inputTokens":3`, `"outputTokens":2`, `"status":"success"`, `"sdd":"spec-validate"`)
	wantNot(t, h, "no criteria", "corrected-line", "PROBLEMS")
}

func TestSDD84_StatusOnlyProposal(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	var r Reply
	for _, part := range []string{"rules", "acceptance", "consistency"} {
		var err error
		if r, err = e.run("spec-validate AUTH "+part, "VERDICT: pass\n"); err != nil {
			t.Fatal(err)
		}
	}
	want(t, joined(r), "AUTH consistency: PASS", "Proposed changes:", "  specs/features/auth.md", "  specs/index.md", "Write these files?")
}

func TestSDD87_RoutingAnswerUnfiltered(t *testing.T) {
	answer := block("x", "visible\n")
	out := &screen{}
	execution.Service{Providers: resolver{chunker{chunks: []string{answer}}}}.Run(context.Background(), newEnv(t).cfg,
		routing.Decision{Kind: routing.Routed, Command: "/code", Model: "m-code", Prompt: "hi"}, out)
	want(t, out.String(), answer)
}

func TestSDD86_91_CtrlC(t *testing.T) {
	for name, c := range map[string]struct {
		chunks []string
		line   string
	}{
		"inside a block":       {[]string{"=== FILE: a ===\ns1\ns2\ns3\n"}, "3 lines of file content were hidden and not shown"},
		"two blocks":           {[]string{"=== FILE: a ===\ns1\ns2\n=== END FILE ===\n=== FILE: b ===\ns3\ns4"}, "4 lines of file content were hidden and not shown"},
		"right after a marker": {[]string{"=== FILE: a ===\n"}, ""},
	} {
		e := newEnv(t)
		e.project("draft")
		a := chunker{chunks: c.chunks, sent: make(chan struct{})}
		e.svc.Runner = execution.Service{Providers: resolver{a}, History: &history.Service{Store: e.hist}}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { <-a.sent; cancel() }()
		out := &screen{}
		r, _ := e.svc.Run(ctx, "spec-validate AUTH", out)
		want(t, out.String(), "ERR error (interrupted)")
		wantNot(t, out.String()+joined(r), "s1", "s3", "──")
		if c.line == "" {
			wantNot(t, joined(r), "hidden")
		} else {
			want(t, joined(r), c.line)
		}
		if r.Summary != nil || r.Waiting || e.read("specs/features/auth.md") != featureText("AUTH", "draft", "src/auth") {
			t.Fatalf("%s: %+v", name, r)
		}
	}
}

// plain is an adapter without streaming.
type plain struct{ text string }

func (p plain) Execute(context.Context, string, string) (execution.Response, error) {
	return execution.Response{Text: p.text}, nil
}

func TestSDD87_NonStreamingAdapter(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	e.svc.Runner = execution.Service{Providers: resolver{plain{fixedAuth() + "VERDICT: fail"}}}
	out := &screen{}
	if _, err := e.svc.Run(context.Background(), "spec-validate AUTH", out); err != nil {
		t.Fatal(err)
	}
	want(t, out.String(), hiddenNote, "VERDICT: fail")
	wantNot(t, out.String(), "corrected-line")
}

func TestSDD83_84_86_RenumberEditRedo(t *testing.T) {
	e := newEnv(t)
	e.project("draft")
	r, err := e.run("spec-validate AUTH", fixedAuth()+"=== PROBLEMS ===\n3. old-a\n7. old-b\n=== END PROBLEMS ===\nVERDICT: fail\n")
	if err != nil {
		t.Fatal(err)
	}
	want(t, joined(r), "  1. old-a", "  2. old-b")

	e.vars["EDITOR"] = "ed"
	e.editor.result = fixedAuth()
	if r, err = e.answer("edit"); err != nil || !r.Waiting {
		t.Fatalf("%v %+v", err, r)
	}
	want(t, joined(r), "AUTH: FAIL", "  1. old-a", "Proposed changes:", "  specs/features/auth.md", "Write these files?")

	if r, err = e.answer("redo", fixedAuth()+"=== PROBLEMS ===\n1. new-one\n=== END PROBLEMS ===\nVERDICT: fail\n"); err != nil {
		t.Fatal(err)
	}
	want(t, joined(r), "AUTH: FAIL", "  1. new-one", "Write these files?")
	wantNot(t, joined(r), "old-a")
}

func TestSDD83_ReviewWithoutVerdict(t *testing.T) {
	_, _, r, _ := stream(t, "review", nil, "a finding\n")
	want(t, strings.Join(r.Summary, "\n"), "── review: FAIL", "no VERDICT marker found; counted as fail")
}

func TestSDD89_90_CRLFAndNestedMarker(t *testing.T) {
	crlf := "=== FILE: a ===  \r\nbody\r\n=== END FILE ===  \r\n"
	if files, _, err := parseProposal(crlf); err != nil || len(files) != 1 {
		t.Fatalf("the parser must read what the filter hides: %v %v", files, err)
	}
	_, shown, r, _ := stream(t, "spec-validate AUTH", nil, "=== FILE: a ===\n=== FILE: b ===\ninner\n=== END FILE ===\nVERDICT: fail\n")
	wantNot(t, shown, "inner")
	if strings.Count(joined(r), rawHeader) != 1 || strings.Count(joined(r), "inner") != 1 || r.Waiting {
		t.Fatalf("raw answer once: %q", joined(r))
	}
}

func TestSDD90_PassingValidateStaysHidden(t *testing.T) {
	_, shown, r, err := stream(t, "spec-validate AUTH", nil, fixedAuth()+"VERDICT: pass\n")
	if err != nil || !r.Waiting {
		t.Fatal(err)
	}
	wantNot(t, shown+joined(r), "corrected-line")
}

func TestSDD90_StatusOnlyKeepsProposalWithRawAnswer(t *testing.T) {
	_, _, r, err := stream(t, "spec-validate AUTH", nil, "=== FILE: a ===\nopen-block\nVERDICT: pass\n")
	if err != nil || !r.Waiting {
		t.Fatalf("%v %+v", err, r)
	}
	want(t, joined(r), rawHeader, "open-block", "Write these files?")
}

func TestSDD82_83_IndentedProblemAndLongHeader(t *testing.T) {
	if got := readProblems("=== PROBLEMS ===\n  1. x\n=== END PROBLEMS ==="); len(got) != 1 || got[0] != "x" {
		t.Fatalf("%v", got)
	}
	head := (&result{title: strings.Repeat("a", 80)}).lines(nil)[0]
	if !strings.HasSuffix(head, " ─") {
		t.Fatalf("%q", head)
	}
}

func TestSDD92_ReplyKeepsPartsApart(t *testing.T) {
	_, _, r, _ := stream(t, "spec-validate AUTH", nil, fixedAuth()+"VERDICT: fail\n")
	if r.Lines != nil || r.Pass || r.Diff != "" || !strings.HasPrefix(r.diff, "changed file:") || len(r.Changes) == 0 || !strings.HasPrefix(r.Summary[0], "── ") ||
		!strings.HasPrefix(r.Prompt, "Write these files?") {
		t.Fatalf("%+v", r)
	}
	_, _, r, _ = stream(t, "review", nil, "VERDICT: pass\n")
	if !r.Pass || len(r.Summary) == 0 || r.Diff != "" || r.Prompt != "" {
		t.Fatalf("%+v", r)
	}
}
