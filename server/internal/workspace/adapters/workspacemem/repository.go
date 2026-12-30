// Package workspacemem is an in-memory workspace.Repository for unit tests.
// It mirrors the Postgres adapter's contract (tenant/owner scoping, handle
// uniqueness, ordering); the shared contract test keeps them aligned.
package workspacemem

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Repository is an in-memory workspace.Repository.
type Repository struct {
	mu   sync.Mutex
	rows []workspace.Workspace
	Err  error // returned by every call when set
}

var _ workspace.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

// Create implements workspace.Repository.
func (r *Repository) Create(_ context.Context, w workspace.Workspace) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	for _, x := range r.rows {
		if x.Tenant != w.Tenant || x.Handle != w.Handle || x.Bot != w.Bot || x.Deleted() {
			continue
		}
		if w.Bot {
			return workspace.HandleTaken(w.Handle)
		}
		if x.Owner == w.Owner {
			return errx.Conflict("you already have a workspace with handle "+w.Handle).WithDetail("field", "handle")
		}
	}
	r.rows = append(r.rows, w)
	return nil
}

// Find implements workspace.Repository.
func (r *Repository) Find(_ context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return workspace.Workspace{}, r.Err
	}
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Owner == owner && x.ID == id && !x.Deleted() {
			return x, nil
		}
	}
	return workspace.Workspace{}, errx.NotFound("workspace not found")
}

// FindByHandle implements workspace.Repository.
func (r *Repository) FindByHandle(_ context.Context, tenant identity.TenantID, owner identity.UserID, handle string) (workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return workspace.Workspace{}, r.Err
	}
	var bot *workspace.Workspace
	for i, x := range r.rows {
		if x.Tenant != tenant || x.Owner != owner || x.Handle != handle || x.Deleted() {
			continue
		}
		if !x.Bot {
			return x, nil
		}
		bot = &r.rows[i]
	}
	if bot != nil {
		return *bot, nil
	}
	return workspace.Workspace{}, errx.NotFound("workspace not found")
}

// FindBot implements workspace.Repository.
func (r *Repository) FindBot(_ context.Context, tenant identity.TenantID, handle string) (workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return workspace.Workspace{}, r.Err
	}
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Bot && x.Handle == handle && !x.Deleted() {
			return x, nil
		}
	}
	return workspace.Workspace{}, errx.NotFound("workspace not found")
}

// Lock implements workspace.Repository, without holding anything.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, owner identity.UserID, id identity.WorkspaceID) (workspace.Workspace, error) {
	return r.Find(ctx, tenant, owner, id)
}

// FindMany implements workspace.Repository.
func (r *Repository) FindMany(_ context.Context, tenant identity.TenantID, ids []identity.WorkspaceID) ([]workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []workspace.Workspace{}
	if r.Err != nil {
		return nil, r.Err
	}
	for _, x := range r.rows {
		if x.Tenant == tenant && slices.Contains(ids, x.ID) {
			out = append(out, x)
		}
	}
	return out, nil
}

// Update implements workspace.Repository.
func (r *Repository) Update(_ context.Context, w workspace.Workspace) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	for i, x := range r.rows {
		if x.Tenant == w.Tenant && x.Owner == w.Owner && x.ID == w.ID && !x.Deleted() {
			w.Handle, w.CreatedAt, w.DeletedAt, w.OwnerAway = x.Handle, x.CreatedAt, nil, x.OwnerAway
			r.rows[i] = w
			return nil
		}
	}
	return errx.NotFound("workspace not found")
}

// Delete implements workspace.Repository.
func (r *Repository) Delete(_ context.Context, w workspace.Workspace) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	if w.DeletedAt == nil {
		return errx.Internal("delete workspace without a time")
	}
	for i, x := range r.rows {
		if x.Tenant == w.Tenant && x.Owner == w.Owner && x.ID == w.ID && !x.Deleted() {
			at := *w.DeletedAt
			r.rows[i].DeletedAt, r.rows[i].UpdatedAt = &at, w.UpdatedAt
			return nil
		}
	}
	return errx.NotFound("workspace not found")
}

// List implements workspace.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, f workspace.Filter, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := query.Paginated[workspace.Workspace]{Items: []workspace.Workspace{}}
	if r.Err != nil {
		return out, r.Err
	}
	page = page.Normalize()
	var match []workspace.Workspace
	for _, x := range r.rows {
		if x.Tenant == tenant && !x.Deleted() && (f.Owner == nil || x.Owner == *f.Owner) {
			match = append(match, x)
		}
	}
	sort.SliceStable(match, func(i, j int) bool {
		if !match[i].CreatedAt.Equal(match[j].CreatedAt) {
			return match[i].CreatedAt.After(match[j].CreatedAt)
		}
		return match[i].ID.String() < match[j].ID.String()
	})
	out.Page = query.Page{Total: len(match), Limit: page.Limit, Offset: page.Offset}
	if page.Offset < len(match) {
		end := min(page.Offset+page.Limit, len(match))
		out.Items = append(out.Items, match[page.Offset:end]...)
	}
	return out, nil
}

// ListVisible implements workspace.Repository.
func (r *Repository) ListVisible(_ context.Context, tenant identity.TenantID, viewer identity.UserID, circle identity.Circle, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := query.Paginated[workspace.Workspace]{Items: []workspace.Workspace{}}
	if r.Err != nil {
		return out, r.Err
	}
	page = page.Normalize()
	var match []workspace.Workspace
	for _, x := range r.rows {
		if x.Tenant == tenant && !x.Deleted() && (x.Owner == viewer || !x.OwnerAway && x.Visibility.VisibleToTeam() && circle.HasAgent(x.ID, x.Owner)) {
			match = append(match, x)
		}
	}
	sort.SliceStable(match, func(i, j int) bool {
		if a, b := match[i].Owner.String(), match[j].Owner.String(); a != b {
			return a < b
		}
		return match[i].Handle < match[j].Handle
	})
	out.Page = query.Page{Total: len(match), Limit: page.Limit, Offset: page.Offset}
	if page.Offset < len(match) {
		end := min(page.Offset+page.Limit, len(match))
		out.Items = append(out.Items, match[page.Offset:end]...)
	}
	return out, nil
}

// FindVisible implements workspace.Repository.
func (r *Repository) FindVisible(_ context.Context, tenant identity.TenantID, id identity.WorkspaceID) (workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return workspace.Workspace{}, r.Err
	}
	for _, x := range r.rows {
		if x.Tenant == tenant && x.ID == id && !x.Deleted() && !x.OwnerAway && x.Visibility.VisibleToTeam() {
			return x, nil
		}
	}
	return workspace.Workspace{}, errx.NotFound("workspace not found")
}

// SetOwnerAway implements workspace.Repository.
func (r *Repository) SetOwnerAway(_ context.Context, tenant identity.TenantID, owner identity.UserID, away bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range r.rows {
		if x.Tenant == tenant && x.Owner == owner {
			r.rows[i].OwnerAway = away
		}
	}
	return r.Err
}

// SetOwner implements workspace.Repository.
func (r *Repository) SetOwner(_ context.Context, w workspace.Workspace, to identity.UserID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	i := slices.IndexFunc(r.rows, func(x workspace.Workspace) bool {
		return x.Tenant == w.Tenant && x.Owner == w.Owner && x.ID == w.ID && x.Bot && !x.Deleted()
	})
	if i < 0 {
		return errx.NotFound("workspace not found")
	}
	r.rows[i].Owner, r.rows[i].OwnerAway, r.rows[i].UpdatedAt = to, false, at
	return nil
}

// ListBots implements workspace.Repository.
func (r *Repository) ListBots(_ context.Context, tenant identity.TenantID) ([]workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return nil, r.Err
	}
	out := []workspace.Workspace{}
	for _, x := range r.rows {
		if x.Tenant == tenant && x.Bot && !x.Deleted() {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Handle < out[j].Handle })
	return out, nil
}
