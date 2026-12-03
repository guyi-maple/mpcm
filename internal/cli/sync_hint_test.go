package cli

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestSyncWithoutWorkspaceShowsAttachHint(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("git", "-C", root, "init")
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %s %v", data, err)
	}
	var out, diag bytes.Buffer
	code := ExecuteWithInput([]string{"--root", root, "sync"}, strings.NewReader(""), &out, &diag)
	if code == 0 || !strings.Contains(diag.String(), "mpcm state attach") {
		t.Fatalf("code=%d stderr=%s", code, diag.String())
	}
}
