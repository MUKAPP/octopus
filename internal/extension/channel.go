package extension

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SaveChannelBindings 将渠道落库、新/改/删绑定校验及候选快照准备放在同一事务。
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
		scopeID := strconv.Itoa(channelID)
		affectedExtensions := make([]string, 0, len(inputs))
		now := time.Now().Unix()

		for _, input := range inputs {
			action := strings.ToLower(strings.TrimSpace(input.Action))
			if action == "" {
				if input.ID > 0 {
					action = "update"
				} else {
					action = "create"
				}
			}

			switch action {
			case "delete":
				if input.ID <= 0 || input.BindingRevision <= 0 {
					return ErrRevisionConflict
				}
				if err := checkedWrite(tx.Where("id = ? AND scope_type = ? AND scope_id = ? AND revision = ?",
					input.ID, "channel", scopeID, input.BindingRevision).Delete(&model.ExtensionBinding{})); err != nil {
					return err
				}
			case "update":
				if input.ID <= 0 || input.BindingRevision <= 0 {
					return ErrRevisionConflict
				}
				var existing model.ExtensionBinding
				if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
					Where("id = ? AND scope_type = ? AND scope_id = ?", input.ID, "channel", scopeID).
					Take(&existing).Error; err != nil {
					if err == gorm.ErrRecordNotFound {
						return ErrRevisionConflict
					}
					return err
				}
				if existing.Revision != input.BindingRevision {
					return ErrRevisionConflict
				}
				if strings.TrimSpace(input.ExtensionID) != "" {
					existing.ExtensionID = input.ExtensionID
				}
				existing.Enabled = input.Enabled
				existing.Required = input.Required
				existing.Mode = input.Mode
				existing.OnMismatch = input.OnMismatch
				existing.ConfigOverrideJSON = input.ConfigOverrideJSON
				existing.QuotaJSON = input.QuotaJSON
				existing.Revision = input.BindingRevision + 1
				existing.UpdatedAt = now
				if err := validateBindingRecord(&existing); err != nil {
					return err
				}
				if err := validateBindingConfig(tx, &existing, nil); err != nil {
					return err
				}
				match, err := parseBindingMatch(existing)
				if err != nil {
					return err
				}
				if err := populateBindingGenerations(tx, &existing, match); err != nil {
					return err
				}
				if err := checkedWrite(tx.Model(&model.ExtensionBinding{}).
					Where("id = ? AND revision = ?", input.ID, input.BindingRevision).
					Select("*").Omit("id").Updates(&existing)); err != nil {
					return err
				}
				if existing.Enabled {
					affectedExtensions = append(affectedExtensions, existing.ExtensionID)
				}
			case "create":
				if input.ExpectedRevision == nil || *input.ExpectedRevision <= 0 {
					return ErrRevisionConflict
				}
				binding := model.ExtensionBinding{
					ExtensionID: input.ExtensionID, ScopeType: "channel", ScopeID: scopeID,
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
				match, err := parseBindingMatch(binding)
				if err != nil {
					return err
				}
				if err := populateBindingGenerations(tx, &binding, match); err != nil {
					return err
				}
				if err := tx.Create(&binding).Error; err != nil {
					return err
				}
				affectedExtensions = append(affectedExtensions, binding.ExtensionID)
			default:
				return fmt.Errorf("unsupported channel binding action %q", input.Action)
			}
		}

		// 每个受影响扩展都按已有发布契约严格准备，任一失败共同回滚。
		checked := make(map[string]bool)
		for _, extID := range affectedExtensions {
			if extID == "" || checked[extID] {
				continue
			}
			checked[extID] = true
			if _, err := m.buildSnapshot(ctx, tx, extID); err != nil {
				return err
			}
		}
		return nil
	})
}
