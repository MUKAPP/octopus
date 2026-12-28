package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/helper"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/utils/diff"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/bestruirui/octopus/internal/utils/xstrings"
)

var lastSyncModelsTime = time.Now()

// SyncModelsTask 同步模型任务
func SyncModelsTask() {
	if err := SyncModels(context.Background()); err != nil {
		log.Warnf("sync models task skipped: %v", err)
	}
}

// SyncModels 统一检查业务停用状态后才进入内置同步；不影响已经开始的同步。
func SyncModels(parent context.Context) error {
	if err := extension.DefaultManager().CheckModelSync(); err != nil {
		return err
	}
	syncModels(parent)
	return nil
}

func syncModels(parent context.Context) {
	log.Debugf("sync models task started")
	startTime := time.Now()
	defer func() {
		log.Debugf("sync models task finished, sync time: %s", time.Since(startTime))
	}()
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	channels, err := op.ChannelList(ctx)
	if err != nil {
		log.Errorf("failed to list channels: %v", err)
		return
	}
	totalNewModels := make([]string, 0, 128)
	seenTotalNewModels := make(map[string]struct{}, 128)
	for _, channel := range channels {
		if !channel.AutoSync {
			continue
		}
		syncChannelRateMultiplier(ctx, &channel)
		oldModels := xstrings.SplitTrimCompact(",", channel.Model)
		fetchModels, err := helper.FetchModels(ctx, channel)
		if err != nil {
			log.Warnf("渠道 %s 获取模型失败，跳过本次同步：%v", channel.Name, err)
			op.NotifyExtensionAsync(
				"channel.sync_failed",
				"warning",
				"Channel model sync failed",
				fmt.Sprintf("Channel %s (#%d) failed to fetch models", channel.Name, channel.ID),
				map[string]any{
					"channelId": channel.ID,
					"name":      channel.Name,
					"type":      string(channel.Type),
				},
			)
			totalNewModels = appendUniqueModelNames(totalNewModels, oldModels, seenTotalNewModels)
			continue
		}
		fetchModels = helper.ApplyModelDiscover(ctx, channel, fetchModels)
		newModels, shouldUpdate := selectModelsForSync(oldModels, fetchModels)
		if !shouldUpdate {
			log.Warnf("渠道 %s 未返回任何模型，跳过本次同步", channel.Name)
			totalNewModels = appendUniqueModelNames(totalNewModels, oldModels, seenTotalNewModels)
			continue
		}
		totalNewModels = appendUniqueModelNames(totalNewModels, newModels, seenTotalNewModels)
		deletedModels, addedModels := diff.Diff(oldModels, newModels)
		if len(deletedModels) > 0 || len(addedModels) > 0 {
			fetchModelStr := strings.Join(newModels, ",")
			updated, err := op.ChannelUpdate(&model.ChannelUpdateRequest{
				ID:    channel.ID,
				Model: &fetchModelStr,
			}, ctx)
			if err != nil {
				log.Errorf("failed to update channel %s: %v", channel.Name, err)
				continue
			}
			channel = *updated
		}
		// 批量删除消失的模型对应的 GroupItem
		if len(deletedModels) > 0 {
			log.Infof("deleted channel %s models: %v", channel.Name, deletedModels)
			keys := make([]model.GroupIDAndLLMName, len(deletedModels))
			for i, m := range deletedModels {
				keys[i] = model.GroupIDAndLLMName{ChannelID: channel.ID, ModelName: m}
			}
			if err := op.GroupItemBatchDelByChannelAndModels(keys, ctx); err != nil {
				log.Errorf("failed to batch delete group items for channel %s: %v", channel.Name, err)
			}
		}

		// 自动分组
		if len(newModels) > 0 {
			helper.ChannelAutoGroup(&channel, ctx)
		}
	}
	llmPrice, err := op.LLMList(ctx)
	if err != nil {
		log.Errorf("failed to list models price: %v", err)
		return
	}
	llmPriceNames := make([]string, 0, len(llmPrice))
	for _, price := range llmPrice {
		llmPriceNames = append(llmPriceNames, price.Name)
	}

	deletedNorm, addedNorm := diff.Diff(llmPriceNames, totalNewModels)
	if len(deletedNorm) > 0 {
		if err := helper.LLMPriceDeleteFromDBWithNoPrice(deletedNorm, ctx); err != nil {
			log.Errorf("failed to batch delete models price: %v", err)
		}
	}
	if len(addedNorm) > 0 {
		if err := helper.LLMPriceAddToDB(addedNorm, ctx); err != nil {
			log.Errorf("failed to add models price: %v", err)
		}
	}
	lastSyncModelsTime = time.Now()
}

func syncChannelRateMultiplier(ctx context.Context, channel *model.Channel) {
	rateMultiplier, err := helper.FetchRateMultiplier(ctx, *channel)
	if errors.Is(err, helper.ErrRateMultiplierUnsupported) {
		return
	}
	if err != nil {
		log.Warnf("渠道 %s 获取倍率失败，保留原倍率：%v", channel.Name, err)
		return
	}
	if rateMultiplier == channel.RateMultiplier && channel.RateMultiplierAutoSynced {
		return
	}
	autoSynced := true
	updated, err := op.ChannelUpdate(&model.ChannelUpdateRequest{
		ID:                       channel.ID,
		RateMultiplier:           &rateMultiplier,
		RateMultiplierAutoSynced: &autoSynced,
	}, ctx)
	if err != nil {
		log.Errorf("渠道 %s 更新倍率失败：%v", channel.Name, err)
		return
	}
	channel.RateMultiplier = updated.RateMultiplier
	channel.RateMultiplierAutoSynced = updated.RateMultiplierAutoSynced
	log.Infof("渠道 %s 倍率已自动更新为 %g", channel.Name, rateMultiplier)
}

func selectModelsForSync(oldModels, fetchedModels []string) ([]string, bool) {
	newModels := xstrings.TrimCompact(fetchedModels)
	if len(newModels) == 0 {
		return oldModels, false
	}
	return newModels, true
}

func appendUniqueModelNames(target, models []string, seen map[string]struct{}) []string {
	for _, name := range models {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		target = append(target, name)
	}
	return target
}

func GetLastSyncModelsTime() time.Time {
	return lastSyncModelsTime
}
