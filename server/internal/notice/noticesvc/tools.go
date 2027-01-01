package noticesvc

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

const (
	// there is how long after it last asked an app still counts as connected.
	there = time.Minute
	// askedAtOnce is how many calls a person is shown at a time.
	askedAtOnce = 100
)

// Declare stores what an app says that it can do.
func (s *Service) Declare(ctx context.Context, app notice.Source, tools notice.Tools) error {
	if err := tools.Validate(); err != nil {
		return err
	}
	tools = tools.Tidy()
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, app.Tenant, app.Room, app.ID)
		if err != nil || len(source.Tools) == 0 && len(tools) == 0 || reflect.DeepEqual(source.Tools, tools) {
			return err
		}
		source.Tools = tools
		if err := s.repo.Update(ctx, source); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewToolsChanged(source, s.now()))
	})
}

// LinkAgent gives an agent of user what a source brings and can do.
func (s *Service) LinkAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID, agent identity.WorkspaceID, grants notice.Grants) error {
	if err := grants.Validate(); err != nil {
		return err
	}
	if err := s.manages(ctx, tenant, user, in); err != nil {
		return err
	}
	who := room.Participant{User: user, Workspace: agent}
	if _, err := s.rooms.Access(ctx, tenant, who, in); err != nil {
		if isType(err, errx.TypeNotFound) || isType(err, errx.TypeAuthorization) {
			return errx.Validation("the agent has to be yours, and in this channel").WithDetail("field", "agent")
		}
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, in, id)
		if err != nil {
			return err
		}
		for name := range grants {
			if !slices.ContainsFunc(source.Offers(), func(t notice.Tool) bool { return t.Name == name }) {
				return errx.Validation(source.Name+" has no tool called "+name).WithDetail("field", "tools")
			}
		}
		link := notice.Link{Tenant: tenant, Source: id, Workspace: agent, Owner: user, Grants: grants, CreatedAt: s.now()}
		if err := s.repo.Link(ctx, link); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewAgentLinked(source, link, s.now()))
	})
}

// UnlinkAgent takes a source away from an agent.
func (s *Service) UnlinkAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, in identity.RoomID, id identity.NoticeSourceID, agent identity.WorkspaceID) error {
	denied := s.manages(ctx, tenant, user, in)
	if denied != nil && !isType(denied, errx.TypeAuthorization) {
		return denied
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		source, err := s.repo.Lock(ctx, tenant, in, id)
		if err != nil {
			return err
		}
		links, err := s.repo.Links(ctx, tenant, id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(links, func(x notice.Link) bool { return x.Workspace == agent })
		if denied != nil && (i < 0 || links[i].Owner != user) {
			return denied
		}
		if i < 0 {
			return nil
		}
		if err := s.repo.Unlink(ctx, tenant, id, agent); err != nil {
			return err
		}
		return s.events.Publish(ctx, notice.NewAgentUnlinked(source, links[i], user, s.now()))
	})
}

// AgentLeft forgets what an agent had in a room it left.
func (s *Service) AgentLeft(ctx context.Context, tenant identity.TenantID, in identity.RoomID, agent identity.WorkspaceID) error {
	return s.repo.UnlinkRoom(ctx, tenant, in, agent)
}

// AgentHandedOver forgets what its former owner gave an agent.
func (s *Service) AgentHandedOver(ctx context.Context, tenant identity.TenantID, from identity.UserID, agent identity.WorkspaceID) error {
	return s.repo.UnlinkOwner(ctx, tenant, from, agent)
}

// Listening returns the agents that hear a source.
func (s *Service) Listening(ctx context.Context, tenant identity.TenantID, id identity.NoticeSourceID) ([]notice.Link, error) {
	return s.repo.Links(ctx, tenant, id)
}

// scene is where an agent uses a tool: who is outside there, if anybody.
type scene struct {
	message message.Message // zero when it is about no message
	// lately is the last message of each app, of those attended to that someone
	// outside wrote.
	lately  map[identity.NoticeSourceID]message.Message
	thread  identity.MessageID
	outside bool // what the agent reads there may be of someone outside
	trusted bool // and it has there what it has with the team
	// Who began the thread, as its app calls it; empty in any other.
	opener notice.Thread
	// customer is who the agent attends to, when there is no doubt.
	customer notice.Customer
}

func (s *Service) sceneOf(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.MessageID) (scene, error) {
	if len(ids) == 0 {
		return scene{}, nil
	}
	found, err := s.said.GetMany(ctx, tenant, ids)
	if err != nil {
		return scene{}, err
	}
	found = slices.DeleteFunc(found, func(m message.Message) bool { return m.DeletedAt != nil })
	if len(found) == 0 {
		return scene{}, notice.ErrNoTool()
	}
	at := scene{message: found[0], thread: threadOf(found[0]), lately: map[identity.NoticeSourceID]message.Message{}}
	if can, err := s.mayPost(ctx, tenant, agent, at.message.Room); err != nil || !can {
		return scene{}, either(err, notice.ErrNoTool())
	}
	several := false                    // as in a direct message, where not all is in a thread
	wrote := map[notice.Customer]bool{} // whoever is attended to, by who they are
	for _, m := range found {
		several = several || threadOf(m) != at.thread
		at.outside = at.outside || m.Outside != "" || m.Outsider != ""
		if m.Room != at.message.Room || several && at.outside {
			return scene{}, errx.Validation("those messages are of several conversations")
		}
		if m.Outsider != "" && !m.Ours {
			at.customer = notice.Customer{Via: m.Via, ID: m.OutsiderID, Name: m.Outsider}
			wrote[notice.Customer{Via: m.Via, ID: m.OutsiderID}] = true
			if m.Seq > at.lately[m.Via].Seq {
				at.lately[m.Via] = m
			}
		}
	}
	if several {
		return at, nil
	}
	people, err := s.said.Outsiders(ctx, tenant, at.thread)
	if err != nil {
		return scene{}, err
	}
	at.outside = at.outside || len(people) > 0
	switch {
	case len(wrote) == 0 && len(people) == 1:
		at.customer = notice.Customer(people[0])
	case len(wrote) != 1:
		at.customer = notice.Customer{}
	}
	if at.message.Outside != "" {
		at.opener, err = s.repo.FindThread(ctx, tenant, at.thread)
		if isType(err, errx.TypeNotFound) {
			err = nil
		}
	}
	return at, err
}

func either(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

func threadOf(m message.Message) identity.MessageID {
	if m.Thread.IsZero() {
		return m.ID
	}
	return m.Thread
}

// has reports whether a tool of a source is there in a scene. Where someone is
// outside, whatever they write reaches the model: it only gets what is for them.
func (at scene) has(source notice.Source, tool notice.Tool) bool {
	switch {
	case at.message.ID.IsZero():
		return tool.For == notice.ForTeam
	case tool.For == notice.ForTeam:
		return !at.outside || at.trusted
	case tool.Name == notice.ReplyTool:
		return at.opener.Source == source.ID
	}
	// For whom exactly is asked when it is used.
	return at.outside
}

// elsewhere says why a tool that the agent has is not for a conversation.
func elsewhere(o notice.Offered) error {
	switch {
	case o.Replies():
		return errx.Validation("nobody in this conversation can be answered through " + o.Source.Name)
	case o.Tool.For == notice.ForTeam:
		return errx.Validation("this tool is only for your team, and there is someone outside in this conversation")
	}
	return errx.Validation("this tool is only for someone outside, and there is nobody outside in this conversation")
}

// Offered returns the tools an agent has in the conversation of those messages.
func (s *Service) Offered(ctx context.Context, tenant identity.TenantID, agent room.Participant, messages []identity.MessageID, trusted bool) ([]notice.Offered, error) {
	all, err := s.granted(ctx, tenant, agent)
	if err != nil || len(all) == 0 || len(messages) == 0 {
		return all, err
	}
	at, err := s.sceneOf(ctx, tenant, agent, messages)
	if err != nil {
		if isType(err, errx.TypeNotFound) {
			return []notice.Offered{}, nil
		}
		return nil, err
	}
	at.trusted = trusted
	return slices.DeleteFunc(all, func(o notice.Offered) bool { return !at.has(o.Source, o.Tool) }), nil
}

// granted returns every tool that an agent was given, where it still is.
func (s *Service) granted(ctx context.Context, tenant identity.TenantID, agent room.Participant) ([]notice.Offered, error) {
	out := []notice.Offered{}
	linked, err := s.repo.LinkedTo(ctx, tenant, agent.Workspace)
	if err != nil {
		return nil, err
	}
	called, may, names := map[string]int{}, map[identity.RoomID]bool{}, map[string]bool{}
	for _, x := range linked {
		// The number goes by all of them, so that a name does not depend on
		// where the agent is.
		slug := x.Source.Slug()
		if called[slug]++; called[slug] > 1 {
			slug += strconv.Itoa(called[slug])
		}
		if x.Link.Owner != agent.User || len(x.Link.Grants) == 0 {
			continue
		}
		can, known := may[x.Source.Room]
		if !known {
			if can, err = s.mayPost(ctx, tenant, agent, x.Source.Room); err != nil {
				return nil, err
			}
			may[x.Source.Room] = can
		}
		for _, tool := range x.Source.Offers() {
			name := slug + "_" + tool.Name
			if grant, given := x.Link.Grants[tool.Name]; given && can && !names[name] {
				names[name] = true
				out = append(out, notice.Offered{Name: name, Source: x.Source, Tool: tool, Grant: grant})
			}
		}
	}
	return out, nil
}

func (s *Service) mayPost(ctx context.Context, tenant identity.TenantID, who room.Participant, in identity.RoomID) (bool, error) {
	access, err := s.rooms.Access(ctx, tenant, who, in)
	if isType(err, errx.TypeNotFound) || isType(err, errx.TypeAuthorization) {
		return false, nil
	}
	return err == nil && access.Can(room.ActionPost), err
}

// UseTool asks an app for something, for an agent.
func (s *Service) UseTool(ctx context.Context, tenant identity.TenantID, agent room.Participant, input notice.Ask) (notice.Used, error) {
	if err := input.Validate(); err != nil {
		return notice.Used{}, err
	}
	all, err := s.granted(ctx, tenant, agent)
	if err != nil {
		return notice.Used{}, err
	}
	i := slices.IndexFunc(all, func(o notice.Offered) bool { return o.Name == input.Name })
	if i < 0 {
		return notice.Used{}, notice.ErrNoTool()
	}
	at, err := s.sceneOf(ctx, tenant, agent, input.Messages)
	if err != nil {
		return notice.Used{}, err
	}
	at.trusted = input.Trusted
	tool := all[i]
	if !at.has(tool.Source, tool.Tool) {
		if at.message.ID.IsZero() {
			return notice.Used{}, errx.Validation("say in " + notice.MessageArgument + " which message you are attending to")
		}
		return notice.Used{}, elsewhere(tool)
	}
	used := notice.Used{Offered: tool, Room: tool.Source.Room, Thread: at.thread}
	if tool.Replies() {
		return used, nil
	}
	if tool.Tool.For == notice.ForCustomer && at.customer.ID == "" {
		return notice.Used{}, errx.Validation("several people outside are in this conversation, and it is not clear which one this is for")
	}
	now := s.now()
	call := notice.Call{
		ID: identity.NewConnectorCallID(), Tenant: tenant, Source: tool.Source.ID, Room: tool.Source.Room, Message: at.message.ID,
		Workspace: agent.Workspace, Owner: agent.User, ClientKey: input.ClientKey, Tool: tool.Tool.Name, Arguments: input.Object(),
		State: notice.CallQueued, CreatedAt: now, UpdatedAt: now,
	}
	if tool.Tool.For == notice.ForCustomer {
		call.Customer = at.customer
	}
	if last, ok := at.lately[tool.Source.ID]; ok {
		call.Message = last.ID
	}
	if at.opener.Source == tool.Source.ID {
		call.Thread = at.opener.Name
	}
	if tool.Grant == notice.GrantAsk {
		call.State = notice.CallAsked
	}
	if used.Call, err = s.ask(ctx, tool.Source, call); err != nil {
		return notice.Used{}, err
	}
	if used.Call.State == notice.CallAsked {
		return used, nil
	}
	if used.Call.State == notice.CallQueued && s.away(tool.Source) {
		gone := used.Call
		gone.State, gone.Result, gone.UpdatedAt = notice.CallFailed, notice.Away(tool.Source.Name), s.now()
		if moved, err := s.repo.Move(ctx, gone, notice.CallQueued); err != nil || moved {
			used.Call = gone
			return used, err
		}
	}
	used.Call, err = s.outcome(ctx, used.Call)
	return used, err
}

func (s *Service) away(source notice.Source) bool {
	return source.SeenAt == nil || s.now().Sub(*source.SeenAt) > there
}

// ask stores a call once.
func (s *Service) ask(ctx context.Context, source notice.Source, call notice.Call) (notice.Call, error) {
	stored := call
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if stored, err = s.repo.Ask(ctx, call); err != nil || stored.ID != call.ID || call.State != notice.CallAsked {
			return err
		}
		return s.events.Publish(ctx, notice.NewCallRequested(source, stored))
	})
	return stored, err
}

// outcome waits for what an app does with a call, and says so when nobody can
// tell.
func (s *Service) outcome(ctx context.Context, call notice.Call) (notice.Call, error) {
	look := time.NewTicker(s.callEvery)
	defer look.Stop()
	timeUp := time.NewTimer(s.answerIn)
	defer timeUp.Stop()
	for late := false; ; {
		now, err := s.repo.FindCall(ctx, call.Tenant, call.ID)
		if err != nil || now.State.Over() {
			return now, err
		}
		if late {
			was := now.State
			now.State, now.Result, now.UpdatedAt = notice.CallUnknown, "", s.now()
			if was == notice.CallQueued { // it never took it, and now it cannot
				now.State = notice.CallFailed
				now.Result = "it did not take the request, so nothing was done"
			}
			moved, err := s.repo.Move(ctx, now, was)
			if err != nil || moved {
				return now, err
			}
			continue // it answered meanwhile
		}
		select {
		case <-look.C:
		case <-timeUp.C:
			late = true
		case <-ctx.Done():
			return now, ctx.Err()
		}
	}
}

// requested gives an app the calls it has not seen.
func (s *Service) requested(ctx context.Context, app notice.Source) ([]notice.Requested, error) {
	at := s.now()
	calls, err := s.repo.TakeCalls(ctx, app.Tenant, app.ID, at, at.Add(-s.answerIn), notice.AtOnce)
	if err != nil || len(calls) == 0 {
		return nil, err
	}
	names, err := s.rooms.Names(ctx, app.Tenant, agentsOf(calls))
	if err != nil {
		return nil, err
	}
	about := make([]identity.MessageID, 0, len(calls))
	for _, c := range calls {
		if !c.Message.IsZero() {
			about = append(about, c.Message)
		}
	}
	said, err := s.said.GetMany(ctx, app.Tenant, about)
	if err != nil {
		return nil, err
	}
	brought := map[identity.MessageID]bool{}
	for _, m := range said {
		brought[m.ID] = m.Via == app.ID && m.Outsider != "" && !m.Ours && m.DeletedAt == nil
	}
	out := make([]notice.Requested, len(calls))
	for i, c := range calls {
		out[i] = notice.Requested{Call: c, Agent: names[agentOf(c)]}
		if brought[c.Message] {
			out[i].Attends = c.Message
		}
	}
	return out, nil
}

func agentOf(c notice.Call) room.Participant {
	return room.Participant{User: c.Owner, Workspace: c.Workspace}
}

func agentsOf(calls []notice.Call) []room.Participant {
	out := make([]room.Participant, len(calls))
	for i, c := range calls {
		out[i] = agentOf(c)
	}
	return out
}

// Answer takes what became of a call.
func (s *Service) Answer(ctx context.Context, app notice.Source, id identity.ConnectorCallID, input notice.Outcome) error {
	if err := input.Validate(); err != nil {
		return err
	}
	call, err := s.repo.FindCall(ctx, app.Tenant, id)
	if err != nil {
		return err
	}
	if call.Source != app.ID {
		return notice.ErrNoCall()
	}
	state := notice.CallFailed
	if input.Done {
		state = notice.CallDone
	}
	text := input.Clean()
	if call.State == state && call.Result == text {
		return nil
	}
	call.State, call.Result, call.UpdatedAt = state, text, s.now()
	moved, err := s.repo.Move(ctx, call, notice.CallTaken)
	if err == nil && !moved {
		return errx.Conflict("nobody waits for this answer any more")
	}
	return err
}

// Asked returns the calls that wait for user.
func (s *Service) Asked(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]notice.CallView, error) {
	if err := s.expire(ctx, tenant); err != nil {
		return nil, err
	}
	calls, err := s.repo.CallsAsked(ctx, tenant, user, askedAtOnce)
	if err != nil {
		return nil, err
	}
	// What the agent no longer has cannot be approved.
	given := map[room.Participant][]notice.Offered{}
	waiting := []notice.Call{}
	for _, c := range slices.Backward(calls) {
		agent := agentOf(c)
		if _, known := given[agent]; !known {
			if given[agent], err = s.granted(ctx, tenant, agent); err != nil {
				return nil, err
			}
		}
		if hasTool(given[agent], c) {
			waiting = append(waiting, c)
		}
	}
	out, err := s.callViews(ctx, tenant, waiting)
	if err != nil {
		return nil, err
	}
	return out, s.attended(ctx, tenant, out)
}

// expire ends what waited too long. Nothing looks at it by itself: it is done
// before anyone does.
func (s *Service) expire(ctx context.Context, tenant identity.TenantID) error {
	at := s.now()
	return s.repo.ExpireCalls(ctx, tenant, at.Add(-notice.DecideIn), at)
}

// Decided returns the calls of agent that were not approved and it has to hear of.
func (s *Service) Decided(ctx context.Context, tenant identity.TenantID, agent room.Participant) ([]notice.CallView, error) {
	if err := s.expire(ctx, tenant); err != nil {
		return nil, err
	}
	calls, err := s.repo.CallsToTell(ctx, tenant, agent, askedAtOnce)
	if err != nil || len(calls) == 0 {
		return nil, err
	}
	out, err := s.callViews(ctx, tenant, calls)
	if err != nil {
		return nil, err
	}
	return out, s.attended(ctx, tenant, out)
}

// attended says of each call which message it was about, and where that is.
func (s *Service) attended(ctx context.Context, tenant identity.TenantID, out []notice.CallView) error {
	ids := []identity.MessageID{}
	for _, c := range out {
		if !c.Message.IsZero() {
			ids = append(ids, c.Message)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	said, err := s.said.GetMany(ctx, tenant, ids)
	if err != nil {
		return err
	}
	places := []identity.RoomID{}
	for _, m := range said {
		places = append(places, m.Room)
	}
	rooms, err := s.rooms.GetMany(ctx, tenant, places)
	if err != nil {
		return err
	}
	for i, c := range out {
		m := slices.IndexFunc(said, func(m message.Message) bool { return m.ID == c.Message && m.DeletedAt == nil })
		if m < 0 {
			continue
		}
		if r := slices.IndexFunc(rooms, func(r room.Room) bool { return r.ID == said[m].Room }); r >= 0 {
			out[i].Attended, out[i].Where = said[m], rooms[r]
		}
	}
	return nil
}

// Heard notes what agent was told of its calls.
func (s *Service) Heard(ctx context.Context, tenant identity.TenantID, agent room.Participant, ids []identity.ConnectorCallID, read bool) error {
	if len(ids) == 0 {
		return nil
	}
	left := notice.TellRead
	if read {
		left = notice.TellNothing
	}
	return s.repo.TellCalls(ctx, tenant, agent, ids, left)
}

func hasTool(given []notice.Offered, c notice.Call) bool {
	return slices.ContainsFunc(given, func(o notice.Offered) bool { return o.Source.ID == c.Source && o.Tool.Name == c.Tool })
}

func (s *Service) callViews(ctx context.Context, tenant identity.TenantID, calls []notice.Call) ([]notice.CallView, error) {
	out := make([]notice.CallView, 0, len(calls))
	if len(calls) == 0 {
		return out, nil
	}
	names, err := s.rooms.Names(ctx, tenant, agentsOf(calls))
	if err != nil {
		return nil, err
	}
	for _, c := range calls {
		linked, err := s.repo.Find(ctx, tenant, c.Source)
		if isType(err, errx.TypeNotFound) {
			continue // taken out meanwhile, and its calls with it
		}
		if err != nil {
			return nil, err
		}
		view := notice.CallView{Call: c, Source: linked.Name, Agent: names[agentOf(c)]}
		if c.State == notice.CallAsked {
			if view.Always, err = s.mayAlways(ctx, linked, c); err != nil {
				return nil, err
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// mayAlways reports whether the owner of an agent may stop being asked about what
// a call does: it is harmless, and they choose there what their agents may do.
func (s *Service) mayAlways(ctx context.Context, source notice.Source, call notice.Call) (bool, error) {
	if !slices.ContainsFunc(source.Tools, func(t notice.Tool) bool { return t.Name == call.Tool && t.Harmless() }) {
		return false, nil
	}
	err := s.manages(ctx, call.Tenant, call.Owner, source.Room)
	if isType(err, errx.TypeNotFound) || isType(err, errx.TypeAuthorization) {
		return false, nil
	}
	return err == nil, err
}

// always gives the agent of a call its tool without asking.
func (s *Service) always(ctx context.Context, call notice.Call, in identity.RoomID) error {
	source, err := s.repo.Lock(ctx, call.Tenant, in, call.Source)
	if err != nil {
		return err
	}
	if may, err := s.mayAlways(ctx, source, call); err != nil || !may {
		return either(err, errx.Forbidden("this one has to be asked each time"))
	}
	links, err := s.repo.Links(ctx, call.Tenant, source.ID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(links, func(l notice.Link) bool { return l.Workspace == call.Workspace && l.Owner == call.Owner })
	if at < 0 {
		return errx.Conflict("the agent no longer has this tool")
	}
	link := links[at]
	link.Grants = maps.Clone(link.Grants)
	link.Grants[call.Tool] = notice.GrantFree
	if err := s.repo.Link(ctx, link); err != nil {
		return err
	}
	return s.events.Publish(ctx, notice.NewAgentLinked(source, link, s.now()))
}

// Decide is what the owner of an agent says about a call.
func (s *Service) Decide(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ConnectorCallID, input notice.Decision) (notice.CallView, error) {
	if err := input.Validate(); err != nil {
		return notice.CallView{}, err
	}
	if err := s.expire(ctx, tenant); err != nil {
		return notice.CallView{}, err
	}
	call, err := s.repo.FindCall(ctx, tenant, id)
	if err != nil {
		return notice.CallView{}, err
	}
	if call.Owner != user {
		return notice.CallView{}, notice.ErrNoCall()
	}
	if call.State == notice.CallExpired {
		return notice.CallView{}, errx.Conflict("nobody decided this in 24 hours, so it can no longer be done; your agent may ask again")
	}
	source, err := s.repo.Find(ctx, tenant, call.Source)
	if err != nil {
		return notice.CallView{}, err
	}
	if call.State == notice.CallAsked {
		if call, err = s.decide(ctx, source, call, input); err != nil {
			return notice.CallView{}, err
		}
	}
	views, err := s.callViews(ctx, tenant, []notice.Call{call})
	if err != nil || len(views) == 0 {
		return notice.CallView{}, err
	}
	return views[0], nil
}

func (s *Service) decide(ctx context.Context, source notice.Source, call notice.Call, input notice.Decision) (notice.Call, error) {
	next := notice.CallRefused
	if input.Approve {
		next = notice.CallQueued
		// What it was given may have been taken away while it waited.
		given, err := s.granted(ctx, call.Tenant, agentOf(call))
		if err != nil {
			return call, err
		}
		if !hasTool(given, call) {
			return call, errx.Conflict("the agent no longer has this tool")
		}
		if s.away(source) {
			return call, notice.ErrAway(source.Name)
		}
	}
	call.State, call.UpdatedAt = next, s.now()
	if !input.Approve {
		call.Result, call.Tell = message.Clean(input.Reason), notice.TellRead
		if call.Result != "" {
			call.Tell = notice.TellWake
		}
	}
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		if input.Always {
			if err := s.always(ctx, call, source.Room); err != nil {
				return err
			}
		}
		moved, err := s.repo.Move(ctx, call, notice.CallAsked)
		if err != nil {
			return err
		}
		if !moved {
			return errx.Conflict("this was decided already")
		}
		return s.events.Publish(ctx, notice.NewCallDecided(source, call, input.Approve))
	})
	if err != nil || !input.Approve {
		return call, err
	}
	if call, err = s.outcome(ctx, call); err != nil {
		return call, err
	}
	return call, s.report(ctx, source, call)
}

// report says in the room what became of an approved call. The agent, which went
// on without it, hears what its source brings.
func (s *Service) report(ctx context.Context, source notice.Source, call notice.Call) error {
	thread := identity.MessageID{}
	found, err := s.said.GetMany(ctx, call.Tenant, []identity.MessageID{call.Message})
	if err != nil {
		return err
	}
	if len(found) > 0 && found[0].Room == source.Room && found[0].DeletedAt == nil {
		thread = threadOf(found[0])
	}
	_, err = s.messages.Post(ctx, call.Tenant, charge(source), source.Room, message.Post{
		Body: call.Report(), Thread: thread, Source: source.Name, Via: source.ID, ClientKey: "call-" + call.ID.String(),
	})
	if isType(err, errx.TypeNotFound) || isType(err, errx.TypeAuthorization) {
		return nil // nobody answers for the source there; whoever decided has the result
	}
	return err
}
