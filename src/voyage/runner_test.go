package voyage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"argo/src/pact"
	"argo/src/sight"
	"argo/src/vault"
)

type modelTransport func(*http.Request) (*http.Response, error)

func (transport modelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestTurnSavePreservesVoyageRename(t *testing.T) {
	t.Setenv("ARGO_HOME", t.TempDir())
	id := NewVoyageID()
	if err := InitVoyageInfo(id); err != nil {
		t.Fatal(err)
	}
	listed := func() VoyageInfo {
		t.Helper()
		infos, err := ListVoyages()
		if err != nil || len(infos) != 1 || infos[0].ID != id {
			t.Fatalf("want one voyage %q, got %+v, %v", id, infos, err)
		}
		return infos[0]
	}

	running := Voyage{Info: listed()}
	if err := RenameVoyage(id, "Renamed during turn"); err != nil {
		t.Fatal(err)
	}
	if err := running.SaveInfo(); err != nil {
		t.Fatal(err)
	}
	if name := listed().Name; name != "Renamed during turn" {
		t.Fatalf("turn save overwrote the new voyage name with %q", name)
	}
}

func TestTurnNumberSurvivesRestartBeforeReplyIsSaved(t *testing.T) {
	t.Setenv("ARGO_HOME", t.TempDir())
	const model = "fixture"
	cfg := AgentCfg{Sight: sight.SightCfg{
		DefaultModel: model,
		Providers: map[string]sight.ProviderCfg{"fixture": {
			Protocol: sight.ProtocolOpenAI, BaseURL: "http://example.invalid", Models: map[string]bool{model: true},
		}},
	}}
	id := NewVoyageID()
	if err := InitVoyageInfo(id); err != nil {
		t.Fatal(err)
	}
	reserve := func(want string) {
		t.Helper()
		v, err := New(context.Background(), cfg, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.LoadMessages(); err != nil {
			t.Fatal(err)
		}
		if len(v.Messages()) != 0 {
			t.Fatal("a turn reservation became a message in the transcript")
		}
		if err := v.AppendUserMessage("Start a turn without saving its messages."); err != nil {
			t.Fatal(err)
		}
		if v.TurnID != want {
			t.Fatalf("allocated turn %q, want %q", v.TurnID, want)
		}
	}

	reserve("1")
	f, err := os.OpenFile(filepath.Join(voyageDir(id), "journal.jsonl"), os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"turn/start","number":2`)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("could not simulate the interrupted write: %v, %v", err, closeErr)
	}
	reserve("2")
	reserve("3")
}

func TestCancelAskingKeepsPreviouslyAllocatedTurnNumbers(t *testing.T) {
	journal := vault.NewFileJournal(filepath.Join(t.TempDir(), "journal.jsonl"))
	pending := fmt.Sprintf(`{"TurnID":"1","Role":"assistant","Omens":[{"ID":"call_read","Verdict":%d}]}`, pact.VerdictAsk)
	if err := journal.Append([]string{`{"type":"turn/start","number":1}`, pending, `{"type":"turn/start","number":2}`}); err != nil {
		t.Fatal(err)
	}
	v := &Voyage{journal: journal}
	if err := v.CancelAsking(); err != nil {
		t.Fatal(err)
	}
	reopened := &Voyage{journal: journal}
	if err := reopened.LoadMessages(); err != nil {
		t.Fatal(err)
	}
	if history := reopened.Messages(); len(history) != 1 || len(history[0].Omens) != 1 || history[0].Omens[0].Verdict != pact.VerdictDeny {
		t.Fatalf("cancellation did not update the pending tool call: %+v", history)
	}
	if err := reopened.AppendUserMessage("Start after cancellation."); err != nil {
		t.Fatal(err)
	}
	if reopened.TurnID != "3" {
		t.Fatalf("a previously allocated number was reused: got %q, want 3", reopened.TurnID)
	}
}

func TestResumeRejectsPendingCallWithoutTurnID(t *testing.T) {
	v := &Voyage{
		journal: vault.NewFileJournal(filepath.Join(t.TempDir(), "journal.jsonl")),
		msgs: []pact.Message{{
			Role:  pact.RoleAssistant,
			Omens: []pact.Omen{{ID: "call_read", Verdict: pact.VerdictAsk}},
		}},
	}
	if err := v.Resume(map[string]int{"call_read": pact.VerdictDeny}); err == nil || v.TurnID != "" {
		t.Fatalf("want rejection without allocating an ID, got %q, %v", v.TurnID, err)
	}
}

func TestToolTurnWaitsForApprovalAndFinalAnswer(t *testing.T) {
	t.Setenv("ARGO_HOME", t.TempDir())
	readPath := filepath.Join(t.TempDir(), "approved.txt")
	if err := os.WriteFile(readPath, []byte("fixture content\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"path": readPath})
	if err != nil {
		t.Fatal(err)
	}
	encodedArgs, err := json.Marshal(string(args))
	if err != nil {
		t.Fatal(err)
	}
	toolStream := fmt.Sprintf(`data: {"choices":[{"delta":{"content":"I will check."}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_read","function":{"name":"read","arguments":%s}},{"index":1,"id":"call_denied","function":{"name":"read","arguments":"{}"}}]}}]}

data: [DONE]

`, encodedArgs)
	const answer = "The fixture answer."
	answerStream := "data: {\"choices\":[{\"delta\":{\"content\":\"" + answer + "\"}}]}\n\ndata: [DONE]\n\n"

	var requests int
	var followup struct {
		Messages []struct {
			Role       string
			Content    string
			ToolCallID string                `json:"tool_call_id"`
			ToolCalls  []struct{ ID string } `json:"tool_calls"`
		}
	}
	client := &http.Client{Transport: modelTransport(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		requests++
		var stream string
		switch requests {
		case 1:
			stream = toolStream
		case 2:
			if err := json.NewDecoder(req.Body).Decode(&followup); err != nil {
				return nil, err
			}
			stream = answerStream
		default:
			return nil, fmt.Errorf("unexpected model request %d", requests)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})}
	const model = "fixture"
	config := AgentCfg{Sight: sight.SightCfg{
		DefaultModel: model,
		Providers: map[string]sight.ProviderCfg{"fixture": {
			Protocol: sight.ProtocolOpenAI,
			BaseURL:  "http://example.invalid",
			Models:   map[string]bool{model: true},
		}},
	}}
	fixtureSight, err := sight.New(config.Sight, model, nil, client)
	if err != nil {
		t.Fatal(err)
	}
	id := NewVoyageID()
	if err := InitVoyageInfo(id); err != nil {
		t.Fatal(err)
	}
	load := func() *Voyage {
		v, err := New(context.Background(), config, id)
		if err != nil {
			t.Fatal(err)
		}
		v.sight = fixtureSight
		if err := v.LoadMessages(); err != nil {
			t.Fatal(err)
		}
		return v
	}
	collect := func(v *Voyage) []pact.Event {
		var events []pact.Event
		for event := range v.SetSail() {
			if event.Type == pact.EventTypeError {
				t.Fatalf("unexpected error: %v", event.Err)
			}
			if event.Type == "modelDone" {
				t.Fatal("model completion reached the client")
			}
			events = append(events, event)
		}
		return events
	}

	v := load()
	if err := v.AppendUserMessage("Read the fixture."); err != nil {
		t.Fatal(err)
	}
	first := collect(v)
	for _, event := range first {
		if event.Type == "done" {
			t.Fatal("turn completion reached the client before approval")
		}
	}
	if len(first) == 0 || first[len(first)-1].Type != pact.EventTypeAsk || len(first[len(first)-1].Omens) != 2 {
		t.Fatalf("want approval for two calls, got %+v", first)
	}
	turnID := first[len(first)-1].TurnID
	if turnID == "" {
		t.Fatal("approval did not identify its turn")
	}

	v = load()
	if err := v.Resume(map[string]int{"call_read": pact.VerdictApprove}); err != nil {
		t.Fatal(err)
	}
	partial := collect(v)
	if len(partial) != 1 || partial[0].Type != pact.EventTypeAsk || len(partial[0].Omens) != 1 || partial[0].Omens[0].ID != "call_denied" {
		t.Fatalf("want only the remaining approval, got %+v", partial)
	}

	v = load()
	if err := v.Resume(map[string]int{"call_denied": pact.VerdictDeny}); err != nil {
		t.Fatal(err)
	}
	final := collect(v)
	for _, events := range [][]pact.Event{first, partial, final} {
		for _, event := range events {
			if event.TurnID != turnID {
				t.Fatalf("event %q belongs to %q, want original turn %q", event.Type, event.TurnID, turnID)
			}
		}
	}
	var text strings.Builder
	done := 0
	for _, event := range final {
		switch event.Type {
		case pact.EventTypeTextDelta:
			text.WriteString(event.Delta)
		case "done":
			done++
		case pact.EventTypeAsk:
			t.Fatal("the resolved tools were sent for approval again")
		}
	}
	if text.String() != answer || done != 1 || final[len(final)-1].Type != "done" || requests != 2 {
		t.Fatalf("answer = %q, done count = %d, requests = %d, events = %+v", text.String(), done, requests, final)
	}
	if len(followup.Messages) != 5 || followup.Messages[2].Role != pact.RoleAssistant || len(followup.Messages[2].ToolCalls) != 2 {
		t.Fatalf("want one assistant call followed by two tool results: %+v", followup.Messages)
	}
	for i, call := range followup.Messages[2].ToolCalls {
		result := followup.Messages[3+i]
		if result.Role != pact.RoleTool || result.ToolCallID != call.ID {
			t.Fatalf("result %+v does not match call %q", result, call.ID)
		}
		if call.ID == "call_read" && !strings.Contains(result.Content, "fixture content") ||
			call.ID == "call_denied" && result.Content != "Tool call denied." {
			t.Fatalf("unexpected result for %q: %q", call.ID, result.Content)
		}
	}
	if messages := load().Messages(); len(messages) != 5 || messages[4].Content != answer {
		t.Fatalf("unexpected saved history: %+v", messages)
	}
}
