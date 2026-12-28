package extension

import (
	"context"
	"fmt"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 使用共享数据库时钟，不让实例时钟偏移提前释放租约或重复触发。
func databaseTimeMS(tx *gorm.DB) (int64, error) {
	var query string
	switch tx.Dialector.Name() {
	case "sqlite":
		query = "SELECT CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)"
	case "postgres":
		query = "SELECT CAST(EXTRACT(EPOCH FROM clock_timestamp()) * 1000 AS BIGINT)"
	case "mysql":
		query = "SELECT CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3)) * 1000 AS SIGNED)"
	default:
		return 0, fmt.Errorf("unsupported task lease database %q", tx.Dialector.Name())
	}
	var now int64
	err := tx.Raw(query).Scan(&now).Error
	return now, err
}

func (m *Manager) claimTask(ctx context.Context, revision, extensionRevision int64, extID string, task ManifestTask, timeoutMS int) (string, bool, error) {
	token, admitted, delay, err := m.claimTaskOnce(ctx, revision, extensionRevision, extID, task, timeoutMS)
	if err != nil || admitted || delay <= 0 || delay >= time.Duration(timeoutMS)*time.Millisecond {
		return token, admitted, err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
		return token, false, nil
	}
	// 固定相位 ticker 可能比上次领取早几毫秒。事务外等到既定到期点，避免丢掉整个周期。
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "", false, ctx.Err()
	case <-timer.C:
	}
	token, admitted, _, err = m.claimTaskOnce(ctx, revision, extensionRevision, extID, task, timeoutMS)
	return token, admitted, err
}

func (m *Manager) claimTaskOnce(ctx context.Context, revision, extensionRevision int64, extID string, task ManifestTask, timeoutMS int) (string, bool, time.Duration, error) {
	token := ""
	admitted := false
	var delay time.Duration
	claim := func(tx *gorm.DB) error {
		current, err := lockRuntimeRevision(tx)
		if err != nil {
			return err
		}
		// 同步之前的旧调度不能继续运行旧版本或已撤销的权限。
		if current.Revision != revision {
			return nil
		}
		var count int64
		if err := tx.Model(&model.Extension{}).Where("id = ? AND revision = ? AND enabled = ?", extID, extensionRevision, true).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return nil
		}
		if task.EffectiveExecutionMode() == "per_instance" {
			admitted = true
			return nil
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.ExtensionTaskLease{
			ExtensionID: extID, TaskName: task.Name,
		}).Error; err != nil {
			return err
		}
		now, err := databaseTimeMS(tx)
		if err != nil {
			return err
		}
		var lease model.ExtensionTaskLease
		if err := tx.Where("extension_id = ? AND task_name = ?", extID, task.Name).First(&lease).Error; err != nil {
			return err
		}
		if lease.LeaseExpiresAt > now {
			return nil
		}
		if lease.NextRunAt > now {
			delay = time.Duration(lease.NextRunAt-now) * time.Millisecond
			return nil
		}
		intervalMS := int64(task.IntervalSeconds) * 1000
		nextRunAt := now + intervalMS
		if lease.NextRunAt > 0 {
			// 沿用首次领取建立的周期相位，迟到时跳过已错过的周期，不累计 SQL/调度延迟。
			nextRunAt = lease.NextRunAt + ((now-lease.NextRunAt)/intervalMS+1)*intervalMS
		}
		owner := uuid.NewString()
		result := tx.Model(&model.ExtensionTaskLease{}).
			Where("extension_id = ? AND task_name = ? AND lease_expires_at <= ? AND next_run_at <= ?", extID, task.Name, now, now).
			Updates(map[string]any{
				"owner_token": owner, "lease_expires_at": now + int64(timeoutMS) + 1000,
				"next_run_at": nextRunAt,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			token, admitted = owner, true
		}
		return nil
	}
	// SQLite 的读快照升级为写事务时可能已失效，必须重新读取修订与租约，不能只重试写入。
	err := retrySQLiteBusy(ctx, isSQLiteDB(m.db), func() error {
		token, admitted, delay = "", false, 0
		return m.db.WithContext(ctx).Transaction(claim)
	})
	if err != nil {
		return "", false, 0, err
	}
	return token, admitted, delay, nil
}

func (m *Manager) releaseTask(extID, taskName, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// 所有者 token 防止旧回调释放新持有者；保留下一次时间，完成后其它实例也不能补跑同周期。
	err := retrySQLiteBusy(ctx, isSQLiteDB(m.db), func() error {
		return m.db.WithContext(ctx).Model(&model.ExtensionTaskLease{}).
			Where("extension_id = ? AND task_name = ? AND owner_token = ?", extID, taskName, token).
			Updates(map[string]any{"owner_token": "", "lease_expires_at": 0}).Error
	})
	if err != nil {
		log.Warnf("extension task %s lease release failed: %v", dynamicTaskKey(extID, taskName), err)
	}
}
