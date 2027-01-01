// Package agentsessionsvc implements agentsession.Commands and
// agentsession.Queries.
package agentsessionsvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// renewEvery is how often a sign of life is written down at most.
const renewEvery = 15 * time.Second

// Deps are what the service needs.
type Deps struct {
	Repository agentsession.Store
	Workspaces workspace.Queries
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates the use cases of attached sessions.
type Service struct {
	repo       agentsession.Store
	workspaces workspace.Queries
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ agentsession.Commands = (*Service)(nil)
	_ agentsession.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, workspaces: d.Workspaces, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Attach puts a session in a workspace of the owner.
func (s *Service) Attach(ctx context.Context, tenant identity.TenantID, owner identity.UserID, input agentsession.Attach) (agentsession.Attachment, error) {
	if err := input.Validate(); err != nil {
		return agentsession.Attachment{}, err
	}
	if _, err := s.workspaces.Get(ctx, tenant, owner, input.Workspace); err != nil {
		return agentsession.Attachment{}, err
	}
	var out agentsession.Attachment
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, owner); err != nil {
			return err
		}
		was, err := s.repo.Find(ctx, input.Ref)
		if err != nil && !isNotFound(err) {
			return err
		}
		abroad := err == nil && was.Tenant != tenant
		there, err := s.repo.List(ctx, tenant, owner)
		if err != nil {
			return err
		}
		now := s.now()
		out = agentsession.Attachment{Session: agentsession.Session{
			Ref: input.Ref, Tenant: tenant, Workspace: input.Workspace, Owner: owner, Place: input.Place, Tool: input.Tool,
			AttachedAt: now, ExpiresAt: now.Add(input.Ref.Lease()),
		}}
		for _, x := range there {
			mine, here := x.Ref == input.Ref, x.GivesWay(input.Workspace, input.Place)
			switch {
			case mine && here:
				out.Session = x
				return s.renew(ctx, &out.Session, now)
			case mine:
				err = s.remove(ctx, x, agentsession.ReasonMoved, now)
			case here:
				out.Replaced = true
				err = s.remove(ctx, x, agentsession.ReasonReplaced, now)
			}
			if err != nil {
				return err
			}
		}
		if abroad {
			if err := s.remove(ctx, was, agentsession.ReasonMoved, now); err != nil {
				return err
			}
		}
		if err := s.repo.Add(ctx, out.Session); err != nil {
			return err
		}
		return s.events.Publish(ctx, agentsession.NewAttached(out.Session))
	})
	if err != nil {
		return agentsession.Attachment{}, err
	}
	return out, nil
}

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}

func (s *Service) remove(ctx context.Context, x agentsession.Session, reason agentsession.Reason, at time.Time) error {
	if err := s.repo.Remove(ctx, x); err != nil {
		return err
	}
	return s.events.Publish(ctx, agentsession.NewDetached(x, reason, at))
}

// renew notes a sign of life, and says so when the session was given up for
// dead. The caller holds the lock.
func (s *Service) renew(ctx context.Context, x *agentsession.Session, now time.Time) error {
	returned := !x.Online(now)
	x.ExpiresAt = now.Add(x.Lease())
	if err := s.repo.Renew(ctx, x.Tenant, x.Ref, x.ExpiresAt); err != nil {
		return err
	}
	if !returned {
		return nil
	}
	if x.State != agentsession.StateUnknown { // it told that before it went silent
		x.State = agentsession.StateUnknown
		if err := s.repo.SetTold(ctx, x.Tenant, x.Ref, x.Told()); err != nil {
			return err
		}
	}
	return s.events.Publish(ctx, agentsession.NewReturned(*x, now))
}

// Active returns the workspace a session speaks as, and keeps it alive.
func (s *Service) Active(ctx context.Context, ref agentsession.Ref) (agentsession.Session, error) {
	if err := ref.Validate(); err != nil {
		return agentsession.Session{}, err
	}
	x, err := s.repo.Find(ctx, ref)
	if err != nil {
		return agentsession.Session{}, err
	}
	now := s.now()
	if x.ExpiresAt.Sub(now) > ref.Lease()-renewEvery {
		return x, nil
	}
	if x.Online(now) {
		x.ExpiresAt = now.Add(ref.Lease())
		return x, s.repo.Renew(ctx, x.Tenant, ref, x.ExpiresAt)
	}
	err = s.held(ctx, ref, func(ctx context.Context, held agentsession.Session) error {
		x = held
		return s.renew(ctx, &x, now)
	})
	if err != nil {
		return agentsession.Session{}, err
	}
	return x, nil
}

// Report notes what the agent of a session is doing.
func (s *Service) Report(ctx context.Context, ref agentsession.Ref, told agentsession.Told) (agentsession.Session, bool, error) {
	if err := ref.Validate(); err != nil {
		return agentsession.Session{}, false, err
	}
	if err := told.Validate(); err != nil {
		return agentsession.Session{}, false, err
	}
	x, err := s.Active(ctx, ref)
	if err != nil || x.Told().Same(told) {
		return x, false, err
	}
	changed := false
	err = s.held(ctx, ref, func(ctx context.Context, held agentsession.Session) error {
		x, changed = held, !held.Told().Same(told)
		if !changed {
			return nil
		}
		x.State, x.Steers = told.State, told.Steers
		return s.repo.SetTold(ctx, x.Tenant, ref, told)
	})
	if err != nil {
		return agentsession.Session{}, false, err
	}
	return x, changed, nil
}

// held runs fn with the session as it is under the lock of its owner.
func (s *Service) held(ctx context.Context, ref agentsession.Ref, fn func(context.Context, agentsession.Session) error) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		x, err := s.repo.Find(ctx, ref)
		if err != nil {
			return err
		}
		if err := s.repo.Lock(ctx, x.Tenant, x.Owner); err != nil {
			return err
		}
		if x, err = s.repo.Find(ctx, ref); err != nil {
			return err
		}
		return fn(ctx, x)
	})
}

// Detach takes a session out of its workspace.
func (s *Service) Detach(ctx context.Context, ref agentsession.Ref, reason agentsession.Reason) (agentsession.Session, error) {
	if err := ref.Validate(); err != nil {
		return agentsession.Session{}, err
	}
	var out agentsession.Session
	err := s.held(ctx, ref, func(ctx context.Context, x agentsession.Session) error {
		out = x
		return s.remove(ctx, x, reason, s.now())
	})
	if err != nil {
		return agentsession.Session{}, err
	}
	return out, nil
}

// EndCredential takes out the sessions of a revoked credential.
func (s *Service) EndCredential(ctx context.Context, credential agentsession.Credential) error {
	return s.EndElsewhere(ctx, credential, identity.TenantID{})
}

// EndElsewhere takes out the sessions of a credential in every team but one.
func (s *Service) EndElsewhere(ctx context.Context, credential agentsession.Credential, only identity.TenantID) error {
	if credential == (agentsession.Credential{}) {
		return errx.Validation("say which credential")
	}
	open, err := s.repo.FindByCredential(ctx, credential)
	if err != nil {
		return err
	}
	ended := map[identity.TenantID]bool{only: true}
	for _, x := range open {
		if ended[x.Tenant] {
			continue
		}
		ended[x.Tenant] = true
		err := s.end(ctx, x.Tenant, x.Owner, agentsession.ReasonRevoked, func(x agentsession.Session) bool { return x.Credential == credential })
		if err != nil {
			return err
		}
	}
	return nil
}

// EndWorkspace takes out the session of a deleted workspace.
func (s *Service) EndWorkspace(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) error {
	return s.end(ctx, tenant, owner, agentsession.ReasonDeleted, func(x agentsession.Session) bool { return x.Workspace == workspace })
}

// List returns the owner's attached sessions and whether each is alive.
func (s *Service) List(ctx context.Context, tenant identity.TenantID, owner identity.UserID) ([]agentsession.Presence, error) {
	there, err := s.repo.List(ctx, tenant, owner)
	if err != nil {
		return nil, err
	}
	return s.presence(there), nil
}

// Presence returns the sessions in the given workspaces and whether each is
// alive.
func (s *Service) Presence(ctx context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) ([]agentsession.Presence, error) {
	there, err := s.repo.FindMany(ctx, tenant, workspaces)
	if err != nil {
		return nil, err
	}
	return s.presence(there), nil
}

func (s *Service) presence(there []agentsession.Session) []agentsession.Presence {
	now := s.now()
	out := make([]agentsession.Presence, len(there))
	for i, x := range there {
		out[i] = agentsession.Presence{Session: x, Online: x.Online(now)}
	}
	return agentsession.Gather(out)
}

// LastSeen returns when the last session that left each workspace was alive.
func (s *Service) LastSeen(ctx context.Context, tenant identity.TenantID, workspaces []identity.WorkspaceID) (map[identity.WorkspaceID]time.Time, error) {
	return s.repo.LastSeen(ctx, tenant, workspaces)
}

// Alive returns the environments of a bot that are there.
func (s *Service) Alive(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]int, error) {
	there, err := s.repo.FindMany(ctx, tenant, []identity.WorkspaceID{workspace})
	if err != nil {
		return nil, err
	}
	out := []int{}
	for _, x := range there {
		if x.Alive(s.now()) {
			out = append(out, x.Place)
		}
	}
	return out, nil
}

// EndOwner takes out every session of someone who left the team.
func (s *Service) EndOwner(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error {
	return s.end(ctx, tenant, owner, agentsession.ReasonRevoked, func(agentsession.Session) bool { return true })
}

// EndHandedOver takes out the session of from in a workspace that went to
// another person.
func (s *Service) EndHandedOver(ctx context.Context, tenant identity.TenantID, from identity.UserID, workspace identity.WorkspaceID) error {
	return s.end(ctx, tenant, from, agentsession.ReasonHandedOver, func(x agentsession.Session) bool { return x.Workspace == workspace })
}

func (s *Service) end(ctx context.Context, tenant identity.TenantID, owner identity.UserID, reason agentsession.Reason, which func(agentsession.Session) bool) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Lock(ctx, tenant, owner); err != nil {
			return err
		}
		there, err := s.repo.List(ctx, tenant, owner)
		if err != nil {
			return err
		}
		for _, x := range there {
			if !which(x) {
				continue
			}
			if err := s.remove(ctx, x, reason, s.now()); err != nil {
				return err
			}
		}
		return nil
	})
}
