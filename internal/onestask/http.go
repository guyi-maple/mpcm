package onestask

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// HTTPClient uses an MCP streamable HTTP session for each tool invocation.
type HTTPClient struct {
	URL       string
	TokenFile string
	HTTP      *http.Client
}
type rpcResponse struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c HTTPClient) post(ctx context.Context, session string, payload any) (rpcResponse, string, error) {
	var result rpcResponse
	body, err := json.Marshal(payload)
	if err != nil {
		return result, "", err
	}
	token, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return result, "", fmt.Errorf("read ONES credential: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return result, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
		req.Header.Set("MCP-Protocol-Version", "2025-03-26")
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return result, "", fmt.Errorf("MCP request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, "", fmt.Errorf("MCP request failed: HTTP %d", resp.StatusCode)
	}
	sid := resp.Header.Get("Mcp-Session-Id")
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return result, sid, nil
	}
	var raw []byte
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(io.LimitReader(resp.Body, 8<<20))
		scanner.Buffer(make([]byte, 4096), 8<<20)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				raw = append(raw, strings.TrimSpace(strings.TrimPrefix(line, "data:"))...)
				break
			}
		}
		if err = scanner.Err(); err != nil {
			return result, sid, err
		}
	} else {
		raw, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return result, sid, err
		}
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return result, sid, fmt.Errorf("invalid MCP response: %w", err)
	}
	if result.Error != nil {
		return result, sid, fmt.Errorf("MCP error %d: %s", result.Error.Code, result.Error.Message)
	}
	return result, sid, nil
}
func (c HTTPClient) Call(ctx context.Context, name string, args any, out any) error {
	_, sid, err := c.post(ctx, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "mpcm", "version": "0.1"}}})
	if err != nil {
		return err
	}
	if _, _, err = c.post(ctx, sid, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		return err
	}
	response, _, err := c.post(ctx, sid, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	if err != nil {
		return err
	}
	var result struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err = json.Unmarshal(response.Result, &result); err != nil {
		return fmt.Errorf("invalid MCP tool result: %w", err)
	}
	if result.IsError {
		return errors.New("ONES MCP tool returned an error")
	}
	if out == nil {
		return nil
	}
	raw := result.Structured
	if len(raw) == 0 || string(raw) == "null" {
		for _, item := range result.Content {
			if item.Type == "text" {
				raw = []byte(item.Text)
				break
			}
		}
	}
	if len(raw) == 0 {
		return errors.New("ONES MCP tool returned no structured result")
	}
	if err = json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid ONES tool payload: %w", err)
	}
	return nil
}
