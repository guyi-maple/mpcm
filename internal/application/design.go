package application

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	pcmcontext "mpcm/internal/context"
	"mpcm/internal/repository"
)

type DesignResult struct {
	Module   string               `json:"module"`
	Sections []pcmcontext.Section `json:"sections,omitempty"`
	Section  *pcmcontext.Section  `json:"section,omitempty"`
	Content  string               `json:"content,omitempty"`
}

// ReadDesign 根据章节索引读取设计；完整读取须由调用方明确要求。
func ReadDesign(ctx context.Context, root, module, section string, list, full bool) (DesignResult, error) {
	result := DesignResult{Module: module}
	if (section != "" && (list || full)) || (list && full) || (section == "" && !list && !full) {
		return result, fmt.Errorf("select exactly one of section, sections or full")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return result, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return result, err
	}
	var count int
	if err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM modules WHERE id=?`, module).Scan(&count); err != nil {
		return result, err
	}
	if count == 0 {
		return result, sql.ErrNoRows
	}
	rel := filepath.ToSlash(filepath.Join(".project", "modules", module, "design.md"))
	if err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM file_index WHERE relative_path=?`, rel).Scan(&count); err != nil {
		return result, err
	}
	if count == 0 {
		return result, sql.ErrNoRows
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT section_id,title,byte_start,byte_end,content_hash,estimated_tokens FROM design_sections WHERE module_id=? ORDER BY byte_start`, module)
	if err != nil {
		return result, err
	}
	var sections []pcmcontext.Section
	for rows.Next() {
		var v pcmcontext.Section
		if err = rows.Scan(&v.ID, &v.Title, &v.Start, &v.End, &v.Hash, &v.EstimatedTokens); err != nil {
			rows.Close()
			return result, err
		}
		sections = append(sections, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	if list {
		result.Sections = sections
		if result.Sections == nil {
			result.Sections = []pcmcontext.Section{}
		}
		return result, nil
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return result, err
	}
	if full {
		result.Content = string(data)
		return result, nil
	}
	for _, s := range sections {
		if s.ID == section {
			if s.Start < 0 || s.End < s.Start || s.End > len(data) {
				return result, ErrStale
			}
			result.Section = &s
			result.Content = string(data[s.Start:s.End])
			return result, nil
		}
	}
	return result, sql.ErrNoRows
}
