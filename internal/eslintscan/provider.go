// Package eslintscan 将 TypeScript 规则交给 ESLint 和 typescript-eslint。
package eslintscan

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mpcm/internal/core"
)

//go:embed scan.cjs
var script string

// Provider 从 ToolDir 解析项目已安装的工具。NodePath 为空时使用 PATH 中的 node。
type Provider struct {
	ToolDir  string
	NodePath string
}

var _ core.CodeStandardsScanProvider = Provider{}

func (Provider) FileMatches() []core.CodeFileMatch {
	return []core.CodeFileMatch{
		{Suffix: ".ts", Language: core.CodeLanguageTypeScript},
		{Suffix: ".tsx", Language: core.CodeLanguageTypeScript},
	}
}

type scanInput struct {
	Filename string           `json:"filename"`
	Source   string           `json:"source"`
	Rules    map[string][]any `json:"rules"`
}

type message struct {
	RuleID  string `json:"ruleId"`
	Fatal   bool   `json:"fatal"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

func (p Provider) Scan(ctx context.Context, path string, language core.CodeLanguage, rules core.CodeRuleSet) ([]core.CodeViolation, error) {
	suffix := filepath.Ext(path)
	if language != core.CodeLanguageTypeScript || (suffix != ".ts" && suffix != ".tsx") {
		return nil, fmt.Errorf("%w: unsupported TypeScript scan input %q (%s)", core.ErrCodeScanExecution, path, language)
	}
	config, mapped, err := convertRules(rules)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", core.ErrCodeRuleConversion, err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", core.ErrCodeScanExecution, err)
	}
	report, err := p.lint(ctx, scanInput{Filename: filepath.Base(path), Source: string(source), Rules: config})
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", core.ErrCodeScanExecution, path, err)
	}
	violations := make([]core.CodeViolation, 0, len(report))
	for _, item := range report {
		rule, known := mapped[item.RuleID]
		if item.Fatal || !known || item.Line < 1 || item.Message == "" {
			return nil, fmt.Errorf("%w: ESLint did not complete scanning %q: %s", core.ErrCodeScanExecution, path, item.Message)
		}
		violations = append(violations, core.CodeViolation{
			Path: path, Line: item.Line, Column: max(1, item.Column),
			RuleID: rule.ID, Severity: rule.Severity, Message: item.Message,
		})
	}
	return violations, nil
}

func (p Provider) lint(ctx context.Context, input scanInput) ([]message, error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	node := p.NodePath
	if node == "" {
		node = "node"
	}
	cmd := exec.CommandContext(ctx, node, "--input-type=commonjs", "-e", script)
	cmd.Dir = p.ToolDir
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		diagnostic := strings.TrimSpace(stderr.String())
		if diagnostic == "" {
			return nil, fmt.Errorf("run ESLint: %w", err)
		}
		return nil, fmt.Errorf("run ESLint: %w: %s", err, diagnostic)
	}
	var report []message
	if err := json.Unmarshal(out, &report); err != nil {
		return nil, fmt.Errorf("invalid ESLint report: %w", err)
	}
	if report == nil {
		return nil, errors.New("ESLint did not return a report")
	}
	return report, nil
}

func convertRules(set core.CodeRuleSet) (map[string][]any, map[string]core.CodeRule, error) {
	config := make(map[string][]any, len(set.Rules))
	mapped := make(map[string]core.CodeRule, len(set.Rules))
	for _, rule := range set.Rules {
		id, options, err := nativeRule(rule)
		if err != nil {
			return nil, nil, fmt.Errorf("rule %q: %w", rule.ID, err)
		}
		if previous, exists := mapped[id]; exists {
			return nil, nil, fmt.Errorf("rules %q and %q both map to %q", previous.ID, rule.ID, id)
		}
		var severity string
		switch rule.Severity {
		case core.CodeSeverityWarning:
			severity = "warn"
		case core.CodeSeverityError:
			severity = "error"
		default:
			return nil, nil, fmt.Errorf("rule %q has unsupported severity %q", rule.ID, rule.Severity)
		}
		config[id] = append([]any{severity}, options...)
		mapped[id] = rule
	}
	return config, mapped, nil
}

func nativeRule(rule core.CodeRule) (string, []any, error) {
	switch rule.Kind {
	case "forbidden-explicit-any":
		if len(rule.Params) != 0 {
			return "", nil, errors.New("forbidden-explicit-any does not take parameters")
		}
		return "@typescript-eslint/no-explicit-any", nil, nil
	case "forbidden-imports":
		paths, ok := rule.Params["paths"].([]any)
		if !ok || len(paths) == 0 || len(rule.Params) != 1 {
			return "", nil, errors.New("forbidden-imports requires a nonempty paths list")
		}
		for _, item := range paths {
			path, ok := item.(string)
			if !ok || strings.TrimSpace(path) == "" {
				return "", nil, errors.New("forbidden-imports paths must be nonempty strings")
			}
		}
		return "@typescript-eslint/no-restricted-imports", []any{map[string]any{"paths": paths}}, nil
	default:
		return "", nil, fmt.Errorf("unsupported TypeScript rule kind %q", rule.Kind)
	}
}
