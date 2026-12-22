package execution

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/ninoamine/agent-factory/internal/domain"
)

type byPrompt struct{}

func (byPrompt) Execute(_ context.Context, _, p string) (Response, error) {
	if p == "bad" {
		return Response{}, failure(FailureServer, "boom")
	}
	return Response{Text: "text of " + p}, nil
}

type safeHistory struct {
	mu   sync.Mutex
	recs []Record
}

func (h *safeHistory) Record(_ context.Context, r Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, r)
	return nil
}

func TestEXEC26_ConcurrentRunsAreIndependent(t *testing.T) { // AC21
	hist := &safeHistory{}
	s := Service{Providers: resolver{"p1": byPrompt{}}, History: hist}
	outs, recs := [2]*out{{}, {}}, [2]Record{}
	var wg sync.WaitGroup
	for i, prompt := range []string{"bad", "good"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := dec("m1")
			d.Prompt = prompt
			recs[i] = s.Run(context.Background(), cfg(), d, outs[i])
		}()
	}
	wg.Wait()
	if recs[0].Status != StatusError || recs[1].Status != StatusSuccess || len(hist.recs) != 2 ||
		!strings.Contains(strings.Join(outs[1].finals, ""), "text of good") || len(outs[1].errs) != 0 {
		t.Fatal(recs, outs[1])
	}
}

func TestEXEC27_OrderGivenAndGate(t *testing.T) { // AC22
	d := foDec()
	d.Models = []domain.ModelRef{"m2", "m1"}
	d.Model = "m2"
	r := drive(d, scriptStep{err: failure(FailureServer, "boom")}, ok)
	if r.models() != "m2 m1" {
		t.Fatal(r.models())
	}
	for name, err := range map[string]error{"switch": failure(FailureServer, "boom"), "wait": limited(1)} {
		a, o, hist := &scripted{steps: []scriptStep{{err: err}}}, &out{}, &history{}
		s := Service{Providers: resolver{"p1": a, "p2": a}, History: hist}
		rec := s.Run(WithGate(context.Background(), func() bool { return false }), cfg(), foDec(), o)
		if len(a.calls) != 1 || len(hist.recs) != 1 || rec.Status != StatusError ||
			strings.Contains(strings.Join(o.notices, "\n"), "switching") {
			t.Fatal(name, a.calls, o.notices)
		}
	}
}
