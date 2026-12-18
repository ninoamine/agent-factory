package configuration

import (
	"strings"
	"testing"
	"time"
)

func TestCFG13_CFG14_Validation(t *testing.T) { // AC9, AC10
	check := func(command string) []FieldError {
		var s StrategiesFile
		if errs := decodeStrict([]byte(`{"strategy":"cost","commands":{"/code":`+command+`}}`), &s); len(errs) > 0 {
			return errs
		}
		return s.Validate()
	}
	for field, command := range map[string]string{
		"failover":                      `{"enabled":true,"models":["a"],"failover":"yes"}`,
		"maxWaitSeconds":                `{"enabled":true,"models":["a"],"maxWaitSeconds":1.5}`,
		"commands./code.maxWaitSeconds": `{"enabled":true,"models":["a"],"maxWaitSeconds":301}`,
		"commands./code.models":         `{"enabled":true,"models":["a","a","a"]}`,
	} {
		errs := check(command)
		if len(errs) != 1 || !strings.Contains(errs[0].Path, field) || strings.Contains(errs[0].Path, "~") {
			t.Errorf("%s: %v", command, errs)
		}
	}
	if errs := check(`{"enabled":true,"models":["a"],"maxWaitSeconds":-1}`); len(errs) != 1 {
		t.Error(errs)
	}
	if errs := check(`{"enabled":true,"models":["a","b"]}`); len(errs) != 0 {
		t.Error(errs)
	}
	zero := 0
	if (CommandAssignment{}).MaxWait() != 30*time.Second || (CommandAssignment{MaxWaitSeconds: &zero}).MaxWait() != 0 {
		t.Error("CFG-13 default wait")
	}
}
