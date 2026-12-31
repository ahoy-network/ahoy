// Package panelsvc implements panel.Commands and panel.Queries.
package panelsvc

import (
	"context"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// Deps are what the service needs.
type Deps struct {
	Repository panel.Repository
	Rooms      room.Queries
	Guests     team.Guests
	Places     team.Places
	Connectors notice.Programs
	Packages   botpack.Queries
	Site       botpack.Site
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of panels.
type Service struct {
	d   Deps
	now func() time.Time
}

var (
	_ panel.Commands = (*Service)(nil)
	_ panel.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{d: d, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

// Set shows or hides a panel.
func (s *Service) Set(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, input panel.Set) (panel.View, error) {
	if err := input.Validate(); err != nil {
		return panel.View{}, err
	}
	access, err := s.d.Rooms.Access(ctx, tenant, room.Participant{User: user}, in)
	if err != nil {
		return panel.View{}, err
	}
	if !access.Can(room.ActionManage) {
		return panel.View{}, errx.Forbidden("only who manages the channel decides which panels it has")
	}
	v, err := s.find(ctx, tenant, in, input.Ref)
	if err != nil {
		return panel.View{}, err
	}
	v.Shown, v.Guests, v.UpdatedBy, v.UpdatedAt = input.Shown, input.Guests, user, s.now()
	return v, s.d.Tx.Do(ctx, func(ctx context.Context) error {
		changed, err := s.d.Repository.Save(ctx, v.Panel)
		if err != nil || !changed {
			return err
		}
		return s.d.Events.Publish(ctx, panel.NewChanged(v.Panel))
	})
}

// List returns the panels that user finds in a room.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID) ([]panel.View, error) {
	access, err := s.d.Rooms.Access(ctx, tenant, room.Participant{User: user}, in)
	if err != nil {
		return nil, err
	}
	all, err := s.of(ctx, tenant, in)
	if err != nil || access.Can(room.ActionManage) || len(all) == 0 {
		return all, err
	}
	guest, err := s.d.Guests.IsGuest(ctx, tenant, user)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(v panel.View) bool { return !v.SeenBy(guest) }), nil
}

// See returns who user is for a panel. It is asked on every request that a
// panel makes, so leaving the room, or hiding it, counts at once.
func (s *Service) See(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, ref panel.Ref) (panel.Viewer, error) {
	standing, err := s.d.Places.Recent(ctx, tenant, user)
	if err != nil {
		return panel.Viewer{}, err
	}
	if !standing.Has(permission.RoomRead) {
		return panel.Viewer{}, panel.NotFound()
	}
	who := room.Participant{User: user}
	access, err := s.d.Rooms.Access(ctx, tenant, who, in)
	if err != nil {
		return panel.Viewer{}, hidden(err)
	}
	v, err := s.find(ctx, tenant, in, ref)
	if err != nil {
		return panel.Viewer{}, err
	}
	guest := standing.Guest()
	if !v.SeenBy(guest) {
		return panel.Viewer{}, panel.NotFound()
	}
	names, err := s.d.Rooms.Names(ctx, tenant, []room.Participant{who})
	if err != nil {
		return panel.Viewer{}, err
	}
	return panel.Viewer{User: user, Name: names[who].Name, Room: in, Slug: access.Room.Slug, Role: access.Member.Role, Guest: guest}, nil
}

// Shown reports whether a panel is on where its connector is.
func (s *Service) Shown(ctx context.Context, tenant identity.TenantID, ref panel.Ref) (bool, error) {
	app, err := s.app(ctx, tenant, ref.Source)
	if err == nil {
		var v panel.View
		v, err = s.in(ctx, app, ref)
		if err == nil {
			return v.Shown, nil
		}
	}
	if isNotFound(err) {
		return false, nil
	}
	return false, err
}

// Forget takes out what was decided about the panels of a connector before it
// was moved. What was decided later, where it is now, stays.
func (s *Service) Forget(ctx context.Context, tenant identity.TenantID, source identity.NoticeSourceID, moved time.Time) error {
	return s.d.Repository.Forget(ctx, tenant, source, moved)
}

// find returns a panel of a room. It is asked on every request of a panel, so
// it looks at its connector alone.
func (s *Service) find(ctx context.Context, tenant identity.TenantID, in identity.RoomID, ref panel.Ref) (panel.View, error) {
	app, err := s.app(ctx, tenant, ref.Source)
	if err != nil {
		return panel.View{}, err
	}
	if app.Room != in {
		return panel.View{}, panel.NotFound()
	}
	return s.in(ctx, app, ref)
}

func (s *Service) app(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Source, error) {
	apps, err := s.d.Connectors.Apps(ctx, tenant, []identity.NoticeSourceID{id})
	if err != nil {
		return notice.Source{}, err
	}
	if len(apps) == 0 {
		return notice.Source{}, panel.NotFound()
	}
	return apps[0], nil
}

// in returns a panel of a connector, where the connector is.
func (s *Service) in(ctx context.Context, app notice.Source, ref panel.Ref) (panel.View, error) {
	decided, err := s.d.Repository.List(ctx, app.Tenant, app.Room)
	if err != nil {
		return panel.View{}, err
	}
	all, err := s.declared(ctx, app, decided)
	if err != nil {
		return panel.View{}, err
	}
	i := slices.IndexFunc(all, func(v panel.View) bool { return v.Ref == ref })
	if i < 0 {
		return panel.View{}, panel.NotFound()
	}
	return all[i], nil
}

// of returns the panels of every connector of a room.
func (s *Service) of(ctx context.Context, tenant identity.TenantID, in identity.RoomID) ([]panel.View, error) {
	out := []panel.View{}
	apps, err := s.d.Connectors.In(ctx, tenant, in)
	if err != nil || len(apps) == 0 {
		return out, err
	}
	decided, err := s.d.Repository.List(ctx, tenant, in)
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		these, err := s.declared(ctx, app, decided)
		if err != nil {
			return nil, err
		}
		out = append(out, these...)
	}
	return out, nil
}

// declared returns the panels that a connector has now, with what was decided
// about each. One that runs outside of Ahoy has none, nor has any in a server
// without a place for pages.
func (s *Service) declared(ctx context.Context, app notice.Source, decided []panel.Panel) ([]panel.View, error) {
	if !s.d.Site.Has() {
		return nil, nil
	}
	setup, err := s.d.Packages.Of(ctx, app.Tenant, identity.ProgramOf(app.ID))
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []panel.View
	for _, page := range setup.Manifest.Pages {
		if page.Access != botpack.AccessChannel {
			continue
		}
		p := panel.Panel{Ref: panel.Ref{Source: app.ID, Page: page.ID}, Tenant: app.Tenant, Room: app.Room}
		if i := slices.IndexFunc(decided, func(d panel.Panel) bool { return d.Ref == p.Ref }); i >= 0 {
			p = decided[i]
		}
		out = append(out, panel.View{Panel: p, Name: page.Name, Connector: app.Name})
	}
	return out, nil
}

// hidden says the same of a room that the caller may not see and of one where
// they are not.
func hidden(err error) error {
	var e *errx.Error
	if errx.As(err, &e) && (e.Type == errx.TypeNotFound || e.Code == "FORBIDDEN") {
		return panel.NotFound()
	}
	return err
}

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}
