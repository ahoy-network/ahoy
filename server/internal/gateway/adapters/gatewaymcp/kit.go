package gatewaymcp

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	// kitPath is where `ahoy bot` hears which tools the bot was given, with their
	// access, and tells how each one went. Its model has no part in it, so this is
	// beside the protocol.
	kitPath   = "/mcp/tools"
	maxReport = 512 << 10
)

type kitOut struct {
	Mark  string      `json:"mark"` // to send in have the next time
	Items []accessOut `json:"items"`
	Calls []callOut   `json:"calls,omitempty"`
}

// callOut is a request that was decided, for the bot to go on with.
type callOut struct {
	ID        string          `json:"id"`
	Tool      string          `json:"tool"`
	Room      string          `json:"room_id"`
	Message   string          `json:"message_id"`
	Thread    string          `json:"thread_id,omitempty"`
	Action    string          `json:"action"`
	Arguments json.RawMessage `json:"arguments"`
	State     string          `json:"state"` // approved, running or refused
	Reason    string          `json:"reason,omitempty"`
}

// callIn is what a bot says of a request: ask leaves one, start takes one that
// was approved, and end is once it went on with what came of it.
type callIn struct {
	Do        string          `json:"do"`
	ID        string          `json:"id"` // for start and end
	Tool      string          `json:"tool"`
	Room      string          `json:"room_id"`
	Message   string          `json:"message_id"`
	Thread    string          `json:"thread_id"`
	Action    string          `json:"action"`
	Arguments json.RawMessage `json:"arguments"`
}

type accessOut struct {
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	At      time.Time         `json:"at"`
	Fresh   time.Time         `json:"fresh,omitzero"` // of an access that is renewed, which changes only the headers
	Rules   bottool.Allowed   `json:"rules"`
}

type triedIn struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"` // as it came
	Fresh time.Time `json:"fresh"`
	State string    `json:"state"`
	Tools int       `json:"tools"`
	// Actions is what it can do, if the bot says.
	Actions []bottool.Action `json:"actions"`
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
	case http.MethodPut:
		h.called(w, r, c)
	default:
		w.Header().Set("Allow", "GET, POST, PUT")
		http.Error(w, "use GET to wait, POST to tell and PUT to ask", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) given(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	kit, err := h.commands.Kit(r.Context(), c, r.URL.Query().Get("have"), r.URL.Query().Get("rules") != "", h.waitFor)
	if err != nil {
		h.refuse(w, "tools", err)
		return
	}
	out := kitOut{Mark: kit.Mark(), Items: make([]accessOut, len(kit.Items))}
	for i, a := range kit.Items {
		out.Items[i] = accessOut{ID: a.Tool.String(), Title: a.Title, URL: a.Address, Headers: a.Headers, At: a.At, Fresh: a.Fresh, Rules: a.Rules}
	}
	for _, x := range kit.Calls {
		one := callOut{ID: x.ID.String(), Tool: x.Tool.String(), Room: x.Room.String(), Message: x.Message.String(), Action: x.Action, Arguments: x.Arguments, State: string(x.State), Reason: x.Reason}
		if !x.Thread.IsZero() {
			one.Thread = x.Thread.String()
		}
		out.Calls = append(out.Calls, one)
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
	if err := h.commands.Tried(r.Context(), c, bottool.Report{Tool: id, At: in.At, Fresh: in.Fresh, State: bottool.State(in.State), Count: in.Tools, Actions: in.Actions}); err != nil {
		h.refuse(w, "tools", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) called(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	var in callIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&in); err != nil {
		http.Error(w, "send it as JSON", http.StatusBadRequest)
		return
	}
	var err error
	if in.Do == "ask" {
		var ask bottool.Ask
		if ask, err = in.ask(); err == nil {
			err = h.commands.AskTool(r.Context(), c, ask)
		}
	} else {
		var id identity.BotToolCallID
		id, err = identity.ParseBotToolCallID(in.ID)
		switch {
		case err != nil:
		case in.Do == "start":
			err = h.commands.StartTool(r.Context(), c, id)
		case in.Do == "end":
			err = h.commands.EndTool(r.Context(), c, id)
		default:
			err = errx.Validation("do is ask, start or end")
		}
	}
	if err != nil {
		h.refuse(w, "tools", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (in callIn) ask() (bottool.Ask, error) {
	out := bottool.Ask{Action: in.Action, Arguments: in.Arguments}
	var err error
	if out.Tool, err = identity.ParseBotToolID(in.Tool); err != nil {
		return out, err
	}
	if out.Room, err = identity.ParseRoomID(in.Room); err != nil {
		return out, err
	}
	if out.Message, err = identity.ParseMessageID(in.Message); err != nil {
		return out, err
	}
	if in.Thread != "" {
		out.Thread, err = identity.ParseMessageID(in.Thread)
	}
	return out, err
}
