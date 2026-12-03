package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

var iterationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type CurrentIteration struct {
	Provider  string `json:"provider"`
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}

// SetCurrentIteration 将当前迭代存放在工作区本地，不随共享状态同步。
func SetCurrentIteration(root string, current CurrentIteration) error {
	if (current.Provider != "file" && current.Provider != "ones.cn") || !iterationID.MatchString(current.ID) || !iterationID.MatchString(current.ProjectID) {
		return fmt.Errorf("invalid current iteration")
	}
	dir := filepath.Join(root, ".mpcm-local")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid local configuration directory")
	}
	path := filepath.Join(dir, "current-iteration.json")
	if info, err = os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("invalid current iteration file")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	b, err := json.Marshal(current)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".iteration-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err = tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
func GetCurrentIteration(root, provider, projectID string) (CurrentIteration, error) {
	var current CurrentIteration
	path := filepath.Join(root, ".mpcm-local", "current-iteration.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return current, fmt.Errorf("current iteration is not set; specify --iteration or select an iteration")
	}
	if err != nil {
		return current, err
	}
	if !info.Mode().IsRegular() {
		return current, fmt.Errorf("invalid current iteration file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return current, err
	}
	if err = json.Unmarshal(b, &current); err != nil {
		return current, err
	}
	if current.Provider != provider || current.ProjectID != projectID || !iterationID.MatchString(current.ID) {
		return current, fmt.Errorf("current iteration belongs to a different provider or project; specify --iteration or select an iteration")
	}
	return current, nil
}
