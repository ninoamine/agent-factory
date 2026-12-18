package providers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/ninoamine/agent-factory/internal/app/execution"
)

// Header names per provider type, for a unit (PROV-47).
func anthropicHeaders(unit string) (remaining, limit string) {
	return "anthropic-ratelimit-" + unit + "-remaining", "anthropic-ratelimit-" + unit + "-limit"
}

func openaiHeaders(unit string) (remaining, limit string) {
	return "x-ratelimit-remaining-" + unit, "x-ratelimit-limit-" + unit
}

// readLimits reads the rate-limit headers of a response, whatever its status
// (PROV-47).
func readLimits(h http.Header, names func(string) (string, string)) execution.RateLimits {
	read := func(unit string) execution.RateLimit {
		remaining, limit := names(unit)
		return execution.RateLimit{Remaining: headerCount(h.Get(remaining)), Limit: headerCount(h.Get(limit))}
	}
	return execution.RateLimits{Requests: read("requests"), Tokens: read("tokens")}
}

// headerCount reads a non-negative whole number, else nil.
func headerCount(v string) *int64 {
	v = strings.TrimSpace(v)
	if v == "" || strings.Trim(v, "0123456789") != "" {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}
