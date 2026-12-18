package configuration_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func loadUsage(t *testing.T, apiKey, usageBlock string) string {
	t.Helper()
	dir := t.TempDir()
	key, _ := json.Marshal(apiKey)
	write(t, dir, "models.json", `{"providers":{"p":{"type":"ollama","apiKey":`+string(key)+`,"usage":`+usageBlock+`}},"models":[]}`, 0o600)
	var all []string
	for _, p := range load(t, dir).Problems {
		all = append(all, p.File+" "+p.Path+" "+p.Reason)
	}
	return strings.Join(all, "\n")
}

const okMapping = `{"window":"1d","items":"data","fields":{"model":"model_id","tokensUsed":"tokens.used","resetAt":"reset_at"}}`

func block(path, mapping string) string {
	p, _ := json.Marshal(path)
	return `{"path":` + string(p) + `,"mappings":[` + mapping + `]}`
}

func TestCFG17_CFG19_UsageBlock(t *testing.T) { // AC13
	for _, ok := range []string{block("/v1/usage", okMapping), "null"} {
		if msg := loadUsage(t, "", ok); msg != "" {
			t.Fatal(msg)
		}
	}
	for usage, want := range map[string]string{
		`{"mappings":[` + okMapping + `]}`:                                                  "providers.p.usage.path",
		`{"path":"/u","mappings":[]}`:                                                       "providers.p.usage.mappings",
		`{"path":"/u","method":"GET","mappings":[]}`:                                        "method",
		block("/u", `{"fields":{"model":"m","resetAt":"r"}}`):                               "providers.p.usage.mappings[0].fields",
		block("/u", `{"fields":{"tokensUsed":"a","cost":"c"}}`):                             "mappings[0].fields.cost",
		block("/u", `{"window":"`+strings.Repeat("a", 31)+`","fields":{"tokensUsed":"a"}}`): "mappings[0].window",
		block("/u", strings.TrimSuffix(strings.Repeat(okMapping+",", 21), ",")):             "providers.p.usage.mappings",
	} {
		msg := loadUsage(t, "", usage)
		if !strings.Contains(msg, "models.json") || !strings.Contains(msg, want) {
			t.Errorf("%s: %q", usage, msg)
		}
	}
}

func TestCFG18_UsagePath(t *testing.T) { // AC14
	for _, ok := range []string{"/v1/usage", "/v1/usage?period=day"} {
		if msg := loadUsage(t, "", block(ok, okMapping)); msg != "" {
			t.Errorf("%q: %s", ok, msg)
		}
	}
	for _, bad := range []string{"https://other.example/usage", "//other.example/usage", "v1/usage", "/v1/usage#x",
		`/\other.example`, "", "/a b", "/a\nb", "/a%zz", "/a?q=%zz"} {
		if msg := loadUsage(t, "", block(bad, okMapping)); !strings.Contains(msg, "providers.p.usage.path") {
			t.Errorf("%q accepted: %q", bad, msg)
		}
	}
}

func TestCFG20_DottedPaths(t *testing.T) { // AC15
	for path, ok := range map[string]bool{"tokens.used": true, "": false, "tokens..used": false, ".used": false, "used.": false} {
		p, _ := json.Marshal(path)
		for _, m := range []string{`{"fields":{"tokensUsed":` + string(p) + `}}`, `{"items":` + string(p) + `,"fields":{"tokensUsed":"a"}}`} {
			if msg := loadUsage(t, "", block("/u", m)); (msg == "") != ok {
				t.Errorf("%s: %q", m, msg)
			}
		}
	}
}

func TestCFG21_NoKeyInUsageValues(t *testing.T) { // AC16
	const key = "sk-test-SECRET"
	for usage, want := range map[string]string{
		block("/usage?key="+key, okMapping):                             "providers.p.usage.path",
		block("/usage/sk%2Dtest%2DSECRET", okMapping):                   "providers.p.usage.path",
		block("/u", `{"window":"`+key+`","fields":{"tokensUsed":"a"}}`): "mappings[0].window",
		block("/u", `{"items":"`+key+`","fields":{"tokensUsed":"a"}}`):  "mappings[0].items",
		block("/u", `{"fields":{"tokensUsed":"a.`+key+`"}}`):            "mappings[0].fields.tokensUsed",
		block("/u", `{"fields":{"tokensUsed":"a","`+key+`":"b"}}`):      "mappings[0].fields",
	} {
		msg := loadUsage(t, key, usage)
		if !strings.Contains(msg, want) || strings.Contains(msg, key) {
			t.Errorf("%s: %q", usage, msg)
		}
	}
	if msg := loadUsage(t, "x", block("/x/usage", okMapping)); msg != "" {
		t.Error(msg)
	}
}

func TestCFG21_NoKeyOrControlCharacterInFieldNames(t *testing.T) {
	for _, key := range []string{"sk-test-SECRET", `sk-te"st\SECRET`} {
		checkHidden(t, key)
	}
}

func checkHidden(t *testing.T, key string) {
	t.Helper()
	q, _ := json.Marshal(key)
	name := string(q)
	for _, usage := range []string{
		`{"path":"/u",` + name + `:1,"mappings":[]}`,
		`{"path":"/u","mappings":[{"fields":{"tokensUsed":"a",` + name + `:5}}]}`,
		`{"path":"/u","mappings":[{"fields":{"tokensUsed":"a","` + "\\u001b" + `[31mred":"b"}}]}`,
		`{"path":"/u","mappings":[{"fields":{"a` + "\\u001b" + `[31mred":5}}]}`,
	} {
		msg := loadUsage(t, key, usage)
		if msg == "" || strings.Contains(msg, key) || strings.ContainsRune(msg, 0x1b) {
			t.Errorf("%s: %q", usage, msg)
		}
	}
}
