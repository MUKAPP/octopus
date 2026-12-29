package price

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/client"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/utils/log"
)

const llmPriceUrl = "https://models.dev/api.json"

// developerFamilies 定义研发商及其自研模型系列前缀。
var developerFamilies = map[string][]string{
	"openai":           {"gpt", "o"},
	"anthropic":        {"claude"},
	"google":           {"gemini", "gemma", "lyria", "veo", "nano-banana"},
	"deepseek":         {"deepseek"},
	"xai":              {"grok"},
	"alibaba":          {"qwen", "qvq"},
	"zhipuai":          {"glm"},
	"minimax":          {"minimax"},
	"moonshotai":       {"kimi"},
	"v0":               {"v0"},
	"xiaomi":           {"mimo"},
	"mistral":          {"mistral", "ministral", "magistral", "codestral", "voxtral"},
	"cohere":           {"command", "north-", "aya"},
	"meta":             {"muse-"},
	"stepfun":          {"step"},
	"volcengine":       {"seed"},
	"perplexity":       {"sonar"},
	"longcat":          {"longcat"},
	"tencent-tokenhub": {"hy", "hunyuan"},
	"zai":              {"glm"},
	"alibaba-cn":       {"qwen"},
}

// 地区站只补主站没有的模型 ID，同名模型不跨地区替换价格。
var primaryProviders = map[string]string{"zai": "zhipuai", "alibaba-cn": "alibaba"}

var syncPrices sync.Mutex

func UpdateLLMPrice(ctx context.Context) error {
	syncPrices.Lock()
	defer syncPrices.Unlock()
	log.Debugf("update LLM price task started")
	startTime := time.Now()
	defer func() {
		log.Debugf("update LLM price task finished, update time: %s", time.Since(startTime))
	}()

	var body []byte
	httpClient, err := client.GetHTTPClientSystemProxy(false)
	if err == nil {
		req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, llmPriceUrl, nil)
		if requestErr != nil {
			return requestErr
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36")
		resp, requestErr := httpClient.Do(req)
		if requestErr != nil {
			err = requestErr
		} else {
			if resp.StatusCode != http.StatusOK {
				err = fmt.Errorf("failed to fetch LLM info: %s", resp.Status)
			} else {
				body, err = io.ReadAll(resp.Body)
				if err != nil {
					err = fmt.Errorf("failed to read response body: %w", err)
				}
			}
			resp.Body.Close()
		}
	}
	if err != nil {
		log.Warnf("direct request failed, trying with proxy: %v", err)
		httpClient, err = client.GetHTTPClientSystemProxy(true)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, llmPriceUrl, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36")
		resp, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("failed to fetch LLM info: %s", resp.Status)
		}
		body, err = io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("failed to read response body: %w", err)
		}
	}

	var rawPrice map[string]struct {
		Models map[string]struct {
			ID         string `json:"id"`
			Family     string `json:"family"`
			Modalities struct {
				Output []string `json:"output"`
			} `json:"modalities"`
			Cost *struct {
				Input      *float64 `json:"input"`
				Output     *float64 `json:"output"`
				CacheRead  float64  `json:"cache_read"`
				CacheWrite float64  `json:"cache_write"`
			} `json:"cost"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &rawPrice); err != nil {
		return fmt.Errorf("failed to parse LLM info: %w", err)
	}

	updatedPrices := make(map[string]model.LLMPrice)
	for provider, familyPrefixes := range developerFamilies {
		var primaryIDs map[string]bool
		if primary, ok := primaryProviders[provider]; ok {
			models := rawPrice[primary].Models
			if len(models) == 0 {
				continue
			}
			primaryIDs = make(map[string]bool, len(models))
			for _, m := range models {
				primaryIDs[strings.ToLower(m.ID)] = true
			}
		}
		for _, priceModel := range rawPrice[provider].Models {
			modelID := strings.ToLower(priceModel.ID)
			if primaryIDs[modelID] {
				continue
			}
			modelFamily := strings.ToLower(priceModel.Family)
			// models.dev 的部分 Qwen-MT 条目没有 family。
			if modelFamily == "" && provider == "alibaba" && strings.HasPrefix(modelID, "qwen-mt-") {
				modelFamily = "qwen"
			}

			// 仅保留包含文本输出的非嵌入模型。
			if modelID == "" || !slices.Contains(priceModel.Modalities.Output, "text") || strings.Contains(modelID, "embed") || strings.Contains(modelFamily, "embed") {
				continue
			}

			// 云平台可能同时托管第三方模型，仅接受该研发商的自研系列。
			isDeveloperModel := false
			for _, familyPrefix := range familyPrefixes {
				if strings.HasPrefix(modelFamily, familyPrefix) {
					isDeveloperModel = true
					break
				}
			}
			if !isDeveloperModel {
				continue
			}

			cost := priceModel.Cost
			if cost == nil || cost.Input == nil || cost.Output == nil {
				continue
			}
			price := model.LLMPrice{Input: *cost.Input, Output: *cost.Output, CacheRead: cost.CacheRead, CacheWrite: cost.CacheWrite}
			if price.Validate() == nil {
				updatedPrices[modelID] = price
			}
		}
	}

	if len(updatedPrices) == 0 {
		return fmt.Errorf("no usable model prices received")
	}
	llmPriceLock.Lock()
	for modelID, modelPrice := range updatedPrices {
		llmPrice[modelID] = modelPrice
	}
	llmPriceLock.Unlock()
	report := model.PriceSync{ID: 1, At: time.Now(), Fetched: len(updatedPrices), Changes: []model.PriceChange{}}
	if _, err := op.RefreshPrices(ctx, Preset, &report); err != nil {
		return err
	}
	return nil
}

func GetLLMPrice(modelName string) *model.LLMPrice {
	mgr := extension.DefaultManager()
	return GetLLMPriceWithSnapshot(modelName, mgr, mgr.Snapshot())
}

// GetLLMPriceWithSnapshot 按请求开始时的扩展快照查询实际转发模型的价格。
func GetLLMPriceWithSnapshot(modelName string, mgr *extension.Manager, snap *extension.Snapshot) *model.LLMPrice {
	// 费用结算独立于客户端连接；扩展运行时仍执行自身的超时限制。
	quoted, found, err := op.LLMQuotePriceWithSnapshot(context.Background(), modelName, Preset, mgr, snap)
	if err != nil {
		log.Warnf("model price quote failed, using default price: %v", err)
	}
	if !found {
		return nil
	}
	return &quoted
}

func Preset(modelName string) *model.LLMPrice {
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	llmPriceLock.RLock()
	defer llmPriceLock.RUnlock()
	if modelPrice, ok := llmPrice[modelName]; ok {
		return &modelPrice
	}

	// Match a preset model ID as a complete, contiguous sequence of model-name
	// segments so provider prefixes and deployment suffixes remain supported.
	modelNameSegments := strings.FieldsFunc(modelName, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.'
	})
	if len(modelNameSegments) == 0 {
		return nil
	}

	matchedModelID := ""
	matchedSegmentCount := 0
	var matchedPrice model.LLMPrice
	ambiguous := false
	for modelID, candidatePrice := range llmPrice {
		modelID = strings.ToLower(strings.TrimSpace(modelID))
		modelIDSegments := strings.Split(modelID, "-")
		if modelID == "" || len(modelIDSegments) == 0 {
			continue
		}
		for start := 0; start+len(modelIDSegments) <= len(modelNameSegments); start++ {
			matched := true
			for i, segment := range modelIDSegments {
				if segment == "" || modelNameSegments[start+i] != segment {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}

			segmentCount := len(modelIDSegments)
			if segmentCount > matchedSegmentCount {
				matchedModelID = modelID
				matchedSegmentCount = segmentCount
				matchedPrice = candidatePrice
				ambiguous = false
			} else if segmentCount == matchedSegmentCount && matchedModelID != modelID && matchedPrice != candidatePrice {
				ambiguous = true
			}
			break
		}
	}
	if matchedModelID == "" || ambiguous {
		return nil
	}
	return &matchedPrice
}

func Prepare(info *model.LLMInfo) error {
	switch info.PriceSource {
	case model.PriceAuto, model.PriceMissing:
		schedule, rules := info.PriceSchedule, info.Rules
		if base := Preset(info.Name); base != nil {
			info.LLMPrice = *base
			info.PriceSource = model.PriceAuto
		} else {
			info.LLMPrice = model.LLMPrice{PriceSource: model.PriceMissing}
		}
		info.PriceSchedule, info.Rules = schedule, rules
	case model.PriceFree:
		info.LLMPrice = model.LLMPrice{PriceSource: model.PriceFree}
	case "", model.PriceManual:
		info.PriceSource = model.PriceManual
	default:
		return fmt.Errorf("invalid price source")
	}
	return info.Validate()
}
