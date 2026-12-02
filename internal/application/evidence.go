package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
)

type EvidenceCheck struct {
	Criterion string `yaml:"criterion" json:"criterion"`
	Passed    bool   `yaml:"passed" json:"passed"`
	Evidence  string `yaml:"evidence" json:"evidence"`
}
type EvidenceTest struct {
	Command  string `yaml:"command" json:"command"`
	ExitCode *int   `yaml:"exitCode" json:"exitCode"`
	Summary  string `yaml:"summary" json:"summary"`
}
type Evidence struct {
	SchemaVersion int             `yaml:"schemaVersion" json:"schemaVersion"`
	ContextHash   string          `yaml:"contextHash" json:"contextHash"`
	CodeRevision  string          `yaml:"codeRevision" json:"codeRevision"`
	Checks        []EvidenceCheck `yaml:"checks" json:"checks"`
	Tests         []EvidenceTest  `yaml:"tests" json:"tests"`
}

// parseEvidence 只核验声明的结构与覆盖范围，不能证明测试确实运行。
func parseEvidence(data []byte, task domain.Task, expected string) (Evidence, error) {
	var e Evidence
	if len(data) > domain.MaxInputBytes {
		return e, fmt.Errorf("evidence too large")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return e, err
	}
	if err := domain.ValidateYAMLStructure(&doc); err != nil {
		return e, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return e, fmt.Errorf("invalid evidence document")
	}
	fields := map[string]*yaml.Node{}
	root := doc.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		fields[root.Content[i].Value] = root.Content[i+1]
	}
	for _, key := range []string{"schemaVersion", "contextHash", "codeRevision", "checks", "tests"} {
		if fields[key] == nil || fields[key].Tag == "!!null" {
			return e, fmt.Errorf("missing evidence field %s", key)
		}
	}
	if fields["checks"].Kind != yaml.SequenceNode || fields["tests"].Kind != yaml.SequenceNode {
		return e, fmt.Errorf("checks and tests must be arrays")
	}
	for _, c := range fields["checks"].Content {
		if c.Kind != yaml.MappingNode {
			return e, fmt.Errorf("invalid check")
		}
		found := false
		for i := 0; i < len(c.Content); i += 2 {
			if c.Content[i].Value == "passed" {
				found = c.Content[i+1].Tag == "!!bool"
			}
		}
		if !found {
			return e, fmt.Errorf("check passed must be explicit boolean")
		}
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&e); err != nil {
		return e, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return e, fmt.Errorf("multiple YAML documents not allowed")
	}
	if e.SchemaVersion != 1 || e.ContextHash != expected || strings.TrimSpace(e.CodeRevision) == "" || e.Checks == nil || e.Tests == nil {
		return e, fmt.Errorf("invalid evidence schema or context hash")
	}
	checks := map[string]bool{}
	for _, c := range e.Checks {
		if strings.TrimSpace(c.Criterion) == "" || strings.TrimSpace(c.Evidence) == "" || checks[c.Criterion] {
			return e, fmt.Errorf("invalid evidence check")
		}
		checks[c.Criterion] = true
	}
	for _, criterion := range task.AcceptanceCriteria {
		if !checks[criterion] {
			return e, fmt.Errorf("missing criterion %s", criterion)
		}
	}
	if len(e.Tests) == 0 {
		return e, fmt.Errorf("at least one test or explicit manual verification entry is required")
	}
	for _, test := range e.Tests {
		if strings.TrimSpace(test.Command) == "" || test.ExitCode == nil || strings.TrimSpace(test.Summary) == "" {
			return e, fmt.Errorf("invalid test evidence")
		}
	}
	return e, nil
}
func evidencePassed(e Evidence) bool {
	for _, c := range e.Checks {
		if !c.Passed {
			return false
		}
	}
	for _, t := range e.Tests {
		if t.ExitCode == nil || *t.ExitCode != 0 {
			return false
		}
	}
	return true
}

// taskContextHash 只包含项目定义、任务定义和显式设计引用，不含运行状态。
func taskContextHash(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var project, definition string
	if err := tx.QueryRowContext(ctx, `SELECT sha256 FROM file_index WHERE relative_path='.project/project.yaml'`).Scan(&project); err != nil {
		return "", err
	}
	if err := tx.QueryRowContext(ctx, `SELECT definition_hash FROM tasks WHERE id=?`, id).Scan(&definition); err != nil {
		return "", err
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.module_id,r.section_id,COALESCE(s.content_hash,'') FROM task_design_refs r LEFT JOIN design_sections s ON s.module_id=r.module_id AND s.section_id=r.section_id WHERE r.task_id=? ORDER BY r.module_id,r.section_id`, id)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	refs := [][3]string{}
	for rows.Next() {
		var r [3]string
		if err = rows.Scan(&r[0], &r[1], &r[2]); err != nil {
			return "", err
		}
		if r[2] == "" {
			return "", ErrNotReady
		}
		refs = append(refs, r)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	b, err := json.Marshal(struct {
		Project string      `json:"project"`
		Task    string      `json:"task"`
		Refs    [][3]string `json:"refs"`
	}{project, definition, refs})
	if err != nil {
		return "", err
	}
	return "sha256:" + hash(b), nil
}
