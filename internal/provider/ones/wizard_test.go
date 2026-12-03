package ones

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWizardReadsAllFieldPages(t *testing.T) {
	httpClient := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var req struct {
			ID     int `json:"id"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		data := `{"result":"SUCCESS","data":{"list":[{"id":"p","name":"Project"}]}}`
		if req.Params.Name == "get_issue_fields" {
			data = `{"result":"SUCCESS","data":{"list":[{"uuid":"f1","name":"First"}],"pageInfo":{"hasNextPage":true,"endCursor":"49"}}}`
			if req.Params.Arguments["cursor"] == "50" {
				data = `{"result":"SUCCESS","data":{"list":[{"uuid":"field054","name":"所属模块","field_type_uuid":"multi_project_module","value_type_desc":"multi_reference_object"},{"uuid":"dep1","name":"开始当前工作项需先完成的前置依赖","field_type_uuid":"multi_task_link","value_type_desc":"multi_reference_object"},{"uuid":"field005","name":"状态","field_type_uuid":"status","value_type_desc":"single_reference_object"},{"uuid":"field002","name":"描述","field_type_uuid":"desc","value_type_desc":"text"}],"pageInfo":{"hasNextPage":false}}}`
			}
		}
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"structuredContent":%s}}`, req.ID, data)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	c, err := NewMCPClient("https://mcp.ones.cn/mcp", "token", httpClient)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{}
	var out bytes.Buffer
	if err := configureProject(context.Background(), c, bufio.NewReader(strings.NewReader("\n1\n")), &out, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.ProjectID != "p" || cfg.Fields.Module != "field054" || cfg.Fields.Dependencies != "dep1" || cfg.Fields.Status != "field005" || cfg.Fields.Description != "field002" || cfg.Fields.Attachments != "" || cfg.TaskFile != "" || cfg.Fields.DesignRefs != "" || cfg.Fields.AcceptanceCriteria != "" {
		t.Fatalf("unexpected config %+v", cfg)
	}
}
