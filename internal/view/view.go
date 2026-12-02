// Package view 将 mpcm 的 JSON 响应展示为终端可读文本。
package view

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"mpcm/internal/cli"
)

type response struct {
	OK    *bool           `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details"`
	} `json:"error"`
}

// Execute 在进程内复用 mpcm 命令逻辑，并将响应转换为可读文本。
func Execute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var out, diag bytes.Buffer
	code := cli.ExecuteWithInput(args, stdin, &out, &diag)
	var r response
	decoder := json.NewDecoder(bytes.NewReader(out.Bytes()))
	decoder.UseNumber()
	if e := decoder.Decode(&r); e != nil || r.OK == nil {
		_, _ = io.Copy(stdout, &out)
		_, _ = io.Copy(stderr, &diag)
		return code
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		_, _ = io.Copy(stdout, &out)
		_, _ = io.Copy(stderr, &diag)
		return code
	}
	if !*r.OK {
		if r.Error == nil {
			_, _ = io.Copy(stdout, &out)
			_, _ = io.Copy(stderr, &diag)
			return code
		}
		fmt.Fprintf(stderr, "错误 [%s]：%s\n", r.Error.Code, r.Error.Message)
		if len(r.Error.Details) > 0 && string(r.Error.Details) != "null" {
			renderJSON(stderr, r.Error.Details)
		}
		diagnostic := strings.TrimSpace(diag.String())
		if diagnostic != "" && diagnostic != r.Error.Message {
			fmt.Fprintln(stderr, diagnostic)
		}
		return code
	}
	if len(r.Data) > 0 {
		renderJSON(stdout, r.Data)
	}
	_, _ = io.Copy(stderr, &diag)
	return code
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
			fmt.Fprintf(w, "%s（无）\n", pad)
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
		return "—"
	case bool:
		if x {
			return "是"
		}
		return "否"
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
