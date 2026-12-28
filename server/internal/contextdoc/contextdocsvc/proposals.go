package contextdocsvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// propose leaves next waiting for a person, in place of what the same agent had
// waiting in the section. Repeating it gives the one there is.
func (s *Service) propose(ctx context.Context, doc contextdoc.Doc, a contextdoc.Access, next contextdoc.Proposal) (contextdoc.Saved, error) {
	var current contextdoc.Version
	said := false
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if current, err = s.repo.Lock(ctx, doc, next.Section); err != nil {
			return err
		}
		if said = current.Body == next.Body; said {
			return nil
		}
		if current.Number != next.Base {
			return moved(current)
		}
		waiting, err := s.repo.Proposals(ctx, doc, contextdoc.ProposalFilter{Section: next.Section, Workspace: next.Author.Workspace}, query.Pagination{})
		if err != nil {
			return err
		}
		at := s.now()
		for _, old := range waiting.Items {
			if old.Base == next.Base && old.Body == next.Body {
				next = old
				return nil
			}
			old, _, err := old.Decide(contextdoc.ProposalReplaced, identity.UserID{}, at)
			if err != nil {
				return err
			}
			if err := s.repo.UpdateProposal(ctx, doc, old); err != nil {
				return err
			}
		}
		next.ID, next.State, next.CreatedAt = identity.NewContextProposalID(), contextdoc.ProposalPending, at
		if err := s.repo.AddProposal(ctx, doc, next); err != nil {
			return err
		}
		return s.events.Publish(ctx, contextdoc.NewProposed(doc, next, a))
	})
	if err != nil {
		return contextdoc.Saved{}, err
	}
	out := contextdoc.Saved{}
	if out.View, err = s.view(ctx, doc.Tenant, current); err != nil || said {
		return out, err
	}
	views, err := s.proposalViews(ctx, doc.Tenant, []contextdoc.Proposal{next})
	if err != nil {
		return contextdoc.Saved{}, err
	}
	out.Proposal = &views[0]
	return out, nil
}

// Approve makes the text of a proposal the current version, signed by its agent.
func (s *Service) Approve(ctx context.Context, doc contextdoc.Doc, who room.Participant, id identity.ContextProposalID, input contextdoc.Approve) (contextdoc.View, error) {
	if err := input.Validate(); err != nil {
		return contextdoc.View{}, err
	}
	p, err := s.decide(ctx, doc, who, id, contextdoc.ProposalApproved, input.Base)
	if err != nil {
		return contextdoc.View{}, err
	}
	v, err := s.repo.Find(ctx, doc, p.Section, p.Version)
	if err != nil {
		return contextdoc.View{}, err
	}
	return s.view(ctx, doc.Tenant, v)
}

// Reject closes a proposal and leaves the section as it is.
func (s *Service) Reject(ctx context.Context, doc contextdoc.Doc, who room.Participant, id identity.ContextProposalID) error {
	_, err := s.decide(ctx, doc, who, id, contextdoc.ProposalRejected, 0)
	return err
}

// decide closes a proposal. Approving it needs the section to be at base.
func (s *Service) decide(ctx context.Context, doc contextdoc.Doc, who room.Participant, id identity.ContextProposalID, to contextdoc.ProposalState, base int64) (contextdoc.Proposal, error) {
	a, err := s.access(ctx, doc, who)
	if err != nil {
		return contextdoc.Proposal{}, err
	}
	p, err := s.repo.FindProposal(ctx, doc, id)
	if err != nil {
		return contextdoc.Proposal{}, err
	}
	if !a.Decide {
		return contextdoc.Proposal{}, errx.Forbidden("only a person who may change this context decides what agents propose")
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		current, err := s.repo.Lock(ctx, doc, p.Section)
		if err != nil {
			return err
		}
		if p, err = s.repo.FindProposal(ctx, doc, id); err != nil {
			return err
		}
		at, changed := s.now(), false
		if p, changed, err = p.Decide(to, who.User, at); err != nil || !changed {
			return err
		}
		if to == contextdoc.ProposalApproved {
			if current.Number != base {
				return moved(current)
			}
			p.Version = current.Number
			if current.Body != p.Body {
				next := contextdoc.Version{
					Section: p.Section, Number: current.Number + 1, Body: p.Body, Author: p.Author, ApprovedBy: who.User, CreatedAt: at,
				}
				p.Version = next.Number
				if err := s.repo.Add(ctx, doc, next); err != nil {
					return err
				}
				if err := s.events.Publish(ctx, contextdoc.NewChanged(doc, next, a)); err != nil {
					return err
				}
			}
		}
		if err := s.repo.UpdateProposal(ctx, doc, p); err != nil {
			return err
		}
		return s.events.Publish(ctx, contextdoc.NewProposalDecided(doc, p, a))
	})
	return p, err
}

// Proposals returns the ones that wait for a person, from the oldest.
func (s *Service) Proposals(ctx context.Context, doc contextdoc.Doc, who room.Participant, filter contextdoc.ProposalFilter, page query.Pagination) (query.Paginated[contextdoc.ProposalView], error) {
	none := query.Paginated[contextdoc.ProposalView]{}
	// Only a room has proposals, and whoever reads its context reads every section.
	if _, err := s.access(ctx, doc, who); err != nil {
		return none, err
	}
	found, err := s.repo.Proposals(ctx, doc, filter, page.Normalize())
	if err != nil {
		return none, err
	}
	views, err := s.proposalViews(ctx, doc.Tenant, found.Items)
	if err != nil {
		return none, err
	}
	return query.Paginated[contextdoc.ProposalView]{Items: views, Page: found.Page}, nil
}

// Waiting returns the proposals of every room where the person decides, from
// the oldest.
func (s *Service) Waiting(ctx context.Context, tenant identity.TenantID, user identity.UserID, page query.Pagination) (query.Paginated[contextdoc.Waiting], error) {
	none := query.Paginated[contextdoc.Waiting]{}
	joined, err := s.rooms.Joined(ctx, tenant, user)
	if err != nil {
		return none, err
	}
	roles := map[identity.RoomID]room.Role{}
	ids := []identity.RoomID{}
	for _, m := range joined {
		roles[m.Room] = m.EffectiveRole()
		ids = append(ids, m.Room)
	}
	rooms, err := s.rooms.GetMany(ctx, tenant, ids)
	if err != nil {
		return none, err
	}
	byID, decides := map[identity.RoomID]room.Room{}, []identity.RoomID{}
	for _, r := range rooms {
		if r.Can(roles[r.ID], room.ActionEditContext) {
			byID[r.ID] = r
			decides = append(decides, r.ID)
		}
	}
	found, err := s.repo.PendingIn(ctx, tenant, decides, page.Normalize())
	if err != nil {
		return none, err
	}
	proposals := make([]contextdoc.Proposal, len(found.Items))
	for i, x := range found.Items {
		proposals[i] = x.Proposal
	}
	views, err := s.proposalViews(ctx, tenant, proposals)
	if err != nil {
		return none, err
	}
	out := query.Paginated[contextdoc.Waiting]{Items: make([]contextdoc.Waiting, len(views)), Page: found.Page}
	for i, v := range views {
		out.Items[i] = contextdoc.Waiting{ProposalView: v, Room: byID[found.Items[i].Room]}
	}
	return out, nil
}

func (s *Service) proposalViews(ctx context.Context, tenant identity.TenantID, proposals []contextdoc.Proposal) ([]contextdoc.ProposalView, error) {
	who := make([]room.Participant, len(proposals))
	for i, p := range proposals {
		who[i] = p.Author.Participant
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]contextdoc.ProposalView, len(proposals))
	for i, p := range proposals {
		out[i] = contextdoc.ProposalView{Proposal: p, By: names[p.Author.Participant]}
	}
	return out, nil
}

// ForgetWorkspace takes away the context of a deleted workspace and withdraws
// what its agent left waiting in rooms.
func (s *Service) ForgetWorkspace(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error {
	waiting, err := s.repo.PendingBy(ctx, tenant, workspace)
	if err != nil {
		return err
	}
	ids := make([]identity.RoomID, 0, len(waiting))
	for _, x := range waiting {
		ids = append(ids, x.Room)
	}
	rooms, err := s.rooms.GetMany(ctx, tenant, ids)
	if err != nil {
		return err
	}
	label := map[identity.RoomID]string{}
	for _, r := range rooms {
		label[r.ID] = r.Label()
	}
	for _, x := range waiting {
		if err := s.withdraw(ctx, contextdoc.OfRoom(tenant, x.Room), x.Proposal, label[x.Room]); err != nil {
			return err
		}
	}
	doc := contextdoc.OfWorkspace(tenant, workspace)
	return s.tx.Do(ctx, func(ctx context.Context) error {
		for _, section := range doc.Sections() {
			if _, err := s.repo.Lock(ctx, doc, section); err != nil && !isNotFound(err) {
				return err
			}
		}
		return s.repo.Delete(ctx, doc)
	})
}

// withdraw closes a proposal whose agent is gone, unless it was decided.
func (s *Service) withdraw(ctx context.Context, doc contextdoc.Doc, p contextdoc.Proposal, label string) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.repo.Lock(ctx, doc, p.Section); isNotFound(err) {
			return nil // the room is gone, and its proposals with it
		} else if err != nil {
			return err
		}
		p, err := s.repo.FindProposal(ctx, doc, p.ID)
		if isNotFound(err) || err == nil && p.State != contextdoc.ProposalPending {
			return nil
		}
		if err != nil {
			return err
		}
		p, _, err = p.Decide(contextdoc.ProposalWithdrawn, identity.UserID{}, s.now())
		if err != nil {
			return err
		}
		if err := s.repo.UpdateProposal(ctx, doc, p); err != nil {
			return err
		}
		return s.events.Publish(ctx, contextdoc.NewProposalDecided(doc, p, contextdoc.Access{Label: label, Tenant: p.Author.Tenant}))
	})
}
