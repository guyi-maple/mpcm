// Package output provides human-readable and JSON output.
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
)

// WriteText 以稳定的文本格式输出数据，保留嵌套字段和分页信息。
func WriteText(w io.Writer, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	renderJSON(w, raw)
	return nil
}

// renderJSON 对通用响应递归排版，保留未知字段和分页游标。
func renderJSON(w io.Writer, raw []byte) {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		fmt.Fprintln(w, string(raw))
		return
	}
	render(w, v, 0)
}
func render(w io.Writer, v any, indent int) {
	pad := strings.Repeat("  ", indent)
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := x[k]
			switch val.(type) {
			case map[string]any, []any:
				fmt.Fprintf(w, "%s%s:\n", pad, k)
				render(w, val, indent+1)
			default:
				fmt.Fprintf(w, "%s%s: %s\n", pad, k, scalar(val))
			}
		}
	case []any:
		if len(x) == 0 {
			fmt.Fprintf(w, "%s(none)\n", pad)
			return
		}
		if table(w, x, pad) {
			return
		}
		for _, item := range x {
			switch item.(type) {
			case map[string]any, []any:
				fmt.Fprintf(w, "%s-\n", pad)
				render(w, item, indent+1)
			default:
				fmt.Fprintf(w, "%s- %s\n", pad, scalar(item))
			}
		}
	default:
		fmt.Fprintf(w, "%s%s\n", pad, scalar(x))
	}
}
func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return x
	default:
		return fmt.Sprint(x)
	}
}
func table(w io.Writer, items []any, pad string) bool {
	// 只对结构一致且值均为单行标量的对象使用表格，避免隐藏嵌套数据。
	first, ok := items[0].(map[string]any)
	if !ok || len(first) == 0 {
		return false
	}
	keys := make([]string, 0, len(first))
	for k := range first {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok || len(m) != len(keys) {
			return false
		}
		for _, k := range keys {
			v, ok := m[k]
			if !ok {
				return false
			}
			switch v.(type) {
			case map[string]any, []any:
				return false
			}
			if strings.ContainsAny(scalar(v), "\n\r\t") {
				return false
			}
		}
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprint(tw, pad)
	fmt.Fprintln(tw, strings.Join(keys, "\t"))
	for _, item := range items {
		m := item.(map[string]any)
		values := make([]string, len(keys))
		for i, k := range keys {
			values[i] = scalar(m[k])
		}
		fmt.Fprint(tw, pad)
		fmt.Fprintln(tw, strings.Join(values, "\t"))
	}
	_ = tw.Flush()
	return true
}
