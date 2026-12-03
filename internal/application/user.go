package application

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mpcm/internal/repository"
)

type CurrentUser struct {
	ID string `json:"id"`
}

func userPath(root string) string {
	return filepath.Join(root, ".project", "locks", "current-user.json")
}
func readCurrentUser(root string) (string, error) {
	path := userPath(root)
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("current user is not set; run mpcm user set <ID>")
		}
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("current user file is not a regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var u CurrentUser
	if err := json.Unmarshal(b, &u); err != nil {
		return "", err
	}
	if u.ID == "" || strings.TrimSpace(u.ID) != u.ID {
		return "", fmt.Errorf("invalid current user")
	}
	return u.ID, nil
}
func GetCurrentUser(ctx context.Context, root string) (CurrentUser, error) {
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return CurrentUser{}, err
	}
	defer s.Close()
	id, err := readCurrentUser(root)
	return CurrentUser{ID: id}, err
}
func SetCurrentUser(ctx context.Context, root, id string) error {
	if id == "" || strings.TrimSpace(id) != id || len(id) > 256 {
		return fmt.Errorf("invalid user ID")
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	path := userPath(root)
	ignorePath := filepath.Join(filepath.Dir(path), ".gitignore")
	ignore, err := os.ReadFile(ignorePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if !strings.Contains("\n"+string(ignore)+"\n", "\n/current-user.json\n") {
		ignore = append(ignore, []byte("\n/current-user.json\n")...)
		if err = os.WriteFile(ignorePath, ignore, 0600); err != nil {
			return err
		}
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("current user file is not a regular file")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	b, err := json.Marshal(CurrentUser{ID: id})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".current-user-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// AssignTask updates a pending task's designated user; an empty ID clears it.
func AssignTask(ctx context.Context, root, taskID, userID string) error {
	if strings.TrimSpace(userID) != userID || len(userID) > 256 {
		return fmt.Errorf("invalid user ID")
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	all, err := repository.AllTasks(root)
	if err != nil {
		return err
	}
	for _, task := range all {
		if task.ID != taskID {
			continue
		}
		if task.State.Status != "pending" {
			return fmt.Errorf("assignee can only be changed for pending tasks")
		}
		task.Assignee = userID
		task.State.Version++
		task.State.UpdatedAt = nowUTC()
		return repository.WriteTask(root, task)
	}
	return fmt.Errorf("task not found: %s", taskID)
}
