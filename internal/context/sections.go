// Package context 解析设计章节及任务上下文。
package context

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

type Section struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Start           int    `json:"start"`
	End             int    `json:"end"`
	Hash            string `json:"hash"`
	EstimatedTokens int    `json:"estimatedTokens"`
}

var marker = regexp.MustCompile(`^<!--[ \t]*pcm:section=([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})[ \t]*-->[ \t]*$`)

// Sections 使用 Markdown AST 识别二级标题，避免把代码围栏内容识别为章节。
func Sections(source []byte) ([]Section, error) {
	tree := goldmark.DefaultParser().Parse(text.NewReader(source))
	type heading struct {
		start, end int
		title      string
	}
	var heads []heading
	err := ast.Walk(tree, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		h, ok := n.(*ast.Heading)
		if !ok || h.Level != 2 {
			return ast.WalkContinue, nil
		}
		if h.Lines().Len() == 0 {
			return ast.WalkContinue, nil
		}
		seg := h.Lines().At(0)
		start := seg.Start
		for start > 0 && source[start-1] != '\n' {
			start--
		}
		end := seg.Stop
		for end < len(source) && source[end-1] != '\n' {
			end++
		}
		// Setext 标题的下划线是标题的一部分，标记位于其后。
		line := strings.TrimSpace(string(source[start:end]))
		if !strings.HasPrefix(line, "#") && end < len(source) {
			next := bytes.IndexByte(source[end:], '\n')
			if next < 0 {
				end = len(source)
			} else {
				end += next + 1
			}
		}
		heads = append(heads, heading{start, end, strings.TrimSpace(string(h.Text(source)))})
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil, err
	}
	result := []Section{}
	seen := map[string]bool{}
	for i, h := range heads {
		end := len(source)
		if i+1 < len(heads) {
			end = heads[i+1].start
		}
		if h.end >= end {
			continue
		}
		lineEnd := bytes.IndexByte(source[h.end:end], '\n')
		if lineEnd < 0 {
			lineEnd = end - h.end
		}
		line := strings.TrimSuffix(string(source[h.end:h.end+lineEnd]), "\r")
		match := marker.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		id := match[1]
		if seen[id] {
			return nil, fmt.Errorf("duplicate section id %s", id)
		}
		seen[id] = true
		sum := sha256.Sum256(source[h.start:end])
		result = append(result, Section{ID: id, Title: h.title, Start: h.start, End: end, Hash: "sha256:" + hex.EncodeToString(sum[:]), EstimatedTokens: end - h.start})
	}
	return result, nil
}
