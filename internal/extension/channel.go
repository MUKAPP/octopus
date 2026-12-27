package extension

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
)

// SaveChannelBindings 将渠道落库、新绑定校验及候选快照准备放在同一事务。
// save 不得提交事务或写入宿主缓存；成功返回后才可更新渠道缓存。
func (m *Manager) SaveChannelBindings(ctx context.Context, inputs []model.ChannelExtensionBindingInput, save func(*gorm.DB) (int, error)) error {
	if len(inputs) > 64 {
		return fmt.Errorf("at most 64 channel extension bindings are allowed")
	}
	return m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		channelID, err := save(tx)
		if err != nil {
			return err
		}
		if channelID <= 0 {
			return fmt.Errorf("invalid channel id")
		}
		for _, input := range inputs {
			if input.ExpectedRevision == nil || *input.ExpectedRevision <= 0 {
				return ErrRevisionConflict
			}
			now := time.Now().Unix()
			binding := model.ExtensionBinding{
				ExtensionID: input.ExtensionID, ScopeType: "channel", ScopeID: strconv.Itoa(channelID),
				Enabled: input.Enabled, Required: input.Required, Mode: input.Mode, OnMismatch: input.OnMismatch,
				ConfigOverrideJSON: input.ConfigOverrideJSON, QuotaJSON: input.QuotaJSON,
				Revision: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := validateBindingRecord(&binding); err != nil {
				return err
			}
			if err := validateBindingConfig(tx, &binding, input.ExpectedRevision); err != nil {
				return err
			}
			if err := tx.Create(&binding).Error; err != nil {
				return err
			}
		}
		// 每个受影响扩展都按已有发布契约严格准备，任一失败共同回滚。
		checked := make(map[string]bool)
		for _, input := range inputs {
			if checked[input.ExtensionID] {
				continue
			}
			checked[input.ExtensionID] = true
			if _, err := m.buildSnapshot(ctx, tx, input.ExtensionID); err != nil {
				return err
			}
		}
		return nil
	})
}
