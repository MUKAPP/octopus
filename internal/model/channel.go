package model

import (
	"time"

	"github.com/bestruirui/octopus/internal/utils/snowflake"
	"github.com/looplj/axonhub/llm"
	"gorm.io/gorm"
)

type AutoGroupType int

const (
	AutoGroupTypeNone  AutoGroupType = 0 //不自动分组
	AutoGroupTypeFuzzy AutoGroupType = 1 //模糊匹配
	AutoGroupTypeExact AutoGroupType = 2 //准确匹配
	AutoGroupTypeRegex AutoGroupType = 3 //正则匹配
)

const (
	ChannelTypeDoubao    llm.APIFormat = "doubao"
	ChannelTypeAnyRouter llm.APIFormat = "anyrouter"
)

type Channel struct {
	ID                       int                            `json:"id" gorm:"primaryKey"`
	Name                     string                         `json:"name" gorm:"unique;not null"`
	Type                     llm.APIFormat                  `json:"type"`
	Enabled                  bool                           `json:"enabled" gorm:"default:true"`
	BaseUrls                 []BaseUrl                      `json:"base_urls" gorm:"serializer:json"`
	Keys                     []ChannelKey                   `json:"keys" gorm:"foreignKey:ChannelID"`
	Model                    string                         `json:"model"`
	CustomModel              string                         `json:"custom_model"`
	Proxy                    bool                           `json:"proxy" gorm:"default:false"`
	AutoSync                 bool                           `json:"auto_sync" gorm:"default:false"`
	RateMultiplier           float64                        `json:"rate_multiplier" gorm:"default:1"`
	RateMultiplierAutoSynced bool                           `json:"rate_multiplier_auto_synced" gorm:"default:false"`
	Priority                 int                            `json:"priority" gorm:"default:0"`
	AutoGroup                AutoGroupType                  `json:"auto_group" gorm:"default:0"`
	CustomHeader             []CustomHeader                 `json:"custom_header" gorm:"serializer:json"`
	ParamOverride            *string                        `json:"param_override"`
	ParamAppend              *string                        `json:"param_append"`
	ChannelProxy             *string                        `json:"channel_proxy"`
	Stats                    *StatsChannel                  `json:"stats,omitempty" gorm:"foreignKey:ChannelID"`
	MatchRegex               *string                        `json:"match_regex"`
	Generation               int64                          `json:"generation" gorm:"not null;default:1"`
	ExtensionBindings        []ChannelExtensionBindingInput `json:"extension_bindings,omitempty" gorm:"-"`
}

func (c *Channel) BeforeCreate(tx *gorm.DB) error {
	if c.Generation <= 0 {
		c.Generation = snowflake.GenerateID()
	}
	return nil
}

// ChannelExtensionBindingInput 是随渠道原子创建或更新的保护绑定，作用域由宿主填入。
type ChannelExtensionBindingInput struct {
	ID                 int64  `json:"id,omitempty"`
	BindingRevision    int64  `json:"binding_revision,omitempty"`
	Action             string `json:"action,omitempty"`
	ExtensionID        string `json:"extension_id"`
	ExpectedRevision   *int64 `json:"expected_revision"`
	Enabled            bool   `json:"enabled"`
	Required           bool   `json:"required"`
	Mode               string `json:"mode"`
	OnMismatch         string `json:"on_mismatch"`
	ConfigOverrideJSON string `json:"config_override_json,omitempty"`
	QuotaJSON          string `json:"quota_json,omitempty"`
}

type BaseUrl struct {
	URL   string `json:"url"`
	Delay int    `json:"delay"`
}

type CustomHeader struct {
	HeaderKey   string `json:"header_key"`
	HeaderValue string `json:"header_value"`
}

type ChannelKey struct {
	ID               int     `json:"id" gorm:"primaryKey"`
	ChannelID        int     `json:"channel_id"`
	Enabled          bool    `json:"enabled" gorm:"default:true"`
	ChannelKey       string  `json:"channel_key"`
	StatusCode       int     `json:"status_code"`
	LastUseTimeStamp int64   `json:"last_use_time_stamp"`
	TotalCost        float64 `json:"total_cost"`
	Remark           string  `json:"remark"`
}

// ChannelUpdateRequest 渠道更新请求 - 仅包含变更的数据
type ChannelUpdateRequest struct {
	ID                       int             `json:"id" binding:"required"`
	Name                     *string         `json:"name,omitempty"`
	Type                     *llm.APIFormat  `json:"type,omitempty"`
	Enabled                  *bool           `json:"enabled,omitempty"`
	BaseUrls                 *[]BaseUrl      `json:"base_urls,omitempty"`
	Model                    *string         `json:"model,omitempty"`
	CustomModel              *string         `json:"custom_model,omitempty"`
	Proxy                    *bool           `json:"proxy,omitempty"`
	AutoSync                 *bool           `json:"auto_sync,omitempty"`
	RateMultiplier           *float64        `json:"rate_multiplier,omitempty"`
	RateMultiplierAutoSynced *bool           `json:"-"`
	Priority                 *int            `json:"priority,omitempty"`
	AutoGroup                *AutoGroupType  `json:"auto_group,omitempty"`
	CustomHeader             *[]CustomHeader `json:"custom_header,omitempty"`
	ChannelProxy             *string         `json:"channel_proxy,omitempty"`
	ParamOverride            *string         `json:"param_override,omitempty"`
	ParamAppend              *string         `json:"param_append,omitempty"`
	MatchRegex               *string         `json:"match_regex,omitempty"`

	KeysToAdd         []ChannelKeyAddRequest         `json:"keys_to_add,omitempty"`
	KeysToUpdate      []ChannelKeyUpdateRequest      `json:"keys_to_update,omitempty"`
	KeysToDelete      []int                          `json:"keys_to_delete,omitempty"`
	ExtensionBindings []ChannelExtensionBindingInput `json:"extension_bindings,omitempty"`
}

type ChannelKeyAddRequest struct {
	Enabled    bool   `json:"enabled"`
	ChannelKey string `json:"channel_key" binding:"required"`
	Remark     string `json:"remark"`
}

type ChannelKeyUpdateRequest struct {
	ID         int     `json:"id" binding:"required"`
	Enabled    *bool   `json:"enabled,omitempty"`
	ChannelKey *string `json:"channel_key,omitempty"`
	Remark     *string `json:"remark,omitempty"`
}

func (c *Channel) GetBaseUrl() string {
	if c == nil || len(c.BaseUrls) == 0 {
		return ""
	}

	bestURL := ""
	bestDelay := 0
	bestSet := false

	for _, bu := range c.BaseUrls {
		if bu.URL == "" {
			continue
		}
		if !bestSet || bu.Delay < bestDelay {
			bestURL = bu.URL
			bestDelay = bu.Delay
			bestSet = true
		}
	}

	return bestURL
}

func (c *Channel) GetChannelKey() ChannelKey {
	if c == nil || len(c.Keys) == 0 {
		return ChannelKey{}
	}

	nowSec := time.Now().Unix()
	best := ChannelKey{}
	bestCost := 0.0
	bestSet := false
	fallback := ChannelKey{}
	fallbackCost := 0.0
	fallbackSet := false

	for _, k := range c.Keys {
		if !k.Enabled || k.ChannelKey == "" {
			continue
		}
		if !fallbackSet || k.TotalCost < fallbackCost {
			fallback = k
			fallbackCost = k.TotalCost
			fallbackSet = true
		}
		if k.IsCoolingDown(nowSec) {
			continue
		}
		if !bestSet || k.TotalCost < bestCost {
			best = k
			bestCost = k.TotalCost
			bestSet = true
		}
	}

	if bestSet {
		return best
	}
	return fallback
}

// IsCoolingDown 返回 key 是否处于最近一次 429 的避让期；没有替代项时允许重试。
func (key ChannelKey) IsCoolingDown(nowSec int64) bool {
	return key.StatusCode == 429 &&
		key.LastUseTimeStamp > 0 &&
		nowSec-key.LastUseTimeStamp < int64(5*time.Minute/time.Second)
}
