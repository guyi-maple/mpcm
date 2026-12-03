package application

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// SyncOptions 控制 Git 认证交互；输出始终走诊断流，避免污染 JSON。
type SyncOptions struct {
	Interactive bool
	Stdin       io.Reader
	Stderr      io.Writer
}
type SyncCheck struct {
	Remote           string `json:"remote"`
	BranchExists     bool   `json:"branchExists"`
	CredentialHelper bool   `json:"credentialHelper"`
	WriteAccess      string `json:"writeAccess"`
}
type SyncError struct {
	Code    string
	Message string
}

func (e *SyncError) Error() string { return e.Message }

var urlCredentials = regexp.MustCompile(`(?i)(https?://)[^/@\s]+@`)
var urlQuery = regexp.MustCompile(`(?i)(https?://[^\s'"?#]+)\?[^\s'"]*`)

func redact(s string) string {
	return urlQuery.ReplaceAllString(urlCredentials.ReplaceAllString(s, "${1}[redacted]@"), "${1}?[redacted]")
}
func safeRemote(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
		return u.String()
	}
	return redact(s)
}
func syncFailure(output string, err error) error {
	lower := strings.ToLower(output)
	switch {
	case strings.Contains(lower, "permission denied (publickey)"), strings.Contains(lower, "authentication failed"), strings.Contains(lower, "could not read username"), strings.Contains(lower, "terminal prompts disabled"), strings.Contains(lower, "could not read password"), strings.Contains(lower, "access denied"), strings.Contains(lower, "http 401"), strings.Contains(lower, "error: 401"):
		return &SyncError{"AUTHENTICATION_FAILED", "Git authentication failed; configure a credential helper or SSH key and retry; local state is retained"}
	case strings.Contains(lower, "permission denied"), strings.Contains(lower, "403"), strings.Contains(lower, "not allowed to push"):
		return &SyncError{"PERMISSION_DENIED", "Git access was denied; verify repository permissions; local state is retained"}
	case strings.Contains(lower, "could not resolve host"), strings.Contains(lower, "could not resolve hostname"), strings.Contains(lower, "failed to connect"), strings.Contains(lower, "connection timed out"), strings.Contains(lower, "network is unreachable"):
		return &SyncError{"NETWORK_ERROR", "Git remote is unreachable; check network and remote configuration; local state is retained"}
	default:
		return &SyncError{"REMOTE_ERROR", fmt.Sprintf("Git remote operation failed (%v); check remote configuration and access; local state is retained", err)}
	}
}

// networkGit 保留标准输出用于解析，认证提示只写 stderr。
func networkGit(ctx context.Context, root string, opts SyncOptions, args ...string) (string, error) {
	gitArgs := []string{"-C", root}
	if !opts.Interactive {
		gitArgs = append(gitArgs, "-c", "credential.interactive=false")
	}
	cmd := exec.CommandContext(ctx, "git", append(gitArgs, args...)...)
	var out, diag bytes.Buffer
	var redactor *redactedWriter
	cmd.Stdout = &out
	if opts.Interactive {
		cmd.Stdin = opts.Stdin
		if opts.Stderr != nil {
			redactor = &redactedWriter{out: opts.Stderr}
			cmd.Stderr = io.MultiWriter(&diag, redactor)
		} else {
			cmd.Stderr = &diag
		}
	} else {
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=false", "GCM_INTERACTIVE=Never", "SSH_ASKPASS_REQUIRE=never")
		// 保留已有 SSH 命令配置，同时让 SSH 在无人值守时拒绝密码提示。
		ssh := os.Getenv("GIT_SSH_COMMAND")
		if ssh == "" {
			if configured, e := gitCommand(root, "config", "--get", "core.sshCommand"); e == nil {
				ssh = configured
			}
		}
		if ssh == "" {
			ssh = "ssh"
		}
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND="+ssh+" -oBatchMode=yes")
		cmd.Stderr = &diag
	}
	err := cmd.Run()
	if redactor != nil {
		_ = redactor.flush()
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", &SyncError{"SYNC_CANCELLED", "Git operation cancelled; local state is retained"}
		}
		return "", syncFailure(diag.String(), err)
	}
	return strings.TrimSpace(out.String()), nil
}

// 缓冲不完整行，防止 URL 凭据被跨次写入拆开；无换行的常见交互提示及时输出。
type redactedWriter struct {
	out     io.Writer
	pending []byte
}

func (w *redactedWriter) Write(b []byte) (int, error) {
	w.pending = append(w.pending, b...)
	if bytes.Contains(w.pending, []byte("\n")) || bytes.HasSuffix(w.pending, []byte(": ")) || bytes.HasSuffix(w.pending, []byte("? ")) {
		if err := w.flush(); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}
func (w *redactedWriter) flush() error {
	if len(w.pending) == 0 {
		return nil
	}
	_, err := io.WriteString(w.out, redact(string(w.pending)))
	w.pending = nil
	return err
}

// CheckShared 只读取配置和远端引用，不暂存、提交、fetch 或推送。
func CheckShared(ctx context.Context, root string, opts SyncOptions) (SyncCheck, error) {
	var result SyncCheck
	branch, err := gitCommand(root, "branch", "--show-current")
	if err != nil || branch != "mpcm/state" {
		return result, fmt.Errorf("shared state must be on mpcm/state branch")
	}
	remote, err := gitCommand(root, "remote", "get-url", "origin")
	if err != nil {
		return result, &SyncError{"REMOTE_ERROR", "origin remote is not configured"}
	}
	result.Remote = safeRemote(remote)
	result.WriteAccess = "not_checked"
	if helper, e := gitCommand(root, "config", "--get-all", "credential.helper"); e == nil && strings.TrimSpace(helper) != "" {
		result.CredentialHelper = true
	}
	refs, err := networkGit(ctx, root, opts, "ls-remote", "--heads", "origin", "refs/heads/mpcm/state")
	if err != nil {
		return result, err
	}
	result.BranchExists = refs != ""
	return result, nil
}
