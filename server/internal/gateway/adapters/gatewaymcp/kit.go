package gatewaymcp

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	// kitPath is where `ahoy bot` hears which tools the bot was given, with their
	// access, and tells how each one went. Its model has no part in it, so this is
	// beside the protocol.
	kitPath   = "/mcp/tools"
	maxReport = 4 << 10
)

type kitOut struct {
	Mark  string      `json:"mark"` // to send in have the next time
	Items []accessOut `json:"items"`
}

type accessOut struct {
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	At      time.Time         `json:"at"`
	Fresh   time.Time         `json:"fresh,omitzero"` // of an access that is renewed, which changes only the headers
}

type triedIn struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"` // as it came
	Fresh time.Time `json:"fresh"`
	State string    `json:"state"`
	Tools int       `json:"tools"`
}

func (h *Handler) kit(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		http.Error(w, "say which session this is in "+sessionHeader, http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.given(w, r, c)
	case http.MethodPost:
		h.tried(w, r, c)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "use GET to wait and POST to tell", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) given(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	kit, err := h.commands.Kit(r.Context(), c, r.URL.Query().Get("have"), h.waitFor)
	if err != nil {
		h.refuse(w, "tools", err)
		return
	}
	out := kitOut{Mark: kit.Mark(), Items: make([]accessOut, len(kit.Items))}
	for i, a := range kit.Items {
		out.Items[i] = accessOut{ID: a.Tool.String(), Title: a.Title, URL: a.Address, Headers: a.Headers, At: a.At, Fresh: a.Fresh}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *Handler) tried(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	var in triedIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&in); err != nil {
		http.Error(w, "send how it went as JSON", http.StatusBadRequest)
		return
	}
	id, err := identity.ParseBotToolID(in.ID)
	if err != nil {
		http.Error(w, "send the id as it came", http.StatusBadRequest)
		return
	}
	if err := h.commands.Tried(r.Context(), c, bottool.Report{Tool: id, At: in.At, Fresh: in.Fresh, State: bottool.State(in.State), Count: in.Tools}); err != nil {
		h.refuse(w, "tools", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
