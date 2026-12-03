package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
	"mpcm/internal/application"
	"mpcm/internal/domain"
)

type bulkFile struct {
	SchemaVersion int `yaml:"schemaVersion"`
	Updates       []struct {
		ID              string `yaml:"id"`
		Status          string `yaml:"status"`
		ExpectedVersion int    `yaml:"expectedVersion"`
		Actor           string `yaml:"actor"`
		SessionID       string `yaml:"sessionId"`
		Reason          string `yaml:"reason"`
		EvidenceFile    string `yaml:"evidenceFile"`
	} `yaml:"updates"`
}

// readBulk 检查批量输入，证据文件在开始事务前全部读入。
func readBulk(reader io.Reader, module string) ([]application.UpdateRequest, error) {
	data, err := io.ReadAll(io.LimitReader(reader, domain.MaxInputBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > domain.MaxInputBytes {
		return nil, fmt.Errorf("bulk input too large")
	}
	var node yaml.Node
	if err = yaml.Unmarshal(data, &node); err != nil {
		return nil, err
	}
	if err = domain.ValidateYAMLStructure(&node); err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var input bulkFile
	if err = dec.Decode(&input); err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err = dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("multiple documents not allowed")
	}
	if input.SchemaVersion != 1 || len(input.Updates) == 0 {
		return nil, fmt.Errorf("invalid batch schema")
	}
	result := make([]application.UpdateRequest, 0, len(input.Updates))
	for _, u := range input.Updates {
		var evidence []byte
		if u.EvidenceFile != "" {
			if u.EvidenceFile == "-" {
				return nil, fmt.Errorf("evidence file cannot be stdin in bulk mode")
			}
			f, e := os.Open(u.EvidenceFile)
			if e != nil {
				return nil, e
			}
			evidence, e = io.ReadAll(io.LimitReader(f, domain.MaxInputBytes+1))
			_ = f.Close()
			if e != nil {
				return nil, e
			}
			if len(evidence) > domain.MaxInputBytes {
				return nil, fmt.Errorf("evidence too large")
			}
		}
		result = append(result, application.UpdateRequest{ID: u.ID, Module: module, Status: u.Status, Version: u.ExpectedVersion, Actor: u.Actor, SessionID: u.SessionID, Reason: u.Reason, Evidence: evidence})
	}
	return result, nil
}
