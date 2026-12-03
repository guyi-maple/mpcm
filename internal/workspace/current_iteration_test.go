package workspace

import "testing"

func TestCurrentIterationScopedToProviderAndProject(t *testing.T) {
	root := t.TempDir()
	want := CurrentIteration{Provider: "ones.cn", ProjectID: "project1", ID: "sprint1"}
	if err := SetCurrentIteration(root, want); err != nil {
		t.Fatal(err)
	}
	got, err := GetCurrentIteration(root, "ones.cn", "project1")
	if err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = GetCurrentIteration(root, "ones.cn", "project2"); err == nil {
		t.Fatal("accepted another project")
	}
	if _, err = GetCurrentIteration(root, "file", "project1"); err == nil {
		t.Fatal("accepted another provider")
	}
	if err = SetCurrentIteration(root, CurrentIteration{Provider: "file", ProjectID: "project1", ID: "../bad"}); err == nil {
		t.Fatal("accepted invalid ID")
	}
}
