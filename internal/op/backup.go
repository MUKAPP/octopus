package op

import (
	"context"
	"fmt"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const dbDumpVersion = 1

// 显式指针保留合法的零倍率，避免 Channel 的 GORM default:1 在导入时替换零值。
type channelImportRow struct {
	*model.Channel
	RateMultiplier *float64 `gorm:"column:rate_multiplier"`
}

func DBExportAll(ctx context.Context, includeLogs, includeStats bool) (*model.DBDump, error) {
	conn := db.GetDB().WithContext(ctx)

	d := &model.DBDump{
		Version:      dbDumpVersion,
		ExportedAt:   time.Now().UTC(),
		IncludeLogs:  includeLogs,
		IncludeStats: includeStats,
	}

	if err := conn.Find(&d.Channels).Error; err != nil {
		return nil, fmt.Errorf("export channels: %w", err)
	}
	if err := conn.Find(&d.ChannelKeys).Error; err != nil {
		return nil, fmt.Errorf("export channel_keys: %w", err)
	}
	if err := conn.Find(&d.Groups).Error; err != nil {
		return nil, fmt.Errorf("export groups: %w", err)
	}
	if err := conn.Find(&d.GroupItems).Error; err != nil {
		return nil, fmt.Errorf("export group_items: %w", err)
	}
	if err := conn.Find(&d.LLMInfos).Error; err != nil {
		return nil, fmt.Errorf("export llm_infos: %w", err)
	}
	if err := conn.Find(&d.APIKeys).Error; err != nil {
		return nil, fmt.Errorf("export api_keys: %w", err)
	}
	if err := conn.Find(&d.Settings).Error; err != nil {
		return nil, fmt.Errorf("export settings: %w", err)
	}

	if includeStats {
		// 等待在途请求的元数据写完，再落库并导出同一边界的统计。
		statsUsageStoreLock.Lock()
		defer statsUsageStoreLock.Unlock()
		statsUsageBackupLock.Lock()
		defer statsUsageBackupLock.Unlock()
		if err := persistStatsUsageLocked(ctx); err != nil {
			return nil, fmt.Errorf("flush stats_usage: %w", err)
		}
		if err := conn.Find(&d.RequestMetadata).Error; err != nil {
			return nil, fmt.Errorf("export request_metadata: %w", err)
		}
		if err := conn.Find(&d.StatsUsage).Error; err != nil {
			return nil, fmt.Errorf("export stats_usage: %w", err)
		}
		if err := conn.Find(&d.StatsTotal).Error; err != nil {
			return nil, fmt.Errorf("export stats_total: %w", err)
		}
		if err := conn.Find(&d.StatsDaily).Error; err != nil {
			return nil, fmt.Errorf("export stats_daily: %w", err)
		}
		if err := conn.Find(&d.StatsHourly).Error; err != nil {
			return nil, fmt.Errorf("export stats_hourly: %w", err)
		}
		if err := conn.Find(&d.StatsModel).Error; err != nil {
			return nil, fmt.Errorf("export stats_model: %w", err)
		}
		if err := conn.Find(&d.StatsChannel).Error; err != nil {
			return nil, fmt.Errorf("export stats_channel: %w", err)
		}
		if err := conn.Find(&d.StatsAPIKey).Error; err != nil {
			return nil, fmt.Errorf("export stats_api_key: %w", err)
		}
	}

	if includeLogs {
		if err := conn.Find(&d.RelayLogs).Error; err != nil {
			return nil, fmt.Errorf("export relay_logs: %w", err)
		}
	}

	return d, nil
}

func DBImportIncremental(ctx context.Context, dump *model.DBDump) (*model.DBImportResult, error) {
	if dump == nil {
		return nil, fmt.Errorf("empty dump")
	}

	if dump.Version != 0 && dump.Version != dbDumpVersion {
		return nil, fmt.Errorf("unsupported dump version: %d", dump.Version)
	}
	for i := range dump.APIKeys {
		key := &dump.APIKeys[i]
		if err := key.Validate(); err != nil {
			return nil, fmt.Errorf("validate api_key %d: %w", key.ID, err)
		}
	}

	for _, info := range dump.LLMInfos {
		if err := info.LLMPrice.Validate(); err != nil {
			return nil, fmt.Errorf("validate model %q: %w", info.Name, err)
		}
	}

	res := &model.DBImportResult{RowsAffected: map[string]int64{}}

	// 导入前先持写锁并锁内 flush，避免把本实例未落库的增量重复叠加进导入结果。
	statsUsageStoreLock.Lock()
	defer statsUsageStoreLock.Unlock()
	statsUsageBackupLock.Lock()
	defer statsUsageBackupLock.Unlock()
	if err := persistStatsUsageLocked(ctx); err != nil {
		return nil, fmt.Errorf("flush stats_usage before import: %w", err)
	}
	// 逐行重算并校验 key_hash，防止损坏或手工篡改的备份污染目标库。
	for i := range dump.StatsUsage {
		row := &dump.StatsUsage[i]
		hash, err := row.Key().Hash()
		if err != nil {
			return nil, fmt.Errorf("validate stats_usage row %d: %w", i, err)
		}
		if hash != row.KeyHash {
			return nil, fmt.Errorf("validate stats_usage row %d: key_hash mismatch", i)
		}
	}
	if dump.IncludeStats {
		for i, row := range dump.RequestMetadata {
			if row.ID == "" || len(row.ID) > 32 {
				return nil, fmt.Errorf("validate request_metadata row %d: invalid permanent id", i)
			}
		}
	}
	// 导入前逐项校验 setting，任何无效值在事务写入前整体拒绝，避免导入绕过 handler 校验。
	for i := range dump.Settings {
		if err := dump.Settings[i].Validate(); err != nil {
			return nil, fmt.Errorf("validate setting %q: %w", dump.Settings[i].Key, err)
		}
	}

	hasResources := len(dump.Channels) > 0 || len(dump.Groups) > 0 || len(dump.APIKeys) > 0
	err := resourceTransaction(ctx, hasResources, func(tx *gorm.DB) error {
		// base tables
		channels := make([]channelImportRow, len(dump.Channels))
		channelsCopy := make([]model.Channel, len(dump.Channels))
		for i := range dump.Channels {
			channelsCopy[i] = dump.Channels[i]
			if channelsCopy[i].Generation <= 0 {
				channelsCopy[i].Generation = snowflake.GenerateID()
			}
			channels[i] = channelImportRow{
				Channel:        &channelsCopy[i],
				RateMultiplier: &channelsCopy[i].RateMultiplier,
			}
		}
		if n, err := createDoNothing(tx.Table("channels"), channels); err != nil {
			return fmt.Errorf("import channels: %w", err)
		} else {
			res.RowsAffected["channels"] = n
		}
		if n, err := createDoNothing(tx, dump.ChannelKeys); err != nil {
			return fmt.Errorf("import channel_keys: %w", err)
		} else {
			res.RowsAffected["channel_keys"] = n
		}
		groupsCopy := make([]model.Group, len(dump.Groups))
		for i := range dump.Groups {
			groupsCopy[i] = dump.Groups[i]
			if groupsCopy[i].Generation <= 0 {
				groupsCopy[i].Generation = snowflake.GenerateID()
			}
		}
		if n, err := createDoNothing(tx, groupsCopy); err != nil {
			return fmt.Errorf("import groups: %w", err)
		} else {
			res.RowsAffected["groups"] = n
		}
		if n, err := createDoNothing(tx, dump.GroupItems); err != nil {
			return fmt.Errorf("import group_items: %w", err)
		} else {
			res.RowsAffected["group_items"] = n
		}
		if n, err := createUpsertAll(tx, dump.LLMInfos, []clause.Column{{Name: "name"}}); err != nil {
			return fmt.Errorf("import llm_infos: %w", err)
		} else {
			res.RowsAffected["llm_infos"] = n
		}
		apiKeysCopy := make([]model.APIKey, len(dump.APIKeys))
		for i := range dump.APIKeys {
			apiKeysCopy[i] = dump.APIKeys[i]
			if apiKeysCopy[i].Generation <= 0 {
				apiKeysCopy[i].Generation = snowflake.GenerateID()
			}
		}
		if n, err := createDoNothing(tx, apiKeysCopy); err != nil {
			return fmt.Errorf("import api_keys: %w", err)
		} else {
			res.RowsAffected["api_keys"] = n
		}
		if n, err := createUpsertSettings(tx, dump.Settings); err != nil {
			return fmt.Errorf("import settings: %w", err)
		} else {
			res.RowsAffected["settings"] = n
		}

		if dump.IncludeStats {
			if n, err := createUpsertAll(tx, dump.StatsTotal, []clause.Column{{Name: "id"}}); err != nil {
				return fmt.Errorf("import stats_total: %w", err)
			} else {
				res.RowsAffected["stats_total"] = n
			}
			if n, err := createUpsertAll(tx, dump.StatsDaily, []clause.Column{{Name: "date"}}); err != nil {
				return fmt.Errorf("import stats_daily: %w", err)
			} else {
				res.RowsAffected["stats_daily"] = n
			}
			if n, err := createUpsertAll(tx, dump.StatsHourly, []clause.Column{{Name: "hour"}}); err != nil {
				return fmt.Errorf("import stats_hourly: %w", err)
			} else {
				res.RowsAffected["stats_hourly"] = n
			}
			if n, err := createUpsertAll(tx, dump.StatsModel, []clause.Column{{Name: "id"}}); err != nil {
				return fmt.Errorf("import stats_model: %w", err)
			} else {
				res.RowsAffected["stats_model"] = n
			}
			if n, err := createUpsertAll(tx, dump.StatsChannel, []clause.Column{{Name: "channel_id"}}); err != nil {
				return fmt.Errorf("import stats_channel: %w", err)
			} else {
				res.RowsAffected["stats_channel"] = n
			}
			if n, err := createUpsertAll(tx, dump.StatsAPIKey, []clause.Column{{Name: "api_key_id"}}); err != nil {
				return fmt.Errorf("import stats_api_key: %w", err)
			} else {
				res.RowsAffected["stats_api_key"] = n
			}
			usageRows, metadataRows, err := importRequestMetadataAndUsage(ctx, tx, dump)
			if err != nil {
				return err
			}
			res.RowsAffected["stats_usage"] = usageRows
			res.RowsAffected["request_metadata"] = metadataRows
		}

		if dump.IncludeLogs {
			if n, err := createDoNothing(tx, dump.RelayLogs); err != nil {
				return fmt.Errorf("import relay_logs: %w", err)
			} else {
				res.RowsAffected["relay_logs"] = n
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	if dump.IncludeStats {
		statsUsageDeltaCacheLock.Lock()
		statsUsageTotalCache.source = nil
		statsUsageDeltaCacheLock.Unlock()
	}
	return res, nil
}

const batchSize = 2000

func createDoNothing[T any](tx *gorm.DB, rows []T) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, batchSize)
	return result.RowsAffected, result.Error
}

func createUpsertAll[T any](tx *gorm.DB, rows []T, columns []clause.Column) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	result := tx.Clauses(clause.OnConflict{
		Columns:   columns,
		UpdateAll: true,
	}).CreateInBatches(&rows, batchSize)
	return result.RowsAffected, result.Error
}

func createUpsertSettings(tx *gorm.DB, rows []model.Setting) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	result := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&rows)
	return result.RowsAffected, result.Error
}
