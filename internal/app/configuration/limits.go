package configuration

import "fmt"

// Limit units (CFG-16).
const (
	UnitTokens   = "tokens"
	UnitRequests = "requests"
)

// MaxWindowSeconds is the longest declared window, 365 days (CFG-16).
const MaxWindowSeconds = 31536000

// Limit is a declared quota, for display only (CFG-16, USAGE-18). Pointers
// tell a missing field from zero.
type Limit struct {
	Unit          string `json:"unit"`
	Max           *int64 `json:"max"`
	WindowSeconds *int64 `json:"windowSeconds"`
}

func validateLimits(path string, limits []Limit) []FieldError {
	var errs []FieldError
	type window struct {
		unit    string
		seconds int64
	}
	seen := map[window]bool{}
	for i, l := range limits {
		p := fmt.Sprintf("%s.limits[%d]", path, i)
		unitOK := l.Unit == UnitTokens || l.Unit == UnitRequests
		if !unitOK {
			errs = append(errs, FieldError{p + ".unit", "must be tokens or requests"})
		}
		if l.Max == nil || *l.Max < 1 {
			errs = append(errs, FieldError{p + ".max", "must be an integer of at least 1"})
		}
		if l.WindowSeconds == nil || *l.WindowSeconds < 1 || *l.WindowSeconds > MaxWindowSeconds {
			errs = append(errs, FieldError{p + ".windowSeconds", fmt.Sprintf("must be an integer from 1 to %d", MaxWindowSeconds)})
		} else if unitOK {
			w := window{l.Unit, *l.WindowSeconds}
			if seen[w] {
				errs = append(errs, FieldError{p, "repeats the unit and window of another limit"})
			}
			seen[w] = true
		}
	}
	return errs
}
