package op

import (
	"context"
	"fmt"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/cache"
	"github.com/bestruirui/octopus/internal/utils/snowflake"
	"gorm.io/gorm"
)

var apiKeyCache = cache.New[int, model.APIKey](16)
var apiKeyIDMap = cache.New[string, int](16)

func apiKeyEventPayload(k *model.APIKey) map[string]any {
	if k == nil {
		return nil
	}
	return map[string]any{
		"apiKeyId": k.ID,
		"name":     k.Name,
		"enabled":  k.Enabled,
	}
}

func APIKeyCreate(key *model.APIKey, ctx context.Context) error {
	if key.Generation <= 0 {
		key.Generation = snowflake.GenerateID()
	}
	if err := resourceTransaction(ctx, true, func(tx *gorm.DB) error {
		return tx.Create(key).Error
	}); err != nil {
		return fmt.Errorf("failed to create API key: %w", err)
	}
	apiKeyPublish(*key)
	apiKeyIDMap.Set(key.APIKey, key.ID)
	publishDomainEvent(extension.EventAPIKeyCreated, apiKeyEventPayload(key))
	return nil
}

func APIKeyUpdate(key *model.APIKey, ctx context.Context) error {
	existing, ok := apiKeyCache.Get(key.ID)
	if !ok {
		return fmt.Errorf("API key not found")
	}
	if key.APIKey == "" {
		key.APIKey = existing.APIKey
	}
	if key.Generation <= 0 {
		if existing.Generation > 0 {
			key.Generation = existing.Generation
		} else {
			key.Generation = snowflake.GenerateID()
		}
	}
	if err := resourceTransaction(ctx, key.Generation != existing.Generation, func(tx *gorm.DB) error {
		return tx.Save(key).Error
	}); err != nil {
		return fmt.Errorf("failed to update API key: %w", err)
	}
	if key.APIKey != existing.APIKey {
		apiKeyIDMap.Del(existing.APIKey)
		apiKeyIDMap.Set(key.APIKey, key.ID)
	}
	apiKeyPublish(*key)
	publishDomainEvent(extension.EventAPIKeyUpdated, apiKeyEventPayload(key))
	return nil
}

func APIKeyList(ctx context.Context) ([]model.APIKey, error) {
	keys := make([]model.APIKey, 0, apiKeyCache.Len())
	for _, apiKey := range apiKeyCache.GetAll() {
		keys = append(keys, apiKey)
	}
	return keys, nil
}

func APIKeyGet(id int, ctx context.Context) (model.APIKey, error) {
	apiKey, ok := apiKeyCache.Get(id)
	if !ok {
		return model.APIKey{}, fmt.Errorf("API key not found")
	}
	return apiKey, nil
}

func APIKeyGetByAPIKey(apiKey string, ctx context.Context) (model.APIKey, error) {
	id, ok := apiKeyIDMap.Get(apiKey)
	if !ok {
		return model.APIKey{}, fmt.Errorf("API key not found")
	}
	return APIKeyGet(id, ctx)
}

func APIKeyDelete(id int, ctx context.Context) error {
	existing, hasExisting := apiKeyCache.Get(id)
	k := model.APIKey{
		ID: id,
	}
	if err := StatsAPIKeyDel(id); err != nil {
		return fmt.Errorf("failed to delete stats API key: %v", err)
	}
	if err := resourceTransaction(ctx, true, func(tx *gorm.DB) error {
		result := tx.Delete(&k)
		if result.Error != nil {
			return fmt.Errorf("failed to delete API key: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("API key not found")
		}
		return nil
	}); err != nil {
		return err
	}
	apiKeyForget(k.ID)
	if hasExisting {
		apiKeyIDMap.Del(existing.APIKey)
		publishDomainEvent(extension.EventAPIKeyDeleted, apiKeyEventPayload(&existing))
	} else {
		apiKeyIDMap.Del(k.APIKey)
		publishDomainEvent(extension.EventAPIKeyDeleted, map[string]any{"apiKeyId": id})
	}
	return nil
}

func apiKeyRefreshCache(ctx context.Context) error {
	apiKeys := []model.APIKey{}
	if err := db.GetDB().WithContext(ctx).Find(&apiKeys).Error; err != nil {
		return err
	}
	for _, apiKey := range apiKeys {
		apiKeyPublish(apiKey)
		apiKeyIDMap.Set(apiKey.APIKey, apiKey.ID)
	}
	return nil
}
