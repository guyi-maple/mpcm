package ones

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// MCPClient 仅实现连接和工具发现；实际工具调用需依据服务端 schema 接入。
type MCPClient struct {
	endpoint, token, session, version string
	http                              *http.Client
	next                              int
}

func NewMCPClient(endpoint, token string, client *http.Client) (*MCPClient, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("invalid MCP HTTPS URL")
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("MCP token is required")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &MCPClient{endpoint: endpoint, token: token, http: client}, nil
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func (c *MCPClient) request(ctx context.Context, method string, params any, notify bool) (json.RawMessage, error) {
	c.next++
	reqBody := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if !notify {
		reqBody["id"] = c.next
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.token)
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	if c.version != "" {
		req.Header.Set("MCP-Protocol-Version", c.version)
	}
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MCP connection failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("ONES MCP 拒绝了凭据（HTTP 401）：请使用 ONES MCP 手工 token，确认 token 未过期且绑定正确团队；OpenAPI 的个人 API key 不能直接替代。当前尚不支持浏览器 OAuth 授权")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MCP server returned HTTP %d", resp.StatusCode)
	}
	if session := resp.Header.Get("Mcp-Session-Id"); session != "" {
		c.session = session
	}
	if notify {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024+1))
	if err != nil || len(b) > 4*1024*1024 {
		return nil, fmt.Errorf("invalid MCP response")
	}
	// Streamable HTTP 可以返回单条 JSON 或 SSE；只接受与本次请求匹配的结果。
	var messages [][]byte
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 4096), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				messages = append(messages, []byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))))
			}
		}
		if sc.Err() != nil {
			return nil, fmt.Errorf("invalid MCP event stream")
		}
	} else {
		messages = append(messages, b)
	}
	for _, msg := range messages {
		var response rpcResponse
		if json.Unmarshal(msg, &response) != nil || response.JSONRPC != "2.0" {
			continue
		}
		var id int
		if json.Unmarshal(response.ID, &id) != nil || id != c.next {
			continue
		}
		if response.Error != nil {
			return nil, fmt.Errorf("MCP request failed (code %d)", response.Error.Code)
		}
		if len(response.Result) == 0 {
			return nil, fmt.Errorf("MCP response missing result")
		}
		return response.Result, nil
	}
	return nil, fmt.Errorf("MCP response missing matching result")
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// CallTool 调用已由服务端公布的工具；isError 必须显式处理。
func (c *MCPClient) CallTool(ctx context.Context, name string, arguments map[string]any) (json.RawMessage, error) {
	result, err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments}, false)
	if err != nil {
		return nil, err
	}
	var response struct {
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(result, &response); err != nil {
		return nil, fmt.Errorf("invalid MCP tool result")
	}
	if response.IsError {
		return nil, fmt.Errorf("ONES MCP tool %s returned an error", name)
	}
	return result, nil
}

func (c *MCPClient) Initialize(ctx context.Context) ([]Tool, error) {
	result, err := c.request(ctx, "initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "mpcm", "version": "0.1.0"}}, false)
	if err != nil {
		return nil, err
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(result, &init) != nil || init.ProtocolVersion == "" {
		return nil, fmt.Errorf("invalid MCP initialize response")
	}
	c.version = init.ProtocolVersion
	if _, err = c.request(ctx, "notifications/initialized", map[string]any{}, true); err != nil {
		return nil, err
	}
	var all []Tool
	cursor := ""
	seen := map[string]bool{}
	for {
		p := map[string]any{}
		if cursor != "" {
			p["cursor"] = cursor
		}
		raw, err := c.request(ctx, "tools/list", p, false)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []Tool `json:"tools"`
			Next  string `json:"nextCursor"`
		}
		if json.Unmarshal(raw, &page) != nil || page.Tools == nil {
			return nil, fmt.Errorf("invalid MCP tools response")
		}
		all = append(all, page.Tools...)
		if page.Next == "" {
			break
		}
		if seen[page.Next] {
			return nil, fmt.Errorf("invalid MCP tools pagination")
		}
		seen[page.Next] = true
		cursor = page.Next
	}
	return all, nil
}
