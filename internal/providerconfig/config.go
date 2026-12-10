// Package providerconfig 管理项目的 Provider 配置，并组装配置所选的后端。
package providerconfig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mpcm/internal/core"
	"mpcm/internal/filestorage"
	"mpcm/internal/gitcoordination"
	"mpcm/internal/jiratask"
	"mpcm/internal/onestask"
	"mpcm/internal/yamltask"
	"path/filepath"
	"reflect"
)

// 默认数据路径以工作目录为基准，与 CLI 配置文件的位置无关。
const defaultDataDir = ".mpcm"

// 文件存储的数据与 CLI 配置及默认任务文件分开保存。
const defaultStorageDir = ".mpcm-local"

func saveSelection(kind, name string, settings map[string]string) error {
	if kind != "task" && kind != "coordination" && kind != "storage" {
		return errors.New("invalid provider type")
	}
	if name == "" || settings == nil {
		return errors.New("provider name and path required")
	}
	return updateConfig(func(cfg *Config) error {
		selection := Selection{Name: name, Settings: settings}
		switch kind {
		case "task":
			if cfg.Task.Name == name {
				if adapter := taskCommandAdapters[name]; adapter.mergeSettings != nil {
					adapter.mergeSettings(cfg.Task.Settings, settings)
				}
			}
			cfg.Task = selection
		case "coordination":
			cfg.Coordination = selection
		case "storage":
			cfg.Storage = selection
		}
		return nil
	})
}

// Resolve assembles the common interfaces for configured implementations.
func (c Config) Resolve(s core.Service) (core.Service, error) {
	if c.Storage.Name != "" {
		if c.Storage.Name != "file" {
			return s, fmt.Errorf("unknown storage provider %q", c.Storage.Name)
		}
		s.Storage = filestorage.Provider{Dir: settingPath(c.Storage)}
	} else if s.Storage == nil {
		s.Storage = filestorage.Provider{Dir: defaultStorageDir}
	}
	if c.Task.Name != "" || s.Tasks == nil {
		task, err := c.taskSelection()
		if err != nil {
			return s, err
		}
		switch task.Name {
		case "yaml":
			path := settingPath(task)
			s.Tasks = yamltask.Provider{Path: path}
			s.TaskNamespace = "yaml:" + path
		case "jira":
			provider, err := jiratask.ResolveSettings(task.Settings)
			if err != nil {
				return s, err
			}
			s.Tasks = provider
			s.TaskNamespace = "jira:" + task.Settings["url"] + ":" + task.Settings["project"]
		case "ones":
			provider, err := onestask.FromSettings(task.Settings)
			if err != nil {
				return s, err
			}
			s.Tasks = provider
			s.TaskNamespace = "ones:" + task.Settings["url"] + ":" + task.Settings["project"]
		default:
			return s, fmt.Errorf("unknown task provider %q", task.Name)
		}
	}
	if c.Coordination.Name == "" && s.Coordination == nil {
		// 自动发现仅选择本地仓库；不同克隆不会自动共享协调状态。
		if repo, err := gitcoordination.Repository(context.Background(), ""); err == nil {
			s.Coordination = gitcoordination.Provider{Repo: repo}
		}
	}
	if c.Coordination.Name != "" {
		switch c.Coordination.Name {
		case "git":
			s.Coordination = gitcoordination.Provider{Repo: settingPath(c.Coordination)}
		default:
			return s, fmt.Errorf("unknown coordination provider %q", c.Coordination.Name)
		}
	}
	return s, nil
}

// 默认路径使用绝对路径，与显式连接同一文件时的任务命名空间保持一致。
func (c Config) taskSelection() (Selection, error) {
	if c.Task.Name != "" {
		return c.Task, nil
	}
	path, err := filepath.Abs(filepath.Join(defaultDataDir, "tasks.yaml"))
	if err != nil {
		return Selection{}, err
	}
	return Selection{Name: "yaml", Path: path}, nil
}

func settingPath(s Selection) string {
	if s.Settings != nil {
		return s.Settings["path"]
	}
	return s.Path
}

// providerCommands groups the connection and custom command handlers owned by a provider.
type providerCommands struct {
	connect func(context.Context, []string, io.Reader, io.Writer) (map[string]string, error)
	command func(context.Context, []string, map[string]string, io.Reader, io.Writer) error
}

var commands = map[string]map[string]providerCommands{
	"task":         {"yaml": {yamltask.Connect, yamltask.Command}, "ones": {onestask.Connect, onestask.Command}, "jira": {jiratask.Connect, jiratask.Command}},
	"coordination": {"git": {gitcoordination.Connect, gitcoordination.Command}},
	"storage":      {"file": {filestorage.Connect, filestorage.Command}},
}

// Connect delegates setup to the requested provider and persists its result.
func Connect(ctx context.Context, kind, name string, args []string, in io.Reader, out io.Writer) error {
	handler, ok := commands[kind][name]
	if !ok {
		return fmt.Errorf("unsupported %s provider %q", kind, name)
	}
	settings, err := handler.connect(ctx, args, in, out)
	if err != nil {
		return err
	}
	return saveSelection(kind, name, settings)
}

// Command dispatches provider-specific commands to the currently connected provider.
func Command(ctx context.Context, kind string, args []string, in io.Reader, out io.Writer) error {
	return command(ctx, kind, "", args, in, out)
}

// CommandNamed 防止显式命名的命令误用当前已连接的其他 Provider。
func CommandNamed(ctx context.Context, kind, name string, args []string, in io.Reader, out io.Writer) error {
	return command(ctx, kind, name, args, in, out)
}
func command(ctx context.Context, kind, expected string, args []string, in io.Reader, out io.Writer) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	var selection Selection
	switch kind {
	case "task":
		selection, err = cfg.taskSelection()
		if err != nil {
			return err
		}
	case "coordination":
		selection = cfg.Coordination
		if selection.Name == "" {
			repo, err := gitcoordination.Repository(ctx, "")
			if err != nil {
				return fmt.Errorf("coordination provider not configured and current directory is not a Git repository: %w", err)
			}
			selection = Selection{Name: "git", Settings: map[string]string{"path": repo}}
		}
	case "storage":
		selection = cfg.Storage
		if selection.Name == "" {
			selection = Selection{Name: "file", Settings: map[string]string{"path": defaultStorageDir}}
		}
	default:
		return fmt.Errorf("unknown provider type %q", kind)
	}
	if selection.Name == "" {
		return fmt.Errorf("%s provider not connected", kind)
	}
	if expected != "" && selection.Name != expected {
		return fmt.Errorf("%s provider %q is not connected (current: %q); use mpcm provider %s connect %s", kind, expected, selection.Name, kind, expected)
	}
	handler, ok := commands[kind][selection.Name]
	if !ok {
		return fmt.Errorf("unknown %s provider %q", kind, selection.Name)
	}
	settings := selection.Settings
	if settings == nil {
		settings = map[string]string{"path": selection.Path}
	}
	// Provider 命令仅通过修改副本声明配置更新，组装层负责原子持久化。
	if kind == "task" {
		updated := make(map[string]string, len(settings))
		for key, value := range settings {
			updated[key] = value
		}
		var result bytes.Buffer
		if err := handler.command(ctx, args, updated, in, &result); err != nil {
			return err
		}
		if !reflect.DeepEqual(updated, settings) {
			if err := updateTaskSettings(selection, updated); err != nil {
				return err
			}
		}
		_, err := io.Copy(out, &result)
		return err
	}
	return handler.command(ctx, args, settings, in, out)
}

// 配置更新持锁并检查连接未变，避免覆盖并发切换的 Provider 或其他设置。
func updateTaskSettings(original Selection, settings map[string]string) error {
	return updateConfig(func(cfg *Config) error {
		if !reflect.DeepEqual(cfg.Task, original) {
			return errors.New("task provider configuration changed; retry workflow update")
		}
		cfg.Task.Settings = settings
		return nil
	})
}
