package ones

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type projectChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type fieldChoice struct {
	ID   string `json:"uuid"`
	Name string `json:"name"`
	Type string `json:"value_type_desc"`
	Kind string `json:"field_type_uuid"`
}

// structured 只接受服务端确认成功的结构化结果，避免展示不完整列表。
func structured(raw json.RawMessage, out any) error {
	var result struct {
		Data json.RawMessage `json:"structuredContent"`
	}
	if json.Unmarshal(raw, &result) != nil || len(result.Data) == 0 {
		return fmt.Errorf("ONES MCP 未返回结构化数据")
	}
	var envelope struct {
		Result string `json:"result"`
	}
	if json.Unmarshal(result.Data, &envelope) != nil || envelope.Result != "SUCCESS" {
		return fmt.Errorf("ONES 查询失败")
	}
	return json.Unmarshal(result.Data, out)
}
func chooseLine(reader *bufio.Reader, output io.Writer, prompt string) (string, error) {
	if _, err := fmt.Fprint(output, prompt); err != nil {
		return "", err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("读取选择: %w", err)
	}
	return strings.TrimSpace(line), nil
}
func configureProject(ctx context.Context, client *MCPClient, reader *bufio.Reader, output io.Writer, cfg *Config) error {
	previousProject := cfg.ProjectID
	// 项目搜索上限 50，允许用户以关键词重新搜索，避免静默选择截断结果。
	for {
		q, err := chooseLine(reader, output, "项目名称关键词（直接回车列出项目）: ")
		if err != nil {
			return err
		}
		args := map[string]any{}
		if q != "" {
			args["input"] = q
		}
		raw, err := client.CallTool(ctx, "search_for_projects", args)
		if err != nil {
			return err
		}
		var r struct {
			Data struct {
				List []projectChoice `json:"list"`
			} `json:"data"`
		}
		if err = structured(raw, &r); err != nil {
			return err
		}
		for i, p := range r.Data.List {
			fmt.Fprintf(output, "  %d. %s (%s)\n", i+1, p.Name, p.ID)
		}
		fmt.Fprintln(output, "输入 0 重新搜索；每次最多显示 50 个项目。")
		selected, err := chooseLine(reader, output, "选择项目序号: ")
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(selected)
		if err != nil || n < 0 || n > len(r.Data.List) {
			return fmt.Errorf("无效项目序号")
		}
		if n == 0 {
			continue
		}
		cfg.ProjectID = r.Data.List[n-1].ID
		if cfg.ProjectID == "" {
			return fmt.Errorf("项目缺少 ID")
		}
		break
	}
	var fields []fieldChoice
	cursor := ""
	seen := map[string]bool{}
	for {
		args := map[string]any{"projectID": cfg.ProjectID}
		if cursor != "" {
			args["cursor"] = cursor
		}
		raw, err := client.CallTool(ctx, "get_issue_fields", args)
		if err != nil {
			return err
		}
		var r struct {
			Data struct {
				List []fieldChoice `json:"list"`
				Page struct {
					Next   bool   `json:"hasNextPage"`
					Cursor string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"data"`
		}
		if err = structured(raw, &r); err != nil {
			return err
		}
		fields = append(fields, r.Data.List...)
		if !r.Data.Page.Next {
			break
		}
		next := r.Data.Page.Cursor
		if n, err := strconv.Atoi(next); err == nil {
			next = strconv.Itoa(n + 1)
		}
		if next == "" || seen[next] {
			return fmt.Errorf("无效字段分页游标")
		}
		seen[next] = true
		cursor = next
	}
	if len(fields) == 0 {
		return fmt.Errorf("项目没有可用字段，无法选择映射")
	}
	// 模块和开始前置依赖有明确的 ONES 内置语义；不把无关字段用于章节或验收条件。
	mapping := FieldMapping{}
	if previousProject == cfg.ProjectID {
		mapping = cfg.Fields
	}
	if mapping.Module == "" {
		for _, f := range fields {
			if f.ID == "field054" && f.Kind == "multi_project_module" && f.Type == "multi_reference_object" {
				mapping.Module = f.ID
			}
		}
	}
	if mapping.Dependencies == "" {
		var matches []string
		for _, f := range fields {
			if f.Name == "开始当前工作项需先完成的前置依赖" && f.Kind == "multi_task_link" && f.Type == "multi_reference_object" && f.ID != "" {
				matches = append(matches, f.ID)
			}
		}
		if len(matches) == 1 {
			mapping.Dependencies = matches[0]
		}
	}
	for _, f := range fields {
		if mapping.Status == "" && f.ID == "field005" && f.Kind == "status" && f.Type == "single_reference_object" {
			mapping.Status = f.ID
		}
		if mapping.Description == "" && f.ID == "field002" && f.Kind == "desc" && f.Type == "text" {
			mapping.Description = f.ID
		}
	}
	// 旧附件方案已废弃；读取已有配置时不保留附件映射。
	mapping.Attachments = ""
	cfg.TaskFile = ""
	if mapping.Module != "" {
		fmt.Fprintln(output, "模块：使用 ONES 所属模块字段。")
	} else {
		fmt.Fprintln(output, "模块：未找到匹配的所属模块字段。")
	}
	if mapping.Dependencies != "" {
		fmt.Fprintln(output, "依赖：使用开始前必须完成的前置依赖字段。")
	} else {
		fmt.Fprintln(output, "依赖：未找到唯一的开始前置依赖字段。")
	}
	if mapping.Status != "" {
		fmt.Fprintln(output, "状态：使用 ONES 状态字段。")
	} else {
		fmt.Fprintln(output, "状态：未找到匹配的 ONES 状态字段。")
	}
	if mapping.Description != "" {
		fmt.Fprintln(output, "章节引用：使用描述末尾的受标记区块。")
	} else {
		fmt.Fprintln(output, "章节引用：未找到 ONES 文本描述字段。")
	}
	cfg.Fields = mapping
	return nil
}
