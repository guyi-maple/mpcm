package ones

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

type TaskPage struct {
	Items      []SprintTask `json:"items"`
	NextCursor *string      `json:"nextCursor"`
}
type taskCursor struct {
	Iteration string `json:"iteration"`
	Status    string `json:"status"`
	Hash      string `json:"hash"`
	Offset    int    `json:"offset"`
}

// PaginateTasks 按状态 ID 筛选并绑定数据快照；数据变化时拒绝旧游标。
func PaginateTasks(items []SprintTask, iteration, status, cursor string, limit int) (TaskPage, error) {
	page := TaskPage{Items: []SprintTask{}}
	if limit < 1 || limit > 200 {
		return page, fmt.Errorf("invalid limit")
	}
	filtered := []SprintTask{}
	for _, item := range items {
		if status == "" || item.StatusID == status {
			filtered = append(filtered, item)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].ID < filtered[j].ID })
	raw, err := json.Marshal(filtered)
	if err != nil {
		return page, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	offset := 0
	if cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil {
			return page, fmt.Errorf("invalid cursor")
		}
		var c taskCursor
		if json.Unmarshal(b, &c) != nil || c.Iteration != iteration || c.Status != status || c.Hash != hash || c.Offset < 0 || c.Offset >= len(filtered) {
			return page, fmt.Errorf("invalid or stale cursor")
		}
		offset = c.Offset
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	page.Items = filtered[offset:end]
	if end < len(filtered) {
		b, _ := json.Marshal(taskCursor{iteration, status, hash, end})
		next := base64.RawURLEncoding.EncodeToString(b)
		page.NextCursor = &next
	}
	return page, nil
}
