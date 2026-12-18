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
)

const (
	endpointTitle   = "reported by the usage endpoints set in models.json:"
	allModels       = "(all models)"
	maxEndpointRows = 100 // per provider (USAGE-28)
)

// Endpoints calls the usage endpoint of a provider (PROV-48..53). The error
// text is the PROV-51 reason.
type Endpoints interface {
	FetchUsage(ctx context.Context, provider string, spec configuration.UsageSpec) (EndpointData, error)
}

// EndpointData is the answer of one endpoint, one entry per mapping.
type EndpointData struct{ Mappings []MappingData }

// MappingData holds the items a mapping found; Found is false when its items
// path does not lead to a list (PROV-53).
type MappingData struct {
	Found bool
	Items []Item
}

// Item holds the values of the mapped fields, by field name.
type Item map[string]Value

// ValueState says whether a value can be used (PROV-52).
type ValueState int

// A value that is absent from Item is missing.
const (
	Missing ValueState = iota
	Present
	WrongType
)

// Value is one mapped value; only the member of its field's type is set.
type Value struct {
	State ValueState
	Text  string    // model
	Count int64     // count fields
	Time  time.Time // resetAt
}

type answer struct {
	provider string
	data     EndpointData
	err      error
}

// endpointProviders lists the providers to call: a usage block and at least one
// configured model (USAGE-20), sorted by name.
func (s *Service) endpointProviders(cfg configuration.Config) []string {
	if s.Endpoints == nil || cfg.Models == nil {
		return nil
	}
	var out []string
	for _, name := range providerNames(cfg) {
		if cfg.Models.Providers[name].Usage != nil &&
			slices.ContainsFunc(cfg.Models.Models, func(m configuration.ModelEntry) bool { return m.Provider == name }) {
			out = append(out, name)
		}
	}
	return out
}

// CallsEndpoints reports whether /usage with these arguments calls at least one
// endpoint (USAGE-20).
func (s *Service) CallsEndpoints(cfg configuration.Config, args string) bool {
	return strings.TrimSpace(args) == "" && len(s.endpointProviders(cfg)) > 0
}

// fetch calls every endpoint at once and waits for all of them (USAGE-20, 21).
func (s *Service) fetch(ctx context.Context, cfg configuration.Config) []answer {
	names := s.endpointProviders(cfg)
	out := make([]answer, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := s.Endpoints.FetchUsage(ctx, name, *cfg.Models.Providers[name].Usage)
			out[i] = answer{name, data, err}
		}()
	}
	wg.Wait()
	return out
}

// addEndpoints adds the endpoint table, its warnings and notes. Only numbers,
// times and configured names are shown (USAGE-32).
func addEndpoints(r *Report, cfg configuration.Config, answers []answer, now time.Time) {
	rows := [][]string{}
	for _, a := range answers {
		switch {
		case errors.Is(a.err, context.Canceled): // USAGE-31
			r.Warnings = append(r.Warnings, fmt.Sprintf("usage endpoint of %q cancelled", a.provider))
		case a.err != nil: // USAGE-30
			r.Warnings = append(r.Warnings, fmt.Sprintf("usage endpoint of %q failed: %v", a.provider, a.err))
		default:
			rows = append(rows, providerRows(r, cfg, a, now)...)
		}
	}
	if len(rows) > 0 { // USAGE-22
		r.EndpointTitle = endpointTitle
		r.EndpointRows = append([][]string{{"provider", "model", "window", "unit", "used", "limit", "remaining", "resets"}}, rows...)
	}
}

// providerRows builds the rows of one answer (USAGE-23 to 29).
func providerRows(r *Report, cfg configuration.Config, a answer, now time.Time) [][]string {
	var rows [][]string
	unmatched, hidden := 0, 0
	for i, m := range cfg.Models.Providers[a.provider].Usage.Mappings {
		if i >= len(a.data.Mappings) {
			break
		}
		data := a.data.Mappings[i]
		if !data.Found { // PROV-53
			r.Warnings = append(r.Warnings, fmt.Sprintf("usage endpoint of %q: no list at mappings[%d].items", a.provider, i))
			continue
		}
		window := unknown
		if m.Window != nil {
			window = *m.Window
		}
		wrong := map[string]int{}
		for _, item := range data.Items {
			models := []string{allModels}
			if _, mapped := m.Fields[configuration.FieldModel]; mapped {
				models = []string{unknown}
				if v := item[configuration.FieldModel]; v.State == Present {
					models = nil
					for _, c := range cfg.Models.Models { // USAGE-24
						if c.Provider == a.provider && c.APIName() == v.Text {
							models = append(models, c.ID)
						}
					}
					if len(models) == 0 {
						unmatched++
						continue
					}
				}
			}
			for field := range m.Fields {
				if item[field].State == WrongType {
					wrong[field]++
				}
			}
			for _, model := range models {
				for _, u := range []struct {
					unit   string
					fields []string
				}{{configuration.UnitTokens, configuration.TokenFields}, {configuration.UnitRequests, configuration.RequestFields}} {
					if !slices.ContainsFunc(u.fields, func(f string) bool { _, ok := m.Fields[f]; return ok }) {
						continue
					}
					if len(rows) >= maxEndpointRows {
						hidden++
						continue
					}
					row := []string{a.provider, model, window, u.unit}
					for _, f := range u.fields { // used, limit, remaining: never computed (USAGE-29)
						cell := unknown
						if v := item[f]; v.State == Present {
							cell = count(v.Count)
						}
						row = append(row, cell)
					}
					rows = append(rows, append(row, resets(item[configuration.FieldResetAt], now)))
				}
			}
		}
		fields := make([]string, 0, len(wrong))
		for f := range wrong {
			fields = append(fields, f)
		}
		slices.Sort(fields)
		for _, f := range fields { // USAGE-27
			r.Warnings = append(r.Warnings, fmt.Sprintf("usage endpoint of %q: mappings[%d].fields.%s has an unusable value in %s, shown as unknown",
				a.provider, i, f, items(wrong[f])))
		}
	}
	if hidden > 0 {
		noun := "rows"
		if hidden == 1 {
			noun = "row"
		}
		r.EndpointNotes = append(r.EndpointNotes, fmt.Sprintf("%q: %d more %s not shown", a.provider, hidden, noun))
	}
	if unmatched > 0 {
		r.EndpointNotes = append(r.EndpointNotes, fmt.Sprintf("%q: %s for models not in models.json not shown", a.provider, items(unmatched)))
	}
	return rows
}

func items(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", n)
}

// resets is the time left until the reset (USAGE-26).
func resets(v Value, now time.Time) string {
	switch {
	case v.State != Present:
		return unknown
	case !v.Time.After(now):
		return "passed"
	}
	return "in " + age(v.Time.Sub(now))
}
