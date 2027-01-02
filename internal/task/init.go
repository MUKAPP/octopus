package task

import (
	"context"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/price"
	"github.com/bestruirui/octopus/internal/relay/balancer"
	"github.com/bestruirui/octopus/internal/utils/log"
)

const (
	TaskPriceUpdate           = "price_update"
	TaskStatsSave             = "stats_save"
	TaskRelayLogCleanup       = "relay_log_cleanup"
	TaskExtensionAuditCleanup = "extension_audit_cleanup"
	TaskRelayLogMemory        = "relay_log_memory"
	TaskStickySessionCleanup  = "sticky_session_cleanup"
	TaskSQLiteReclaim         = "sqlite_reclaim"
	TaskSyncLLM               = "sync_llm"
	TaskCleanLLM              = "clean_llm"
	TaskBaseUrlDelay          = "base_url_delay"
)

func Init() {
	// 新日志只保存在内存；启动时和每天定期清理升级前遗留的数据库日志。
	Register(TaskRelayLogCleanup, 24*time.Hour, true, op.RelayLogCleanupTask)
	Register(TaskExtensionAuditCleanup, 24*time.Hour, true, op.ExtensionAuditCleanupTask)
	Register(TaskRelayLogMemory, 5*time.Second, true, op.RelayLogMemoryTrimTask)
	Register(TaskStickySessionCleanup, time.Minute, false, balancer.CleanupStickySessions)
	Register(TaskSQLiteReclaim, 10*time.Minute, true, db.SQLiteReclaimTask)
	priceUpdateIntervalHours, err := op.SettingGetInt(model.SettingKeyModelInfoUpdateInterval)
	if err != nil {
		log.Errorf("failed to get model info update interval: %v", err)
		return
	}
	priceUpdateInterval := time.Duration(priceUpdateIntervalHours) * time.Hour
	// 注册价格更新任务
	Register(string(model.SettingKeyModelInfoUpdateInterval), priceUpdateInterval, true, func() {
		if err := price.UpdateLLMPrice(context.Background()); err != nil {
			log.Warnf("failed to update price info: %v", err)
		}
	})

	// 注册基础URL延迟任务
	Register(TaskBaseUrlDelay, 1*time.Hour, true, ChannelBaseUrlDelayTask)

	// 注册LLM同步任务
	syncLLMIntervalHours, err := op.SettingGetInt(model.SettingKeySyncLLMInterval)
	if err != nil {
		log.Warnf("failed to get sync LLM interval: %v", err)
		return
	}
	syncLLMInterval := time.Duration(syncLLMIntervalHours) * time.Hour
	Register(string(model.SettingKeySyncLLMInterval), syncLLMInterval, true, SyncModelsTask)

	// 注册统计保存任务
	statsSaveIntervalMinutes, err := op.SettingGetInt(model.SettingKeyStatsSaveInterval)
	if err != nil {
		log.Warnf("failed to get stats save interval: %v", err)
		return
	}
	statsSaveInterval := time.Duration(statsSaveIntervalMinutes) * time.Minute
	Register(TaskStatsSave, statsSaveInterval, false, op.StatsSaveDBTask)
}
