package price

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/cespare/xxhash/v2"
)

// 由 llmPriceLock 保护。每轮同步后仅在首次非精确查询时构建，节点和价格只读。
var fuzzyPresets = sync.OnceValue(buildPresetIndex)

type presetNode struct {
	children map[string]*presetNode
	price    *model.LLMPrice
}

type presetIndex struct {
	root presetNode
	// 固定槽位同时缓存命中、未命中和歧义。碰撞时校验全名，再按需替换。
	cache [1024]atomic.Pointer[presetMatch]
}

type presetMatch struct {
	name  string
	price *model.LLMPrice
}

func buildPresetIndex() *presetIndex {
	index := &presetIndex{}
	for id, price := range llmPrice {
		node := &index.root
		for segment := range strings.SplitSeq(strings.ToLower(strings.TrimSpace(id)), "-") {
			if node.children == nil {
				node.children = make(map[string]*presetNode)
			}
			if node.children[segment] == nil {
				node.children[segment] = &presetNode{}
			}
			node = node.children[segment]
		}
		node.price = &price
	}
	return index
}

func (index *presetIndex) lookup(name string) *model.LLMPrice {
	// 超长名称仍按相同规则匹配，但不长期保留用户输入。
	if len(name) > 512 {
		return index.match(name)
	}
	slot := &index.cache[xxhash.Sum64String(name)%uint64(len(index.cache))]
	if cached := slot.Load(); cached != nil && cached.name == name {
		return cached.price
	}
	price := index.match(name)
	slot.Store(&presetMatch{name: strings.Clone(name), price: price})
	return price
}

// 从每个分段起点匹配连续完整片段；最长匹配优先，等长异价时不猜测。
func (index *presetIndex) match(name string) *model.LLMPrice {
	segments := strings.FieldsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.'
	})
	var matched *model.LLMPrice
	longest := 0
	for start := range segments {
		node := &index.root
		for i, segment := range segments[start:] {
			node = node.children[segment]
			if node == nil {
				break
			}
			if node.price == nil {
				continue
			}
			if i+1 > longest {
				longest, matched = i+1, node.price
			} else if i+1 == longest && matched != nil && *matched != *node.price {
				matched = nil
			}
		}
	}
	return matched
}
