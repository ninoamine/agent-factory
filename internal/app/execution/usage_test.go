package execution

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

type observer struct{ got []Observation }

func (o *observer) Report(v Observation) { o.got = append(o.got, v) }

func TestEXEC25_ReportsEachAttempt(t *testing.T) { // AC17, AC18
	for _, failover := range []bool{false, true} {
		d := foDec()
		d.Failover, d.MaxWait = failover, 0
		a := &scripted{steps: []scriptStep{{err: limited(40 * time.Second)}, ok}}
		obs, h, o := &observer{}, &history{}, &out{}
		s := Service{Providers: resolver{"p1": a, "p2": a}, History: h, Usage: obs}
		s.RunSDD(context.Background(), cfg(), d, "plan", o)
		first := obs.got[0]
		if first.Model != "m1" || !first.RateLimited || first.Success || first.Wait == nil || *first.Wait != 40*time.Second || first.At.IsZero() {
			t.Fatalf("%+v", first)
		}
		want := 1
		if failover {
			want = 2
			if second := obs.got[1]; second.Model != "m2" || !second.Success || second.RateLimited || second.Wait != nil {
				t.Fatalf("%+v", second)
			}
		}
		if len(obs.got) != want || len(h.recs) != want {
			t.Fatalf("failover=%v: %d reports, %d records", failover, len(obs.got), len(h.recs))
		}
	}
}

// headerAdapter reports headers, lets the clock move, then fails or hangs.
type headerAdapter struct {
	l     RateLimits
	after func(ctx context.Context) error
}

func (h headerAdapter) Execute(ctx context.Context, _, _ string) (Response, error) {
	ReportHeaders(ctx, h.l)
	return Response{}, h.after(ctx)
}

func TestEXEC25_PROV47_HeadersAtArrivalSurviveFailureAndCancel(t *testing.T) {
	v := int64(3)
	l := RateLimits{Requests: RateLimit{Remaining: &v}}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, cancelled := range []bool{false, true} {
		now := start
		ctx, cancel := context.WithCancel(context.Background())
		release := make(chan struct{})
		a := headerAdapter{l: l, after: func(context.Context) error {
			now = now.Add(time.Minute) // a slow body
			if cancelled {
				cancel()
				<-release
			}
			return limited(40 * time.Second)
		}}
		obs := &observer{}
		s := Service{Providers: resolver{"p1": a}, Usage: obs, Now: func() time.Time { return now }}
		s.Run(ctx, cfg(), dec("m1"), &out{})
		close(release)
		cancel()
		if len(obs.got) != 1 || obs.got[0].Limits.Requests.Remaining != &v || !obs.got[0].At.Equal(start) {
			t.Fatalf("cancelled=%v: %+v", cancelled, obs.got)
		}
	}
}

func TestEXEC19_WaitsOnlyWhatIsLeftSinceTheHeaders(t *testing.T) { // AC20
	for _, tc := range []struct {
		wait, body time.Duration
		want       []time.Duration
		notice     string
	}{
		{40 * time.Second, 15 * time.Second, []time.Duration{25 * time.Second}, "waiting 25s"},
		{5 * time.Second, time.Minute, []time.Duration{0}, "waiting 0s"},
		{40 * time.Second, 5 * time.Second, nil, ""}, // 35s left: over the maximum
	} {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		calls := 0
		a := headerAdapter{after: func(context.Context) error {
			calls++
			if calls > 1 {
				return nil
			}
			now = now.Add(tc.body)
			return limited(tc.wait)
		}}
		var waits []time.Duration
		o := &out{}
		s := Service{Providers: resolver{"p1": a, "p2": a}, Now: func() time.Time { return now },
			Sleep: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
		s.Run(context.Background(), cfg(), foDec(), o)
		if !slices.Equal(waits, tc.want) || !strings.Contains(strings.Join(o.notices, "\n"), tc.notice) {
			t.Fatalf("%+v: waits %v notices %v", tc, waits, o.notices)
		}
	}
}
