package ones

import "fmt"

// StatusMapping 仅描述开发阶段；其他 ONES 业务状态不可自动归为已完成。
type StatusMapping struct {
	Pending   []string `json:"pending" yaml:"pending"`
	Running   []string `json:"running" yaml:"running"`
	Completed []string `json:"completed" yaml:"completed"`
}

// Local 将 ONES 状态 ID 映射为开发状态；未知或冲突配置必须显式处理。
func (m StatusMapping) Local(id string) (string, error) {
	if id == "" {
		return "", fmt.Errorf("ONES status ID is empty")
	}
	result := ""
	for _, group := range []struct {
		name string
		ids  []string
	}{{"pending", m.Pending}, {"running", m.Running}, {"completed", m.Completed}} {
		for _, value := range group.ids {
			if value != id {
				continue
			}
			if result != "" && result != group.name {
				return "", fmt.Errorf("ONES status %q has conflicting mappings", id)
			}
			result = group.name
		}
	}
	if result == "" {
		return "", fmt.Errorf("ONES status %q has no development status mapping", id)
	}
	return result, nil
}
