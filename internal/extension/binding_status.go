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
	// 仅取稳定 ID 与创建代次，不读取渠道或 API Key 的凭据字段。
	channelGens, groupGens, keyGens, err := loadResourceGenerations(ctx, m.db)
	if err != nil {
		return err
	}
	missing := func(values []int, available map[int]int64) bool {
		for _, id := range values {
			if _, ok := available[id]; !ok {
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
		if b.StatusReason == "" && isStaleBindingGeneration(*b, channelGens, groupGens, keyGens) {
			b.StatusReason = "stale_resource_generation"
		}
		if b.StatusReason == "" && (missing(match.ChannelIDs, channelGens) || missing(match.GroupIDs, groupGens) || missing(match.APIKeyIDs, keyGens)) {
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
