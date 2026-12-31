package botpacktest

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

// Connectors are apps in memory. Who added each one administers it.
type Connectors struct {
	notice.Programs
	All []notice.Source
}

// Administered implements notice.Programs.
func (c *Connectors) Administered(_ context.Context, tenant identity.TenantID, user identity.UserID, id identity.NoticeSourceID) (notice.Source, error) {
	i := slices.IndexFunc(c.All, func(s notice.Source) bool { return s.ID == id && s.Tenant == tenant && s.CreatedBy == user })
	if i < 0 {
		return notice.Source{}, errx.NotFound("connector not found")
	}
	return c.All[i], nil
}

// In implements notice.Programs.
func (c *Connectors) In(_ context.Context, tenant identity.TenantID, in identity.RoomID) ([]notice.Source, error) {
	var out []notice.Source
	for _, s := range c.All {
		if s.Tenant == tenant && s.Room == in {
			out = append(out, s)
		}
	}
	return out, nil
}

// Apps implements notice.Programs.
func (c *Connectors) Apps(_ context.Context, tenant identity.TenantID, ids []identity.NoticeSourceID) ([]notice.Source, error) {
	var out []notice.Source
	for _, s := range c.All {
		if s.Tenant == tenant && slices.Contains(ids, s.ID) {
			out = append(out, s)
		}
	}
	return out, nil
}
