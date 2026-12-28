package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const configurationSchemaVersion = 1

// ConfigurationExport contains host-owned extension configuration only.
// It deliberately excludes package code, granted permissions and the enabled
// state of the extension itself. Importing it cannot authorize or execute code.
type ConfigurationExport struct {
	Version         int                       `json:"version"`
	ExportedAt      time.Time                 `json:"exported_at"`
	Extensions      []ExportedExtensionConfig `json:"extensions,omitempty"`
	Bindings        []ExportedBindingConfig   `json:"bindings,omitempty"`
	RoutingPolicies []ExportedRoutingItem     `json:"routing_policies,omitempty"`
}

type ExportedExtensionConfig struct {
	ID            string         `json:"id"`
	Version       string         `json:"version"`
	ContentDigest string         `json:"content_digest"`
	Revision      int64          `json:"revision"`
	Config        map[string]any `json:"config"`
}

type ExportedBindingConfig struct {
	ID                 int64  `json:"id,omitempty"`
	ExtensionID        string `json:"extension_id"`
	ScopeType          string `json:"scope_type"`
	ScopeID            string `json:"scope_id"`
	MatchJSON          string `json:"match_json,omitempty"`
	Enabled            bool   `json:"enabled"`
	Required           bool   `json:"required"`
	Mode               string `json:"mode"`
	OnMismatch         string `json:"on_mismatch"`
	ConfigOverrideJSON string `json:"config_override_json,omitempty"`
	QuotaJSON          string `json:"quota_json,omitempty"`
	Revision           int64  `json:"revision"`
}

type ConfigurationImportResult struct {
	AppliedExtensions []string `json:"applied_extensions,omitempty"`
	CreatedBindings   []int64  `json:"created_bindings,omitempty"`
	UpdatedBindings   []int64  `json:"updated_bindings,omitempty"`
	SkippedExtensions []string `json:"skipped_extensions,omitempty"`
	AppliedPolicies   []string `json:"applied_policies,omitempty"`
}

// ExportConfiguration returns only configuration and binding records. It does
// not include executable package content, permissions, UI grants or enabled
// extension state.
func (m *Manager) ExportConfiguration(ctx context.Context) (*ConfigurationExport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var extensions []model.Extension
	var bindings []model.ExtensionBinding
	var policies []model.RoutingPolicy
	if err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Order("id ASC").Find(&extensions).Error; err != nil {
			return err
		}
		if err := tx.Order("id ASC").Find(&bindings).Error; err != nil {
			return err
		}
		return tx.Order("priority ASC, id ASC").Find(&policies).Error
	}); err != nil {
		return nil, fmt.Errorf("export extension configuration: %w", err)
	}

	out := &ConfigurationExport{
		Version:    configurationSchemaVersion,
		ExportedAt: time.Now().UTC(),
		Extensions: make([]ExportedExtensionConfig, 0, len(extensions)),
		Bindings:   make([]ExportedBindingConfig, 0, len(bindings)),
	}
	for _, rec := range extensions {
		cfg, err := configObject(rec.ConfigJSON)
		if err != nil {
			return nil, fmt.Errorf("extension %s has invalid config: %w", rec.ID, err)
		}
		if cfg == nil {
			cfg = map[string]any{}
		}
		out.Extensions = append(out.Extensions, ExportedExtensionConfig{
			ID: rec.ID, Version: rec.Version, ContentDigest: rec.ContentDigest,
			Revision: rec.Revision, Config: cfg,
		})
	}
	for _, b := range bindings {
		out.Bindings = append(out.Bindings, ExportedBindingConfig{
			ID: b.ID, ExtensionID: b.ExtensionID, ScopeType: b.ScopeType, ScopeID: b.ScopeID,
			MatchJSON: b.MatchJSON, Enabled: b.Enabled, Required: b.Required, Mode: b.Mode,
			OnMismatch: b.OnMismatch, ConfigOverrideJSON: b.ConfigOverrideJSON,
			QuotaJSON: b.QuotaJSON, Revision: b.Revision,
		})
	}
	for _, p := range policies {
		var spec RoutingPolicySpec
		if err := json.Unmarshal([]byte(p.PolicyJSON), &spec); err != nil {
			return nil, fmt.Errorf("routing policy %s has invalid policy_json: %w", p.ID, err)
		}
		enabled := p.Enabled
		priority := p.Priority
		out.RoutingPolicies = append(out.RoutingPolicies, ExportedRoutingItem{
			ID: p.ID, Revision: p.Revision, Enabled: &enabled, Priority: &priority,
			PolicyYAML: p.PolicyYAML, Policy: spec,
		})
	}
	return out, nil
}

// ImportConfiguration applies host-owned configuration to existing instances
// and bindings. Missing extensions are reported, not installed. Permissions,
// UI grants, enabled extension state and executable package content are never
// changed by this operation.
func (m *Manager) ImportConfiguration(ctx context.Context, in ConfigurationExport) (*ConfigurationImportResult, error) {
	if in.Version != configurationSchemaVersion {
		return nil, fmt.Errorf("unsupported extension configuration version: %d", in.Version)
	}
	result := &ConfigurationImportResult{}
	err := m.writeAndPublish(ctx, "", func(tx *gorm.DB) error {
		revision, err := lockRuntimeRevision(tx)
		if err != nil {
			return err
		}
		seenExtensions := make(map[string]bool)
		for _, item := range in.Extensions {
			if item.ID == "" || seenExtensions[item.ID] {
				return fmt.Errorf("extension configuration ids must be nonempty and unique")
			}
			seenExtensions[item.ID] = true
			rec, err := lockInstance(tx, item.ID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				result.SkippedExtensions = append(result.SkippedExtensions, item.ID)
				continue
			}
			if err != nil {
				return err
			}
			if item.Revision <= 0 || rec.Revision != item.Revision {
				return ErrRevisionConflict
			}
			if item.Version != rec.Version || item.ContentDigest != rec.ContentDigest {
				return fmt.Errorf("extension %s configuration version or digest mismatch", item.ID)
			}
			var manifest Manifest
			if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
				return err
			}
			merged, err := manifest.effectiveConfig(item.Config, nil)
			if err != nil {
				return fmt.Errorf("extension %s config: %w", item.ID, err)
			}
			raw, err := json.Marshal(merged)
			if err != nil {
				return err
			}
			if err := checkedWrite(tx.Model(&model.Extension{}).
				Where("id = ? AND revision = ?", rec.ID, item.Revision).
				Updates(map[string]any{"config_json": string(raw), "revision": rec.Revision + 1, "updated_at": time.Now().Unix(),
					"task_start_suppressed_revision": revision.Revision})); err != nil {
				return err
			}
			result.AppliedExtensions = append(result.AppliedExtensions, item.ID)
		}

		seenBindings := make(map[int64]bool)
		var bindingIDs []int64
		for _, item := range in.Bindings {
			if item.ID < 0 || (item.ID > 0 && seenBindings[item.ID]) {
				return fmt.Errorf("binding ids must be nonnegative and unique")
			}
			if item.ID > 0 {
				seenBindings[item.ID] = true
				bindingIDs = append(bindingIDs, item.ID)
			}
		}
		// 只匹配导入前的本地记录，避免本批新分配 ID 覆盖另一条输入绑定。
		existingBindings := make(map[int64]model.ExtensionBinding)
		if len(bindingIDs) > 0 {
			var rows []model.ExtensionBinding
			if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id IN ?", bindingIDs).Find(&rows).Error; err != nil {
				return err
			}
			for _, row := range rows {
				existingBindings[row.ID] = row
			}
		}
		for _, item := range in.Bindings {
			candidate := model.ExtensionBinding{
				ID: item.ID, ExtensionID: item.ExtensionID, ScopeType: item.ScopeType, ScopeID: item.ScopeID,
				MatchJSON: item.MatchJSON, Enabled: item.Enabled, Required: item.Required, Mode: item.Mode,
				OnMismatch: item.OnMismatch, ConfigOverrideJSON: item.ConfigOverrideJSON, QuotaJSON: item.QuotaJSON,
				Revision: item.Revision,
			}
			if err := validateBindingRecord(&candidate); err != nil {
				return fmt.Errorf("binding %d: %w", item.ID, err)
			}
			match, err := parseBindingMatch(candidate)
			if err != nil {
				return fmt.Errorf("binding %d: %w", item.ID, err)
			}
			if existing, exists := existingBindings[item.ID]; exists {
				if item.Revision <= 0 || existing.Revision != item.Revision || existing.ExtensionID != item.ExtensionID {
					return ErrRevisionConflict
				}
				if err := validateBindingConfig(tx, &candidate, nil); err != nil {
					return err
				}
				if err := populateBindingGenerations(tx, &candidate, match); err != nil {
					return err
				}
				candidate.CreatedAt = existing.CreatedAt
				candidate.UpdatedAt = time.Now().Unix()
				candidate.Revision = existing.Revision + 1
				if err := checkedWrite(tx.Model(&model.ExtensionBinding{}).Where("id = ? AND revision = ?", item.ID, item.Revision).
					Select("*").Omit("id").Updates(&candidate)); err != nil {
					return err
				}
				result.UpdatedBindings = append(result.UpdatedBindings, item.ID)
				continue
			}
			// 新记录使用目标库序列，不把备份 ID 写入 autoIncrement 主键。
			candidate.ID = 0
			candidate.Revision = 1
			candidate.CreatedAt = time.Now().Unix()
			candidate.UpdatedAt = candidate.CreatedAt
			if err := validateBindingConfig(tx, &candidate, nil); err != nil {
				return err
			}
			if err := populateBindingGenerations(tx, &candidate, match); err != nil {
				return err
			}
			if err := tx.Create(&candidate).Error; err != nil {
				return err
			}
			result.CreatedBindings = append(result.CreatedBindings, candidate.ID)
		}
		for _, item := range in.RoutingPolicies {
			inPolicy := RoutingPolicyUpsertInput{
				ExpectedRevision: nil,
				PolicyYAML:       item.PolicyYAML,
				Enabled:          item.Enabled,
				Priority:         item.Priority,
			}
			if strings.TrimSpace(inPolicy.PolicyYAML) == "" {
				specCopy := item.Policy
				inPolicy.Policy = &specCopy
			}
			rec, _, err := upsertRoutingPolicyTx(tx, inPolicy, true)
			if err != nil {
				return err
			}
			result.AppliedPolicies = append(result.AppliedPolicies, rec.ID)
		}
		// 同一导入内先更新实例和绑定，再验证最终合并结果及未被覆盖的绑定。
		for _, id := range result.AppliedExtensions {
			rec, err := lockInstance(tx, id)
			if err != nil {
				return err
			}
			if err := validateInstance(tx, rec); err != nil {
				return err
			}
		}
		return nil
	}, true)
	if err != nil {
		return nil, err
	}
	return result, nil
}
