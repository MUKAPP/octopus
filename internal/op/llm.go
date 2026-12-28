package op

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/cache"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var priceWrites sync.Mutex
var llmModelCache = cache.New[string, model.LLMPrice](16)

func normalizeLLMName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func LLMList(ctx context.Context) ([]model.LLMInfo, error) {
	models := make([]model.LLMInfo, 0, llmModelCache.Len())
	for m, cost := range llmModelCache.GetAll() {
		models = append(models, model.LLMInfo{
			Name:     m,
			LLMPrice: cost,
		})
	}
	return models, nil
}

// LLMQuotePrice 优先用本地价格，其次用预设，作为扩展报价的输入和失败时的回退值。
func LLMQuotePrice(ctx context.Context, modelName string, preset func(string) *model.LLMPrice) (model.LLMPrice, bool, error) {
	mgr := extension.DefaultManager()
	return LLMQuotePriceWithSnapshot(ctx, modelName, preset, mgr, mgr.Snapshot())
}

// LLMQuotePriceWithSnapshot 使用请求指定的扩展版本，默认价格的来源和回退顺序不变。
func LLMQuotePriceWithSnapshot(ctx context.Context, modelName string, preset func(string) *model.LLMPrice, mgr *extension.Manager, snap *extension.Snapshot) (model.LLMPrice, bool, error) {
	normalized := normalizeLLMName(modelName)
	if normalized == "" {
		return model.LLMPrice{}, false, nil
	}
	defaultPrice, found := llmModelCache.Get(normalized)
	if !found && preset != nil {
		if p := preset(normalized); p != nil {
			defaultPrice, found = *p, true
		}
	}
	if mgr != nil {
		// 渠道自动创建的未定价占位行不能作为扩展部分报价的继承来源。
		res, err := mgr.InvokeModelPriceQuoteWithSnapshot(ctx, snap, extension.ModelPriceQuoteInput{
			ModelName:    normalized,
			DefaultFound: found && defaultPrice.PriceSource != model.PriceMissing,
			DefaultPrice: defaultPrice,
		})
		if err != nil {
			return defaultPrice, found, err
		}
		if res != nil && res.Found {
			return res.Price, true, nil
		}
	}
	return defaultPrice, found, nil
}

func LLMUpdate(llmInfo model.LLMInfo, ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	llmInfo.Name = normalizeLLMName(llmInfo.Name)
	if llmInfo.Name == "" {
		return fmt.Errorf("model name is required")
	}
	if err := llmInfo.LLMPrice.Validate(); err != nil {
		return err
	}
	if _, ok := llmModelCache.Get(llmInfo.Name); !ok {
		return fmt.Errorf("model not found")
	}
	if err := db.GetDB().WithContext(ctx).Save(&llmInfo).Error; err != nil {
		return err
	}
	llmModelCache.Set(llmInfo.Name, llmInfo.LLMPrice)
	publishDomainEvent(extension.EventModelUpdated, map[string]any{"model": llmInfo.Name, "action": "updated"})
	return nil
}

func LLMDelete(modelName string, ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	modelName = normalizeLLMName(modelName)
	if modelName == "" {
		return fmt.Errorf("model name is required")
	}
	if _, ok := llmModelCache.Get(modelName); !ok {
		return fmt.Errorf("model not found")
	}
	channelModels, err := ChannelLLMList(ctx)
	if err != nil {
		return err
	}
	for _, channelModel := range channelModels {
		if normalizeLLMName(channelModel.Name) == modelName {
			return fmt.Errorf("model is referenced by channel")
		}
	}
	if err := db.GetDB().WithContext(ctx).Delete(&model.LLMInfo{Name: modelName}).Error; err != nil {
		return err
	}
	llmModelCache.Del(modelName)
	publishDomainEvent(extension.EventModelDeleted, map[string]any{"model": modelName, "action": "deleted"})
	return nil
}

func LLMBatchDelete(modelNames []string, ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	if len(modelNames) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(modelNames))
	normalizedNames := make([]string, 0, len(modelNames))
	for _, modelName := range modelNames {
		modelName = normalizeLLMName(modelName)
		if modelName == "" {
			continue
		}
		if _, ok := seen[modelName]; ok {
			continue
		}
		seen[modelName] = struct{}{}
		normalizedNames = append(normalizedNames, modelName)
	}
	if len(normalizedNames) == 0 {
		return nil
	}
	if err := db.GetDB().WithContext(ctx).Where("name IN ?", normalizedNames).Delete(&model.LLMInfo{}).Error; err != nil {
		return err
	}
	llmModelCache.Del(normalizedNames...)
	publishDomainEvent(extension.EventModelDeleted, map[string]any{"models": normalizedNames, "count": len(normalizedNames), "action": "batch_deleted"})
	return nil
}

func LLMCleanupGhosts(ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	channelModels, err := ChannelLLMList(ctx)
	if err != nil {
		return err
	}
	referencedModelNames := make(map[string]struct{}, len(channelModels))
	for _, channelModel := range channelModels {
		if name := normalizeLLMName(channelModel.Name); name != "" {
			referencedModelNames[name] = struct{}{}
		}
	}

	ghostModelNames := make([]string, 0)
	for modelName, modelPrice := range llmModelCache.GetAll() {
		if _, ok := referencedModelNames[normalizeLLMName(modelName)]; ok {
			continue
		}
		// Keep manually assigned or otherwise priced entries even when their
		// model is no longer referenced by a channel.
		if modelPrice.Source() != model.PriceMissing || modelPrice.Input != 0 || modelPrice.Output != 0 || modelPrice.CacheRead != 0 || modelPrice.CacheWrite != 0 || modelPrice.PriceSchedule != nil || modelPrice.Rules != nil {
			continue
		}
		ghostModelNames = append(ghostModelNames, modelName)
	}
	if len(ghostModelNames) == 0 {
		return nil
	}
	if err := db.GetDB().WithContext(ctx).Where("name IN ?", ghostModelNames).Delete(&model.LLMInfo{}).Error; err != nil {
		return err
	}
	llmModelCache.Del(ghostModelNames...)
	publishDomainEvent(extension.EventModelDeleted, map[string]any{"models": ghostModelNames, "count": len(ghostModelNames), "action": "cleanup_ghosts"})
	return nil
}

func LLMCreate(llmInfo model.LLMInfo, ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	llmInfo.Name = normalizeLLMName(llmInfo.Name)
	if llmInfo.Name == "" {
		return fmt.Errorf("model name is required")
	}
	if err := llmInfo.LLMPrice.Validate(); err != nil {
		return err
	}
	if _, ok := llmModelCache.Get(llmInfo.Name); ok {
		return fmt.Errorf("model already exists")
	}
	if err := db.GetDB().WithContext(ctx).Create(&llmInfo).Error; err != nil {
		return err
	}
	llmModelCache.Set(llmInfo.Name, llmInfo.LLMPrice)
	publishDomainEvent(extension.EventModelUpdated, map[string]any{"model": llmInfo.Name, "action": "created"})
	return nil
}

func LLMBatchCreate(llmInfos []model.LLMInfo, ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	if len(llmInfos) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(llmInfos))
	newLLMInfos := make([]model.LLMInfo, 0, len(llmInfos))
	for _, llmInfo := range llmInfos {
		llmInfo.Name = normalizeLLMName(llmInfo.Name)
		if llmInfo.Name == "" {
			continue
		}
		if _, ok := seen[llmInfo.Name]; ok {
			continue
		}
		if _, ok := llmModelCache.Get(llmInfo.Name); ok {
			continue
		}
		if err := llmInfo.LLMPrice.Validate(); err != nil {
			return fmt.Errorf("model %s: %w", llmInfo.Name, err)
		}
		seen[llmInfo.Name] = struct{}{}
		newLLMInfos = append(newLLMInfos, llmInfo)
	}
	if len(newLLMInfos) == 0 {
		return nil
	}
	if err := db.GetDB().WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&newLLMInfos).Error; err != nil {
		return err
	}
	names := make([]string, len(newLLMInfos))
	for i, llmInfo := range newLLMInfos {
		names[i] = llmInfo.Name
	}
	var savedLLMInfos []model.LLMInfo
	if err := db.GetDB().WithContext(ctx).Where("name IN ?", names).Find(&savedLLMInfos).Error; err != nil {
		return err
	}
	for _, llmInfo := range savedLLMInfos {
		llmModelCache.Set(normalizeLLMName(llmInfo.Name), llmInfo.LLMPrice)
	}
	if len(savedLLMInfos) > 0 {
		createdNames := make([]string, 0, len(savedLLMInfos))
		for _, llmInfo := range savedLLMInfos {
			createdNames = append(createdNames, normalizeLLMName(llmInfo.Name))
		}
		publishDomainEvent(extension.EventModelUpdated, map[string]any{"models": createdNames, "count": len(createdNames), "action": "batch_created"})
	}
	return nil
}

func LLMBatchSave(llmInfos []model.LLMInfo, ctx context.Context) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	if len(llmInfos) == 0 {
		return nil
	}
	return savePrices(llmInfos, ctx, nil)
}

func savePrices(llmInfos []model.LLMInfo, ctx context.Context, report *model.PriceSync) error {
	normalized := make([]model.LLMInfo, 0, len(llmInfos))
	seen := make(map[string]struct{}, len(llmInfos))
	for _, llmInfo := range llmInfos {
		llmInfo.Name = normalizeLLMName(llmInfo.Name)
		if llmInfo.Name == "" {
			continue
		}
		if _, ok := seen[llmInfo.Name]; ok {
			return fmt.Errorf("duplicate model name: %s", llmInfo.Name)
		}
		if err := llmInfo.LLMPrice.Validate(); err != nil {
			return fmt.Errorf("model %s: %w", llmInfo.Name, err)
		}
		seen[llmInfo.Name] = struct{}{}
		normalized = append(normalized, llmInfo)
	}
	if len(normalized) == 0 && report == nil {
		return nil
	}
	if err := db.GetDB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(normalized) > 0 {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(&normalized, 100).Error; err != nil {
				return err
			}
		}
		if report != nil {
			return tx.Save(report).Error
		}
		return nil
	}); err != nil {
		return err
	}
	for _, llmInfo := range normalized {
		llmModelCache.Set(llmInfo.Name, llmInfo.LLMPrice)
	}
	if len(normalized) > 0 {
		publishDomainEvent(extension.EventModelUpdated, map[string]any{"count": len(normalized), "action": "saved"})
	}
	return nil
}

func LLMGet(name string) (model.LLMPrice, error) {
	price, ok := llmModelCache.Get(normalizeLLMName(name))
	if !ok {
		return model.LLMPrice{}, fmt.Errorf("model not found")
	}
	return price, nil
}

func llmRefreshCache(ctx context.Context) error {
	models := []model.LLMInfo{}
	if err := db.GetDB().WithContext(ctx).Find(&models).Error; err != nil {
		return err
	}
	for _, llmInfo := range models {
		if name := normalizeLLMName(llmInfo.Name); name != "" {
			llmModelCache.Set(name, llmInfo.LLMPrice)
		}
	}
	return nil
}

// RefreshPrices serializes the read/modify/write with edits and channel cleanup.
func RefreshPrices(ctx context.Context, lookup func(string) *model.LLMPrice, report *model.PriceSync) (int, error) {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	var changes []model.LLMInfo
	for name, old := range llmModelCache.GetAll() {
		if old.PriceSource != model.PriceAuto && old.PriceSource != model.PriceMissing {
			if report != nil {
				if old.Source() == model.PriceMissing {
					report.Missing++
				} else {
					report.Skipped++
				}
			}
			continue
		}
		next := lookup(name)
		if next == nil {
			if report != nil {
				report.Missing++
			}
			continue
		}
		next.PriceSource = model.PriceAuto
		next.PriceSchedule = old.PriceSchedule
		next.Rules = old.Rules
		if *next != old {
			if report != nil {
				before, after := old, *next
				before.Rules, after.Rules = nil, nil
				before.PriceSchedule = nil
				after.PriceSchedule = nil
				report.Changes = append(report.Changes, model.PriceChange{Name: name, Before: before, After: after})
			}
			changes = append(changes, model.LLMInfo{Name: name, LLMPrice: *next})
		}
	}
	return len(changes), savePrices(changes, ctx, report)
}
