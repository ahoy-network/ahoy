package noticesvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// settings changes those of a source under its lock. change says whether there
// is something to store.
func (s *Service) settings(ctx context.Context, source notice.Source, change func(context.Context, notice.Source, notice.Configuration) (notice.Configuration, bool, error)) (notice.Configuration, error) {
	var out notice.Configuration
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, source.Tenant, source.Room, source.ID)
		if err != nil {
			return err
		}
		was, err := s.repo.Configuration(ctx, source.Tenant, source.ID)
		if err != nil {
			return err
		}
		var changed bool
		if out, changed, err = change(ctx, source, was); err != nil || !changed {
			return err
		}
		return s.repo.SaveConfiguration(ctx, source.Tenant, source.ID, out)
	})
	return out, err
}

// DeclareSettings writes down what may be configured of an app.
func (s *Service) DeclareSettings(ctx context.Context, app notice.Source, specs []setting.Spec) (notice.Configuration, error) {
	specs, err := notice.ReadSpecs(specs)
	if err != nil {
		return notice.Configuration{}, err
	}
	return s.settings(ctx, app, func(_ context.Context, _ notice.Source, was notice.Configuration) (notice.Configuration, bool, error) {
		next, changed := was.Declare(specs, s.now())
		return next, changed, nil
	})
}

// Settings waits until those of an app are not the ones it has, or the time is
// up.
func (s *Service) Settings(ctx context.Context, app notice.Source, after int64, upTo time.Duration) (notice.Configuration, error) {
	if err := s.repo.SeeConfiguration(ctx, app.Tenant, app.ID, after, s.now()); err != nil {
		return notice.Configuration{}, err
	}
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for {
		c, err := s.repo.Configuration(ctx, app.Tenant, app.ID)
		if err == nil && c.Revision == 0 {
			err = notice.ErrNoSettings()
		}
		if err != nil || c.Revision != after {
			return c, err
		}
		select {
		case <-look.C:
		case <-timeUp.C:
			return c, nil
		case <-ctx.Done():
			return c, ctx.Err()
		}
	}
}

// Complain writes down which values an app cannot use.
func (s *Service) Complain(ctx context.Context, app notice.Source, revision int64, problems map[string]string) error {
	_, err := s.settings(ctx, app, func(_ context.Context, _ notice.Source, was notice.Configuration) (notice.Configuration, bool, error) {
		if was.Revision == 0 {
			return was, false, notice.ErrNoSettings()
		}
		if was.Revision != revision {
			return was, false, errx.Conflict("the settings changed after that revision").WithDetail("revision", was.Revision)
		}
		next, err := was.Complain(problems)
		return next, true, err
	})
	return err
}

// configurable returns an app whose settings admin may see.
func (s *Service) configurable(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID) (notice.Source, error) {
	source, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return source, err
	}
	at, err := s.place(ctx, tenant, admin, source.Room)
	if err == nil && at.Place == nil {
		err = errx.Forbidden("it is in a private channel that you are not in, and its settings say what comes for that channel")
	}
	return source, err
}

func (s *Service) configuration(ctx context.Context, source notice.Source, c notice.Configuration) (notice.ConfigurationView, error) {
	pairing, err := s.repo.Pairing(ctx, source.Tenant, source.ID)
	if err != nil {
		return notice.ConfigurationView{}, err
	}
	source.SeenAt = lastSeen(source, pairing, c)
	return notice.ConfigurationView{Configuration: c, Connected: !s.away(source)}, nil
}

// Configured returns the settings of an app.
func (s *Service) Configured(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID) (notice.ConfigurationView, error) {
	source, err := s.configurable(ctx, tenant, admin, id)
	if err != nil {
		return notice.ConfigurationView{}, err
	}
	c, err := s.repo.Configuration(ctx, tenant, id)
	if err == nil && len(c.Specs) == 0 {
		err = notice.ErrNoSettings()
	}
	if err != nil {
		return notice.ConfigurationView{}, err
	}
	return s.configuration(ctx, source, c)
}

// Configure changes the settings of an app.
func (s *Service) Configure(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.NoticeSourceID, values map[string]*string) (notice.ConfigurationView, error) {
	source, err := s.configurable(ctx, tenant, admin, id)
	if err != nil {
		return notice.ConfigurationView{}, err
	}
	c, err := s.settings(ctx, source, func(ctx context.Context, source notice.Source, was notice.Configuration) (notice.Configuration, bool, error) {
		if len(was.Specs) == 0 {
			return was, false, notice.ErrNoSettings()
		}
		next, changed, err := was.Choose(values, s.now())
		if err != nil || !changed {
			return next, false, err
		}
		return next, true, s.events.Publish(ctx, notice.NewSourceChanged(source, admin, []string{"settings"}, s.now()))
	})
	if err != nil {
		return notice.ConfigurationView{}, err
	}
	return s.configuration(ctx, source, c)
}
