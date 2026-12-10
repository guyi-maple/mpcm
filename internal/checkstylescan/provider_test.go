package checkstylescan

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpcm/internal/core"
)

func TestScanRejectsUnconvertibleRules(t *testing.T) {
	noStar := core.CodeRule{ID: "no-wildcards", Kind: "forbidden-star-imports", Severity: core.CodeSeverityError}
	for _, tt := range []struct {
		name  string
		rules []core.CodeRule
	}{
		{"unknown kind", []core.CodeRule{{ID: "custom", Kind: "unknown", Severity: core.CodeSeverityWarning}}},
		{"parameter not accepted", []core.CodeRule{{ID: noStar.ID, Kind: noStar.Kind, Severity: noStar.Severity, Params: core.CodeRuleParams{"allow": true}}}},
		{"invalid max", []core.CodeRule{{ID: "length", Kind: "max-line-length", Severity: core.CodeSeverityError, Params: core.CodeRuleParams{"max": "80"}}}},
		{"duplicate mapping", []core.CodeRule{noStar, {ID: "duplicate", Kind: noStar.Kind, Severity: noStar.Severity}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := (Provider{}).Scan(t.Context(), "Input.java", core.CodeLanguageJava, core.CodeRuleSet{Rules: tt.rules})
			if !errors.Is(err, core.ErrCodeRuleConversion) {
				t.Fatalf("expected conversion failure, got %v", err)
			}
		})
	}
}

func TestScanReportsMissingJava(t *testing.T) {
	dir := t.TempDir()
	path := writeSource(t, dir, "Source.java", "class Source {}\n")
	p := Provider{JavaPath: filepath.Join(dir, "missing-java"), JarPath: filepath.Join(dir, "checkstyle.jar")}
	found, err := p.Scan(t.Context(), path, core.CodeLanguageJava, core.CodeRuleSet{})
	if found != nil || !errors.Is(err, core.ErrCodeScanExecution) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected execution failure, got %v, %v", found, err)
	}
}

func TestDecodeReportRejectsIncompleteScan(t *testing.T) {
	for _, tt := range []struct {
		name, output string
		exitCode     int
	}{
		{"invalid document", "<checkstyle>", 0},
		{"wrong file", `<checkstyle><file name="other.java"/></checkstyle>`, 0},
		{"tool exception", `<checkstyle><file name="Input.java"><exception/></file></checkstyle>`, 0},
		{"nonviolations exit", `<checkstyle><file name="Input.java"/></checkstyle>`, 254},
	} {
		t.Run(tt.name, func(t *testing.T) {
			found, err := decodeReport([]byte(tt.output), "Input.java", "Input.java", tt.exitCode, nil)
			if found != nil || err == nil {
				t.Fatalf("expected report error, got %+v, %v", found, err)
			}
		})
	}
}

func TestScanWithCheckstyle(t *testing.T) {
	jar := os.Getenv("MPCM_CHECKSTYLE_TEST_JAR")
	if jar == "" {
		t.Skip("set MPCM_CHECKSTYLE_TEST_JAR to a standalone Checkstyle JAR")
	}
	p := Provider{JarPath: jar}
	dir := t.TempDir()
	rules := core.CodeRuleSet{Rules: []core.CodeRule{
		{ID: "java-no-star", Kind: "forbidden-star-imports", Severity: core.CodeSeverityError},
		{ID: "java-line-limit", Kind: "max-line-length", Severity: core.CodeSeverityWarning, Params: core.CodeRuleParams{"max": 30}},
	}}
	for _, tt := range []struct {
		name, source string
		want         []core.CodeViolation
	}{
		{"Code.java", "import java.util.*;\nclass Code {} // a comment long enough for the rule\n", []core.CodeViolation{
			{Line: 1, Column: 17, RuleID: "java-no-star", Severity: core.CodeSeverityError},
			{Line: 2, Column: 1, RuleID: "java-line-limit", Severity: core.CodeSeverityWarning},
		}},
		{"Warning.java", "class Warning {} // a comment long enough for the rule\n", []core.CodeViolation{
			{Line: 1, Column: 1, RuleID: "java-line-limit", Severity: core.CodeSeverityWarning},
		}},
		{"Clean.java", "class Clean {}\n", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeSource(t, dir, tt.name, tt.source)
			found, err := p.Scan(t.Context(), path, core.CodeLanguageJava, rules)
			if err != nil || len(found) != len(tt.want) {
				t.Fatalf("unexpected scan result: %+v, %v", found, err)
			}
			for i, want := range tt.want {
				got := found[i]
				if got.Path != path || got.Message == "" || got.RuleID != want.RuleID || got.Severity != want.Severity || got.Line != want.Line || got.Column != want.Column {
					t.Fatalf("incorrect finding: %+v", got)
				}
			}
			content, err := os.ReadFile(path)
			if err != nil || string(content) != tt.source {
				t.Fatalf("source changed: %q, %v", content, err)
			}
		})
	}

	path := writeSource(t, dir, "Broken.java", "class Broken { int = }\n")
	// 即使规则集为空，单文件解析失败也不能当作通过。
	if found, err := p.Scan(t.Context(), path, core.CodeLanguageJava, core.CodeRuleSet{}); found != nil || !errors.Is(err, core.ErrCodeScanExecution) || !strings.Contains(err.Error(), "parsing file") {
		t.Fatalf("expected parse failure, got %+v, %v", found, err)
	}
}

func writeSource(t *testing.T, dir, filename, contents string) string {
	t.Helper()
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
