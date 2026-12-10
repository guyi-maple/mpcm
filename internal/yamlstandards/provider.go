// Package yamlstandards 从本地 YAML 文件提供代码规范。
package yamlstandards

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"gopkg.in/yaml.v3"

	"mpcm/internal/core"
)

// Provider 持有完整规则文件的快照，使同一批扫描使用同一份规范。
type Provider struct {
	standards core.CodeStandards
}

var _ core.CodeStandardsProvider = (*Provider)(nil)

// Open 加载和校验单个 YAML 规则文档。重新打开文件可读取后续修改。
func Open(path string) (*Provider, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open code standards file: %w", err)
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var standards core.CodeStandards
	if err := decoder.Decode(&standards); err != nil {
		return nil, fmt.Errorf("decode code standards file %q: %w", path, err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("decode code standards file %q: %w", path, err)
		}
		return nil, fmt.Errorf("code standards file %q must contain a single YAML document", path)
	}
	if err := standards.Validate(); err != nil {
		return nil, fmt.Errorf("validate code standards file %q: %w", path, err)
	}
	return &Provider{standards: standards}, nil
}

func (p *Provider) RulesFor(ctx context.Context, language core.CodeLanguage) (core.CodeRuleSet, error) {
	if err := ctx.Err(); err != nil {
		return core.CodeRuleSet{}, err
	}
	set, err := p.standards.RuleSet(language)
	if err != nil {
		return core.CodeRuleSet{}, err
	}

	// 适配器可以处理自己的副本，同一 Provider 的后续查询不受影响。
	set.Rules = slices.Clone(set.Rules)
	for i := range set.Rules {
		params := maps.Clone(set.Rules[i].Params)
		for key, value := range params {
			if list, ok := value.([]any); ok {
				params[key] = slices.Clone(list)
			}
		}
		set.Rules[i].Params = params
	}
	return set, nil
}
