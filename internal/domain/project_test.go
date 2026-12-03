package domain

import (
	"strings"
	"testing"
)

const validProject = `schemaVersion: 1
id: demo
name: 示例
objective: 测试
technology: {language: Go}
constraints: []
iterations:
  - id: a
    name: 模块 A
    dependencies: []
  - id: b
    name: 模块 B
    dependencies: [a]
`

func TestParseProject(t *testing.T) {
	p, err := ParseProject([]byte(validProject))
	if err != nil || len(p.Modules) != 2 {
		t.Fatalf("项目解析失败: %v", err)
	}
	cases := []struct{ name, input, contains string }{
		{"duplicate", strings.Replace(validProject, "id: demo", "id: demo\nid: other", 1), "duplicate"},
		{"unknown", validProject + "unknown: value\n", "field"},
		{"id", strings.Replace(validProject, "id: demo", "id: ../bad", 1), "invalid project id"},
		{"missing", strings.Replace(validProject, "objective: 测试\n", "", 1), "objective"},
		{"reference", strings.Replace(validProject, "dependencies: [a]", "dependencies: [missing]", 1), "missing"},
		{"cycle", strings.Replace(validProject, "dependencies: []", "dependencies: [b]", 1), "a -> b -> a"},
		{"alias", strings.Replace(validProject, "constraints: []", "constraints: &x []", 1), "anchors"},
		{"multiple", validProject + "---\nid: other\n", "multiple"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProject([]byte(tc.input))
			if err == nil || !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("错误 = %v", err)
			}
		})
	}
}
