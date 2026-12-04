// Package providerconfig persists project-local provider selections.
package providerconfig

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mpcm/internal/core"
	"mpcm/internal/gitcoordination"
	"mpcm/internal/yamltask"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
)

type Selection struct {
	Name     string            `yaml:"name"`
	Path     string            `yaml:"path,omitempty"`
	Settings map[string]string `yaml:"settings,omitempty"`
}
type Config struct {
	Task         Selection `yaml:"task,omitempty"`
	Coordination Selection `yaml:"coordination,omitempty"`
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
	if kind != "task" && kind != "coordination" {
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
	v := Selection{Name: name, Settings: settings}
	if kind == "task" {
		cfg.Task = v
	} else {
		cfg.Coordination = v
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
	if c.Task.Name != "" {
		switch c.Task.Name {
		case "yaml":
			s.Tasks = yamltask.Provider{Path: settingPath(c.Task)}
		default:
			return s, fmt.Errorf("unknown task provider %q", c.Task.Name)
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
func settingPath(s Selection) string {
	if s.Settings != nil {
		return s.Settings["path"]
	}
	return s.Path
}

// Connect delegates parameter collection and validation to the named provider,
// then saves its returned settings only after it succeeds.
func Connect(ctx context.Context, kind, name string, args []string, in io.Reader, out io.Writer) error {
	var settings map[string]string
	var err error
	switch {
	case kind == "task" && name == "yaml":
		settings, err = yamltask.Connect(ctx, args, in, out)
	case kind == "coordination" && name == "git":
		settings, err = gitcoordination.Connect(ctx, args, in, out)
	default:
		return fmt.Errorf("unsupported %s provider %q", kind, name)
	}
	if err != nil {
		return err
	}
	return save(kind, name, settings)
}
