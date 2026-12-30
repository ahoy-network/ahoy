// Package botpacksvc implements botpack.Commands and botpack.Queries.
package botpacksvc

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

// Service orchestrates the use cases of packages.
type Service struct {
	repo     botpack.Store
	programs botpack.Programs
	tx       txn.Runner
	events   event.Publisher
	now      func() time.Time
}

var (
	_ botpack.Commands = (*Service)(nil)
	_ botpack.Queries  = (*Service)(nil)
)

// New builds the service.
func New(repo botpack.Store, programs botpack.Programs, tx txn.Runner, events event.Publisher) *Service {
	return &Service{repo: repo, programs: programs, tx: tx, events: events, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

func isNotFound(err error) bool {
	var ex *errx.Error
	return errx.As(err, &ex) && ex.Type == errx.TypeNotFound
}

// Start announces a package.
func (s *Service) Start(ctx context.Context, tenant identity.TenantID, by identity.UserID, input botpack.Upload) (botpack.Package, error) {
	if err := input.Validate(); err != nil {
		return botpack.Package{}, err
	}
	p := botpack.Package{ID: identity.NewBotPackageID(), Tenant: tenant, By: by, Size: input.Size, CreatedAt: s.now()}
	return p, s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.DropUnused(ctx, tenant, by); err != nil {
			return err
		}
		return s.repo.Create(ctx, p)
	})
}

// Take brings a connector of the catalog.
func (s *Service) Take(ctx context.Context, tenant identity.TenantID, by identity.UserID, known string) (botpack.Package, error) {
	k, err := botpack.KnownBy(known)
	if err != nil {
		return botpack.Package{}, err
	}
	size := int64(len(k.Content))
	p := botpack.Package{ID: identity.NewBotPackageID(), Tenant: tenant, By: by, Size: size, CreatedAt: s.now()}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.DropUnused(ctx, tenant, by); err != nil {
			return err
		}
		if err := s.repo.Create(ctx, p); err != nil {
			return err
		}
		if err := s.repo.AddPart(ctx, tenant, p.ID, botpack.Part{Data: k.Content}); err != nil {
			return err
		}
		p.Received, p.Manifest = size, &k.Manifest
		return s.repo.Update(ctx, p)
	})
	return p, err
}

// uploaded returns a package that by has not installed yet, and holds it.
func (s *Service) uploaded(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotPackageID) (botpack.Package, error) {
	p, err := s.repo.Lock(ctx, tenant, id)
	if err == nil && (p.By != by || !p.Program.IsZero()) {
		err = botpack.NotFound()
	}
	return p, err
}

// Append adds the next part, and reads the package with the last one.
func (s *Service) Append(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotPackageID, input botpack.Part) (botpack.Package, error) {
	if err := input.Validate(); err != nil {
		return botpack.Package{}, err
	}
	var p botpack.Package
	var wrong error // kept out of the transaction, which has to delete it
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if p, err = s.uploaded(ctx, tenant, by, id); err != nil {
			return err
		}
		added, err := p.Take(input)
		if err != nil || !added {
			return err
		}
		if err := s.repo.AddPart(ctx, tenant, id, input); err != nil {
			return err
		}
		if p.Received == p.Size {
			content, err := s.repo.Content(ctx, tenant, id)
			if err != nil {
				return err
			}
			m, err := botpack.Read(content)
			if err != nil {
				wrong = err
				return s.repo.Delete(ctx, tenant, id)
			}
			p.Manifest = &m
		}
		return s.repo.Update(ctx, p)
	})
	if err == nil {
		err = wrong
	}
	return p, err
}

// Install puts a package in a bot.
func (s *Service) Install(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID, id identity.BotPackageID) (botpack.Setup, error) {
	program, err := s.programs.Get(ctx, tenant, owner, workspace)
	if err != nil {
		return botpack.Setup{}, err
	}
	var next botpack.Setup
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		had, err := s.repo.LockSetup(ctx, tenant, workspace)
		if isNotFound(err) {
			had, err = botpack.Setup{Tenant: tenant, Program: workspace}, nil
		}
		if err != nil {
			return err
		}
		p, err := s.uploaded(ctx, tenant, owner, id)
		if err != nil {
			return err
		}
		if p.Manifest == nil {
			return errx.Conflict("the package has not arrived completely")
		}
		if err := p.Manifest.For(program.Kind); err != nil {
			return err
		}
		next = had.Install(id, *p.Manifest, s.now())
		p.Program = workspace
		if err := s.repo.Update(ctx, p); err != nil {
			return err
		}
		if err := s.repo.SaveSetup(ctx, next); err != nil {
			return err
		}
		if !had.Package.IsZero() {
			if err := s.repo.Delete(ctx, tenant, had.Package); err != nil {
				return err
			}
		}
		return s.events.Publish(ctx, botpack.NewInstalled(next, owner))
	})
	return next, err
}

// Configure changes what the person in charge chose.
func (s *Service) Configure(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID, input botpack.Configure) (botpack.Setup, error) {
	if err := input.Validate(); err != nil {
		return botpack.Setup{}, err
	}
	if _, err := s.programs.Get(ctx, tenant, owner, workspace); err != nil {
		return botpack.Setup{}, err
	}
	var next botpack.Setup
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		had, err := s.repo.LockSetup(ctx, tenant, workspace)
		if err != nil {
			return err
		}
		var changed []string
		if next, changed, err = had.Configure(owner, input, s.now()); err != nil || len(changed) == 0 {
			return err
		}
		if err := s.repo.SaveSetup(ctx, next); err != nil {
			return err
		}
		return s.events.Publish(ctx, botpack.NewConfigured(next, owner, changed))
	})
	return next, err
}

// Get returns what a bot of owner has.
func (s *Service) Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID) (botpack.Setup, error) {
	if _, err := s.programs.Get(ctx, tenant, owner, workspace); err != nil {
		return botpack.Setup{}, err
	}
	return s.repo.Setup(ctx, tenant, workspace)
}

// Manifest returns the bot.yaml of a bot of owner.
func (s *Service) Manifest(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID) (string, error) {
	setup, err := s.Get(ctx, tenant, owner, workspace)
	if err != nil {
		return "", err
	}
	content, err := s.repo.Content(ctx, tenant, setup.Package)
	if err != nil {
		return "", err
	}
	return botpack.ManifestOf(content)
}

// TenantOf returns where a bot is.
func (s *Service) TenantOf(ctx context.Context, workspace identity.ProgramID) (identity.TenantID, error) {
	return s.repo.FindTenant(ctx, workspace)
}

// Of returns the setup of a bot.
func (s *Service) Of(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (botpack.Setup, error) {
	return s.repo.Setup(ctx, tenant, workspace)
}

// Revisions returns the revision of every setup.
func (s *Service) Revisions(ctx context.Context, tenant identity.TenantID) (map[identity.ProgramID]int64, error) {
	return s.repo.Revisions(ctx, tenant)
}

// Content returns the zip of a package installed in a bot.
func (s *Service) Content(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID, id identity.BotPackageID) ([]byte, error) {
	setup, err := s.repo.Setup(ctx, tenant, workspace)
	if err != nil {
		return nil, err
	}
	if setup.Package != id {
		return nil, botpack.NotFound()
	}
	return s.repo.Content(ctx, tenant, id)
}

// ForgetBot deletes what a deleted bot had. Doing it again is a no-op.
func (s *Service) ForgetBot(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.repo.LockSetup(ctx, tenant, workspace); isNotFound(err) {
			return nil
		} else if err != nil {
			return err
		}
		return s.repo.ForgetSetup(ctx, tenant, workspace)
	})
}

// ForgetGone deletes what the programs that are not there any more had.
func (s *Service) ForgetGone(ctx context.Context, tenant identity.TenantID) error {
	revisions, err := s.repo.Revisions(ctx, tenant)
	if err != nil || len(revisions) == 0 {
		return err
	}
	known, err := s.programs.Look(ctx, tenant, slices.Collect(maps.Keys(revisions)))
	if err != nil {
		return err
	}
	for id, p := range known {
		if !p.Gone {
			continue
		}
		if err := s.ForgetBot(ctx, tenant, id); err != nil {
			return err
		}
	}
	return nil
}

// ForgetSecrets deletes the secrets that from wrote.
func (s *Service) ForgetSecrets(ctx context.Context, tenant identity.TenantID, from identity.UserID, workspace identity.ProgramID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		setup, err := s.repo.LockSetup(ctx, tenant, workspace)
		if isNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		kept := maps.Clone(setup.Secrets)
		maps.DeleteFunc(kept, func(_ string, x botpack.Secret) bool { return x.By == from })
		if len(kept) == len(setup.Secrets) {
			return nil
		}
		setup.Secrets, setup.Revision, setup.UpdatedAt = kept, setup.Revision+1, s.now()
		return s.repo.SaveSetup(ctx, setup)
	})
}
