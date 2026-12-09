package onestask

import (
	"encoding/json"
	"fmt"

	"mpcm/internal/core"
)

// FromSettings 将 ONES 配置解析及状态映射限制在 provider 内。
func FromSettings(settings map[string]string) (Provider, error) {
	var mapping map[string]string
	if raw := settings["status_map"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
			return Provider{}, fmt.Errorf("invalid ONES status mapping: %w", err)
		}
		for id, status := range mapping {
			if id == "" || !core.ValidTaskStatus(core.TaskStatus(status)) {
				return Provider{}, fmt.Errorf("invalid ONES status mapping for %q", id)
			}
		}
	}
	workflow, err := ParseWorkflowConfig(settings["workflow_config"])
	if err != nil {
		return Provider{}, err
	}
	return Provider{Client: HTTPClient{URL: settings["url"], TokenFile: settings["token_file"]}, ProjectID: settings["project"], IssueTypeID: settings["issue_type"], StatusMap: mapping, Workflow: workflow}, nil
}
func MergeSettings(old, next map[string]string) {
	if old["project"] == next["project"] && old["url"] == next["url"] && old["workflow_config"] != "" {
		next["workflow_config"] = old["workflow_config"]
	}
}
