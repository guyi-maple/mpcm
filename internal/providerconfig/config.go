// Package providerconfig persists project-local provider selections.
package providerconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mpcm/internal/core"
	"mpcm/internal/filestorage"
	"mpcm/internal/gitcoordination"
	"mpcm/internal/onestask"
	"mpcm/internal/yamltask"
	"os"
	"path/filepath"
	"reflect"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
)

type Selection struct {
	Name     string            `yaml:"name"`
	Path     string            `yaml:"path,omitempty"`
	Settings map[string]string `yaml:"settings,omitempty"`
}
type Config struct {
	CurrentIteration string    `yaml:"current_iteration,omitempty"`
	Task             Selection `yaml:"task,omitempty"`
	Coordination     Selection `yaml:"coordination,omitempty"`
	Storage          Selection `yaml:"storage,omitempty"`
}

func Path() string {
	if p := os.Getenv("MPCM_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(".mpcm", "providers.yaml")
}
func Load() (Config, error) {
	var cfg Config
	b, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err = yaml.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("invalid provider config: %w", err)
	}
	return cfg, nil
}
func save(kind, name string, settings map[string]string) error {
	if kind != "task" && kind != "coordination" && kind != "storage" {
		return errors.New("invalid provider type")
	}
	if name == "" || settings == nil {
		return errors.New("provider name and path required")
	}
	var err error
	file := Path()
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	l := flock.New(file + ".lock")
	if err = l.Lock(); err != nil {
		return err
	}
	defer l.Unlock()
	cfg, err := Load()
	if err != nil {
		return err
	}
	if kind == "task" && name == "ones" && cfg.Task.Name == "ones" && cfg.Task.Settings["project"] == settings["project"] && cfg.Task.Settings["url"] == settings["url"] {
		if workflow := cfg.Task.Settings["workflow_config"]; workflow != "" { settings["workflow_config"] = workflow }
	}
	v := Selection{Name: name, Settings: settings}
	if kind == "task" {
		cfg.Task = v
	} else if kind == "coordination" {
		cfg.Coordination = v
	} else {
		cfg.Storage = v
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".providers-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// Resolve assembles the common interfaces for configured implementations.
func (c Config) Resolve(s core.Service) (core.Service, error) {
	if c.Storage.Name != "" {
		if c.Storage.Name != "file" {
			return s, fmt.Errorf("unknown storage provider %q", c.Storage.Name)
		}
		s.Storage = filestorage.Provider{Dir: settingPath(c.Storage)}
	} else if s.Storage == nil {
		s.Storage = filestorage.Provider{Dir: filepath.Dir(Path())}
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
		case "ones":
			settings := task.Settings
			var mapping map[string]string
			if raw := settings["status_map"]; raw != "" {
				if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
					return s, fmt.Errorf("invalid ONES status mapping: %w", err)
				}
				for id, status := range mapping {
					if id == "" || !core.ValidTaskStatus(status) {
						return s, fmt.Errorf("invalid ONES status mapping for %q", id)
					}
				}
			}
			workflow, err := onestask.ParseWorkflowConfig(settings["workflow_config"])
			if err != nil {
				return s, err
			}
			s.Tasks = onestask.Provider{Client: onestask.HTTPClient{URL: settings["url"], TokenFile: settings["token_file"]}, ProjectID: settings["project"], IssueTypeID: settings["issue_type"], StatusMap: mapping, Workflow: workflow}
			s.TaskNamespace = "ones:" + settings["url"] + ":" + settings["project"]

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
	path, err := filepath.Abs(filepath.Join(filepath.Dir(Path()), "tasks.yaml"))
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
	"task":         {"yaml": {yamltask.Connect, yamltask.Command}, "ones": {onestask.Connect, onestask.Command}},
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
	return save(kind, name, settings)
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
			selection = Selection{Name: "file", Settings: map[string]string{"path": filepath.Dir(Path())}}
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
	if kind == "task" && selection.Name == "ones" && len(args) >= 2 && args[0] == "workflow" && (args[1] == "set-status" || args[1] == "set-route") {
		updated := make(map[string]string, len(settings))
		for key, value := range settings {
			updated[key] = value
		}
		var result bytes.Buffer
		if err := handler.command(ctx, args, updated, in, &result); err != nil {
			return err
		}
		if !reflect.DeepEqual(updated, settings) {
			if err := updateONESWorkflow(selection, updated["workflow_config"]); err != nil {
				return err
			}
		}
		_, err := io.Copy(out, &result)
		return err
	}
	return handler.command(ctx, args, settings, in, out)
}

// 配置更新持锁并检查连接未变，避免覆盖并发切换的 Provider 或其他设置。
func updateONESWorkflow(original Selection, workflow string) error {
	path := Path()
	lock := flock.New(path + ".lock")
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()
	cfg, err := Load()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(cfg.Task, original) {
		return errors.New("task provider configuration changed; retry workflow update")
	}
	if cfg.Task.Settings == nil {
		cfg.Task.Settings = map[string]string{}
	}
	cfg.Task.Settings["workflow_config"] = workflow
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".providers-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// SetCurrentIteration updates the selected iteration while preserving provider selections.
func SetCurrentIteration(id string) error {
	if id == "" {
		return errors.New("iteration ID is required")
	}
	path := Path()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()
	cfg, err := Load()
	if err != nil {
		return err
	}
	cfg.CurrentIteration = id
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".providers-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
