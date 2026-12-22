package configuration_test

import (
	"testing"

	"github.com/ninoamine/agent-factory/internal/app/configuration"
)

func TestCFG22_SDDMaxParallel(t *testing.T) { // AC17
	const models = `{"providers":{"p":{"type":"openai","apiKey":"k"}},"models":[{"id":"a","provider":"p"}]}`
	const commands = `"strategy":"cost","commands":{"/code":{"enabled":true,"models":["a"]}}`
	load1 := func(t *testing.T, extra string) configuration.Result {
		dir := t.TempDir()
		write(t, dir, "models.json", models, 0o600)
		write(t, dir, "strategies.json", "{"+commands+extra+"}", 0o600)
		return load(t, dir)
	}
	for extra, want := range map[string]int{"": 1, `,"sddMaxParallel":1`: 1, `,"sddMaxParallel":2`: 2,
		`,"sddMaxParallel":3,"sdd":{"review":"/code"}`: 3} {
		res := load1(t, extra)
		if len(res.Problems) != 0 || res.Config.Strategies.MaxParallel() != want {
			t.Fatalf("%q: %v", extra, res.Problems)
		}
	}
	for _, v := range []string{"0", "4", "-1", "1.5", "2.0", `"2"`, "true", "null"} {
		res := load1(t, `,"sddMaxParallel":`+v)
		if len(res.Problems) != 1 || res.Problems[0].File != configuration.StrategiesFileName || res.Problems[0].Path != "sddMaxParallel" {
			t.Fatalf("%s: %+v", v, res.Problems)
		}
	}
	res := load1(t, `,"sdd":{"sddMaxParallel":"/code"}`)
	if len(res.Problems) != 1 || res.Problems[0].Path != "sdd.sddMaxParallel" {
		t.Fatalf("%+v", res.Problems)
	}
}
