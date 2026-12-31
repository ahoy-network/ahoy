package appearancesvc_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/appearance"
	"github.com/ahoy-network/ahoy/server/internal/appearance/adapters/appearancemem"
	"github.com/ahoy-network/ahoy/server/internal/appearance/appearancesvc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestChoose(t *testing.T) {
	repo := appearancemem.New()
	svc := appearancesvc.New(repo, repo)
	tenant, ann := identity.NewTenantID(), identity.NewUserID()
	for _, theme := range []string{"gruvbox", "solarized-2", ""} {
		if err := svc.Choose(t.Context(), tenant, ann, appearance.Appearance{Theme: theme}); err != nil {
			t.Fatalf("%q: %v", theme, err)
		}
		if got, err := svc.Of(t.Context(), ann); err != nil || got.Theme != theme {
			t.Fatalf("got %q, want %q: %v", got.Theme, theme, err)
		}
	}
	for _, theme := range []string{"Gruvbox", "a b", "-a", "a;b", "<b>", strings.Repeat("a", 41)} {
		var e *errx.Error
		if err := svc.Choose(t.Context(), tenant, ann, appearance.Appearance{Theme: theme}); !errx.As(err, &e) || e.Type != errx.TypeValidation {
			t.Errorf("%q: %v, want a validation error", theme, err)
		}
	}
}
