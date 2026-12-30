package noticehttp

import (
	"context"
	"slices"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/gofiber/fiber/v3"
)

// Recipe is what a recipe says about itself.
type Recipe struct {
	ID     string        `json:"id,omitempty"` // of one that comes with Ahoy
	Name   string        `json:"name"`
	About  string        `json:"about"`
	Setup  string        `json:"setup"`  // what to do in the service, in Markdown
	Signed string        `json:"signed"` // ours or theirs, by who makes the key; empty when nothing is signed
	Events []RecipeEvent `json:"events"`
}

// RecipeEvent is something that it can tell.
type RecipeEvent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Usual bool   `json:"usual"` // chosen at first
}

// Reading is the recipe of a source, and what was chosen of it.
type Reading struct {
	Recipe
	Text   string   `json:"text,omitempty"` // of one that does not come with Ahoy
	Chosen []string `json:"chosen"`
	// NeedsKey says that nothing gets in until someone writes the signing key.
	NeedsKey bool `json:"needs_key"`
}

// ChangeRequest is the body of PATCH /rooms/:id/notices/:source. What is not
// there stays.
type ChangeRequest struct {
	RecipeText *string   `json:"recipe_text"`
	Events     *[]string `json:"events"`
	SigningKey *string   `json:"signing_key"`
}

// TryRequest is the body of POST /rooms/:id/notices/try. Without a body it only
// reads the recipe.
type TryRequest struct {
	Recipe     string            `json:"recipe"`
	RecipeText string            `json:"recipe_text"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

// Tried is its answer. Event is empty when what was sent is none of its events.
type Tried struct {
	Recipe Recipe       `json:"recipe"`
	Event  *RecipeEvent `json:"event,omitempty"`
	Thread string       `json:"thread,omitempty"`
	Text   string       `json:"text,omitempty"` // as it is posted, with its title
}

func recipeOf(id string, r notice.Recipe) Recipe {
	out := Recipe{ID: id, Name: r.Name, About: r.About, Setup: r.Setup, Events: make([]RecipeEvent, len(r.Events))}
	if r.Signature != nil {
		out.Signed = "theirs"
		if r.Signature.Ours() {
			out.Signed = "ours"
		}
	}
	for i, e := range r.Events {
		out.Events[i] = RecipeEvent{ID: e.ID, Name: e.Name, Usual: !e.Optional}
	}
	return out
}

func readingOf(s notice.Source) *Reading {
	if s.Recipe.None() {
		return nil
	}
	out := &Reading{Recipe: Recipe{ID: s.Recipe.Known, Name: s.Name, Events: []RecipeEvent{}}, Text: s.Recipe.Own, Chosen: slices.Concat([]string{}, s.Events)}
	if r, err := s.Recipe.Recipe(); err == nil {
		out.Recipe, out.NeedsKey = recipeOf(s.Recipe.Known, r), r.Signature != nil && s.SignKey == ""
	}
	return out
}

func headersOf(c fiber.Ctx) map[string]string {
	out := map[string]string{}
	for name, values := range c.GetReqHeaders() {
		out[strings.ToLower(name)] = strings.Join(values, ", ")
	}
	return out
}

func (h *Handler) recipes(c fiber.Ctx) error {
	all := notice.KnownRecipes()
	out := make([]Recipe, len(all))
	for i, k := range all {
		out[i] = recipeOf(k.ID, k.Recipe)
	}
	return c.JSON(fiber.Map{"items": out})
}

func (h *Handler) try(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	var body TryRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	headers := map[string]string{}
	for name, value := range body.Headers {
		headers[strings.ToLower(strings.TrimSpace(name))] = strings.TrimSpace(value)
	}
	got, err := h.queries.Try(c.Context(), p.Tenant, p.User, in, notice.Try{Recipe: notice.Written{Known: body.Recipe, Own: body.RecipeText}, Body: []byte(body.Body), Headers: headers})
	if err != nil {
		return err
	}
	out := Tried{Recipe: recipeOf(body.Recipe, got.Recipe)}
	if got.Is {
		e := got.Told.Event
		out.Event = &RecipeEvent{ID: e.ID, Name: e.Name, Usual: !e.Optional}
		out.Thread, out.Text = got.Told.Said.Thread, notice.Titled(got.Told.Said.Title, got.Told.Text)
	}
	return c.JSON(out)
}

func (h *Handler) edit(c fiber.Ctx) error {
	var body ChangeRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	return h.change(c, func(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID) error {
		return h.commands.Change(ctx, tenant, user, in, id, notice.Change{Own: body.RecipeText, Events: body.Events, SignKey: body.SigningKey})
	})
}
