package ones

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
	"mpcm/internal/domain"
)

type BatchReceipt struct {
	Version     int               `json:"version"`
	PlanHash    string            `json:"planHash"`
	ProjectID   string            `json:"projectId"`
	IterationID string            `json:"iterationId"`
	Created     map[string]string `json:"created"`
	InFlight    string            `json:"inFlight,omitempty"`
}

// BatchCreateTasks 先持久化待创建标记，遇未知结果停止，避免自动重复创建。
func BatchCreateTasks(ctx context.Context, root, iteration, receiptPath string, plan []byte) (BatchReceipt, error) {
	cfg, err := Load(root)
	if err != nil {
		return BatchReceipt{}, err
	}
	return batchCreateTasks(ctx, root, cfg.ProjectID, iteration, receiptPath, plan, CreateIssue)
}
func batchCreateTasks(ctx context.Context, root, project, iteration, path string, plan []byte, create func(context.Context, string, string, string, string, string) (json.RawMessage, error)) (BatchReceipt, error) {
	result := BatchReceipt{}
	tf, err := domain.ParseTasks(plan)
	if err != nil {
		return result, err
	}
	if !issueIDPattern.MatchString(iteration) || !issueIDPattern.MatchString(project) {
		return result, fmt.Errorf("invalid project or iteration ID")
	}
	if len(tf.Tasks) == 0 {
		return result, fmt.Errorf("task plan is empty")
	}
	byID := map[string]domain.Task{}
	descriptions := map[string]string{}
	for _, t := range tf.Tasks {
		if len(t.Dependencies) > 0 || t.RemoteParentID != "" || t.Assignee != "" || t.Priority != "normal" {
			return result, fmt.Errorf("task %s has unsupported dependencies, assignee, priority or external parent", t.ID)
		}
		refs := make([]DesignRef, 0, len(t.DesignRefs))
		for _, r := range t.DesignRefs {
			refs = append(refs, DesignRef{Module: r.Module, Section: r.Section})
		}
		if err := ValidateDesignRefs(root, refs); err != nil {
			return result, err
		}
		desc := t.Description
		if len(t.AcceptanceCriteria) > 0 {
			desc += "\n\n验收标准：\n- " + strings.Join(t.AcceptanceCriteria, "\n- ")
		}
		if len(t.Scope) > 0 {
			desc += "\n\n范围：\n- " + strings.Join(t.Scope, "\n- ")
		}
		if len(t.ForbiddenScope) > 0 {
			desc += "\n\n禁止范围：\n- " + strings.Join(t.ForbiddenScope, "\n- ")
		}

		descriptions[t.ID] = desc
		byID[t.ID] = t
	}
	for _, t := range tf.Tasks {
		if t.ParentID != "" {
			if _, ok := byID[t.ParentID]; !ok {
				return result, fmt.Errorf("parent %s missing from plan", t.ParentID)
			}
		}
	}
	sum := sha256.Sum256(plan)
	hash := hex.EncodeToString(sum[:])
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLock()
	if err != nil {
		return result, err
	}
	if !ok {
		return result, fmt.Errorf("batch receipt is locked")
	}
	defer lock.Unlock()
	result = BatchReceipt{Version: 1, PlanHash: hash, ProjectID: project, IterationID: iteration, Created: map[string]string{}}
	if info, e := os.Lstat(path); e == nil {
		if !info.Mode().IsRegular() {
			return result, fmt.Errorf("receipt must be a regular file")
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return result, e
		}
		if e = json.Unmarshal(b, &result); e != nil {
			return result, e
		}
		if result.Version != 1 || result.PlanHash != hash || result.ProjectID != project || result.IterationID != iteration || result.Created == nil {
			return result, fmt.Errorf("receipt does not match plan or target")
		}
	} else if !os.IsNotExist(e) {
		return result, e
	}
	if result.InFlight != "" {
		return result, fmt.Errorf("task %s has unknown creation outcome; verify remotely before continuing", result.InFlight)
	}
	var visit func(string) error
	visit = func(id string) error {
		if result.Created[id] != "" {
			return nil
		}
		task := byID[id]
		parent := ""
		if task.ParentID != "" {
			if err := visit(task.ParentID); err != nil {
				return err
			}
			parent = result.Created[task.ParentID]
		}
		desc := descriptions[id]
		result.InFlight = id
		if err := saveBatchReceipt(path, result); err != nil {
			return err
		}
		raw, e := create(ctx, root, iteration, task.Title, desc, parent)
		if e != nil {
			return fmt.Errorf("task %s creation result requires verification: %w", id, e)
		}
		var remote struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &remote) != nil || !issueIDPattern.MatchString(remote.ID) {
			return fmt.Errorf("task %s creation result requires verification", id)
		}
		result.Created[id] = remote.ID
		result.InFlight = ""
		return saveBatchReceipt(path, result)
	}
	for _, task := range tf.Tasks {
		if err = visit(task.ID); err != nil {
			return result, err
		}
	}
	return result, nil
}
func saveBatchReceipt(path string, r BatchReceipt) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".mpcm-receipt-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
