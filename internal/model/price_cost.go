package model

import "time"

type PriceUsage struct {
	Write5m   int64 `json:"write_5m"`
	Write1h   int64 `json:"write_1h"`
	ChannelID int   `json:"channel_id"`
	Input     int64 `json:"input"`
	Output    int64 `json:"output"`
	Read      int64 `json:"cache_read"`
	Write     int64 `json:"cache_write"`
}

func (u PriceUsage) ValidDurations() bool {
	return u.Write >= 0 && u.Write5m >= 0 && u.Write1h >= 0 && u.Write5m <= u.Write && u.Write1h <= u.Write-u.Write5m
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
	// Invalid duration detail must not increase the total billed write count.
	write := float64(u.Write) * p.CacheWrite
	if p.Rules != nil && u.ValidDurations() && (u.Write5m != 0 || u.Write1h != 0) {
		short, long := p.CacheWrite, p.CacheWrite
		if p.Rules.Write5m != nil {
			short = *p.Rules.Write5m
		}
		if p.Rules.Write1h != nil {
			long = *p.Rules.Write1h
		}
		write = float64(u.Write-u.Write5m-u.Write1h)*p.CacheWrite + float64(u.Write5m)*short + float64(u.Write1h)*long
	}
	return PriceCost{
		Input:  float64(u.Input-u.Read-u.Write) * p.Input * 1e-6,
		Output: float64(u.Output) * p.Output * 1e-6,
		Read:   float64(u.Read) * p.CacheRead * 1e-6,
		Write:  write * 1e-6,
	}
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
