package ones

import (
	"bytes"
	"fmt"
	"gopkg.in/yaml.v3"
	"net/url"
	"os"
	"path/filepath"
)

const ConfigFile = ".mpcm-provider.yaml"

type Config struct {
	Provider  string       `yaml:"provider"`
	MCP       MCPConfig    `yaml:"mcp"`
	ProjectID string       `yaml:"projectID,omitempty"`
	Fields    FieldMapping `yaml:"fields,omitempty"`
	TaskFile  string       `yaml:"taskFile,omitempty"`
}
type MCPConfig struct {
	URL string `yaml:"url"`
}

func Load(root string) (Config, error) {
	b, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil {
		return Config{}, err
	}
	if len(b) > 65536 {
		return Config{}, fmt.Errorf("MCP configuration too large")
	}
	var cfg Config
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&cfg); err != nil {
		return cfg, err
	}
	u, err := url.Parse(cfg.MCP.URL)
	if err != nil || u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return cfg, fmt.Errorf("MCP URL must be an HTTPS URL without credentials or query parameters")
	}
	if cfg.Provider != "ones.cn" {
		return cfg, fmt.Errorf("invalid ONES MCP provider configuration")
	}
	return cfg, nil
}
