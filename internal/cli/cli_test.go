package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestVersionAndErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		ok   bool
	}{{[]string{"version"}, 0, true}, {[]string{"version", "--limit", "201"}, 2, false}, {[]string{"unknown"}, 2, false}} {
		var out, diag bytes.Buffer
		if got := Execute(tc.args, &out, &diag); got != tc.code {
			t.Fatalf("%v: %d", tc.args, got)
		}
		var v struct {
			OK bool `json:"ok"`
		}
		if err := json.Unmarshal(out.Bytes(), &v); err != nil || v.OK != tc.ok {
			t.Fatalf("%v: %s %v", tc.args, out.String(), err)
		}
	}
	var out, diag bytes.Buffer
	if Execute([]string{"--help"}, &out, &diag) != 0 || !strings.Contains(out.String(), "mpcm") {
		t.Fatal(out.String())
	}
}
