package op

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/conf"
	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/extension/conversation"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/cache"
	"gorm.io/gorm"
)

var settingCache = cache.New[model.SettingKey, string](16)

func SettingList(ctx context.Context) ([]model.Setting, error) {
	settings := make([]model.Setting, 0, settingCache.Len())
	for key, value := range settingCache.GetAll() {
		settings = append(settings, model.Setting{
			Key:   key,
			Value: value,
		})
	}
	return settings, nil
}

func SettingGetString(key model.SettingKey) (string, error) {
	setting, ok := settingCache.Get(key)
	if !ok {
		return "", fmt.Errorf("setting not found")
	}
	return setting, nil
}

func SettingSetString(key model.SettingKey, value string) error {
	valueCache, ok := settingCache.Get(key)
	if !ok {
		return fmt.Errorf("setting not found")
	}
	if valueCache == value {
		return nil
	}
	result := db.GetDB().Model(&model.Setting{Key: key}).Update("Value", value)
	if result.Error != nil {
		return fmt.Errorf("failed to set setting: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("failed to set setting, key not found")
	}
	settingCache.Set(key, value)
	if key == model.SettingKeyExtensionClientProfile {
		SyncExtensionClientProfile()
	}
	publishDomainEvent(extension.EventSettingUpdated, map[string]any{"key": string(key)})
	return nil
}

func SettingGetInt(key model.SettingKey) (int, error) {
	setting, ok := settingCache.Get(key)
	if !ok {
		return 0, fmt.Errorf("setting not found")
	}
	return strconv.Atoi(setting)
}

func SettingGetBool(key model.SettingKey) (bool, error) {
	setting, ok := settingCache.Get(key)
	if !ok {
		return false, fmt.Errorf("setting not found")
	}
	return strconv.ParseBool(setting)
}

func SettingSetInt(key model.SettingKey, value int) error {
	valueCache, ok := settingCache.Get(key)
	if !ok {
		return fmt.Errorf("setting not found")
	}
	valueCacheNum, err := strconv.Atoi(valueCache)
	if err != nil {
		return fmt.Errorf("failed to set setting: %w", err)
	}
	if valueCacheNum == value {
		return nil
	}
	result := db.GetDB().Model(&model.Setting{Key: key}).Update("Value", value)
	if result.Error != nil {
		return fmt.Errorf("failed to set setting: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("failed to set setting, key not found")
	}
	settingCache.Set(key, strconv.Itoa(value))
	publishDomainEvent(extension.EventSettingUpdated, map[string]any{"key": string(key)})
	return nil
}

func settingRefreshCache(ctx context.Context) error {
	db := db.GetDB().WithContext(ctx)

	var settings []model.Setting
	if err := db.Find(&settings).Error; err != nil {
		return fmt.Errorf("failed to get settings: %w", err)
	}

	existingKeys := make(map[model.SettingKey]bool)
	for _, setting := range settings {
		existingKeys[setting.Key] = true
	}

	defaultSettings := model.DefaultSettings()
	missingSettings := make([]model.Setting, 0, len(defaultSettings))

	for _, defaultSetting := range defaultSettings {
		if !existingKeys[defaultSetting.Key] {
			missingSettings = append(missingSettings, defaultSetting)
		}
	}

	if len(missingSettings) > 0 {
		if err := db.CreateInBatches(missingSettings, len(missingSettings)).Error; err != nil {
			return fmt.Errorf("failed to create missing settings: %w", err)
		}
		settings = append(settings, missingSettings...)
	}
	for _, setting := range settings {
		settingCache.Set(setting.Key, setting.Value)
	}
	SyncExtensionClientProfile()
	return nil
}

// SyncExtensionClientProfile 从配置与数据库设置同步加载默认的会话客户端分析配置。
func SyncExtensionClientProfile() {
	cfg := conf.AppConfig.Extensions.ClientProfile
	rawSetting, err := SettingGetString(model.SettingKeyExtensionClientProfile)
	if err != nil {
		rawSetting = ""
	}
	trimmedSetting := strings.TrimSpace(rawSetting)

	hasCfg := len(cfg.ExactAutoUserTexts) > 0 || len(cfg.AutoUserWrapperTags) > 0 || len(cfg.TrustedSourceKeys) > 0
	if !hasCfg && trimmedSetting == "" {
		conversation.SetDefaultClientProfile(nil)
		return
	}

	profile := conversation.BuiltInClientProfile()
	if len(cfg.ExactAutoUserTexts) > 0 {
		profile.ExactAutoUserTexts = append([]string(nil), cfg.ExactAutoUserTexts...)
	}
	if len(cfg.AutoUserWrapperTags) > 0 {
		profile.AutoUserWrapperTags = append([]string(nil), cfg.AutoUserWrapperTags...)
	}
	if len(cfg.TrustedSourceKeys) > 0 {
		profile.TrustedSourceKeys = append([]string(nil), cfg.TrustedSourceKeys...)
	}

	if trimmedSetting != "" {
		var parsed struct {
			ExactAutoUserTexts  *[]string `json:"exactAutoUserTexts"`
			AutoUserWrapperTags *[]string `json:"autoUserWrapperTags"`
			TrustedSourceKeys   *[]string `json:"trustedSourceKeys"`
		}
		if err := json.Unmarshal([]byte(trimmedSetting), &parsed); err == nil {
			if parsed.ExactAutoUserTexts != nil {
				profile.ExactAutoUserTexts = append([]string(nil), (*parsed.ExactAutoUserTexts)...)
			}
			if parsed.AutoUserWrapperTags != nil {
				profile.AutoUserWrapperTags = append([]string(nil), (*parsed.AutoUserWrapperTags)...)
			}
			if parsed.TrustedSourceKeys != nil {
				profile.TrustedSourceKeys = append([]string(nil), (*parsed.TrustedSourceKeys)...)
			}
		}
	}

	conversation.SetDefaultClientProfile(profile)
}

func resourceTransaction(ctx context.Context, changesGeneration bool, apply func(*gorm.DB) error) error {
	if mgr := extension.DefaultManager(); changesGeneration && mgr != nil {
		return mgr.WriteResourceChange(ctx, apply)
	}
	return db.GetDB().WithContext(ctx).Transaction(apply)
}

func publishDomainEvent(name string, payload map[string]any) {
	if mgr := extension.DefaultManager(); mgr != nil {
		mgr.PublishEvent(extension.DomainEvent{
			Name:    name,
			Payload: payload,
		})
	}
}

// NotifyExtensionAsync 异步调用 notify.dispatch 业务扩展点（仅在存在活跃覆盖时派发，fail-open 且脱敏）。
func NotifyExtensionAsync(eventType, severity, title, summary string, metadata map[string]any) {
	mgr := extension.DefaultManager()
	if mgr == nil {
		return
	}
	hasOverride := false
	for _, p := range mgr.ListProviders() {
		if p.Point == extension.ProviderNotifyDispatch && p.Overridden {
			hasOverride = true
			break
		}
	}
	if !hasOverride {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = mgr.InvokeNotifyDispatch(ctx, extension.NotifyDispatchInput{
			EventType: eventType,
			Severity:  severity,
			Title:     title,
			Summary:   summary,
			Metadata:  metadata,
		})
	}()
}
