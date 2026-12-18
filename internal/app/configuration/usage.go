package configuration

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Field names of a usage mapping (CFG-19).
const (
	FieldModel             = "model"
	FieldTokensUsed        = "tokensUsed"
	FieldTokensLimit       = "tokensLimit"
	FieldTokensRemaining   = "tokensRemaining"
	FieldRequestsUsed      = "requestsUsed"
	FieldRequestsLimit     = "requestsLimit"
	FieldRequestsRemaining = "requestsRemaining"
	FieldResetAt           = "resetAt"
)

// TokenFields and RequestFields are the count fields, in column order.
var (
	TokenFields   = []string{FieldTokensUsed, FieldTokensLimit, FieldTokensRemaining}
	RequestFields = []string{FieldRequestsUsed, FieldRequestsLimit, FieldRequestsRemaining}
)

const (
	maxMappings     = 20
	maxWindowLabel  = 30
	minGuardedKey   = 8 // shorter keys would match ordinary text (CFG-21)
	keyInValueError = "must not contain the apiKey"
)

// UsageSpec tells /usage where a provider reports its numbers (CFG-17).
type UsageSpec struct {
	Path     string         `json:"path"`
	Mappings []UsageMapping `json:"mappings"`
}

// UsageMapping maps the items of the answer to fields (CFG-19).
type UsageMapping struct {
	Window *string           `json:"window,omitempty"`
	Items  *string           `json:"items,omitempty"`
	Fields map[string]string `json:"fields"`
}

// validateUsage checks the usage block of a provider (CFG-17..21). No reason
// ever shows a configured value.
func validateUsage(path string, u *UsageSpec, apiKey string) []FieldError {
	if u == nil {
		return nil
	}
	path += ".usage"
	guard := utf8.RuneCountInString(apiKey) >= minGuardedKey
	hasKey := func(v string) bool {
		if !guard {
			return false
		}
		decoded, err := url.PathUnescape(v)
		return strings.Contains(v, apiKey) || (err == nil && strings.Contains(decoded, apiKey)) ||
			strings.Contains(strings.ToLower(v), strings.ToLower(url.QueryEscape(apiKey)))
	}
	var errs []FieldError
	add := func(p, reason string) { errs = append(errs, FieldError{p, reason}) }
	dotted := func(p, v string) {
		switch {
		case hasKey(v):
			add(p, keyInValueError)
		case slices.Contains(strings.Split(v, "."), ""):
			add(p, "must be names separated by dots")
		}
	}
	switch {
	case hasKey(u.Path):
		add(path+".path", keyInValueError)
	case !validUsagePath(u.Path):
		add(path+".path", "must be a path that starts with a single /, with an optional query: no scheme, host, fragment, backslash or space")
	}
	if len(u.Mappings) < 1 || len(u.Mappings) > maxMappings {
		add(path+".mappings", fmt.Sprintf("must be a list of 1 to %d mappings", maxMappings))
	}
	for i, m := range u.Mappings {
		p := fmt.Sprintf("%s.mappings[%d]", path, i)
		if w := m.Window; w != nil {
			n := utf8.RuneCountInString(*w)
			switch {
			case hasKey(*w):
				add(p+".window", keyInValueError)
			case n < 1 || n > maxWindowLabel || strings.ContainsFunc(*w, func(r rune) bool { return !unicode.IsPrint(r) }):
				add(p+".window", fmt.Sprintf("must be 1 to %d printable characters", maxWindowLabel))
			}
		}
		if m.Items != nil {
			dotted(p+".items", *m.Items)
		}
		names := make([]string, 0, len(m.Fields))
		for name := range m.Fields {
			names = append(names, name)
		}
		slices.Sort(names)
		counts := false
		for _, name := range names {
			switch {
			case slices.Contains(TokenFields, name), slices.Contains(RequestFields, name):
				counts = true
			case name != FieldModel && name != FieldResetAt:
				if hasKey(name) {
					add(p+".fields", "unknown field")
				} else {
					add(p+".fields."+printable(name), "unknown field")
				}
				continue
			}
			dotted(p+".fields."+name, m.Fields[name])
		}
		if !counts {
			add(p+".fields", "must map at least one tokens or requests field")
		}
	}
	return errs
}

func validUsagePath(s string) bool {
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "#\\") ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	u, err := url.ParseRequestURI(s)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return false
	}
	_, err = url.QueryUnescape(u.RawQuery)
	return err == nil
}

// printable drops control characters from a name taken from the file.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}
