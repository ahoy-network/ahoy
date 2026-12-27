// Package auditmem is an in-memory audit.Repository for unit tests. The shared
// contract suite keeps it aligned with the Postgres adapter.
package auditmem

import (
	"context"
	"sort"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Repository is an in-memory audit.Repository.
type Repository struct {
	mu   sync.Mutex
	rows []audit.Entry
}

var _ audit.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository { return &Repository{} }

// Append implements audit.Repository.
func (r *Repository) Append(_ context.Context, e audit.Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.rows {
		if x.ID == e.ID {
			return nil
		}
	}
	r.rows = append(r.rows, e)
	return nil
}

// List implements audit.Repository.
func (r *Repository) List(_ context.Context, tenant identity.TenantID, f audit.Filter, page query.Pagination) (query.Paginated[audit.Entry], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	var match []audit.Entry
	for _, x := range r.rows {
		if x.Tenant == tenant && (f.SubjectKind == "" || x.SubjectKind == f.SubjectKind) && (f.SubjectID == "" || x.SubjectID == f.SubjectID) {
			match = append(match, x)
		}
	}
	sort.Slice(match, func(i, j int) bool {
		if !match[i].OccurredAt.Equal(match[j].OccurredAt) {
			return match[i].OccurredAt.After(match[j].OccurredAt)
		}
		return match[i].ID.String() < match[j].ID.String()
	})
	out := query.Paginated[audit.Entry]{Items: []audit.Entry{}, Page: query.Page{Total: len(match), Limit: page.Limit, Offset: page.Offset}}
	if page.Offset < len(match) {
		out.Items = append(out.Items, match[page.Offset:min(page.Offset+page.Limit, len(match))]...)
	}
	return out, nil
}
