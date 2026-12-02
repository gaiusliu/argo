package voyage

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"argo/src/pact"
	"argo/src/press"
	"argo/src/sight"
)

func TestCompactionPersistsAcrossRequests(t *testing.T) {
	for _, tc := range []struct {
		name     string
		terminal string
		toolCall string
	}{
		{name: "completed", terminal: pact.EventTypeTurnDone},
		{
			name:     "waiting for approval",
			terminal: pact.EventTypeAsk,
			toolCall: `,"tool_calls":[{"index":0,"id":"pending","function":{"name":"read","arguments":"{}"}}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ARGO_HOME", t.TempDir())
			stream := func(content, toolCall string) string {
				return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q%s}}]}\n\ndata: [DONE]\n\n", content, toolCall)
			}
			responses := []string{stream("S", ""), stream("m8", tc.toolCall), stream("answer", "")}
			if tc.terminal == pact.EventTypeTurnDone {
				responses = append(responses, stream("S2", ""), stream("m12", ""))
			}
			type apiMessage struct{ Role, Content string }
			var requests [][]apiMessage
			client := &http.Client{Transport: modelTransport(func(req *http.Request) (*http.Response, error) {
				defer req.Body.Close()
				i := len(requests)
				if i >= len(responses) {
					return nil, fmt.Errorf("unexpected model request %d", i+1)
				}
				var body struct{ Messages []apiMessage }
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					return nil, err
				}
				requests = append(requests, body.Messages)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(responses[i]))}, nil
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
			compressor, err := press.New(config.Press, fixtureSight)
			if err != nil {
				t.Fatal(err)
			}
			id := NewVoyageID()
			if err := InitVoyageInfo(id); err != nil {
				t.Fatal(err)
			}
			load := func() *Voyage {
				v, err := New(t.Context(), config, id)
				if err != nil {
					t.Fatal(err)
				}
				v.sight, v.press = fixtureSight, compressor
				if err := v.LoadMessages(); err != nil {
					t.Fatal(err)
				}
				return v
			}
			run := func(v *Voyage, wantTerminal string) {
				var terminal string
				for event := range v.SetSail() {
					if event.Type == pact.EventTypeError {
						t.Fatal(event.Err)
					}
					terminal = event.Type
				}
				if terminal != wantTerminal {
					t.Fatalf("terminal event = %q, want %q", terminal, wantTerminal)
				}
			}

			m7 := "m7 " + strings.Repeat("x", 32_000)
			seed := []pact.Message{
				{Role: pact.RoleUser, Content: "m0"},
				{Role: pact.RoleAssistant, Content: "m1"},
				{Role: pact.RoleUser, Content: "m2"},
				{Role: pact.RoleAssistant, Content: "m3", Omens: []pact.Omen{{ID: "prior", Name: "read", Arguments: "{}"}}},
				{Role: pact.RoleTool, OmenID: "prior", Content: "m4 tool result"},
				{Role: pact.RoleAssistant, Content: "m5"},
				{Role: pact.RoleUser, Content: "m6"},
				{Role: pact.RoleAssistant, Content: m7},
			}
			var original []string
			for _, message := range seed {
				line, err := json.Marshal(message)
				if err != nil {
					t.Fatal(err)
				}
				original = append(original, string(line))
			}
			v := load()
			if err := v.journal.Append(original); err != nil {
				t.Fatal(err)
			}
			v = load()
			v.TurnID, err = v.allocateTurn()
			if err != nil {
				t.Fatal(err)
			}
			v.tokenUsage = pact.TokenUsage{InputTokens: 110_000}
			run(v, tc.terminal)
			lines, err := v.journal.Scan()
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != 11 || !slices.Equal(lines[:8], original) {
				t.Fatalf("want 8 original messages, one turn start, one compaction and m8, got %d records", len(lines))
			}
			var marker struct {
				Compaction struct {
					From, To int
					Summary  string
				}
			}
			if err := json.Unmarshal([]byte(lines[9]), &marker); err != nil {
				t.Fatal(err)
			}
			if c := marker.Compaction; c.From != 2 || c.To != 7 || c.Summary != "S" {
				t.Fatalf("unexpected compaction record: %+v", c)
			}
			if !strings.Contains(requests[0][1].Content, "m4 tool result") {
				t.Fatal("tool result missing from summary input")
			}

			v = load()
			if history := v.Messages(); len(history) != 9 || history[2].Content != "m2" || history[8].Content != "m8" {
				t.Fatal("reloaded transcript did not preserve the original messages and m8")
			}
			tail := "m9"
			if tc.terminal == pact.EventTypeAsk {
				if err := v.Resume(map[string]int{"pending": pact.VerdictDeny}); err != nil {
					t.Fatal(err)
				}
				tail = "Tool call denied."
			} else if err := v.AppendUserMessage(tail); err != nil {
				t.Fatal(err)
			}
			run(v, pact.EventTypeTurnDone)
			got := requests[2][1:]
			if len(got) != 6 || got[0].Content != "m0" || got[1].Content != "m1" || got[2].Role != pact.RoleUser ||
				got[2].Content != "[Conversation summary]\nS" || got[3].Content != m7 || got[4].Content != "m8" || got[5].Content != tail {
				t.Fatal("model request did not restore [m0 m1 S m7 m8 <new message or tool result>]")
			}
			if tc.terminal != pact.EventTypeTurnDone {
				return
			}

			v = load()
			m11 := "m11 " + strings.Repeat("y", 32_000)
			if err := v.AppendUserMessage(m11); err != nil {
				t.Fatal(err)
			}
			v.tokenUsage = pact.TokenUsage{InputTokens: 110_000}
			run(v, pact.EventTypeTurnDone)
			summaryInput := requests[3][1].Content
			if !strings.Contains(summaryInput, "[Previous conversation summary]: S") || !strings.Contains(summaryInput, "m8") {
				t.Fatal("the second summary did not include the previous summary and newly compacted messages")
			}
			history := load().historyForModel()
			if len(history) != 5 || history[0].Content != "m0" || history[1].Content != "m1" || history[2].Content != "S2" ||
				history[3].Content != m11 || history[4].Content != "m12" {
				t.Fatal("the second compaction did not restore [m0 m1 S2 m11 m12]")
			}
			lines, err = v.journal.Scan()
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != 18 || !slices.Equal(lines[:8], original) {
				t.Fatalf("want 13 messages, 2 compactions and 3 turn starts, got %d records", len(lines))
			}
		})
	}
}
