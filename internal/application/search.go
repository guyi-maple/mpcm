package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	pcmcontext "mpcm/internal/context"
	"mpcm/internal/repository"
)

type SearchItem struct {
	Module  string `json:"iteration"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}
type SearchPage struct {
	Items      []SearchItem `json:"items"`
	NextCursor *string      `json:"nextCursor"`
}

func searchSnippet(s, query string) string {
	// 按 rune 截取，确保多字节字符不会被截断；控制字符压成空格。
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	q := []rune(strings.ToLower(query))
	lo := []rune(strings.ToLower(s))
	idx := 0
	for i := 0; i+len(q) <= len(lo); i++ {
		if string(lo[i:i+len(q)]) == string(q) {
			idx = i
			break
		}
	}
	start := idx - 40
	if start < 0 {
		start = 0
	}
	end := start + 160
	if end > len(r) {
		end = len(r)
	}
	return string(r[start:end])
}
func boundedTitle(s string) string {
	r := []rune(s)
	if len(r) > 160 {
		r = r[:160]
	}
	return string(r)
}
func Search(ctx context.Context, root, query, module string, limit int, cursor string) (SearchPage, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > 128 {
		return SearchPage{}, fmt.Errorf("query must contain 1-128 characters")
	}
	if limit < 1 || limit > 200 {
		return SearchPage{}, fmt.Errorf("invalid limit")
	}
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return SearchPage{}, err
	}
	defer lock.Close()
	p, _, err := repository.ReadProject(root)
	if err != nil {
		return SearchPage{}, err
	}
	tasks, err := repository.AllTasks(root)
	if err != nil {
		return SearchPage{}, err
	}
	q := strings.ToLower(query)
	items := []SearchItem{}
	for _, t := range tasks {
		if module != "" && module != t.ModuleID {
			continue
		}
		text := t.Title + " " + t.Description
		if strings.Contains(strings.ToLower(text), q) || strings.Contains(strings.ToLower(t.ID), q) {
			items = append(items, SearchItem{t.ModuleID, "task", t.ID, boundedTitle(t.Title), searchSnippet(text, query)})
		}
	}
	for _, m := range p.Modules {
		if module != "" && module != m.ID {
			continue
		}
		data, e := repository.ReadDesignFile(root, m.ID)
		if e != nil {
			return SearchPage{}, e
		}
		sections, e := pcmcontext.Sections(data)
		if e != nil {
			return SearchPage{}, e
		}
		for _, section := range sections {
			content := string(data[section.Start:section.End])
			if strings.Contains(strings.ToLower(content), q) || strings.Contains(strings.ToLower(section.ID), q) {
				items = append(items, SearchItem{m.ID, "section", section.ID, boundedTitle(section.Title), searchSnippet(content, query)})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Module != b.Module {
			return a.Module < b.Module
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
	start := 0
	if len(cursor) > 2048 {
		return SearchPage{}, fmt.Errorf("invalid search cursor")
	}
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		var c struct{ Module, Kind, ID, Query, Filter string }
		if e != nil || json.Unmarshal(raw, &c) != nil || c.Query != query || c.Filter != module || c.Module == "" || c.ID == "" || (c.Kind != "task" && c.Kind != "section") {
			return SearchPage{}, fmt.Errorf("invalid search cursor")
		}
		for start < len(items) {
			x := items[start]
			if x.Module > c.Module || x.Module == c.Module && (x.Kind > c.Kind || x.Kind == c.Kind && x.ID > c.ID) {
				break
			}
			start++
		}
	}
	page := SearchPage{Items: items[start:]}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[len(page.Items)-1]
		data, _ := json.Marshal(struct{ Module, Kind, ID, Query, Filter string }{last.Module, last.Kind, last.ID, query, module})
		next := base64.RawURLEncoding.EncodeToString(data)
		page.NextCursor = &next
	}
	return page, nil
}
