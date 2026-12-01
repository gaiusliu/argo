package press

import (
	"context"
	"strings"
	"testing"

	"argo/src/pact"
)

type summarySight struct {
	messages []pact.Message
	complete bool
}

func (s *summarySight) Name() string { return "fixture" }

func (s *summarySight) Take(_ context.Context, messages []pact.Message) <-chan pact.Event {
	s.messages = messages
	out := make(chan pact.Event, 2)
	out <- pact.Event{Type: pact.EventTypeTextDelta, Delta: "summary"}
	if s.complete {
		out <- pact.Event{Type: pact.EventTypeModelDone}
	}
	close(out)
	return out
}

func TestPressKeepsToolCallsWithTheirResults(t *testing.T) {
	messages := []pact.Message{
		{Role: pact.RoleUser, Content: "first question"},
		{Role: pact.RoleAssistant, Omens: []pact.Omen{{ID: "head", Name: "read"}}},
		{Role: pact.RoleTool, OmenID: "head", Content: "head result"},
		{Role: pact.RoleUser, Content: "summarize this"},
		{Role: pact.RoleAssistant, Omens: []pact.Omen{{ID: "middle", Name: "read"}}},
		{Role: pact.RoleTool, OmenID: "middle", Content: "middle result"},
		{Role: pact.RoleAssistant, Omens: []pact.Omen{{ID: "tail", Name: "read"}}},
		{Role: pact.RoleTool, OmenID: "tail", Content: strings.Repeat("x", 4*tailTokenBudget)},
	}
	fixture := &summarySight{complete: true}
	compressor := &llmSummary{sight: fixture}
	summary, from, to, err := compressor.Press(t.Context(), messages, 110_000)
	if err != nil {
		t.Fatal(err)
	}
	if summary != "summary" || from != 3 || to != 6 {
		t.Fatalf("want summary of [3:6], got %q for [%d:%d]", summary, from, to)
	}
	input := fixture.messages[1].Content
	if !strings.Contains(input, "[Hand call middle]") || !strings.Contains(input, "[Tool result middle]: middle result") ||
		strings.Contains(input, "head result") || strings.Contains(input, "[Hand call tail]") {
		t.Fatalf("summary input did not keep tool pairs together: %q", input)
	}
}

func TestPressRejectsIncompleteSummary(t *testing.T) {
	compressor := &llmSummary{sight: &summarySight{}}
	messages := []pact.Message{
		{Role: pact.RoleUser, Content: "question"},
		{Role: pact.RoleAssistant, Content: "response"},
		{Role: pact.RoleUser, Content: "older follow-up"},
	}
	summary, from, to, err := compressor.Press(t.Context(), messages, 110_000)
	if err == nil || summary != "" || from != 0 || to != 0 {
		t.Fatalf("want no compaction after an incomplete response, got (%q, %d, %d, %v)", summary, from, to, err)
	}
}
