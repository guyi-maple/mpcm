package ones

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FieldMapping 保存 ONES 属性 ID；章节引用保存在描述的标记区块中。
type FieldMapping struct {
	Module             string `json:"module" yaml:"module"`
	DesignRefs         string `json:"designRefs" yaml:"designRefs"`
	Dependencies       string `json:"dependencies" yaml:"dependencies"`
	AcceptanceCriteria string `json:"acceptanceCriteria" yaml:"acceptanceCriteria"`
	Status             string `json:"status,omitempty" yaml:"status,omitempty"`
	Attachments        string `json:"attachments,omitempty" yaml:"attachments,omitempty"`
	Description        string `json:"description,omitempty" yaml:"description,omitempty"`
}
type DesignRef struct {
	Module  string `json:"iteration"`
	Section string `json:"section"`
}
type TaskFields struct {
	Module             string
	DesignRefs         []DesignRef
	Dependencies       []string
	AcceptanceCriteria []string
}
type FieldValue struct {
	ID    string          `json:"fieldID"`
	Value json.RawMessage `json:"value"`
}

// Decode 拒绝缺失或重复的必需字段，避免把不完整的工作项当作可执行任务。
func (m FieldMapping) Decode(values []FieldValue) (TaskFields, error) {
	keys := []string{m.Module, m.DesignRefs, m.Dependencies, m.AcceptanceCriteria}
	ids := map[string]bool{}
	for _, id := range keys {
		if strings.TrimSpace(id) == "" || ids[id] {
			return TaskFields{}, fmt.Errorf("ONES field IDs must be nonempty and distinct")
		}
		ids[id] = true
	}
	fields := map[string]json.RawMessage{}
	for _, v := range values {
		if ids[v.ID] {
			if _, ok := fields[v.ID]; ok {
				return TaskFields{}, fmt.Errorf("duplicate ONES field %s", v.ID)
			}
			fields[v.ID] = v.Value
		}
	}
	read := func(id string, out any) error {
		raw, ok := fields[id]
		if !ok {
			return fmt.Errorf("missing ONES field %s", id)
		}
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return fmt.Errorf("ONES field %s must be text", id)
		}
		if err := json.Unmarshal([]byte(text), out); err != nil {
			return fmt.Errorf("invalid JSON in ONES field %s", id)
		}
		return nil
	}
	var out TaskFields
	raw, ok := fields[m.Module]
	if !ok || json.Unmarshal(raw, &out.Module) != nil || strings.TrimSpace(out.Module) == "" || out.Module != strings.TrimSpace(out.Module) {
		return out, fmt.Errorf("invalid ONES module field")
	}
	if err := read(m.DesignRefs, &out.DesignRefs); err != nil {
		return out, err
	}
	if err := read(m.Dependencies, &out.Dependencies); err != nil {
		return out, err
	}
	if err := read(m.AcceptanceCriteria, &out.AcceptanceCriteria); err != nil {
		return out, err
	}
	if out.DesignRefs == nil || out.Dependencies == nil || out.AcceptanceCriteria == nil {
		return out, fmt.Errorf("ONES task arrays cannot be null")
	}
	for _, ref := range out.DesignRefs {
		if strings.TrimSpace(ref.Module) == "" || strings.TrimSpace(ref.Section) == "" {
			return out, fmt.Errorf("invalid ONES design reference")
		}
	}
	return out, nil
}
