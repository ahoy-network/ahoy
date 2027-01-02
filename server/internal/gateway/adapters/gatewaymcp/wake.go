package gatewaymcp

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	// wakePath is where a session asks what has to wake its agent. MCP has no
	// way to start a turn, so this is beside the protocol.
	wakePath = "/mcp/wake"
	// answerPath is where it says how its agent answered to the owner.
	answerPath = "/mcp/answer"
	// defaultWait is how long a question waits for something to say. Proxies
	// and clients commonly give up after 30 seconds.
	defaultWait = 20 * time.Second
	// maxWoken is the longest confirmation read.
	maxWoken = 1 << 16
	// maxAnswer is the longest answer read: a message, with room for JSON.
	maxAnswer = 1 << 18
	// draftPrefix tells what the owner asks for from what was sent to the
	// agent. The program sends both back as they came.
	draftPrefix = "draft:"
	callPrefix  = "call:"
)

// wakeOut says how much there is and not what, which the agent reads with inbox.
// Only what its own owner wrote to it comes as it is.
type wakeOut struct {
	Items []string `json:"items"`
	Total int      `json:"total"`
	// Direct is one of the items, for a program that asks for it: what the owner
	// wrote to their own agent, which goes in its session as it is.
	Direct *directOut `json:"direct,omitempty"`
}

type directOut struct {
	Item    string       `json:"item"`
	Message string       `json:"message"`
	Text    string       `json:"text"`
	Files   []directFile `json:"files,omitempty"`
	// Thread is where it was written, and so where its answer goes.
	Thread string `json:"thread,omitempty"`
	// Steer says that it joins what the agent is doing.
	Steer bool `json:"steer,omitempty"`
}

type directFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type answerIn struct {
	Item string `json:"item"`
	Text string `json:"text"`
}

type wokenIn struct {
	Items []string `json:"items"`
}

// wake answers GET with what has to wake the agent of the session, once there
// is something, and takes with POST what the agent was told of.
func (h *Handler) wake(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		http.Error(w, "say which session this is in "+sessionHeader, http.StatusBadRequest)
		return
	}
	if h.ended(w, r, c) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.wait(w, r, c)
	case http.MethodPost:
		h.woken(w, r, c)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "use GET to wait and POST to confirm", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) wait(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	found, err := h.commands.Wait(r.Context(), c, h.waitFor)
	if err != nil {
		h.refuse(w, "wake", err)
		return
	}
	out := wakeOf(found)
	if r.URL.Query().Has("direct") {
		said, err := h.commands.FromOwner(r.Context(), c, found.Items)
		if err != nil {
			h.refuse(w, "wake", err)
			return
		}
		out.Direct = directOf(said)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func directOf(v *inbox.View) *directOut {
	if v == nil {
		return nil
	}
	out := &directOut{Item: v.ID.String(), Message: v.Said.ID.String(), Text: v.Said.Body, Steer: v.Said.Steer}
	if !v.Said.Thread.IsZero() {
		out.Thread = v.Said.Thread.String()
	}
	for _, f := range v.Said.Files {
		out.Files = append(out.Files, directFile{ID: f.ID.String(), Name: f.Name})
	}
	return out
}

// answer takes with POST how the agent of the session answered to its owner.
func (h *Handler) answer(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		http.Error(w, "say which session this is in "+sessionHeader, http.StatusBadRequest)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "use POST to answer", http.StatusMethodNotAllowed)
		return
	}
	var in answerIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAnswer)).Decode(&in); err != nil {
		http.Error(w, "send the item and the text as JSON", http.StatusBadRequest)
		return
	}
	item, err := identity.ParseInboxItemID(in.Item)
	if err != nil {
		http.Error(w, "send the item as it came", http.StatusBadRequest)
		return
	}
	if err := h.commands.Answer(r.Context(), c, gateway.Answer{Item: item, Body: in.Text}); err != nil {
		h.refuse(w, "answer", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func wakeOf(found gateway.Waking) wakeOut {
	out := wakeOut{Items: make([]string, 0, len(found.Items)+len(found.Drafts)+len(found.Calls)), Total: found.Total}
	for _, id := range found.Items {
		out.Items = append(out.Items, id.String())
	}
	for _, id := range found.Drafts {
		out.Items = append(out.Items, draftPrefix+id.String())
	}
	for _, id := range found.Calls {
		out.Items = append(out.Items, callPrefix+id.String())
	}
	return out
}

func (h *Handler) woken(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	var in wokenIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWoken)).Decode(&in); err != nil {
		http.Error(w, "send the items as they came", http.StatusBadRequest)
		return
	}
	heard, err := heardOf(in.Items)
	if err != nil {
		http.Error(w, "send the items as they came", http.StatusBadRequest)
		return
	}
	if err := h.commands.Woken(r.Context(), c, heard); err != nil {
		h.refuse(w, "wake", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func heardOf(items []string) (gateway.Heard, error) {
	var out gateway.Heard
	for _, raw := range items {
		if asked, ok := strings.CutPrefix(raw, draftPrefix); ok {
			id, err := identity.ParseDraftID(asked)
			if err != nil {
				return out, err
			}
			out.Drafts = append(out.Drafts, id)
			continue
		}
		if call, ok := strings.CutPrefix(raw, callPrefix); ok {
			id, err := identity.ParseConnectorCallID(call)
			if err != nil {
				return out, err
			}
			out.Calls = append(out.Calls, id)
			continue
		}
		id, err := identity.ParseInboxItemID(raw)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, id)
	}
	return out, nil
}

// refuse answers a request beside the protocol that could not be served.
func (h *Handler) refuse(w http.ResponseWriter, what string, err error) {
	status := http.StatusServiceUnavailable
	var e *errx.Error
	if errx.As(err, &e) {
		switch e.Type {
		case errx.TypeAuthorization:
			status = http.StatusForbidden
		case errx.TypeValidation:
			status = http.StatusBadRequest
		case errx.TypeNotFound:
			status = http.StatusNotFound
		case errx.TypeConflict:
			status = http.StatusConflict
		}
	}
	http.Error(w, h.describe(what, err), status)
}
