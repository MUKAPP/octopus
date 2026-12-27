package extension

import (
	"context"

	"github.com/bestruirui/octopus/internal/model"
)

// annotateBindings 只读管理状态：失效记录不删除、不改变运行时必要保护。
func (m *Manager) annotateBindings(ctx context.Context, rows []model.ExtensionBinding) error {
	if len(rows) == 0 {
		return nil
	}
	// 仅取稳定 ID，不读取渠道或 API Key 的凭据字段。
	var channels, groups, keys []int
	db := m.db.WithContext(ctx)
	if err := db.Model(&model.Channel{}).Pluck("id", &channels).Error; err != nil {
		return err
	}
	if err := db.Model(&model.Group{}).Pluck("id", &groups).Error; err != nil {
		return err
	}
	if err := db.Model(&model.APIKey{}).Pluck("id", &keys).Error; err != nil {
		return err
	}
	ids := func(values []int) map[int]bool {
		out := make(map[int]bool, len(values))
		for _, id := range values {
			out[id] = true
		}
		return out
	}
	channelIDs, groupIDs, keyIDs := ids(channels), ids(groups), ids(keys)
	missing := func(values []int, available map[int]bool) bool {
		for _, id := range values {
			if !available[id] {
				return true
			}
		}
		return false
	}
	snap := m.Snapshot()
	for i := range rows {
		b := &rows[i]
		b.Status, b.StatusReason, b.Valid = "active", "", true
		match, err := parseBindingMatch(*b)
		if err != nil {
			b.StatusReason = "invalid_match"
		}
		copy := *b
		if b.StatusReason == "" {
			if err := validateBindingRecord(&copy); err != nil {
				b.StatusReason = "invalid_config"
			}
		}
		if b.StatusReason == "" && (missing(match.ChannelIDs, channelIDs) || missing(match.GroupIDs, groupIDs) || missing(match.APIKeyIDs, keyIDs)) {
			b.StatusReason = "missing_resource"
		}
		var ae *ActiveExtension
		if snap != nil {
			ae = snap.Extensions[b.ExtensionID]
		}
		if b.StatusReason == "" {
			switch {
			case !b.Required && b.QuotaJSON != "" && b.ConfigOverrideJSON == "":
				// 纯宿主配额与插件启用、包可用状态无关。
			case ae == nil:
				b.StatusReason = "missing_extension"
			case !ae.Available:
				b.StatusReason = "extension_unavailable"
			default:
				if _, err := ae.Manifest.bindingConfig(ae.InstanceConfig, b.ConfigOverrideJSON); err != nil {
					b.StatusReason = "invalid_config"
				}
			}
		}
		if b.StatusReason != "" {
			b.Status, b.Valid = "invalid", false
		} else if !b.Enabled {
			b.Status = "disabled"
		}
	}
	return nil
}
