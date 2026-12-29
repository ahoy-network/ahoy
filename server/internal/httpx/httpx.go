// Package httpx holds the transport helpers shared by every HTTP adapter:
// the one error mapper (errx -> JSON), principal/tenant access on the Fiber
// context, the permission Guard type and pagination parsing. It is a
// foundation package: it imports no domain code.
package httpx

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

type principalKey struct{}

// ErrorBody is the wire shape of every error response.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the content of ErrorBody.
type ErrorDetail struct {
	Code      string         `json:"code"`
	Type      string         `json:"type"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
}

// ErrorHandler is the single place errors become HTTP responses. Typed errx
// errors keep their status; *fiber.Error (router 404/405, body limits) keep
// theirs; everything else is a generic 500 whose cause is only logged.
func ErrorHandler(log *slog.Logger) fiber.ErrorHandler {
	return func(c fiber.Ctx, err error) error {
		rid := requestid.FromContext(c)
		var ex *errx.Error
		var fe *fiber.Error
		switch {
		case errors.As(err, &ex):
			if ex.HTTPStatus >= 500 {
				log.Error("request failed", "request_id", rid, "path", LogPath(c), "err", err)
			}
		case errors.As(err, &fe):
			t := errx.TypeValidation
			switch {
			case fe.Code == fiber.StatusNotFound:
				t = errx.TypeNotFound
			case fe.Code >= 500:
				t = errx.TypeInternal
			}
			ex = errx.New(fe.Message, t)
			ex.HTTPStatus = fe.Code
			if fe.Code == fiber.StatusMethodNotAllowed {
				ex.Code = "METHOD_NOT_ALLOWED"
			}
		default:
			log.Error("unhandled error", "request_id", rid, "path", LogPath(c), "err", err)
			ex = errx.Internal("an unexpected error occurred")
		}
		if ex.HTTPStatus >= 500 && ex.Type == errx.TypeInternal {
			ex = errx.Internal("an unexpected error occurred") // never echo internals
		}
		return c.Status(ex.HTTPStatus).JSON(ErrorBody{Error: ErrorDetail{
			Code: ex.Code, Type: string(ex.Type), Message: ex.Message, Details: ex.Details, RequestID: rid,
		}})
	}
}

// Hooks is where other systems post. The rest of the path is a secret.
const Hooks = "/hooks/"

// LogPath is the path of a request without the secret it may have. The router
// takes capitals too, and what it refuses is logged as well.
func LogPath(c fiber.Ctx) string {
	if strings.Contains(strings.ToLower(c.Path()), Hooks) {
		return Hooks + "…"
	}
	return c.Path()
}

// SetPrincipal stores the authenticated caller on the request.
func SetPrincipal(c fiber.Ctx, p identity.Principal) { c.Locals(principalKey{}, p) }

// PrincipalOf returns the caller set by the auth middleware.
func PrincipalOf(c fiber.Ctx) (identity.Principal, error) {
	p, ok := c.Locals(principalKey{}).(identity.Principal)
	if !ok {
		return identity.Principal{}, errx.Unauthorized("authentication required")
	}
	return p, nil
}

// Where the API is mounted: for the team someone signed in to, and for the one
// in the address.
const (
	API     = "/api/v1"
	TeamAPI = API + "/s/:" + teamParam

	teamParam = "team"
)

// TeamOf returns the address of the team a route names, or "".
func TeamOf(c fiber.Ctx) string { return c.Params(teamParam) }

// SetLocation tells where in the API what a request created is, in the same
// team.
func SetLocation(c fiber.Ctx, path string) {
	base := API
	if t := TeamOf(c); t != "" {
		base += "/s/" + t
	}
	c.Set(fiber.HeaderLocation, base+path)
}

// Guard builds a route handler that requires a permission. The auth module
// supplies it (backed by the Authorizer port); adapters of other domains only
// ever see this type.
type Guard func(permission.Permission) fiber.Handler

// ParsePagination reads ?limit&offset; invalid values are validation errors.
func ParsePagination(c fiber.Ctx) (query.Pagination, error) {
	var p query.Pagination
	for _, f := range []struct {
		name string
		dst  *int
		min  int
	}{{"limit", &p.Limit, 1}, {"offset", &p.Offset, 0}} {
		raw := c.Query(f.name)
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < f.min {
			return p, errx.Validation(f.name + " must be an integer >= " + strconv.Itoa(f.min))
		}
		*f.dst = n
	}
	return p.Normalize(), nil
}
