package pushsvc

import (
	"context"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// leave stores a notice for each device of a person who wants to be told.
func (s *Service) leave(ctx context.Context, tenant identity.TenantID, w push.Waits) error {
	devices, err := s.devices(ctx, w.User)
	if err != nil || len(devices) == 0 {
		return err
	}
	wants, err := s.Repository.Preferences(ctx, tenant, w.User)
	if err != nil || !wants.Wants(w.Kind) {
		return err
	}
	for _, d := range devices {
		if err := s.Repository.AddNotice(ctx, push.Notice{
			ID: identity.NewPushNoticeID(), Tenant: tenant, Device: d.ID, User: w.User, Kind: w.Kind, Room: w.Room, Subject: w.Subject,
			CreatedAt: w.At, DueAt: s.now().UTC().Add(push.Wait),
		}); err != nil {
			return err
		}
	}
	return nil
}

// Left implements push.Commands.
func (s *Service) Left(ctx context.Context, tenant identity.TenantID, input push.Waits) error {
	return s.leave(ctx, tenant, input)
}

// Proposed implements push.Commands. Everyone who writes in the document may
// decide, but only who manages the room is interrupted for it.
func (s *Service) Proposed(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.ContextProposalID, at time.Time) error {
	members, err := s.Rooms.Everyone(ctx, tenant, in)
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.Kind != room.KindPerson || !m.Role.Can(room.ActionManage) {
			continue
		}
		if err := s.leave(ctx, tenant, push.Waits{Kind: push.KindProposal, User: m.User, Room: in, Subject: id.String(), At: at}); err != nil {
			return err
		}
	}
	return nil
}

// Said implements push.Commands.
func (s *Service) Said(ctx context.Context, tenant identity.TenantID, id identity.MessageID) error {
	m, there, err := s.message(ctx, tenant, id)
	if err != nil || !there || m.Notice() {
		return err
	}
	told, err := s.audience(ctx, m)
	if err != nil {
		return err
	}
	for user, kind := range told {
		if err := s.leave(ctx, tenant, push.Waits{Kind: kind, User: user, Room: m.Room, Subject: m.ID.String(), At: m.CreatedAt}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) message(ctx context.Context, tenant identity.TenantID, id identity.MessageID) (message.Message, bool, error) {
	found, err := s.Messages.GetMany(ctx, tenant, []identity.MessageID{id})
	if err != nil || len(found) == 0 {
		return message.Message{}, false, err
	}
	return found[0], found[0].DeletedAt == nil, nil
}

// audience says whom a message is for, and why. What the agent of a person
// writes in a channel is theirs, so it does not tell them; a bot speaks for
// itself.
func (s *Service) audience(ctx context.Context, m message.Message) (map[identity.UserID]push.Kind, error) {
	told := map[identity.UserID]push.Kind{}
	r, there, err := s.room(ctx, m.Tenant, m.Room)
	if err != nil || !there {
		return told, err
	}
	if !m.Thread.IsZero() && r.Kind != room.KindDM {
		root, there, err := s.message(ctx, m.Tenant, m.Thread)
		if err != nil {
			return nil, err
		}
		if there && root.Author.Workspace.IsZero() && !root.Notice() {
			told[root.Author.User] = push.KindReply
		}
	}
	for _, x := range m.Mentions {
		if x.Workspace.IsZero() {
			told[x.User] = push.KindMention
		}
	}
	names, err := s.Rooms.Names(ctx, m.Tenant, []room.Participant{m.Author.Participant})
	if err != nil {
		return nil, err
	}
	if !names[m.Author.Participant].Bot {
		delete(told, m.Author.User)
	}
	if r.Kind == room.KindDM {
		if err := s.addressees(ctx, r, m, told); err != nil {
			return nil, err
		}
	}
	return told, nil
}

// addressees adds the people a direct message is with. The owner of an agent
// reads what others say to it, but it is not for them. Alone with its owner,
// what the agent says is for them.
func (s *Service) addressees(ctx context.Context, r room.Room, m message.Message, told map[identity.UserID]push.Kind) error {
	if r.BetweenAgents() {
		return nil
	}
	members, err := s.Rooms.Everyone(ctx, r.Tenant, r.ID)
	if err != nil {
		return err
	}
	people := slices.DeleteFunc(slices.Clone(members), func(p room.Profile) bool { return p.Kind != room.KindPerson })
	for _, p := range people {
		owns := slices.ContainsFunc(members, func(a room.Profile) bool { return a.Kind == room.KindAgent && a.User == p.User })
		if owns && len(people) > 1 || m.By(p.Participant()) {
			continue
		}
		told[p.User] = push.KindDirect
	}
	return nil
}

func (s *Service) room(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (room.Room, bool, error) {
	found, err := s.Rooms.GetMany(ctx, tenant, []identity.RoomID{id})
	if err != nil || len(found) == 0 {
		return room.Room{}, false, err
	}
	return found[0], true, nil
}

// write says what to show for a notice, from how things are now. It reports
// false when there is nothing to tell any more: it was read or decided, or the
// person is no longer there.
func (s *Service) write(ctx context.Context, n push.Notice) (push.Text, bool, error) {
	none := push.Text{}
	place, in, err := s.place(ctx, n.Tenant, n.User)
	if err != nil || !in {
		return none, false, err
	}
	standing, err := s.Places.Recent(ctx, n.Tenant, n.User)
	if err != nil || !standing.Has(permission.RoomRead) {
		return none, false, err
	}
	here, err := s.Rooms.PeopleIn(ctx, n.Tenant, n.Room, []identity.UserID{n.User})
	if err != nil || len(here) == 0 {
		return none, false, err
	}
	r, there, err := s.room(ctx, n.Tenant, n.Room)
	if err != nil || !there {
		return none, false, err
	}
	title, path, tag := "", "/activity", "waiting"
	switch n.Kind {
	case push.KindDirect, push.KindMention, push.KindReply:
		tag = n.Room.String()
		var thread identity.MessageID
		title, path, thread, err = s.aboutMessage(ctx, n, r)
		// A thread is read by itself, so its notice goes by itself too.
		if !thread.IsZero() && !r.BetweenAgents() {
			tag += ":" + thread.String()
		}
	case push.KindDraft:
		title, err = s.aboutDraft(ctx, n)
	case push.KindApproval:
		title, err = s.aboutApproval(ctx, n)
	case push.KindCall:
		title, err = s.aboutCall(ctx, n)
	case push.KindTool:
		title, err = s.aboutTool(ctx, n)
	case push.KindHands:
		title, err = s.aboutHands(ctx, n)
	case push.KindProposal:
		title, err = s.aboutProposal(ctx, n, r)
	}
	if err != nil || title == "" {
		return none, false, err
	}
	return push.Text{Title: title, Body: place.Name, URL: s.address(place, path), Tag: n.Tenant.String() + ":" + tag, Pending: s.pending(ctx, n.User)}, true, nil
}

// aboutMessage and the ones below return an empty title when there is nothing
// to tell.
func (s *Service) aboutMessage(ctx context.Context, n push.Notice, r room.Room) (title, path string, thread identity.MessageID, err error) {
	id, err := identity.ParseMessageID(n.Subject)
	if err != nil {
		return "", "", thread, err
	}
	m, there, err := s.message(ctx, n.Tenant, id)
	if err != nil || !there {
		return "", "", thread, err
	}
	read, err := s.Messages.HasRead(ctx, n.User, m)
	if err != nil || read {
		return "", "", thread, err
	}
	who, err := s.author(ctx, m, r)
	if err != nil {
		return "", "", thread, err
	}
	path = "/rooms/" + r.ID.String()
	if r.Kind == room.KindDM {
		path = "/dms/" + r.ID.String()
	}
	if !m.Thread.IsZero() {
		path += "?thread=" + m.Thread.String()
	}
	switch n.Kind {
	case push.KindMention:
		return who + " mentioned you in " + r.Label(), path, m.Thread, nil
	case push.KindReply:
		return who + " replied to you in " + r.Label(), path, m.Thread, nil
	}
	return who + " wrote to you", path, m.Thread, nil
}

// author is who the web shows as such: in a channel, an agent of a person
// speaks for them.
func (s *Service) author(ctx context.Context, m message.Message, r room.Room) (string, error) {
	writer, owner := m.Author.Participant, room.Participant{User: m.Author.User}
	names, err := s.Rooms.Names(ctx, m.Tenant, []room.Participant{writer, owner})
	if err != nil {
		return "", err
	}
	if r.Kind != room.KindDM && !names[writer].Bot {
		writer = owner
	}
	return called(names[writer]), nil
}

func called(n room.Named) string {
	switch {
	case n.Name != "":
		return n.Name
	case n.Handle != "":
		return n.Handle
	}
	return "Someone"
}

func (s *Service) aboutDraft(ctx context.Context, n push.Notice) (string, error) {
	// From the newest: one that is minutes old is on the first page.
	found, err := s.Drafts.List(ctx, n.Tenant, n.User, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return "", err
	}
	for _, d := range found.Items {
		if d.ID.String() == n.Subject && d.State == draft.StateReady {
			return called(d.Agent) + " left something for you to send", nil
		}
	}
	return "", nil
}

func (s *Service) aboutApproval(ctx context.Context, n push.Notice) (string, error) {
	id, err := identity.ParseInboxItemID(n.Subject)
	if err != nil {
		return "", err
	}
	found, err := s.Inboxes.List(ctx, n.Tenant, n.User, inbox.Filter{State: inbox.StateAwaiting, Items: []identity.InboxItemID{id}}, query.Pagination{Limit: 1})
	if err != nil || len(found.Items) == 0 {
		return "", err
	}
	return "A message for " + called(found.Items[0].Agent) + " needs your approval", nil
}

func (s *Service) aboutCall(ctx context.Context, n push.Notice) (string, error) {
	found, err := s.Calls.Asked(ctx, n.Tenant, n.User)
	if err != nil {
		return "", err
	}
	for _, c := range found {
		if c.ID.String() == n.Subject {
			return called(c.Agent) + " asks to use " + c.Source, nil
		}
	}
	return "", nil
}

func (s *Service) aboutTool(ctx context.Context, n push.Notice) (string, error) {
	found, err := s.Tools.Asked(ctx, n.Tenant, n.User)
	if err != nil {
		return "", err
	}
	for _, c := range found {
		if c.ID.String() == n.Subject {
			return c.Name + " asks to do something in " + c.Title, nil
		}
	}
	return "", nil
}

func (s *Service) aboutHands(ctx context.Context, n push.Notice) (string, error) {
	found, err := s.Turns.Asked(ctx, n.Tenant, n.User)
	if err != nil {
		return "", err
	}
	for _, a := range found {
		if a.ID.String() == n.Subject {
			return a.Name + " needs you to do something", nil
		}
	}
	return "", nil
}

func (s *Service) aboutProposal(ctx context.Context, n push.Notice, r room.Room) (string, error) {
	found, err := s.Contexts.Proposals(ctx, contextdoc.OfRoom(n.Tenant, n.Room), room.Participant{User: n.User}, contextdoc.ProposalFilter{}, query.Pagination{Limit: query.MaxLimit})
	if err != nil {
		return "", err
	}
	for _, p := range found.Items {
		if p.ID.String() == n.Subject {
			return called(p.By) + " proposed a change in " + r.Label(), nil
		}
	}
	return "", nil
}
