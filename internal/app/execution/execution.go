// Package execution runs one routed request and reports the outcome. It waits,
// retries or falls back only when the command opted in (EXEC-15..24).
package execution

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/app/routing"
	"github.com/ninoamine/agent-factory/internal/domain"
)

// ErrorKind is the normalized provider error (adapter contract, EXEC-4).
type ErrorKind string

const (
	KindAuth             ErrorKind = "auth"
	KindModelUnavailable ErrorKind = "model_unavailable"
	KindProviderFailure  ErrorKind = "provider_failure"
	KindInterrupted      ErrorKind = "interrupted"
)

// Error is an adapter error already normalized to one kind.
type Error struct {
	Kind ErrorKind
	Err  error
	// Retryable marks a stream failure or a timeout (EXEC-13). It changes
	// neither the kind nor the message.
	Retryable bool
	// OutputLimit marks a stop at the output limit (EXEC-14).
	OutputLimit bool
	// Failure and Wait drive the limited wait and failover (EXEC-17). Wait is
	// the readable Retry-After of a rate limit, nil when there is none.
	Failure Failure
	Wait    *time.Duration
}

// Failure is the typed cause of a provider failure that another attempt may
// get past (EXEC-17). The zero value is every other outcome.
type Failure int

const (
	FailureNone Failure = iota
	FailureRateLimit
	FailureServer
	FailureTimeout
	FailureUnreachable
	FailureStream
)

func (e *Error) Error() string {
	if e.Err == nil {
		return string(e.Kind)
	}
	return string(e.Kind) + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// Usage holds token counts; nil means unavailable. Counts are never invented (EXEC-5).
type Usage struct {
	Input  *int
	Output *int
	Total  *int
}

// Response is what an adapter returns on success.
type Response struct {
	Text  string
	Usage Usage
}

// Adapter is the required part of a provider adapter (ARCH-2). Implemented in infra.
type Adapter interface {
	Execute(ctx context.Context, modelID, prompt string) (Response, error)
}

// Streamer is the optional streaming part (EXEC-2). onChunk receives text pieces.
type Streamer interface {
	Stream(ctx context.Context, modelID, prompt string, onChunk func(string)) (Response, error)
}

// Canceller is the optional provider-side cancel (EXEC-3).
type Canceller interface {
	Cancel() error
}

// Resolver finds the adapter of a provider.
type Resolver interface {
	Executor(provider string) (Adapter, bool)
}

// Output is where the CLI displays results. Implemented by the caller.
type Output interface {
	Chunk(text string)  // incremental text (EXEC-2)
	Final(text string)  // full text when not streaming
	Notice(text string) // usage line, cancel notice
	Error(text string)  // normalized error
}

// ProgressOutput is an Output that tells the lines shown while a run goes on
// (waits, switches, history warnings) apart from what the run answers, so
// that a caller can show them at once and hold the rest (SDD-192).
type ProgressOutput interface {
	Progress(text string)
	Warning(text string)
}

// Progress shows a wait or switch line.
func Progress(out Output, text string) {
	if p, ok := out.(ProgressOutput); ok {
		p.Progress(text)
		return
	}
	out.Notice(text)
}

// Warn shows a warning that does not end the run.
func Warn(out Output, text string) {
	if p, ok := out.(ProgressOutput); ok {
		p.Warning(text)
		return
	}
	out.Error(text)
}

type gateKey struct{}

// WithGate gives a run a check that is asked before each attempt after the
// first; when it returns false, no further call is made (EXEC-27).
func WithGate(ctx context.Context, allow func() bool) context.Context {
	return context.WithValue(ctx, gateKey{}, allow)
}

func allowed(ctx context.Context) bool {
	allow, ok := ctx.Value(gateKey{}).(func() bool)
	return !ok || allow()
}

// Status is the outcome of a request.
type Status string

const (
	StatusSuccess     Status = "success"
	StatusError       Status = "error"
	StatusInterrupted Status = "interrupted"
)

// Record is passed to history after every request (EXEC-8).
type Record struct {
	Time      time.Time
	Command   domain.RoutingCommand
	Model     domain.ModelRef
	Prompt    string
	Status    Status
	ErrorKind ErrorKind // set unless Status == StatusSuccess
	Usage     Usage
	SDD       string // /sdd subcommand for SDD runs, empty otherwise (HIST-11)
	Retryable bool   // the failure is a stream failure or a timeout (EXEC-13)
	// OutputLimit: the answer stopped at the output limit (EXEC-14).
	OutputLimit bool
	Failure     Failure        // EXEC-17
	Wait        *time.Duration // EXEC-17
}

// Recorder is implemented by the history service (HIST-1).
type Recorder interface {
	Record(ctx context.Context, r Record) error
}

// Service executes routed requests.
type Service struct {
	Providers Resolver
	History   Recorder
	Usage     UsageReporter    // may be nil (EXEC-25)
	Now       func() time.Time // defaults to time.Now
	// Sleep waits d or until ctx is done (EXEC-19); nil means a real timer.
	Sleep func(ctx context.Context, d time.Duration) error
}

// Run executes one routed decision (ARCH-10). It calls only the models listed
// by routing (EXEC-1) and sends only the stripped prompt (EXEC-7).
func (s Service) Run(ctx context.Context, cfg configuration.Config, d routing.Decision, out Output) Record {
	return s.RunSDD(ctx, cfg, d, "", out)
}

// RunSDD is Run for an SDD subcommand: d.Prompt carries the file context built
// by SDD and is sent unchanged (EXEC-10). EXEC adds no history or context of
// its own and does not enforce SDD limits (EXEC-11). sdd tags the history record.
func (s Service) RunSDD(ctx context.Context, cfg configuration.Config, d routing.Decision, sdd string, out Output) Record {
	if d.Kind != routing.Routed {
		// Refused and tool-command decisions are never executed or recorded (ROUTE-4, ROUTE-7).
		out.Error("nothing to execute: the input was not routed to a model")
		return Record{}
	}
	models := d.Models
	if len(models) == 0 {
		models = []domain.ModelRef{d.Model}
	}
	if !d.Failover {
		models = models[:1] // EXEC-15
	}
	var failed []string
	for i := 0; ; i++ {
		model := models[i]
		a := s.attempt(ctx, cfg, d, model, sdd, out)
		var wait *time.Duration // what is left of a rate-limit wait
		if a.rec.Failure == FailureRateLimit && a.rec.Wait != nil {
			left := *a.rec.Wait
			if !a.arrived.IsZero() { // the body was read since the headers
				left = max(0, left-s.now().Sub(a.arrived))
			}
			wait = &left
		}
		if d.Failover && a.passOn() && d.MaxWait > 0 && wait != nil && *wait <= d.MaxWait { // EXEC-19
			secs := int64((*wait + time.Second - 1) / time.Second)
			Progress(out, fmt.Sprintf("rate limited: waiting %ds before retrying %s (Ctrl+C to cancel)", secs, model))
			if s.sleep(ctx, *wait) != nil || ctx.Err() != nil { // EXEC-20
				rec := a.rec
				rec.Status, rec.ErrorKind = StatusInterrupted, KindInterrupted
				rec.Failure, rec.Wait, rec.Retryable = FailureNone, nil, false
				out.Error(format(KindInterrupted, "request stopped"))
				return rec
			}
			if !allowed(ctx) { // EXEC-27
				return a.rec
			}
			a = s.attempt(ctx, cfg, d, model, sdd, out)
		}
		if !d.Failover || !a.passOn() { // EXEC-18, EXEC-23
			return a.rec
		}
		failed = append(failed, fmt.Sprintf("%s: %s", model, a.reason))
		if i == len(models)-1 {
			if len(models) > 1 { // EXEC-22
				out.Error("all models failed:\n" + strings.Join(failed, "\n"))
			}
			return a.rec
		}
		if ctx.Err() != nil { // EXEC-20
			out.Error(format(KindInterrupted, "request stopped"))
			rec := a.rec
			rec.Status, rec.ErrorKind = StatusInterrupted, KindInterrupted
			return rec
		}
		if !allowed(ctx) { // EXEC-27
			return a.rec
		}
		Progress(out, fmt.Sprintf("switching to %s: %s failed: %s", models[i+1], model, a.reason)) // EXEC-21
	}
}

type attempted struct {
	rec    Record
	reason string // redacted error reason
	text   bool   // answer text was received
	// arrived is when the response headers arrived, zero when none did.
	arrived time.Time
}

// passOn reports a failure that a later attempt may follow (EXEC-18).
func (a attempted) passOn() bool {
	return a.rec.Status == StatusError && a.rec.ErrorKind == KindProviderFailure &&
		a.rec.Failure != FailureNone && !a.text
}

// attempt is one request to one model, with its history record (EXEC-16).
func (s Service) attempt(ctx context.Context, cfg configuration.Config, d routing.Decision, model domain.ModelRef, sdd string, out Output) attempted {
	rec := Record{Time: s.now(), Command: d.Command, Model: model, Prompt: d.Prompt, SDD: sdd}

	adapter, modelID, err := s.resolve(cfg, model)
	if err != nil {
		rec.Status, rec.ErrorKind = StatusError, KindModelUnavailable
		out.Error(format(KindModelUnavailable, redact(err.Error(), cfg)))
		s.record(ctx, cfg, rec, out)
		s.report(rec, &headers{})
		return attempted{rec: rec}
	}

	var reason string
	var head headers
	ctx = WithHeaders(ctx, func(l RateLimits) { head.set(l, s.now()) })
	resp, execErr, abandoned, gotText := call(ctx, adapter, modelID, d.Prompt, out)
	switch {
	case abandoned || isKind(execErr, KindInterrupted) || (execErr != nil && ctx.Err() != nil):
		rec.Status, rec.ErrorKind = StatusInterrupted, KindInterrupted
		// Only a user cancel (context done) needs a provider cancel or the notice (EXEC-3).
		if ctx.Err() != nil {
			if c, ok := adapter.(Canceller); ok {
				if cerr := c.Cancel(); cerr != nil {
					out.Notice("the provider could not be cancelled: " + redact(cerr.Error(), cfg))
				}
			} else {
				out.Notice("the provider could not be cancelled; output is no longer displayed")
			}
		}
		out.Error(format(KindInterrupted, "request stopped"))
	case execErr != nil:
		kind := kindOf(execErr)
		rec.Status, rec.ErrorKind = StatusError, kind
		var ee *Error
		if errors.As(execErr, &ee) {
			rec.Retryable, rec.OutputLimit = ee.Retryable, ee.OutputLimit
			rec.Failure, rec.Wait = ee.Failure, ee.Wait
		}
		reason = redact(execErr.Error(), cfg)
		if ee != nil && ee.Err != nil {
			reason = redact(ee.Err.Error(), cfg)
		}
		out.Error(format(kind, redact(execErr.Error(), cfg)))
	default:
		rec.Status, rec.Usage = StatusSuccess, resp.Usage
		if _, streamed := adapter.(Streamer); !streamed {
			out.Final(resp.Text)
		}
		out.Notice(FormatUsage(string(model), resp.Usage)) // EXEC-5; no cost (EXEC-6)
	}
	s.record(ctx, cfg, rec, out)
	s.report(rec, &head)
	_, arrived := head.get()
	return attempted{rec: rec, reason: reason, text: gotText, arrived: arrived}
}

// report tells the usage service how an attempt ended (EXEC-25).
func (s Service) report(rec Record, head *headers) {
	if s.Usage == nil {
		return
	}
	limits, at := head.get()
	if at.IsZero() {
		at = s.now() // no response headers arrived
	}
	limited := rec.Failure == FailureRateLimit
	o := Observation{Model: rec.Model, At: at, Success: rec.Status == StatusSuccess, RateLimited: limited, Limits: limits}
	if limited {
		o.Wait = rec.Wait
	}
	s.Usage.Report(o)
}

func (s Service) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Service) resolve(cfg configuration.Config, ref domain.ModelRef) (Adapter, string, error) {
	if cfg.Models == nil {
		return nil, "", errors.New("models.json is missing or invalid")
	}
	for _, m := range cfg.Models.Models {
		if m.ID != string(ref) {
			continue
		}
		a, ok := s.Providers.Executor(m.Provider)
		if !ok || a == nil {
			return nil, "", fmt.Errorf("no adapter for provider %q (model %q)", m.Provider, m.ID)
		}
		return a, m.ID, nil
	}
	return nil, "", fmt.Errorf("model %q is not in models.json", ref)
}

// call runs the adapter in a goroutine so Ctrl+C returns promptly even when
// the adapter ignores the context. Chunks arriving after cancel are dropped.
// abandoned is true when call returned without the adapter finishing.
func call(ctx context.Context, a Adapter, modelID, prompt string, out Output) (Response, error, bool, bool) {
	var mu sync.Mutex
	stopped, gotText := false, false
	onChunk := func(t string) {
		mu.Lock()
		defer mu.Unlock()
		if !stopped {
			gotText = gotText || t != ""
			out.Chunk(t)
		}
	}
	done := make(chan result, 1)
	go func() {
		var r result
		if st, ok := a.(Streamer); ok {
			r.resp, r.err = st.Stream(ctx, modelID, prompt, onChunk)
		} else {
			r.resp, r.err = a.Execute(ctx, modelID, prompt)
		}
		done <- r
	}()
	resp, err, abandoned := wait(ctx, done, func() { mu.Lock(); stopped = true; mu.Unlock() })
	mu.Lock()
	defer mu.Unlock()
	return resp, err, abandoned, gotText
}

type result struct {
	resp Response
	err  error
}

// wait returns the adapter result, or abandons it when ctx is done. If both
// are ready, the real result wins. stop is called first so no more chunks
// are displayed.
func wait(ctx context.Context, done <-chan result, stop func()) (Response, error, bool) {
	select {
	case r := <-done:
		stop()
		return r.resp, r.err, false
	case <-ctx.Done():
		stop()
		select {
		case r := <-done: // finished at the same moment: keep the real result
			return r.resp, r.err, false
		default:
		}
		return Response{}, ctx.Err(), true
	}
}

func (s Service) record(ctx context.Context, cfg configuration.Config, rec Record, out Output) {
	if s.History == nil {
		return
	}
	// The request may have been cancelled; history must still be written.
	if err := s.History.Record(context.WithoutCancel(ctx), rec); err != nil {
		Warn(out, "could not save history: "+redact(err.Error(), cfg))
	}
}

func kindOf(err error) ErrorKind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindProviderFailure
}

func isKind(err error, k ErrorKind) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == k
}

func format(k ErrorKind, detail string) string {
	return fmt.Sprintf("error (%s): %s", k, detail)
}

// FormatUsage renders model and token counts; unknown counts say "unavailable" (EXEC-5).
func FormatUsage(model string, u Usage) string {
	n := func(p *int) string {
		if p == nil {
			return "unavailable"
		}
		return fmt.Sprint(*p)
	}
	return fmt.Sprintf("model: %s | input tokens: %s | output tokens: %s | total tokens: %s",
		model, n(u.Input), n(u.Output), n(u.Total))
}

// redact removes API keys from text (EXEC-9, SEC-1).
func redact(s string, cfg configuration.Config) string {
	if cfg.Models == nil {
		return s
	}
	for _, p := range cfg.Models.Providers {
		if strings.TrimSpace(p.APIKey) != "" {
			s = strings.ReplaceAll(s, p.APIKey, "[redacted]")
		}
	}
	return s
}
