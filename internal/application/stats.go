package application

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"mpcm/internal/repository"
)

type OutputMetric struct {
	Time    string `json:"time"`
	Command string `json:"command"`
	Bytes   int64  `json:"bytes"`
}
type CommandStats struct {
	Command         string `json:"command"`
	Count           int    `json:"count"`
	Bytes           int64  `json:"bytes"`
	EstimatedTokens int64  `json:"estimatedTokens"`
}
type OutputStats struct {
	Items  []CommandStats `json:"items"`
	Method string         `json:"method"`
}

func metricPath(root string) string {
	return filepath.Join(root, ".project", "locks", "output-stats.jsonl")
}

// RecordOutput 只保存命令路径与字节数；使用本地锁目录避免同步或保存正文。
func RecordOutput(ctx context.Context, root, command string, n int64) error {
	lock, err := repository.Acquire(ctx, root)
	if err != nil {
		return err
	}
	defer lock.Close()
	path := metricPath(root)
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("invalid statistics file")
	} else if e != nil && !os.IsNotExist(e) {
		return e
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(OutputMetric{Time: time.Now().UTC().Format(time.RFC3339Nano), Command: command, Bytes: n})
}
func ReadOutputStats(ctx context.Context, root string) (OutputStats, error) {
	result := OutputStats{Items: []CommandStats{}, Method: "utf8-byte-proxy"}
	lock, err := repository.Acquire(ctx, root)
	if err != nil {
		return result, err
	}
	defer lock.Close()
	path := metricPath(root)
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return result, fmt.Errorf("invalid statistics file")
	} else if e != nil && !os.IsNotExist(e) {
		return result, e
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	defer f.Close()
	totals := map[string]*CommandStats{}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var x OutputMetric
		if json.Unmarshal(scan.Bytes(), &x) != nil || x.Bytes < 0 || x.Command == "" {
			return result, fmt.Errorf("invalid output statistics")
		}
		v := totals[x.Command]
		if v == nil {
			v = &CommandStats{Command: x.Command}
			totals[x.Command] = v
		}
		v.Count++
		v.Bytes += x.Bytes
		v.EstimatedTokens += x.Bytes
	}
	if err = scan.Err(); err != nil {
		return result, err
	}
	for _, v := range totals {
		result.Items = append(result.Items, *v)
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].Command < result.Items[j].Command })
	return result, nil
}
