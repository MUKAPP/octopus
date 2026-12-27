package extension

import (
	"context"
	"fmt"
	"time"
)

// TaskScheduler 抽象宿主后台周期任务调度句柄（由 cmd/start.go 注入 internal/task 实现，避免循环依赖）。
type TaskScheduler interface {
	Upsert(name string, interval time.Duration, runOnStart bool, fn func())
	Remove(name string)
}

func dynamicTaskKey(extID, taskName string) string {
	return "ext:" + extID + ":" + taskName
}

// SetTaskScheduler 注入或替换动态任务调度器并立即按当前快照同步一次。
func (m *Manager) SetTaskScheduler(s TaskScheduler) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheduler = s
	if m.scheduledTasks == nil {
		m.scheduledTasks = make(map[string]string)
	}
	m.syncDynamicTasksLocked(m.snapshot.Load())
}

func (m *Manager) syncDynamicTasksLocked(snap *Snapshot, metadataOnly ...bool) {
	if m.scheduler == nil {
		return
	}
	if m.scheduledTasks == nil {
		m.scheduledTasks = make(map[string]string)
	}
	desired := make(map[string]string)
	if snap != nil && !snap.DisableExtensions {
		for _, ae := range snap.Extensions {
			if ae == nil || !ae.Available || ae.Manifest == nil || ae.Compiled == nil {
				continue
			}
			if !ae.GrantedPermissions.Has(PermTaskSchedule) || !ae.Compiled.DeclaredHooks[HookOnTaskTick] {
				continue
			}
			for _, t := range ae.Manifest.Tasks {
				key := dynamicTaskKey(ae.Record.ID, t.Name)
				fp := fmt.Sprintf("%s|%s|%d|%t|%d|%s", ae.Record.Version, ae.Record.ContentDigest, t.IntervalSeconds, t.RunOnStart, t.TimeoutMS, ae.Record.ConfigJSON)
				desired[key] = fp
				if prevFP, exists := m.scheduledTasks[key]; exists && prevFP == fp {
					continue
				}
				extID := ae.Record.ID
				taskName := t.Name
				runOnStart := t.RunOnStart && !(len(metadataOnly) > 0 && metadataOnly[0])
				m.scheduler.Upsert(key, time.Duration(t.IntervalSeconds)*time.Second, runOnStart, func() {
					m.RunTaskTick(context.Background(), extID, taskName)
				})
				m.scheduledTasks[key] = fp
			}
		}
	}
	for key := range m.scheduledTasks {
		if _, keep := desired[key]; !keep {
			m.scheduler.Remove(key)
			delete(m.scheduledTasks, key)
		}
	}
}

func (m *Manager) clearDynamicTasksLocked() {
	if m.scheduler == nil {
		return
	}
	for key := range m.scheduledTasks {
		m.scheduler.Remove(key)
		delete(m.scheduledTasks, key)
	}
}

// RunTaskTick 触发指定扩展的单个周期任务 Hook（停用或权限撤销后立即失效）。
func (m *Manager) RunTaskTick(ctx context.Context, extID, taskName string) {
	if m == nil {
		return
	}
	snap := m.Snapshot()
	if snap == nil || snap.DisableExtensions {
		return
	}
	ae := snap.Extensions[extID]
	if ae == nil || !ae.Available || ae.Manifest == nil || ae.Compiled == nil {
		return
	}
	if !ae.GrantedPermissions.Has(PermTaskSchedule) || !ae.Compiled.DeclaredHooks[HookOnTaskTick] {
		return
	}
	var taskDef *ManifestTask
	for i := range ae.Manifest.Tasks {
		if ae.Manifest.Tasks[i].Name == taskName {
			taskDef = &ae.Manifest.Tasks[i]
			break
		}
	}
	if taskDef == nil {
		return
	}
	timeoutMS := taskDef.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = ae.Manifest.EffectiveTimeoutMS()
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	cfg := ae.InstanceConfig
	in := &HookContextInput{
		TaskInfo: &TaskTickInfo{
			Name:            taskDef.Name,
			ScheduledAt:     time.Now().UTC().Format(time.RFC3339Nano),
			IntervalSeconds: taskDef.IntervalSeconds,
		},
	}
	projected := ProjectContext(in, ae.GrantedPermissions, cfg)
	dec, dur, err := ExecuteHook(runCtx, ae.Compiled, HookOnTaskTick, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
	if err != nil {
		m.recordAudit(runCtx, 0, providerAuditBinding(ae), nil, HookOnTaskTick, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", map[string]any{"task": taskName}, dur)
		return
	}
	m.recordAudit(runCtx, 0, providerAuditBinding(ae), nil, HookOnTaskTick, ActionPass, decReason(dec), "", "", decAudit(dec), dur)
}
