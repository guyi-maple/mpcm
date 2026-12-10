// Package checkstylescan 将 Java 规范转换为 Checkstyle 配置并执行扫描。
package checkstylescan

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"mpcm/internal/core"
)

// Provider 使用本地的 Checkstyle 独立发行 JAR。JavaPath 为空时从 PATH 查找 java。
type Provider struct {
	JarPath  string
	JavaPath string
}

var _ core.CodeStandardsScanProvider = Provider{}

func (Provider) FileMatches() []core.CodeFileMatch {
	return []core.CodeFileMatch{{Suffix: ".java", Language: core.CodeLanguageJava}}
}

type report struct {
	XMLName   xml.Name     `xml:"checkstyle"`
	Files     []reportFile `xml:"file"`
	Exception *struct{}    `xml:"exception"`
}

type reportFile struct {
	Path      string    `xml:"name,attr"`
	Findings  []finding `xml:"error"`
	Exception *struct{} `xml:"exception"`
}

type finding struct {
	Line     int               `xml:"line,attr"`
	Column   int               `xml:"column,attr"`
	Message  string            `xml:"message,attr"`
	Source   string            `xml:"source,attr"`
	Severity core.CodeSeverity `xml:"severity,attr"`
}

func (p Provider) Scan(ctx context.Context, path string, language core.CodeLanguage, rules core.CodeRuleSet) ([]core.CodeViolation, error) {
	if language != core.CodeLanguageJava || filepath.Ext(path) != ".java" {
		return nil, fmt.Errorf("%w: unsupported Java scan input %q (%s)", core.ErrCodeScanExecution, path, language)
	}
	config, err := convertRules(rules)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", core.ErrCodeRuleConversion, err)
	}
	violations, err := p.scanFile(ctx, path, config)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", core.ErrCodeScanExecution, path, err)
	}
	return violations, nil
}

func (p Provider) scanFile(ctx context.Context, path string, config scanConfig) ([]core.CodeViolation, error) {
	if p.JarPath == "" {
		return nil, errors.New("Checkstyle JAR path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Checkstyle requires a regular source file")
	}

	java := p.JavaPath
	if java == "" {
		java = "java"
	}
	if !config.parsesSource {
		// 只启用文本规则时，单独让 Checkstyle 解析源码，避免把语法错误报告为通过。
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, java, "-jar", p.JarPath, "-t", "--", absolute)
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("Checkstyle failed while parsing file: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		if len(config.rules) == 0 {
			return []core.CodeViolation{}, nil
		}
	}

	dir, err := os.MkdirTemp("", "mpcm-checkstyle-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	configPath := filepath.Join(dir, "checks.xml")
	if err := os.WriteFile(configPath, config.xml, 0o600); err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, java, "-jar", p.JarPath, "-c", configPath, "-f", "xml", "--", absolute)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, runErr := cmd.Output()
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		return nil, fmt.Errorf("run Checkstyle: %w", runErr)
	}

	violations, err := decodeReport(output, path, absolute, cmd.ProcessState.ExitCode(), config.rules)
	if err != nil {
		diagnostic := strings.TrimSpace(stderr.String())
		if diagnostic != "" {
			return nil, fmt.Errorf("%w: %s", err, diagnostic)
		}
		return nil, err
	}
	return violations, nil
}

func decodeReport(output []byte, path, absolute string, exitCode int, rules map[string]core.CodeRule) ([]core.CodeViolation, error) {
	var parsed report
	if err := xml.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("invalid Checkstyle report: %w", err)
	}
	if parsed.Exception != nil || len(parsed.Files) != 1 || filepath.Clean(parsed.Files[0].Path) != absolute || parsed.Files[0].Exception != nil {
		return nil, errors.New("Checkstyle did not complete scanning the requested file")
	}
	entries := parsed.Files[0].Findings
	violations := make([]core.CodeViolation, 0, len(entries))
	errorCount := 0
	for _, item := range entries {
		rule, ok := rules[item.Source]
		if !ok || item.Line < 1 || item.Message == "" || item.Severity != rule.Severity {
			return nil, fmt.Errorf("invalid Checkstyle finding from %q: %s", item.Source, item.Message)
		}
		if item.Severity == core.CodeSeverityError {
			errorCount++
		}
		violations = append(violations, core.CodeViolation{
			Path: path, Line: item.Line, Column: max(1, item.Column),
			RuleID: rule.ID, Severity: rule.Severity, Message: item.Message,
		})
	}
	// Checkstyle 把违规错误数作为进程退出码，上限为 255。解析失败可能仍留下 XML。
	if exitCode != min(255, errorCount) {
		return nil, fmt.Errorf("Checkstyle exited with %d but reported %d rule errors", exitCode, errorCount)
	}
	return violations, nil
}
