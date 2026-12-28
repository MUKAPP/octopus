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
		m.syncDynamicTasksLocked(snap)
	}
}

func (m *Manager) syncDynamicTasksLocked(snap *Snapshot, metadataOnly ...bool) {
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
					ae.Record.TaskStartSuppressedRevision <= m.startupRevision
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
	if taskCtx.Err() != nil {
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
	// 仅覆盖本次调用的预算，由 ExecuteHook 在调度完成后统一计时。
	compiled := *ae.Compiled
	compiled.Timeout = time.Duration(timeoutMS) * time.Millisecond
	dec, dur, err := ExecuteHook(taskCtx, &compiled, HookOnTaskTick, projected, ae.GrantedPermissions, m.buildCallbacks(ae, in))
	if err != nil {
		m.recordAudit(taskCtx, 0, providerAuditBinding(ae), nil, HookOnTaskTick, ActionPass, "hook_error", sanitizeReasonCode(err.Error()), "", map[string]any{"task": taskName}, dur, "")
		if m.metrics != nil {
			m.metrics.RecordHookExecution(extID, HookOnTaskTick, dur, ActionPass, "hook_error", err, nil)
		}
		return
	}
	m.recordAudit(taskCtx, 0, providerAuditBinding(ae), nil, HookOnTaskTick, ActionPass, decReason(dec), "", "", decAudit(dec), dur, "")
	if m.metrics != nil {
		m.metrics.RecordHookExecution(extID, HookOnTaskTick, dur, ActionPass, decReason(dec), nil, decMetrics(dec))
	}
}
