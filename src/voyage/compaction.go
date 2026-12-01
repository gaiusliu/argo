package voyage

import (
	"log/slog"

	"argo/src/pact"
)

// compactionRecord 保存摘要及其在完整会话历史中的左闭右开区间。
type compactionRecord struct {
	From    int    `json:"from"`
	To      int    `json:"to"`
	Summary string `json:"summary"`
}

type journalCompaction struct {
	Compaction *compactionRecord `json:"compaction"`
}

type pendingCompaction struct {
	after  int
	record *compactionRecord
}

func (c *compactionRecord) validFor(messageCount int) bool {
	return c.Summary != "" && c.From >= 0 && c.From < c.To && c.To <= messageCount
}

func (v *Voyage) historyForModel() []pact.Message {
	c := v.compaction
	if c == nil {
		return v.msgs
	}
	history := make([]pact.Message, 0, len(v.msgs)-(c.To-c.From)+1)
	history = append(history, v.msgs[:c.From]...)
	history = append(history, pact.Message{Role: pact.RoleCompact, Content: c.Summary})
	return append(history, v.msgs[c.To:]...)
}

func (v *Voyage) compactHistory() {
	if v.press == nil || !v.press.Full(v.tokenUsage.InputTokens) {
		return
	}
	history := v.historyForModel()
	summary, from, to, err := v.press.Press(v.ctx, history, v.tokenUsage.InputTokens)
	if err != nil {
		slog.Error("press failed", "error", err)
		return
	}
	record := &compactionRecord{From: from, To: to, Summary: summary}
	if !record.validFor(len(history)) {
		return
	}
	if previous := v.compaction; previous != nil {
		// 新摘要覆盖旧摘要并纳入后续消息。把投影里的尾部下标换回原始历史下标。
		if from > previous.From || to <= previous.From+1 {
			return
		}
		record.To += previous.To - previous.From - 1
	}
	v.compaction = record
	v.pendingCompactions = append(v.pendingCompactions, pendingCompaction{after: len(v.msgs), record: record})
}
