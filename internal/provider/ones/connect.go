package ones

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SearchProjects 只调用只读搜索；超出服务端上限时由调用方缩小关键词。
func SearchProjects(ctx context.Context, root, query string) (json.RawMessage, error) {
	cfg, err := Load(root)
	if err != nil {
		return nil, err
	}
	token, err := readToken()
	if err != nil {
		return nil, err
	}
	client, err := NewMCPClient(cfg.MCP.URL, token, nil)
	if err != nil {
		return nil, err
	}
	tools, err := client.Initialize(ctx)
	if err != nil {
		return nil, err
	}
	found := false
	for _, tool := range tools {
		if tool.Name == "search_for_projects" {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("ONES MCP does not provide search_for_projects")
	}
	args := map[string]any{}
	if query != "" {
		args["input"] = query
	}
	return client.CallTool(ctx, "search_for_projects", args)
}

func ProjectFields(ctx context.Context, root, projectID string) (json.RawMessage, error) {
	cfg, err := Load(root)
	if err != nil {
		return nil, err
	}
	token, err := readToken()
	if err != nil {
		return nil, err
	}
	client, err := NewMCPClient(cfg.MCP.URL, token, nil)
	if err != nil {
		return nil, err
	}
	if _, err := client.Initialize(ctx); err != nil {
		return nil, err
	}
	return client.CallTool(ctx, "get_issue_fields", map[string]any{"projectID": projectID})
}

// SelectProject 校验远端项目可访问后，仅更新当前代码工作区的配置。
func SelectProject(ctx context.Context, root, id string) error {
	if strings.TrimSpace(id) == "" || id != strings.TrimSpace(id) {
		return fmt.Errorf("project ID is required")
	}
	cfg, err := Load(root)
	if err != nil {
		return err
	}
	token, err := readToken()
	if err != nil {
		return err
	}
	client, err := NewMCPClient(cfg.MCP.URL, token, nil)
	if err != nil {
		return err
	}
	tools, err := client.Initialize(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, tool := range tools {
		if tool.Name == "get_project_details_by_project_id" {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("ONES MCP does not provide project detail")
	}
	result, err := client.CallTool(ctx, "get_project_details_by_project_id", map[string]any{"projectID": id})
	if err != nil {
		return err
	}
	var payload struct {
		Structured struct {
			Result string `json:"result"`
			Data   struct {
				ID string `json:"id"`
			} `json:"data"`
		} `json:"structuredContent"`
	}
	if err := json.Unmarshal(result, &payload); err != nil || payload.Structured.Result != "SUCCESS" || payload.Structured.Data.ID != id {
		return fmt.Errorf("ONES project could not be verified")
	}
	if cfg.ProjectID != id {
		cfg.Fields = FieldMapping{}
	}
	cfg.ProjectID = id
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".mpcm-provider-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0644); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(root, ConfigFile))
}

func tokenPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot determine user home directory")
	}
	return filepath.Join(home, ".mpcm", "provider", "ones-mcp.token"), nil
}
func readToken() (string, error) {
	path, err := tokenPath()
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("ONES token is not a regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", fmt.Errorf("ONES token is empty")
	}
	return token, nil
}

// Tools 只读取当前连接的工具定义，不执行任何远端业务操作。
func Tools(ctx context.Context, root string) ([]Tool, error) {
	cfg, err := Load(root)
	if err != nil {
		return nil, err
	}
	token, err := readToken()
	if err != nil {
		return nil, err
	}
	client, err := NewMCPClient(cfg.MCP.URL, token, nil)
	if err != nil {
		return nil, err
	}
	return client.Initialize(ctx)
}
func writeToken(token string) error {
	path, err := tokenPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// 使用独占创建，避免覆盖现有凭据或跟随最终路径的符号链接。
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(token + "\n"); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err = f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// Connect 使用 MCP 专用 token，先完成握手和工具发现，再持久化配置。
func Connect(ctx context.Context, root string, input io.Reader, output io.Writer, interactive bool) error {
	path := filepath.Join(root, ConfigFile)
	_, statErr := os.Stat(path)
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	missing := os.IsNotExist(statErr)
	token, tokenErr := readToken()
	if tokenErr != nil && !os.IsNotExist(tokenErr) {
		return fmt.Errorf("read MCP token: %w", tokenErr)
	}
	if (missing || tokenErr != nil) && !interactive {
		return fmt.Errorf("ONES MCP configuration or token missing; run mpcm connect ones.cn in a terminal")
	}
	reader := bufio.NewReader(input)
	var cfg Config
	if missing {
		cfg = Config{Provider: "ones.cn", MCP: MCPConfig{URL: "https://mcp.ones.cn/mcp"}}
	} else {
		var err error
		cfg, err = Load(root)
		if err != nil {
			return fmt.Errorf("invalid ONES MCP config: %w", err)
		}
	}
	if tokenErr != nil {
		if _, err := fmt.Fprint(output, "ONES MCP 手工 token（输入不回显）: "); err != nil {
			return err
		}
		restore, err := disableEcho(input)
		if err != nil {
			return err
		}
		line, readErr := reader.ReadString('\n')
		restore()
		fmt.Fprintln(output)
		if readErr != nil {
			return fmt.Errorf("reading MCP token: %w", readErr)
		}
		token = strings.TrimSpace(line)
		if token == "" {
			return fmt.Errorf("MCP token is required")
		}
	}
	client, err := NewMCPClient(cfg.MCP.URL, token, nil)
	if err != nil {
		return err
	}
	tools, err := client.Initialize(ctx)
	if err != nil {
		return fmt.Errorf("ONES MCP: %w", err)
	}
	if len(tools) == 0 {
		return fmt.Errorf("ONES MCP 返回空工具列表，请检查该 token 的授权范围")
	}
	if interactive {
		if err := configureProject(ctx, client, reader, output, &cfg); err != nil {
			return err
		}
	} else if cfg.ProjectID == "" {
		return fmt.Errorf("ONES project not selected; run mpcm connect ones.cn in a terminal")
	}
	if interactive {
		b, err := yaml.Marshal(cfg)
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(root, ".mpcm-provider-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if err := f.Chmod(0644); err != nil {
			f.Close()
			return err
		}
		if _, err = f.Write(b); err != nil {
			f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Rename(f.Name(), path); err != nil {
			return err
		}
	}
	if tokenErr != nil {
		if err := writeToken(token); err != nil {
			return fmt.Errorf("save MCP token: %w", err)
		}
	}
	return nil
}

// CurrentProject 读取当前选择的远端项目，不暴露供应商响应包装。
func CurrentProject(ctx context.Context, root string) (json.RawMessage, error) {
	cfg, c, err := openClient(ctx, root)
	if err != nil {
		return nil, err
	}
	raw, err := c.CallTool(ctx, "get_project_details_by_project_id", map[string]any{"projectID": cfg.ProjectID})
	if err != nil {
		return nil, err
	}
	var result struct {
		Data json.RawMessage `json:"data"`
	}
	if err = structured(raw, &result); err != nil {
		return nil, err
	}
	return result.Data, nil
}
