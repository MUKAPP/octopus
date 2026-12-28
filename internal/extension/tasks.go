package extension

import (
	"context"
	"fmt"
	"time"

	"github.com/bestruirui/octopus/internal/utils/log"
)

// TaskScheduler 抽象宿主后台周期任务调度句柄（由 cmd/start.go 注入 internal/task 实现，避免循环依赖）。
type TaskScheduler interface {
	Upsert(name string, interval time.Duration, runOnStart bool, fn func())
	Remove(name string)
}

func dynamicTaskKey(extID, taskName string) string {
	return "ext:" + extID + ":" + taskName
}

func taskFingerprint(ae *ActiveExtension, t ManifestTask) string {
	return fmt.Sprintf("%s|%s|%d|%t|%d|%s|%s|%s", ae.Record.Version, ae.Record.ContentDigest,
		t.IntervalSeconds, t.RunOnStart, t.TimeoutMS, t.EffectiveExecutionMode(), ae.Record.ConfigJSON, ae.Record.GrantedPermissionsJSON)
}

type scheduledTask struct {
	fingerprint string
	generation  uint64
}

// SetTaskScheduler 注入或替换动态任务调度器并立即按当前快照同步一次。
func (m *Manager) SetTaskScheduler(s TaskScheduler) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return
	}
	m.clearDynamicTasksLocked()
	m.scheduler = s
	if m.scheduledTasks == nil {
		m.scheduledTasks = make(map[string]scheduledTask)
	}
	snap := m.snapshot.Load()
	if snap != nil {
		m.syncDynamicTasksLocked(snap, snap.Revision)
	}
}

func (m *Manager) syncDynamicTasksLocked(snap *Snapshot, previousRevision int64, metadataOnly ...bool) {
	if m.scheduler == nil {
		return
	}
	if m.scheduledTasks == nil {
		m.scheduledTasks = make(map[string]scheduledTask)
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
				fp := taskFingerprint(ae, t)
				desired[key] = fp
				if previous, exists := m.scheduledTasks[key]; exists && previous.fingerprint == fp {
					continue
				}
				extID := ae.Record.ID
				taskName := t.Name
				if cancel := m.runningTasks[key]; cancel != nil {
					cancel()
				}
				runOnStart := t.RunOnStart && !(len(metadataOnly) > 0 && metadataOnly[0]) &&
					ae.Record.TaskStartSuppressedRevision <= previousRevision
				m.taskGeneration++
				generation := m.taskGeneration
				m.scheduledTasks[key] = scheduledTask{fingerprint: fp, generation: generation}
				m.scheduler.Upsert(key, time.Duration(t.IntervalSeconds)*time.Second, runOnStart, func() {
					m.runTaskTick(context.Background(), extID, taskName, fp, generation)
				})
			}
		}
	}
	for key := range m.scheduledTasks {
		if _, keep := desired[key]; !keep {
			if cancel := m.runningTasks[key]; cancel != nil {
				cancel()
			}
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
		if cancel := m.runningTasks[key]; cancel != nil {
			cancel()
		}
		m.scheduler.Remove(key)
		delete(m.scheduledTasks, key)
	}
}

// RunTaskTick 触发指定扩展的单个周期任务 Hook（停用或权限撤销后立即失效）。
func (m *Manager) RunTaskTick(ctx context.Context, extID, taskName string) {
	m.runTaskTick(ctx, extID, taskName, "", 0)
}

func (m *Manager) runTaskTick(ctx context.Context, extID, taskName, fingerprint string, generation uint64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	snap := m.Snapshot()
	key := dynamicTaskKey(extID, taskName)
	if m.stopped || m.runningTasks[key] != nil || snap == nil || snap.DisableExtensions ||
		(generation != 0 && m.scheduledTasks[key].generation != generation) {
		m.mu.Unlock()
		return
	}
	ae := snap.Extensions[extID]
	if ae == nil || !ae.Available || ae.Manifest == nil || ae.Compiled == nil {
		m.mu.Unlock()
		return
	}
	if !ae.GrantedPermissions.Has(PermTaskSchedule) || !ae.Compiled.DeclaredHooks[HookOnTaskTick] {
		m.mu.Unlock()
		return
	}
	var taskDef *ManifestTask
	for i := range ae.Manifest.Tasks {
		if ae.Manifest.Tasks[i].Name == taskName {
			taskDef = &ae.Manifest.Tasks[i]
			break
		}
	}
	if taskDef == nil || (fingerprint != "" && fingerprint != taskFingerprint(ae, *taskDef)) {
		m.mu.Unlock()
		return
	}
	timeoutMS := taskDef.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = ae.Manifest.EffectiveTimeoutMS()
	}
	taskCtx, cancel := context.WithCancel(ctx)
	m.runningTasks[key] = cancel
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.runningTasks, key)
		m.mu.Unlock()
	}()

	admissionCtx, admissionCancel := context.WithTimeout(taskCtx, time.Duration(timeoutMS)*time.Millisecond)
	token, admitted, err := m.claimTask(admissionCtx, snap.Revision, ae.Record.Revision, extID, *taskDef, timeoutMS)
	admissionCancel()
	if err != nil {
		log.Warnf("extension task %s admission failed: %v", key, err)
		return
	}
	if !admitted {
		return
	}
	if token != "" {
		defer m.releaseTask(extID, taskName, token)
	}
	// 调度等待不消耗 Hook 的声明预算，但与执行一起受热更新和关闭取消。
	runCtx, runCancel := context.WithTimeout(taskCtx, time.Duration(timeoutMS)*time.Millisecond)
	defer runCancel()
	if runCtx.Err() != nil {
		return
	}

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
		m.recordAudit(runCtx, 0, providerAuditBinding(ae), nil, HookOnTaskTick, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", map[string]any{"task": taskName}, dur, "")
		return
	}
	m.recordAudit(runCtx, 0, providerAuditBinding(ae), nil, HookOnTaskTick, ActionPass, decReason(dec), "", "", decAudit(dec), dur, "")
}
