package model

import (
	"fmt"
	"math"
	"time"
)

// Rates are USD per million tokens, without any nested pricing rules.
type Rates struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

func (r Rates) apply(p LLMPrice) LLMPrice {
	p.Input, p.Output, p.CacheRead, p.CacheWrite = r.Input, r.Output, r.CacheRead, r.CacheWrite
	return p
}

type ContextTier struct {
	Above int64 `json:"above"`
	Rates
}

type ChannelRate struct {
	ChannelID int `json:"channel_id"`
	Rates
}

// Exchange stores the editor's display unit. API rates and billed costs remain USD.
type Exchange struct {
	Code   string  `json:"code"`
	PerUSD float64 `json:"per_usd"`
}

type PriceRules struct {
	Exchange *Exchange     `json:"exchange,omitempty"`
	Write5m  *float64      `json:"write_5m,omitempty"`
	Write1h  *float64      `json:"write_1h,omitempty"`
	Channels []ChannelRate `json:"channels,omitempty"`
	Tiers    []ContextTier `json:"tiers,omitempty"`
}

func (r *PriceRules) validate(base LLMPrice) error {
	base.Rules = nil
	if fx := r.Exchange; fx != nil {
		switch fx.Code {
		case "CNY", "EUR", "GBP", "JPY", "HKD", "TWD", "KRW", "SGD", "CAD", "AUD", "INR":
		default:
			return fmt.Errorf("unsupported price currency")
		}
		if fx.PerUSD <= 0 || math.IsNaN(fx.PerUSD) || math.IsInf(fx.PerUSD, 0) {
			return fmt.Errorf("invalid conversion rate")
		}
	}
	for _, rate := range []*float64{r.Write5m, r.Write1h} {
		if rate != nil && (*rate < 0 || math.IsNaN(*rate) || math.IsInf(*rate, 0)) {
			return fmt.Errorf("invalid cache duration rate")
		}
	}
	seen := make(map[int]bool)
	for _, channel := range r.Channels {
		if channel.ChannelID <= 0 || seen[channel.ChannelID] {
			return fmt.Errorf("channel IDs must be positive and unique")
		}
		seen[channel.ChannelID] = true
		if err := channel.apply(base).Validate(); err != nil {
			return err
		}
	}
	var last int64
	for _, tier := range r.Tiers {
		if tier.Above <= last {
			return fmt.Errorf("context thresholds must be positive and strictly increasing")
		}
		if err := tier.apply(base).Validate(); err != nil {
			return err
		}
		last = tier.Above
	}
	return nil
}

type Quote struct {
	ChannelID int       `json:"channel_id"`
	Cost      PriceCost `json:"cost"`
	Base      PriceCost `json:"base"`
	Rule      int       `json:"rule"`
	Above     int64     `json:"above"`
	Source    string    `json:"source"`
}

// Quote selects a single tier for the entire request before applying the schedule.
func (p LLMPrice) Quote(at time.Time, u PriceUsage) Quote {
	q := Quote{Source: p.Source()}
	if p.Rules != nil {
		for _, tier := range p.Rules.Tiers {
			if u.Input <= tier.Above {
				break
			}
			p = tier.apply(p)
			q.Above = tier.Above
		}
		// A channel contract overrides the entire global base/tier table.
		for _, channel := range p.Rules.Channels {
			if channel.ChannelID == u.ChannelID {
				p = channel.apply(p)
				q.ChannelID = u.ChannelID
				q.Above = 0
				break
			}
		}
	}
	active, rule := p.Resolve(at)
	q.Rule = rule
	active.Rules = p.Rules
	q.Cost = active.Cost(u)
	q.Base = p.Cost(u)
	return q
}
