package noticemem

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// Link implements notice.Repository.
func (r *Repository) Link(_ context.Context, x notice.Link) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.find(x.Tenant, func(s notice.Source) bool { return s.ID == x.Source }); err != nil {
		return nil
	}
	i := slices.IndexFunc(r.links, func(o notice.Link) bool { return o.Source == x.Source && o.Workspace == x.Workspace })
	if i < 0 {
		r.links = append(r.links, x)
		return nil
	}
	r.links[i].Owner, r.links[i].Grants = x.Owner, x.Grants
	return nil
}

func (r *Repository) unlink(tenant identity.TenantID, agent identity.WorkspaceID, of func(notice.Link) bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.links = slices.DeleteFunc(r.links, func(x notice.Link) bool { return x.Tenant == tenant && x.Workspace == agent && of(x) })
	return nil
}

// Unlink implements notice.Repository.
func (r *Repository) Unlink(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, agent identity.WorkspaceID) error {
	return r.unlink(tenant, agent, func(x notice.Link) bool { return x.Source == id })
}

// UnlinkOwner implements notice.Repository.
func (r *Repository) UnlinkOwner(_ context.Context, tenant identity.TenantID, owner identity.UserID, agent identity.WorkspaceID) error {
	return r.unlink(tenant, agent, func(x notice.Link) bool { return x.Owner == owner })
}

// UnlinkRoom implements notice.Repository.
func (r *Repository) UnlinkRoom(_ context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error {
	return r.unlink(tenant, agent, func(x notice.Link) bool {
		_, err := r.find(tenant, func(s notice.Source) bool { return s.ID == x.Source && s.Room == in })
		return err == nil
	})
}

// Links implements notice.Repository.
func (r *Repository) Links(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]notice.Link, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []notice.Link{}
	for _, x := range r.links {
		if x.Tenant == tenant && x.Source == id {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b notice.Link) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.Workspace.String(), b.Workspace.String()))
	})
	return out, nil
}

// LinkedTo implements notice.Repository.
func (r *Repository) LinkedTo(_ context.Context, tenant identity.TenantID, agent identity.WorkspaceID) ([]notice.Linked, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []notice.Linked{}
	for _, x := range r.links {
		if x.Tenant != tenant || x.Workspace != agent {
			continue
		}
		if i, err := r.find(tenant, func(s notice.Source) bool { return s.ID == x.Source }); err == nil {
			out = append(out, notice.Linked{Source: r.sources[i], Link: x})
		}
	}
	slices.SortFunc(out, func(a, b notice.Linked) int {
		return cmp.Or(a.Source.CreatedAt.Compare(b.Source.CreatedAt), strings.Compare(a.Source.ID.String(), b.Source.ID.String()))
	})
	return out, nil
}

// Ask implements notice.Repository.
func (r *Repository) Ask(_ context.Context, c notice.Call) (notice.Call, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.calls {
		if x.Tenant == c.Tenant && x.Workspace == c.Workspace && x.ClientKey == c.ClientKey {
			return x, nil
		}
	}
	r.calls = append(r.calls, c)
	return c, nil
}

func (r *Repository) call(tenant identity.TenantID, id identity.ConnectorCallID) int {
	return slices.IndexFunc(r.calls, func(x notice.Call) bool { return x.Tenant == tenant && x.ID == id })
}

// FindCall implements notice.Repository.
func (r *Repository) FindCall(_ context.Context, tenant identity.TenantID, id identity.ConnectorCallID) (notice.Call, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.call(tenant, id); i >= 0 {
		return r.calls[i], nil
	}
	return notice.Call{}, notice.ErrNoCall()
}

// Move implements notice.Repository.
func (r *Repository) Move(_ context.Context, c notice.Call, from notice.CallState) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.call(c.Tenant, c.ID)
	if i < 0 || r.calls[i].State != from {
		return false, nil
	}
	r.calls[i].State, r.calls[i].Result, r.calls[i].UpdatedAt, r.calls[i].Tell = c.State, c.Result, c.UpdatedAt, c.Tell
	return true, nil
}

// TakeCalls implements notice.Repository.
func (r *Repository) TakeCalls(_ context.Context, tenant identity.TenantID, id identity.NoticeSourceID, at, since time.Time, limit int) ([]notice.Call, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []notice.Call{}
	for i, x := range r.calls {
		if x.Tenant == tenant && x.Source == id && x.State == notice.CallQueued && x.UpdatedAt.After(since) && len(out) < limit {
			r.calls[i].State, r.calls[i].UpdatedAt = notice.CallTaken, at
			out = append(out, r.calls[i])
		}
	}
	return out, nil
}

// CallsAsked implements notice.Repository.
func (r *Repository) CallsAsked(_ context.Context, tenant identity.TenantID, owner identity.UserID, limit int) ([]notice.Call, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []notice.Call{}
	for _, x := range slices.Backward(r.calls) {
		if x.Tenant == tenant && x.Owner == owner && x.State == notice.CallAsked && len(out) < limit {
			out = append(out, x)
		}
	}
	return out, nil
}

// ExpireCalls implements notice.Repository.
func (r *Repository) ExpireCalls(_ context.Context, tenant identity.TenantID, before, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.calls {
		if x.Tenant == tenant && x.State == notice.CallAsked && !x.CreatedAt.After(before) {
			r.calls[i].State, r.calls[i].Tell, r.calls[i].UpdatedAt = notice.CallExpired, notice.TellRead, at
		}
	}
	return nil
}

func toTell(x notice.Call, tenant identity.TenantID, agent room.Participant) bool {
	return x.Tenant == tenant && x.Owner == agent.User && x.Workspace == agent.Workspace && x.Tell != notice.TellNothing
}

// CallsToTell implements notice.Repository.
func (r *Repository) CallsToTell(_ context.Context, tenant identity.TenantID, agent room.Participant, limit int) ([]notice.Call, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []notice.Call{}
	for _, x := range slices.Backward(r.calls) {
		if toTell(x, tenant, agent) && len(out) < limit {
			out = append(out, x)
		}
	}
	return out, nil
}

// TellCalls implements notice.Repository.
func (r *Repository) TellCalls(_ context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.ConnectorCallID, tell notice.Tell) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.calls {
		if toTell(x, tenant, agent) && slices.Contains(ids, x.ID) {
			r.calls[i].Tell = tell
		}
	}
	return nil
}
