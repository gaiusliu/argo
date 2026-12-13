package voyage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"argo/src/board"
	"argo/src/deck"
	"argo/src/lore"
	"argo/src/pact"
	"argo/src/press"
	"argo/src/sight"
	"argo/src/vault"
)

// Voyage 一次航程，持有所有域模块实例，自驱动执行六态循环。
type Voyage struct {
	Info         VoyageInfo
	TurnID       string
	phase        int
	sight        sight.Sight
	board        *board.Board
	journal      vault.Journal
	deck         *deck.Deck
	lore         *lore.Lore
	omens        []pact.Omen
	press        press.Press
	tokenUsage   pact.TokenUsage
	turnErr      error
	msgs         []pact.Message
	journalIndex int
	ctx          context.Context
	out          chan<- pact.Event

	lastTurnNumber     uint64
	compaction         *compactionRecord
	pendingCompactions []pendingCompaction
}

// New 装配一次航程，从 voyages/{voyageID}/ 加载配置。
func New(ctx context.Context, cfg AgentCfg, voyageID string) (*Voyage, error) {
	info, err := loadInfo(voyageID)
	if err != nil {
		return nil, err
	}
	client := &http.Client{}
	d := deck.New(deck.BuiltinTools(), deck.NewClip(cfg.Clip))
	hands := make([]deck.HandMeta, 0, len(d.List()))
	for _, h := range d.List() {
		hands = append(hands, deck.HandMeta{
			Name:        h.Name(),
			Description: h.Description(),
			Parameters:  h.ParametersSchema(),
		})
	}
	s, err := sight.New(cfg.Sight, cfg.Sight.DefaultModel, hands, client)
	if err != nil {
		return nil, err
	}
	p, err := press.New(cfg.Press, s)
	if err != nil {
		return nil, err
	}
	l := lore.New(argoHome()+"/skills", ".argo/skills")
	b := board.New(cfg.Board.Iron, cfg.Board.Cord)
	return &Voyage{
		Info:    info,
		phase:   PhaseSight,
		ctx:     ctx,
		sight:   s,
		board:   b,
		journal: vault.NewFileJournal(voyageDir(voyageID) + "/journal.jsonl"),
		deck:    d,
		lore:    l,
		press:   p,
	}, nil
}

// AppendUserMessage 先持久化新回合编号，再追加用户消息。
func (v *Voyage) AppendUserMessage(prompt string) error {
	id, err := v.allocateTurn()
	if err != nil {
		return err
	}
	v.TurnID = id
	v.msgs = append(v.msgs, pact.Message{
		TurnID:    v.TurnID,
		Role:      pact.RoleUser,
		Content:   prompt,
		Timestamp: time.Now().Format(time.RFC3339),
	})
	return nil
}

const turnStartRecordType = "turn/start"

type journalTurnStart struct {
	Type   string `json:"type"`
	Number uint64 `json:"number"`
}

func (v *Voyage) allocateTurn() (string, error) {
	number := v.lastTurnNumber + 1
	if number == 0 {
		return "", fmt.Errorf("turn numbers exhausted")
	}
	start, err := json.Marshal(journalTurnStart{Type: turnStartRecordType, Number: number})
	if err != nil {
		return "", err
	}
	if err := v.journal.Append([]string{string(start)}); err != nil {
		return "", fmt.Errorf("allocate turn ID: %w", err)
	}
	v.lastTurnNumber = number
	return strconv.FormatUint(number, 10), nil
}

// Messages 返回当前对话历史。
func (v *Voyage) Messages() []pact.Message {
	return v.msgs
}

// SavedTurn 从历史读取最后一轮的 ID 和待审批状态。
func (v *Voyage) SavedTurn() (id string, status pact.TurnStatus) {
	if len(v.msgs) == 0 {
		return "", pact.TurnStatusIdle
	}
	last := v.msgs[len(v.msgs)-1]
	for _, omen := range last.Omens {
		if omen.Verdict == pact.VerdictAsk {
			return last.TurnID, pact.TurnStatusAwaitingApproval
		}
	}
	return last.TurnID, pact.TurnStatusIdle
}

// Resume 恢复待审批会话，从最后一条 assistant 消息恢复 omens 并更新 verdict。
// decisions 的 key 为 Omen.ID，value 取值见 pact.VerdictApprove / pact.VerdictDeny。
func (v *Voyage) Resume(decisions map[string]int) error {
	if len(v.msgs) == 0 {
		return fmt.Errorf("resume: no message history")
	}
	last := v.msgs[len(v.msgs)-1]
	if last.Role != pact.RoleAssistant || len(last.Omens) == 0 {
		return fmt.Errorf("resume: last message is not assistant with omens")
	}
	if last.TurnID == "" {
		return fmt.Errorf("resume: pending tool call has no turn ID")
	}
	matched := false
	for i := range last.Omens {
		o := &last.Omens[i]
		verdict, ok := decisions[o.ID]
		if !ok || o.Verdict != pact.VerdictAsk {
			continue
		}
		if verdict != pact.VerdictApprove && verdict != pact.VerdictDeny {
			continue
		}
		o.Verdict = verdict
		matched = true
		if verdict == pact.VerdictApprove {
			v.board.Pass(*o)
		}
	}
	if !matched {
		return fmt.Errorf("resume: no decisions match a pending tool call")
	}
	v.TurnID = last.TurnID
	v.omens = last.Omens
	if v.journalIndex == len(v.msgs) {
		// 追加这条助手消息的最新版，使部分审批也能跨请求恢复。
		v.journalIndex--
	}
	v.phase = PhaseSteer
	return nil
}

// CancelAsking 将最后一条助手消息的待审批项改为拒绝，并追加到日志。
func (v *Voyage) CancelAsking() error {
	if err := v.LoadMessages(); err != nil {
		return err
	}
	if len(v.msgs) == 0 {
		return fmt.Errorf("cancel asking: empty journal")
	}
	msg := v.msgs[len(v.msgs)-1]
	if msg.Role != pact.RoleAssistant {
		return fmt.Errorf("cancel asking: last message is not assistant")
	}
	changed := false
	for i := range msg.Omens {
		if msg.Omens[i].Verdict == pact.VerdictAsk {
			msg.Omens[i].Verdict = pact.VerdictDeny
			changed = true
		}
	}
	if !changed {
		return nil
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return v.journal.Append([]string{string(data)})
}

// SaveInfo 更新 LastActiveAt 到 voyage.json。
func (v *Voyage) SaveInfo() error {
	return updateInfo(v.Info.ID, func(info *VoyageInfo) {
		info.LastActiveAt = time.Now()
		v.Info = *info
	})
}

// saveMessages 按发生顺序追加消息和压缩记录。
func (v *Voyage) saveMessages() error {
	if v.journal == nil {
		return nil
	}
	var records []string
	pending := v.pendingCompactions
	for i := v.journalIndex; i <= len(v.msgs); i++ {
		for len(pending) > 0 && pending[0].after <= i {
			data, err := json.Marshal(journalCompaction{Compaction: pending[0].record})
			if err != nil {
				return err
			}
			records = append(records, string(data))
			pending = pending[1:]
		}
		if i == len(v.msgs) {
			break
		}
		data, err := json.Marshal(v.msgs[i])
		if err != nil {
			return err
		}
		records = append(records, string(data))
	}
	if len(records) == 0 {
		return nil
	}
	if err := v.journal.Append(records); err != nil {
		return err
	}
	v.journalIndex = len(v.msgs)
	v.pendingCompactions = nil
	return nil
}

// LoadMessages 从 journal 恢复完整对话历史和模型使用的压缩记录。
func (v *Voyage) LoadMessages() error {
	lines, err := v.journal.Scan()
	if err != nil {
		return err
	}
	var msgs []pact.Message
	var compaction *compactionRecord
	var lastTurnNumber uint64
	for _, line := range lines {
		var record struct {
			pact.Message
			journalCompaction
			journalTurnStart
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			continue
		}
		if record.Type == turnStartRecordType {
			lastTurnNumber = max(lastTurnNumber, record.Number)
			continue
		}
		if record.Compaction != nil {
			if record.Compaction.validFor(len(msgs)) {
				compaction = record.Compaction
			}
			continue
		}
		m := record.Message
		if len(msgs) > 0 && m.Role == pact.RoleAssistant && len(m.Omens) > 0 {
			last := &msgs[len(msgs)-1]
			if last.Role == m.Role && last.Timestamp == m.Timestamp && last.Content == m.Content &&
				slices.EqualFunc(last.Omens, m.Omens, func(a, b pact.Omen) bool {
					return a.ID == b.ID && a.Name == b.Name && a.Arguments == b.Arguments
				}) {
				*last = m
				continue
			}
		}
		msgs = append(msgs, m)
	}
	v.msgs = msgs
	v.lastTurnNumber = lastTurnNumber
	v.journalIndex = len(msgs)
	v.compaction = compaction
	v.pendingCompactions = nil
	return nil
}

// SetSail 扬帆起航，启动六态自驱动循环，返回流式事件 channel。
func (v *Voyage) SetSail() <-chan pact.Event {
	out := make(chan pact.Event, 8)
	v.out = out
	go func() {
		defer close(out)
		for {
			switch v.phase {
			case PhaseSight:
				v.runSight()
			case PhaseRead:
				v.runRead()
			case PhaseSteer:
				v.runSteer()
			case PhaseCall:
				v.runCall()
				return
			case PhaseHeave:
				v.runHeave()
			case PhaseDock:
				v.runDock()
				return
			}
		}
	}()
	return out
}

func (v *Voyage) emit(event pact.Event) {
	event.TurnID = v.TurnID
	v.out <- event
}
