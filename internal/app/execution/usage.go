package execution

import (
	"context"
	"sync"
	"time"

	"github.com/ninoamine/agent-factory/internal/domain"
)

// RateLimit is what a provider's response headers report for one unit; a nil
// value was not given (PROV-47).
type RateLimit struct {
	Remaining *int64
	Limit     *int64
}

// RateLimits are the reported values per unit (PROV-47).
type RateLimits struct {
	Requests RateLimit
	Tokens   RateLimit
}

// Observation is what one attempt tells the usage service (EXEC-25).
type Observation struct {
	Model       domain.ModelRef
	At          time.Time // when the headers arrived, else when the attempt ended
	Success     bool
	RateLimited bool
	Wait        *time.Duration // wait of a rate limit, nil when unreadable
	Limits      RateLimits
}

// UsageReporter is implemented by the usage service (EXEC-25).
type UsageReporter interface {
	Report(o Observation)
}

type headersKey struct{}

// WithHeaders returns a context through which an adapter passes the rate-limit
// values as soon as its response headers arrive, so that they are kept even
// when the request is cancelled later (PROV-47).
func WithHeaders(ctx context.Context, f func(RateLimits)) context.Context {
	return context.WithValue(ctx, headersKey{}, f)
}

// ReportHeaders is called by an adapter when its response headers arrive.
func ReportHeaders(ctx context.Context, l RateLimits) {
	if f, ok := ctx.Value(headersKey{}).(func(RateLimits)); ok {
		f(l)
	}
}

// headers holds what one attempt's response headers said; an abandoned
// adapter may still write it from its own goroutine.
type headers struct {
	mu     sync.Mutex
	limits RateLimits
	at     time.Time
}

func (h *headers) set(l RateLimits, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.limits, h.at = l, at
}

func (h *headers) get() (RateLimits, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.limits, h.at
}
