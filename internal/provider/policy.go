package provider

import (
	"context"
	"fmt"
	"mpcm/internal/application"
	"mpcm/internal/provider/ones"
	"mpcm/internal/workspace"
)

// ProjectIdentity 由 provider 解析当前项目，用于隔离本地选择。
func ProjectIdentity(ctx context.Context, root string) (string, error) {
	name, err := Selected(root)
	if err != nil {
		return "", err
	}
	switch name {
	case "ones.cn":
		cfg, e := ones.Load(root)
		if e != nil {
			return "", e
		}
		return cfg.ProjectID, nil
	case "file":
		state, e := workspace.Discover(root, root)
		if e != nil {
			return "", e
		}
		p, _, e := application.ReadProject(ctx, state)
		if e != nil {
			return "", e
		}
		return p.ID, nil
	default:
		return "", fmt.Errorf("provider not registered")
	}
}

// CheckCommand 阻止尚未接入的操作意外写入其他存储。
func CheckCommand(root, path string) error {
	name, err := Selected(root)
	if err != nil {
		return err
	}
	if name == "file" {
		return nil
	}
	supported := map[string]bool{
		"mpcm init": true, "mpcm validate": true, "mpcm search": true, "mpcm status": true, "mpcm task next": true, "mpcm task assign": true, "mpcm task recover": true, "mpcm task bulk-update": true, "mpcm project info": true, "mpcm project update": true, "mpcm iteration list": true, "mpcm iteration use": true, "mpcm iteration current": true, "mpcm iteration create": true, "mpcm iteration design": true, "mpcm iteration bind": true, "mpcm iteration sync": true, "mpcm iteration apply-plan": true, "mpcm iteration hashes": true, "mpcm iteration replace-design": true,
		"mpcm task update": true, "mpcm task list": true, "mpcm task dependencies": true, "mpcm task dependency-add": true, "mpcm task create": true, "mpcm task create-batch": true, "mpcm task get": true, "mpcm task workflows": true, "mpcm task context": true, "mpcm task refs-set": true, "mpcm task refs-batch": true, "mpcm task renew": true, "mpcm task transition": true, "mpcm task claim": true,
	}
	if !supported[path] {
		return fmt.Errorf("selected provider does not support %s; refusing to use another task store", path)
	}
	return nil
}
