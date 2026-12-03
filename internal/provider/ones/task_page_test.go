package ones

import "testing"

func TestPaginateTasks(t *testing.T) {
	items := []SprintTask{{ID: "c", StatusID: "s"}, {ID: "a", StatusID: "s"}, {ID: "b", StatusID: "other"}}
	p, err := PaginateTasks(items, "it", "s", "", 1)
	if err != nil || len(p.Items) != 1 || p.Items[0].ID != "a" || p.NextCursor == nil {
		t.Fatalf("%+v %v", p, err)
	}
	next := *p.NextCursor
	p, err = PaginateTasks(items, "it", "s", next, 1)
	if err != nil || len(p.Items) != 1 || p.Items[0].ID != "c" || p.NextCursor != nil {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err = PaginateTasks(items, "it", "other", next, 1); err == nil {
		t.Fatal("cursor accepted for different filter")
	}
	items[0].Title = "changed"
	if _, err = PaginateTasks(items, "it", "s", next, 1); err == nil {
		t.Fatal("stale cursor accepted")
	}
}
