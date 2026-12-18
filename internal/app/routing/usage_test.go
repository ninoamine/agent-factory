package routing

import (
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
)

func TestROUTE16_UsageIsAToolCommand(t *testing.T) { // AC9
	d := Route(configuration.Config{}, "/usage")
	if d.Kind != ToolCommand || d.Model != "" {
		t.Fatalf("%+v", d)
	}
}
