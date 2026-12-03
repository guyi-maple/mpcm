package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// 复用测试程序模拟 Git，避免依赖 shell 或 Windows 的脚本文件关联。
func TestMain(m *testing.M) {
	if os.Getenv("MPCM_TEST_FAKE_GIT") == "1" {
		os.Exit(fakeGit())
	}
	os.Exit(m.Run())
}

func fakeGit() int {
	for _, arg := range os.Args[1:] {
		if arg == "config" {
			return 1
		}
	}
	if os.Getenv("GIT_TERMINAL_PROMPT") == "0" {
		if os.Getenv("GIT_ASKPASS") != "false" || os.Getenv("GCM_INTERACTIVE") != "Never" || os.Getenv("SSH_ASKPASS_REQUIRE") != "never" {
			return 7
		}
		if !strings.Contains(os.Getenv("GIT_SSH_COMMAND"), "BatchMode=yes") {
			return 8
		}
		fmt.Fprintln(os.Stderr, "fatal: could not read Username for 'https://secret:token@example.com': terminal prompts disabled")
		return 1
	}
	fmt.Fprint(os.Stderr, "Username: ")
	var answer string
	if _, err := fmt.Fscanln(os.Stdin, &answer); err != nil || answer != "alice" {
		return 9
	}
	fmt.Println("abc\trefs/heads/mpcm/state")
	return 0
}

func TestNetworkGitInteraction(t *testing.T) {
	dir := t.TempDir()
	name := "git"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), body, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPCM_TEST_FAKE_GIT", "1")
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
