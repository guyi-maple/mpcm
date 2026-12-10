package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
)

const CodeStandardsSchemaVersion = 1

type CodeLanguage string

const (
	CodeLanguageTypeScript CodeLanguage = "typescript"
	CodeLanguageJava       CodeLanguage = "java"
)

type CodeSeverity string

const (
	CodeSeverityWarning CodeSeverity = "warning"
	CodeSeverityError   CodeSeverity = "error"
)

var (
	ErrNoCodeRules        = errors.New("no code rules for language")
	ErrCodeRuleConversion = errors.New("code rule conversion failed")
	ErrCodeScanExecution  = errors.New("code scan execution failed")
)

// CodeStandards 是 CSP 加载和验证的版本化中间描述。
type CodeStandards struct {
	SchemaVersion int                          `json:"schema_version" yaml:"schema_version"`
	Languages     map[CodeLanguage]CodeRuleSet `json:"languages" yaml:"languages"`
}

type CodeRuleSet struct {
	Rules []CodeRule `json:"rules" yaml:"rules"`
}

type CodeRule struct {
	ID       string         `json:"id" yaml:"id"`
	Kind     string         `json:"kind" yaml:"kind"`
	Severity CodeSeverity   `json:"severity" yaml:"severity"`
	Params   CodeRuleParams `json:"params,omitempty" yaml:"params,omitempty"`
}

// CodeRuleParams 保留解码后的标量类型。列表由标量组成；CSSP 校验具体规则允许的键和类型。
type CodeRuleParams map[string]any

// Validate 只检查工具无关的结构。规则类型和参数的语义由相应 CSSP 判断。
func (s CodeStandards) Validate() error {
	if s.SchemaVersion != CodeStandardsSchemaVersion {
		return fmt.Errorf("unsupported code standards schema_version %d (expected %d)", s.SchemaVersion, CodeStandardsSchemaVersion)
	}
	if s.Languages == nil {
		return errors.New("code standards languages mapping is required")
	}
	for language, set := range s.Languages {
		if !validCodeRuleName(string(language)) {
			return fmt.Errorf("invalid code language %q", language)
		}
		if set.Rules == nil {
			return fmt.Errorf("code rules list is required for language %q", language)
		}
		ids := make(map[string]struct{}, len(set.Rules))
		for index, rule := range set.Rules {
			if err := rule.validate(); err != nil {
				return fmt.Errorf("language %q rule %d: %w", language, index+1, err)
			}
			if _, exists := ids[rule.ID]; exists {
				return fmt.Errorf("duplicate rule ID %q for language %q", rule.ID, language)
			}
			ids[rule.ID] = struct{}{}
		}
	}
	return nil
}

// RuleSet 查找已验证的规则集。显式配置的空列表仍是有效的规则集。
func (s CodeStandards) RuleSet(language CodeLanguage) (CodeRuleSet, error) {
	set, ok := s.Languages[language]
	if !ok {
		return CodeRuleSet{}, fmt.Errorf("%w: %s", ErrNoCodeRules, language)
	}
	return set, nil
}

func (r CodeRule) validate() error {
	if !validCodeRuleName(r.ID) || !validCodeRuleName(r.Kind) {
		return errors.New("rule id and kind are required and must have no surrounding whitespace")
	}
	if r.Severity != CodeSeverityWarning && r.Severity != CodeSeverityError {
		return fmt.Errorf("rule %q has invalid severity %q", r.ID, r.Severity)
	}
	for key, value := range r.Params {
		if !validCodeRuleName(key) || !validCodeRuleParam(value) {
			return fmt.Errorf("rule %q has invalid parameter %q: expected a named scalar or list of scalars", r.ID, key)
		}
	}
	return nil
}

func validCodeRuleName(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}

func validCodeRuleParam(value any) bool {
	if items, ok := value.([]any); ok {
		for _, item := range items {
			if !validCodeRuleScalar(item) {
				return false
			}
		}
		return true
	}
	return validCodeRuleScalar(value)
}

func validCodeRuleScalar(value any) bool {
	switch value := value.(type) {
	case string, bool, int, int64, uint64:
		return true
	case float64:
		return !math.IsNaN(value) && !math.IsInf(value, 0)
	default:
		return false
	}
}

// CodeFileMatch 声明一种匹配方式。FileName 和 Suffix 必须二选一。
type CodeFileMatch struct {
	FileName string
	Suffix   string
	Language CodeLanguage
}

// CodeViolation 使用原始文件路径和从 1 开始的行列位置。
type CodeViolation struct {
	Path     string       `json:"path"`
	Line     int          `json:"line"`
	Column   int          `json:"column"`
	RuleID   string       `json:"rule_id"`
	Severity CodeSeverity `json:"severity"`
	Message  string       `json:"message"`
}

type CodeStandardsProvider interface {
	// RulesFor 返回已验证的规则集。未配置该语言时返回 ErrNoCodeRules，加载错误应单独报告。
	RulesFor(ctx context.Context, language CodeLanguage) (CodeRuleSet, error)
}

type CodeStandardsScanProvider interface {
	FileMatches() []CodeFileMatch

	// Scan 成功时返回完整的违规列表。无违规时列表为空。规则转换与工具执行失败分别用
	// ErrCodeRuleConversion 和 ErrCodeScanExecution 标记，并保留底层原因。
	Scan(ctx context.Context, path string, language CodeLanguage, rules CodeRuleSet) ([]CodeViolation, error)
}
