package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrProviderConflict = errors.New("provider conflict requires administrator selection")
var ErrModelSyncDisabled = errors.New("model synchronization is disabled by an extension")

type ProviderCandidate struct {
	ExtensionID string `json:"extension_id"`
	Version     string `json:"version"`
	Scope       string `json:"scope"`
	Operation   string `json:"operation"`
	Available   bool   `json:"available"`
	Active      bool   `json:"active"`
}

type activeProvider struct {
	extension   *ActiveExtension
	declaration ManifestProvider
	match       BindingMatch
}

// 具名业务操作只接受它能提供的维度，避免把无法匹配的声明扩大成全局。
func providerMatch(p ManifestProvider) (BindingMatch, error) {
	if p.Scope == "" || p.Scope == "global" {
		return BindingMatch{}, nil
	}
	kind, id, ok := strings.Cut(p.Scope, ":")
	if !ok {
		return BindingMatch{}, fmt.Errorf("unsupported scope %q for provider %q", p.Scope, p.Point)
	}
	switch p.Point {
	case ProviderChannelValidate, ProviderModelDiscover:
		if kind != "channel" {
			return BindingMatch{}, fmt.Errorf("unsupported scope %q for provider %q", p.Scope, p.Point)
		}
	case ProviderModelPriceQuote:
		if kind != "model" {
			return BindingMatch{}, fmt.Errorf("unsupported scope %q for provider %q", p.Scope, p.Point)
		}
		id = strings.ToLower(strings.TrimSpace(id))
	case ProviderGroupRank:
		if kind != "group" {
			return BindingMatch{}, fmt.Errorf("unsupported scope %q for provider %q", p.Scope, p.Point)
		}
	default:
		return BindingMatch{}, fmt.Errorf("unsupported scope %q for provider %q", p.Scope, p.Point)
	}
	return parseBindingMatch(model.ExtensionBinding{ScopeType: kind, ScopeID: id})
}

func (m *Manager) prepareProviders(ctx context.Context, db *gorm.DB, snap *Snapshot, strictID string) error {
	var selections []model.ExtensionProviderSelection
	if err := db.WithContext(ctx).Find(&selections).Error; err != nil {
		return fmt.Errorf("load provider selections: %w", err)
	}
	snap.ProviderSelections = make(map[string]model.ExtensionProviderSelection, len(selections))
	for _, selection := range selections {
		snap.ProviderSelections[selection.Point] = selection
	}
	snap.Providers = make(map[string][]*activeProvider)
	for _, ae := range snap.Extensions {
		if ae.Manifest == nil {
			continue
		}
		for _, declaration := range ae.Manifest.Providers {
			match, err := providerMatch(declaration)
			if err != nil {
				if ae.Record.ID == strictID && ae.Record.Enabled && !snap.DisableExtensions {
					return err
				}
				continue
			}
			if declaration.Scope == "" {
				declaration.Scope = "global"
			}
			if declaration.Operation == "" {
				declaration.Operation = "replace"
			}
			snap.Providers[declaration.Point] = append(snap.Providers[declaration.Point], &activeProvider{
				extension: ae, declaration: declaration, match: match,
			})
		}
	}
	for point, providers := range snap.Providers {
		slices.SortFunc(providers, func(a, b *activeProvider) int {
			if a.extension.Record.Priority < b.extension.Record.Priority {
				return -1
			}
			if a.extension.Record.Priority > b.extension.Record.Priority {
				return 1
			}
			return strings.Compare(a.extension.Record.ID, b.extension.Record.ID)
		})
		if !providerConflict(snap, point) {
			continue
		}
		for _, p := range providers {
			if strictID == "provider:"+point || p.extension.Record.ID == strictID && providerHasConflict(snap, point, p) {
				return fmt.Errorf("%w: %s", ErrProviderConflict, point)
			}
		}
	}
	return nil
}

func providerConflict(snap *Snapshot, point string) bool {
	if snap == nil || snap.DisableExtensions || snap.ProviderSelections[point].ExtensionID != "" {
		return false
	}
	for _, p := range snap.Providers[point] {
		if providerHasConflict(snap, point, p) {
			return true
		}
	}
	return false
}

func providerHasConflict(snap *Snapshot, point string, target *activeProvider) bool {
	if !target.extension.Available {
		return false
	}
	for _, other := range snap.Providers[point] {
		if other == target || !other.extension.Available {
			continue
		}
		if overlaps(target.match.ChannelIDs, other.match.ChannelIDs) &&
			overlaps(target.match.GroupIDs, other.match.GroupIDs) &&
			overlaps(target.match.ModelNames, other.match.ModelNames) {
			return true
		}
	}
	return false
}

func overlaps[T comparable](a, b []T) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, v := range a {
		if slices.Contains(b, v) {
			return true
		}
	}
	return false
}

// SelectProvider 独立于扩展启停保存选择；可先选已安装的停用扩展再激活。
// builtin:<point> 强制回退，空值恢复自动解析；选中扩展不可用时不改选其它实现。
func (m *Manager) SelectProvider(ctx context.Context, point, extensionID string, expected int64) (*model.ExtensionProviderSelection, error) {
	if _, ok := allKnownProviderPoints[point]; !ok {
		return nil, fmt.Errorf("unknown provider point %q", point)
	}
	if expected < 0 {
		return nil, ErrRevisionConflict
	}
	selection := model.ExtensionProviderSelection{Point: point, ExtensionID: extensionID, Revision: expected + 1, UpdatedAt: time.Now().Unix()}
	err := m.writeAndPublish(ctx, "provider:"+point, func(tx *gorm.DB) error {
		if extensionID != "" && extensionID != allKnownProviderPoints[point] {
			rec, err := lockInstance(tx, extensionID)
			if err != nil {
				return err
			}
			var manifest Manifest
			if err := json.Unmarshal([]byte(rec.ManifestJSON), &manifest); err != nil {
				return err
			}
			if !slices.ContainsFunc(manifest.Providers, func(p ManifestProvider) bool { return p.Point == point }) {
				return fmt.Errorf("extension %q does not declare provider %q", extensionID, point)
			}
		}
		if expected == 0 {
			return checkedWrite(tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&selection))
		}
		return checkedWrite(tx.Model(&model.ExtensionProviderSelection{}).Where("point = ? AND revision = ?", point, expected).
			Select("extension_id", "revision", "updated_at").Updates(&selection))
	})
	if err != nil {
		return nil, err
	}
	return &selection, nil
}

// CheckModelSync 是手动入口与后台同步共用的业务闸门。
func (m *Manager) CheckModelSync() error {
	if m == nil {
		return nil
	}
	ae, _ := m.findActiveProvider(m.Snapshot(), ProviderModelSync, BindingScope{})
	if ae != nil {
		return ErrModelSyncDisabled
	}
	return nil
}
