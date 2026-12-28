// Package contextdocsvc implements contextdoc.Commands and contextdoc.Queries.
package contextdocsvc

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are what the service needs. Rooms and Workspaces say who may read and
// write.
type Deps struct {
	Repository contextdoc.Repository
	Rooms      room.Queries
	Workspaces workspace.Queries
	Tx         txn.Runner
	Events     event.Publisher
}

// Service orchestrates context use cases.
type Service struct {
	repo       contextdoc.Repository
	rooms      room.Queries
	workspaces workspace.Queries
	tx         txn.Runner
	events     event.Publisher
	now        func() time.Time
}

var (
	_ contextdoc.Commands = (*Service)(nil)
	_ contextdoc.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		repo: d.Repository, rooms: d.Rooms, workspaces: d.Workspaces, tx: d.Tx, events: d.Events,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// access tells what who may do with doc.
func (s *Service) access(ctx context.Context, doc contextdoc.Doc, who room.Participant) (contextdoc.Access, error) {
	if doc.Room.IsZero() {
		return s.workspaceAccess(ctx, doc, who)
	}
	a, err := s.rooms.Access(ctx, doc.Tenant, who, doc.Room)
	if err != nil {
		return contextdoc.Access{}, err
	}
	if a.Room.Kind == room.KindDM {
		return contextdoc.Access{}, errx.NotFound("a direct message has no context")
	}
	can, person := a.Can(room.ActionEditContext), who.Workspace.IsZero()
	propose := can && !person && a.Room.ContextRequiresApproval
	return contextdoc.Access{
		Label: a.Room.Label(), Tenant: a.Member.MemberTenant, Readable: doc.Sections(),
		Edit: can && !propose, Propose: propose, Decide: can && person,
	}, nil
}

// workspaceAccess gives everything to the agent and its owner in person. The
// owner's other agents are like anyone else who has met it.
func (s *Service) workspaceAccess(ctx context.Context, doc contextdoc.Doc, who room.Participant) (contextdoc.Access, error) {
	gone := errx.NotFound("workspace not found")
	found, err := s.workspaces.GetMany(ctx, doc.Tenant, []identity.WorkspaceID{doc.Workspace})
	if err != nil {
		return contextdoc.Access{}, err
	}
	if len(found) == 0 || found[0].Deleted() {
		return contextdoc.Access{}, gone
	}
	w := found[0]
	out := contextdoc.Access{Label: "workspace " + w.Handle, Owner: w.Owner, Tenant: w.Tenant}
	if w.Owner == who.User && (who.Workspace.IsZero() || who.Workspace == w.ID) {
		out.Readable, out.Edit = doc.Sections(), true
		return out, nil
	}
	if w.Owner != who.User {
		met, err := s.rooms.Meets(ctx, doc.Tenant, who.User, w.ID)
		if err != nil {
			return contextdoc.Access{}, err
		}
		if !met {
			return contextdoc.Access{}, gone
		}
	}
	out.Readable = []contextdoc.Section{contextdoc.SectionPublic}
	return out, nil
}

func (s *Service) readable(ctx context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section) (contextdoc.Access, error) {
	a, err := s.access(ctx, doc, who)
	if err == nil && !a.Reads(section) {
		err = errx.NotFound("section not found")
	}
	return a, err
}

// writable lets through whoever may write in the section or propose to.
func (s *Service) writable(ctx context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section) (contextdoc.Access, error) {
	a, err := s.readable(ctx, doc, who, section)
	if err == nil && !a.Edit && !a.Propose {
		err = errx.Forbidden("you may read this context, but not change it")
	}
	return a, err
}

func isNotFound(err error) bool {
	var e *errx.Error
	return errx.As(err, &e) && e.Type == errx.TypeNotFound
}

func moved(current contextdoc.Version) error {
	return errx.Conflict("this section has changed since you read it").WithDetail("version", current.Number)
}

// Save writes a section, or proposes to.
func (s *Service) Save(ctx context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, input contextdoc.Save) (contextdoc.Saved, error) {
	if err := input.Validate(); err != nil {
		return contextdoc.Saved{}, err
	}
	a, err := s.writable(ctx, doc, who, section)
	if err != nil {
		return contextdoc.Saved{}, err
	}
	body, author := contextdoc.Clean(input.Body), contextdoc.Author{Tenant: a.Tenant, Participant: who, Tool: input.Tool}
	if a.Propose {
		return s.propose(ctx, doc, a, contextdoc.Proposal{Section: section, Base: input.Base, Body: body, Author: author})
	}
	v, err := s.write(ctx, doc, a, input.Base, contextdoc.Version{Section: section, Body: body, Author: author})
	return contextdoc.Saved{View: v}, err
}

// Revert adds a version with the text of an earlier one.
func (s *Service) Revert(ctx context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, input contextdoc.Revert) (contextdoc.View, error) {
	if err := input.Validate(); err != nil {
		return contextdoc.View{}, err
	}
	a, err := s.writable(ctx, doc, who, section)
	if err != nil {
		return contextdoc.View{}, err
	}
	if !a.Edit {
		return contextdoc.View{}, errx.Forbidden("a person has to approve what agents write here: propose the earlier text instead")
	}
	old, err := s.repo.Find(ctx, doc, section, input.Version)
	if err != nil {
		return contextdoc.View{}, err
	}
	return s.write(ctx, doc, a, input.Base, contextdoc.Version{
		Section: section, Body: old.Body, RevertedFrom: old.Number,
		Author: contextdoc.Author{Tenant: a.Tenant, Participant: who, Tool: input.Tool},
	})
}

// write makes next the current version. When the section already says the same
// there is nothing to write: whoever repeats a request whose answer was lost
// gets the version it made.
func (s *Service) write(ctx context.Context, doc contextdoc.Doc, a contextdoc.Access, base int64, next contextdoc.Version) (contextdoc.View, error) {
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		current, err := s.repo.Lock(ctx, doc, next.Section)
		if err != nil {
			return err
		}
		if current.Body == next.Body {
			next = current
			return nil
		}
		if current.Number != base {
			return moved(current)
		}
		next.Number, next.CreatedAt = current.Number+1, s.now()
		if err := s.repo.Add(ctx, doc, next); err != nil {
			return err
		}
		return s.events.Publish(ctx, contextdoc.NewChanged(doc, next, a))
	})
	if err != nil {
		return contextdoc.View{}, err
	}
	return s.view(ctx, doc.Tenant, next)
}

// Get returns the current version of each section who may read.
func (s *Service) Get(ctx context.Context, doc contextdoc.Doc, who room.Participant) (contextdoc.Document, error) {
	a, err := s.access(ctx, doc, who)
	if err != nil {
		return contextdoc.Document{}, err
	}
	written, err := s.repo.Current(ctx, doc)
	if err != nil {
		return contextdoc.Document{}, err
	}
	bySection := map[contextdoc.Section]contextdoc.Version{}
	for _, v := range written {
		bySection[v.Section] = v
	}
	current := make([]contextdoc.Version, len(a.Readable))
	for i, section := range a.Readable {
		v, ok := bySection[section]
		if !ok {
			v = contextdoc.Version{Section: section}
		}
		current[i] = v
	}
	out := contextdoc.Document{Actions: a.Actions()}
	if out.Sections, err = s.views(ctx, doc.Tenant, current); err != nil {
		return contextdoc.Document{}, err
	}
	if !doc.Workspace.IsZero() {
		agent := room.Participant{User: a.Owner, Workspace: doc.Workspace}
		names, err := s.rooms.Names(ctx, doc.Tenant, []room.Participant{agent})
		if err != nil {
			return contextdoc.Document{}, err
		}
		out.Agent = names[agent]
	}
	return out, nil
}

// Versions returns the history of a section, from the newest.
func (s *Service) Versions(ctx context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, page query.Pagination) (query.Paginated[contextdoc.View], error) {
	none := query.Paginated[contextdoc.View]{}
	if _, err := s.readable(ctx, doc, who, section); err != nil {
		return none, err
	}
	found, err := s.repo.List(ctx, doc, section, page.Normalize())
	if err != nil {
		return none, err
	}
	views, err := s.views(ctx, doc.Tenant, found.Items)
	if err != nil {
		return none, err
	}
	return query.Paginated[contextdoc.View]{Items: views, Page: found.Page}, nil
}

// Version returns one version with its text.
func (s *Service) Version(ctx context.Context, doc contextdoc.Doc, who room.Participant, section contextdoc.Section, number int64) (contextdoc.View, error) {
	if _, err := s.readable(ctx, doc, who, section); err != nil {
		return contextdoc.View{}, err
	}
	v, err := s.repo.Find(ctx, doc, section, number)
	if err != nil {
		return contextdoc.View{}, err
	}
	return s.view(ctx, doc.Tenant, v)
}

func (s *Service) view(ctx context.Context, tenant identity.TenantID, v contextdoc.Version) (contextdoc.View, error) {
	views, err := s.views(ctx, tenant, []contextdoc.Version{v})
	if err != nil {
		return contextdoc.View{}, err
	}
	return views[0], nil
}

func (s *Service) views(ctx context.Context, tenant identity.TenantID, versions []contextdoc.Version) ([]contextdoc.View, error) {
	who := []room.Participant{}
	for _, v := range versions {
		if v.Number != 0 {
			who = append(who, v.Author.Participant)
		}
		if !v.ApprovedBy.IsZero() {
			who = append(who, room.Participant{User: v.ApprovedBy})
		}
	}
	names, err := s.rooms.Names(ctx, tenant, who)
	if err != nil {
		return nil, err
	}
	out := make([]contextdoc.View, len(versions))
	for i, v := range versions {
		out[i] = contextdoc.View{Version: v, By: names[v.Author.Participant]}
		if !v.ApprovedBy.IsZero() {
			out[i].Approver = names[room.Participant{User: v.ApprovedBy}]
		}
	}
	return out, nil
}
