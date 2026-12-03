package ones

import (
	"encoding/json"
	"testing"
)

func TestFieldMapping(t *testing.T) {
	m := FieldMapping{Module: "m", DesignRefs: "r", Dependencies: "d", AcceptanceCriteria: "a"}
	v := []FieldValue{{"m", json.RawMessage(`"core"`)}, {"r", json.RawMessage(`"[{\"iteration\":\"core\",\"section\":\"intro\"}]"`)}, {"d", json.RawMessage(`"[]"`)}, {"a", json.RawMessage(`"[\"test\"]"`)}}
	got, err := m.Decode(v)
	if err != nil || got.Module != "core" || len(got.DesignRefs) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err = m.Decode(v[:3]); err == nil {
		t.Fatal("missing field accepted")
	}
	if _, err = m.Decode(append(v, v[0])); err == nil {
		t.Fatal("duplicate field accepted")
	}
}
