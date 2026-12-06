package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestWritePreservesLargeNumbersAndNestedFields(t *testing.T) {
	value := map[string]any{"version": json.Number("1796385240228001"), "nested": map[string]any{"name": "test"}, "items": []any{"first", "second"}}
	for _, mode := range []bool{false, true} {
		var out bytes.Buffer
		if err := Write(&out, mode, value); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "1796385240228001") || !strings.Contains(out.String(), "name") {
			t.Fatal(out.String())
		}
		if json.Valid(out.Bytes()) != mode {
			t.Fatalf("mode=%v output=%s", mode, out.String())
		}
	}
}
