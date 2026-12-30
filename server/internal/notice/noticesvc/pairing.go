package noticesvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

// Pair writes down what an app says of its account, and returns whether someone
// waits for a code.
func (s *Service) Pair(ctx context.Context, app notice.Source, input notice.Pair) (bool, error) {
	if err := input.Validate(); err != nil {
		return false, err
	}
	var wanted bool
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, app.Tenant, app.Room, app.ID)
		if err != nil {
			return err
		}
		was, err := s.repo.Pairing(ctx, app.Tenant, app.ID)
		if err != nil {
			return err
		}
		now := s.now()
		said := input.Said(now)
		if err := s.repo.SavePairing(ctx, app.Tenant, app.ID, said); err != nil {
			return err
		}
		said.WantedUntil = was.WantedUntil
		wanted = said.Wanted(now)
		if done := said.State == notice.PairingDone; done != (was.State == notice.PairingDone) {
			return s.events.Publish(ctx, notice.NewSourcePaired(source, done, now))
		}
		return nil
	})
	return wanted, err
}

// PairingWanted waits until someone wants a code, or the time is up.
func (s *Service) PairingWanted(ctx context.Context, app notice.Source, upTo time.Duration) (bool, error) {
	if err := s.repo.SeePairing(ctx, app.Tenant, app.ID, s.now()); err != nil {
		return false, err
	}
	timeUp := time.NewTimer(upTo)
	defer timeUp.Stop()
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for {
		p, err := s.repo.Pairing(ctx, app.Tenant, app.ID)
		if err != nil || p.Wanted(s.now()) {
			return err == nil, err
		}
		select {
		case <-look.C:
		case <-timeUp.C:
			return false, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

// WantPairing asks an app for a code, and returns how it is now.
func (s *Service) WantPairing(ctx context.Context, tenant identity.TenantID, _ identity.UserID, id identity.NoticeSourceID) (notice.PairingView, error) {
	var out notice.PairingView
	source, err := s.repo.Find(ctx, tenant, id)
	if err != nil {
		return out, err
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, source.Room, id)
		if err != nil {
			return err
		}
		p, err := s.repo.Pairing(ctx, tenant, id)
		if err != nil {
			return err
		}
		if p.State == "" {
			return notice.ErrNoPairing()
		}
		settings, err := s.repo.Configuration(ctx, tenant, id)
		if err != nil {
			return err
		}
		now := s.now()
		source.SeenAt = lastSeen(source, p, settings)
		out = notice.PairingView{Pairing: p.Now(now), Connected: !s.away(source)}
		if p.State == notice.PairingDone {
			return nil
		}
		return s.repo.WantPairing(ctx, tenant, id, now.Add(notice.WantedFor))
	})
	return out, err
}

// lastSeen is when an app was last there. One that is not linked yet only asks
// whether someone wants a code, and one that is not configured, for its settings.
func lastSeen(source notice.Source, p notice.Pairing, c notice.Configuration) *time.Time {
	last := source.SeenAt
	if p.State != "" && (last == nil || p.SaidAt.After(*last)) {
		last = &p.SaidAt
	}
	if c.SeenAt != nil && (last == nil || c.SeenAt.After(*last)) {
		last = c.SeenAt
	}
	return last
}
