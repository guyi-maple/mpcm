// Package domain 包含项目定义及其业务规则。
package domain

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const MaxInputBytes = 10 << 20

var validID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

type Module struct {
	ID           string   `yaml:"id" json:"id"`
	Name         string   `yaml:"name" json:"name"`
	Dependencies []string `yaml:"dependencies" json:"dependencies"`
}
type Project struct {
	SchemaVersion int               `yaml:"schemaVersion" json:"schemaVersion"`
	ID            string            `yaml:"id" json:"id"`
	Name          string            `yaml:"name" json:"name"`
	Objective     string            `yaml:"objective" json:"objective"`
	Technology    map[string]string `yaml:"technology" json:"technology"`
	Constraints   []string          `yaml:"constraints" json:"constraints"`
	Modules       []Module          `yaml:"iterations" json:"iterations"`
}

// ParseProject 严格限制输入、字段、别名与项目依赖。
func ParseProject(data []byte) (Project, error) {
	var p Project
	if len(data) > MaxInputBytes {
		return p, fmt.Errorf("project input exceeds %d bytes", MaxInputBytes)
	}
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil {
		return p, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return p, fmt.Errorf("multiple YAML documents are not allowed")
	}
	if err := checkNode(&doc); err != nil {
		return p, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return p, fmt.Errorf("project must be a mapping")
	}
	if err := requireKeys(doc.Content[0], "schemaVersion", "id", "name", "objective", "technology", "constraints", "iterations"); err != nil {
		return p, err
	}
	for _, key := range []string{"id", "name", "objective"} {
		if err := stringNode(mappingValue(doc.Content[0], key)); err != nil {
			return p, fmt.Errorf("%s: %w", key, err)
		}
	}
	technology := mappingValue(doc.Content[0], "technology")
	if technology.Kind == yaml.MappingNode {
		for i := 1; i < len(technology.Content); i += 2 {
			if err := stringNode(technology.Content[i]); err != nil {
				return p, fmt.Errorf("technology: %w", err)
			}
		}
	}
	constraints := mappingValue(doc.Content[0], "constraints")
	if constraints.Kind == yaml.SequenceNode {
		for _, n := range constraints.Content {
			if err := stringNode(n); err != nil {
				return p, fmt.Errorf("constraints: %w", err)
			}
		}
	}
	modules := mappingValue(doc.Content[0], "iterations")
	if modules == nil || modules.Kind != yaml.SequenceNode {
		return p, fmt.Errorf("iterations must be a sequence")
	}
	for _, m := range modules.Content {
		if m.Kind != yaml.MappingNode {
			return p, fmt.Errorf("iteration must be a mapping")
		}
		if err := requireKeys(m, "id", "name", "dependencies"); err != nil {
			return p, err
		}
		for _, key := range []string{"id", "name"} {
			if err := stringNode(mappingValue(m, key)); err != nil {
				return p, fmt.Errorf("iteration %s: %w", key, err)
			}
		}
		d := mappingValue(m, "dependencies")
		if d.Kind != yaml.SequenceNode {
			return p, fmt.Errorf("iteration dependencies must be a sequence")
		}
		for _, n := range d.Content {
			if err := stringNode(n); err != nil {
				return p, fmt.Errorf("iteration dependency: %w", err)
			}
		}
	}
	if mappingValue(doc.Content[0], "technology").Kind != yaml.MappingNode || mappingValue(doc.Content[0], "constraints").Kind != yaml.SequenceNode {
		return p, fmt.Errorf("invalid technology or constraints")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&p); err != nil {
		return p, err
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	return p, nil
}
func stringNode(n *yaml.Node) error {
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
		return fmt.Errorf("must be a string")
	}
	return nil
}

func mappingValue(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
func requireKeys(n *yaml.Node, keys ...string) error {
	for _, k := range keys {
		v := mappingValue(n, k)
		if v == nil || v.Tag == "!!null" {
			return fmt.Errorf("missing required field %s", k)
		}
	}
	return nil
}
func checkNode(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return fmt.Errorf("YAML aliases and anchors are not supported")
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return fmt.Errorf("mapping keys must be strings")
			}
			if seen[k.Value] {
				return fmt.Errorf("duplicate key %q", k.Value)
			}
			seen[k.Value] = true
		}
	}
	for _, c := range n.Content {
		if err := checkNode(c); err != nil {
			return err
		}
	}
	return nil
}

// Validate 检查 ID、模块引用以及完整的循环依赖路径。
func (p Project) Validate() error {
	if p.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schemaVersion %d", p.SchemaVersion)
	}
	if !validID.MatchString(p.ID) {
		return fmt.Errorf("invalid project id %q", p.ID)
	}
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Objective) == "" {
		return fmt.Errorf("name and objective are required")
	}
	ids := make(map[string]Module, len(p.Modules))
	for _, m := range p.Modules {
		if !validID.MatchString(m.ID) {
			return fmt.Errorf("invalid iteration id %q", m.ID)
		}
		if strings.TrimSpace(m.Name) == "" {
			return fmt.Errorf("iteration %s has empty name", m.ID)
		}
		if _, ok := ids[m.ID]; ok {
			return fmt.Errorf("duplicate iteration %s", m.ID)
		}
		ids[m.ID] = m
	}
	for _, m := range p.Modules {
		seen := map[string]bool{}
		for _, d := range m.Dependencies {
			if _, ok := ids[d]; !ok {
				return fmt.Errorf("iteration %s depends on missing iteration %s", m.ID, d)
			}
			if seen[d] {
				return fmt.Errorf("duplicate dependency %s", d)
			}
			seen[d] = true
		}
	}
	states := map[string]int{}
	var stack []string
	var visit func(string) error
	visit = func(id string) error {
		if states[id] == 1 {
			i := 0
			for stack[i] != id {
				i++
			}
			return fmt.Errorf("iteration dependency cycle: %s", strings.Join(append(append([]string{}, stack[i:]...), id), " -> "))
		}
		if states[id] == 2 {
			return nil
		}
		states[id] = 1
		stack = append(stack, id)
		for _, d := range ids[id].Dependencies {
			if err := visit(d); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		states[id] = 2
		return nil
	}
	for _, m := range p.Modules {
		if err := visit(m.ID); err != nil {
			return err
		}
	}
	return nil
}

// ValidateYAMLStructure 拒绝重复键和别名，供其他输入契约复用。
func ValidateYAMLStructure(node *yaml.Node) error { return checkNode(node) }
