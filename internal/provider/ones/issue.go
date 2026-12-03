package ones

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"

	pcmcontext "mpcm/internal/context"
	"mpcm/internal/output"
	"mpcm/internal/repository"
)

var issueIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Issue struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Description     string `json:"descriptionText"`
	RichDescription string `json:"description"`
	Project         struct {
		ID string `json:"id"`
	} `json:"project"`
	Status struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"status"`
	Assignee struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"assignee"`
	FieldValues []FieldValue `json:"fieldValues"`
}
type IssueView struct {
	Issue           Issue       `json:"issue"`
	Description     string      `json:"description"`
	DesignRefs      []DesignRef `json:"designRefs"`
	HasDesignRefs   bool        `json:"hasDesignRefs"`
	DescriptionHash string      `json:"descriptionHash"`
}

func openClient(ctx context.Context, root string) (Config, *MCPClient, error) {
	cfg, err := Load(root)
	if err != nil {
		return cfg, nil, err
	}
	if cfg.ProjectID == "" {
		return cfg, nil, fmt.Errorf("请选择 ONES 项目")
	}
	token, err := readToken()
	if err != nil {
		return cfg, nil, err
	}
	client, err := NewMCPClient(cfg.MCP.URL, token, nil)
	if err != nil {
		return cfg, nil, err
	}
	if _, err = client.Initialize(ctx); err != nil {
		return cfg, nil, err
	}
	return cfg, client, nil
}
func fetchIssue(ctx context.Context, cfg Config, client *MCPClient, id string) (IssueView, error) {
	if !issueIDPattern.MatchString(id) {
		return IssueView{}, fmt.Errorf("请提供 ONES 工作项 UUID")
	}
	raw, err := client.CallTool(ctx, "get_issue_details", map[string]any{"issueID": id})
	if err != nil {
		return IssueView{}, err
	}
	var envelope struct {
		Data Issue `json:"data"`
	}
	if err = structured(raw, &envelope); err != nil {
		return IssueView{}, err
	}
	issue := envelope.Data
	if issue.ID != id || issue.Project.ID != cfg.ProjectID {
		return IssueView{}, fmt.Errorf("工作项不存在或不属于所选项目")
	}
	body, refs, found, err := ParseDescription(issue.Description)
	if err != nil {
		return IssueView{}, err
	}
	sum := sha256.Sum256([]byte(issue.Description))
	return IssueView{Issue: issue, Description: body, DesignRefs: refs, HasDesignRefs: found, DescriptionHash: "sha256:" + hex.EncodeToString(sum[:])}, nil
}

// WriteRefs 在一次写入前比较描述哈希，无法阻止其他客户端在检查后并发修改。
func WriteRefs(ctx context.Context, root, id, expected string, refs []DesignRef) (IssueView, error) {
	if expected == "" {
		return IssueView{}, fmt.Errorf("expected description hash is required")
	}
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return IssueView{}, err
	}
	if cfg.Fields.Description != "field002" {
		return IssueView{}, fmt.Errorf("请先映射 ONES 文本描述字段")
	}
	view, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return IssueView{}, err
	}
	if view.DescriptionHash != expected {
		return IssueView{}, fmt.Errorf("工作项描述已改变")
	}
	// 文本视图不能无损表达不同的富文本正文，拒绝以纯文本覆盖它。
	if view.Issue.RichDescription != "" && view.Issue.RichDescription != view.Issue.Description {
		return IssueView{}, fmt.Errorf("工作项包含富文本描述，无法安全保留原格式")
	}
	updated, err := PutDescriptionRefs(view.Issue.Description, refs)
	if err != nil {
		return IssueView{}, err
	}
	return writeDescription(ctx, cfg, client, view, updated)
}

// writeDescription 在提交后读取确认；错误结果未知时绝不自动重试。
func writeDescription(ctx context.Context, cfg Config, client *MCPClient, view IssueView, updated string) (IssueView, error) {
	id := view.Issue.ID
	if cfg.Fields.Description != "field002" {
		return IssueView{}, fmt.Errorf("请先映射 ONES 文本描述字段")
	}
	if view.Issue.RichDescription != "" && view.Issue.RichDescription != view.Issue.Description {
		return IssueView{}, fmt.Errorf("工作项包含富文本描述，无法安全保留原格式")
	}
	raw, err := client.CallTool(ctx, "update_issue", map[string]any{"issueID": id, "fieldValues": []any{map[string]any{"fieldID": cfg.Fields.Description, "value": updated}}})
	if err != nil {
		return IssueView{}, fmt.Errorf("更新结果未知，请重新读取工作项确认: %w", err)
	}
	var response struct {
		Result string `json:"result"`
	}
	if err = structured(raw, &response); err != nil {
		return IssueView{}, fmt.Errorf("更新结果未知，请重新读取工作项确认: %w", err)
	}
	confirmed, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return IssueView{}, fmt.Errorf("更新后无法验证，请重新读取工作项: %w", err)
	}
	if confirmed.Issue.Description != updated {
		return IssueView{}, fmt.Errorf("更新后描述与预期不一致，请重新读取工作项")
	}
	return confirmed, nil
}
func GetIssueView(ctx context.Context, root, id string) (IssueView, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return IssueView{}, err
	}
	return fetchIssue(ctx, cfg, c, id)
}

type ContextSection struct {
	Module  string   `json:"module"`
	Section string   `json:"section"`
	Hash    string   `json:"hash"`
	Content string   `json:"content,omitempty"`
	TaskIDs []string `json:"taskIds"`
}
type IssueContext struct {
	Task         IssueView        `json:"task"`
	Dependencies []IssueView      `json:"dependencies"`
	Project      any              `json:"project"`
	Sections     []ContextSection `json:"sections"`
	ContextHash  string           `json:"contextHash"`
	Budget       map[string]any   `json:"budget"`
}

// dependencyIDs 不将缺失或未知结构视为无依赖，以免遗漏必要的上下文。
func dependencyIDs(issue Issue, fieldID string) ([]string, error) {
	if fieldID == "" {
		return nil, fmt.Errorf("ONES 前置依赖字段未映射")
	}
	for _, field := range issue.FieldValues {
		if field.ID != fieldID {
			continue
		}
		var ids []string
		if err := json.Unmarshal(field.Value, &ids); err != nil || ids == nil {
			return nil, fmt.Errorf("无法解析 ONES 前置依赖字段")
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if !issueIDPattern.MatchString(id) || id == issue.ID || seen[id] {
				return nil, fmt.Errorf("无效或重复的前置依赖")
			}
			seen[id] = true
		}
		return ids, nil
	}
	return nil, fmt.Errorf("ONES 工作项详情未返回前置依赖字段，无法确认上下文完整")
}

// BuildIssueContext 合并当前工作项和直接依赖的章节；缺少任何必需数据均报错。
func BuildIssueContext(ctx context.Context, root, id string, max int) (IssueContext, error) {
	if max < 1 {
		return IssueContext{}, fmt.Errorf("invalid context budget")
	}
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return IssueContext{}, err
	}
	task, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return IssueContext{}, err
	}
	if !task.HasDesignRefs {
		return IssueContext{}, fmt.Errorf("工作项描述缺少章节引用区块")
	}
	deps, err := dependencyIDs(task.Issue, cfg.Fields.Dependencies)
	if err != nil {
		return IssueContext{}, err
	}
	project, _, err := repository.ReadProject(root)
	if err != nil {
		return IssueContext{}, err
	}
	result := IssueContext{Task: task, Dependencies: []IssueView{}, Project: project, Sections: []ContextSection{}}
	sources := []IssueView{task}
	for _, dep := range deps {
		view, err := fetchIssue(ctx, cfg, client, dep)
		if err != nil {
			return IssueContext{}, err
		}
		if !view.HasDesignRefs {
			return IssueContext{}, fmt.Errorf("依赖工作项 %s 缺少章节引用区块", dep)
		}
		result.Dependencies = append(result.Dependencies, view)
		sources = append(sources, view)
	}
	indices := map[string]int{}
	for _, item := range sources {
		for _, ref := range item.DesignRefs {
			key := ref.Module + "/" + ref.Section
			if ix, ok := indices[key]; ok {
				result.Sections[ix].TaskIDs = append(result.Sections[ix].TaskIDs, item.Issue.ID)
				continue
			}
			data, err := repository.ReadDesignFile(root, ref.Module)
			if err != nil {
				return IssueContext{}, err
			}
			sections, err := pcmcontext.Sections(data)
			if err != nil {
				return IssueContext{}, err
			}
			found := false
			for _, sec := range sections {
				if sec.ID == ref.Section {
					indices[key] = len(result.Sections)
					result.Sections = append(result.Sections, ContextSection{ref.Module, ref.Section, sec.Hash, string(data[sec.Start:sec.End]), []string{item.Issue.ID}})
					found = true
					break
				}
			}
			if !found {
				return IssueContext{}, fmt.Errorf("设计章节不存在: %s", key)
			}
		}
	}
	// 设计哈希排除状态、执行人等运行信息，完成验收前仍需重新读取核对。
	type definition struct {
		ID          string      `json:"id"`
		Title       string      `json:"title"`
		Description string      `json:"description"`
		Refs        []DesignRef `json:"refs"`
	}
	definitions := []definition{}
	for _, item := range sources {
		definitions = append(definitions, definition{item.Issue.ID, item.Issue.Title, item.Description, item.DesignRefs})
	}
	canonical, err := json.Marshal(struct {
		Project  any              `json:"project"`
		Tasks    []definition     `json:"tasks"`
		Sections []ContextSection `json:"sections"`
	}{project, definitions, result.Sections})
	if err != nil {
		return IssueContext{}, err
	}
	sum := sha256.Sum256(canonical)
	result.ContextHash = "sha256:" + hex.EncodeToString(sum[:])
	estimated := 0
	for {
		result.Budget = map[string]any{"requested": max, "estimated": estimated, "method": "utf8-byte-proxy", "complete": true}
		var buf bytes.Buffer
		if err := output.Write(&buf, output.Response{OK: true, Data: result}); err != nil {
			return IssueContext{}, err
		}
		if buf.Len() == estimated {
			break
		}
		estimated = buf.Len()
	}
	if estimated > max {
		return IssueContext{}, fmt.Errorf("context budget exceeded: need %d bytes, limit %d", estimated, max)
	}
	return result, nil
}

// Workflows 是只读查询；不推断可用流转或将本地状态当作远端锁。
func Workflows(ctx context.Context, root, id string) (json.RawMessage, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	if _, err = fetchIssue(ctx, cfg, c, id); err != nil {
		return nil, err
	}
	return c.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
}
