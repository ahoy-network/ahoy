package panelpg_test

import (
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticepg"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/panel/adapters/panelpg"
	"github.com/ahoy-network/ahoy/server/internal/panel/paneltest"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	paneltest.RunRepositoryContract(t, func(t *testing.T, places ...paneltest.Place) panel.Repository {
		pool := dbtest.Pool(t)
		box, err := secretbox.New(strings.Repeat("k", secretbox.MinSecretLen))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range places {
			r := room.New(p.Tenant, room.Settings{Slug: "r-" + p.Room.String()[:8], Name: "Room"}, time.Now())
			r.ID = p.Room
			if err := roompg.New(pool).Create(t.Context(), r); err != nil {
				t.Fatal(err)
			}
			for _, id := range p.Connectors {
				if err := noticepg.New(pool, box).Create(t.Context(), notice.Source{
					ID: id, Tenant: p.Tenant, Room: p.Room, Kind: notice.KindApp, Name: "Bookings", Hash: []byte(id.String()), CreatedBy: identity.NewUserID(), CreatedAt: time.Now(),
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		return panelpg.New(pool)
	})
}
