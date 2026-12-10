package providerconfig

import (
	"errors"
	"fmt"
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
	CurrentIteration string    `yaml:"current_iteration,omitempty"`
	Task             Selection `yaml:"task,omitempty"`
	Coordination     Selection `yaml:"coordination,omitempty"`
	Storage          Selection `yaml:"storage,omitempty"`
}

// Path 由 CLI 确定，切换 Storage Provider 不会改变连接配置文件的位置。
func Path() string {
	if p := os.Getenv("MPCM_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(".mpcm", "providers.yaml")
}

func Load() (Config, error) {
	return loadConfig(Path())
}

func loadConfig(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("invalid provider config: %w", err)
	}
	return cfg, nil
}

// updateConfig 在同一把文件锁下读取并更新配置，通过同目录重命名提交，避免读到部分内容。
func updateConfig(update func(*Config) error) error {
	path := Path()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()

	cfg, err := loadConfig(path)
	if err != nil {
		return err
	}
	if err := update(&cfg); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".providers-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// SetCurrentIteration 保存默认迭代，保留已配置的 Provider 连接。
func SetCurrentIteration(id string) error {
	if id == "" {
		return errors.New("iteration ID is required")
	}
	return updateConfig(func(cfg *Config) error {
		cfg.CurrentIteration = id
		return nil
	})
}
