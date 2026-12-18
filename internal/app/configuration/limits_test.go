package configuration_test

import (
	"strings"
	"testing"
)

func TestCFG16_DeclaredLimits(t *testing.T) { // AC12
	const ok = `[{"unit":"tokens","max":1000000,"windowSeconds":3600},{"unit":"requests","max":60,"windowSeconds":60}]`
	load16 := func(provider, model string) (string, int) {
		dir := t.TempDir()
		write(t, dir, "models.json", `{"providers":{"p":{"type":"ollama"`+provider+`}},"models":[{"id":"a","provider":"p"`+model+`}]}`, 0o600)
		res := load(t, dir)
		var all []string
		for _, p := range res.Problems {
			all = append(all, p.File+" "+p.Path+" "+p.Reason)
		}
		return strings.Join(all, "\n"), len(res.Problems)
	}
	if msg, k := load16(`,"limits":`+ok, `,"limits":`+ok); k != 0 {
		t.Fatal(msg)
	}
	for limits, want := range map[string]string{
		`[{"unit":"words","max":1,"windowSeconds":1}]`:                                              "models[0].limits[0].unit",
		`[{"unit":"tokens","max":0,"windowSeconds":1}]`:                                             "models[0].limits[0].max",
		`[{"unit":"tokens","max":1.5,"windowSeconds":1}]`:                                           "max",
		`[{"unit":"tokens","max":1}]`:                                                               "models[0].limits[0].windowSeconds",
		`[{"unit":"tokens","max":1,"windowSeconds":31536001}]`:                                      "models[0].limits[0].windowSeconds",
		`[{"unit":"tokens","max":1,"windowSeconds":5},{"unit":"tokens","max":2,"windowSeconds":5}]`: "models[0].limits[1]",
	} {
		msg, _ := load16("", `,"limits":`+limits)
		if !strings.Contains(msg, "models.json") || !strings.Contains(msg, want) {
			t.Errorf("%s: %q", limits, msg)
		}
	}
	if msg, _ := load16(`,"limits":[{"unit":"x","max":1,"windowSeconds":1}]`, ""); !strings.Contains(msg, "providers.p.limits[0].unit") {
		t.Error(msg)
	}
}
