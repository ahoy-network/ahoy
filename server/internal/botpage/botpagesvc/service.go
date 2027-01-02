// Package botpagesvc implements the ports of botpage.
package botpagesvc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botpage"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

// Service implements them.
type Service struct {
	packages botpack.Queries
	programs botpack.Programs
	panels   panel.Queries
	site     botpack.Site
	box      *secretbox.Box
	now      func() time.Time
}

var (
	_ botpage.Commands = (*Service)(nil)
	_ botpage.Queries  = (*Service)(nil)
)

// New builds the service. The box seals passes, visits and the tokens of panels,
// and nothing else.
func New(packages botpack.Queries, programs botpack.Programs, panels panel.Queries, site botpack.Site, box *secretbox.Box) *Service {
	return &Service{packages: packages, programs: programs, panels: panels, site: site, box: box, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// ticket is a pass, a visit or, with a room, the token of a panel. None serves
// for another, nor for another page.
type ticket struct {
	Visit bool            `json:"visit"`
	User  identity.UserID `json:"user"`
	Page  string          `json:"page"`
	Room  identity.RoomID `json:"room,omitzero"`
	Until time.Time       `json:"until"`
}

func (s *Service) seal(t ticket) (string, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return "", errx.Wrap(err, "write a pass", errx.TypeInternal)
	}
	sealed, err := s.box.Seal(raw)
	return base64.RawURLEncoding.EncodeToString(sealed), errx.Wrap(err, "seal a pass", errx.TypeInternal)
}

func (s *Service) open(sealed string, at botpack.PlacePage, visit bool) (ticket, error) {
	t, err := s.unseal(sealed, at)
	if err != nil || t.Visit != visit || !t.Room.IsZero() {
		return t, botpage.ErrClosed()
	}
	return t, nil
}

func (s *Service) unseal(sealed string, at botpack.PlacePage) (ticket, error) {
	var t ticket
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		return t, botpage.ErrClosed()
	}
	plain, err := s.box.Open(raw)
	if err != nil || json.Unmarshal(plain, &t) != nil || t.Page != s.site.Address(at) || !s.now().Before(t.Until) {
		return t, botpage.ErrClosed()
	}
	return t, nil
}

// Open returns the address of a page and a pass to it.
func (s *Service) Open(ctx context.Context, tenant identity.TenantID, owner identity.UserID, at botpack.PlacePage) (string, string, error) {
	page, err := s.find(ctx, tenant, at)
	if err != nil {
		return "", "", err
	}
	if page.Channel {
		return "", "", botpage.NotFound() // it opens in its channel
	}
	if err := s.inCharge(ctx, page, owner); err != nil {
		return "", "", err
	}
	address := s.site.Address(at)
	pass, err := s.seal(ticket{User: owner, Page: address, Until: s.now().Add(botpage.PassLasts)})
	return address, pass, err
}

// Show returns a panel and who looks at it.
func (s *Service) Show(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, ref panel.Ref) (botpage.Seen, error) {
	// First whether they see it: nothing else is said to anyone who does not.
	viewer, err := s.panels.See(ctx, tenant, user, in, ref)
	if err != nil {
		return botpage.Seen{}, err
	}
	page, err := s.find(ctx, tenant, botpack.PlacePage{Program: identity.ProgramOf(ref.Source), Page: ref.Page, Place: 1})
	if err != nil {
		return botpage.Seen{}, err
	}
	address := s.site.Address(page.PlacePage)
	token, err := s.seal(ticket{User: user, Page: address, Room: in, Until: s.now().Add(botpage.ViewLasts)})
	return botpage.Seen{Address: address + page.Path, Token: token, Viewer: viewer}, err
}

// Viewer returns who a token is of, if they still see that panel.
func (s *Service) Viewer(ctx context.Context, page botpage.Page, token string) (panel.Viewer, error) {
	t, err := s.unseal(token, page.PlacePage)
	if err != nil {
		return panel.Viewer{}, err
	}
	if !page.Channel || t.Room.IsZero() {
		return panel.Viewer{}, botpage.ErrClosed()
	}
	v, err := s.panels.See(ctx, page.Tenant, t.User, t.Room, panel.Ref{Source: identity.NoticeSourceOf(page.Program), Page: page.Page})
	if isNotFound(err) {
		return v, botpage.ErrClosed()
	}
	return v, err
}

// Enter changes a pass for a visit.
func (s *Service) Enter(ctx context.Context, page botpage.Page, pass string) (string, error) {
	if page.Channel {
		return "", botpage.ErrClosed()
	}
	t, err := s.open(pass, page.PlacePage, false)
	if err != nil {
		return "", err
	}
	if err := s.inCharge(ctx, page, t.User); err != nil {
		return "", err
	}
	t.Visit, t.Until = true, s.now().Add(botpage.VisitLasts)
	return s.seal(t)
}

// Find returns the page that a host names.
func (s *Service) Find(ctx context.Context, host string) (botpage.Page, error) {
	at, ok := s.site.Read(host)
	if !ok {
		return botpage.Page{}, botpage.NotFound()
	}
	tenant, err := s.packages.TenantOf(ctx, at.Program)
	if err != nil {
		return botpage.Page{}, hidden(err)
	}
	return s.find(ctx, tenant, at)
}

func (s *Service) find(ctx context.Context, tenant identity.TenantID, at botpack.PlacePage) (botpage.Page, error) {
	setup, err := s.packages.Of(ctx, tenant, at.Program)
	if err != nil {
		return botpage.Page{}, hidden(err)
	}
	p, ok := setup.Manifest.Page(at.Page)
	if _, places := setup.AtOnce(); !ok || !s.site.Has() || !setup.Serves(p) || at.Place < 1 || at.Place > places {
		return botpage.Page{}, botpage.NotFound()
	}
	known, err := s.programs.Look(ctx, tenant, []identity.ProgramID{at.Program})
	if err != nil {
		return botpage.Page{}, err
	}
	if whose := known[at.Program]; whose.Gone || whose.Away {
		return botpage.Page{}, botpage.NotFound()
	}
	page := botpage.Page{PlacePage: at, Tenant: tenant, Port: p.Port, Path: p.Path, Public: p.Access == botpack.AccessPublic, Channel: p.Access == botpack.AccessChannel, Beside: p.Beside.Mode != ""}
	if page.Channel {
		on, err := s.panels.Shown(ctx, tenant, panel.Ref{Source: identity.NoticeSourceOf(at.Program), Page: at.Page})
		if err != nil {
			return botpage.Page{}, err
		}
		if !on {
			return botpage.Page{}, botpage.NotFound()
		}
	}
	return page, nil
}

// Check says whether a visit goes on.
func (s *Service) Check(ctx context.Context, page botpage.Page, visit string) error {
	if page.Public || page.Channel {
		return nil
	}
	t, err := s.open(visit, page.PlacePage, true)
	if err != nil {
		return err
	}
	if err := s.inCharge(ctx, page, t.User); isNotFound(err) {
		return botpage.ErrClosed()
	} else if err != nil {
		return err
	}
	return nil
}

func (s *Service) inCharge(ctx context.Context, page botpage.Page, user identity.UserID) error {
	_, err := s.programs.Get(ctx, page.Tenant, user, page.Program)
	return hidden(err)
}

// hidden says the same of everything that is not there.
func hidden(err error) error {
	if isNotFound(err) {
		return botpage.NotFound()
	}
	return err
}

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}
