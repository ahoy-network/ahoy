package noticesvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

var _ notice.Programs = (*Service)(nil)

// Administered returns an app that user may configure now.
func (s *Service) Administered(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.NoticeSourceID) (notice.Source, error) {
	standing, err := s.places.Recent(ctx, tenant, user)
	if err != nil {
		return notice.Source{}, err
	}
	if !standing.Has(permission.AdminAccess) {
		return notice.Source{}, errx.NotFound("connector not found")
	}
	source, err := s.configurable(ctx, tenant, user, id)
	if err == nil && source.Kind != notice.KindApp {
		err = errx.NotFound("connector not found")
	}
	return source, err
}

// Apps returns the apps there are among ids.
func (s *Service) Apps(ctx context.Context, tenant identity.TenantID, ids []identity.NoticeSourceID) ([]notice.Source, error) {
	found, err := s.repo.FindMany(ctx, tenant, ids)
	out := []notice.Source{}
	for _, x := range found {
		if x.Kind == notice.KindApp {
			out = append(out, x)
		}
	}
	return out, err
}

// In returns the apps of a room.
func (s *Service) In(ctx context.Context, tenant identity.TenantID, in identity.RoomID) ([]notice.Source, error) {
	out := []notice.Source{}
	for page := (query.Pagination{Limit: query.MaxLimit}); ; page.Offset += query.MaxLimit {
		found, err := s.repo.List(ctx, tenant, in, page)
		if err != nil {
			return nil, err
		}
		for _, x := range found.Items {
			if x.Kind == notice.KindApp {
				out = append(out, x)
			}
		}
		if len(found.Items) < query.MaxLimit {
			return out, nil
		}
	}
}

// Rekey gives an app another key.
func (s *Service) Rekey(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Issued, error) {
	var out notice.Issued
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.app(ctx, tenant, id)
		if err != nil {
			return err
		}
		out, err = s.rekey(ctx, source)
		return err
	})
	return out, err
}

// Unkey changes the key of an app for one that nobody has.
func (s *Service) Unkey(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID, key identity.WorkspaceKeyID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.app(ctx, tenant, id)
		if isType(err, errx.TypeNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if now, err := notice.KeyOf(source.Hash); err != nil || now != key {
			return err
		}
		_, err = s.rekey(ctx, source)
		return err
	})
}

// app holds an app wherever it is.
func (s *Service) app(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Source, error) {
	for again := true; ; again = false {
		source, err := s.repo.Find(ctx, tenant, id)
		if err != nil {
			return source, err
		}
		if source.Kind != notice.KindApp {
			return source, errx.NotFound("connector not found")
		}
		held, err := s.repo.Lock(ctx, tenant, source.Room, id)
		if again && isType(err, errx.TypeNotFound) {
			continue // it was moved to another room meanwhile
		}
		return held, err
	}
}

func (s *Service) rekey(ctx context.Context, source notice.Source) (notice.Issued, error) {
	secret, err := notice.NewSecret(source.Kind, source.Tenant)
	if err != nil {
		return notice.Issued{}, err
	}
	source.Hash, source.Hint = notice.HashOf(secret), notice.HintOf(secret)
	if err := s.repo.SetKey(ctx, source); err != nil {
		return notice.Issued{}, err
	}
	return notice.Issued{Source: source, Secret: secret}, s.events.Publish(ctx, notice.NewSourceChanged(source, source.CreatedBy, []string{"key"}, s.now()))
}
