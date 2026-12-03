package ones

import (
	"strings"
	"testing"
)

func TestDescriptionRefsRoundTrip(t *testing.T) {
	original := "原描述\r\n第二行\n"
	refs := []DesignRef{{Module: "core", Section: "intro"}}
	out, err := PutDescriptionRefs(original, refs)
	if err != nil {
		t.Fatal(err)
	}
	body, got, found, err := ParseDescription(out)
	if err != nil || !found || body != original || len(got) != 1 || got[0] != refs[0] {
		t.Fatalf("%q %+v %v %v", body, got, found, err)
	}
	changed, err := PutDescriptionRefs(out, []DesignRef{{Module: "core", Section: "next"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(changed, original) || strings.Count(changed, refsStart) != 1 {
		t.Fatal("description modified or duplicate marker")
	}
}
func TestDescriptionRefsRejectCorruption(t *testing.T) {
	for _, v := range []string{refsStart, refsEnd, refsStart + "\ninvalid\n" + refsEnd, refsStart + "\n" + refsWarning + "\n" + `{"version":1,"designRefs":[]} garbage` + "\n" + refsEnd} {
		if _, err := PutDescriptionRefs(v, nil); err == nil {
			t.Fatalf("accepted %q", v)
		}
	}
	if _, err := PutDescriptionRefs("text", []DesignRef{{Module: "../bad", Section: "x"}}); err == nil {
		t.Fatal("invalid ID accepted")
	}
	body, _, found, err := ParseDescription("普通描述")
	if err != nil || found || body != "普通描述" {
		t.Fatal("missing block handling")
	}
}

func TestDescriptionLeasePreserved(t *testing.T) {
	base, err := PutDescriptionRefs("描述", []DesignRef{{Module: "core", Section: "intro"}})
	if err != nil {
		t.Fatal(err)
	}
	lease := &Lease{Version: 1, Owner: "agent", SessionID: "session", ExpiresAt: "2026-12-04T12:00:00Z", ContextHash: "sha256:123"}
	withLease, err := PutDescriptionLease(base, lease)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := PutDescriptionRefs(withLease, []DesignRef{{Module: "core", Section: "next"}})
	if err != nil {
		t.Fatal(err)
	}
	_, block, found, err := parseDescriptionBlock(updated)
	if err != nil || !found || block.Lease == nil || *block.Lease != *lease || block.DesignRefs[0].Section != "next" {
		t.Fatalf("%+v %v", block, err)
	}
	cleared, err := PutDescriptionLease(updated, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, block, _, err = parseDescriptionBlock(cleared)
	if err != nil || block.Lease != nil {
		t.Fatalf("%+v %v", block, err)
	}
}
