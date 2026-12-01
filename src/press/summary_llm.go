package press

import (
	"context"
	"errors"
	"strings"
	"time"

	"argo/src/pact"
	"argo/src/sight"
)

// llmSummary 使用 LLM 生成结构化摘要的压缩策略。
type llmSummary struct {
	sight sight.Sight
}

// Full 仅判断阈值，不执行压缩。
func (c *llmSummary) Full(inputTokens int) bool {
	return inputTokens >= 128000*compactThreshold/100
}

// Press 保护头部 + 尾部，用 LLM 压缩中间消息为结构化摘要。
func (c *llmSummary) Press(ctx context.Context, messages []pact.Message, inputTokens int) (string, int, int, error) {
	if !c.Full(inputTokens) {
		return "", 0, 0, nil
	}
	// 保护头部，并保留头部工具调用对应的所有结果。
	from := compactHeadKept
	for from < len(messages) && messages[from].Role == pact.RoleTool {
		from++
	}
	if len(messages) <= from {
		return "", 0, 0, nil
	}
	// 尾部 token 倒推
	to := len(messages)
	acc := 0
	for i := len(messages) - 1; i >= from; i-- {
		// 桩化 token 估算：每 4 字节 ≈ 1 token
		acc += len(messages[i].Content) / 4
		if acc >= tailTokenBudget {
			to = i
			break
		}
	}
	// 尾部从完整的工具调用组开始。
	for to > from && to < len(messages) && messages[to].Role == pact.RoleTool {
		to--
	}
	if to <= from || (to == from+1 && messages[from].Role == pact.RoleCompact) {
		return "", 0, 0, nil
	}

	// 构造压缩请求：system 模板 + user（待压缩消息序列化）
	compactMsgs := []pact.Message{
		{
			Role:      pact.RoleSystem,
			Content:   summaryTemplate,
			Timestamp: time.Now().Format(time.RFC3339),
		},
		{
			Role:      pact.RoleUser,
			Content:   serialize(messages[from:to]),
			Timestamp: time.Now().Format(time.RFC3339),
		},
	}
	events := c.sight.Take(ctx, compactMsgs)

	// 收集 LLM 返回的摘要文本
	var buf strings.Builder
	for ev := range events {
		switch ev.Type {
		case pact.EventTypeTextDelta:
			buf.WriteString(ev.Delta)
		case pact.EventTypeModelDone:
			summary := strings.TrimSpace(buf.String())
			if summary == "" {
				return "", 0, 0, nil
			}
			return summary, from, to, nil
		case pact.EventTypeError:
			return "", 0, 0, ev.Err
		}
	}
	return "", 0, 0, errors.New("summary stream ended before model completion")
}
