package configuration

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/ninoamine/agent-factory/internal/domain"
)

// RoutingCommands are the valid keys of strategies.json "commands".
// Derived from the domain list so there is a single source (ROUTE-1).
var RoutingCommands = func() []string {
	out := make([]string, len(domain.RoutingCommands))
	for i, c := range domain.RoutingCommands {
		out[i] = string(c)
	}
	return out
}()

var validStrategies = map[string]bool{"cost": true, "speed": true, "capability": true}

// StrategiesFile is the typed content of strategies.json.
type StrategiesFile struct {
	Strategy string                       `json:"strategy"`
	Commands map[string]CommandAssignment `json:"commands"`
	// SDD optionally maps /sdd subcommands to routing commands (CFG-11, FILE-4).
	SDD map[string]string `json:"sdd,omitempty"`
	// SDDMaxParallel is kept raw so that `null` is told apart from an absent
	// field (CFG-22). Read it with MaxParallel.
	SDDMaxParallel json.RawMessage `json:"sddMaxParallel,omitempty"`
}

const maxParallel = 3

// MaxParallel is how many parts of a staged run may be in progress: 1 when
// sddMaxParallel is absent or invalid (CFG-22, SDD-188).
func (s *StrategiesFile) MaxParallel() int {
	if s == nil { // no strategies.json
		return 1
	}
	if n, ok := s.parallel(); ok {
		return n
	}
	return 1
}

func (s *StrategiesFile) parallel() (int, bool) {
	n, err := strconv.Atoi(string(s.SDDMaxParallel))
	return n, err == nil && n >= 1 && n <= maxParallel
}

// SDDSubcommands are the /sdd subcommands that use a model (CFG-11).
var SDDSubcommands = []string{"roadmap", "plan", "spec", "spec-staged", "spec-validate", "implement", "spec-review", "review"}

// CommandAssignment maps one routing command to its models.
type CommandAssignment struct {
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
	// Failover opts in to the limited wait and the next models (CFG-13).
	Failover bool `json:"failover,omitempty"`
	// MaxWaitSeconds is the longest rate-limit wait; nil means the default.
	MaxWaitSeconds *int `json:"maxWaitSeconds,omitempty"`
}

const (
	defaultMaxWait = 30
	maxMaxWait     = 300
)

// MaxWait is the longest wait on a rate limit (CFG-13).
func (a CommandAssignment) MaxWait() time.Duration {
	n := defaultMaxWait
	if a.MaxWaitSeconds != nil {
		n = *a.MaxWaitSeconds
	}
	return time.Duration(n) * time.Second
}

// Validate checks the content and returns every problem found.
func (s *StrategiesFile) Validate() []FieldError {
	var errs []FieldError
	if !validStrategies[s.Strategy] {
		errs = append(errs, FieldError{"strategy", fmt.Sprintf("%q is not one of cost, speed, capability", s.Strategy)})
	}
	names := make([]string, 0, len(s.Commands))
	for name := range s.Commands {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !isRoutingCommand(name) {
			errs = append(errs, FieldError{"commands." + name, "unknown routing command"})
			continue
		}
		ms := s.Commands[name].Models
		if w := s.Commands[name].MaxWaitSeconds; w != nil && (*w < 0 || *w > maxMaxWait) {
			errs = append(errs, FieldError{"commands." + name + ".maxWaitSeconds", fmt.Sprintf("must be an integer from 0 to %d", maxMaxWait)})
		}
		seen := map[string]int{}
		for _, id := range ms {
			seen[id]++
			if id != "" && seen[id] == 2 { // CFG-14, reported once
				errs = append(errs, FieldError{"commands." + name + ".models", fmt.Sprintf("model %q is listed twice or more", id)})
			}
		}
		for i, id := range ms {
			if id == "" {
				errs = append(errs, FieldError{fmt.Sprintf("commands.%s.models[%d]", name, i), "must not be empty"})
			}
		}
	}
	errs = append(errs, s.validateSDD()...)
	if _, ok := s.parallel(); s.SDDMaxParallel != nil && !ok {
		errs = append(errs, FieldError{"sddMaxParallel", fmt.Sprintf("must be an integer from 1 to %d", maxParallel)})
	}
	return errs
}

// validateSDD checks the optional sdd object (CFG-11). A mapped command that is
// disabled or unassigned is not an error here; it is refused at run time (SDD-38).
func (s *StrategiesFile) validateSDD() []FieldError {
	var errs []FieldError
	keys := make([]string, 0, len(s.SDD))
	for k := range s.SDD {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		known := false
		for _, n := range SDDSubcommands {
			known = known || n == k
		}
		if !known {
			errs = append(errs, FieldError{"sdd." + k, "unknown sdd subcommand"})
			continue
		}
		if !isRoutingCommand(s.SDD[k]) {
			errs = append(errs, FieldError{"sdd." + k, fmt.Sprintf("%q is not one of /fast, /code, /reason, /creative", s.SDD[k])})
		}
	}
	return errs
}

func isRoutingCommand(name string) bool {
	for _, c := range RoutingCommands {
		if c == name {
			return true
		}
	}
	return false
}
