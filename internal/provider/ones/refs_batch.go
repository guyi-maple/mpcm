package ones

// RefsUpdate 描述保存在本地任务中的章节关联。
type RefsUpdate struct {
	ID   string      `json:"id"`
	Refs []DesignRef `json:"refs"`
}
