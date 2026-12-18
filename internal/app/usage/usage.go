// Package usage answers /usage: the user's own use from history, the declared
// limits, what providers last reported, the rate-limit status and what the
// configured usage endpoints say. It calls no model (USAGE-1) and never affects
// a request (USAGE-18).
package usage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/execution"
	"github.com/ninoamine/agent-factory/internal/app/history"
	"github.com/ninoamine/agent-factory/internal/domain"
)

const (
	unknown       = "unknown"
	notSet        = "not set"
	defaultWindow = 3600 // models without limits (USAGE-5)
	remainingNote = "remaining: last reported by the provider; its time window may differ from yours"
)

// History reads the run history; implemented by the history service.
type History interface {
	List(ctx context.Context) ([]history.Entry, []string, error)
}

// Report is the result of /usage. Rows starts with the header row and is empty
// when there is no configured model; Message then says so (USAGE-4).
type Report struct {
	Warnings []string
	Rows     [][]string
	Message  string
	// The endpoint table, header row first, its title and the lines below it
	// (USAGE-22, USAGE-28).
	EndpointTitle string
	EndpointRows  [][]string
	EndpointNotes []string
}

// Service keeps the last values of each model in memory only (USAGE-13).
type Service struct {
	History History
	Now     func() time.Time // defaults to time.Now
	// Endpoints calls usage endpoints; nil when none can be called.
	Endpoints Endpoints

	mu     sync.Mutex
	models map[domain.ModelRef]*state
}

type state struct {
	// The last attempt that succeeded or was rate limited (USAGE-17).
	seen    bool
	limited bool
	at      time.Time
	wait    *time.Duration

	requests, tokens reported
}

type reported struct {
	value execution.RateLimit
	at    time.Time
}

// Report implements execution.UsageReporter (EXEC-25).
func (s *Service) Report(o execution.Observation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.models == nil {
		s.models = map[domain.ModelRef]*state{}
	}
	st := s.models[o.Model]
	if st == nil {
		st = &state{}
		s.models[o.Model] = st
	}
	if o.Success || o.RateLimited {
		st.seen, st.limited, st.at, st.wait = true, o.RateLimited, o.At, o.Wait
	}
	if o.Limits.Requests.Remaining != nil {
		st.requests = reported{o.Limits.Requests, o.At}
	}
	if o.Limits.Tokens.Remaining != nil {
		st.tokens = reported{o.Limits.Tokens, o.At}
	}
}

// Reset forgets status and remaining values, after a successful /refresh.
func (s *Service) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.models = nil
}

// Command runs /usage with its arguments (USAGE-1, USAGE-2).
func (s *Service) Command(ctx context.Context, cfg configuration.Config, args string) (Report, error) {
	if strings.TrimSpace(args) != "" {
		return Report{}, errors.New("usage: /usage")
	}
	if cfg.Models == nil || len(cfg.Models.Models) == 0 {
		return Report{Message: "no models configured"}, nil
	}
	answers := s.fetch(ctx, cfg)
	// Everything below is computed once the calls have ended (USAGE-21).
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	calls, warnings, readOK := s.calls(context.WithoutCancel(ctx)) // also after a cancel (USAGE-31)

	s.mu.Lock()
	defer s.mu.Unlock()

	r := Report{Warnings: warnings, Rows: [][]string{{"model", "your use", "limit", "remaining", "status"}}}
	anyRemaining := false
	use := func(ids []string, unit string, window int64) string {
		if !readOK {
			return unknown // USAGE-12
		}
		return useCell(calls, ids, unit, window, now)
	}
	for _, m := range cfg.Models.Models {
		st := s.models[domain.ModelRef(m.ID)]
		status := statusCell(st, now)
		row := func(unit string, window int64, limit string) {
			remaining := remainingCell(st, unit, now)
			anyRemaining = anyRemaining || remaining != unknown
			r.Rows = append(r.Rows, []string{m.ID, use([]string{m.ID}, unit, window), limit, remaining, status})
		}
		if len(m.Limits) == 0 {
			row(configuration.UnitTokens, defaultWindow, notSet)
			continue
		}
		for _, l := range m.Limits {
			row(l.Unit, *l.WindowSeconds, count(*l.Max))
		}
	}
	for _, name := range providerNames(cfg) { // USAGE-6
		var ids []string
		for _, m := range cfg.Models.Models {
			if m.Provider == name {
				ids = append(ids, m.ID)
			}
		}
		for _, l := range cfg.Models.Providers[name].Limits {
			r.Rows = append(r.Rows, []string{name + " (all models)", use(ids, l.Unit, *l.WindowSeconds), count(*l.Max), unknown, "-"})
		}
	}
	if anyRemaining {
		r.Message = remainingNote // USAGE-15
	}
	addEndpoints(&r, cfg, answers, now)
	return r, nil
}

func providerNames(cfg configuration.Config) []string {
	var names []string
	for name := range cfg.Models.Providers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// call is one history entry with a readable time.
type call struct {
	model string
	at    time.Time
	in    *int
	out   *int
}

// calls reads history; ok is false when it cannot be read (USAGE-12).
func (s *Service) calls(ctx context.Context) (out []call, warnings []string, ok bool) {
	entries, warnings, err := s.History.List(ctx)
	if err != nil {
		return nil, append(warnings, fmt.Sprintf("could not read history: %v", err)), false
	}
	bad := 0
	for _, e := range entries {
		at, err := time.Parse(time.RFC3339, e.Timestamp)
		if err != nil {
			bad++
			continue
		}
		out = append(out, call{e.Model, at, e.InputTokens, e.OutputTokens})
	}
	if bad > 0 {
		warnings = append(warnings, fmt.Sprintf("history entries left out because their timestamp cannot be read: %d", bad))
	}
	return out, warnings, true
}

// useCell is the use of the models in a sliding window (USAGE-7 to 10).
func useCell(calls []call, ids []string, unit string, window int64, now time.Time) string {
	from := now.Add(-time.Duration(window) * time.Second)
	var entries, incomplete, sum int64
	known := false
	for _, c := range calls {
		if !slices.Contains(ids, c.model) || !c.at.After(from) || c.at.After(now) {
			continue
		}
		entries++
		if c.in == nil || c.out == nil {
			incomplete++
		}
		for _, n := range []*int{c.in, c.out} {
			if n != nil {
				sum, known = sum+int64(*n), true
			}
		}
	}
	number := count(sum)
	switch {
	case unit == configuration.UnitRequests:
		number = count(entries)
	case entries > 0 && !known:
		number = unknown
	}
	cell := fmt.Sprintf("%s %s / %s", number, unit, windowText(window))
	if unit == configuration.UnitTokens && incomplete > 0 { // USAGE-9
		noun := "calls"
		if incomplete == 1 {
			noun = "call"
		}
		cell += fmt.Sprintf(" (+%d %s without full token counts)", incomplete, noun)
	}
	return cell
}

func remainingCell(st *state, unit string, now time.Time) string {
	if st == nil {
		return unknown
	}
	r := st.requests
	if unit == configuration.UnitTokens {
		r = st.tokens
	}
	if r.value.Remaining == nil {
		return unknown
	}
	cell := count(*r.value.Remaining)
	if r.value.Limit != nil {
		cell += " of " + count(*r.value.Limit)
	}
	return cell + " (" + age(now.Sub(r.at)) + " ago)" // USAGE-14
}

func statusCell(st *state, now time.Time) string {
	switch {
	case st == nil || !st.seen:
		return unknown
	case !st.limited:
		return "ok"
	case st.wait == nil:
		return "limited " + age(now.Sub(st.at)) + " ago, retry time unknown"
	}
	left := *st.wait - now.Sub(st.at)
	if left <= 0 {
		return "ok"
	}
	return fmt.Sprintf("limited, retry in %ds", int64((left+time.Second-1)/time.Second))
}

// count shows a token or request count (USAGE-11), rounded down.
func count(n int64) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	unit, suffix := int64(1000), "k"
	if n >= 1000000 {
		unit, suffix = 1000000, "M"
	}
	s := fmt.Sprint(n / unit)
	if tenth := n % unit / (unit / 10); tenth > 0 {
		s += fmt.Sprintf(".%d", tenth)
	}
	return s + suffix
}

// windowText uses the largest unit that gives a whole number (USAGE-10).
func windowText(seconds int64) string {
	switch {
	case seconds%86400 == 0:
		return fmt.Sprintf("%dd", seconds/86400)
	case seconds%3600 == 0:
		return fmt.Sprintf("%dh", seconds/3600)
	case seconds%60 == 0:
		return fmt.Sprintf("%dm", seconds/60)
	}
	return fmt.Sprintf("%ds", seconds)
}

// age is rounded down, in the largest unit that is at least 1 (USAGE-14).
func age(d time.Duration) string {
	s := max(0, int64(d/time.Second))
	switch {
	case s >= 86400:
		return fmt.Sprintf("%dd", s/86400)
	case s >= 3600:
		return fmt.Sprintf("%dh", s/3600)
	case s >= 60:
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%ds", s)
}
