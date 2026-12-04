// Package output 提供统一的终端文本和机器可读 JSON 输出。
package output

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

type contextKey struct{}

func WithJSON(ctx context.Context, enabled bool) context.Context {
	return context.WithValue(ctx, contextKey{}, enabled)
}
func JSON(ctx context.Context) bool { v, _ := ctx.Value(contextKey{}).(bool); return v }

// Write 保留 JSON 数字精度，终端格式递归显示全部字段。
func Write(out io.Writer, jsonMode bool, value any) error {
	if jsonMode {
		return json.NewEncoder(out).Encode(value)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var data any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err = dec.Decode(&data); err != nil {
		return err
	}
	return render(out, data, "")
}
func render(out io.Writer, v any, indent string) error {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch item := x[k].(type) {
			case map[string]any, []any:
				if _, err := fmt.Fprintf(out, "%s%s:\n", indent, k); err != nil {
					return err
				}
				if err := render(out, item, indent+"  "); err != nil {
					return err
				}
			default:
				if _, err := fmt.Fprintf(out, "%s%s: %v\n", indent, k, item); err != nil {
					return err
				}
			}
		}
		return nil
	case []any:
		for i, item := range x {
			if i > 0 {
				if _, err := fmt.Fprintln(out); err != nil {
					return err
				}
			}
			if err := render(out, item, indent); err != nil {
				return err
			}
		}
		return nil
	default:
		_, err := fmt.Fprintf(out, "%s%v\n", indent, x)
		return err
	}
}
