package extension

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	SupportedAPIVersion = "octopus.extension/v1"
	SupportedKind       = "Extension"
	DefaultPriority     = 100
	DefaultTimeoutMS    = 50
	MaxTimeoutMS        = 500
	MaxPackageFileBytes = 8 << 20
	MaxPackageBytes     = 64 << 20
	MaxManifestBytes    = 256 << 10
)

var (
	extensionIDPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	extensionVersionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,63}$`)
	taskNamePattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	validFailurePolicies    = map[string]struct{}{
		"fail_closed":    {},
		"fail_open":      {},
		"skip_candidate": {},
		"reject_request": {},
	}
)

// ManifestMetadata 描述扩展身份信息。
type ManifestMetadata struct {
	ID          string `yaml:"id" json:"id"`
	Name        string `yaml:"name" json:"name"`
	Version     string `yaml:"version" json:"version"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// ManifestRuntime 描述服务端扩展运行时入口与默认超时。
type ManifestRuntime struct {
	Type       string `yaml:"type" json:"type"`
	Entrypoint string `yaml:"entrypoint,omitempty" json:"entrypoint,omitempty"`
	TimeoutMS  int    `yaml:"timeoutMs,omitempty" json:"timeoutMs,omitempty"`
}

// ManifestTask 描述扩展申报的动态周期任务。
type ManifestTask struct {
	Name            string `yaml:"name" json:"name"`
	IntervalSeconds int    `yaml:"intervalSeconds" json:"intervalSeconds"`
	TimeoutMS       int    `yaml:"timeoutMs,omitempty" json:"timeoutMs,omitempty"`
	RunOnStart      bool   `yaml:"runOnStart,omitempty" json:"runOnStart,omitempty"`
	ExecutionMode   string `yaml:"executionMode,omitempty" json:"executionMode,omitempty"`
}

// EffectiveExecutionMode 默认只允许集群内一个实例执行，逐实例执行须显式声明。
func (t ManifestTask) EffectiveExecutionMode() string {
	if t.ExecutionMode == "" {
		return "single_instance"
	}
	return t.ExecutionMode
}

// ManifestProvider 描述扩展申报的具名业务实现提供者。
type ManifestProvider struct {
	Point     string `yaml:"point" json:"point"`
	Function  string `yaml:"function" json:"function"`
	Scope     string `yaml:"scope,omitempty" json:"scope,omitempty"`
	Operation string `yaml:"operation,omitempty" json:"operation,omitempty"`
}

// ManifestAction 描述扩展暴露给管理 API 与隔离 UI 的具名动作。
type ManifestAction struct {
	Name        string `yaml:"name" json:"name"`
	Function    string `yaml:"function" json:"function"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// ManifestEventSubscription 描述扩展申报的领域事件异步订阅。
type ManifestEventSubscription struct {
	Event    string `yaml:"event" json:"event"`
	Function string `yaml:"function" json:"function"`
}

// Manifest 表示扩展包清单文件（manifest.yaml / .yml / .json）的完整结构。
type Manifest struct {
	APIVersion              string                      `yaml:"apiVersion" json:"apiVersion"`
	Kind                    string                      `yaml:"kind" json:"kind"`
	Metadata                ManifestMetadata            `yaml:"metadata" json:"metadata"`
	Runtime                 ManifestRuntime             `yaml:"runtime,omitempty" json:"runtime,omitempty"`
	Permissions             []Permission                `yaml:"permissions,omitempty" json:"permissions,omitempty"`
	Hooks                   []Hook                      `yaml:"hooks,omitempty" json:"hooks,omitempty"`
	Tasks                   []ManifestTask              `yaml:"tasks,omitempty" json:"tasks,omitempty"`
	Providers               []ManifestProvider          `yaml:"providers,omitempty" json:"providers,omitempty"`
	Actions                 []ManifestAction            `yaml:"actions,omitempty" json:"actions,omitempty"`
	Subscriptions           []ManifestEventSubscription `yaml:"subscriptions,omitempty" json:"subscriptions,omitempty"`
	Priority                *int                        `yaml:"priority,omitempty" json:"priority,omitempty"`
	ConfigSchemaVersion     string                      `yaml:"configSchemaVersion,omitempty" json:"configSchemaVersion,omitempty"`
	StateSchemaVersion      string                      `yaml:"stateSchemaVersion,omitempty" json:"stateSchemaVersion,omitempty"`
	CompatibleStateVersions []string                    `yaml:"compatibleStateVersions,omitempty" json:"compatibleStateVersions,omitempty"`
	ConfigSchema            map[string]any              `yaml:"configSchema,omitempty" json:"configSchema,omitempty"`
	Config                  map[string]any              `yaml:"config,omitempty" json:"config,omitempty"`
	FailurePolicy           map[Hook]string             `yaml:"failurePolicy,omitempty" json:"failurePolicy,omitempty"`
	UI                      map[string]any              `yaml:"ui,omitempty" json:"ui,omitempty"`
	Locales                 map[string]string           `yaml:"locales,omitempty" json:"locales,omitempty"`
}

// EffectivePriority 返回扩展优先级，未显式设置时默认为 100。
func (m *Manifest) EffectivePriority() int {
	if m == nil || m.Priority == nil {
		return DefaultPriority
	}
	return *m.Priority
}

// EffectiveRuntimeType 返回规范化后的运行时类型。
func (m *Manifest) EffectiveRuntimeType() string {
	if m == nil {
		return ""
	}
	rt := strings.TrimSpace(strings.ToLower(m.Runtime.Type))
	if rt == "" && m.Runtime.Entrypoint == "" && len(m.UI) > 0 {
		return "ui-only"
	}
	if rt == "" {
		return "javascript"
	}
	return rt
}

// EffectiveTimeoutMS 返回受宿主上限约束的单次执行超时时间（毫秒）。
func (m *Manifest) EffectiveTimeoutMS() int {
	if m == nil || m.Runtime.TimeoutMS <= 0 {
		return DefaultTimeoutMS
	}
	if m.Runtime.TimeoutMS > MaxTimeoutMS {
		return MaxTimeoutMS
	}
	return m.Runtime.TimeoutMS
}

// HasHook 判断清单是否声明了指定 Hook。
func (m *Manifest) HasHook(h Hook) bool {
	if m == nil {
		return false
	}
	return slices.Contains(m.Hooks, h)
}

// ScannedPackage 是磁盘扫描结果，仅校验元数据和计算摘要，绝不执行入口脚本。
type ScannedPackage struct {
	ID            string    `json:"id"`
	Version       string    `json:"version"`
	PackagePath   string    `json:"package_path"`
	ContentDigest string    `json:"content_digest"`
	UIAssetDigest string    `json:"ui_asset_digest,omitempty"`
	Manifest      *Manifest `json:"manifest"`
	ManifestJSON  string    `json:"manifest_json"`
	HasServerCode bool      `json:"has_server_code"`
	HasUI         bool      `json:"has_ui"`
	files         map[string][]byte
}

// ParseManifestBytes 解析并严格校验 YAML 或 JSON 清单内容。
func ParseManifestBytes(data []byte) (*Manifest, error) {
	if len(data) == 0 {
		return nil, errors.New("empty manifest")
	}
	if len(data) > MaxManifestBytes {
		return nil, fmt.Errorf("manifest exceeds max size %d bytes", MaxManifestBytes)
	}
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate 对 Manifest 执行完整的静态契约校验。
func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("nil manifest")
	}
	if m.APIVersion != SupportedAPIVersion {
		return fmt.Errorf("unsupported apiVersion: %q (expected %s)", m.APIVersion, SupportedAPIVersion)
	}
	if m.Kind != SupportedKind {
		return fmt.Errorf("unsupported kind: %q (expected %s)", m.Kind, SupportedKind)
	}
	if !extensionIDPattern.MatchString(m.Metadata.ID) {
		return fmt.Errorf("invalid extension id: %q", m.Metadata.ID)
	}
	if strings.TrimSpace(m.Metadata.Name) == "" {
		return errors.New("metadata.name is required")
	}
	if !extensionVersionPattern.MatchString(m.Metadata.Version) {
		return fmt.Errorf("invalid extension version: %q", m.Metadata.Version)
	}
	if m.StateSchemaVersion != "" && !extensionVersionPattern.MatchString(m.StateSchemaVersion) {
		return fmt.Errorf("invalid state schema version: %q", m.StateSchemaVersion)
	}
	for _, version := range m.CompatibleStateVersions {
		if version != "" && !extensionVersionPattern.MatchString(version) {
			return fmt.Errorf("invalid compatible state version: %q", version)
		}
	}
	if err := validateUIClientManifest(m); err != nil {
		return err
	}
	rt := m.EffectiveRuntimeType()
	switch rt {
	case "javascript":
		if (len(m.Hooks) > 0 || len(m.Tasks) > 0 || len(m.Providers) > 0 || len(m.Actions) > 0 || len(m.Subscriptions) > 0) && strings.TrimSpace(m.Runtime.Entrypoint) == "" {
			return errors.New("runtime.entrypoint is required when hooks, tasks, providers, actions, or subscriptions are declared")
		}
		if m.Runtime.Entrypoint != "" {
			if err := validateRelativeAssetPath(m.Runtime.Entrypoint); err != nil {
				return fmt.Errorf("invalid runtime.entrypoint: %w", err)
			}
		}
	case "ui-only":
		if len(m.Hooks) > 0 || len(m.Tasks) > 0 || len(m.Providers) > 0 || len(m.Actions) > 0 || len(m.Subscriptions) > 0 {
			return errors.New("ui-only extension cannot declare server hooks, tasks, providers, actions, or subscriptions")
		}
	default:
		return fmt.Errorf("unsupported runtime.type: %q", m.Runtime.Type)
	}
	if m.Runtime.TimeoutMS < 0 {
		return errors.New("runtime.timeoutMs must be non-negative")
	}
	if m.Runtime.TimeoutMS > MaxTimeoutMS {
		return fmt.Errorf("runtime.timeoutMs %d exceeds host limit %d", m.Runtime.TimeoutMS, MaxTimeoutMS)
	}

	seenPerms := make(map[Permission]struct{}, len(m.Permissions))
	for _, p := range m.Permissions {
		if err := ValidatePermission(p); err != nil {
			return err
		}
		if _, dup := seenPerms[p]; dup {
			return fmt.Errorf("duplicate permission: %q", p)
		}
		seenPerms[p] = struct{}{}
	}

	seenHooks := make(map[Hook]struct{}, len(m.Hooks))
	for _, h := range m.Hooks {
		if err := ValidateHook(h); err != nil {
			return err
		}
		if _, dup := seenHooks[h]; dup {
			return fmt.Errorf("duplicate hook: %q", h)
		}
		seenHooks[h] = struct{}{}
	}

	for h, policy := range m.FailurePolicy {
		if err := ValidateHook(h); err != nil {
			return fmt.Errorf("failurePolicy key: %w", err)
		}
		if _, ok := validFailurePolicies[policy]; !ok {
			return fmt.Errorf("invalid failurePolicy %q for hook %q", policy, h)
		}
	}

	if m.Config == nil {
		// 未提供默认值的包可以在安装时补齐必填字段，声明本身仍须合法。
		if err := validateConstraints(m.ConfigSchema, nil); err != nil {
			return err
		}
	} else if _, err := m.effectiveConfig(nil, nil); err != nil {
		return fmt.Errorf("default config validation failed: %w", err)
	}

	if len(m.Tasks) > 0 {
		if _, ok := seenPerms[PermTaskSchedule]; !ok {
			return fmt.Errorf("tasks require permission %q", PermTaskSchedule)
		}
		if _, ok := seenHooks[HookOnTaskTick]; !ok {
			return fmt.Errorf("tasks require hook %q", HookOnTaskTick)
		}
		seenTasks := make(map[string]struct{}, len(m.Tasks))
		for _, t := range m.Tasks {
			if !taskNamePattern.MatchString(t.Name) {
				return fmt.Errorf("invalid task name: %q", t.Name)
			}
			if _, dup := seenTasks[t.Name]; dup {
				return fmt.Errorf("duplicate task name: %q", t.Name)
			}
			seenTasks[t.Name] = struct{}{}
			if t.IntervalSeconds < 1 || t.IntervalSeconds > 86400 {
				return fmt.Errorf("task %q intervalSeconds must be between 1 and 86400", t.Name)
			}
			if t.TimeoutMS < 0 || t.TimeoutMS > MaxTimeoutMS {
				return fmt.Errorf("task %q timeoutMs %d exceeds host limit %d", t.Name, t.TimeoutMS, MaxTimeoutMS)
			}
			if mode := t.EffectiveExecutionMode(); mode != "single_instance" && mode != "per_instance" {
				return fmt.Errorf("task %q has invalid executionMode %q", t.Name, t.ExecutionMode)
			}
		}
	}

	seenProviders := make(map[string]struct{}, len(m.Providers))
	for _, p := range m.Providers {
		if _, ok := allKnownProviderPoints[p.Point]; !ok {
			return fmt.Errorf("unknown provider point: %q", p.Point)
		}
		if _, dup := seenProviders[p.Point]; dup {
			return fmt.Errorf("duplicate provider point: %q", p.Point)
		}
		seenProviders[p.Point] = struct{}{}
		if _, err := providerMatch(p); err != nil {
			return err
		}
		if p.Point == ProviderModelSync {
			if p.Operation != "disable" || p.Function != "" {
				return errors.New("core.model.sync only supports disable without a function")
			}
		} else if p.Operation != "" && p.Operation != "replace" {
			return fmt.Errorf("provider %q only supports replace", p.Point)
		} else if strings.TrimSpace(p.Function) == "" {
			return fmt.Errorf("provider %q requires non-empty function name", p.Point)
		}
	}

	seenActions := make(map[string]struct{}, len(m.Actions))
	for _, a := range m.Actions {
		if !taskNamePattern.MatchString(a.Name) {
			return fmt.Errorf("invalid action name: %q", a.Name)
		}
		if _, dup := seenActions[a.Name]; dup {
			return fmt.Errorf("duplicate action name: %q", a.Name)
		}
		seenActions[a.Name] = struct{}{}
		if strings.TrimSpace(a.Function) == "" {
			return fmt.Errorf("action %q requires non-empty function name", a.Name)
		}
	}

	if len(m.Subscriptions) > 0 {
		if _, ok := seenPerms[PermEventsSubscribe]; !ok {
			return fmt.Errorf("subscriptions require permission %q", PermEventsSubscribe)
		}
		seenEvents := make(map[string]struct{}, len(m.Subscriptions))
		for _, sub := range m.Subscriptions {
			if !isKnownDomainEvent(sub.Event) {
				return fmt.Errorf("unknown event subscription: %q", sub.Event)
			}
			if _, dup := seenEvents[sub.Event]; dup {
				return fmt.Errorf("duplicate event subscription: %q", sub.Event)
			}
			seenEvents[sub.Event] = struct{}{}
			if strings.TrimSpace(sub.Function) == "" {
				return fmt.Errorf("subscription %q requires non-empty function name", sub.Event)
			}
		}
	}
	return nil
}

// validateRelativeAssetPath 检查扩展包内相对路径不包含绝对路径、盘符或上级跳转。
func validateRelativeAssetPath(rel string) error {
	trimmed := strings.TrimSpace(rel)
	if trimmed == "" {
		return errors.New("empty path")
	}
	if strings.ContainsRune(trimmed, 0) {
		return errors.New("path contains NUL byte")
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") || filepath.IsAbs(trimmed) {
		return fmt.Errorf("absolute path not allowed: %q", rel)
	}
	normalized := filepath.ToSlash(trimmed)
	if len(normalized) >= 2 && normalized[1] == ':' {
		return fmt.Errorf("drive-prefixed path not allowed: %q", rel)
	}
	clean := filepath.Clean(filepath.FromSlash(normalized))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes package root: %q", rel)
	}
	return nil
}

// resolveSafePackageDir 验证 rootDir/<extID>/<version> 存在且未通过符号链接逃逸 rootDir。
func resolveSafePackageDir(rootDir, extID, version string) (string, error) {
	if !extensionIDPattern.MatchString(extID) {
		return "", fmt.Errorf("invalid extension id: %q", extID)
	}
	if !extensionVersionPattern.MatchString(version) {
		return "", fmt.Errorf("invalid extension version: %q", version)
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", fmt.Errorf("resolve extensions root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("eval extensions root symlink: %w", err)
	}

	idDir := filepath.Join(absRoot, extID)
	if info, err := os.Lstat(idDir); err != nil {
		return "", fmt.Errorf("stat extension dir: %w", err)
	} else if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("symlink extension dir rejected: %s", extID)
	}

	pkgDir := filepath.Join(idDir, version)
	info, err := os.Lstat(pkgDir)
	if err != nil {
		return "", fmt.Errorf("stat package dir: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("symlink package dir rejected: %s/%s", extID, version)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("package path is not a directory: %s/%s", extID, version)
	}

	realPkg, err := filepath.EvalSymlinks(pkgDir)
	if err != nil {
		return "", fmt.Errorf("eval package dir symlink: %w", err)
	}
	if !isWithinDir(realRoot, realPkg) {
		return "", fmt.Errorf("package dir escapes extensions root: %s/%s", extID, version)
	}
	return realPkg, nil
}

func isWithinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func readRegularFileBounded(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlink rejected: %s", filepath.Base(path))
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("non-regular file rejected: %s", filepath.Base(path))
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("file %s exceeds max size %d bytes", filepath.Base(path), maxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %s exceeds max size %d bytes", filepath.Base(path), maxBytes)
	}
	return data, nil
}

// readPackageFiles 固定本次扫描的字节；清单、摘要、编译及资源响应使用同一份内容。
func readPackageFiles(pkgDir string) (map[string][]byte, error) {
	var files []string
	err := filepath.WalkDir(pkgDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == pkgDir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink inside package rejected: %s", p)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("non-regular entry inside package rejected: %s", p)
		}
		rel, err := filepath.Rel(pkgDir, p)
		if err != nil {
			return err
		}
		slashRel := filepath.ToSlash(rel)
		files = append(files, slashRel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	contents := make(map[string][]byte, len(files))
	var total int
	for _, rel := range files {
		full := filepath.Join(pkgDir, filepath.FromSlash(rel))
		realFull, err := filepath.EvalSymlinks(full)
		if err != nil {
			return nil, err
		}
		if !isWithinDir(pkgDir, realFull) {
			return nil, fmt.Errorf("file escapes package dir: %s", rel)
		}
		data, err := readRegularFileBounded(realFull, MaxPackageFileBytes)
		if err != nil {
			return nil, err
		}
		total += len(data)
		if total > MaxPackageBytes {
			return nil, fmt.Errorf("package exceeds max size %d bytes", MaxPackageBytes)
		}
		contents[rel] = data
	}
	return contents, nil
}

func digestPackageFiles(contents map[string][]byte, relPrefix string) (string, bool) {
	var files []string
	for rel := range contents {
		if strings.HasPrefix(rel, relPrefix) {
			files = append(files, rel)
		}
	}
	if len(files) == 0 {
		return "", false
	}
	slices.Sort(files)
	hasher := sha256.New()
	for _, rel := range files {
		data := contents[rel]
		_, _ = hasher.Write([]byte(rel))
		_, _ = hasher.Write([]byte{0})
		_, _ = fmt.Fprintf(hasher, "%d\n", len(data))
		_, _ = hasher.Write(data)
		_, _ = hasher.Write([]byte{0})
	}
	return hex.EncodeToString(hasher.Sum(nil)), true
}

func findManifestFile(pkgDir string) (string, error) {
	for _, name := range []string{"manifest.yaml", "manifest.yml", "manifest.json"} {
		candidate := filepath.Join(pkgDir, name)
		info, err := os.Lstat(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("manifest symlink rejected: %s", name)
		}
		if info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", errors.New("manifest.yaml not found in package directory")
}

// ScanPackageDir 校验并摘要单个 <rootDir>/<extID>/<version> 扩展包，不执行任何脚本。
func ScanPackageDir(rootDir, extID, version string) (*ScannedPackage, error) {
	pkgDir, err := resolveSafePackageDir(rootDir, extID, version)
	if err != nil {
		return nil, err
	}
	manifestPath, err := findManifestFile(pkgDir)
	if err != nil {
		return nil, err
	}
	files, err := readPackageFiles(pkgDir)
	if err != nil {
		return nil, fmt.Errorf("read package: %w", err)
	}
	manifestBytes := files[filepath.Base(manifestPath)]
	manifest, err := ParseManifestBytes(manifestBytes)
	if err != nil {
		return nil, err
	}
	if manifest.Metadata.ID != extID {
		return nil, fmt.Errorf("manifest id %q does not match directory %q", manifest.Metadata.ID, extID)
	}
	if manifest.Metadata.Version != version {
		return nil, fmt.Errorf("manifest version %q does not match directory %q", manifest.Metadata.Version, version)
	}

	hasServerCode := false
	if manifest.EffectiveRuntimeType() == "javascript" && manifest.Runtime.Entrypoint != "" {
		if _, ok := files[filepath.ToSlash(filepath.Clean(manifest.Runtime.Entrypoint))]; !ok {
			return nil, fmt.Errorf("entrypoint %q not found in package", manifest.Runtime.Entrypoint)
		}
		hasServerCode = true
	}

	contentDigest, _ := digestPackageFiles(files, "")
	uiDigest, hasUI := digestPackageFiles(files, "ui/")
	if !hasUI && len(manifest.UI) > 0 {
		hasUI = true
	}

	manifestJSONBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("marshal manifest: %w", err)
	}
	return &ScannedPackage{
		ID:            manifest.Metadata.ID,
		Version:       manifest.Metadata.Version,
		PackagePath:   filepath.ToSlash(filepath.Join(extID, version)),
		ContentDigest: contentDigest,
		UIAssetDigest: uiDigest,
		Manifest:      manifest,
		ManifestJSON:  string(manifestJSONBytes),
		HasServerCode: hasServerCode,
		HasUI:         hasUI,
		files:         files,
	}, nil
}

func (p *ScannedPackage) entrypointSource() string {
	return string(p.files[filepath.ToSlash(filepath.Clean(p.Manifest.Runtime.Entrypoint))])
}

// ReadPackageEntrypoint 在校验路径与摘要边界后读取服务端 JS 入口源码。
func ReadPackageEntrypoint(rootDir, extID, version, entrypoint string) (string, error) {
	if err := validateRelativeAssetPath(entrypoint); err != nil {
		return "", err
	}
	pkgDir, err := resolveSafePackageDir(rootDir, extID, version)
	if err != nil {
		return "", err
	}
	entryPath := filepath.Join(pkgDir, filepath.FromSlash(filepath.ToSlash(entrypoint)))
	info, err := os.Lstat(entryPath)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("entrypoint symlink rejected: %s", entrypoint)
	}
	realEntry, err := filepath.EvalSymlinks(entryPath)
	if err != nil {
		return "", err
	}
	if !isWithinDir(pkgDir, realEntry) {
		return "", fmt.Errorf("entrypoint escapes package root: %s", entrypoint)
	}
	data, err := readRegularFileBounded(realEntry, MaxPackageFileBytes)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ScanDirectory 遍历 rootDir 下所有 <id>/<version> 扩展包，仅发现不启用、不执行脚本。
func ScanDirectory(rootDir string) ([]ScannedPackage, []string, error) {
	packages := []ScannedPackage{}
	warnings := []string{}
	if strings.TrimSpace(rootDir) == "" {
		return packages, warnings, nil
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		if os.IsNotExist(err) {
			return packages, warnings, nil
		}
		return nil, nil, err
	}
	for _, idEntry := range entries {
		if !idEntry.IsDir() || idEntry.Type()&os.ModeSymlink != 0 {
			continue
		}
		extID := idEntry.Name()
		if !extensionIDPattern.MatchString(extID) {
			continue
		}
		verEntries, err := os.ReadDir(filepath.Join(rootDir, extID))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", extID, err))
			continue
		}
		for _, verEntry := range verEntries {
			if !verEntry.IsDir() || verEntry.Type()&os.ModeSymlink != 0 {
				continue
			}
			version := verEntry.Name()
			pkg, err := ScanPackageDir(rootDir, extID, version)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s/%s: %v", extID, version, err))
				continue
			}
			packages = append(packages, *pkg)
			packages[len(packages)-1].files = nil
		}
	}
	slices.SortFunc(packages, func(a, b ScannedPackage) int {
		if a.ID != b.ID {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.Version, b.Version)
	})
	return packages, warnings, nil
}
