package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"argo/src/pact"
)

func TestPromptStreamsAndSavesTheSameTurn(t *testing.T) {
	srv, _ := newTurnTestServer(t, nil)
	id := createTestVoyage(t, srv)
	events := promptTestVoyage(t, srv, id, "Send a test reply.")
	if len(events) == 0 || events[0].TurnID == "" {
		t.Fatalf("missing turn ID in prompt events: %+v", events)
	}
	turnID := events[0].TurnID
	var chunks []string
	for _, event := range events {
		if event.TurnID != turnID {
			t.Fatalf("event %q belongs to %q, want %q", event.Type, event.TurnID, turnID)
		}
		if event.Type == pact.EventTypeTextDelta {
			chunks = append(chunks, event.Delta)
		}
	}
	if strings.Join(chunks, "|") != "First part.| Second part." || events[len(events)-1].Type != pact.EventTypeTurnDone {
		t.Fatalf("want two chunks and terminal completion, got %+v", events)
	}
	var history struct {
		TurnID     string
		TurnStatus string
		Messages   []struct{ Role, Content, TurnID string }
	}
	readJSON(t, postTurnJSON(t, srv, "/voyage/resume", map[string]string{"voyageID": id}), &history)
	if history.TurnID != turnID || history.TurnStatus != "idle" || len(history.Messages) != 2 {
		t.Fatalf("resume returned the wrong turn: %+v", history)
	}
	if history.Messages[0].TurnID != turnID || history.Messages[1].TurnID != turnID ||
		history.Messages[1].Content != "First part. Second part." {
		t.Fatalf("persisted messages do not match the completed turn: %+v", history.Messages)
	}
	if next := promptTestVoyage(t, srv, id, "Send another reply."); len(next) == 0 || next[0].TurnID == turnID {
		t.Fatalf("the next user message needs a fresh turn ID: %+v", next)
	}
}

func TestPromptReportsSaveFailureWithoutDone(t *testing.T) {
	for _, filename := range []string{"journal.jsonl", "voyage.json"} {
		t.Run(filename, func(t *testing.T) {
			path := make(chan string, 1)
			srv, dir := newTurnTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				target := <-path
				if filename == "voyage.json" {
					if err := os.Rename(target, target+".backup"); err != nil {
						t.Error(err)
						return
					}
				}
				if err := os.Mkdir(target, 0700); err != nil {
					t.Error(err)
					return
				}
				fixedReply(w, r)
			})
			id := createTestVoyage(t, srv)
			path <- filepath.Join(dir, "voyages", id, filename)
			assertUnconfirmedTurn(t, promptTestVoyage(t, srv, id, "This reply cannot be saved."), "save turn")
		})
	}
}

func TestPromptDoesNotCompleteAnInterruptedModelReply(t *testing.T) {
	srv, _ := newTurnTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Partial reply.\"}}]}\n\n")
	})
	id := createTestVoyage(t, srv)
	events := promptTestVoyage(t, srv, id, "Send a partial reply.")
	assertUnconfirmedTurn(t, events, "before completion")
	var history struct {
		TurnID     string
		TurnStatus string
		Messages   []pact.Message
	}
	readJSON(t, postTurnJSON(t, srv, "/voyage/resume", map[string]string{"voyageID": id}), &history)
	if history.TurnStatus != "idle" || history.TurnID != events[len(events)-1].TurnID {
		t.Fatalf("interrupted turn should leave the saved voyage idle: %+v", history)
	}
	if len(history.Messages) != 2 || history.Messages[1].Content != "Partial reply." {
		t.Fatalf("the partial reply should be available after reopening: %+v", history.Messages)
	}
}

func assertUnconfirmedTurn(t *testing.T, events []testTurnEvent, message string) {
	t.Helper()
	for _, event := range events {
		if event.Type == pact.EventTypeTurnDone {
			t.Fatalf("failed prompt reported completion: %+v", event)
		}
	}
	if len(events) == 0 {
		t.Fatal("failed prompt returned no SSE events")
	}
	last := events[len(events)-1]
	if last.TurnID == "" || last.Type != pact.EventTypeError || !strings.Contains(last.Error, message) {
		t.Fatalf("want an error for the turn, got %+v", events)
	}
}

func fixedReply(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"First part.\"}}]}\n\n"+
		"data: {\"choices\":[{\"delta\":{\"content\":\" Second part.\"}}]}\n\n"+
		"data: [DONE]\n\n")
}

func newTurnTestServer(t *testing.T, handler http.HandlerFunc) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ARGO_HOME", dir)
	t.Setenv("ARGO_CONFIG_DIR", dir)
	if handler == nil {
		handler = fixedReply
	}
	model := httptest.NewServer(handler)
	t.Cleanup(model.Close)
	config := fmt.Sprintf(`{"sight":{"default_model":"fixture","providers":{"fixture":{
		"protocol":"openai-completions","base_url":%q,"models":{"fixture":true}}}}}`, model.URL)
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return New(ServerCfg{}), dir
}

func createTestVoyage(t *testing.T, srv *Server) string {
	t.Helper()
	var result struct{ VoyageID string }
	readJSON(t, postTurnJSON(t, srv, "/voyage/new", nil), &result)
	return result.VoyageID
}

type testTurnEvent struct{ Type, TurnID, Delta, Error string }

func promptTestVoyage(t *testing.T, srv *Server, id, message string) []testTurnEvent {
	t.Helper()
	response := postTurnJSON(t, srv, "/prompt", map[string]string{"voyageID": id, "prompt": message})
	var events []testTurnEvent
	for _, line := range strings.Split(response.Body.String(), "\n") {
		if data, found := strings.CutPrefix(line, "data: "); found {
			var event testTurnEvent
			if err := json.Unmarshal([]byte(data), &event); err != nil {
				t.Fatal(err)
			}
			events = append(events, event)
		}
	}
	return events
}

func postTurnJSON(t *testing.T, srv *Server, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	srv.router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(data))))
	if response.Code != http.StatusOK {
		t.Fatalf("POST %s returned %d: %s", path, response.Code, response.Body.String())
	}
	return response
}

func readJSON(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}
