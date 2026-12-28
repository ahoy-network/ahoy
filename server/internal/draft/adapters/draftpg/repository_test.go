package draftpg_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/draft/adapters/draftpg"
	"github.com/ahoy-network/ahoy/server/internal/draft/drafttest"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/message/adapters/messagepg"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	drafttest.RunRepositoryContract(t, func(t *testing.T) (draft.Repository, func(identity.TenantID, identity.RoomID) identity.MessageID) {
		pool := dbtest.Pool(t)
		rooms, messages, seq := roompg.New(pool), messagepg.New(pool), map[identity.RoomID]int64{}
		return draftpg.New(pool), func(tenant identity.TenantID, in identity.RoomID) identity.MessageID {
			if seq[in] == 0 {
				r := room.New(tenant, room.Settings{Slug: "r-" + in.String()[:8], Name: "Room"}, time.Now())
				r.ID = in
				if err := rooms.Create(t.Context(), r); err != nil {
					t.Fatal(err)
				}
				if _, err := messages.Lock(t.Context(), tenant, in); err != nil {
					t.Fatal(err)
				}
			}
			seq[in]++
			m := message.Message{
				ID: identity.NewMessageID(), Tenant: tenant, Room: in, Seq: seq[in], Rev: seq[in], Body: "hi",
				Author: message.Author{Tenant: tenant, Participant: room.Participant{User: identity.NewUserID()}}, CreatedAt: time.Now(),
			}
			if err := messages.Add(t.Context(), m); err != nil {
				t.Fatal(err)
			}
			return m.ID
		}
	})
}
