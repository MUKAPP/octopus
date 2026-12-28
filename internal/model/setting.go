package model

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
)

type SettingKey string

const (
	SettingKeyDebugMode                 SettingKey = "debug_mode" // 按请求启用原始上游报文日志
	SettingKeyProxyURL                  SettingKey = "proxy_url"
	SettingKeyStatsSaveInterval         SettingKey = "stats_save_interval"          // 将统计信息写入数据库的周期(分钟)
	SettingKeyModelInfoUpdateInterval   SettingKey = "model_info_update_interval"   // 模型信息更新间隔(小时)
	SettingKeySyncLLMInterval           SettingKey = "sync_llm_interval"            // LLM 同步间隔(小时)
	SettingKeyModelFilter               SettingKey = "model_filter"                 // 全局模型过滤正则, 仅手动获取模型时生效(与渠道 match_regex 为 AND 关系). 为空不过滤
	SettingKeyCORSAllowOrigins          SettingKey = "cors_allow_origins"           // 跨域白名单(逗号分隔, 如 "example.com,example2.com"). 为空不允许跨域, "*"允许所有来源
	SettingKeyCircuitBreakerEnabled     SettingKey = "circuit_breaker_enabled"      // 是否启用熔断器
	SettingKeyCircuitBreakerThreshold   SettingKey = "circuit_breaker_threshold"    // 熔断触发阈值（连续失败次数）
	SettingKeyCircuitBreakerCooldown    SettingKey = "circuit_breaker_cooldown"     // 熔断基础冷却时间（秒）
	SettingKeyCircuitBreakerMaxCooldown SettingKey = "circuit_breaker_max_cooldown" // 熔断最大冷却时间（秒），指数退避上限
	SettingKeyExtensionClientProfile    SettingKey = "extension_client_profile"     // 扩展会话分析客户端配置（JSON）
)

type Setting struct {
	Key   SettingKey `json:"key" gorm:"primaryKey"`
	Value string     `json:"value" gorm:"not null"`
}

func DefaultSettings() []Setting {
	return []Setting{
		{Key: SettingKeyDebugMode, Value: "false"},
		{Key: SettingKeyProxyURL, Value: ""},
		{Key: SettingKeyStatsSaveInterval, Value: "10"},          // 默认10分钟保存一次统计信息
		{Key: SettingKeyCORSAllowOrigins, Value: ""},             // CORS 默认不允许跨域，设置为 "*" 才允许所有来源
		{Key: SettingKeyModelInfoUpdateInterval, Value: "24"},    // 默认24小时更新一次模型信息
		{Key: SettingKeySyncLLMInterval, Value: "24"},            // 默认24小时同步一次LLM
		{Key: SettingKeyCircuitBreakerEnabled, Value: "true"},    // 默认启用熔断器
		{Key: SettingKeyCircuitBreakerThreshold, Value: "5"},     // 默认连续失败5次触发熔断
		{Key: SettingKeyCircuitBreakerCooldown, Value: "60"},     // 默认基础冷却60秒
		{Key: SettingKeyCircuitBreakerMaxCooldown, Value: "600"}, // 默认最大冷却600秒（10分钟）
		{Key: SettingKeyModelFilter, Value: ""},                  // 全局模型过滤正则, 默认留空不过滤(仅手动获取模型时生效)
		{Key: SettingKeyExtensionClientProfile, Value: ""},       // 扩展会话分析客户端配置 JSON，留空使用内置默认值
	}
}

func (s *Setting) Validate() error {
	switch s.Key {
	case SettingKeyModelInfoUpdateInterval, SettingKeySyncLLMInterval,
		SettingKeyCircuitBreakerThreshold, SettingKeyCircuitBreakerCooldown, SettingKeyCircuitBreakerMaxCooldown:
		_, err := strconv.Atoi(s.Value)
		if err != nil {
			return fmt.Errorf("model info update interval must be an integer")
		}
		return nil
	case SettingKeyDebugMode:
		if _, err := strconv.ParseBool(s.Value); err != nil {
			return fmt.Errorf("debug mode must be a boolean")
		}
		return nil
	case SettingKeyCircuitBreakerEnabled:
		if _, err := strconv.ParseBool(s.Value); err != nil {
			return fmt.Errorf("circuit breaker enabled must be a boolean")
		}
		return nil
	case SettingKeyModelFilter:
		if s.Value == "" {
			return nil
		}
		if _, err := regexp2.Compile(s.Value, regexp2.ECMAScript); err != nil {
			return fmt.Errorf("model filter regex is invalid: %w", err)
		}
		return nil
	case SettingKeyProxyURL:
		if s.Value == "" {
			return nil
		}
		parsedURL, err := url.Parse(s.Value)
		if err != nil {
			return fmt.Errorf("proxy URL is invalid: %w", err)
		}
		validSchemes := map[string]bool{
			"http":   true,
			"https":  true,
			"socks5": true,
		}
		if !validSchemes[parsedURL.Scheme] {
			return fmt.Errorf("proxy URL scheme must be http, https, socks, or socks5")
		}
		if parsedURL.Host == "" {
			return fmt.Errorf("proxy URL must have a host")
		}
		return nil
	case SettingKeyExtensionClientProfile:
		trimmed := strings.TrimSpace(s.Value)
		if trimmed == "" {
			return nil
		}
		if !strings.HasPrefix(trimmed, "{") {
			return fmt.Errorf("extension client profile must be a JSON object")
		}
		var profile struct {
			ExactAutoUserTexts  []string `json:"exactAutoUserTexts"`
			AutoUserWrapperTags []string `json:"autoUserWrapperTags"`
			TrustedSourceKeys   []string `json:"trustedSourceKeys"`
		}
		if err := json.Unmarshal([]byte(trimmed), &profile); err != nil {
			return fmt.Errorf("extension client profile must be valid JSON: %w", err)
		}
		return nil
	}

	return nil
}
