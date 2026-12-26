package task

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/bestruirui/octopus/internal/utils/log"
)

// Scheduler 抽象支持热更新与回收的动态任务调度器。
type Scheduler interface {
	Upsert(name string, interval time.Duration, runOnStart bool, fn func())
	Remove(name string)
}

type defaultScheduler struct{}

func (defaultScheduler) Upsert(name string, interval time.Duration, runOnStart bool, fn func()) {
	UpsertDynamic(name, interval, runOnStart, fn)
}

func (defaultScheduler) Remove(name string) {
	Remove(name)
}

// DefaultScheduler 返回绑定全局任务注册表的动态调度器实现。
func DefaultScheduler() Scheduler {
	return defaultScheduler{}
}

type taskEntry struct {
	name         string
	interval     time.Duration
	fn           func()
	runOnStart   bool
	nonReentrant bool
	running      atomic.Bool
	ticker       *time.Ticker
	stopCh       chan struct{}
	stopOnce     sync.Once
	updateCh     chan time.Duration
}

func (e *taskEntry) stop() {
	e.stopOnce.Do(func() {
		close(e.stopCh)
	})
}

var (
	tasks   = make(map[string]*taskEntry)
	tasksMu sync.RWMutex
	started bool
)

// Register 注册一个定时任务
// runOnStart: 是否在启动时立即执行一次
func Register(name string, interval time.Duration, runOnStart bool, fn func()) {
	if interval <= 0 {
		log.Debugf("task %s not registered: interval is 0", name)
		return
	}

	tasksMu.Lock()
	defer tasksMu.Unlock()

	if _, exists := tasks[name]; exists {
		log.Warnf("task %s already registered, skipping", name)
		return
	}

	tasks[name] = &taskEntry{
		name:       name,
		interval:   interval,
		fn:         fn,
		runOnStart: runOnStart,
		stopCh:     make(chan struct{}),
		updateCh:   make(chan time.Duration),
	}
	log.Debugf("task %s registered with interval %v, runOnStart: %v", name, interval, runOnStart)
}

// UpsertDynamic 注册或替换一个动态任务；默认防重入，且在调度器启动后可立即开始运行。
func UpsertDynamic(name string, interval time.Duration, runOnStart bool, fn func()) {
	if interval <= 0 {
		Remove(name)
		return
	}

	tasksMu.Lock()
	old, existed := tasks[name]
	entry := &taskEntry{
		name:         name,
		interval:     interval,
		fn:           fn,
		runOnStart:   runOnStart,
		nonReentrant: true,
		stopCh:       make(chan struct{}),
		updateCh:     make(chan time.Duration, 1),
	}
	tasks[name] = entry
	shouldStart := started
	tasksMu.Unlock()

	if existed && old != nil {
		old.stop()
	}
	if shouldStart {
		go runTask(entry)
	}
}

// Remove 停止并移除指定名称的任务。
func Remove(name string) {
	tasksMu.Lock()
	entry, exists := tasks[name]
	if exists {
		delete(tasks, name)
	}
	tasksMu.Unlock()

	if exists && entry != nil {
		entry.stop()
		log.Infof("task %s removed", name)
	}
}

// HasTask 返回当前是否已注册指定名称的任务。
func HasTask(name string) bool {
	tasksMu.RLock()
	_, exists := tasks[name]
	tasksMu.RUnlock()
	return exists
}

// Update 更新任务的执行间隔
// 当 interval 为 0 时，删除任务
func Update(name string, interval time.Duration) {
	tasksMu.Lock()
	entry, exists := tasks[name]
	if !exists {
		tasksMu.Unlock()
		log.Warnf("task %s not found", name)
		return
	}

	if interval <= 0 {
		delete(tasks, name)
		tasksMu.Unlock()
		entry.stop()
		log.Infof("task %s removed: interval is 0", name)
		return
	}
	tasksMu.Unlock()

	select {
	case entry.updateCh <- interval:
		log.Infof("task %s interval updated to %v", name, interval)
	default:
		log.Warnf("task %s update channel full, skipping", name)
	}
}

// StartBackground 标记调度器已启动并拉起所有当前已注册任务（非阻塞）。
func StartBackground() {
	tasksMu.Lock()
	if started {
		tasksMu.Unlock()
		return
	}
	started = true
	entries := make([]*taskEntry, 0, len(tasks))
	for _, entry := range tasks {
		entries = append(entries, entry)
	}
	tasksMu.Unlock()

	for _, entry := range entries {
		go runTask(entry)
	}
}

// RUN 启动所有注册的任务
func RUN() {
	StartBackground()

	// 阻塞主协程
	select {}
}

func invokeTask(entry *taskEntry) {
	if entry.nonReentrant {
		if !entry.running.CompareAndSwap(false, true) {
			return
		}
		defer entry.running.Store(false)
	}
	entry.fn()
}

func runTask(entry *taskEntry) {
	// 根据配置决定是否在启动时立即执行
	if entry.runOnStart {
		go invokeTask(entry)
	}

	entry.ticker = time.NewTicker(entry.interval)
	defer entry.ticker.Stop()

	for {
		select {
		case <-entry.ticker.C:
			go invokeTask(entry)
		case newInterval := <-entry.updateCh:
			entry.ticker.Stop()
			entry.interval = newInterval
			entry.ticker = time.NewTicker(newInterval)
		case <-entry.stopCh:
			return
		}
	}
}
