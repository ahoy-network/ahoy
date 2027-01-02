package gatewaymcp

import (
	"encoding/json"
	"net/http"

	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

// turnPath is where `ahoy bot` hears whether its person has what only one can
// use, says that it stopped, and asks for them.
const turnPath = "/mcp/turn"

type turnOut struct {
	Mark string `json:"mark"`
	// Has is whether the bot has anything that is used by turns.
	Has       bool         `json:"has"`
	BotCanAsk bool         `json:"bot_can_ask"`
	State     string       `json:"state"` // bot, stopping or taken
	Ended     string       `json:"ended"` // how the last turn of the person did
	Note      string       `json:"note"`
	Revision  int64        `json:"revision"`
	Answers   []turnAnswer `json:"answers"`
}

type turnAnswer struct {
	ID      string `json:"id"`
	Room    string `json:"room_id"`
	Message string `json:"message_id"`
	Thread  string `json:"thread_id,omitempty"`
	Text    string `json:"text"`
	Answer  string `json:"answer"` // done or not
	Note    string `json:"note"`
}

// turnIn is what a bot says: that it stopped, that it needs its person, or that
// it goes on with an answer.
type turnIn struct {
	Do      string `json:"do"`
	Run     string `json:"run"` // for stopped
	ID      string `json:"id"`  // for heard
	Room    string `json:"room_id"`
	Message string `json:"message_id"`
	Thread  string `json:"thread_id"`
	Text    string `json:"text"`
}

func (h *Handler) turn(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		http.Error(w, "say which session this is in "+sessionHeader, http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.whoseTurn(w, r, c)
	case http.MethodPut:
		h.sayTurn(w, r, c)
	default:
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "use GET to wait and PUT to tell", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) whoseTurn(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	now, err := h.commands.Turn(r.Context(), c, botturn.Run(r.URL.Query().Get("run")), r.URL.Query().Get("have"), h.waitFor)
	if err != nil {
		h.refuse(w, "turn", err)
		return
	}
	out := turnOut{
		Mark: now.Mark(), Has: now.Has, BotCanAsk: now.BotCanAsk, State: string(now.State), Ended: string(now.Ended), Note: now.Note,
		Revision: now.Revision, Answers: make([]turnAnswer, len(now.Answers)),
	}
	for i, a := range now.Answers {
		out.Answers[i] = turnAnswer{ID: a.ID.String(), Room: a.Room.String(), Message: a.Message.String(), Text: a.Text, Answer: string(a.Answer), Note: a.Note}
		if !a.Thread.IsZero() {
			out.Answers[i].Thread = a.Thread.String()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func (h *Handler) sayTurn(w http.ResponseWriter, r *http.Request, c gateway.Connection) {
	var in turnIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&in); err != nil {
		http.Error(w, "send it as JSON", http.StatusBadRequest)
		return
	}
	var err error
	switch in.Do {
	case "stopped":
		err = h.commands.StoppedTurn(r.Context(), c, botturn.Run(in.Run))
	case "ask":
		var ask botturn.NewAsk
		if ask, err = in.ask(); err == nil {
			err = h.commands.AskTurn(r.Context(), c, ask)
		}
	case "heard":
		var id identity.BotAskID
		if id, err = identity.ParseBotAskID(in.ID); err == nil {
			err = h.commands.HeardTurn(r.Context(), c, id)
		}
	default:
		err = errx.Validation("do is stopped, ask or heard")
	}
	if err != nil {
		h.refuse(w, "turn", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (in turnIn) ask() (botturn.NewAsk, error) {
	out := botturn.NewAsk{Text: in.Text}
	var err error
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
