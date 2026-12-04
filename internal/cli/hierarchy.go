package cli

import (
	"fmt"
	"io"
	"mpcm/internal/core"
	"mpcm/internal/output"
	"sort"
	"strconv"
	"strings"
)

func printChildren(out io.Writer, tasks []core.Task, parent string) error {
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	for _, t := range tasks {
		if t.ParentID == parent {
			if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Version, strconv.Quote(t.Title)); err != nil {
				return err
			}
		}
	}
	return nil
}

// 使用显式栈遍历，避免任务深度受递归调用栈限制。
func printTaskTree(out io.Writer, tasks []core.Task, root string) error {
	byID := make(map[string]core.Task, len(tasks))
	children := make(map[string][]string)
	for _, t := range tasks {
		if t.ID == "" {
			return fmt.Errorf("task has empty ID")
		}
		if _, ok := byID[t.ID]; ok {
			return fmt.Errorf("duplicate task %q", t.ID)
		}
		byID[t.ID] = t
		children[t.ParentID] = append(children[t.ParentID], t.ID)
	}
	for k := range children {
		sort.Strings(children[k])
	}
	type frame struct {
		id    string
		depth int
	}
	stack := []frame{}
	if root != "" {
		if _, ok := byID[root]; !ok {
			return fmt.Errorf("task %q not found in selected tasks", root)
		}
		stack = append(stack, frame{root, 0})
	} else {
		roots := []string{}
		for id, t := range byID {
			if t.ParentID == "" {
				roots = append(roots, id)
			} else if _, ok := byID[t.ParentID]; !ok {
				roots = append(roots, id)
			}
		}
		sort.Strings(roots)
		for i := len(roots) - 1; i >= 0; i-- {
			stack = append(stack, frame{roots[i], 0})
		}
	}
	seen := map[string]bool{}
	for len(stack) > 0 {
		item := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[item.id] {
			return fmt.Errorf("cycle or duplicate in task hierarchy at %q", item.id)
		}
		seen[item.id] = true
		t := byID[item.id]
		if _, err := fmt.Fprintf(out, "%s%s\t%s\t%s\n", strings.Repeat("  ", item.depth), t.ID, t.Status, strconv.Quote(t.Title)); err != nil {
			return err
		}
		sub := children[item.id]
		for i := len(sub) - 1; i >= 0; i-- {
			stack = append(stack, frame{sub[i], item.depth + 1})
		}
	}
	if root == "" && len(seen) != len(tasks) {
		return fmt.Errorf("task hierarchy contains a cycle")
	}
	return nil
}

// JSON 以平面任务数组表达树；每项的 parentId 保留完整层级关系。
func taskTreeJSON(tasks []core.Task, root string) []core.Task {
	if root == "" {
		return tasks
	}
	children := map[string][]core.Task{}
	byID := map[string]core.Task{}
	for _, t := range tasks {
		children[t.ParentID] = append(children[t.ParentID], t)
		byID[t.ID] = t
	}
	result := []core.Task{}
	stack := []string{root}
	seen := map[string]bool{}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[id] {
			continue
		}
		seen[id] = true
		if t, ok := byID[id]; ok {
			result = append(result, t)
		}
		for _, child := range children[id] {
			stack = append(stack, child.ID)
		}
	}
	return result
}

func writeMessage(out io.Writer, jsonMode bool, message string) (int, error) {
	if jsonMode {
		err := output.Write(out, true, map[string]string{"message": message})
		return 0, err
	}
	return fmt.Fprintln(out, message)
}
