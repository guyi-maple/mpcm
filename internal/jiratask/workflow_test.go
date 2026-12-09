package jiratask

import (
	"bytes"
	"context"
	"encoding/json"
	"mpcm/internal/output"
	"strings"
	"testing"
)

func TestWorkflowSetAndShow(t *testing.T) {
	settings := map[string]string{}
	var out bytes.Buffer
	if err := workflowCommand(output.WithJSON(context.Background(), true), []string{"set-status", "--state", "doing", "--id", "3"}, settings, &out); err != nil || !json.Valid(out.Bytes()) {
		t.Fatalf("%s %v", out.String(), err)
	}
	targets, err := ParseStatusTargets(settings["status_targets"])
	if err != nil || targets["doing"] != "3" {
		t.Fatalf("%v %v", targets, err)
	}
	out.Reset()
	if err = workflowCommand(context.Background(), []string{"show"}, settings, &out); err != nil || !strings.Contains(out.String(), "3") {
		t.Fatalf("%s %v", out.String(), err)
	}
	if err = workflowCommand(context.Background(), []string{"set-status", "--state", "other", "--id", "3"}, settings, &out); err == nil {
		t.Fatal("invalid state accepted")
	}
}
