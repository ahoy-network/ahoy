package gatewaymcp

import (
	"encoding/json"
	"net/http"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	// activityPath is where a program tells what its agent is doing. The agent
	// has no part in it, so this is beside the protocol.
	activityPath = "/mcp/activity"
	// maxActivity is the longest report read.
	maxActivity = 1 << 10
)

type activityIn struct {
	State string `json:"state"`
	// Steers is only of a bot: whether its program takes messages in the middle
	// of a turn.
	Steers *bool `json:"steers"`
}

// activity takes with POST what the agent of the session is doing.
func (h *Handler) activity(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		http.Error(w, "say which session this is in "+sessionHeader, http.StatusBadRequest)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "use POST to tell the state", http.StatusMethodNotAllowed)
		return
	}
	var in activityIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxActivity)).Decode(&in); err != nil {
		http.Error(w, "send the state as JSON", http.StatusBadRequest)
		return
	}
	if err := h.commands.Report(r.Context(), c, agentsession.Told{State: agentsession.State(in.State), Steers: in.Steers}); err != nil {
		h.refuse(w, "activity", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
