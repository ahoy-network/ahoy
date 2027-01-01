package roomsvc_test

import (
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/platform/adapters/platformoss"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

func TestWhoCreatesRooms(t *testing.T) {
	w := newWorld(t, platformoss.UnlimitedPlans{}, "boss", "ann", "bob", "guest")
	for who, role := range map[string]string{"boss": permission.RoleAdmin, "guest": permission.RoleGuest} {
		if err := w.team.SetRole(ctx, w.tenant, w.users[who], role); err != nil {
			t.Fatal(err)
		}
	}
	set := func(who room.Creators, people ...string) (room.Creation, error) {
		c := room.Creation{Who: who}
		for _, p := range people {
			c.People = append(c.People, w.users[p])
		}
		return w.svc.SetCreation(ctx, w.tenant, w.users["boss"], c)
	}
	n := 0
	allowed := func(when string, want ...string) {
		t.Helper()
		for user, id := range w.users {
			may := false
			for _, u := range want {
				may = may || u == user
			}
			if got, err := w.svc.MayCreate(ctx, w.tenant, id); err != nil || got != may {
				t.Errorf("%s: %s may create: %v, want %v (%v)", when, user, got, may, err)
			}
			n++
			_, err := w.svc.Create(ctx, w.tenant, id, room.Settings{Slug: "room-" + string(rune('a'+n)), Name: "Room"})
			if may && err != nil || !may && code(err) != "FORBIDDEN" {
				t.Errorf("%s: %s creates: %v, want allowed %v", when, user, err, may)
			}
		}
	}

	allowed("by default", "boss", "ann", "bob")
	if _, err := set(room.CreatorsAdmins); err != nil {
		t.Fatal(err)
	}
	allowed("only administrators", "boss")
	// Twice the same person is once.
	if got, err := set(room.CreatorsChosen, "ann", "ann"); err != nil || len(got.People) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	allowed("the chosen ones", "boss", "ann")
	if last := w.events.Types(); last[len(last)-1] != room.EventCreated || !contains(last, room.EventCreationChanged) {
		t.Errorf("events %v", last)
	}

	for name, try := range map[string]func() (room.Creation, error){
		"a guest":     func() (room.Creation, error) { return set(room.CreatorsChosen, "guest") },
		"another one": func() (room.Creation, error) { return set("nobody") },
		"a stranger": func() (room.Creation, error) {
			return w.svc.SetCreation(ctx, w.tenant, w.users["boss"], room.Creation{Who: room.CreatorsChosen, People: []identity.UserID{identity.NewUserID()}})
		},
	} {
		if _, err := try(); code(err) != "VALIDATION" {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	// Whoever left is not told, and creates nothing.
	w.team.Remove(w.users["ann"])
	if got, err := w.svc.Creation(ctx, w.tenant, w.users["boss"]); err != nil || got.Who != room.CreatorsChosen || len(got.People) != 0 {
		t.Errorf("after she left: %+v %v", got, err)
	}
	// An answer that did not come is no permission.
	w.team.Fail(errx.External("down"))
	if got, err := w.svc.MayCreate(ctx, w.tenant, w.users["bob"]); err == nil || got {
		t.Errorf("without an answer: %v %v", got, err)
	}
}

func contains(all []string, one string) bool {
	for _, x := range all {
		if x == one {
			return true
		}
	}
	return false
}
