package teamhttp_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/team/adapters/teamhttp"
	"github.com/gofiber/fiber/v3"
)

type onboarding struct{ accepted team.Acceptance }

func (o *onboarding) Preview(_ context.Context, token string) (team.Preview, error) {
	if token != "good" {
		return team.Preview{}, team.ErrInvalidInvitation()
	}
	return team.Preview{Team: "Acme", Slug: "acme", Email: "n***@acme.test", ExpiresAt: time.Unix(0, 0).UTC(), PasswordRequired: true}, nil
}

func (o *onboarding) Accept(_ context.Context, in team.Acceptance) error {
	if in.Token != "good" {
		return team.ErrInvalidInvitation()
	}
	o.accepted = in
	return nil
}

func TestInvitation(t *testing.T) {
	o := &onboarding{}
	app := fiber.New(fiber.Config{Immutable: true, ErrorHandler: httpx.ErrorHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))})
	teamhttp.New(nil, nil, o, nil, nil).RegisterPublic(app.Group("/auth"))
	post := func(path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/auth/invitation/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	if got, body := post("preview", `{"token":"good"}`); got != 200 ||
		body != `{"team":"Acme","slug":"acme","email":"n***@acme.test","expires_at":"1970-01-01T00:00:00Z","password_required":true}` {
		t.Fatalf("preview: %d %s", got, body)
	}
	for path, bodies := range map[string]map[string]int{
		"preview": {`{"token":"bad"}`: 404, `{}`: 404, `{`: 400},
		"accept":  {`{"token":"bad"}`: 404, `{`: 400},
	} {
		for body, want := range bodies {
			if got, _ := post(path, body); got != want {
				t.Errorf("%s %s: %d, want %d", path, body, got, want)
			}
		}
	}
	if got, body := post("accept", `{"token":"good","name":"New","password":"secret"}`); got != 204 || body != "" {
		t.Fatalf("accept: %d %s", got, body)
	}
	if o.accepted != (team.Acceptance{Token: "good", Name: "New", Password: "secret"}) {
		t.Fatalf("accepted: %+v", o.accepted)
	}
}
