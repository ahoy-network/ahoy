package noticehttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/gofiber/fiber/v3"
)

// RegisterConnect mounts what connectors call. Programs that others wrote depend
// on it: fields are only added, and removing or renaming one is another version.
func (h *Handler) RegisterConnect(r fiber.Router) {
	r.Get("/", h.hello)
	r.Post("/messages", h.say)
	r.Post("/files", h.startFile)
	r.Put("/files/:id", h.appendFile)
	r.Get("/files/:id", h.file)
	r.Get("/outbox", h.outbox)
	r.Post("/outbox/:id", h.settle)
	r.Put("/tools", h.declare)
	r.Post("/calls/:id", h.answer)
	r.Put("/pairing", h.pair)
	r.Get("/pairing", h.pairingWanted)
	r.Put("/settings", h.declareSettings)
	r.Get("/settings", h.settings)
	r.Post("/settings", h.complain)
}

// Hello is the answer of GET /connect/v1, to try a key.
type Hello struct {
	Name string `json:"name"`
}

// From is who wrote a message outside of Ahoy. The id is what tells them from
// anyone else, as a phone number: what they may do goes by it. The name is only
// to show.
type From struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// By is who wrote a message in Ahoy.
type By struct {
	Name string `json:"name"`
}

// Incoming is the body of POST /connect/v1/messages.
type Incoming struct {
	ID     string            `json:"id"`
	Thread string            `json:"thread"`
	Title  string            `json:"title"`
	From   *From             `json:"from"`
	Team   bool              `json:"team"`  // from is of the team, writing from another program
	Quiet  bool              `json:"quiet"` // shown, and wakes no agent
	Wait   int               `json:"wait"`  // seconds in which whoever wrote it may write the rest
	Text   string            `json:"text"`
	Files  []identity.FileID `json:"files"`
}

// Posted is its answer.
type Posted struct {
	ID string `json:"id"` // the message, in Ahoy
}

// UploadRequest is the body of POST /connect/v1/files.
type UploadRequest struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Upload is a file on its way. Its parts go to PUT /connect/v1/files/:id?offset=.
type Upload struct {
	ID        string `json:"id"`
	Received  int64  `json:"received"`
	Ready     bool   `json:"ready"`
	PartBytes int    `json:"part_bytes"` // the most to send at once
}

// Outgoing is a message to send outside.
type Outgoing struct {
	ID     string      `json:"id"` // the same if it is given again
	Thread string      `json:"thread"`
	Text   string      `json:"text"`
	Files  []file.Info `json:"files"`
	By     By          `json:"by"`
}

// Customer is who a call is for. The same id through another connector may be
// somebody else, so an app looks for them by via and id.
type Customer struct {
	Via  string `json:"via"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Caller is who asks for a call. Ahoy says it, and the model of the agent cannot
// change it.
type Caller struct {
	Agent  string    `json:"agent"`            // its handle: ann/laptop, or helper for a bot
	Thread string    `json:"thread,omitempty"` // as this connector calls it, when it brought it
	From   *Customer `json:"from,omitempty"`
	// Message is the last one that the agent attends to of those that this
	// connector brought from outside, by the id that it was answered with.
	Message string `json:"message,omitempty"`
}

// Call is something that an agent asks the connector to do. It comes once.
type Call struct {
	ID        string          `json:"id"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Caller    Caller          `json:"caller"`
}

// Outbox is the answer of GET /connect/v1/outbox.
type Outbox struct {
	Items []Outgoing `json:"items"`
	Calls []Call     `json:"calls"`
}

// Declare is the body of PUT /connect/v1/tools.
type Declare struct {
	Tools *[]notice.Tool `json:"tools"` // an empty list takes them all out, and must be said
}

// Answer is the body of POST /connect/v1/calls/:id.
type Answer struct {
	State  string `json:"state"`  // done or failed
	Result string `json:"result"` // of one that was done, for the agent to read
	Error  string `json:"error"`
}

// Settle is the body of POST /connect/v1/outbox/:id.
type Settle struct {
	State string `json:"state"` // sent or failed
	Error string `json:"error"`
}

// strict reads a body, and names a field that does not exist: a connector is
// written against the guide, and a misspelt field would be lost in silence.
func strict(c fiber.Ctx, into any) error {
	in := json.NewDecoder(bytes.NewReader(c.Body()))
	in.DisallowUnknownFields()
	err := in.Decode(into)
	if err == nil {
		return nil
	}
	if name, unknown := strings.CutPrefix(err.Error(), "json: unknown field "); unknown {
		return errx.Validation("there is no field " + name)
	}
	var said *errx.Error
	if errx.As(err, &said) {
		return said
	}
	var wrong *json.UnmarshalTypeError
	if errors.As(err, &wrong) && wrong.Field != "" {
		return errx.Validation(wrong.Field+" cannot be a "+wrong.Value).WithDetail("field", wrong.Field)
	}
	return errx.Validation("the body is not the JSON that the guide says")
}

// later tells when to try again.
func later(c fiber.Ctx, err error) error {
	var ex *errx.Error
	if errx.As(err, &ex) && (ex.HTTPStatus == fiber.StatusTooManyRequests || ex.HTTPStatus == fiber.StatusServiceUnavailable) {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(60-time.Now().Second()))
	}
	return err
}

func (h *Handler) app(c fiber.Ctx) (notice.Source, error) {
	key, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
	if !ok {
		return notice.Source{}, notice.ErrInvalidKey()
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return h.connector.Authenticate(c.Context(), key)
}

func (h *Handler) hello(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	return c.JSON(Hello{Name: app.Name})
}

func (h *Handler) say(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var body Incoming
	if err := strict(c, &body); err != nil {
		return err
	}
	in := notice.Incoming{ID: body.ID, Thread: body.Thread, Title: body.Title, Ours: body.Team, Quiet: body.Quiet, Wait: body.Wait, Text: body.Text, Files: body.Files}
	if body.From != nil {
		in.From, in.FromID = body.From.Name, body.From.ID
		if strings.TrimSpace(in.From) == "" || strings.TrimSpace(in.FromID) == "" {
			return errx.Validation("from needs an id and a name").WithDetail("field", "from")
		}
	}
	id, err := h.connector.Say(c.Context(), app, in)
	if err != nil {
		return later(c, err)
	}
	return c.JSON(Posted{ID: id.String()})
}

func uploadOf(f file.File) Upload {
	return Upload{ID: f.ID.String(), Received: f.Received, Ready: f.Ready(), PartBytes: file.PartBytes}
}

func (h *Handler) startFile(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var body UploadRequest
	if err := strict(c, &body); err != nil {
		return err
	}
	f, err := h.connector.StartFile(c.Context(), app, file.Upload(body))
	if err != nil {
		return later(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(uploadOf(f))
}

func (h *Handler) appendFile(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseFileID(c.Params("id"))
	if err != nil {
		return file.NotFound()
	}
	offset, err := strconv.ParseInt(c.Query("offset", "0"), 10, 64)
	if err != nil {
		return errx.Validation("offset must say where the part goes")
	}
	f, err := h.connector.AppendFile(c.Context(), app, id, file.Part{Offset: offset, Data: c.Body()})
	if err != nil {
		return err
	}
	return c.JSON(uploadOf(f))
}

func (h *Handler) file(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseFileID(c.Params("id"))
	if err != nil {
		return file.NotFound()
	}
	info, content, err := h.connector.File(c.Context(), app, id)
	if err != nil {
		return err
	}
	return httpx.SendFile(c, httpx.File{Name: info.Name, Type: info.Type, Size: info.Size, Content: content})
}

func (h *Handler) outbox(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	found, err := h.connector.Outbox(c.Context(), app, h.waitFor)
	if err != nil {
		return err
	}
	out := Outbox{Items: make([]Outgoing, len(found.Messages)), Calls: make([]Call, len(found.Calls))}
	for i, x := range found.Calls {
		out.Calls[i] = callOf(x)
	}
	for i, x := range found.Messages {
		out.Items[i] = Outgoing{ID: x.ID.String(), Thread: x.Thread, Text: x.Text, Files: append([]file.Info{}, x.Files...), By: By{Name: x.By}}
	}
	return c.JSON(out)
}

func (h *Handler) settle(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseMessageID(c.Params("id"))
	if err != nil {
		return errx.NotFound("message not found")
	}
	var body Settle
	if err := strict(c, &body); err != nil {
		return err
	}
	if err := h.connector.Settle(c.Context(), app, id, message.Delivered{State: message.Delivery(body.State), Error: body.Error}); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func callOf(x notice.Requested) Call {
	out := Call{ID: x.ID.String(), Tool: x.Tool, Arguments: x.Arguments, Caller: Caller{Agent: x.Agent.Handle, Thread: x.Thread}}
	if x.Customer.ID != "" {
		out.Caller.From = &Customer{Via: x.Customer.Via.String(), ID: x.Customer.ID, Name: x.Customer.Name}
	}
	if !x.Attends.IsZero() {
		out.Caller.Message = x.Attends.String()
	}
	return out
}

func (h *Handler) declare(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var body Declare
	if err := strict(c, &body); err != nil {
		return err
	}
	if body.Tools == nil {
		return errx.Validation("tools is required; an empty list takes them all out").WithDetail("field", "tools")
	}
	if err := h.connector.Declare(c.Context(), app, *body.Tools); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *Handler) answer(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseConnectorCallID(c.Params("id"))
	if err != nil {
		return notice.ErrNoCall()
	}
	var body Answer
	if err := strict(c, &body); err != nil {
		return err
	}
	var out notice.Outcome
	switch {
	case body.State == "done" && body.Error == "":
		out = notice.Outcome{Done: true, Text: body.Result}
	case body.State == "failed" && body.Result == "":
		out.Text = body.Error
	default:
		return errx.Validation("state is done, with a result, or failed, with an error").WithDetail("field", "state")
	}
	if err := h.connector.Answer(c.Context(), app, id, out); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
