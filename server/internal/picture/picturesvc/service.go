// Package picturesvc implements picture.Commands and picture.Queries.
package picturesvc

import (
	"context"
	"errors"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Service orchestrates the picture use cases.
type Service struct {
	repo       picture.Repository
	workspaces workspace.Queries
	rooms      room.Queries
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ picture.Commands = (*Service)(nil)
	_ picture.Queries  = (*Service)(nil)
)

// New builds the service.
func New(repo picture.Repository, workspaces workspace.Queries, rooms room.Queries, tx txn.Runner, events event.Publisher) *Service {
	return &Service{repo: repo, workspaces: workspaces, rooms: rooms, tx: tx, events: events, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

func isNotFound(err error) bool {
	var ex *errx.Error
	return errors.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// owned refuses the picture of someone else, and of someone else's agent.
func (s *Service) owned(ctx context.Context, tenant identity.TenantID, user identity.UserID, subject picture.Subject) error {
	switch subject.Kind {
	case picture.KindPerson:
		if subject.User != user {
			return errx.Forbidden("a person changes only their own picture")
		}
	case picture.KindAgent:
		_, err := s.workspaces.Get(ctx, tenant, user, subject.Workspace)
		return err
	}
	return nil
}

// Set gives the subject a picture.
func (s *Service) Set(ctx context.Context, tenant identity.TenantID, user identity.UserID, subject picture.Subject, input picture.Upload) (picture.Info, error) {
	if err := input.Validate(); err != nil {
		return picture.Info{}, err
	}
	if err := s.owned(ctx, tenant, user, subject); err != nil {
		return picture.Info{}, err
	}
	contentType, data, err := input.Square()
	if err != nil {
		return picture.Info{}, err
	}
	p := picture.Picture{
		Tenant: tenant, Info: picture.Info{Subject: subject, Version: picture.VersionOf(data)},
		ContentType: contentType, Data: data, UpdatedAt: s.now(),
	}
	return p.Info, s.save(ctx, user, p)
}

// SetMascot gives an agent of the user a mascot.
func (s *Service) SetMascot(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID, input picture.Mascot) (picture.Info, error) {
	if err := input.Validate(); err != nil {
		return picture.Info{}, err
	}
	p := input.For(tenant, workspace, s.now())
	if err := s.owned(ctx, tenant, user, p.Subject); err != nil {
		return picture.Info{}, err
	}
	return p.Info, s.save(ctx, user, p)
}

func (s *Service) save(ctx context.Context, user identity.UserID, p picture.Picture) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Save(ctx, p); err != nil {
			return err
		}
		return s.events.Publish(ctx, picture.NewChanged(p.Tenant, user, p.Subject, false, p.UpdatedAt))
	})
}

// Remove takes the picture of the subject away.
func (s *Service) Remove(ctx context.Context, tenant identity.TenantID, user identity.UserID, subject picture.Subject) error {
	if err := s.owned(ctx, tenant, user, subject); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		had, err := s.repo.Delete(ctx, tenant, subject)
		if err != nil || !had {
			return err
		}
		return s.events.Publish(ctx, picture.NewChanged(tenant, user, subject, true, s.now()))
	})
}

// ForgetAgent drops the picture of a deleted workspace.
func (s *Service) ForgetAgent(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) error {
	_, err := s.repo.Delete(ctx, tenant, picture.OfAgent(id))
	return err
}

func visible(w workspace.Workspace, viewer identity.UserID, circle identity.Circle) bool {
	return !w.Deleted() && (w.Owner == viewer || w.Visibility.VisibleToTeam() && circle.HasAgent(w.ID, w.Owner))
}

// List says which pictures the viewer may see.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, viewer identity.UserID) ([]picture.Info, error) {
	circle, err := s.rooms.Circle(ctx, tenant, viewer)
	if err != nil {
		return nil, err
	}
	all, err := s.repo.List(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var ids []identity.WorkspaceID
	for _, i := range all {
		if i.Subject.Kind == picture.KindAgent {
			ids = append(ids, i.Subject.Workspace)
		}
	}
	agents, err := s.workspaces.GetMany(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	seen := map[identity.WorkspaceID]bool{}
	for _, w := range agents {
		seen[w.ID] = visible(w, viewer, circle)
	}
	out := []picture.Info{}
	for _, i := range all {
		switch i.Subject.Kind {
		case picture.KindAgent:
			if !seen[i.Subject.Workspace] {
				continue
			}
		case picture.KindPerson:
			if !circle.HasPerson(i.Subject.User) {
				continue
			}
		}
		out = append(out, i)
	}
	return out, nil
}

// Get returns a picture the viewer may see.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, subject picture.Subject) (picture.Picture, error) {
	circle, err := s.rooms.Circle(ctx, tenant, viewer)
	if err != nil {
		return picture.Picture{}, err
	}
	if subject.Kind == picture.KindPerson && !circle.HasPerson(subject.User) {
		return picture.Picture{}, picture.NotFound()
	}
	if subject.Kind == picture.KindAgent {
		found, err := s.workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{subject.Workspace})
		if err != nil {
			return picture.Picture{}, err
		}
		if len(found) == 0 || !visible(found[0], viewer, circle) {
			return picture.Picture{}, picture.NotFound()
		}
	}
	p, err := s.repo.Find(ctx, tenant, subject)
	if isNotFound(err) || p.Mascot != (picture.Mascot{}) {
		return picture.Picture{}, picture.NotFound()
	}
	return p, err
}
