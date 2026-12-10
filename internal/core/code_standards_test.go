package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCodeStandardsYAMLAndLanguageLookup(t *testing.T) {
	const document = `
schema_version: 1
languages:
  typescript:
    rules:
      - id: restricted-imports
        kind: forbidden-imports
        severity: error
        params:
          paths: ["module-a", "module-b"]
          ignore_case: false
          max: 2
  java:
    rules: []
`
	var standards CodeStandards
	if err := yaml.Unmarshal([]byte(document), &standards); err != nil {
		t.Fatal(err)
	}
	if err := standards.Validate(); err != nil {
		t.Fatal(err)
	}
	set, err := standards.RuleSet(CodeLanguageTypeScript)
	if err != nil {
		t.Fatal(err)
	}
	want := CodeRuleParams{"paths": []any{"module-a", "module-b"}, "ignore_case": false, "max": 2}
	if len(set.Rules) != 1 || !reflect.DeepEqual(set.Rules[0].Params, want) {
		t.Fatalf("unexpected TypeScript rule set: %#v", set)
	}
	set, err = standards.RuleSet(CodeLanguageJava)
	if err != nil || len(set.Rules) != 0 {
		t.Fatalf("explicit empty rule set: %#v, %v", set, err)
	}
	if _, err := standards.RuleSet("python"); !errors.Is(err, ErrNoCodeRules) {
		t.Fatalf("missing language: %v", err)
	}
}

func TestCodeStandardsValidate(t *testing.T) {
	valid := CodeRule{ID: "sample", Kind: "adapter-defined-rule", Severity: CodeSeverityWarning}
	for _, tt := range []struct {
		name    string
		version int
		rules   []CodeRule
		want    string
	}{
		{"未知版本", 2, []CodeRule{valid}, "schema_version"},
		{"缺少列表", 1, nil, "rules list"},
		{"重复 ID", 1, []CodeRule{valid, valid}, "duplicate rule ID"},
		{"缺少规则类型", 1, []CodeRule{{ID: valid.ID, Severity: valid.Severity}}, "id and kind"},
		{"无效级别", 1, []CodeRule{{ID: valid.ID, Kind: valid.Kind, Severity: "fatal"}}, "invalid severity"},
		{"嵌套参数", 1, []CodeRule{{ID: valid.ID, Kind: valid.Kind, Severity: valid.Severity,
			Params: CodeRuleParams{"paths": []any{[]any{"nested"}}}}}, "invalid parameter"},
		{"适配器规则类型", 1, []CodeRule{valid}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			standards := CodeStandards{
				SchemaVersion: tt.version,
				Languages:     map[CodeLanguage]CodeRuleSet{CodeLanguageJava: {Rules: tt.rules}},
			}
			err := standards.Validate()
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestCodeViolationJSON(t *testing.T) {
	data, err := json.Marshal(CodeViolation{
		Path: "example.ts", Line: 3, Column: 7, RuleID: "restricted-imports",
		Severity: CodeSeverityError, Message: "restricted import",
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"path":"example.ts","line":3,"column":7,"rule_id":"restricted-imports","severity":"error","message":"restricted import"}`
	if string(data) != want {
		t.Fatalf("unexpected violation JSON: %s", data)
	}
}

func TestCodeScanErrorClassification(t *testing.T) {
	cause := errors.New("scanner diagnostic")
	kinds := []error{ErrNoCodeRules, ErrCodeRuleConversion, ErrCodeScanExecution}
	for _, kind := range kinds {
		err := fmt.Errorf("%w: %w", kind, cause)
		if !errors.Is(err, cause) {
			t.Fatalf("lost underlying error: %v", err)
		}
		for _, other := range kinds {
			if errors.Is(err, other) != (kind == other) {
				t.Errorf("wrong classification of %v against %v", err, other)
			}
		}
	}
}
