package noticehttp

import (
	"strconv"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/setting"
	"github.com/gofiber/fiber/v3"
)

// DeclareSettings is the body of PUT /connect/v1/settings.
type DeclareSettings struct {
	Settings *[]setting.Spec `json:"settings"` // an empty list takes them all out, and must be said
}

// Values is what a connector gets of its settings, with its secrets.
type Values struct {
	Revision int64             `json:"revision"`
	Values   map[string]string `json:"values"`
}

// Complaint is the body of POST /connect/v1/settings.
type Complaint struct {
	Revision int64              `json:"revision"`
	Problems *map[string]string `json:"problems"` // an empty one says that all is well
}

// Configured is the settings of a connector for an administrator.
type Configured struct {
	Settings  []Configurable `json:"settings"`
	Taken     bool           `json:"taken"`     // the connector has what is here
	Connected bool           `json:"connected"` // the connector is there to take a change
}

// Configurable is a setting of a connector.
type Configurable struct {
	setting.Field
	Missing bool   `json:"missing,omitempty"` // the connector needs it, and it has no value
	Problem string `json:"problem,omitempty"` // why the connector cannot use it
}

// ConfigureRequest is the body of PATCH /admin/connectors/:source/settings.
// What is absent does not change, and null goes back to the default.
type ConfigureRequest struct {
	Values map[string]*string `json:"values"`
}

func valuesTo(c fiber.Ctx, got notice.Configuration) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(Values{Revision: got.Revision, Values: got.Values()})
}

func (h *Handler) declareSettings(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var body DeclareSettings
	if err := strict(c, &body); err != nil {
		return err
	}
	if body.Settings == nil {
		return errx.Validation("settings is required, and may be an empty list").WithDetail("field", "settings")
	}
	got, err := h.connector.DeclareSettings(c.Context(), app, *body.Settings)
	if err != nil {
		return err
	}
	return valuesTo(c, got)
}

func (h *Handler) settings(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var after int64
	if text := c.Query("after"); text != "" {
		if after, err = strconv.ParseInt(text, 10, 64); err != nil || after < 0 {
			return errx.Validation("after is the revision that you have").WithDetail("field", "after")
		}
	}
	got, err := h.connector.Settings(c.Context(), app, after, h.waitFor)
	if err != nil {
		return err
	}
	return valuesTo(c, got)
}

func (h *Handler) complain(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var body Complaint
	if err := strict(c, &body); err != nil {
		return err
	}
	if body.Problems == nil {
		return errx.Validation("problems is required, and may be empty").WithDetail("field", "problems")
	}
	if err := h.connector.Complain(c.Context(), app, body.Revision, *body.Problems); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func configuredTo(c fiber.Ctx, got notice.ConfigurationView) error {
	out := Configured{Settings: make([]Configurable, len(got.Specs)), Taken: got.Taken == got.Revision, Connected: got.Connected}
	for i, s := range got.Specs {
		_, chosen := got.Chosen[s.ID]
		out.Settings[i] = Configurable{Field: s.Show(got.Value(s), chosen), Missing: got.Lacks(s), Problem: got.Problems[s.ID]}
	}
	return c.JSON(out)
}

func (h *Handler) configured(c fiber.Ctx) error {
	p, id, err := anySource(c)
	if err != nil {
		return err
	}
	got, err := h.admin.Configured(c.Context(), p.Tenant, p.User, id)
	if err != nil {
		return err
	}
	return configuredTo(c, got)
}

func (h *Handler) configure(c fiber.Ctx) error {
	p, id, err := anySource(c)
	if err != nil {
		return err
	}
	var body ConfigureRequest
	if err := c.Bind().JSON(&body); err != nil {
		return errx.Validation("request body must be valid JSON")
	}
	got, err := h.admin.Configure(c.Context(), p.Tenant, p.User, id, body.Values)
	if err != nil {
		return err
	}
	return configuredTo(c, got)
}
