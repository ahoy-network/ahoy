package contextdocmem

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

type proposal struct {
	doc contextdoc.Doc
	contextdoc.Proposal
}

// AddProposal implements contextdoc.Repository.
func (r *Repository) AddProposal(_ context.Context, doc contextdoc.Doc, p contextdoc.Proposal) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.proposals {
		if x.doc == doc && x.Section == p.Section && x.Author.Workspace == p.Author.Workspace && x.State == contextdoc.ProposalPending {
			return errx.Conflict("this agent already has a proposal waiting in this section")
		}
	}
	r.proposals = append(r.proposals, proposal{doc, p})
	return nil
}

func (r *Repository) find(doc contextdoc.Doc, id identity.ContextProposalID) (int, error) {
	i := slices.IndexFunc(r.proposals, func(x proposal) bool { return x.doc == doc && x.ID == id })
	if i < 0 {
		return 0, errx.NotFound("proposal not found")
	}
	return i, nil
}

// UpdateProposal implements contextdoc.Repository.
func (r *Repository) UpdateProposal(_ context.Context, doc contextdoc.Doc, p contextdoc.Proposal) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(doc, p.ID)
	if err != nil {
		return err
	}
	x := &r.proposals[i]
	x.State, x.Version, x.DecidedBy, x.DecidedAt = p.State, p.Version, p.DecidedBy, p.DecidedAt
	return nil
}

// FindProposal implements contextdoc.Repository.
func (r *Repository) FindProposal(_ context.Context, doc contextdoc.Doc, id identity.ContextProposalID) (contextdoc.Proposal, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, err := r.find(doc, id)
	if err != nil {
		return contextdoc.Proposal{}, err
	}
	return r.proposals[i].Proposal, nil
}

// Proposals implements contextdoc.Repository.
func (r *Repository) Proposals(_ context.Context, doc contextdoc.Doc, filter contextdoc.ProposalFilter, page query.Pagination) (query.Paginated[contextdoc.Proposal], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := []contextdoc.Proposal{}
	for _, x := range r.proposals {
		if x.doc == doc && x.State == contextdoc.ProposalPending &&
			(filter.Section == "" || filter.Section == x.Section) &&
			(filter.Workspace.IsZero() || filter.Workspace == x.Author.Workspace) {
			found = append(found, x.Proposal)
		}
	}
	slices.SortStableFunc(found, func(a, b contextdoc.Proposal) int { return a.CreatedAt.Compare(b.CreatedAt) })
	from := min(page.Offset, len(found))
	return query.Paginated[contextdoc.Proposal]{
		Items: found[from:min(from+page.Limit, len(found))],
		Page:  query.Page{Limit: page.Limit, Offset: page.Offset, Total: len(found)},
	}, nil
}

// PendingIn implements contextdoc.Repository.
func (r *Repository) PendingIn(_ context.Context, tenant identity.TenantID, rooms []identity.RoomID, page query.Pagination) (query.Paginated[contextdoc.Placed], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page = page.Normalize()
	found := []contextdoc.Placed{}
	for _, x := range r.proposals {
		if x.doc.Tenant == tenant && !x.doc.Room.IsZero() && slices.Contains(rooms, x.doc.Room) && x.State == contextdoc.ProposalPending {
			found = append(found, contextdoc.Placed{Room: x.doc.Room, Proposal: x.Proposal})
		}
	}
	slices.SortStableFunc(found, func(a, b contextdoc.Placed) int { return a.CreatedAt.Compare(b.CreatedAt) })
	from := min(page.Offset, len(found))
	return query.Paginated[contextdoc.Placed]{
		Items: found[from:min(from+page.Limit, len(found))],
		Page:  query.Page{Limit: page.Limit, Offset: page.Offset, Total: len(found)},
	}, nil
}

// PendingBy implements contextdoc.Repository.
func (r *Repository) PendingBy(_ context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]contextdoc.Placed, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	found := []contextdoc.Placed{}
	for _, x := range r.proposals {
		if x.doc.Tenant == tenant && !x.doc.Room.IsZero() && x.Author.Workspace == workspace && x.State == contextdoc.ProposalPending {
			found = append(found, contextdoc.Placed{Room: x.doc.Room, Proposal: x.Proposal})
		}
	}
	slices.SortStableFunc(found, func(a, b contextdoc.Placed) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return found, nil
}
