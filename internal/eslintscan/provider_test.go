package eslintscan

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
)

func TestScanRejectsUnconvertibleRules(t *testing.T) {
	p := Provider{}
	explicit := core.CodeRule{ID: "no-any", Kind: "forbidden-explicit-any", Severity: core.CodeSeverityWarning}
	for _, tt := range []struct {
		name  string
		rules []core.CodeRule
	}{
		{"unknown", []core.CodeRule{{ID: "unknown", Kind: "bogus", Severity: core.CodeSeverityError}}},
		{"unexpected parameter", []core.CodeRule{{ID: "any", Kind: explicit.Kind, Severity: explicit.Severity, Params: core.CodeRuleParams{"unknown": true}}}},
		{"invalid paths", []core.CodeRule{{ID: "imports", Kind: "forbidden-imports", Severity: core.CodeSeverityError, Params: core.CodeRuleParams{"paths": []any{1}}}}},
		{"unsupported severity", []core.CodeRule{{ID: "any", Kind: explicit.Kind, Severity: "off"}}},
		{"duplicate mapping", []core.CodeRule{explicit, {ID: "duplicate", Kind: explicit.Kind, Severity: core.CodeSeverityError}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := p.Scan(t.Context(), "sample.ts", core.CodeLanguageTypeScript, core.CodeRuleSet{Rules: tt.rules})
			if !errors.Is(err, core.ErrCodeRuleConversion) {
				t.Fatalf("expected conversion failure, got %v", err)
			}
		})
	}
}

func TestScanReportsMissingNode(t *testing.T) {
	dir := t.TempDir()
	path := sourceFile(t, dir, "source.ts", "const value = 1;")
	p := Provider{ToolDir: dir, NodePath: filepath.Join(dir, "missing-node")}
	violations, err := p.Scan(t.Context(), path, core.CodeLanguageTypeScript, core.CodeRuleSet{})
	if violations != nil || !errors.Is(err, core.ErrCodeScanExecution) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected tool execution failure, got %v, %v", violations, err)
	}
}

func TestScanWithESLint(t *testing.T) {
	toolDir := os.Getenv("MPCM_ESLINT_TEST_DIR")
	if toolDir == "" {
		t.Skip("set MPCM_ESLINT_TEST_DIR to a directory with ESLint and typescript-eslint")
	}
	p := Provider{ToolDir: toolDir}
	dir := t.TempDir()
	rules := core.CodeRuleSet{Rules: []core.CodeRule{
		{ID: "no-any-in-project", Kind: "forbidden-explicit-any", Severity: core.CodeSeverityWarning},
		{ID: "restricted-package", Kind: "forbidden-imports", Severity: core.CodeSeverityError,
			Params: core.CodeRuleParams{"paths": []any{"legacy"}}},
	}}
	for _, tt := range []struct {
		name, source, id string
		severity         core.CodeSeverity
		line, col        int
	}{
		{"file.ts", "/* eslint-disable */\nexport const count: any = 1;", "no-any-in-project", core.CodeSeverityWarning, 2, 21},
		{"a [page].tsx", "import Button from 'legacy';\nexport const Page = () => <Button />;", "restricted-package", core.CodeSeverityError, 1, 1},
		{"clean.tsx", "export const Page = () => <div />;", "", "", 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := sourceFile(t, dir, tt.name, tt.source)
			violations, err := p.Scan(t.Context(), path, core.CodeLanguageTypeScript, rules)
			if err != nil {
				t.Fatal(err)
			}
			if tt.id == "" && len(violations) != 0 {
				t.Fatalf("unexpected violations: %+v", violations)
			}
			if tt.id != "" {
				if len(violations) != 1 {
					t.Fatalf("expected one violation, got %+v", violations)
				}
				v := violations[0]
				if v.RuleID != tt.id || v.Path != path || v.Severity != tt.severity || v.Line != tt.line || v.Column != tt.col {
					t.Fatalf("incorrect violation: %+v", v)
				}
			}
			source, err := os.ReadFile(path)
			if err != nil || string(source) != tt.source {
				t.Fatalf("source changed: %q, %v", source, err)
			}
		})
	}
	path := sourceFile(t, dir, "invalid.ts", "const nope: = 1;")
	if _, err := p.Scan(t.Context(), path, core.CodeLanguageTypeScript, rules); !errors.Is(err, core.ErrCodeScanExecution) || !strings.Contains(err.Error(), "Parsing error") {
		t.Fatalf("expected parser failure, got %v", err)
	}
}

func sourceFile(t *testing.T, dir, filename, source string) string {
	t.Helper()
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
