// Package jiratask 实现 Jira Cloud 任务接口。
package jiratask

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"mpcm/internal/core"
)

// Client 隔离传输协议，后续 Server 可提供不同的 API 实现。
type Client interface {
	Call(context.Context, string, string, any, any) error
}
type CloudClient struct {
	URL, Email, TokenFile string
	HTTP                  *http.Client
}

func (c CloudClient) Call(ctx context.Context, method, path string, body, out any) error {
	token, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return err
	}
	var b io.Reader
	if body != nil {
		data, e := json.Marshal(body)
		if e != nil {
			return e
		}
		b = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, b)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.Email, strings.TrimSpace(string(token)))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Jira API returned HTTP %d", resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
	}
	return nil
}

type Provider struct {
	Client                          Client
	Project, IssueType, SubtaskType string
	StatusTargets                   map[string]string
}

func (p Provider) Hierarchy() core.TaskHierarchy {
	if p.SubtaskType == "" {
		return core.TaskHierarchy{Known: true, MaxDepth: 1}
	}
	return core.TaskHierarchy{Known: true, MaxDepth: 2}
}

type issue struct {
	Key    string `json:"key"`
	Fields struct {
		IssueType struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Subtask bool   `json:"subtask"`
		} `json:"issuetype"`
		Summary     string          `json:"summary"`
		Description json.RawMessage `json:"description"`
		Updated     string          `json:"updated"`
		Parent      *struct {
			Key string `json:"key"`
		} `json:"parent"`
		Status struct {
			ID       string `json:"id"`
			Category struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
	} `json:"fields"`
}

func category(key string) (core.TaskStatus, error) {
	switch key {
	case "new":
		return core.StatusTodo, nil
	case "indeterminate":
		return core.StatusDoing, nil
	case "done":
		return core.StatusDone, nil
	}
	return "", fmt.Errorf("unknown Jira status category %q", key)
}
func textADF(raw json.RawMessage) string {
	var node any
	if json.Unmarshal(raw, &node) != nil {
		return ""
	}
	var walk func(any) string
	walk = func(v any) string {
		switch x := v.(type) {
		case string:
			return x
		case map[string]any:
			if x["type"] == "text" {
				s, _ := x["text"].(string)
				return s
			}
			return walk(x["content"])
		case []any:
			var s []string
			for _, item := range x {
				t := walk(item)
				if t != "" {
					s = append(s, t)
				}
			}
			return strings.Join(s, "\n")
		}
		return ""
	}
	return walk(node)
}
func asTask(i issue) (core.Task, error) {
	status, err := category(i.Fields.Status.Category.Key)
	if err != nil {
		return core.Task{}, err
	}
	if i.Key == "" || i.Fields.Updated == "" {
		return core.Task{}, errors.New("Jira returned incomplete task")
	}
	kind := core.TaskRequirement
	if i.Fields.IssueType.Subtask {
		kind = core.TaskSubtask
	}
	parent := ""
	if kind == core.TaskSubtask && i.Fields.Parent != nil {
		parent = i.Fields.Parent.Key
	}
	return core.Task{Type: kind, ID: i.Key, ParentID: parent, Title: i.Fields.Summary, Description: textADF(i.Fields.Description), Status: status, Version: i.Fields.Updated}, nil
}
func (p Provider) issue(ctx context.Context, id string) (issue, error) {
	var i issue
	err := p.Client.Call(ctx, "GET", "/rest/api/3/issue/"+url.PathEscape(id)+"?fields=summary,description,updated,parent,status,issuetype", nil, &i)
	return i, err
}
func (p Provider) Get(ctx context.Context, id string) (core.Task, error) {
	i, err := p.issue(ctx, id)
	if err != nil {
		return core.Task{}, err
	}
	return asTask(i)
}

func (p Provider) List(ctx context.Context) ([]core.Task, error) {
	var all []core.Task
	token := ""
	seen := map[string]bool{}
	for {
		body := map[string]any{"jql": "project = " + strconvQuote(p.Project), "fields": []string{"summary", "description", "updated", "parent", "status", "issuetype"}, "maxResults": 100}
		if token != "" {
			body["nextPageToken"] = token
		}
		var result struct {
			Issues []issue `json:"issues"`
			Next   string  `json:"nextPageToken"`
			IsLast bool    `json:"isLast"`
		}
		if err := p.Client.Call(ctx, "POST", "/rest/api/3/search/jql", body, &result); err != nil {
			return nil, err
		}
		for _, i := range result.Issues {
			t, err := asTask(i)
			if err != nil {
				return nil, err
			}
			all = append(all, t)
		}
		if result.IsLast {
			return all, nil
		}
		if result.Next == "" || seen[result.Next] {
			return nil, errors.New("Jira search returned invalid pagination token")
		}
		seen[result.Next] = true
		token = result.Next
	}
}
func strconvQuote(s string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(s) + "\""
}
func (p Provider) Create(ctx context.Context, t core.Task) (core.Task, error) {
	if t.Title == "" || t.ID != "" || t.Version != "" || t.Status != "" {
		return core.Task{}, core.NotApplied(errors.New("title required; ID, version and status are assigned by Jira"))
	}
	typ := p.IssueType
	fields := map[string]any{"project": map[string]string{"key": p.Project}, "summary": t.Title}
	if t.ParentID != "" {
		if p.SubtaskType == "" {
			return core.Task{}, core.NotApplied(errors.New("subtask issue type is not configured"))
		}
		typ = p.SubtaskType
		fields["parent"] = map[string]string{"key": t.ParentID}
	}
	fields["issuetype"] = map[string]string{"id": typ}
	if t.Description != "" {
		fields["description"] = map[string]any{"type": "doc", "version": 1, "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": t.Description}}}}}
	}
	var result struct {
		Key string `json:"key"`
	}
	if err := p.Client.Call(ctx, "POST", "/rest/api/3/issue", map[string]any{"fields": fields}, &result); err != nil {
		return core.Task{}, err
	}
	if result.Key == "" {
		return core.Task{}, errors.New("Jira creation returned no key; reconcile before retrying")
	}
	task, err := p.Get(ctx, result.Key)
	if err != nil {
		return core.Task{}, fmt.Errorf("Jira task %s created; verification failed: %w", result.Key, err)
	}
	return task, nil
}
func (p Provider) UpdateStatus(ctx context.Context, tr core.Transition) (core.Task, error) {
	if !(tr.From == core.StatusTodo && tr.To == core.StatusDoing || tr.From == core.StatusDoing && tr.To == core.StatusDone) {
		return core.Task{}, core.NotApplied(errors.New("invalid status transition"))
	}
	original, err := p.issue(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	current, err := asTask(original)
	if err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if current.Version != tr.ExpectedVersion || current.Status != tr.From {
		return core.Task{}, core.NotApplied(errors.New("version or status conflict"))
	}
	var result struct {
		Transitions []struct {
			ID string `json:"id"`
			To struct {
				ID       string `json:"id"`
				Category struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"to"`
		} `json:"transitions"`
	}
	path := "/rest/api/3/issue/" + url.PathEscape(tr.TaskID) + "/transitions"
	if err = p.Client.Call(ctx, "GET", path, nil, &result); err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	var ids []string
	for _, v := range result.Transitions {
		status, e := category(v.To.Category.Key)
		if e == nil && status == tr.To && (p.StatusTargets[string(tr.To)] == "" || p.StatusTargets[string(tr.To)] == v.To.ID) {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) != 1 {
		return core.Task{}, core.NotApplied(fmt.Errorf("expected one Jira transition to %s matching configured status, found %d", tr.To, len(ids)))
	}
	latest, err := p.issue(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	if latest.Fields.Updated != current.Version || latest.Fields.Status.ID != original.Fields.Status.ID {
		return core.Task{}, core.NotApplied(errors.New("version or status conflict"))
	}
	if err = p.Client.Call(ctx, "POST", path, map[string]any{"transition": map[string]string{"id": ids[0]}}, nil); err != nil {
		return core.Task{}, err
	}
	updated, err := p.Get(ctx, tr.TaskID)
	if err != nil {
		return core.Task{}, fmt.Errorf("Jira transition may have succeeded; reconcile: %w", err)
	}
	if updated.Status != tr.To {
		return core.Task{}, errors.New("Jira transition returned unexpected status; reconcile")
	}
	return updated, nil
}
func (p Provider) IsTaskComplete(ctx context.Context, id string) (bool, error) {
	t, e := p.Get(ctx, id)
	return t.Status == core.StatusDone, e
}
func (p Provider) SelfCheck(ctx context.Context) (core.TaskProviderCheck, error) {
	var project any
	err := p.Client.Call(ctx, "GET", "/rest/api/3/project/"+url.PathEscape(p.Project), nil, &project)
	return core.TaskProviderCheck{Provider: "jira", Checked: []string{"project access"}, Issues: []string{}, Unverified: []string{"issue creation permissions and workflow transitions"}}, err
}
