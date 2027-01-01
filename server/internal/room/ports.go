package room

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

// Commands change rooms on behalf of user. A room user cannot see is NotFound;
// one they see but may not change is Forbidden.
type Commands interface {
	// Create makes user the owner. Who may is the rule of the team (Creation).
	Create(ctx context.Context, tenant identity.TenantID, user identity.UserID, input Settings) (View, error)
	Update(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input Update) (View, error)
	Delete(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) error
	// Transfer makes another person of the room its owner; user stays as admin.
	Transfer(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, to identity.MemberID) (View, error)

	// Join enters an open room. It is a no-op for a member.
	Join(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (View, error)
	// Leave takes user's agents along. The owner must transfer the room first.
	Leave(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) error

	// OpenDM returns the direct message with someone, creating it the first
	// time. An agent must be user's own or share a room with them; its owner is
	// in the conversation too.
	OpenDM(ctx context.Context, tenant identity.TenantID, user identity.UserID, input OpenDM) (View, error)

	AddPerson(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input AddPerson) (Profile, error)
	// AddAgent brings one of user's own agents.
	AddAgent(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input AddAgent) (Profile, error)
	ChangeRole(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID, input ChangeRole) (Profile, error)
	// ChangeHears changes what reaches one of user's own agents in a channel.
	// Nobody else may, whatever their role.
	ChangeHears(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID, input ChangeHears) (Profile, error)
	// Trust says whether one of user's own agents, which they review, writes in a
	// room or direct message by itself. Nobody else may, whatever their role.
	Trust(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, workspace identity.WorkspaceID, on bool) error
	// RemoveMember removes a person with their agents, or one agent. Anyone may
	// remove their own agents.
	RemoveMember(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, member identity.MemberID) error

	// SetCreation changes who creates rooms, for an administrator of the team.
	// The rooms there are stay.
	SetCreation(ctx context.Context, tenant identity.TenantID, admin identity.UserID, input Creation) (Creation, error)

	// InviteByLink makes a link for people of the team.
	InviteByLink(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input InviteByLink) (IssuedInvitation, error)
	// InviteByEmail invites someone to the team and to the room. It is Conflict
	// for someone who is in the team, or already invited to the room.
	InviteByEmail(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, input InviteByEmail) (IssuedInvitation, error)
	// RenewInvitation gives one by email another token and more time. The token
	// before stops working. It is Conflict for any that is not waiting.
	RenewInvitation(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, invitation identity.InvitationID) (IssuedInvitation, error)
	// RevokeInvitation does nothing to one that is used up or revoked.
	RevokeInvitation(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, invitation identity.InvitationID) error
	// Redeem lets user into the room the token is for, or returns it when they
	// are in it.
	Redeem(ctx context.Context, tenant identity.TenantID, user identity.UserID, token string) (View, error)
	// RedeemAccepted lets user into every room that invited their email, when
	// they are who accepted the invitation.
	RedeemAccepted(ctx context.Context, tenant identity.TenantID, user identity.UserID, email string) error
	// WithdrawFromTeam revokes the invitations to the team that no room needs.
	WithdrawFromTeam(ctx context.Context, tenant identity.TenantID, teamInvitations []string) error
	// ForgetAgent takes a deleted agent of owner out of every room and direct
	// message. A direct message with nobody but its owner goes with it.
	ForgetAgent(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) error
	// FollowOwner brings the rooms of an agent to the owner it has now, who may
	// have changed. In a channel it stays, with that person as its owner and
	// the same role, when they are in it, and leaves when they are not. It
	// leaves every direct message as on ForgetAgent, and the ones that go on
	// without it are free for a new conversation with the agent.
	FollowOwner(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) error
	// ForgetPerson takes someone who left the team out of every room, with their
	// agents. Direct messages stay, and so does what they own: an administrator
	// decides about it as ownerless.
	ForgetPerson(ctx context.Context, tenant identity.TenantID, user identity.UserID) error

	// SetDefault says whether everyone who arrives in the team starts in the
	// room. It is for an administrator of the team, and a private room is
	// NotFound.
	SetDefault(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.RoomID, on bool) error
	// Found gives a new team its first room, where everyone starts. It does
	// nothing for a team that has rooms.
	Found(ctx context.Context, tenant identity.TenantID, owner identity.UserID) error
	// Welcome lets someone who arrived in the team into the default rooms, unless
	// they are a guest.
	Welcome(ctx context.Context, tenant identity.TenantID, user identity.UserID) error
	// Bring lets user into the rooms that inviter chose for them: the ones
	// anyone may join, and the ones inviter manages.
	Bring(ctx context.Context, tenant identity.TenantID, inviter, user identity.UserID, rooms []identity.RoomID) error

	// TransferOwnerless and DeleteOwnerless are for an administrator of the
	// team, who may not be in the room. A room whose owner is still in the team,
	// and not as a guest, is NotFound.
	TransferOwnerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.RoomID, to identity.MemberID) error
	DeleteOwnerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID, id identity.RoomID) error
}

// AgentCommands are what an agent changes on its own.
type AgentCommands interface {
	// OpenDMAsAgent returns the direct message between agent and someone,
	// creating it the first time. It reaches whoever its owner could write to,
	// and the owner too. The owner of every agent in it is in the conversation.
	OpenDMAsAgent(ctx context.Context, tenant identity.TenantID, agent Participant, input OpenDM) (Room, error)
}

// Queries read rooms as user sees them: the ones they are in and, unless they
// are a guest, the ones visible to the team.
type Queries interface {
	Get(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID) (View, error)
	// List returns rooms by slug, and direct messages from the newest.
	List(ctx context.Context, tenant identity.TenantID, user identity.UserID, filter Filter, page query.Pagination) (query.Paginated[View], error)
	// Members returns people first, then agents, each by role.
	Members(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, page query.Pagination) (query.Paginated[Profile], error)

	// Circle returns who user finds in the team. It is the only rule for that.
	Circle(ctx context.Context, tenant identity.TenantID, user identity.UserID) (identity.Circle, error)
	// Roomless reports whether user is in no room, direct messages aside.
	Roomless(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error)
	// Access returns who's place in a room. Someone outside gets NotFound for
	// one they cannot see, and Forbidden for the rest.
	Access(ctx context.Context, tenant identity.TenantID, who Participant, id identity.RoomID) (Access, error)
	// Joined returns user's own membership of every room and direct message.
	Joined(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]Member, error)
	// Invitations returns the open ones, newest first, to who manages the room.
	Invitations(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.RoomID, page query.Pagination) (query.Paginated[InvitationView], error)
	// Ownerless returns the rooms whose owner left the team or became a guest,
	// by slug, to an administrator of the team.
	Ownerless(ctx context.Context, tenant identity.TenantID, admin identity.UserID) ([]Ownerless, error)

	// Creation returns who creates rooms, to an administrator of the team.
	Creation(ctx context.Context, tenant identity.TenantID, admin identity.UserID) (Creation, error)
	// MayCreate reports whether user creates rooms.
	MayCreate(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error)

	// JoinedAgent returns the agent's own membership of every room and direct
	// message, with the role its owner has there. Another person's agent is
	// not found.
	JoinedAgent(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.WorkspaceID) ([]Member, error)

	// Trusting returns the rooms and direct messages where user lets one of their
	// own agents write by itself. There are none of another person's agent.
	Trusting(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID) ([]View, error)

	// The rest is for other domains, which answer for who may see the result.

	// GetMany skips the ones it does not have.
	GetMany(ctx context.Context, tenant identity.TenantID, ids []identity.RoomID) ([]Room, error)
	// Everyone returns every member of a room.
	Everyone(ctx context.Context, tenant identity.TenantID, id identity.RoomID) ([]Profile, error)
	// PeopleIn returns the ones among users who are in the room.
	PeopleIn(ctx context.Context, tenant identity.TenantID, id identity.RoomID, users []identity.UserID) ([]identity.UserID, error)
	// OnlyOwner reports whether nobody but the owner of agent reads what is said
	// in the room: only they and their agents are in it, and nobody else can look.
	OnlyOwner(ctx context.Context, tenant identity.TenantID, agent Participant, id identity.RoomID) (bool, error)
	// Names returns how participants are called, in a room or not.
	Names(ctx context.Context, tenant identity.TenantID, who []Participant) (map[Participant]Named, error)
}

// Repository persists rooms and their members. Another tenant's are NotFound.
type Repository interface {
	// Create returns Conflict when the slug is taken, or the direct message
	// exists. Update does too for the slug.
	Create(ctx context.Context, r Room) error
	Update(ctx context.Context, r Room) error
	// SetDMKey changes the key of a direct message. It is a Conflict when
	// another one has it.
	SetDMKey(ctx context.Context, tenant identity.TenantID, id identity.RoomID, key string) error
	// Delete removes the room and its members.
	Delete(ctx context.Context, tenant identity.TenantID, id identity.RoomID) error
	// Lock returns the room and holds it until the transaction ends. Every
	// change takes it first, so what was checked still holds when writing.
	Lock(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (Room, error)
	// Defaults returns the rooms where everyone starts.
	Defaults(ctx context.Context, tenant identity.TenantID) ([]Room, error)
	// Empty reports whether the team has no room.
	Empty(ctx context.Context, tenant identity.TenantID) (bool, error)
	// Creation returns the default one to a team that never changed it.
	Creation(ctx context.Context, tenant identity.TenantID) (Creation, error)
	SaveCreation(ctx context.Context, tenant identity.TenantID, c Creation) error
	// Find is Lock without holding the room.
	Find(ctx context.Context, tenant identity.TenantID, id identity.RoomID) (Room, error)
	// FindMany skips the ones it does not have.
	FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.RoomID) ([]Room, error)
	// View returns NotFound for a room viewer cannot see.
	View(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, id identity.RoomID) (View, error)
	List(ctx context.Context, tenant identity.TenantID, viewer identity.UserID, filter Filter, page query.Pagination) (query.Paginated[View], error)
	// FindDM returns the direct message with that key.
	FindDM(ctx context.Context, tenant identity.TenantID, key string) (Room, error)

	// AddMember returns Conflict when the person or agent is already in.
	AddMember(ctx context.Context, m Member) error
	FindMember(ctx context.Context, tenant identity.TenantID, room identity.RoomID, id identity.MemberID) (Member, error)
	FindPerson(ctx context.Context, tenant identity.TenantID, room identity.RoomID, user identity.UserID) (Member, error)
	FindAgent(ctx context.Context, tenant identity.TenantID, room identity.RoomID, workspace identity.WorkspaceID) (Member, error)
	AgentsOf(ctx context.Context, tenant identity.TenantID, room identity.RoomID, owner identity.UserID) ([]Member, error)
	// MembersOf returns every member of several rooms, in the order of Members.
	MembersOf(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID) ([]Member, error)
	// MembershipsOf returns the person's own membership of every room they are in.
	MembershipsOf(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]Member, error)
	// MembershipsOfAgent returns the agent's own membership of every room it is in.
	MembershipsOfAgent(ctx context.Context, tenant identity.TenantID, workspace identity.WorkspaceID) ([]Member, error)
	PeopleIn(ctx context.Context, tenant identity.TenantID, room identity.RoomID, users []identity.UserID) ([]identity.UserID, error)
	// Shared returns the agent's membership of any room user is in, or NotFound.
	Shared(ctx context.Context, tenant identity.TenantID, user identity.UserID, workspace identity.WorkspaceID) (Member, error)
	// Companions returns whoever is in some room or direct message with user,
	// and user's own agents there. Each comes once.
	Companions(ctx context.Context, tenant identity.TenantID, user identity.UserID) ([]Participant, error)
	// InRooms reports whether user is in some room, direct messages aside.
	InRooms(ctx context.Context, tenant identity.TenantID, user identity.UserID) (bool, error)
	Members(ctx context.Context, tenant identity.TenantID, room identity.RoomID, page query.Pagination) (query.Paginated[Member], error)
	// UpdateRole returns Conflict for a second owner.
	UpdateRole(ctx context.Context, tenant identity.TenantID, id identity.MemberID, role Role) error
	UpdateHears(ctx context.Context, tenant identity.TenantID, id identity.MemberID, hears Hears) error
	UpdateTrusted(ctx context.Context, tenant identity.TenantID, id identity.MemberID, trusted bool) error
	RemoveMember(ctx context.Context, tenant identity.TenantID, id identity.MemberID) error
	// OwnersExcept returns the owners who are not among users.
	OwnersExcept(ctx context.Context, tenant identity.TenantID, users []identity.UserID) ([]Member, error)

	AddInvitation(ctx context.Context, i Invitation) error
	FindInvitation(ctx context.Context, tenant identity.TenantID, id identity.InvitationID) (Invitation, error)
	FindInvitationByToken(ctx context.Context, tenant identity.TenantID, hash []byte) (Invitation, error)
	// UpdateInvitation stores its uses, its token, its end and when it was
	// revoked.
	UpdateInvitation(ctx context.Context, i Invitation) error
	// OpenInvitations returns the room's that are Redeemable at some time,
	// newest first.
	OpenInvitations(ctx context.Context, tenant identity.TenantID, room identity.RoomID, at time.Time, page query.Pagination) (query.Paginated[Invitation], error)
	// EmailInvitations returns the ones for an email that are not spent, in
	// every room.
	EmailInvitations(ctx context.Context, tenant identity.TenantID, email string) ([]Invitation, error)
	// SharingInvitation returns every invitation that goes with one of the
	// identity provider.
	SharingInvitation(ctx context.Context, tenant identity.TenantID, teamInvitation string) ([]Invitation, error)
	// IssuedFor returns the identity provider's invitations that Ahoy issued
	// and the room is waiting for.
	IssuedFor(ctx context.Context, tenant identity.TenantID, room identity.RoomID) ([]string, error)
}
