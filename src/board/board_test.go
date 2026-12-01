package board_test

import (
	"encoding/json"
	"testing"

	"argo/src/board"
	"argo/src/pact"
)

func TestConfiguredActions(t *testing.T) {
	tests := []struct {
		name  string
		group string
		input string
		want  board.Action
	}{
		{name: "approve", group: "iron", input: `"approve"`, want: board.ActionApprove},
		{name: "ask", group: "cord", input: `"ask"`, want: board.ActionAsk},
		{name: "deny", group: "iron", input: `"deny"`, want: board.ActionDeny},
		{name: "number", group: "cord", input: `3`},
		{name: "numeric string", group: "iron", input: `"3"`},
		{name: "unknown action", group: "iron", input: `"denny"`},
	}

	const pattern = "*argo-board-probe.txt*"
	omen := pact.Omen{Name: "read", Arguments: `{"path":"argo-board-probe.txt"}`}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := `{"` + tt.group + `":[{"hand":"read","pattern":"` + pattern + `","action":` + tt.input + `}]}`
			var cfg board.BoardCfg
			err := json.Unmarshal([]byte(data), &cfg)
			if tt.want == "" {
				if err == nil {
					t.Fatalf("configured action %s was accepted", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			action, reason := board.New(cfg.Iron, cfg.Cord).Read(omen)
			if action != tt.want || reason != "matched "+pattern {
				t.Fatalf("Read() = %q, %q; want %q from the configured rule", action, reason, tt.want)
			}
		})
	}
}
