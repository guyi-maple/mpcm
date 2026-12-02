package application

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

type TaskSummary struct {
	ID      string `json:"id"`
	Module  string `json:"module"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	Ready   bool   `json:"ready"`
}
type TaskPage struct {
	Items      []TaskSummary `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}
type cursorData struct {
	Module     string `json:"m"`
	Status     string `json:"s"`
	LastModule string `json:"lm"`
	LastID     string `json:"li"`
	Revision   string `json:"r"`
}
type TaskDetail struct {
	Task       domain.Task    `json:"task"`
	Module     string         `json:"module"`
	Status     string         `json:"status"`
	Version    int            `json:"version"`
	Owner      sql.NullString `json:"-"`
	LeaseUntil sql.NullString `json:"-"`
	Reason     sql.NullString `json:"-"`
	State      map[string]any `json:"state"`
}

const readySQL = `s.status='pending' AND NOT EXISTS(SELECT 1 FROM staged_task_dependencies st JOIN tasks mt ON mt.id=st.task_id WHERE mt.module_id=t.module_id) AND NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN task_state ds ON ds.task_id=d.dependency_id WHERE d.task_id=t.id AND ds.status<>'completed') AND NOT EXISTS(SELECT 1 FROM task_design_refs r WHERE r.task_id=t.id AND r.resolved=0)`

// revision 绑定分页游标与定义及运行状态，变更后不接受旧游标。
func revision(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, `SELECT t.id,t.definition_hash,s.status,s.version,COALESCE(s.owner,''),COALESCE(s.lease_until,'') FROM tasks t JOIN task_state s ON s.task_id=t.id ORDER BY t.id`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var entries [][]any
	for rows.Next() {
		var id, h, status, owner, lease string
		var version int
		if err = rows.Scan(&id, &h, &status, &version, &owner, &lease); err != nil {
			return "", err
		}
		entries = append(entries, []any{id, h, status, version, owner, lease})
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	// 文件索引变化也会影响引用解析和 ready 结果。
	files, err := db.QueryContext(ctx, `SELECT relative_path,sha256 FROM file_index ORDER BY relative_path`)
	if err != nil {
		return "", err
	}
	for files.Next() {
		var path, digest string
		if err = files.Scan(&path, &digest); err != nil {
			files.Close()
			return "", err
		}
		entries = append(entries, []any{path, digest})
	}
	err = files.Err()
	files.Close()
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	return hash(b), nil
}

// ListTasks 返回按模块和任务 ID 稳定排序的摘要。
func ListTasks(ctx context.Context, root, module, status string, limit int, cursor string) (TaskPage, error) {
	page := TaskPage{Items: []TaskSummary{}}
	if limit < 1 || limit > 200 {
		return page, fmt.Errorf("invalid limit")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return page, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return page, err
	}
	rev, err := revision(ctx, s.DB)
	if err != nil {
		return page, err
	}
	c := cursorData{Module: module, Status: status, Revision: rev}
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || json.Unmarshal(raw, &c) != nil || c.Module != module || c.Status != status || c.Revision != rev {
			return page, fmt.Errorf("invalid or stale cursor")
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,t.module_id,t.title,s.status,s.version,(`+readySQL+`) FROM tasks t JOIN task_state s ON s.task_id=t.id WHERE (?='' OR t.module_id=?) AND (?='' OR s.status=?) AND (t.module_id>? OR (t.module_id=? AND t.id>?)) ORDER BY t.module_id,t.id LIMIT ?`, module, module, status, status, c.LastModule, c.LastModule, c.LastID, limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var item TaskSummary
		if err = rows.Scan(&item.ID, &item.Module, &item.Title, &item.Status, &item.Version, &item.Ready); err != nil {
			return page, err
		}
		page.Items = append(page.Items, item)
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[len(page.Items)-1]
		c.LastModule = last.Module
		c.LastID = last.ID
		b, _ := json.Marshal(c)
		v := base64.RawURLEncoding.EncodeToString(b)
		page.NextCursor = &v
	}
	return page, nil
}

// GetTask 返回完整定义与当前状态，不返回其他任务或设计正文。
func GetTask(ctx context.Context, root, id string) (TaskDetail, error) {
	var out TaskDetail
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return out, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return out, err
	}
	var raw string
	err = s.DB.QueryRowContext(ctx, `SELECT t.definition_json,t.module_id,s.status,s.version,s.owner,s.lease_until,s.reason FROM tasks t JOIN task_state s ON s.task_id=t.id WHERE t.id=?`, id).Scan(&raw, &out.Module, &out.Status, &out.Version, &out.Owner, &out.LeaseUntil, &out.Reason)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal([]byte(raw), &out.Task); err != nil {
		return out, err
	}
	out.State = map[string]any{"status": out.Status, "version": out.Version}
	if out.Owner.Valid {
		out.State["owner"] = out.Owner.String
	}
	if out.LeaseUntil.Valid {
		out.State["leaseUntil"] = out.LeaseUntil.String
	}
	if out.Reason.Valid {
		out.State["reason"] = out.Reason.String
	}
	return out, nil
}

type ModuleStatus struct {
	ID        string `json:"id"`
	Total     int    `json:"total"`
	Completed int    `json:"completed"`
	Ready     int    `json:"ready"`
}
type StatusSummary struct {
	Total     int            `json:"total"`
	Completed int            `json:"completed"`
	Pending   int            `json:"pending"`
	Running   int            `json:"running"`
	Review    int            `json:"review"`
	Blocked   int            `json:"blocked"`
	Failed    int            `json:"failed"`
	Modules   []ModuleStatus `json:"modules"`
}

// Status 按模块及状态聚合，不展开任务定义。
func Status(ctx context.Context, root string) (StatusSummary, error) {
	out := StatusSummary{Modules: []ModuleStatus{}}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return out, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return out, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id,COUNT(t.id),COALESCE(SUM(s.status='completed'),0),COALESCE(SUM(`+readySQL+`),0),COALESCE(SUM(s.status='pending'),0),COALESCE(SUM(s.status='running'),0),COALESCE(SUM(s.status='review'),0),COALESCE(SUM(s.status='blocked'),0),COALESCE(SUM(s.status='failed'),0) FROM modules m LEFT JOIN tasks t ON t.module_id=m.id LEFT JOIN task_state s ON s.task_id=t.id GROUP BY m.id ORDER BY m.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var m ModuleStatus
		var pending, running, review, blocked, failed int
		if err = rows.Scan(&m.ID, &m.Total, &m.Completed, &m.Ready, &pending, &running, &review, &blocked, &failed); err != nil {
			return out, err
		}
		out.Modules = append(out.Modules, m)
		out.Total += m.Total
		out.Completed += m.Completed
		out.Pending += pending
		out.Running += running
		out.Review += review
		out.Blocked += blocked
		out.Failed += failed
	}
	return out, rows.Err()
}
