// Package contextdocmem is the in-memory adapter of contextdoc.Repository, for
// tests.
package contextdocmem

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

type key struct {
	doc     contextdoc.Doc
	section contextdoc.Section
}

// Repository keeps versions and proposals in memory. It does not know which
// rooms and workspaces exist.
type Repository struct {
	mu        sync.Mutex
	versions  map[key][]contextdoc.Version // from the oldest
	proposals []proposal
}

var _ contextdoc.Repository = (*Repository)(nil)

// New returns an empty Repository.
func New() *Repository { return &Repository{versions: map[key][]contextdoc.Version{}} }

// Lock implements contextdoc.Repository, without holding anything.
func (r *Repository) Lock(_ context.Context, doc contextdoc.Doc, section contextdoc.Section) (contextdoc.Version, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if all := r.versions[key{doc, section}]; len(all) > 0 {
		return all[len(all)-1], nil
	}
	return contextdoc.Version{Section: section}, nil
}

// Add implements contextdoc.Repository.
func (r *Repository) Add(_ context.Context, doc contextdoc.Doc, v contextdoc.Version) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := key{doc, v.Section}
	if v.Number != int64(len(r.versions[k]))+1 {
		return errx.Conflict("this version does not follow the current one")
	}
	r.versions[k] = append(r.versions[k], v)
	return nil
}

// Current implements contextdoc.Repository.
func (r *Repository) Current(_ context.Context, doc contextdoc.Doc) ([]contextdoc.Version, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []contextdoc.Version{}
	for k, all := range r.versions {
		if k.doc == doc {
			out = append(out, all[len(all)-1])
		}
	}
	slices.SortFunc(out, func(a, b contextdoc.Version) int { return strings.Compare(string(a.Section), string(b.Section)) })
	return out, nil
}

// Find implements contextdoc.Repository.
func (r *Repository) Find(_ context.Context, doc contextdoc.Doc, section contextdoc.Section, number int64) (contextdoc.Version, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := r.versions[key{doc, section}]
	if number < 1 || number > int64(len(all)) {
		return contextdoc.Version{}, errx.NotFound("version not found")
	}
	return all[number-1], nil
}

// List implements contextdoc.Repository.
func (r *Repository) List(_ context.Context, doc contextdoc.Doc, section contextdoc.Section, page query.Pagination) (query.Paginated[contextdoc.Version], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := slices.Clone(r.versions[key{doc, section}])
	slices.Reverse(found)
	for i := range found {
		found[i].Body = ""
	}
	from := min(page.Offset, len(found))
	return query.Paginated[contextdoc.Version]{
		Items: append([]contextdoc.Version{}, found[from:min(from+page.Limit, len(found))]...),
		Page:  query.Page{Limit: page.Limit, Offset: page.Offset, Total: len(found)},
	}, nil
}

// Delete implements contextdoc.Repository.
func (r *Repository) Delete(_ context.Context, doc contextdoc.Doc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.versions {
		if k.doc == doc {
			delete(r.versions, k)
		}
	}
	r.proposals = slices.DeleteFunc(r.proposals, func(x proposal) bool { return x.doc == doc })
	return nil
}
