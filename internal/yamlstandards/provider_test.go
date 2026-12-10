package yamlstandards

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
)

const multilingualRules = `schema_version: 1
languages:
  typescript:
    rules:
      - id: restricted-import
        kind: forbidden-imports
        severity: warning
        params:
          paths: ["module-a", "module-b"]
  java:
    rules:
      - id: no-star-import
        kind: forbidden-star-imports
        severity: error
  empty:
    rules: []
`

func TestOpenMultilingualRules(t *testing.T) {
	path := writeRules(t, multilingualRules)
	provider, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		language core.CodeLanguage
		id       string
		severity core.CodeSeverity
	}{
		{core.CodeLanguageTypeScript, "restricted-import", core.CodeSeverityWarning},
		{core.CodeLanguageJava, "no-star-import", core.CodeSeverityError},
	} {
		set, err := provider.RulesFor(t.Context(), tt.language)
		if err != nil || len(set.Rules) != 1 || set.Rules[0].ID != tt.id || set.Rules[0].Severity != tt.severity {
			t.Fatalf("%s: %#v, %v", tt.language, set, err)
		}
	}
	empty, err := provider.RulesFor(t.Context(), "empty")
	if err != nil || empty.Rules == nil || len(empty.Rules) != 0 {
		t.Fatalf("explicit empty rule set: %#v, %v", empty, err)
	}
	if _, err := provider.RulesFor(t.Context(), "python"); !errors.Is(err, core.ErrNoCodeRules) {
		t.Fatalf("missing rules: %v", err)
	}
}

func TestRulesForReturnsIndependentSnapshot(t *testing.T) {
	path := writeRules(t, multilingualRules)
	provider, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	read := func(p *Provider) core.CodeRuleSet {
		t.Helper()
		set, err := p.RulesFor(t.Context(), core.CodeLanguageTypeScript)
		if err != nil || len(set.Rules) != 1 {
			t.Fatalf("TypeScript rules: %#v, %v", set, err)
		}
		return set
	}

	set := read(provider)
	set.Rules[0].ID = "changed-in-memory"
	set.Rules[0].Params["paths"].([]any)[0] = "changed-in-memory"
	set.Rules[0].Params["new"] = true
	revised := strings.Replace(multilingualRules, "restricted-import", "changed-on-disk", 1)
	if err := os.WriteFile(path, []byte(revised), 0o600); err != nil {
		t.Fatal(err)
	}
	rule := read(provider).Rules[0]
	if rule.ID != "restricted-import" || rule.Params["paths"].([]any)[0] != "module-a" || len(rule.Params) != 1 {
		t.Fatalf("original snapshot changed: %#v", rule)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(reopened).Rules[0].ID; got != "changed-on-disk" {
		t.Fatalf("reopened rule ID = %q", got)
	}
}

func TestOpenRejectsInvalidRules(t *testing.T) {
	for _, tt := range []struct {
		name, document, want string
	}{
		{"空文件", "", "decode"},
		{"未知版本", "schema_version: 2\nlanguages: {}\n", "schema_version 2"},
		{"无效结构", "schema_version: 1\nlanguages: []\n", "cannot unmarshal"},
		{"未知字段", strings.Replace(multilingualRules, "severity:", "severtiy:", 1), "field severtiy not found"},
		{"重复语言键", "schema_version: 1\nlanguages:\n  java: {rules: []}\n  java: {rules: []}\n", "already defined"},
		{"重复规则 ID", "schema_version: 1\nlanguages:\n  java:\n    rules:\n      - {id: same, kind: one, severity: warning}\n      - {id: same, kind: two, severity: error}\n", "duplicate rule ID"},
		{"多个文档", multilingualRules + "---\nschema_version: 1\nlanguages: {}\n", "single YAML document"},
		{"损坏的尾部", multilingualRules + "---\n[\n", "decode"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeRules(t, tt.document)
			provider, err := Open(path)
			if provider != nil || err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), path) {
				t.Fatalf("Open = %v, %v; want error containing %q", provider, err, tt.want)
			}
		})
	}
}

func TestOpenReportsFileFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yaml")
	if _, err := Open(path); !errors.Is(err, fs.ErrNotExist) || errors.Is(err, core.ErrNoCodeRules) {
		t.Fatalf("missing file: %v", err)
	}
}

func writeRules(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "standards.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
