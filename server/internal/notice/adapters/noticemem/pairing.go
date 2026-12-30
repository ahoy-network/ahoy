package noticemem

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

// Pairing implements notice.Repository.
func (r *Repository) Pairing(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID) (notice.Pairing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id }); err != nil {
		return notice.Pairing{}, nil
	}
	return r.paired[id], nil
}

func (r *Repository) pairing(tenant identity.TenantID, id identity.NoticeSourceID, change func(notice.Pairing) notice.Pairing) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(tenant, func(s notice.Source) bool { return s.ID == id }); err != nil {
		return nil
	}
	if next := change(r.paired[id]); next.State != "" {
		r.paired[id] = next
	}
	return nil
}

// SavePairing implements notice.Repository.
func (r *Repository) SavePairing(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, p notice.Pairing) error {
	return r.pairing(tenant, id, func(was notice.Pairing) notice.Pairing {
		p.WantedUntil = was.WantedUntil
		return p
	})
}

// WantPairing implements notice.Repository.
func (r *Repository) WantPairing(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, until time.Time) error {
	return r.pairing(tenant, id, func(p notice.Pairing) notice.Pairing {
		p.WantedUntil = &until
		return p
	})
}

// SeePairing implements notice.Repository.
func (r *Repository) SeePairing(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at time.Time) error {
	return r.pairing(tenant, id, func(p notice.Pairing) notice.Pairing {
		p.SaidAt = at
		return p
	})
}
