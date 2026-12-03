package application

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
)

type evidenceCheck struct {
	Criterion string `yaml:"criterion"`
	Passed    *bool  `yaml:"passed"`
	Evidence  string `yaml:"evidence"`
}
type evidenceTest struct {
	Command  string `yaml:"command"`
	ExitCode *int   `yaml:"exitCode"`
	Summary  string `yaml:"summary"`
}
type taskEvidence struct {
	SchemaVersion int             `yaml:"schemaVersion"`
	ContextHash   string          `yaml:"contextHash"`
	CodeRevision  string          `yaml:"codeRevision"`
	Checks        []evidenceCheck `yaml:"checks"`
	Tests         []evidenceTest  `yaml:"tests"`
}

// 证据只校验声明是否完整，不能替代实际执行测试。
func parseEvidence(data []byte, task domain.StoredTask, requirePass bool) (taskEvidence, error) {
	var result taskEvidence
	var node yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&node); err != nil {
		return result, fmt.Errorf("invalid evidence: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return result, fmt.Errorf("invalid evidence: multiple documents")
	}
	if err := domain.ValidateYAMLStructure(&node); err != nil {
		return result, fmt.Errorf("invalid evidence: %w", err)
	}
	strict := yaml.NewDecoder(bytes.NewReader(data))
	strict.KnownFields(true)
	if err := strict.Decode(&result); err != nil {
		return result, fmt.Errorf("invalid evidence: %w", err)
	}
	if result.SchemaVersion != 1 || strings.TrimSpace(result.ContextHash) == "" || strings.TrimSpace(result.CodeRevision) == "" || result.Checks == nil || len(result.Tests) == 0 {
		return result, fmt.Errorf("invalid evidence: missing required fields or tests")
	}
	seen := map[string]bool{}
	for _, check := range result.Checks {
		if strings.TrimSpace(check.Criterion) == "" || check.Passed == nil || strings.TrimSpace(check.Evidence) == "" || seen[check.Criterion] {
			return result, fmt.Errorf("invalid evidence check")
		}
		seen[check.Criterion] = true
		if requirePass && !*check.Passed {
			return result, fmt.Errorf("acceptance check failed: %s", check.Criterion)
		}
	}
	for _, criterion := range task.AcceptanceCriteria {
		if !seen[criterion] {
			return result, fmt.Errorf("missing acceptance check: %s", criterion)
		}
	}
	for _, test := range result.Tests {
		if strings.TrimSpace(test.Command) == "" || test.ExitCode == nil || strings.TrimSpace(test.Summary) == "" {
			return result, fmt.Errorf("invalid evidence test")
		}
		if requirePass && *test.ExitCode != 0 {
			return result, fmt.Errorf("evidence test failed: %s", test.Command)
		}
	}
	if result.ContextHash != task.State.AcceptedContextHash {
		return result, fmt.Errorf("evidence context hash does not match claimed context")
	}
	return result, nil
}
