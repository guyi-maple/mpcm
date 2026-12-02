package context

import (
	"strings"
	"testing"
)

func TestSections(t *testing.T) {
	doc := "# 标题\r\n\r\n```md\r\n## 假标题\r\n<!-- pcm:section=fake -->\r\n```\r\n\r\n## 状态机\r\n<!-- pcm:section=state-machine -->\r\n正文\r\n### 子标题\r\n内容\r\n## 恢复\r\n<!-- pcm:section=recovery -->\r\n恢复内容\r\n"
	sections, err := Sections([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 2 || sections[0].ID != "state-machine" || sections[1].ID != "recovery" {
		t.Fatalf("%+v", sections)
	}
	if !strings.Contains(doc[sections[0].Start:sections[0].End], "子标题") || strings.Contains(doc[sections[0].Start:sections[0].End], "## 恢复") {
		t.Fatal("章节范围错误")
	}
}
func TestDuplicateSection(t *testing.T) {
	_, err := Sections([]byte("## A\n<!-- pcm:section=x -->\n## B\n<!-- pcm:section=x -->\n"))
	if err == nil {
		t.Fatal("应拒绝重复 ID")
	}
}
func TestSetextHeading(t *testing.T) {
	doc := "状态机\n------\n<!-- pcm:section=state -->\n内容\n"
	s, err := Sections([]byte(doc))
	if err != nil || len(s) != 1 || s[0].ID != "state" || s[0].Start != 0 {
		t.Fatalf("Setext 章节: %+v %v", s, err)
	}
}
