package application

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetworkGitInteraction(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "git")
	body := `#!/bin/sh
case "$*" in
 *config*) exit 1;;
esac
if [ "$GIT_TERMINAL_PROMPT" = "0" ]; then
 [ "$GIT_ASKPASS" = "false" ] && [ "$GCM_INTERACTIVE" = "Never" ] && [ "$SSH_ASKPASS_REQUIRE" = "never" ] || exit 7
 case "$GIT_SSH_COMMAND" in *BatchMode=yes*) ;; *) exit 8;; esac
 echo "fatal: could not read Username for 'https://secret:token@example.com': terminal prompts disabled" >&2
 exit 1
fi
printf 'Username: ' >&2
read answer
[ "$answer" = "alice" ] || exit 9
printf 'abc\trefs/heads/mpcm/state\n'
`
	if err := os.WriteFile(script, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	var diag bytes.Buffer
	out, err := networkGit(context.Background(), dir, SyncOptions{Interactive: true, Stdin: strings.NewReader("alice\n"), Stderr: &diag}, "ls-remote")
	if err != nil || !strings.Contains(out, "refs/heads") || !strings.Contains(diag.String(), "Username:") {
		t.Fatalf("interactive: %q %q %v", out, diag.String(), err)
	}
	_, err = networkGit(context.Background(), dir, SyncOptions{}, "ls-remote")
	var se *SyncError
	if !errors.As(err, &se) || se.Code != "AUTHENTICATION_FAILED" || strings.Contains(err.Error(), "secret") {
		t.Fatalf("noninteractive: %v", err)
	}
}
func TestRemoteRedactionAndErrors(t *testing.T) {
	if got := safeRemote("https://alice:secret@example.com/repo?token=secret"); got != "https://example.com/repo" {
		t.Fatalf("remote: %s", got)
	}
	var out bytes.Buffer
	_, err := (&redactedWriter{out: &out}).Write([]byte("fatal https://alice:secret@example.com/path\n"))
	if err != nil || strings.Contains(out.String(), "secret") {
		t.Fatalf("redaction: %s %v", out.String(), err)
	}
	var split bytes.Buffer
	stream := &redactedWriter{out: &split}
	_, _ = stream.Write([]byte("fatal https://alice:"))
	_, _ = stream.Write([]byte("secret@example.com/path?token=hidden\n"))
	if strings.Contains(split.String(), "secret") || strings.Contains(split.String(), "hidden") {
		t.Fatalf("split credential leak: %s", split.String())
	}
	cases := map[string]string{"Permission denied (publickey)": "AUTHENTICATION_FAILED", "remote: 403 Forbidden": "PERMISSION_DENIED", "Could not resolve host": "NETWORK_ERROR", "other": "REMOTE_ERROR"}
	for text, code := range cases {
		var e *SyncError
		if err := syncFailure(text, errors.New("exit status 1")); !errors.As(err, &e) || e.Code != code {
			t.Fatalf("%s: %v", text, err)
		}
	}
}
