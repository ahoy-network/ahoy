package personhttp

import (
	"github.com/ahoy-network/ahoy/server/internal/httpx"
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
	res, err := d.people.List(c.Context(), p.Tenant, circle, page)
	if err != nil {
		return err
	}
	out := query.Paginated[Person]{Items: make([]Person, 0, len(res.Items)), Page: res.Page}
	for _, x := range res.Items {
		w := toWire(x)
		w.Guest = circle.IsGuest(x.User)
		out.Items = append(out.Items, w)
	}
	return c.JSON(out)
}
