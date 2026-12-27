package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/bestruirui/octopus/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	UISurfaceAdmin       = "admin"
	UISurfaceAPIKey      = "apikey"
	UITrustDeclarative   = "declarative"
	UITrustIsolated      = "isolated"
	UITrustTrustedPage   = "trusted-page"
	SupportedUISDKMajor  = 1
	maxUIAssetServeBytes = 8 << 20
)

// UIClientManifest 描述清单中 ui.client 节点的结构。
type UIClientManifest struct {
	Entrypoint      string   `json:"entrypoint"`
	APIVersion      int      `json:"apiVersion"`
	Trust           string   `json:"trust"`
	Surfaces        []string `json:"surfaces"`
	Capabilities    []string `json:"capabilities,omitempty"`
	RequiredTargets []string `json:"requiredTargets,omitempty"`
	OptionalTargets []string `json:"optionalTargets,omitempty"`
	ContentMode     string   `json:"contentMode,omitempty"`
	ServerVersions  string   `json:"serverVersions,omitempty"`
}

// ApproveUIGrantInput 描述管理员按界面与资源摘要批准 UI 授权的请求。
type ApproveUIGrantInput struct {
	ExpectedRevision    *int64   `json:"expected_revision" binding:"required,gt=0"`
	ExtensionID         string   `json:"extension_id"`
	Version             string   `json:"version"`
	Surface             string   `json:"surface"`
	ExpectedAssetDigest string   `json:"expected_asset_digest,omitempty"`
	TrustMode           string   `json:"trust_mode"`
	Capabilities        []string `json:"capabilities,omitempty"`
	Enabled             bool     `json:"enabled"`
	ApprovedBy          string   `json:"approved_by,omitempty"`
}

// UIManifestItem 是下发给已认证前端运行时的单条扩展 UI 清单项。
type UIManifestItem struct {
	ID               string                    `json:"id"`
	Name             string                    `json:"name"`
	Version          string                    `json:"version"`
	Priority         int                       `json:"priority"`
	Surface          string                    `json:"surface"`
	TrustMode        string                    `json:"trust_mode"`
	AssetDigest      string                    `json:"asset_digest"`
	SDKMajorVersion  int                       `json:"sdk_major_version"`
	Capabilities     []string                  `json:"capabilities"`
	Client           *UIClientManifest         `json:"client,omitempty"`
	ClientEntryURL   string                    `json:"client_entry_url,omitempty"`
	DeclarativeUI    map[string]any            `json:"declarative_ui,omitempty"`
	Config           map[string]any            `json:"config,omitempty"`
	ConfigSchema     map[string]any            `json:"config_schema,omitempty"`
	InstanceRevision int64                     `json:"instance_revision"`
	ConfigSources    map[string]string         `json:"config_sources,omitempty"`
	Locales          map[string]map[string]any `json:"locales,omitempty"`
}

// UIManifestResponse 是 GET /api/v1/extensions/ui/manifest 的返回结构。
type UIManifestResponse struct {
	Disabled    bool                `json:"disabled"`
	Revision    int64               `json:"revision"`
	Surface     string              `json:"surface"`
	Extensions  []UIManifestItem    `json:"extensions"`
	Unavailable []UIUnavailableItem `json:"unavailable,omitempty"`
}

type UIUnavailableItem struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Reason  string `json:"reason"`
}

func validateUISurface(surface string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(surface))
	if s == "" {
		s = UISurfaceAdmin
	}
	if s != UISurfaceAdmin && s != UISurfaceAPIKey {
		return "", fmt.Errorf("unsupported ui surface %q", surface)
	}
	return s, nil
}

func validateUITrustMode(mode string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case UITrustDeclarative, UITrustIsolated, UITrustTrustedPage:
		return m, nil
	default:
		return "", fmt.Errorf("unsupported ui trust_mode %q", mode)
	}
}

func parseUIClientManifest(ui map[string]any) *UIClientManifest {
	if len(ui) == 0 {
		return nil
	}
	raw, ok := ui["client"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var c UIClientManifest
	if err := json.Unmarshal(b, &c); err != nil {
		return nil
	}
	if c.APIVersion == 0 {
		c.APIVersion = SupportedUISDKMajor
	}
	return &c
}

func validateUIClientManifest(manifest *Manifest) error {
	raw, exists := manifest.UI["client"]
	if !exists || raw == nil {
		return nil
	}
	client := parseUIClientManifest(manifest.UI)
	if client == nil {
		return errors.New("invalid ui.client manifest")
	}
	if client.APIVersion != SupportedUISDKMajor {
		return fmt.Errorf("unsupported ui.client.apiVersion %d (expected %d)", client.APIVersion, SupportedUISDKMajor)
	}
	if client.Entrypoint != "" {
		if _, err := normalizeUIRelativePath(client.Entrypoint); err != nil {
			return err
		}
	}
	if client.ServerVersions != "" {
		if _, err := semver.NewConstraint(client.ServerVersions); err != nil {
			return fmt.Errorf("invalid ui.client.serverVersions: %w", err)
		}
	}
	return nil
}

func validateUIClient(pkg *ScannedPackage) error {
	if err := validateUIClientManifest(pkg.Manifest); err != nil {
		return err
	}
	client := parseUIClientManifest(pkg.Manifest.UI)
	if client != nil && client.Entrypoint != "" {
		entry, err := normalizeUIRelativePath(client.Entrypoint)
		if err != nil {
			return err
		}
		if _, exists := pkg.files[entry]; !exists {
			return fmt.Errorf("ui entrypoint %q not found in package", entry)
		}
	}
	return nil
}

func checkUIServerVersion(manifest *Manifest, serverVersion string) error {
	client := parseUIClientManifest(manifest.UI)
	if client == nil || client.ServerVersions == "" {
		return nil
	}
	constraint, err := semver.NewConstraint(client.ServerVersions)
	if err != nil {
		return err
	}
	version, err := semver.NewVersion(serverVersion)
	if err != nil || !constraint.Check(version) {
		return fmt.Errorf("server version %q does not satisfy ui.client.serverVersions %q", serverVersion, client.ServerVersions)
	}
	return nil
}

func effectiveUIAssetDigest(pkg *ScannedPackage) string {
	if pkg.UIAssetDigest != "" {
		return pkg.UIAssetDigest
	}
	return pkg.ContentDigest
}

func normalizeUIRelativePath(rel string) (string, error) {
	if err := validateRelativeAssetPath(rel); err != nil {
		return "", err
	}
	slash := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rel, "\\", "/")), "/")
	if slash == "" || slash == "." || strings.HasPrefix(slash, "../") {
		return "", fmt.Errorf("invalid ui relative path: %q", rel)
	}
	if !strings.HasPrefix(slash, "ui/") {
		return "", fmt.Errorf("ui asset path must stay inside ui/: %q", rel)
	}
	return slash, nil
}

// ApproveUIGrant 按扩展 ID、界面与资源摘要保存独立前端授权（绝不与后端授权混淆）。
func (m *Manager) ApproveUIGrant(ctx context.Context, in ApproveUIGrantInput) (*model.ExtensionUIGrant, error) {
	if m == nil {
		return nil, errors.New("extension manager is nil")
	}
	surface, err := validateUISurface(in.Surface)
	if err != nil {
		return nil, err
	}
	trustMode, err := validateUITrustMode(in.TrustMode)
	if err != nil {
		return nil, err
	}
	pkg, err := ScanPackageDir(m.dir, in.ExtensionID, in.Version)
	if err != nil {
		return nil, err
	}
	if !pkg.HasUI {
		return nil, fmt.Errorf("extension %s@%s does not declare or contain ui resources", in.ExtensionID, in.Version)
	}
	assetDigest := effectiveUIAssetDigest(pkg)
	if in.ExpectedAssetDigest != "" && in.ExpectedAssetDigest != assetDigest {
		return nil, fmt.Errorf("ui asset digest mismatch: expected %s, got %s", in.ExpectedAssetDigest, assetDigest)
	}

	client := parseUIClientManifest(pkg.Manifest.UI)
	caps := append([]string(nil), in.Capabilities...)
	if trustMode == UITrustTrustedPage || trustMode == UITrustIsolated {
		if client == nil || strings.TrimSpace(client.Entrypoint) == "" {
			return nil, fmt.Errorf("%s grant requires ui.client.entrypoint in manifest", trustMode)
		}
		if client.APIVersion != SupportedUISDKMajor {
			return nil, fmt.Errorf("unsupported ui.client.apiVersion %d (expected %d)", client.APIVersion, SupportedUISDKMajor)
		}
		if len(client.Surfaces) > 0 && !slices.Contains(client.Surfaces, surface) {
			return nil, fmt.Errorf("extension ui.client does not support surface %q", surface)
		}
		normEntry, err := normalizeUIRelativePath(client.Entrypoint)
		if err != nil {
			return nil, err
		}
		if _, exists := pkg.files[normEntry]; !exists {
			return nil, fmt.Errorf("ui entrypoint %q not found in package", normEntry)
		}
		if len(caps) == 0 {
			caps = append([]string(nil), client.Capabilities...)
		}
	}

	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	grant := model.ExtensionUIGrant{
		ExtensionID:      pkg.ID,
		Surface:          surface,
		Version:          pkg.Version,
		AssetDigest:      assetDigest,
		SDKMajorVersion:  SupportedUISDKMajor,
		TrustMode:        trustMode,
		CapabilitiesJSON: string(capsJSON),
		Enabled:          in.Enabled,
		ApprovedBy:       strings.TrimSpace(in.ApprovedBy),
		ApprovedAt:       now,
		UpdatedAt:        now,
	}
	expected := m.expectedRevision(pkg.ID, nil)
	if in.ExpectedRevision != nil {
		expected = *in.ExpectedRevision
	}
	_, err = m.updateInstance(ctx, pkg.ID, expected, func(tx *gorm.DB, installed *model.Extension) error {
		if err := checkUIServerVersion(pkg.Manifest, installed.Version); err != nil {
			return err
		}
		cfg, err := configObject(installed.ConfigJSON)
		if err != nil {
			return err
		}
		if _, err := pkg.Manifest.effectiveConfig(cfg, nil); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "extension_id"}, {Name: "surface"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"version", "asset_digest", "sdk_major_version", "trust_mode",
				"capabilities_json", "enabled", "approved_by", "approved_at", "updated_at",
			}),
		}).Create(&grant).Error; err != nil {
			return err
		}
		if err := tx.Where("extension_id = ? AND surface = ?", pkg.ID, surface).First(&grant).Error; err != nil {
			return err
		}
		audited := *installed
		audited.Revision++
		return recordUIGrantAudit(tx, &audited, &grant, "ui_grant_approved")
	}, true)
	if err != nil {
		return nil, err
	}
	return &grant, nil
}

func recordUIGrantAudit(tx *gorm.DB, rec *model.Extension, grant *model.ExtensionUIGrant, reason string) error {
	var capabilities []string
	if err := json.Unmarshal([]byte(grant.CapabilitiesJSON), &capabilities); err != nil {
		return err
	}
	audited := *rec
	audited.Version = grant.Version
	return recordAuthorizationAudit(tx, &audited, reason, map[string]any{
		"grant_id": grant.ID, "grant_revision": grant.RevokedRevision, "enabled": grant.Enabled,
		"surface": grant.Surface, "trust_mode": grant.TrustMode, "capability_count": len(capabilities),
	})
}

func revokeAllUIGrants(tx *gorm.DB, rec *model.Extension) error {
	var grants []model.ExtensionUIGrant
	if err := tx.Where("extension_id = ? AND enabled = ?", rec.ID, true).Find(&grants).Error; err != nil {
		return err
	}
	for _, grant := range grants {
		grant.Enabled = false
		grant.RevokedRevision++
		grant.UpdatedAt = time.Now().Unix()
		if err := tx.Save(&grant).Error; err != nil {
			return err
		}
		if err := recordUIGrantAudit(tx, rec, &grant, "ui_grant_revoked"); err != nil {
			return err
		}
	}
	return nil
}

// RevokeUIGrant 撤销指定扩展在指定界面上的前端授权并递增修订号。
func (m *Manager) RevokeUIGrant(ctx context.Context, extID, surface string, expected int64) (*model.ExtensionUIGrant, error) {
	if m == nil {
		return nil, errors.New("extension manager is nil")
	}
	s, err := validateUISurface(surface)
	if err != nil {
		return nil, err
	}
	var grant model.ExtensionUIGrant
	_, err = m.updateInstance(ctx, extID, expected, func(tx *gorm.DB, installed *model.Extension) error {
		if err := tx.Where("extension_id = ? AND surface = ?", extID, s).First(&grant).Error; err != nil {
			return err
		}
		grant.Enabled = false
		grant.RevokedRevision++
		grant.UpdatedAt = time.Now().Unix()
		if err := tx.Save(&grant).Error; err != nil {
			return err
		}
		audited := *installed
		audited.Revision++
		return recordUIGrantAudit(tx, &audited, &grant, "ui_grant_revoked")
	}, true)
	if err != nil {
		return nil, err
	}
	return &grant, nil
}

// ListUIGrants 查询前端授权记录。
func (m *Manager) ListUIGrants(ctx context.Context, extID string) ([]model.ExtensionUIGrant, error) {
	if m == nil {
		return nil, errors.New("extension manager is nil")
	}
	q := m.db.WithContext(ctx).Model(&model.ExtensionUIGrant{})
	if extID != "" {
		q = q.Where("extension_id = ?", extID)
	}
	var rows []model.ExtensionUIGrant
	if err := q.Order("extension_id ASC, surface ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func loadPackageLocales(pkg *ScannedPackage) map[string]map[string]any {
	out := make(map[string]map[string]any)
	for _, lang := range []string{"en", "zh_hans", "zh_hant"} {
		data := pkg.files["locales/"+lang+".json"]
		if len(data) > 256<<10 {
			continue
		}
		var parsed map[string]any
		if json.Unmarshal(data, &parsed) == nil && len(parsed) > 0 {
			out[lang] = parsed
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// 清单与资源使用相同的安装条件，排除旧版卸载遗留的孤立授权。
func (m *Manager) activeUIGrants(ctx context.Context) *gorm.DB {
	return m.db.WithContext(ctx).Model(&model.ExtensionUIGrant{}).
		Joins("JOIN extensions ON extensions.id = extension_ui_grants.extension_id").
		Where("extension_ui_grants.enabled = ?", true)
}

// BuildUIManifest 生成当前界面已核准且摘要仍匹配的动态 UI 清单。
func (m *Manager) BuildUIManifest(ctx context.Context, surface string) (*UIManifestResponse, error) {
	s, err := validateUISurface(surface)
	if err != nil {
		return nil, err
	}
	var rev int64
	if snap := m.Snapshot(); snap != nil {
		rev = snap.Revision
	}
	resp := &UIManifestResponse{
		Disabled:   m.disableUIExtensions,
		Revision:   rev,
		Surface:    s,
		Extensions: make([]UIManifestItem, 0),
	}
	if m.disableUIExtensions {
		return resp, nil
	}

	var grants []struct {
		model.ExtensionUIGrant
		ConfigJSON       string
		ServerVersion    string
		InstanceRevision int64
	}
	if err := m.activeUIGrants(ctx).Select("extension_ui_grants.*, extensions.config_json, extensions.version AS server_version, extensions.revision AS instance_revision").
		Where("surface = ?", s).Find(&grants).Error; err != nil {
		return nil, err
	}
	for _, grant := range grants {
		pkg, err := ScanPackageDir(m.dir, grant.ExtensionID, grant.Version)
		if err != nil {
			continue
		}
		// 磁盘资源摘要改变后旧授权自动失效，避免未重审代码加载进浏览器。
		if effectiveUIAssetDigest(pkg) != grant.AssetDigest {
			continue
		}
		if err := checkUIServerVersion(pkg.Manifest, grant.ServerVersion); err != nil {
			resp.Unavailable = append(resp.Unavailable, UIUnavailableItem{ID: pkg.ID, Version: pkg.Version, Reason: err.Error()})
			continue
		}
		var caps []string
		if grant.CapabilitiesJSON != "" {
			_ = json.Unmarshal([]byte(grant.CapabilitiesJSON), &caps)
		}
		instCfg, err := configObject(grant.ConfigJSON)
		if err != nil {
			continue
		}
		mergedCfg, err := pkg.Manifest.effectiveConfig(instCfg, nil)
		if err != nil {
			continue
		}
		sources := make(map[string]string, len(mergedCfg))
		for key := range mergedCfg {
			sources[key] = "default"
			if _, exists := instCfg[key]; exists {
				sources[key] = "instance"
			}
		}
		client := parseUIClientManifest(pkg.Manifest.UI)
		entryURL := ""
		if (grant.TrustMode == UITrustTrustedPage || grant.TrustMode == UITrustIsolated) && client != nil && strings.TrimSpace(client.Entrypoint) != "" {
			if len(client.Surfaces) == 0 || slices.Contains(client.Surfaces, s) {
				if normEntry, err := normalizeUIRelativePath(client.Entrypoint); err == nil {
					entryURL = fmt.Sprintf("/api/v1/extensions/ui/assets/%s/%s/%s", grant.ExtensionID, grant.AssetDigest, normEntry)
				}
			}
		}

		// 过滤 declarative 视图，去掉 client 元数据避免混淆。
		var declarative map[string]any
		if len(pkg.Manifest.UI) > 0 {
			declarative = make(map[string]any, len(pkg.Manifest.UI))
			for k, v := range pkg.Manifest.UI {
				if k != "client" {
					declarative[k] = v
				}
			}
			if len(declarative) == 0 {
				declarative = nil
			}
		}

		resp.Extensions = append(resp.Extensions, UIManifestItem{
			ID:               pkg.ID,
			Name:             pkg.Manifest.Metadata.Name,
			Version:          pkg.Version,
			Priority:         pkg.Manifest.EffectivePriority(),
			Surface:          s,
			TrustMode:        grant.TrustMode,
			AssetDigest:      grant.AssetDigest,
			SDKMajorVersion:  grant.SDKMajorVersion,
			Capabilities:     caps,
			Client:           client,
			ClientEntryURL:   entryURL,
			DeclarativeUI:    declarative,
			Config:           mergedCfg,
			ConfigSchema:     pkg.Manifest.ConfigSchema,
			InstanceRevision: grant.InstanceRevision,
			ConfigSources:    sources,
			Locales:          loadPackageLocales(pkg),
		})
	}
	slices.SortFunc(resp.Extensions, func(a, b UIManifestItem) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return strings.Compare(a.ID, b.ID)
	})
	return resp, nil
}

// ReadApprovedUIAsset 仅按已核准的 (extID, digest) 提供 ui/ 子目录内的静态资源字节，禁止跨目录和读取服务端代码。
func (m *Manager) ReadApprovedUIAsset(ctx context.Context, extID, digest, relPath string) ([]byte, string, error) {
	if m == nil {
		return nil, "", errors.New("extension manager is nil")
	}
	if m.disableUIExtensions {
		return nil, "", errors.New("ui extensions are disabled")
	}
	if !extensionIDPattern.MatchString(extID) {
		return nil, "", errors.New("invalid extension id")
	}
	if len(digest) != 64 {
		return nil, "", errors.New("invalid asset digest")
	}
	if strings.Contains(relPath, "..") || strings.ContainsRune(relPath, 0) {
		return nil, "", errors.New("invalid asset path")
	}
	normRel, err := normalizeUIRelativePath(relPath)
	if err != nil {
		return nil, "", err
	}

	var grant model.ExtensionUIGrant
	if err := m.activeUIGrants(ctx).
		Where("extension_id = ? AND asset_digest = ?", extID, digest).
		First(&grant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", os.ErrNotExist
		}
		return nil, "", err
	}

	pkg, err := ScanPackageDir(m.dir, grant.ExtensionID, grant.Version)
	if err != nil {
		return nil, "", err
	}
	if effectiveUIAssetDigest(pkg) != digest {
		return nil, "", os.ErrNotExist
	}
	var installed model.Extension
	if err := m.db.WithContext(ctx).Where("id = ?", extID).First(&installed).Error; err != nil {
		return nil, "", err
	}
	if err := checkUIServerVersion(pkg.Manifest, installed.Version); err != nil {
		return nil, "", err
	}
	data, exists := pkg.files[normRel]
	if !exists {
		return nil, "", os.ErrNotExist
	}
	if len(data) > maxUIAssetServeBytes {
		return nil, "", errors.New("ui asset exceeds host limit")
	}
	return data, strictUIMimeType(normRel), nil
}

func strictUIMimeType(relPath string) string {
	ext := strings.ToLower(path.Ext(relPath))
	switch ext {
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	default:
		if detected := mime.TypeByExtension(ext); detected != "" {
			return detected
		}
		return "application/octet-stream"
	}
}
