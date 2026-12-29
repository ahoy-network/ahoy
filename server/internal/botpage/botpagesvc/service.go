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
	"github.com/ahoy-network/ahoy/server/internal/secretbox"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Service implements them.
type Service struct {
	packages   botpack.Queries
	workspaces workspace.Queries
	site       botpack.Site
	box        *secretbox.Box
	now        func() time.Time
}

var (
	_ botpage.Commands = (*Service)(nil)
	_ botpage.Queries  = (*Service)(nil)
)

// New builds the service. The box seals passes and visits, and nothing else.
func New(packages botpack.Queries, workspaces workspace.Queries, site botpack.Site, box *secretbox.Box) *Service {
	return &Service{packages: packages, workspaces: workspaces, site: site, box: box, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// ticket is a pass or a visit. Neither serves for the other, nor for another
// page.
type ticket struct {
	Visit bool            `json:"visit"`
	User  identity.UserID `json:"user"`
	Page  string          `json:"page"`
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
	var t ticket
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		return t, botpage.ErrClosed()
	}
	plain, err := s.box.Open(raw)
	if err != nil || json.Unmarshal(plain, &t) != nil || t.Visit != visit || t.Page != s.site.Address(at) || !s.now().Before(t.Until) {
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
	if err := s.inCharge(ctx, page, owner); err != nil {
		return "", "", err
	}
	address := s.site.Address(at)
	pass, err := s.seal(ticket{User: owner, Page: address, Until: s.now().Add(botpage.PassLasts)})
	return address, pass, err
}

// Enter changes a pass for a visit.
func (s *Service) Enter(ctx context.Context, page botpage.Page, pass string) (string, error) {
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
	tenant, err := s.packages.TenantOf(ctx, at.Workspace)
	if err != nil {
		return botpage.Page{}, hidden(err)
	}
	return s.find(ctx, tenant, at)
}

func (s *Service) find(ctx context.Context, tenant identity.TenantID, at botpack.PlacePage) (botpage.Page, error) {
	setup, err := s.packages.Of(ctx, tenant, at.Workspace)
	if err != nil {
		return botpage.Page{}, hidden(err)
	}
	p, ok := setup.Manifest.Page(at.Page)
	if _, places := setup.AtOnce(); !ok || !s.site.Has() || !setup.Serves(p) || at.Place < 1 || at.Place > places {
		return botpage.Page{}, botpage.NotFound()
	}
	found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{at.Workspace})
	if err != nil {
		return botpage.Page{}, err
	}
	if len(found) == 0 || found[0].Deleted() || found[0].OwnerAway {
		return botpage.Page{}, botpage.NotFound()
	}
	return botpage.Page{PlacePage: at, Tenant: tenant, Port: p.Port, Path: p.Path, Public: p.Access == botpack.AccessPublic}, nil
}

// Check says whether a visit goes on.
func (s *Service) Check(ctx context.Context, page botpage.Page, visit string) error {
	if page.Public {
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
	_, err := s.workspaces.Get(ctx, page.Tenant, user, page.Workspace)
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
