package op

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
)

func LastPriceSync(ctx context.Context) (model.PriceSync, error) {
	var report model.PriceSync
	err := db.GetDB().WithContext(ctx).Where("id = ?", 1).Find(&report).Error
	return report, err
}

// ApplyPriceChanges rejects a stale preview rather than overwriting newer edits.
func ApplyPriceChanges(ctx context.Context, changes []model.PriceChange, cleanup bool) error {
	priceWrites.Lock()
	defer priceWrites.Unlock()
	referenced := map[string]bool{}
	if cleanup {
		channels, err := ChannelLLMList(ctx)
		if err != nil {
			return err
		}
		for _, c := range channels {
			referenced[normalizeLLMName(c.Name)] = true
		}
	}
	var remove []string
	rows := make([]model.LLMInfo, 0, len(changes))
	for _, change := range changes {
		name := normalizeLLMName(change.Name)
		old, ok := llmModelCache.Get(name)
		old.PriceSource = old.Source()
		// Match the wire representation: empty and omitted weekday arrays both mean daily.
		before, err := json.Marshal(change.Before)
		if err != nil {
			return err
		}
		current, err := json.Marshal(old)
		if err != nil {
			return err
		}
		if !ok || !bytes.Equal(before, current) {
			return fmt.Errorf("price changed: %s", name)
		}
		if cleanup {
			if referenced[name] || old.PriceSource != model.PriceMissing || old.PriceSchedule != nil || old.Rules != nil || old.Input != 0 || old.Output != 0 || old.CacheRead != 0 || old.CacheWrite != 0 {
				return fmt.Errorf("cannot remove %s", name)
			}
			remove = append(remove, name)
			continue
		}
		rows = append(rows, model.LLMInfo{Name: name, LLMPrice: change.After})
	}
	if len(remove) > 0 {
		if err := db.GetDB().WithContext(ctx).Where("name IN ?", remove).Delete(&model.LLMInfo{}).Error; err != nil {
			return err
		}
		llmModelCache.Del(remove...)
		return nil
	}
	return savePrices(rows, ctx, nil)
}
