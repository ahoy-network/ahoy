package noticepg_test

import (
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database/dbtest"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/notice/adapters/noticepg"
	"github.com/ahoy-network/ahoy/server/internal/notice/noticetest"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/room/adapters/roompg"
)

func TestPostgresRepositoryContract(t *testing.T) {
	dbtest.URL(t) // skip cleanly when AHOY_TEST_DATABASE_URL is unset
	noticetest.RunRepositoryContract(t, func(t *testing.T, rooms noticetest.Rooms) notice.Repository {
		pool := dbtest.Pool(t)
		for id, tenant := range rooms {
			r := room.New(tenant, room.Settings{Slug: "r-" + id.String()[:8], Name: "Room"}, time.Now())
			r.ID = id
			if err := roompg.New(pool).Create(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
		return noticepg.New(pool)
	})
}
