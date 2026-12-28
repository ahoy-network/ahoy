package gatewaymcp

import (
	"encoding/json"
	"net/http"

	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	// sessionPath is where a program hears that the owner of its agent is
	// looking at the session, and sends it. The agent has no part in it, so this
	// is beside the protocol.
	sessionPath = "/mcp/session"
	// maxUpdate is the longest update read. Proxies commonly take no more.
	maxUpdate = 1 << 20
)

// wantedOut has an empty view when nobody is looking.
type wantedOut struct {
	View    string `json:"view"`
	Entries int    `json:"entries"`
}

// session answers GET with what the owner is looking at, once it is not what
// the program says it has, and takes with POST what there is to see.
func (h *Handler) session(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		http.Error(w, "say which session this is in "+sessionHeader, http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.watched(w, r, c)
	case http.MethodPost:
		h.show(w, r, c)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "use GET to wait and POST to show", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) watched(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	var have identity.SessionViewID
	if raw := r.URL.Query().Get("have"); raw != "" {
		var err error
		if have, err = identity.ParseSessionViewID(raw); err != nil {
			http.Error(w, "send the view as it came", http.StatusBadRequest)
			return
		}
	}
	wanted, err := h.commands.Watched(r.Context(), c, have, h.waitFor)
	if err != nil {
		h.refuse(w, "session", err)
		return
	}
	out := wantedOut{Entries: wanted.Entries}
	if !wanted.View.IsZero() {
		out.View = wanted.View.String()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *Handler) show(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	var update sessionview.Update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpdate)).Decode(&update); err != nil {
		http.Error(w, "send the update as JSON of up to 1 MB", http.StatusBadRequest)
		return
	}
	if err := h.commands.Show(r.Context(), c, update); err != nil {
		h.refuse(w, "session", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
