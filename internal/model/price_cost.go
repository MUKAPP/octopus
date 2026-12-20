package model

import "time"

type PriceUsage struct {
	ChannelID int   `json:"channel_id"`
	Input     int64 `json:"input"`
	Output    int64 `json:"output"`
	Read      int64 `json:"cache_read"`
	Write     int64 `json:"cache_write"`
}

type PriceCost struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	Read   float64 `json:"cache_read"`
	Write  float64 `json:"cache_write"`
}

// Cost uses total prompt tokens, including cached reads and writes.
func (p LLMPrice) Cost(u PriceUsage) PriceCost {
	if u.Read < 0 || u.Write < 0 || u.Read > u.Input || u.Write > u.Input-u.Read {
		u.Read, u.Write = 0, 0
	}
	return PriceCost{Input: float64(u.Input-u.Read-u.Write) * p.Input * 1e-6, Output: float64(u.Output) * p.Output * 1e-6, Read: float64(u.Read) * p.CacheRead * 1e-6, Write: float64(u.Write) * p.CacheWrite * 1e-6}
}

type PriceChange struct {
	Name   string   `json:"name"`
	Before LLMPrice `json:"before"`
	After  LLMPrice `json:"after"`
}

// Only the most recent successful sync is retained.
type PriceSync struct {
	ID      int           `json:"-" gorm:"primaryKey;autoIncrement:false"`
	At      time.Time     `json:"at"`
	Fetched int           `json:"fetched"`
	Skipped int           `json:"skipped"`
	Missing int           `json:"missing"`
	Changes []PriceChange `json:"changes" gorm:"serializer:json;type:text"`
}
