package relay

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/looplj/axonhub/llm"
	"github.com/looplj/axonhub/llm/httpclient"
	"github.com/looplj/axonhub/llm/transformer/anthropic"
	"github.com/looplj/axonhub/llm/transformer/openai"
	"github.com/looplj/axonhub/llm/transformer/openai/responses"
)

// streamLog 只跟踪本次尝试已成功写出的客户端内容。用量计费仍由上游原始事件独立记录。
type streamLog struct {
	dataBytes int
	budget    streamLogBudget
	chat      chatStreamLog
	message   messageStreamLog
	partial   partialResponsesLog
	response  json.RawMessage
}

func (s *streamLog) add(format llm.APIFormat, event *httpclient.StreamEvent) {
	s.dataBytes += len(event.Data)
	switch format {
	case llm.APIFormatOpenAIResponse:
		s.addResponse(event)
	case llm.APIFormatAnthropicMessage:
		var chunk anthropic.StreamEvent
		if json.Unmarshal(event.Data, &chunk) == nil {
			s.message.add(&chunk, len(event.Data), &s.budget)
		}
	case llm.APIFormatOpenAIChatCompletion:
		var chunk openai.Response
		if json.Unmarshal(event.Data, &chunk) == nil {
			s.chat.add(&chunk, &s.budget)
		}
	}
}

func (s *streamLog) finish(m *RelayMetrics) {
	var body []byte
	var err error
	switch {
	case s.response != nil:
		m.InternalResponse = s.response
		return
	case s.partial.start != nil:
		body, err = json.Marshal(s.partial.finish(&s.budget))
	case s.message.message != nil:
		body, err = json.Marshal(s.message.finish(&s.budget))
	case len(s.chat.choices) != 0:
		body, err = json.Marshal(s.chat.finish(&s.budget))
	default:
		return
	}
	if err != nil {
		log.Warnf("failed to encode stream response for log: %v", err)
		return
	}
	m.InternalResponse = body
	if s.budget.truncated {
		// 被整体跳过的块无法还原聚合后的编码长度，使用实际写出的 SSE 数据量。
		m.truncatedStreamBytes = s.dataBytes
	} else if s.budget.droppedJSON > 0 {
		m.truncatedStreamBytes = len(body) + s.budget.droppedJSON
	}
	m.streamLosses = s.budget.streamLogLosses
}

// 流式日志与普通日志使用相同的正文上限。结构字段单独计数，避免大量空块、工具或引用绕过上限。
type streamLogBudget struct {
	text, fields int
	open         int // 交错写入时，为各工具未闭合的容器各留一个字节
	truncated    bool
	droppedJSON  int
	streamLogLosses
}

func (b *streamLogBudget) textLeft() int {
	return 2*responseLogMaxBytes - b.text - b.open
}

func (b *streamLogBudget) reserve(n int) bool {
	if n > responseLogMaxBytes-b.fields {
		b.truncated = true
		return false
	}
	b.fields += n
	return true
}

type streamText struct {
	strings.Builder
	dropped int
}

func (b *streamLogBudget) append(dst *streamText, text string) {
	// 正文超限后，仍给后续字段（如思考后的回答）留有界的预览空间。
	// 多保留一个码点，让结构化预览按原有规则生成裁剪路径和字节数。
	left := responseLogMaxBytes - b.text - b.open
	if dst.dropped != 0 {
		left = 0
	} else if len(text) > left {
		prefix := previewMaxStringBytes + utf8.UTFMax - dst.Len()
		left = min(max(0, left, prefix), b.textLeft())
	}
	if len(text) > left {
		for left > 0 && !utf8.RuneStart(text[left]) {
			left--
		}
		dst.dropped += len(text) - left
		// 对丢弃部分只统计 encoding/json 会写出的字节数，不保留或重新序列化内容。
		for _, r := range text[left:] {
			switch r {
			case '<', '>', '&', '\u2028', '\u2029':
				b.droppedJSON += 6
			default:
				b.droppedJSON += escapedRuneLen(r)
			}
		}
		text = text[:left]
	}
	b.text += len(text)
	dst.WriteString(text)
}

type streamLogLosses struct {
	dropped        map[string]int
	omittedInputs  []model.RelayLogContentOmission
	omittedDetails int
}

func (b *streamLogLosses) reserveDetail() bool {
	if len(b.dropped)+len(b.omittedInputs) >= previewMaxOmissions {
		b.omittedDetails++
		return false
	}
	return true
}

func (b *streamLogLosses) omitInput(pos, received int) {
	if !b.reserveDetail() {
		return
	}
	// 整段省略的 input 不会被最终 JSON 扫描到，直接记录原始片段的字节数。
	b.omittedInputs = append(b.omittedInputs, model.RelayLogContentOmission{
		Path:          fmt.Sprintf("/content/%d/input", pos),
		Kind:          previewKindString,
		OriginalBytes: received,
	})
}

func (b *streamLogLosses) record(dropped int, path string, indexes ...any) {
	if dropped == 0 || !b.reserveDetail() {
		return
	}
	b.trackDropped(dropped, path, indexes...)
}

// 路径供最终预览合并同一字段的损失，展示条数由 previewWriter 限制。
func (b *streamLogLosses) trackDropped(dropped int, path string, indexes ...any) {
	path = fmt.Sprintf(path, indexes...)
	if len(path) > previewMaxPathBytes {
		b.omittedDetails++
		return
	}
	if b.dropped == nil {
		b.dropped = make(map[string]int)
	}
	b.dropped[path] = dropped
}

// 上游可能在 finish_reason 前正常 EOF。此时转换器没有完成帧，按输出项保留在途内容；
// 收到终态则直接使用转换器生成的完整快照，不把增量再拼接到终态上。
type partialResponsesLog struct {
	start *responses.Response
	items map[int]*partialOutput
}

type partialOutput struct {
	item        *responses.Item
	delta       streamText
	annotations []responses.Annotation
}

func (s *streamLog) addResponse(event *httpclient.StreamEvent) {
	switch event.Type {
	case "response.completed", "response.incomplete", "response.cancelled":
		var terminal struct {
			Response json.RawMessage `json:"response"`
		}
		if json.Unmarshal(event.Data, &terminal) == nil && len(terminal.Response) > 0 {
			s.response = terminal.Response
			s.partial = partialResponsesLog{}
		}
		return
	case "response.output_item.added", "response.output_item.done", "response.content_part.added":
		// done 可能再次包含整段文本或图片，超出在途预算时不再为它解码分配。
		if !s.budget.reserve(len(event.Data)) {
			return
		}
	case "response.created", "response.output_text.delta", "response.reasoning_summary_text.delta",
		"response.function_call_arguments.delta", "response.custom_tool_call_input.delta":
	default:
		return
	}
	if s.response != nil {
		return
	}
	var chunk responses.StreamEvent
	if json.Unmarshal(event.Data, &chunk) != nil {
		return
	}
	p := &s.partial
	switch {
	case chunk.Response != nil:
		p.start = chunk.Response
		p.items = make(map[int]*partialOutput)
	case p.start == nil:
		return
	case chunk.Item != nil:
		p.items[chunk.OutputIndex] = &partialOutput{item: chunk.Item}
	case chunk.Part != nil:
		// 缺少 output_item.done 时，引用只出现在已写出的 content_part.added 中。
		if output := p.items[chunk.OutputIndex]; output != nil {
			output.annotations = chunk.Part.Annotations
		}
	case chunk.Delta != "":
		if output := p.items[chunk.OutputIndex]; output != nil {
			s.budget.append(&output.delta, chunk.Delta)
		}
	}
}

func (p *partialResponsesLog) finish(budget *streamLogBudget) *responses.Response {
	for _, index := range slices.Sorted(maps.Keys(p.items)) {
		output := p.items[index]
		item := output.item
		if output.delta.dropped > 0 {
			path := map[string]string{
				"message":          "/output/%d/content/0/text",
				"reasoning":        "/output/%d/summary/0/text",
				"function_call":    "/output/%d/arguments",
				"custom_tool_call": "/output/%d/input",
			}
			budget.record(output.delta.dropped, path[item.Type], len(p.start.Output))
		}
		if text := output.delta.String(); text != "" {
			switch item.Type {
			case "message":
				item.Content = &responses.Input{Items: []responses.Item{{Type: "output_text", Text: &text, Annotations: output.annotations}}}
			case "reasoning":
				item.Summary = []responses.ReasoningSummary{{Type: "summary_text", Text: text}}
			case "function_call":
				item.Arguments = text
			case "custom_tool_call":
				item.Input = &text
			}
		}
		p.start.Output = append(p.start.Output, *item)
	}
	return p.start
}

type chatStreamLog struct {
	response  llm.Response
	choices   map[int]*chatLogChoice
	citations map[string]struct{}
}

type chatLogChoice struct {
	message      llm.Message
	finish       *string
	content      streamText
	reasoning    streamText
	hasReasoning bool
	tools        map[int]*chatLogTool
}

type chatLogTool struct {
	call llm.ToolCall
	args streamText
}

func (s *chatStreamLog) add(chunk *openai.Response, budget *streamLogBudget) {
	if s.choices == nil {
		s.choices = make(map[int]*chatLogChoice)
		s.citations = make(map[string]struct{})
	}
	// 仅含 usage 的尾帧不应覆盖最后一个有效选择的模型和 ID。
	if len(chunk.Choices) > 0 {
		s.response.ID, s.response.Model, s.response.Created = chunk.ID, chunk.Model, chunk.Created
	}
	if s.response.SystemFingerprint == "" {
		s.response.SystemFingerprint = chunk.SystemFingerprint
	}
	if chunk.Usage != nil {
		s.response.Usage = chunk.Usage.ToLLMUsage()
	}
	for _, url := range chunk.Citations {
		if _, seen := s.citations[url]; !seen && budget.reserve(len(url)+2) {
			s.citations[url] = struct{}{}
		}
	}
	for _, c := range chunk.Choices {
		choice := s.choices[c.Index]
		if choice == nil {
			if !budget.reserve(len(`{"index":0,"message":{"role":"assistant"}}`)) {
				continue
			}
			choice = &chatLogChoice{message: llm.Message{Role: "assistant"}}
			s.choices[c.Index] = choice
		}
		if c.FinishReason != nil && (choice.finish == nil || *choice.finish != *c.FinishReason) && budget.reserve(len(*c.FinishReason)) {
			choice.finish = c.FinishReason
		}
		choice.addAnnotations(c.Delta, budget)
		choice.addAnnotations(c.Message, budget)
		d := c.Delta
		if d == nil {
			continue
		}
		if d.Role != "" && d.Role != choice.message.Role && budget.reserve(len(d.Role)) {
			choice.message.Role = d.Role
		}
		if d.Content.Content != nil {
			budget.append(&choice.content, *d.Content.Content)
		}
		if d.ReasoningContent != nil {
			// 空 reasoning_content 也有协议含义。
			budget.append(&choice.reasoning, *d.ReasoningContent)
			choice.hasReasoning = true
		}
		for _, delta := range d.ToolCalls {
			choice.addTool(delta, budget)
		}
	}
}

func (c *chatLogChoice) addTool(delta openai.ToolCall, budget *streamLogBudget) {
	if c.tools == nil {
		c.tools = make(map[int]*chatLogTool)
	}
	tool := c.tools[delta.Index]
	if tool == nil {
		if !budget.reserve(len(`{"function":{"name":"","arguments":""}}`)) {
			return
		}
		tool = &chatLogTool{}
		tool.call.Index = delta.Index
		c.tools[delta.Index] = tool
	}
	if delta.ID != "" && delta.ID != tool.call.ID && budget.reserve(len(delta.ID)) {
		tool.call.ID = delta.ID
	}
	if delta.Type != "" && delta.Type != tool.call.Type && budget.reserve(len(delta.Type)) {
		tool.call.Type = delta.Type
	}
	if name := delta.Function.Name; name != "" && name != tool.call.Function.Name && budget.reserve(len(name)) {
		tool.call.Function.Name = name
	}
	budget.append(&tool.args, delta.Function.Arguments)
}

// 同一引用可能同时出现在增量和最终消息中。按位置、类型和 URL 去重并优先保留完整标题。
func (c *chatLogChoice) addAnnotations(d *openai.Message, budget *streamLogBudget) {
	if d == nil {
		return
	}
	for _, a := range d.Annotations {
		if a.URLCitation == nil || a.URLCitation.URL == "" {
			continue
		}
		ann := a.ToLLMAnnotation()
		items := c.message.Annotations
		i, found := slices.BinarySearchFunc(items, ann, compareLogAnnotation)
		if found {
			old := items[i].URLCitation
			if diff := len(a.URLCitation.Title) - len(old.Title); diff > 0 && budget.reserve(diff) {
				old.Title = a.URLCitation.Title
			}
		} else if budget.reserve(len(`{"url_citation":{"url":""}}`) + len(a.Type) + len(a.URLCitation.URL) + len(a.URLCitation.Title)) {
			c.message.Annotations = slices.Insert(items, i, ann)
		}
	}
}

func compareLogAnnotation(a, b llm.Annotation) int {
	index := func(x, y *int64) int {
		switch {
		case x == nil && y == nil:
			return 0
		case x == nil:
			return 1
		case y == nil:
			return -1
		default:
			return cmp.Compare(*x, *y)
		}
	}
	return cmp.Or(index(a.StartIndex, b.StartIndex), index(a.EndIndex, b.EndIndex),
		cmp.Compare(a.Type, b.Type), cmp.Compare(a.URLCitation.URL, b.URLCitation.URL))
}

func (s *chatStreamLog) finish(budget *streamLogBudget) *llm.Response {
	s.response.Object = "chat.completion"
	if len(s.citations) > 0 {
		s.response.TransformerMetadata = map[string]any{openai.TransformerMetadataKeyCitations: slices.Sorted(maps.Keys(s.citations))}
	}
	for _, index := range slices.Sorted(maps.Keys(s.choices)) {
		c := s.choices[index]
		pos := len(s.response.Choices)
		budget.record(c.content.dropped, "/choices/%d/message/content", pos)
		budget.record(c.reasoning.dropped, "/choices/%d/message/reasoning_content", pos)
		if c.content.Len() > 0 {
			c.message.Content.Content = new(c.content.String())
		}
		if c.hasReasoning {
			c.message.ReasoningContent = new(c.reasoning.String())
		}
		for _, i := range slices.Sorted(maps.Keys(c.tools)) {
			t := c.tools[i]
			budget.record(t.args.dropped, "/choices/%d/message/tool_calls/%d/function/arguments", pos, len(c.message.ToolCalls))
			t.call.Function.Arguments = t.args.String()
			c.message.ToolCalls = append(c.message.ToolCalls, t.call)
		}
		if c.finish == nil {
			c.finish = new("stop")
			if len(c.tools) > 0 {
				c.finish = new("tool_calls")
			}
		}
		s.response.Choices = append(s.response.Choices, llm.Choice{Index: index, Message: &c.message, FinishReason: c.finish})
	}
	return &s.response
}

type messageStreamLog struct {
	message *anthropic.Message
	blocks  map[int64]*messageLogBlock
}

type messageLogBlock struct {
	block                     anthropic.MessageContentBlock
	text, thinking, signature streamText
	input                     streamToolInput
}

func (s *messageStreamLog) add(chunk *anthropic.StreamEvent, size int, budget *streamLogBudget) {
	switch chunk.Type {
	case "message_start":
		if m := chunk.Message; m != nil {
			s.message = &anthropic.Message{ID: m.ID, Type: m.Type, Role: m.Role, Model: m.Model, Usage: m.Usage}
			s.blocks = make(map[int64]*messageLogBlock)
		}
	case "message_delta":
		if s.message == nil {
			return
		}
		if chunk.Delta != nil && chunk.Delta.StopReason != nil {
			s.message.StopReason = chunk.Delta.StopReason
		}
		if u := chunk.Usage; u != nil {
			// 尾帧常只带输出用量，保留 message_start 中的输入与缓存计数。
			if start := s.message.Usage; start != nil {
				if u.InputTokens == 0 {
					u.InputTokens = start.InputTokens
				}
				if u.CacheCreationInputTokens == 0 {
					u.CacheCreationInputTokens = start.CacheCreationInputTokens
				}
				if u.CachedTokens > 0 {
					u.InputTokens -= u.CacheReadInputTokens
				}
				if u.CacheReadInputTokens == 0 {
					u.CacheReadInputTokens = start.CacheReadInputTokens
				}
				u.CachedTokens, u.CacheCreation, u.ServiceTier = start.CachedTokens, start.CacheCreation, start.ServiceTier
			}
			s.message.Usage = u
		}
	case "content_block_start":
		if s.message == nil || chunk.Index == nil || chunk.ContentBlock == nil || !budget.reserve(size) {
			return
		}
		s.blocks[*chunk.Index] = &messageLogBlock{block: *chunk.ContentBlock}
	case "content_block_delta":
		if chunk.Index == nil || chunk.Delta == nil {
			return
		}
		b := s.blocks[*chunk.Index]
		if b == nil {
			return
		}
		d := chunk.Delta
		if d.Text != nil {
			budget.append(&b.text, *d.Text)
		}
		if d.Thinking != nil {
			budget.append(&b.thinking, *d.Thinking)
		}
		if d.Signature != nil {
			budget.append(&b.signature, *d.Signature)
		}
		if d.PartialJSON != nil {
			b.input.append(*d.PartialJSON, budget)
		}
		if d.Citation != nil && budget.reserve(size) {
			b.block.Citations = append(b.block.Citations, *d.Citation)
		}
	}
}

func (s *messageStreamLog) finish(budget *streamLogBudget) *anthropic.Message {
	for _, index := range slices.Sorted(maps.Keys(s.blocks)) {
		b := s.blocks[index]
		pos := len(s.message.Content)
		budget.record(b.text.dropped, "/content/%d/text", pos)
		budget.record(b.thinking.dropped, "/content/%d/thinking", pos)
		budget.record(b.signature.dropped, "/content/%d/signature", pos)
		appendLogText(&b.block.Text, &b.text)
		appendLogText(&b.block.Thinking, &b.thinking)
		appendLogText(&b.block.Signature, &b.signature)
		if b.input.received > 0 {
			b.block.Input = b.input.finish(pos, budget)
		}
		s.message.Content = append(s.message.Content, b.block)
	}
	return s.message
}

func appendLogText(field **string, delta *streamText) {
	if delta.Len() == 0 {
		return
	}
	if *field == nil {
		*field = new(delta.String())
	} else {
		**field += delta.String()
	}
}
