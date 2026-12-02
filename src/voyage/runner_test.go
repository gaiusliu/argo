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
)

type modelTransport func(*http.Request) (*http.Response, error)

func (transport modelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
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
	v.AppendUserMessage("Read the fixture.")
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
