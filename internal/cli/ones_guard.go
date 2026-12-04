package cli

import (
	"context"
	"fmt"
	"mpcm/internal/core"
	"mpcm/internal/providerconfig"
	"strings"
)

// 供应商专属创建同样使用本地迭代锁，避免与归档竞争。
func guardONESCreate(ctx context.Context, cfg providerconfig.Config, base core.Service, args []string, fn func() error) error {
	if cfg.Task.Name != "ones" {
		return fmt.Errorf("ONES task provider is not connected")
	}
	iteration := ""
	for i := 2; i < len(args); i++ {
		if args[i] == "--iteration" && i+1 < len(args) {
			iteration = args[i+1]
			i++
		} else if strings.HasPrefix(args[i], "--iteration=") {
			iteration = strings.TrimPrefix(args[i], "--iteration=")
		}
	}
	if strings.TrimSpace(iteration) == "" {
		return fmt.Errorf("task create requires --iteration ID")
	}
	svc, err := cfg.Resolve(base)
	if err != nil {
		return err
	}
	store, ok := svc.Storage.(core.IterationStore)
	if !ok {
		return core.ErrNotConfigured
	}
	bindings, ok := svc.Storage.(core.IterationBindingStore)
	if !ok {
		return core.ErrNotConfigured
	}
	phases, ok := svc.Storage.(core.IterationArchiveStateStore)
	if !ok || svc.Coordination == nil {
		return core.ErrNotConfigured
	}
	iterations, err := store.ListIterations(ctx)
	if err != nil {
		return err
	}
	local := ""
	for _, item := range iterations {
		if item.State != "active" {
			continue
		}
		remote, found, err := bindings.GetProviderIteration(ctx, item.ID, svc.TaskNamespace)
		if err != nil {
			return err
		}
		if found && remote.ID == iteration {
			if local != "" {
				return fmt.Errorf("ONES iteration %q has multiple local bindings", iteration)
			}
			local = item.ID
		}
	}
	if local == "" {
		return fmt.Errorf("ONES iteration %q is not bound to an active CLI iteration; use mpcm iteration bind", iteration)
	}
	return core.WithIterationLock(ctx, svc.Coordination, local, "mpcm provider task ones task create", core.IterationLockTTL, func() error {
		phase, err := phases.GetArchivePhase(ctx, local)
		if err != nil {
			return core.NotApplied(err)
		}
		if phase != "" {
			return core.NotApplied(fmt.Errorf("iteration %q is frozen for archival (%s)", local, phase))
		}
		return fn()
	})
}
