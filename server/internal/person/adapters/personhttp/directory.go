package personhttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/gofiber/fiber/v3"
)

// Directory serves /people: whoever the caller finds in the team. It depends
// only on the Queries ports.
type Directory struct {
	people person.Queries
	rooms  room.Queries
}

// NewDirectory builds the handler.
func NewDirectory(people person.Queries, rooms room.Queries) *Directory {
	return &Directory{people: people, rooms: rooms}
}

// Register mounts the route on an authenticated router (e.g. /api/v1). The
// directory comes with reading rooms: it is who you find in them.
func (d *Directory) Register(r fiber.Router, guard httpx.Guard) {
	r.Get("/people", guard(permission.RoomRead), d.list)
}

func (d *Directory) list(c fiber.Ctx) error {
	p, err := httpx.PrincipalOf(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePagination(c)
	if err != nil {
		return err
	}
	circle, err := d.rooms.Circle(c.Context(), p.Tenant, p.User)
	if err != nil {
		return err
	}
	// Moments after their first sign-in the caller is not in the directory yet.
	me := person.Person{}
	if found, err := d.people.GetMany(c.Context(), p.Tenant, []identity.UserID{p.User}); err != nil {
		return err
	} else if len(found) == 1 {
		me = found[0]
	}
	res, err := d.people.List(c.Context(), p.Tenant, circle, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Person]{Items: make([]Person, 0, len(res.Items)), Page: res.Page}
	now := time.Now()
	for _, x := range res.Items {
		w := toWire(x)
		w.Guest = circle.IsGuest(x.User)
		online, seen := x.PresenceFor(me, now)
		w.Online = online
		if !seen.IsZero() {
			w.SeenAt = &seen
		}
		if x.HidesPresence || me.HidesPresence {
			w.LastSeenAt = x.CreatedAt
		}
		out.Items = append(out.Items, w)
	}
	return c.JSON(out)
}
