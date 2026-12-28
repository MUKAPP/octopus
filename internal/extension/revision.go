package extension

import (
	"context"
	"fmt"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func lockRuntimeRevision(db *gorm.DB) (*model.ExtensionRuntimeRevision, error) {
	var row model.ExtensionRuntimeRevision
	if err := db.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", 1).Take(&row).Error; err != nil {
		return nil, fmt.Errorf("load extension runtime revision: %w", err)
	}
	return &row, nil
}

func advanceRuntimeRevision(tx *gorm.DB) error {
	return checkedWrite(tx.Model(&model.ExtensionRuntimeRevision{}).Where("id = ?", 1).
		Update("revision", gorm.Expr("revision + 1")))
}

// WriteResourceChange 将资源代次变更与共享修订一起提交，提交后发布重新校验绑定的快照。
func (m *Manager) WriteResourceChange(ctx context.Context, apply func(*gorm.DB) error) error {
	return m.writeAndPublish(ctx, "", apply)
}

// SyncRevision 跟进共享发布修订；缺包实例发布不可用状态，保留必要绑定的阻断。
// 包分发由部署方负责，同修订下会重试缺包，补齐后无需再次发布。
func (m *Manager) SyncRevision(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return nil
	}
	var next *Snapshot
	err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		revision, err := lockRuntimeRevision(tx)
		if err != nil {
			return err
		}
		current := m.Snapshot()
		if current != nil && current.Revision == revision.Revision {
			retry := false
			for _, ae := range current.Extensions {
				if ae.UnavailableReason == "package_unavailable" {
					retry = true
					break
				}
			}
			if !retry {
				return nil
			}
		}
		next, err = m.buildSnapshot(ctx, tx, "")
		return err
	})
	if err != nil {
		m.pruneCompileCacheLocked(m.Snapshot())
		return err
	}
	if next != nil {
		m.publishSnapshotLocked(next)
	}
	return nil
}
