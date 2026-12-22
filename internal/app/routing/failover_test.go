package routing

import (
	"slices"
	"testing"
	"time"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
	"github.com/ninoamine/agent-factory/internal/domain"
)

func TestROUTE15_OrderedCandidates(t *testing.T) { // AC8
	for _, failover := range []bool{false, true} {
		cfg := configuration.Config{Strategies: &configuration.StrategiesFile{Commands: map[string]configuration.CommandAssignment{
			"/code": {Enabled: true, Models: []string{"a", "b"}, Failover: failover},
		}}}
		want := []domain.ModelRef{"a"}
		var wait time.Duration
		if failover {
			want, wait = []domain.ModelRef{"a", "b"}, 30*time.Second
		}
		for _, d := range []Decision{Route(cfg, "/code hi"), Resolve(cfg, domain.CmdCode)} {
			if d.Model != "a" || !slices.Equal(d.Models, want) || d.Failover != failover || d.MaxWait != wait {
				t.Fatalf("failover=%v: %+v", failover, d)
			}
		}
	}
}

func TestROUTE17_ParallelSettingKeepsTheOrder(t *testing.T) { // AC10
	cfg := configuration.Config{Strategies: &configuration.StrategiesFile{SDDMaxParallel: []byte("3"),
		Commands: map[string]configuration.CommandAssignment{"/reason": {Enabled: true, Failover: true, Models: []string{"a", "b"}}}}}
	if d := Resolve(cfg, domain.CmdReason); !slices.Equal(d.Models, []domain.ModelRef{"a", "b"}) {
		t.Fatal(d.Models)
	}
}
