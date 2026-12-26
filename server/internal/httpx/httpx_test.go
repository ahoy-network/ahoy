package httpx_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

func TestErrorHandlerMapsEveryKind(t *testing.T) {
	var logs bytes.Buffer
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(&logs, nil)))})
	app.Use(requestid.New())
	routes := map[string]error{
		"/validation":   errx.Validation("bad"),
		"/unauthorized": errx.Unauthorized("who"),
		"/forbidden":    errx.Forbidden("no"),
		"/notfound":     errx.NotFound("gone"),
		"/conflict":     errx.Conflict("dup"),
		"/business":     errx.Business("rule"),
		"/external":     errx.External("down"),
		"/internal":     errx.Internal("secret detail"),
		"/plain":        errors.New("db password is hunter2"),
		"/fiber":        fiber.NewError(413, "too big"),
	}
	for path, err := range routes {
		app.Get(path, func(fiber.Ctx) error { return err })
	}
	want := map[string]struct {
		status int
		code   string
	}{
		"/validation": {400, "VALIDATION"}, "/unauthorized": {401, "AUTHORIZATION"}, "/forbidden": {403, "FORBIDDEN"},
		"/notfound": {404, "NOT_FOUND"}, "/conflict": {409, "CONFLICT"}, "/business": {422, "BUSINESS"},
		"/external": {502, "EXTERNAL"}, "/internal": {500, "INTERNAL"}, "/plain": {500, "INTERNAL"},
		"/fiber": {413, "VALIDATION"}, "/missing": {404, "NOT_FOUND"},
	}
	for path, w := range want {
		res, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		var body httpx.ErrorBody
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("%s: not JSON: %s", path, raw)
		}
		if res.StatusCode != w.status || body.Error.Code != w.code {
			t.Errorf("%s: got %d %s, want %d %s", path, res.StatusCode, body.Error.Code, w.status, w.code)
		}
		if body.Error.RequestID == "" {
			t.Errorf("%s: request id missing from error body", path)
		}
		if strings.Contains(string(raw), "hunter2") || strings.Contains(string(raw), "secret detail") {
			t.Errorf("%s: internal detail leaked: %s", path, raw)
		}
	}
	if !strings.Contains(logs.String(), "hunter2") {
		t.Error("the cause of an unhandled error must be logged")
	}
}

func TestPrincipalOfWithoutAuthentication(t *testing.T) {
	app := fiber.New(fiber.Config{ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	app.Get("/", func(c fiber.Ctx) error {
		_, err := httpx.PrincipalOf(c)
		return err
	})
	res, _ := app.Test(httptest.NewRequest("GET", "/", nil))
	if res.StatusCode != 401 {
		t.Fatalf("want 401, got %d", res.StatusCode)
	}
}
