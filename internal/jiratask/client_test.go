package jiratask

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCloudClientAuthentication(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user@example.com" || pass != "secret" || r.URL.Path != "/rest/api/3/project/P" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"key":"P"}`))}, nil
	})}
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Key string `json:"key"`
	}
	err := (CloudClient{URL: "https://example.atlassian.net", Email: "user@example.com", TokenFile: path, HTTP: client}).Call(context.Background(), "GET", "/rest/api/3/project/P", nil, &result)
	if err != nil || result.Key != "P" {
		t.Fatalf("%+v %v", result, err)
	}
}
