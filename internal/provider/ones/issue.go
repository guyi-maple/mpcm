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
	"mpcm/internal/workspace"
)

var refID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

var issueIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Issue struct {
	ID               string `json:"id"`
	DisplayID        string `json:"displayID,omitempty"`
	HumanReadableKey string `json:"humanReadableKey,omitempty"`
	Title            string `json:"title"`
	Description      string `json:"descriptionText"`
	RichDescription  string `json:"description"`
	Project          struct {
		ID string `json:"id"`
	} `json:"project"`
	IssueType struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"issueType"`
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

// fetchIssueCurrent 只读取工作项正文，章节引用由本地任务文件提供。
func fetchIssueCurrent(ctx context.Context, cfg Config, client *MCPClient, id string) (IssueView, error) {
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
	body := issue.Description
	if body == "" && issue.RichDescription != "" {
		body = issue.RichDescription
	}
	sum := sha256.Sum256([]byte(issue.Description))
	return IssueView{Issue: issue, Description: body, DesignRefs: nil, HasDesignRefs: false, DescriptionHash: "sha256:" + hex.EncodeToString(sum[:])}, nil
}

func GetIssueView(ctx context.Context, root, id string) (IssueView, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return IssueView{}, err
	}
	return fetchIssueCurrent(ctx, cfg, c, id)
}

type ContextSection struct {
	Module  string   `json:"iteration"`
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
	stateRoot, err := workspace.Discover(root, root)
	if err != nil {
		return IssueContext{}, err
	}
	lock, err := repository.OpenFileSession(ctx, stateRoot)
	if err != nil {
		return IssueContext{}, err
	}
	defer lock.Close()
	localTasks, err := repository.AllTasks(stateRoot)
	if err != nil {
		return IssueContext{}, err
	}
	localRefs := map[string][]DesignRef{}
	for _, t := range localTasks {
		refs := make([]DesignRef, 0, len(t.DesignRefs))
		for _, r := range t.DesignRefs {
			refs = append(refs, DesignRef{Module: r.Module, Section: r.Section})
		}
		localRefs[t.ID] = refs
	}
	task, err := fetchIssueCurrent(ctx, cfg, client, id)
	if err != nil {
		return IssueContext{}, err
	}
	refs, ok := localRefs[id]
	if !ok || len(refs) == 0 {
		return IssueContext{}, fmt.Errorf("local task has no design references: %s", id)
	}
	task.DesignRefs = refs
	task.HasDesignRefs = true
	var deps []string
	fieldPresent := false
	for _, field := range task.Issue.FieldValues {
		if field.ID == cfg.Fields.Dependencies {
			fieldPresent = true
			break
		}
	}
	if fieldPresent {
		deps, err = dependencyIDs(task.Issue, cfg.Fields.Dependencies)
	} else {
		deps, err = queryDependencies(ctx, client, cfg, task.Issue)
	}
	if err != nil {
		return IssueContext{}, err
	}
	project, _, err := repository.ReadProject(stateRoot)
	if err != nil {
		return IssueContext{}, err
	}
	result := IssueContext{Task: task, Dependencies: []IssueView{}, Project: project, Sections: []ContextSection{}}
	sources := []IssueView{task}
	for _, dep := range deps {
		view, err := fetchIssueCurrent(ctx, cfg, client, dep)
		if err != nil {
			return IssueContext{}, err
		}
		refs, ok := localRefs[dep]
		if !ok || len(refs) == 0 {
			return IssueContext{}, fmt.Errorf("local dependency has no design references: %s", dep)
		}
		view.DesignRefs = refs
		view.HasDesignRefs = true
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
			data, err := repository.ReadDesignFile(stateRoot, ref.Module)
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
	if _, err = fetchIssueCurrent(ctx, cfg, c, id); err != nil {
		return nil, err
	}
	return c.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
}

// ValidateDesignRefs 在远端写入前确认本地设计章节存在，防止写入悬空引用。
func ValidateDesignRefs(root string, refs []DesignRef) error {
	if state, err := workspace.Discover(root, root); err == nil {
		root = state
	}
	cache := map[string]map[string]bool{}
	for _, ref := range refs {
		if !refID.MatchString(ref.Module) || !refID.MatchString(ref.Section) {
			return fmt.Errorf("invalid design reference")
		}
		sections, ok := cache[ref.Module]
		if !ok {
			raw, err := repository.ReadDesignFile(root, ref.Module)
			if err != nil {
				return err
			}
			parsed, err := pcmcontext.Sections(raw)
			if err != nil {
				return err
			}
			sections = map[string]bool{}
			for _, section := range parsed {
				sections[section.ID] = true
			}
			cache[ref.Module] = sections
		}
		if !sections[ref.Section] {
			return fmt.Errorf("design section not found: %s/%s", ref.Module, ref.Section)
		}
	}
	return nil
}
