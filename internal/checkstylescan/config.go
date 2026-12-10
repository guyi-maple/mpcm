package checkstylescan

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strconv"

	"mpcm/internal/core"
)

const configurationHeader = xml.Header +
	`<!DOCTYPE module PUBLIC "-//Checkstyle//DTD Checkstyle Configuration 1.3//EN" "https://checkstyle.org/dtds/configuration_1_3.dtd">` + "\n"

const checkPrefix = "com.puppycrawl.tools.checkstyle.checks."

type module struct {
	XMLName    xml.Name   `xml:"module"`
	Name       string     `xml:"name,attr"`
	Properties []property `xml:"property"`
	Children   []module   `xml:"module"`
}

type property struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type scanConfig struct {
	xml          []byte
	rules        map[string]core.CodeRule
	parsesSource bool
}

func convertRules(set core.CodeRuleSet) (scanConfig, error) {
	checker := module{Name: "Checker"}
	tree := module{Name: "TreeWalker"}
	mapped := make(map[string]core.CodeRule, len(set.Rules))
	for _, rule := range set.Rules {
		check, source, inTree, err := nativeCheck(rule)
		if err != nil {
			return scanConfig{}, fmt.Errorf("rule %q: %w", rule.ID, err)
		}
		if previous, exists := mapped[source]; exists {
			return scanConfig{}, fmt.Errorf("rules %q and %q both map to %q", previous.ID, rule.ID, check.Name)
		}
		if rule.Severity != core.CodeSeverityWarning && rule.Severity != core.CodeSeverityError {
			return scanConfig{}, fmt.Errorf("rule %q has unsupported severity %q", rule.ID, rule.Severity)
		}
		check.Properties = append(check.Properties, property{Name: "severity", Value: string(rule.Severity)})
		if inTree {
			tree.Children = append(tree.Children, check)
		} else {
			checker.Children = append(checker.Children, check)
		}
		mapped[source] = rule
	}
	parsesSource := len(tree.Children) != 0
	if parsesSource {
		checker.Children = append(checker.Children, tree)
	}
	body, err := xml.MarshalIndent(checker, "", "  ")
	if err != nil {
		return scanConfig{}, err
	}
	return scanConfig{
		xml:          append([]byte(configurationHeader), body...),
		rules:        mapped,
		parsesSource: parsesSource,
	}, nil
}

func nativeCheck(rule core.CodeRule) (module, string, bool, error) {
	switch rule.Kind {
	case "forbidden-star-imports":
		if len(rule.Params) != 0 {
			return module{}, "", false, errors.New("forbidden-star-imports does not take parameters")
		}
		return module{Name: "AvoidStarImport"}, checkPrefix + "imports.AvoidStarImportCheck", true, nil
	case "max-line-length":
		maximum, ok := lineLengthMaximum(rule.Params["max"])
		if len(rule.Params) != 1 || !ok {
			return module{}, "", false, errors.New("max-line-length requires a positive Java integer max")
		}
		check := module{Name: "LineLength", Properties: []property{
			{Name: "max", Value: strconv.FormatInt(maximum, 10)},
			// 中间规则作用于所有行，包括 Checkstyle 默认排除的 import 和 package 声明。
			{Name: "ignorePattern", Value: "(?!)"},
		}}
		return check, checkPrefix + "sizes.LineLengthCheck", false, nil
	default:
		return module{}, "", false, fmt.Errorf("unsupported Java rule kind %q", rule.Kind)
	}
}

func lineLengthMaximum(value any) (int64, bool) {
	var n int64
	switch value := value.(type) {
	case int:
		n = int64(value)
	case int64:
		n = value
	case uint64:
		if value > math.MaxInt32 {
			return 0, false
		}
		n = int64(value)
	default:
		return 0, false
	}
	return n, n > 0 && n <= math.MaxInt32
}
