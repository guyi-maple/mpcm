// Package provider 管理 provider 的注册、连接和本地选择。
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mpcm/internal/provider/ones"
)

// Connector 由各 provider 自行负责连接及凭据管理。
type Connector interface {
	Connect(context.Context, string, io.Reader, io.Writer, bool) error
}
type fileConnector struct{}

func (fileConnector) Connect(_ context.Context, root string, _ io.Reader, _ io.Writer, _ bool) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("workspace is not a directory")
	}
	return nil
}

type onesConnector struct{}

func (onesConnector) Connect(ctx context.Context, root string, in io.Reader, out io.Writer, interactive bool) error {
	return ones.Connect(ctx, root, in, out, interactive)
}

var connectors = map[string]Connector{"file": fileConnector{}, "ones.cn": onesConnector{}}

func Tools(ctx context.Context, root string) ([]ones.Tool, error) {
	name, err := Selected(root)
	if err != nil {
		return nil, err
	}
	if name != "ones.cn" {
		return nil, fmt.Errorf("selected provider does not support MCP tools")
	}
	return ones.Tools(ctx, root)
}

func SearchProjects(ctx context.Context, root, query string) (json.RawMessage, error) {
	name, err := Selected(root)
	if err != nil {
		return nil, err
	}
	if name != "ones.cn" {
		return nil, fmt.Errorf("selected provider does not support ONES project search")
	}
	return ones.SearchProjects(ctx, root, query)
}

func ProjectFields(ctx context.Context, root, projectID string) (json.RawMessage, error) {
	name, err := Selected(root)
	if err != nil {
		return nil, err
	}
	if name != "ones.cn" {
		return nil, fmt.Errorf("selected provider does not support ONES fields")
	}
	return ones.ProjectFields(ctx, root, projectID)
}

func Issue(ctx context.Context, root, id string) (ones.IssueView, error) {
	return ones.GetIssueView(ctx, root, id)
}

func RenewIssueLease(ctx context.Context, root, id, actor, session string, version int, duration time.Duration) (ones.Lease, error) {
	return ones.RenewTaskLease(ctx, root, id, actor, session, version, duration)
}

func ClaimIssue(ctx context.Context, root, id, actor, workflow string, duration time.Duration) (ones.Lease, error) {
	return ones.ClaimTask(ctx, root, id, actor, workflow, duration)
}

func TransitionIssue(ctx context.Context, root, id, workflow, actor, session string, version int) (ones.IssueView, error) {
	return ones.TransitionTask(ctx, root, id, workflow, actor, session, version)
}

func WriteIssueRefs(ctx context.Context, root, id, expected string, refs []ones.DesignRef) (ones.IssueView, error) {
	return ones.WriteRefs(ctx, root, id, expected, refs)
}

func IssueContext(ctx context.Context, root, id string, max int) (ones.IssueContext, error) {
	return ones.BuildIssueContext(ctx, root, id, max)
}

func IssueWorkflows(ctx context.Context, root, id string) (json.RawMessage, error) {
	return ones.Workflows(ctx, root, id)
}

func SelectProject(ctx context.Context, root, id string) error {
	name, err := Selected(root)
	if err != nil {
		return err
	}
	if name != "ones.cn" {
		return fmt.Errorf("selected provider does not support ONES project selection")
	}
	return ones.SelectProject(ctx, root, id)
}

// Selected 缺省使用原有文件 provider。损坏的选择不会静默回退。
func Selected(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, ".mpcm-local", "provider"))
	if os.IsNotExist(err) {
		return "file", nil
	}
	if err != nil {
		return "", err
	}
	name := strings.TrimSpace(string(b))
	if name == "ones" {
		name = "ones.cn"
	}
	if _, ok := connectors[name]; !ok {
		return "", fmt.Errorf("unknown selected provider %q", name)
	}
	return name, nil
}

// Connect 仅在 provider 连接成功后原子保存选择。
func Connect(ctx context.Context, root, name string, in io.Reader, out io.Writer, interactive bool) error {
	p, ok := connectors[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	if err := p.Connect(ctx, root, in, out, interactive); err != nil {
		return err
	}
	dir := filepath.Join(root, ".mpcm-local")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0600); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".provider-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(name + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "provider"))
}
