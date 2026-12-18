package configuration_test

import (
	"strings"
	"testing"
)

func TestCFG14_CFG10_UnknownLaterModel(t *testing.T) { // AC10
	for _, failover := range []string{"false", "true"} {
		dir := t.TempDir()
		write(t, dir, "models.json", `{"providers":{"p":{"type":"openai","apiKey":"k"}},"models":[{"id":"a","provider":"p"}]}`, 0o600)
		write(t, dir, "strategies.json", `{"strategy":"cost","commands":{"/code":{"enabled":true,"failover":`+failover+`,"models":["a","zz"]}}}`, 0o600)
		res := load(t, dir)
		if len(res.Problems) != 0 || res.Config.Unusable["/code"] == "" {
			t.Fatalf("failover=%s: %v %v", failover, res.Problems, res.Config.Unusable)
		}
	}
}

func TestCFG15_TUI86_SummaryAndAssignments(t *testing.T) { // AC11, AC84
	for _, tc := range []struct {
		extra, models, want string
		second              int
	}{
		{"", `["a","b"]`, "/code -> a (not used without failover: b)", 0},
		{`,"failover":true`, `["a","b"]`, "/code -> a, b (failover)", 1},
		{"", `["a"]`, "/code -> a\n", 0},
	} {
		dir := t.TempDir()
		write(t, dir, "models.json", `{"providers":{"p":{"type":"openai","apiKey":"k"}},"models":[{"id":"a","provider":"p"},{"id":"b","provider":"p"}]}`, 0o600)
		write(t, dir, "strategies.json", `{"strategy":"cost","commands":{"/code":{"enabled":true,"models":`+tc.models+tc.extra+`}}}`, 0o600)
		cfg := load(t, dir).Config
		if got := cfg.Summary(); !strings.Contains(got, tc.want) {
			t.Errorf("want %q in %s", tc.want, got)
		}
		if a, b := cfg.AssignedCommands("a"), cfg.AssignedCommands("b"); len(a) != 1 || len(b) != tc.second {
			t.Errorf("%s: %v %v", tc.models, a, b)
		}
	}
}
