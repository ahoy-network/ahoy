package bootstrap

import (
	"context"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/audit"
	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

// reactors are who reacts to what happens in other domains.
type reactors struct {
	people     person.Commands
	trail      audit.Commands
	rooms      room.Commands
	seen       room.Queries
	inboxes    inbox.Commands
	sessions   agentsession.Commands
	keys       workspacekey.Commands
	apps       connectedapp.Commands
	connected  connectedapp.Queries
	machines   machine.Queries
	contexts   contextdoc.Commands
	notices    live.Commands
	workspaces workspace.Queries
	agents     workspace.Commands
	pictures   picture.Commands
	drafts     draft.Commands
	files      file.Commands
	teams      team.Commands
	places     team.Places
	joining    team.Joining
	pushes     push.Commands
	packs      botpack.Commands
	runs       botrun.Commands
	sources    notice.Commands
	panels     panel.Commands
	tools      bottool.Commands
	turns      botturn.Commands
	// erase deletes what the tables have of a deleted team.
	erase func(ctx context.Context, tenant identity.TenantID) error
}

// kept are the tables where a deleted team still has rows: its address, the
// events on their way, the record of what was done, and where people who are in
// other teams are signed in, and how Ahoy looks for them.
var kept = []string{"teams", "outbox", "outbox_deliveries", "audit_events", "auth_sessions", "machines", "push_devices", "appearances"}

// subscribe is the only place where one domain reacts to another: it turns
// the emitter's event into a command of the consumer.
func subscribe(bus *event.Bus, r reactors) {
	people, trail, rooms, inboxes, sessions, keys, contexts := r.people, r.trail, r.rooms, r.inboxes, r.sessions, r.keys, r.contexts
	notices, workspaces, pictures, drafts, files, teams := r.notices, r.workspaces, r.pictures, r.drafts, r.files, r.teams

	event.SubscribeAll(bus, "audit.record", func(ctx context.Context, e event.Event) error {
		return trail.Record(ctx, audit.Entry{
			ID: e.ID, Tenant: e.Tenant,
			ActorTenant: e.Actor.Tenant, ActorUser: e.Actor.User, ActorWorkspace: e.Actor.Workspace,
			Action: e.Type, SubjectKind: e.Subject.Kind, SubjectID: e.Subject.ID, Summary: e.Summary, OccurredAt: e.OccurredAt,
		})
	})
	// A team may have been deleted by the time someone's profile arrives.
	event.Subscribe(bus, auth.EventSignedIn, 1, "person.record_sign_in", func(ctx context.Context, e event.Event, p auth.SignedIn) error {
		if there, err := r.places.Exists(ctx, e.Tenant); err != nil || !there {
			return err
		}
		return people.RecordSignIn(ctx, person.SignIn{
			Tenant: e.Tenant, User: p.User, Organization: p.Organization, Name: p.Name, Email: p.Email, At: e.OccurredAt,
		})
	})

	event.Subscribe(bus, auth.EventSignedOut, 1, "push.signed_out", func(ctx context.Context, _ event.Event, p auth.SignedOut) error {
		return r.pushes.EndSession(ctx, p.User, p.Session)
	})
	event.Subscribe(bus, message.EventPosted, 1, "push.message_posted", func(ctx context.Context, e event.Event, p message.Posted) error {
		return r.pushes.Said(ctx, e.Tenant, p.Message)
	})
	event.Subscribe(bus, draft.EventReady, 1, "push.draft_ready", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return r.pushes.Left(ctx, e.Tenant, push.Waits{Kind: push.KindDraft, User: p.Owner, Room: p.Room, Subject: p.Draft.String(), At: e.OccurredAt})
	})
	event.Subscribe(bus, inbox.EventReceived, 1, "push.inbox_received", func(ctx context.Context, e event.Event, p inbox.Received) error {
		if p.State != inbox.StateAwaiting {
			return nil
		}
		return r.pushes.Left(ctx, e.Tenant, push.Waits{Kind: push.KindApproval, User: p.Owner, Room: p.Room, Subject: p.Item.String(), At: e.OccurredAt})
	})
	event.Subscribe(bus, contextdoc.EventProposed, 1, "push.context_proposed", func(ctx context.Context, e event.Event, p contextdoc.Proposed) error {
		return r.pushes.Proposed(ctx, e.Tenant, p.Room, p.Proposal, e.OccurredAt)
	})
	event.Subscribe(bus, auth.EventSignedIn, 1, "team.join", func(ctx context.Context, e event.Event, p auth.SignedIn) error {
		return teams.Join(ctx, e.Tenant, p.User, e.OccurredAt)
	})
	event.Subscribe(bus, team.EventEntered, 1, "person.record_entry", func(ctx context.Context, e event.Event, p team.Entered) error {
		if there, err := r.places.Exists(ctx, e.Tenant); err != nil || !there {
			return err
		}
		return people.RecordSignIn(ctx, person.SignIn{
			Tenant: e.Tenant, User: p.User, Organization: p.Organization, Name: p.Name, Email: p.Email, At: e.OccurredAt,
		})
	})
	event.Subscribe(bus, team.EventEntered, 1, "room.redeem_on_entry", func(ctx context.Context, e event.Event, p team.Entered) error {
		return rooms.RedeemAccepted(ctx, e.Tenant, p.User, p.Email)
	})

	// Leaving takes this role away: given meanwhile, it would stay.
	enroll := func(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
		return teams.While(ctx, tenant, user, func(ctx context.Context) error { return r.apps.Enroll(ctx, tenant, user) })
	}
	event.Subscribe(bus, auth.EventSignedIn, 1, "connectedapp.enroll", func(ctx context.Context, e event.Event, p auth.SignedIn) error {
		return enroll(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventEntered, 1, "connectedapp.enroll_on_entry", func(ctx context.Context, e event.Event, p team.Entered) error {
		return enroll(ctx, e.Tenant, p.User)
	})

	// Someone may have returned, or left, by the time each of these arrives: what
	// counts is how things are now.
	settle := func(ctx context.Context, tenant identity.TenantID, user identity.UserID) error {
		left, err := r.places.HasLeft(ctx, tenant, user)
		if err != nil {
			return err
		}
		if err := people.SetAway(ctx, tenant, user, left); err != nil {
			return err
		}
		return r.agents.SetOwnerAway(ctx, tenant, user, left)
	}
	event.Subscribe(bus, team.EventLeft, 1, "person.team_left", func(ctx context.Context, e event.Event, p team.Left) error {
		return settle(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventReturned, 1, "person.team_returned", func(ctx context.Context, e event.Event, p team.Returned) error {
		return settle(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventLeft, 1, "agentsession.team_left", func(ctx context.Context, e event.Event, p team.Left) error {
		if left, err := r.places.HasLeft(ctx, e.Tenant, p.User); err != nil || !left {
			return err
		}
		return sessions.EndOwner(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventLeft, 1, "connectedapp.team_left", func(ctx context.Context, e event.Event, p team.Left) error {
		if left, err := r.places.HasLeft(ctx, e.Tenant, p.User); err != nil || !left {
			return err
		}
		return r.apps.DisconnectAll(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventLeft, 1, "room.team_left", func(ctx context.Context, e event.Event, p team.Left) error {
		if left, err := r.places.HasLeft(ctx, e.Tenant, p.User); err != nil || !left {
			return err
		}
		return rooms.ForgetPerson(ctx, e.Tenant, p.User)
	})
	// A team that somebody creates starts with a room, and whoever arrives in one
	// with the rooms everybody has and those of their invitation.
	event.Subscribe(bus, team.EventCreated, 1, "room.team_created", func(ctx context.Context, e event.Event, p team.Created) error {
		if there, err := r.places.Exists(ctx, e.Tenant); err != nil || !there {
			return err
		}
		return rooms.Found(ctx, e.Tenant, p.Owner)
	})
	stays := func(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error) {
		there, err := r.places.Exists(ctx, tenant)
		if err != nil || !there {
			return false, err
		}
		left, err := r.places.HasLeft(ctx, tenant, user)
		return !left, err
	}
	event.Subscribe(bus, team.EventArrived, 1, "room.team_arrived", func(ctx context.Context, e event.Event, p team.Arrived) error {
		if in, err := stays(ctx, e.Tenant, p.User); err != nil || !in {
			return err
		}
		return rooms.Welcome(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventInvitationUsed, 1, "room.team_invitation_used", func(ctx context.Context, e event.Event, p team.InvitationUsed) error {
		if in, err := stays(ctx, e.Tenant, p.User); err != nil || !in {
			return err
		}
		return rooms.Bring(ctx, e.Tenant, p.InvitedBy, p.User, p.Rooms)
	})
	// Whoever accepted on the page of the identity provider is only seen when
	// they arrive.
	event.Subscribe(bus, team.EventArrived, 1, "team.settle_invitation", func(ctx context.Context, e event.Event, p team.Arrived) error {
		if in, err := stays(ctx, e.Tenant, p.User); err != nil || !in {
			return err
		}
		return r.joining.Settle(ctx, e.Tenant, p.User)
	})
	event.Subscribe(bus, team.EventInvitationRevoked, 1, "room.team_invitation_revoked", func(ctx context.Context, e event.Event, p team.InvitationWithdrawn) error {
		if p.TeamInvitation == "" {
			return nil
		}
		if there, err := r.places.Exists(ctx, e.Tenant); err != nil || !there {
			return err
		}
		return rooms.WithdrawFromTeam(ctx, e.Tenant, []string{p.TeamInvitation})
	})
	event.Subscribe(bus, team.EventDeleted, 1, "team.erase", func(ctx context.Context, e event.Event, _ team.Deleted) error {
		if err := files.ForgetTeam(ctx, e.Tenant); err != nil {
			return err
		}
		return r.erase(ctx, e.Tenant)
	})

	// Whoever accepted an email invitation on the identity provider's own page
	// never brings the token back: signing in is enough.
	event.Subscribe(bus, auth.EventSignedIn, 1, "room.redeem_accepted", func(ctx context.Context, e event.Event, p auth.SignedIn) error {
		return rooms.RedeemAccepted(ctx, e.Tenant, p.User, p.Email)
	})
	event.Subscribe(bus, room.EventInvitationRevoked, 1, "room.invitation_revoked", func(ctx context.Context, e event.Event, p room.InvitationRevoked) error {
		if p.TeamInvitation == "" {
			return nil
		}
		return rooms.WithdrawFromTeam(ctx, e.Tenant, []string{p.TeamInvitation})
	})
	event.Subscribe(bus, room.EventDeleted, 1, "room.deleted", func(ctx context.Context, e event.Event, p room.Deleted) error {
		return rooms.WithdrawFromTeam(ctx, e.Tenant, p.TeamInvitations)
	})

	// A guest is in the team for its channels: without any, they are out. They may
	// be in another one by the time this arrives.
	release := func(ctx context.Context, e event.Event, user identity.UserID) error {
		if out, err := r.seen.Roomless(ctx, e.Tenant, user); err != nil || !out {
			return err
		}
		return teams.Release(ctx, e.Tenant, e.Actor.User, user, e.OccurredAt)
	}
	event.Subscribe(bus, room.EventMemberRemoved, 1, "team.release_guest", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		if p.Kind != room.KindPerson {
			return nil
		}
		return release(ctx, e, p.User)
	})
	event.Subscribe(bus, room.EventDeleted, 1, "team.release_guests", func(ctx context.Context, e event.Event, p room.Deleted) error {
		for _, user := range p.People {
			if err := release(ctx, e, user); err != nil {
				return err
			}
		}
		return nil
	})

	event.Subscribe(bus, message.EventPosted, 1, "inbox.message_posted", func(ctx context.Context, e event.Event, p message.Posted) error {
		return inboxes.Receive(ctx, e.Tenant, p.Message)
	})
	event.Subscribe(bus, message.EventEdited, 1, "inbox.message_edited", func(ctx context.Context, e event.Event, p message.Edited) error {
		return inboxes.ReceiveEdit(ctx, e.Tenant, p.Message)
	})
	event.Subscribe(bus, message.EventDeleted, 1, "inbox.message_deleted", func(ctx context.Context, e event.Event, p message.Deleted) error {
		return inboxes.Withdraw(ctx, e.Tenant, p.Room, p.Message)
	})
	event.Subscribe(bus, message.EventDeleted, 1, "draft.message_deleted", func(ctx context.Context, e event.Event, p message.Deleted) error {
		return drafts.Withdraw(ctx, e.Tenant, p.Message)
	})
	event.Subscribe(bus, room.EventDeleted, 1, "draft.room_deleted", func(ctx context.Context, e event.Event, p room.Deleted) error {
		return drafts.ForgetRoom(ctx, e.Tenant, p.Room)
	})

	event.Subscribe(bus, message.EventDeleted, 1, "notice.message_deleted", func(ctx context.Context, e event.Event, p message.Deleted) error {
		return r.sources.ForgetThread(ctx, e.Tenant, p.Message)
	})
	event.Subscribe(bus, message.EventPosted, 1, "notice.message_posted", func(ctx context.Context, e event.Event, p message.Posted) error {
		return r.sources.Queue(ctx, e.Tenant, p.Message)
	})
	event.Subscribe(bus, room.EventMemberRemoved, 1, "notice.member_removed", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		if p.Workspace.IsZero() {
			return nil
		}
		return r.sources.AgentLeft(ctx, e.Tenant, p.Room, p.Workspace)
	})
	event.Subscribe(bus, room.EventMemberRemoved, 1, "bottool.member_removed", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		if p.Workspace.IsZero() {
			return nil
		}
		return r.tools.ForgetRoom(ctx, e.Tenant, p.Room, p.Workspace)
	})
	event.Subscribe(bus, room.EventMemberRemoved, 1, "botturn.member_removed", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		if p.Workspace.IsZero() {
			return nil
		}
		return r.turns.ForgetRoom(ctx, e.Tenant, p.Room, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "notice.agent_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return r.sources.AgentHandedOver(ctx, e.Tenant, p.From, p.Workspace)
	})
	event.Subscribe(bus, notice.EventCallRequested, 1, "push.connector_call", func(ctx context.Context, e event.Event, p notice.CallRequested) error {
		return r.pushes.Left(ctx, e.Tenant, push.Waits{Kind: push.KindCall, User: p.Owner, Room: p.Room, Subject: p.Call.String(), At: e.OccurredAt})
	})

	event.Subscribe(bus, bottool.EventCallAsked, 1, "push.bottool_call", func(ctx context.Context, e event.Event, p bottool.CallMoved) error {
		return r.pushes.Left(ctx, e.Tenant, push.Waits{Kind: push.KindTool, User: p.Owner, Room: p.Room, Subject: p.Call.String(), At: e.OccurredAt})
	})

	event.Subscribe(bus, botturn.EventAsked, 1, "push.botturn_asked", func(ctx context.Context, e event.Event, p botturn.AskMoved) error {
		return r.pushes.Left(ctx, e.Tenant, push.Waits{Kind: push.KindHands, User: p.Owner, Room: p.Room, Subject: p.Ask.String(), At: e.OccurredAt})
	})

	event.Subscribe(bus, message.EventPosted, 1, "file.message_posted", func(ctx context.Context, e event.Event, p message.Posted) error {
		return files.KeepSent(ctx, e.Tenant, p.Message, p.Files)
	})
	event.Subscribe(bus, message.EventDeleted, 1, "file.message_deleted", func(ctx context.Context, e event.Event, p message.Deleted) error {
		return files.DropSent(ctx, e.Tenant, p.Message, p.Files)
	})
	event.Subscribe(bus, draft.EventReady, 1, "file.draft_ready", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return files.KeepWaiting(ctx, e.Tenant, p.Draft, p.Files)
	})
	event.Subscribe(bus, draft.EventDropped, 1, "file.draft_dropped", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return files.DropWaiting(ctx, e.Tenant, p.Draft, p.Files)
	})
	event.Subscribe(bus, room.EventDeleted, 1, "file.room_deleted", func(ctx context.Context, e event.Event, p room.Deleted) error {
		return files.ForgetRoom(ctx, e.Tenant, p.Room)
	})
	event.Subscribe(bus, room.EventMemberRemoved, 1, "inbox.room_member_removed", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		if p.Workspace.IsZero() {
			return nil // a person has no inbox; their agents leave with their own event
		}
		return inboxes.Leave(ctx, e.Tenant, p.Room, p.Workspace)
	})

	event.Subscribe(bus, machine.EventRevoked, 1, "agentsession.machine_revoked", func(ctx context.Context, e event.Event, p machine.Revoked) error {
		return sessions.EndCredential(ctx, agentsession.Credential{Machine: p.Machine})
	})
	event.Subscribe(bus, machine.EventLimitChanged, 1, "agentsession.machine_limited", func(ctx context.Context, _ event.Event, p machine.LimitChanged) error {
		// The limit may be another by now.
		m, err := r.machines.Get(ctx, p.User, p.Machine)
		if err != nil || m.Only.IsZero() {
			return err
		}
		return sessions.EndElsewhere(ctx, agentsession.Credential{Machine: p.Machine}, m.Only)
	})
	event.Subscribe(bus, connectedapp.EventDisconnected, 1, "agentsession.app_disconnected", func(ctx context.Context, e event.Event, p connectedapp.Disconnected) error {
		// They may have signed in again from the app by now.
		there, err := r.connected.List(ctx, e.Tenant, p.User)
		if err != nil || slices.ContainsFunc(there, func(a connectedapp.App) bool { return a.ID == p.App }) {
			return err
		}
		return sessions.EndCredential(ctx, agentsession.Credential{App: p.App})
	})
	event.Subscribe(bus, workspacekey.EventRevoked, 1, "agentsession.key_revoked", func(ctx context.Context, e event.Event, p workspacekey.Revoked) error {
		return sessions.EndCredential(ctx, agentsession.Credential{Key: p.Key})
	})

	// A deleted workspace keeps its row, so that what its agent said keeps a
	// name; everything else it had goes.
	event.Subscribe(bus, workspace.EventDeleted, 1, "workspacekey.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return keys.RevokeWorkspace(ctx, e.Tenant, p.Owner, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "agentsession.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return sessions.EndWorkspace(ctx, e.Tenant, p.Owner, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "room.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return rooms.ForgetAgent(ctx, e.Tenant, p.Owner, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "contextdoc.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return contexts.ForgetWorkspace(ctx, e.Tenant, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "draft.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return drafts.ForgetAgent(ctx, e.Tenant, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "picture.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return pictures.ForgetAgent(ctx, e.Tenant, p.Workspace)
	})
	// A bot that went to someone else stops serving the person who had it. What
	// the new owner did meanwhile is theirs, so each command only touches what
	// `from` had, or reads who owns the bot now.
	event.Subscribe(bus, workspace.EventHandedOver, 1, "workspacekey.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return keys.RevokeWorkspace(ctx, e.Tenant, p.From, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "agentsession.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return sessions.EndHandedOver(ctx, e.Tenant, p.From, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "draft.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return drafts.ForgetHandedOver(ctx, e.Tenant, p.From, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "room.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return rooms.FollowOwner(ctx, e.Tenant, p.Workspace)
	})
	// An agent that stays in a channel for its new owner is removed and added
	// again, so Leave finds it back and keeps what it was sent: Follow gives
	// that to the new owner.
	event.Subscribe(bus, room.EventMemberRemoved, 1, "inbox.room_agent_moved", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		if p.Workspace.IsZero() {
			return nil
		}
		return inboxes.Follow(ctx, e.Tenant, p.Room, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "botpack.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return r.packs.ForgetBot(ctx, e.Tenant, identity.ProgramOf(p.Workspace))
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "bottool.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return r.tools.ForgetBot(ctx, e.Tenant, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "bottool.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return r.tools.ForgetKeys(ctx, e.Tenant, p.From, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "botturn.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return r.turns.ForgetBot(ctx, e.Tenant, p.Workspace)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "botturn.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return r.turns.ForgetOwner(ctx, e.Tenant, p.From, p.Workspace)
	})
	// A connector has no turn, so this finds nothing of one.
	event.Subscribe(bus, botrun.EventAsked, 1, "botturn.bot_restarted", func(ctx context.Context, e event.Event, p botrun.Asked) error {
		return r.turns.End(ctx, e.Tenant, identity.WorkspaceOf(p.Workspace))
	})
	// The connectors of a deleted room go with it, and no event names them.
	forgetGone := func(ctx context.Context, tenant identity.TenantID) error {
		if err := r.packs.ForgetGone(ctx, tenant); err != nil {
			return err
		}
		return r.runs.ForgetGone(ctx, tenant)
	}
	event.Subscribe(bus, notice.EventSourceRemoved, 1, "botpack.source_removed", func(ctx context.Context, e event.Event, _ notice.SourceRemoved) error {
		return forgetGone(ctx, e.Tenant)
	})
	event.Subscribe(bus, notice.EventSourceMoved, 1, "panel.source_moved", func(ctx context.Context, e event.Event, p notice.SourceMoved) error {
		return r.panels.Forget(ctx, e.Tenant, p.Source, e.OccurredAt)
	})
	event.Subscribe(bus, room.EventDeleted, 1, "botpack.room_deleted", func(ctx context.Context, e event.Event, _ room.Deleted) error {
		return forgetGone(ctx, e.Tenant)
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "botpack.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return r.packs.ForgetSecrets(ctx, e.Tenant, p.From, identity.ProgramOf(p.Workspace))
	})
	event.Subscribe(bus, workspace.EventHandedOver, 1, "botrun.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return r.runs.Renew(ctx, e.Tenant, identity.ProgramOf(p.Workspace), e.OccurredAt)
	})
	// What was made for the workspace while it was being deleted is undone as
	// soon as it is told.
	gone := func(ctx context.Context, tenant identity.TenantID, id identity.WorkspaceID) (bool, error) {
		found, err := workspaces.GetMany(ctx, tenant, []identity.WorkspaceID{id})
		return len(found) == 1 && found[0].Deleted(), err
	}
	event.Subscribe(bus, workspacekey.EventCreated, 1, "workspacekey.created_for_deleted", func(ctx context.Context, e event.Event, p workspacekey.Created) error {
		if deleted, err := gone(ctx, e.Tenant, p.Workspace); err != nil || !deleted {
			return err
		}
		return keys.RevokeWorkspace(ctx, e.Tenant, p.Owner, p.Workspace)
	})
	event.Subscribe(bus, agentsession.EventAttached, 1, "agentsession.attached_to_deleted", func(ctx context.Context, e event.Event, p agentsession.Attached) error {
		if deleted, err := gone(ctx, e.Tenant, p.Workspace); err != nil || !deleted {
			return err
		}
		return sessions.EndWorkspace(ctx, e.Tenant, p.Owner, p.Workspace)
	})
	event.Subscribe(bus, botpack.EventInstalled, 1, "botpack.installed_in_deleted", func(ctx context.Context, e event.Event, _ botpack.Installed) error {
		return r.packs.ForgetGone(ctx, e.Tenant)
	})
	event.Subscribe(bus, bottool.EventConnected, 1, "bottool.connected_to_deleted", func(ctx context.Context, e event.Event, p bottool.Moved) error {
		if deleted, err := gone(ctx, e.Tenant, p.Workspace); err != nil || !deleted {
			return err
		}
		return r.tools.ForgetBot(ctx, e.Tenant, p.Workspace)
	})
	event.Subscribe(bus, draft.EventAsked, 1, "draft.asked_of_deleted", func(ctx context.Context, e event.Event, p draft.Moved) error {
		if deleted, err := gone(ctx, e.Tenant, p.Workspace); err != nil || !deleted {
			return err
		}
		return drafts.ForgetAgent(ctx, e.Tenant, p.Workspace)
	})
	event.Subscribe(bus, room.EventMemberAdded, 1, "room.deleted_agent_added", func(ctx context.Context, e event.Event, p room.MemberAdded) error {
		if p.Kind != room.KindAgent {
			return nil
		}
		if deleted, err := gone(ctx, e.Tenant, p.Workspace); err != nil || !deleted {
			return err
		}
		return rooms.ForgetAgent(ctx, e.Tenant, p.User, p.Workspace)
	})

	event.Subscribe(bus, picture.EventChanged, 1, "picture.changed_for_deleted", func(ctx context.Context, e event.Event, p picture.Changed) error {
		if p.Kind != picture.KindAgent || p.Removed {
			return nil
		}
		if deleted, err := gone(ctx, e.Tenant, p.Workspace); err != nil || !deleted {
			return err
		}
		return pictures.ForgetAgent(ctx, e.Tenant, p.Workspace)
	})
	looks := func(ctx context.Context, e event.Event) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicPeople})
	}
	event.Subscribe(bus, person.EventProfileChanged, 1, "live.person_profile_changed", func(ctx context.Context, e event.Event, _ person.ProfileChanged) error {
		return looks(ctx, e)
	})
	event.Subscribe(bus, picture.EventChanged, 1, "live.picture_changed", func(ctx context.Context, e event.Event, _ picture.Changed) error {
		return looks(ctx, e)
	})
	moved := func(ctx context.Context, e event.Event, owner identity.UserID) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicAgents, Users: []identity.UserID{owner}})
	}
	event.Subscribe(bus, agentsession.EventAttached, 1, "live.agentsession_attached", func(ctx context.Context, e event.Event, p agentsession.Attached) error {
		return moved(ctx, e, p.Owner)
	})
	event.Subscribe(bus, agentsession.EventDetached, 1, "live.agentsession_detached", func(ctx context.Context, e event.Event, p agentsession.Detached) error {
		return moved(ctx, e, p.Owner)
	})
	event.Subscribe(bus, agentsession.EventReturned, 1, "live.agentsession_returned", func(ctx context.Context, e event.Event, p agentsession.Returned) error {
		return moved(ctx, e, p.Owner)
	})
	event.Subscribe(bus, workspace.EventDeleted, 1, "live.workspace_deleted", func(ctx context.Context, e event.Event, p workspace.Deleted) error {
		return moved(ctx, e, p.Owner)
	})

	event.Subscribe(bus, workspace.EventHandedOver, 1, "live.workspace_handed_over", func(ctx context.Context, e event.Event, p workspace.HandedOver) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicAgents, Users: []identity.UserID{p.From, p.To}})
	})

	// The bot hears it where it waits for its tools, and the page of its owner.
	event.Subscribe(bus, bottool.EventConnected, 1, "live.bottool_connected", func(ctx context.Context, e event.Event, p bottool.Moved) error {
		return moved(ctx, e, p.User)
	})
	event.Subscribe(bus, bottool.EventDisconnected, 1, "live.bottool_disconnected", func(ctx context.Context, e event.Event, p bottool.Moved) error {
		return moved(ctx, e, p.User)
	})
	event.Subscribe(bus, bottool.EventRemoved, 1, "live.bottool_removed", func(ctx context.Context, e event.Event, _ bottool.Changed) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicAgents})
	})
	event.Subscribe(bus, bottool.EventRegistered, 1, "live.bottool_registered", func(ctx context.Context, e event.Event, _ bottool.Changed) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicAgents})
	})

	arrived := func(ctx context.Context, e event.Event, owner identity.UserID) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicInbox, Users: []identity.UserID{owner}})
	}
	event.Subscribe(bus, bottool.EventCallAsked, 1, "live.bottool_call_asked", func(ctx context.Context, e event.Event, p bottool.CallMoved) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, bottool.EventCallDecided, 1, "live.bottool_call_decided", func(ctx context.Context, e event.Event, p bottool.CallMoved) error {
		if err := moved(ctx, e, p.Owner); err != nil {
			return err
		}
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, bottool.EventRuled, 1, "live.bottool_ruled", func(ctx context.Context, e event.Event, p bottool.Moved) error {
		if err := moved(ctx, e, p.User); err != nil {
			return err
		}
		return arrived(ctx, e, p.User)
	})
	// The bot waits for these too, next to its tools.
	event.Subscribe(bus, botturn.EventMoved, 1, "live.botturn_moved", func(ctx context.Context, e event.Event, p botturn.Moved) error {
		return moved(ctx, e, p.Owner)
	})
	event.Subscribe(bus, botpack.EventConfigured, 1, "live.botpack_configured", func(ctx context.Context, e event.Event, p botpack.Configured) error {
		return moved(ctx, e, p.Owner)
	})
	event.Subscribe(bus, botturn.EventAsked, 1, "live.botturn_asked", func(ctx context.Context, e event.Event, p botturn.AskMoved) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, botturn.EventAnswered, 1, "live.botturn_answered", func(ctx context.Context, e event.Event, p botturn.AskMoved) error {
		if err := moved(ctx, e, p.Owner); err != nil {
			return err
		}
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, notice.EventCallRequested, 1, "live.connector_call", func(ctx context.Context, e event.Event, p notice.CallRequested) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, notice.EventCallDecided, 1, "live.connector_call_decided", func(ctx context.Context, e event.Event, p notice.CallDecided) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, draft.EventAsked, 1, "live.draft_asked", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, draft.EventReady, 1, "live.draft_ready", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, draft.EventSent, 1, "live.draft_sent", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, draft.EventDropped, 1, "live.draft_dropped", func(ctx context.Context, e event.Event, p draft.Moved) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, inbox.EventReceived, 1, "live.inbox_received", func(ctx context.Context, e event.Event, p inbox.Received) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, inbox.EventDecided, 1, "live.inbox_decided", func(ctx context.Context, e event.Event, p inbox.Decided) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, inbox.EventReopened, 1, "live.inbox_reopened", func(ctx context.Context, e event.Event, p inbox.Reopened) error {
		return arrived(ctx, e, p.Owner)
	})
	event.Subscribe(bus, inbox.EventWithdrawn, 1, "live.inbox_withdrawn", func(ctx context.Context, e event.Event, p inbox.Withdrawn) error {
		return arrived(ctx, e, p.Owner)
	})

	event.Subscribe(bus, contextdoc.EventChanged, 1, "live.context_changed", func(ctx context.Context, e event.Event, p contextdoc.Changed) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicContext, Room: p.Room})
	})
	event.Subscribe(bus, contextdoc.EventProposed, 1, "live.context_proposed", func(ctx context.Context, e event.Event, p contextdoc.Proposed) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicContext, Room: p.Room})
	})
	event.Subscribe(bus, contextdoc.EventProposalDecided, 1, "live.context_proposal_decided", func(ctx context.Context, e event.Event, p contextdoc.ProposalDecided) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicContext, Room: p.Room})
	})

	said := func(ctx context.Context, e event.Event, in identity.RoomID, rev int64) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicMessages, Room: in, Rev: rev})
	}
	event.Subscribe(bus, message.EventPosted, 1, "live.message_posted", func(ctx context.Context, e event.Event, p message.Posted) error {
		return said(ctx, e, p.Room, p.Rev)
	})
	event.Subscribe(bus, message.EventEdited, 1, "live.message_edited", func(ctx context.Context, e event.Event, p message.Edited) error {
		return said(ctx, e, p.Room, p.Rev)
	})
	event.Subscribe(bus, message.EventDeleted, 1, "live.message_deleted", func(ctx context.Context, e event.Event, p message.Deleted) error {
		return said(ctx, e, p.Room, p.Rev)
	})
	event.Subscribe(bus, message.EventDelivered, 1, "live.message_delivered", func(ctx context.Context, e event.Event, p message.DeliveredOutside) error {
		return said(ctx, e, p.Room, p.Rev)
	})

	// Who enters or leaves hears it too, even when no longer in the room.
	changed := func(ctx context.Context, e event.Event, in identity.RoomID, users ...identity.UserID) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicRooms, Room: in, Users: users})
	}
	event.Subscribe(bus, room.EventCreated, 1, "live.room_created", func(ctx context.Context, e event.Event, p room.Created) error {
		return changed(ctx, e, p.Room)
	})
	event.Subscribe(bus, room.EventUpdated, 1, "live.room_updated", func(ctx context.Context, e event.Event, p room.Updated) error {
		return changed(ctx, e, p.Room)
	})
	// Without a room it is for the whole team: each one asks whether they may.
	event.Subscribe(bus, room.EventCreationChanged, 1, "live.room_creation_changed", func(ctx context.Context, e event.Event, _ room.CreationChanged) error {
		return changed(ctx, e, identity.RoomID{})
	})
	event.Subscribe(bus, room.EventTransferred, 1, "live.room_transferred", func(ctx context.Context, e event.Event, p room.Transferred) error {
		return changed(ctx, e, p.Room)
	})
	event.Subscribe(bus, room.EventMemberAdded, 1, "live.room_member_added", func(ctx context.Context, e event.Event, p room.MemberAdded) error {
		return changed(ctx, e, p.Room, p.User)
	})
	event.Subscribe(bus, room.EventMemberRemoved, 1, "live.room_member_removed", func(ctx context.Context, e event.Event, p room.MemberRemoved) error {
		return changed(ctx, e, p.Room, p.User)
	})
	event.Subscribe(bus, room.EventMemberRoleChanged, 1, "live.room_member_role_changed", func(ctx context.Context, e event.Event, p room.MemberRoleChanged) error {
		return changed(ctx, e, p.Room, p.User)
	})
	event.Subscribe(bus, room.EventAgentHearsChanged, 1, "live.room_agent_hears_changed", func(ctx context.Context, e event.Event, p room.AgentHearsChanged) error {
		return changed(ctx, e, p.Room, p.User)
	})
	event.Subscribe(bus, room.EventAgentTrustChanged, 1, "live.room_agent_trust_changed", func(ctx context.Context, e event.Event, p room.AgentTrustChanged) error {
		return changed(ctx, e, p.Room, p.User)
	})
	event.Subscribe(bus, panel.EventChanged, 1, "live.panel_changed", func(ctx context.Context, e event.Event, p panel.Changed) error {
		return changed(ctx, e, p.Room)
	})
	// Its members are gone with it, so the whole team hears that some room
	// changed. The guests in it are told apart.
	event.Subscribe(bus, room.EventDeleted, 1, "live.room_deleted", func(ctx context.Context, e event.Event, p room.Deleted) error {
		if err := changed(ctx, e, identity.RoomID{}); err != nil || len(p.People) == 0 {
			return err
		}
		return changed(ctx, e, identity.RoomID{}, p.People...)
	})

	whole := func(ctx context.Context, e event.Event) error {
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicTeam})
	}
	event.Subscribe(bus, team.EventEntered, 1, "live.team_entered", func(ctx context.Context, e event.Event, _ team.Entered) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventRenamed, 1, "live.team_renamed", func(ctx context.Context, e event.Event, _ team.Renamed) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventRoleChanged, 1, "live.team_role_changed", func(ctx context.Context, e event.Event, p team.RoleChanged) error {
		if err := whole(ctx, e); err != nil {
			return err
		}
		return notices.Announce(ctx, live.Notice{Tenant: e.Tenant, Topic: live.TopicTeam, Users: []identity.UserID{p.User}})
	})
	event.Subscribe(bus, team.EventLeft, 1, "live.team_left", func(ctx context.Context, e event.Event, _ team.Left) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventReturned, 1, "live.team_returned", func(ctx context.Context, e event.Event, _ team.Returned) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventDeleted, 1, "live.team_deleted", func(ctx context.Context, e event.Event, _ team.Deleted) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventArrived, 1, "live.team_arrived", func(ctx context.Context, e event.Event, _ team.Arrived) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventDoorChanged, 1, "live.team_door_changed", func(ctx context.Context, e event.Event, _ team.DoorChanged) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventInvitationMade, 1, "live.team_invitation_made", func(ctx context.Context, e event.Event, _ team.InvitationMade) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventInvitationDecided, 1, "live.team_invitation_decided", func(ctx context.Context, e event.Event, _ team.InvitationDecided) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventInvitationRevoked, 1, "live.team_invitation_revoked", func(ctx context.Context, e event.Event, _ team.InvitationWithdrawn) error {
		return whole(ctx, e)
	})
	event.Subscribe(bus, team.EventInvitationUsed, 1, "live.team_invitation_used", func(ctx context.Context, e event.Event, _ team.InvitationUsed) error {
		return whole(ctx, e)
	})
}
