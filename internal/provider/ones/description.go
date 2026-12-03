package ones

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

const refsStart = "<!-- mpcm:design-refs:start -->"
const refsEnd = "<!-- mpcm:design-refs:end -->"
const refsWarning = "以下内容由 mpcm 管理，用于关联设计章节，请勿删除或手动修改。"

var refID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type refsBlock struct {
	Version    int         `json:"version"`
	DesignRefs []DesignRef `json:"designRefs"`
	Lease      *Lease      `json:"lease,omitempty"`
}

// Lease 是写入描述区块的协作信息；它不构成原子锁。
type Lease struct {
	Version     int    `json:"version"`
	Owner       string `json:"owner"`
	SessionID   string `json:"sessionId"`
	ExpiresAt   string `json:"expiresAt"`
	ContextHash string `json:"contextHash,omitempty"`
}

// ParseDescription 将用户描述与章节引用分开；缺失区块以 found=false 表示。
func ParseDescription(description string) (body string, refs []DesignRef, found bool, err error) {
	body, block, found, err := parseDescriptionBlock(description)
	return body, block.DesignRefs, found, err
}

func parseDescriptionBlock(description string) (body string, result refsBlock, found bool, err error) {
	starts, ends := strings.Count(description, refsStart), strings.Count(description, refsEnd)
	if starts == 0 && ends == 0 {
		return description, refsBlock{}, false, nil
	}
	if starts != 1 || ends != 1 {
		return "", refsBlock{}, false, fmt.Errorf("invalid or duplicate mpcm design references markers")
	}
	start, end := strings.Index(description, refsStart), strings.Index(description, refsEnd)
	if end < start+len(refsStart) || (start > 0 && description[start-1] != '\n') || strings.TrimSpace(description[end+len(refsEnd):]) != "" {
		return "", refsBlock{}, false, fmt.Errorf("invalid mpcm design references block position")
	}
	content := strings.TrimSpace(description[start+len(refsStart) : end])
	lines := strings.SplitN(content, "\n", 2)
	if len(lines) != 2 || strings.TrimSpace(lines[0]) != refsWarning {
		return "", refsBlock{}, false, fmt.Errorf("invalid mpcm design references warning")
	}
	var block refsBlock
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(lines[1])))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&block); err != nil {
		return "", refsBlock{}, false, fmt.Errorf("invalid mpcm design references JSON")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return "", refsBlock{}, false, fmt.Errorf("extra data in mpcm design references")
	}
	if block.Version != 1 || block.DesignRefs == nil {
		return "", refsBlock{}, false, fmt.Errorf("invalid mpcm design references version or list")
	}
	seen := map[DesignRef]bool{}
	for _, ref := range block.DesignRefs {
		if !refID.MatchString(ref.Module) || !refID.MatchString(ref.Section) || seen[ref] {
			return "", refsBlock{}, false, fmt.Errorf("invalid or duplicate design reference")
		}
		seen[ref] = true
	}
	if block.Lease != nil {
		if block.Lease.Version < 1 || strings.TrimSpace(block.Lease.Owner) == "" || strings.TrimSpace(block.Lease.SessionID) == "" {
			return "", refsBlock{}, false, fmt.Errorf("invalid mpcm lease")
		}
		if _, err := time.Parse(time.RFC3339Nano, block.Lease.ExpiresAt); err != nil {
			return "", refsBlock{}, false, fmt.Errorf("invalid mpcm lease expiration")
		}
	}
	return description[:start], block, true, nil
}

// PutDescriptionRefs 更新受管理区块，原始描述的字节保持不变；损坏的标记不会被覆盖。
func PutDescriptionRefs(description string, refs []DesignRef) (string, error) {
	body, old, _, err := parseDescriptionBlock(description)
	if err != nil {
		return "", err
	}
	if refs == nil {
		refs = []DesignRef{}
	}
	b, err := json.Marshal(refsBlock{Version: 1, DesignRefs: refs, Lease: old.Lease})
	if err != nil {
		return "", err
	}
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	result := body + refsStart + "\n" + refsWarning + "\n" + string(b) + "\n" + refsEnd
	if _, _, _, err := ParseDescription(result); err != nil {
		return "", err
	}
	return result, nil
}

// PutDescriptionLease 只更新租约并保留用户描述与章节引用。
func PutDescriptionLease(description string, lease *Lease) (string, error) {
	body, block, found, err := parseDescriptionBlock(description)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("工作项缺少章节引用区块")
	}
	block.Lease = lease
	data, err := json.Marshal(block)
	if err != nil {
		return "", err
	}
	result := body + refsStart + "\n" + refsWarning + "\n" + string(data) + "\n" + refsEnd
	if _, _, _, err := parseDescriptionBlock(result); err != nil {
		return "", err
	}
	return result, nil
}
