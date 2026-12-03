package cli

import (
	"bytes"
	"context"
	"mpcm/internal/application"
	"strings"
	"testing"
)

func TestUserSetMultipleWords(t *testing.T) {
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: test\ntechnology: {}\nconstraints: []\niterations: []\n")
	if _, err := application.Init(context.Background(), root, project); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if code := ExecuteWithInput([]string{"--root", root, "user", "show"}, strings.NewReader(""), &out, &diag); code == 0 || !strings.Contains(diag.String(), "user set") {
		t.Fatalf("missing user: %d %s", code, diag.String())
	}
	out.Reset()
	diag.Reset()
	if code := ExecuteWithInput([]string{"--root", root, "user", "set", "alice", "maple"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("set: %d %s", code, diag.String())
	}
	user, err := application.GetCurrentUser(context.Background(), root)
	if err != nil || user.ID != "alice maple" {
		t.Fatalf("user: %+v %v", user, err)
	}
}
