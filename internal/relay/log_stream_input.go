package relay

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"unicode/utf8"
)

// partial_json 跨帧拼接。通常只缓存原文，超过共享预算后才扫描并缩短大值，
// 使后续参数仍有机会出现在结构化预览里。
type streamToolInput struct {
	raw      []byte
	received int
	preview  *toolInputPreview
}

func (in *streamToolInput) append(delta string, budget *streamLogBudget) {
	in.received += len(delta)
	other := budget.text - len(in.raw)
	if in.preview == nil {
		// 预留后续字段的预览空间；所有工具与正文合计不超过两倍正文上限。
		limit := min(max(responseLogMaxBytes-other, 2*previewMaxStringBytes), budget.textLeft()+len(in.raw))
		if len(in.raw)+len(delta) <= limit {
			in.raw = append(in.raw, delta...)
			budget.text += len(delta)
			return
		}
		budget.truncated = true
		in.preview = &toolInputPreview{limit: limit}
		in.raw = in.preview.compact(nil, string(in.raw))
	} else {
		// 其他块可能在两帧之间消耗预算，当前参数只预留尚未写入的闭合符。
		budget.open -= len(in.preview.stack)
		in.preview.limit = min(in.preview.limit, budget.textLeft()+len(in.raw))
	}
	in.raw = in.preview.compact(in.raw, delta)
	budget.text = other + len(in.raw)
	budget.open += len(in.preview.stack)
}

func (in *streamToolInput) finish(pos int, budget *streamLogBudget) json.RawMessage {
	if len(in.raw) == 0 {
		// 收到了非空 partial_json，但连根容器都放不下，不能沿用起始帧的 {}。
		budget.omitInput(pos, in.received)
		return nil
	}
	if !json.Valid(in.raw) {
		// max_tokens 等原因可能使参数不完整。按原文保存，不把语法错误当成容量超限。
		budget.record(in.received-len(in.raw), "/content/%d/input", pos)
		raw, _ := json.Marshal(string(in.raw))
		return raw
	}
	if in.preview != nil {
		in.preview.record(in.raw, pos, budget)
	}
	return in.raw
}

// 仅跟踪分隔符和字符串转义。保留的内容仍须通过 json.Valid 才能作为结构化参数。
type toolInputPreview struct {
	limit           int
	stack           []inputContainer
	skipDepth       int
	quoted, escaped bool
	hexLeft         int
	hex             [4]byte
	highSurrogate   bool
	decoded, kept   int
	losses          []inputLoss
	lossCount       int // 包含超出明细上限的裁剪
}

type inputContainer struct {
	mark           int // 当前成员（含前置逗号）开始前的缓冲位置
	lossMark       int // 回滚成员时一并撤销其裁剪明细和计数
	items, dropped int
	array, skip    bool
}

// 返回是否需要在下一项前写逗号。数组只保留前缀，避免后续索引发生变化。
func (c *inputContainer) next(mark, lossMark int) bool {
	c.items++
	c.mark, c.lossMark = mark, lossMark
	c.skip = c.items >= previewMaxItems || c.array && c.skip
	if c.skip {
		c.dropped++
		return false
	}
	return c.items > c.dropped
}

type inputLoss struct {
	end, dropped int
	isString     bool
}

func (p *toolInputPreview) compact(dst []byte, delta string) []byte {
	for _, r := range delta {
		var parent *inputContainer
		if n := len(p.stack); n > 0 {
			parent = &p.stack[n-1]
		}
		skip := p.skipDepth > 0 || parent != nil && parent.skip
		if p.quoted && (r != '"' || p.escaped) {
			keep := p.kept == 0
			p.countRune(r)
			if !keep || skip {
				continue
			}
			if p.decoded >= previewMaxStringBytes && !p.highSurrogate {
				p.kept = p.decoded
			}
		} else {
			switch r {
			case ' ', '\t', '\r', '\n':
				continue
			case '"':
				p.quoted = !p.quoted
				if p.quoted {
					p.decoded, p.kept, p.hexLeft = 0, 0, 0
					p.highSurrogate = false
				} else if !skip && p.kept > 0 {
					p.note(inputLoss{end: len(dst) + 1, dropped: p.decoded - p.kept, isString: true})
				}
			case ':':
				// 键名不能用前缀替代，否则会把参数记在错误的键下。
				if !skip && parent != nil && p.kept > 0 && p.decoded > p.kept {
					dst = p.discard(dst, parent)
					continue
				}
			case '{', '[':
				if skip {
					p.skipDepth++
					continue
				}
				if len(p.stack) >= previewMaxDepth || len(dst)+len(p.stack)+2 > p.limit {
					if parent != nil {
						dst = p.discard(dst, parent)
					}
					p.skipDepth++
					continue
				}
				p.stack = append(p.stack, inputContainer{mark: len(dst) + 1, lossMark: p.lossCount, array: r == '['})
			case ',':
				if p.skipDepth == 0 && parent != nil {
					if !parent.next(len(dst), p.lossCount) {
						continue
					}
					skip = false
				}
			case '}', ']':
				if p.skipDepth > 0 {
					p.skipDepth--
					continue
				}
				if parent != nil {
					p.note(inputLoss{end: len(dst) + 1, dropped: parent.dropped})
					p.stack = p.stack[:len(p.stack)-1]
					dst = append(dst, byte(r))
					continue
				}
			}
		}
		if skip {
			continue
		}
		// 给每层容器预留闭合符，空间不足时回滚当前成员，继续处理后续小字段。
		if len(dst)+len(p.stack)+utf8.RuneLen(r) > p.limit {
			if parent == nil {
				break
			}
			dst = p.discard(dst, parent)
			continue
		}
		dst = utf8.AppendRune(dst, r)
	}
	return dst
}

func (p *toolInputPreview) discard(dst []byte, parent *inputContainer) []byte {
	parent.skip = true
	parent.dropped++
	p.lossCount = parent.lossMark
	// 超过明细上限后只保留部分位置，不能再用总计数作切片下标。
	for len(p.losses) > 0 && p.losses[len(p.losses)-1].end > parent.mark {
		p.losses = p.losses[:len(p.losses)-1]
	}
	return dst[:parent.mark]
}

// 转义序列和 UTF-16 代理对可能跨帧；损失字节数按解码后的 UTF-8 计算。
func (p *toolInputPreview) countRune(r rune) {
	switch {
	case p.hexLeft > 0:
		p.hex[4-p.hexLeft] = byte(r)
		p.hexLeft--
		if p.hexLeft != 0 {
			return
		}
		r = decodeJSONHex4(p.hex[:], 0)
		if 0xd800 <= r && r <= 0xdfff {
			if p.highSurrogate && r >= 0xdc00 {
				p.decoded++ // 高代理已计入 3 字节，合并后共 4 字节。
			} else {
				p.decoded += 3
			}
			p.highSurrogate = r < 0xdc00
			return
		}
	case p.escaped:
		p.escaped = false
		if r == 'u' {
			p.hexLeft = 4
			return
		}
	case r == '\\':
		p.escaped = true
		return
	}
	p.highSurrogate = false
	p.decoded += utf8.RuneLen(r)
}

func (p *toolInputPreview) note(loss inputLoss) {
	if loss.dropped <= 0 {
		return
	}
	p.lossCount++
	// 长字符串还可能按二进制或 UTF-8 边界二次裁剪，保留位置到最终预览再去重。
	// 每处至少占用 previewMaxStringBytes，数量受共享正文预算约束。
	if loss.isString || len(p.losses) < previewMaxOmissions {
		p.losses = append(p.losses, loss)
	}
}

// 在已限长且校验过的 JSON 上解析路径，无需在流式扫描期间复制键名或构建整棵树。
func (p *toolInputPreview) record(raw []byte, pos int, budget *streamLogBudget) {
	budget.omittedDetails += p.lossCount - len(p.losses)
	if len(p.losses) == 0 {
		return
	}
	d := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	for i, loss := range p.losses {
		if !loss.isString && !budget.reserveDetail() {
			continue
		}
		for d.InputOffset() < int64(loss.end) {
			if _, err := d.ReadToken(); err != nil {
				budget.omittedDetails += len(p.losses) - i
				return
			}
		}
		budget.trackDropped(loss.dropped, "/content/%d/input%s", pos, d.StackPointer())
	}
}
