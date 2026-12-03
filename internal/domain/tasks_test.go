package domain

import (
	"strings"
	"testing"
)

const taskExample = `schemaVersion: 1
iterationId: core
tasks:
  - id: CORE-01
    title: 实现功能
    description: 完成接口
    designRefs: []
    acceptanceCriteria: [测试通过]
`

func TestParseTasks(t *testing.T) {
	f, err := ParseTasks([]byte(taskExample))
	if err != nil || len(f.Tasks) != 1 || f.Tasks[0].Priority != "normal" {
		t.Fatalf("解析任务失败: %+v %v", f, err)
	}
	tests := []struct{ name, input string }{{"missing refs", strings.Replace(taskExample, "    designRefs: []\n", "", 1)}, {"unknown field", taskExample + "    unexpected: true\n"}, {"duplicate", strings.Replace(taskExample, "    title:", "    id: OTHER\n    title:", 1)}, {"wrong criterion type", strings.Replace(taskExample, "[测试通过]", "[1]", 1)}, {"bad priority", taskExample + "    priority: urgent\n"}, {"alias", strings.Replace(taskExample, "designRefs: []", "designRefs: &refs []", 1)}}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseTasks([]byte(tc.input)); err == nil {
				t.Fatal("应拒绝无效定义")
			}
		})
	}
}
func TestTaskCycle(t *testing.T) {
	input := taskExample + "    dependencies: [CORE-02]\n  - id: CORE-02\n    title: 另一个任务\n    description: 实现\n    designRefs: []\n    acceptanceCriteria: []\n    dependencies: [CORE-01]\n"
	_, err := ParseTasks([]byte(input))
	if err == nil || !strings.Contains(err.Error(), "CORE-01 -> CORE-02 -> CORE-01") {
		t.Fatalf("循环错误: %v", err)
	}
}
