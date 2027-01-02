// Package gatewaysvc implements gateway.Commands and gateway.Queries.
package gatewaysvc

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/sessionview"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// Deps are the ports of the other domains the gateway speaks through.
type Deps struct {
	Places        team.Places
	Machines      machine.Queries
	Sessions      agentsession.Commands
	Presence      agentsession.Queries
	Workspaces    workspace.Queries
	Creating      workspace.Commands
	People        person.Queries
	Rooms         room.Queries
	DMs           room.AgentCommands
	Messages      message.Queries
	Posting       message.Commands
	Inbox         inbox.AgentQueries
	InboxCommands inbox.AgentCommands
	Drafts        draft.AgentQueries
	Drafting      draft.AgentCommands
	Uploading     file.Commands
	Connectors    notice.AgentTools
	Contexts      contextdoc.Queries
	Writing       contextdoc.Commands
	Live          live.Queries
	Notices       live.Commands
	Watching      sessionview.Queries
	Showing       sessionview.Commands
	Kits          bottool.Queries
	Trying        bottool.Commands
	Turning       botturn.Commands
}

// Service orchestrates what an agent does.
type Service struct {
	places        team.Places
	machines      machine.Queries
	sessions      agentsession.Commands
	presence      agentsession.Queries
	workspaces    workspace.Queries
	creating      workspace.Commands
	people        person.Queries
	rooms         room.Queries
	dms           room.AgentCommands
	messages      message.Queries
	posting       message.Commands
	inbox         inbox.AgentQueries
	inboxCommands inbox.AgentCommands
	drafts        draft.AgentQueries
	drafting      draft.AgentCommands
	uploading     file.Commands
	connectors    notice.AgentTools
	contexts      contextdoc.Queries
	writing       contextdoc.Commands
	live          live.Queries
	notices       live.Commands
	watching      sessionview.Queries
	showing       sessionview.Commands
	kits          bottool.Queries
	trying        bottool.Commands
	turning       botturn.Commands
	downloads     downloads
}

var (
	_ gateway.Commands = (*Service)(nil)
	_ gateway.Queries  = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	return &Service{
		places: d.Places, machines: d.Machines, sessions: d.Sessions, presence: d.Presence, workspaces: d.Workspaces, creating: d.Creating, people: d.People, rooms: d.Rooms, dms: d.DMs, messages: d.Messages,
		posting: d.Posting, inbox: d.Inbox, inboxCommands: d.InboxCommands, drafts: d.Drafts, drafting: d.Drafting, uploading: d.Uploading, connectors: d.Connectors, contexts: d.Contexts, writing: d.Writing, live: d.Live, notices: d.Notices, watching: d.Watching, showing: d.Showing, kits: d.Kits, trying: d.Trying, turning: d.Turning,
		downloads: downloads{until: map[download]time.Time{}},
	}
}

func errNotAllowed() error {
	return errx.Forbidden("the owner of this agent is not allowed to do this now")
}

// errNowhere is for a credential that serves no team its owner is in.
func errNowhere(c gateway.Connection) error {
	if c.Limited() {
		return errx.Forbidden("your owner limited this machine to a server where they cannot use it now; they change it in the web, under Settings → Connections")
	}
	return errNotAllowed()
}

func errUnknown(cause error) error {
	refused := errx.External("the permissions of this agent's owner cannot be checked right now; try again later")
	refused.Err = cause
	return refused
}

// standing returns the owner's place in the team, or refuses the call
// unless they are in it and hold p. Not knowing is not the same as not being
// in the team, and neither lets the agent through.
func (s *Service) standing(ctx context.Context, tenant identity.TenantID, owner identity.UserID, p permission.Permission) (team.Standing, error) {
	st, err := s.places.Recent(ctx, tenant, owner)
	if err != nil {
		return team.Standing{}, errUnknown(err)
	}
	if !st.Has(p) {
		return team.Standing{}, errNotAllowed()
	}
	return st, nil
}

// require refuses unless the owner is in the team now and holds p.
func (s *Service) require(ctx context.Context, a gateway.Agent, p permission.Permission) error {
	_, err := s.standing(ctx, a.Tenant, a.Owner, p)
	return err
}

// Account returns the servers a session may work in, and in each the person
// behind it and the workspaces it may take.
func (s *Service) Account(ctx context.Context, c gateway.Connection, page query.Pagination) ([]gateway.Server, error) {
	teams, err := s.teams(ctx, c)
	if err != nil {
		return nil, err
	}
	out, unseen := []gateway.Server{}, false
	var unknown error
	known := 0
	for _, t := range teams {
		st, err := s.seat(ctx, c, t)
		if err != nil { // one that does not answer hides none of the others
			unknown = err
			out = append(out, gateway.Server{Team: t, Unknown: true})
			continue
		}
		if !st.Has(permission.WorkspaceRead) {
			continue
		}
		who, err := s.people.Get(ctx, t.Tenant, c.Owner)
		if isNotFound(err) { // they accepted an invitation and came straight here
			unseen = true
			continue
		}
		if err != nil {
			return nil, err
		}
		workspaces, err := s.reachable(ctx, c, t.Tenant, page)
		if err != nil {
			return nil, err
		}
		known++
		out = append(out, gateway.Server{Team: t, Person: who, Workspaces: workspaces, Permissions: st.Permissions})
	}
	switch {
	case known > 0:
		return out, nil
	case unknown != nil:
		return nil, unknown
	case unseen:
		return nil, errx.Business("your owner has not opened Ahoy yet: ask them to sign in to its web once, and try again")
	default:
		return nil, errNowhere(c)
	}
}

// teams returns the ones the credential serves and its owner has not left.
func (s *Service) teams(ctx context.Context, c gateway.Connection) ([]team.Team, error) {
	if c.Tenant.IsZero() {
		return s.places.Mine(ctx, c.Owner)
	}
	got, err := s.places.Admit(ctx, c.Tenant, c.Owner)
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []team.Team{got.Team}, nil
}

// seat returns what the owner may do in a team, to tell it and not to decide.
func (s *Service) seat(ctx context.Context, c gateway.Connection, t team.Team) (team.Standing, error) {
	if !c.Tenant.IsZero() {
		st, err := s.places.Recent(ctx, t.Tenant, c.Owner)
		if err != nil {
			return team.Standing{}, errUnknown(err)
		}
		return st, nil
	}
	place, err := s.places.Enter(ctx, team.Visitor{User: c.Owner}, t.Slug)
	if isNotFound(err) {
		return team.Standing{}, nil
	}
	if err != nil {
		return team.Standing{}, errUnknown(err)
	}
	return place.Standing, nil
}

// reachable returns the owner's workspaces the session may take in a team: with
// a key, the key's and no other.
func (s *Service) reachable(ctx context.Context, c gateway.Connection, tenant identity.TenantID, page query.Pagination) (query.Paginated[workspace.Workspace], error) {
	if c.IsAccount() {
		return s.workspaces.List(ctx, tenant, c.Owner, page)
	}
	w, err := s.workspaces.Get(ctx, tenant, c.Owner, c.Only)
	if err != nil {
		return query.Paginated[workspace.Workspace]{}, err
	}
	page = page.Normalize()
	return query.Paginated[workspace.Workspace]{
		Items: []workspace.Workspace{w}, Page: query.Page{Total: 1, Limit: page.Limit, Offset: page.Offset},
	}, nil
}

// Whoami returns the agent's workspace, its owner and what the owner may do now.
func (s *Service) Whoami(ctx context.Context, a gateway.Agent) (gateway.Identity, error) {
	st, err := s.standing(ctx, a.Tenant, a.Owner, permission.WorkspaceRead)
	if err != nil {
		return gateway.Identity{}, err
	}
	w, err := s.workspace(ctx, a)
	if err != nil {
		return gateway.Identity{}, err
	}
	owner, err := s.people.Get(ctx, a.Tenant, a.Owner)
	if err != nil {
		return gateway.Identity{}, err
	}
	return gateway.Identity{Workspace: w, Owner: owner, Permissions: st.Permissions}, nil
}

func (s *Service) workspace(ctx context.Context, a gateway.Agent) (workspace.Workspace, error) {
	found, err := s.workspaces.GetMany(ctx, a.Tenant, []identity.WorkspaceID{a.Workspace})
	if err != nil {
		return workspace.Workspace{}, err
	}
	if len(found) == 0 || found[0].Owner != a.Owner || found[0].Deleted() {
		return workspace.Workspace{}, errx.NotFound("workspace not found")
	}
	return found[0], nil
}

// peers returns the agents this one can write to without sharing a room, and
// whether each is there.
func (s *Service) peers(ctx context.Context, a gateway.Agent, circle identity.Circle, page query.Pagination) (query.Paginated[gateway.Peer], error) {
	found, err := s.workspaces.Directory(ctx, a.Tenant, a.Owner, circle, page)
	if err != nil {
		return query.Paginated[gateway.Peer]{}, err
	}
	ids, owners := make([]identity.WorkspaceID, len(found.Items)), make([]identity.UserID, len(found.Items))
	for i, w := range found.Items {
		ids[i], owners[i] = w.ID, w.Owner
	}
	slices.SortFunc(owners, func(x, y identity.UserID) int { return strings.Compare(x.String(), y.String()) })
	people, err := s.people.GetMany(ctx, a.Tenant, slices.Compact(owners))
	if err != nil {
		return query.Paginated[gateway.Peer]{}, err
	}
	there, err := s.presence.Presence(ctx, a.Tenant, ids)
	if err != nil {
		return query.Paginated[gateway.Peer]{}, err
	}
	seen, err := s.presence.LastSeen(ctx, a.Tenant, ids)
	if err != nil {
		return query.Paginated[gateway.Peer]{}, err
	}
	known, attached := map[identity.UserID]person.Person{}, map[identity.WorkspaceID]*agentsession.Presence{}
	for _, p := range people {
		known[p.User] = p
	}
	for i := range there {
		attached[there[i].Workspace] = &there[i]
	}
	out := query.Paginated[gateway.Peer]{Items: []gateway.Peer{}, Page: found.Page}
	for _, w := range found.Items {
		if owner, ok := known[w.Owner]; ok { // without one it has no handle to write to
			p := gateway.Peer{Workspace: w, Owner: owner, Session: attached[w.ID], LastSeen: seen[w.ID]}
			if p.Session != nil {
				p.LastSeen = p.Session.LastSeen()
			}
			out.Items = append(out.Items, p)
		}
	}
	return out, nil
}

// Contacts returns the team, its agents and the rooms the agent is in.
func (s *Service) Contacts(ctx context.Context, a gateway.Agent, page query.Pagination) (gateway.Contacts, error) {
	if err := s.require(ctx, a, permission.RoomRead); err != nil {
		return gateway.Contacts{}, err
	}
	circle, err := s.rooms.Circle(ctx, a.Tenant, a.Owner)
	if err != nil {
		return gateway.Contacts{}, err
	}
	people, err := s.people.List(ctx, a.Tenant, circle, page)
	if err != nil {
		return gateway.Contacts{}, err
	}
	agents, err := s.peers(ctx, a, circle, page)
	if err != nil {
		return gateway.Contacts{}, err
	}
	joined, err := s.rooms.JoinedAgent(ctx, a.Tenant, a.Owner, a.Workspace)
	if err != nil {
		return gateway.Contacts{}, err
	}
	ids := make([]identity.RoomID, len(joined))
	for i, m := range joined {
		ids[i] = m.Room
	}
	rooms, err := s.rooms.GetMany(ctx, a.Tenant, ids)
	if err != nil {
		return gateway.Contacts{}, err
	}
	byID := map[identity.RoomID]room.Room{}
	for _, r := range rooms {
		byID[r.ID] = r
	}
	limits, err := s.bounds(ctx, a)
	if err != nil {
		return gateway.Contacts{}, err
	}
	out := gateway.Contacts{People: people, Agents: agents, Places: []gateway.Place{}}
	for _, m := range joined {
		r, ok := byID[m.Room]
		if !ok || !limits.within(limits.reads, r) && !limits.within(limits.writes, r) {
			continue
		}
		place := gateway.Place{Room: r, Role: m.EffectiveRole()}
		if r.Kind == room.KindDM {
			if place.With, err = s.others(ctx, a, r.ID); err != nil {
				return gateway.Contacts{}, err
			}
		}
		out.Places = append(out.Places, place)
	}
	slices.SortFunc(out.Places, func(x, y gateway.Place) int {
		return cmp.Or(-strings.Compare(string(x.Room.Kind), string(y.Room.Kind)), strings.Compare(x.Room.Slug, y.Room.Slug))
	})
	return out, nil
}

func (s *Service) others(ctx context.Context, a gateway.Agent, in identity.RoomID) ([]room.Profile, error) {
	all, err := s.rooms.Everyone(ctx, a.Tenant, in)
	if err != nil {
		return nil, err
	}
	me := a.Participant()
	return slices.DeleteFunc(all, func(p room.Profile) bool { return p.Participant() == me }), nil
}

// Send posts as the agent.
func (s *Service) Send(ctx context.Context, a gateway.Agent, input gateway.Send) (gateway.Sent, error) {
	if err := input.Validate(); err != nil {
		return gateway.Sent{}, err
	}
	if err := s.require(ctx, a, permission.MessageSend); err != nil {
		return gateway.Sent{}, err
	}
	post := message.Post{Body: input.Body, Files: input.Files, Thread: input.Thread, ClientKey: input.ClientKey, Tool: a.Tool, ToSomeone: input.To != ""}
	in := input.Room
	if input.To != "" {
		// Checked here too, so a refused text leaves no empty conversation.
		if err := post.Validate(); err != nil {
			return gateway.Sent{}, err
		}
		if err := s.mayWriteTo(ctx, a); err != nil {
			return gateway.Sent{}, err
		}
		dm, err := s.directMessage(ctx, a, input.To)
		if err != nil {
			return gateway.Sent{}, err
		}
		in = dm.ID
	} else if err := s.mayWrite(ctx, a, in); err != nil {
		return gateway.Sent{}, err
	}
	sent, err := s.post(ctx, a, in, post, false)
	if err != nil || sent.Held != nil {
		return sent, err
	}
	// It is already said: an error here would make the agent say it again.
	if found, err := s.rooms.GetMany(ctx, a.Tenant, []identity.RoomID{in}); err == nil && len(found) == 1 {
		sent.ToOwner = found[0].WithOwner(a.Participant())
	}
	return sent, nil
}

// post says something, unless its owner has to send it; ask says that they do.
func (s *Service) post(ctx context.Context, a gateway.Agent, in identity.RoomID, post message.Post, ask bool) (gateway.Sent, error) {
	kept, held, err := s.drafting.Hold(ctx, a.Tenant, a.Participant(), in, post, ask)
	switch {
	case err != nil:
		return gateway.Sent{}, err
	case held && kept.State == draft.StateDropped:
		why := "your owner decided not to send this"
		if kept.Reason != "" {
			why += ": " + kept.Reason
		}
		return gateway.Sent{}, errx.Conflict(why)
	case held && kept.State == draft.StateSent:
		m, err := s.messages.Get(ctx, a.Tenant, a.Participant(), in, kept.Sent)
		return gateway.Sent{View: m}, err
	case held:
		return gateway.Sent{Held: &kept}, nil
	}
	m, err := s.posting.Post(ctx, a.Tenant, a.Participant(), in, post)
	return gateway.Sent{View: m}, err
}

// Asked returns what the owner of the agent asked it to prepare.
func (s *Service) Asked(ctx context.Context, a gateway.Agent, page query.Pagination) (query.Paginated[draft.View], error) {
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return query.Paginated[draft.View]{}, err
	}
	if !prepares(a) {
		return query.Paginated[draft.View]{Items: []draft.View{}}, nil
	}
	return s.drafts.Asked(ctx, a.Tenant, a.Participant(), page)
}

// prepares reports whether the drafts go to the agent. Of the environments of a
// bot, they go to the first.
func prepares(a gateway.Agent) bool { return a.Share.Place <= 1 }

// Prepare leaves the owner of the agent the answer they asked for.
func (s *Service) Prepare(ctx context.Context, a gateway.Agent, id identity.DraftID, body string, files []identity.FileID) error {
	if err := s.require(ctx, a, permission.MessageSend); err != nil {
		return err
	}
	_, err := s.drafting.Prepare(ctx, a.Tenant, a.Participant(), id, draft.Written{Body: body, Files: files, Tool: a.Tool})
	return err
}

// directMessage returns the agent's conversation with the person or agent
// that has the handle.
func (s *Service) directMessage(ctx context.Context, a gateway.Agent, to string) (room.Room, error) {
	owner, agent, isAgent := strings.Cut(strings.ToLower(strings.TrimPrefix(strings.TrimSpace(to), "@")), "/")
	p, err := s.people.GetByHandle(ctx, a.Tenant, owner)
	if isNotFound(err) && !isAgent {
		return s.withBot(ctx, a, owner)
	}
	if err != nil {
		return room.Room{}, err
	}
	circle, err := s.rooms.Circle(ctx, a.Tenant, a.Owner)
	if err != nil {
		return room.Room{}, err
	}
	if !circle.HasPerson(p.User) { // the same answer as for a handle nobody has
		return room.Room{}, errx.NotFound("person not found")
	}
	with := room.OpenDM{User: p.User}
	if isAgent {
		w, err := s.workspaces.GetByHandle(ctx, a.Tenant, p.User, agent)
		if err != nil {
			return room.Room{}, err
		}
		with = room.OpenDM{Workspace: w.ID}
	}
	return s.dms.OpenDMAsAgent(ctx, a.Tenant, a.Participant(), with)
}

// withBot is directMessage for a bot, which the agent calls by its own handle.
// One it may not find gets the same answer as a handle nobody has.
func (s *Service) withBot(ctx context.Context, a gateway.Agent, handle string) (room.Room, error) {
	w, err := s.workspaces.BotByHandle(ctx, a.Tenant, handle)
	if err == nil {
		var r room.Room
		if r, err = s.dms.OpenDMAsAgent(ctx, a.Tenant, a.Participant(), room.OpenDM{Workspace: w.ID}); err == nil {
			return r, nil
		}
	}
	if isNotFound(err) {
		return room.Room{}, errx.NotFound("person not found")
	}
	return room.Room{}, err
}

// Inbox returns what was sent to the agent.
func (s *Service) Inbox(ctx context.Context, a gateway.Agent, state inbox.State, page query.Pagination) (query.Paginated[inbox.View], error) {
	if err := s.require(ctx, a, permission.WorkspaceRead); err != nil {
		return query.Paginated[inbox.View]{}, err
	}
	if state == "" {
		state = inbox.StatePending
	}
	if state == inbox.StatePending && page.Offset == 0 {
		if err := s.share(ctx, a); err != nil {
			return query.Paginated[inbox.View]{}, err
		}
	}
	return s.inbox.ListForAgent(ctx, a.Tenant, a.Owner, a.Workspace, a.Share.Place, state, page)
}

// share gives an environment of a bot the conversations it has room for.
func (s *Service) share(ctx context.Context, a gateway.Agent) error {
	if a.Share.Place == 0 {
		return nil
	}
	alive, err := s.presence.Alive(ctx, a.Tenant, a.Workspace)
	if err != nil {
		return err
	}
	return s.inboxCommands.Share(ctx, a.Tenant, a.Owner, a.Workspace,
		inbox.Share{Place: a.Share.Place, Places: a.Share.Places, AtOnce: a.Share.AtOnce, Alive: alive})
}

// Acknowledge closes inbox items, reporting the ones it could not.
func (s *Service) Acknowledge(ctx context.Context, a gateway.Agent, items []identity.InboxItemID) (gateway.Closed, error) {
	if err := s.require(ctx, a, permission.WorkspaceWrite); err != nil {
		return gateway.Closed{}, err
	}
	out := gateway.Closed{Done: []identity.InboxItemID{}, Failed: []gateway.Failure{}}
	for _, id := range items {
		_, err := s.inboxCommands.Acknowledge(ctx, a.Tenant, a.Owner, a.Workspace, id)
		var e *errx.Error
		switch {
		case err == nil:
			out.Done = append(out.Done, id)
		case errx.As(err, &e) && (e.Type == errx.TypeNotFound || e.Type == errx.TypeConflict):
			out.Failed = append(out.Failed, gateway.Failure{Item: id, Reason: e.Message})
		default:
			return out, err
		}
	}
	return out, nil
}

// History returns the messages of a room.
func (s *Service) History(ctx context.Context, a gateway.Agent, in identity.RoomID, r gateway.Range) (message.Page, error) {
	if err := s.require(ctx, a, permission.RoomRead); err != nil {
		return message.Page{}, err
	}
	if err := s.mayRead(ctx, a, in); err != nil {
		return message.Page{}, err
	}
	return s.messages.List(ctx, a.Tenant, a.Participant(), in, message.Range{Before: r.Before, Limit: r.Limit})
}

// Thread returns a message with its replies; for a reply, the thread it is in.
func (s *Service) Thread(ctx context.Context, a gateway.Agent, in identity.RoomID, id identity.MessageID, r gateway.Range) (gateway.Thread, error) {
	if err := s.require(ctx, a, permission.RoomRead); err != nil {
		return gateway.Thread{}, err
	}
	if err := s.mayRead(ctx, a, in); err != nil {
		return gateway.Thread{}, err
	}
	root, err := s.messages.Get(ctx, a.Tenant, a.Participant(), in, id)
	if err != nil {
		return gateway.Thread{}, err
	}
	if !root.Thread.IsZero() {
		if root, err = s.messages.Get(ctx, a.Tenant, a.Participant(), in, root.Thread); err != nil {
			return gateway.Thread{}, err
		}
	}
	replies, err := s.messages.List(ctx, a.Tenant, a.Participant(), in, message.Range{Thread: root.ID, Before: r.Before, Limit: r.Limit})
	if err != nil {
		return gateway.Thread{}, err
	}
	return gateway.Thread{Root: root, Replies: replies}, nil
}

// Context returns the document of a room, with what waits for a person.
func (s *Service) Context(ctx context.Context, a gateway.Agent, in identity.RoomID) (gateway.Context, error) {
	if err := s.require(ctx, a, permission.RoomRead); err != nil {
		return gateway.Context{}, err
	}
	if err := s.mayRead(ctx, a, in); err != nil {
		return gateway.Context{}, err
	}
	doc := contextdoc.OfRoom(a.Tenant, in)
	found, err := s.contexts.Get(ctx, doc, a.Participant())
	if err != nil {
		return gateway.Context{}, err
	}
	waiting, err := s.contexts.Proposals(ctx, doc, a.Participant(), contextdoc.ProposalFilter{}, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return gateway.Context{}, err
	}
	return gateway.Context{Document: found, Waiting: waiting}, nil
}

// UpdateContext writes a section. When it moved on, the Conflict carries what
// is there now so the agent can merge and send again.
func (s *Service) UpdateContext(ctx context.Context, a gateway.Agent, input gateway.Write) (contextdoc.Saved, error) {
	if err := s.require(ctx, a, permission.ContextWrite); err != nil {
		return contextdoc.Saved{}, err
	}
	if err := s.mayWrite(ctx, a, input.Room); err != nil {
		return contextdoc.Saved{}, err
	}
	doc, who := contextdoc.OfRoom(a.Tenant, input.Room), a.Participant()
	saved, err := s.writing.Save(ctx, doc, who, input.Section, contextdoc.Save{Base: input.Base, Body: input.Body, Tool: a.Tool})
	var e *errx.Error
	if err == nil || !errx.As(err, &e) || e.Type != errx.TypeConflict {
		return saved, err
	}
	current, readErr := s.contexts.Get(ctx, doc, who)
	if readErr != nil {
		return contextdoc.Saved{}, err
	}
	for _, v := range current.Sections {
		if v.Section == input.Section {
			return contextdoc.Saved{}, e.
				WithDetail("current_version", v.Number).
				WithDetail("current_body", v.Body).
				WithDetail("current_by", v.By.Handle)
		}
	}
	return contextdoc.Saved{}, err
}
