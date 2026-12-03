package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

var manifestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var manifestHash = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// ReadManifest 严格限制清单结构、大小和重复项，避免遗漏内容被误判为已知。
func ReadManifest(r io.Reader) (map[string]string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 {
		return nil, fmt.Errorf("manifest exceeds 1 MiB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var input struct {
		SchemaVersion int `json:"schemaVersion"`
		Sections      []struct {
			Module  string `json:"iteration"`
			Section string `json:"section"`
			Hash    string `json:"hash"`
		} `json:"sections"`
	}
	if err := d.Decode(&input); err != nil {
		return nil, fmt.Errorf("invalid manifest: %w", err)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid manifest trailing data")
	}
	if input.SchemaVersion != 1 || input.Sections == nil {
		return nil, fmt.Errorf("invalid manifest schema")
	}
	out := map[string]string{}
	for _, x := range input.Sections {
		if !manifestID.MatchString(x.Module) || !manifestID.MatchString(x.Section) || !manifestHash.MatchString(x.Hash) {
			return nil, fmt.Errorf("invalid manifest entry")
		}
		key := strings.Join([]string{x.Module, x.Section}, "/")
		if _, ok := out[key]; ok {
			return nil, fmt.Errorf("duplicate manifest entry %s", key)
		}
		out[key] = x.Hash
	}
	return out, nil
}
