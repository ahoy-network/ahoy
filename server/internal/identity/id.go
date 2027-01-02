// Package identity holds the typed IDs of Ahoy. A UserID can never be passed
// where a WorkspaceID is expected: the phantom type parameter makes that a
// compile error. It is a foundation package: it imports no domain code.
package identity

import (
	"database/sql/driver"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/google/uuid"
)

// ID is a validated UUID. The zero value is invalid.
type ID[T any] struct{ v uuid.UUID }

// ParseID parses a raw string into a typed ID.
func ParseID[T any](raw string) (ID[T], error) {
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return ID[T]{}, errx.Validation(tagName[T]() + " must be a valid UUID")
	}
	return ID[T]{v: parsed}, nil
}

// MustParseID is ParseID that panics; for tests and static initialization.
func MustParseID[T any](raw string) ID[T] {
	id, err := ParseID[T](raw)
	if err != nil {
		panic(err)
	}
	return id
}

// NewID generates a random ID of the given kind.
func NewID[T any]() ID[T] { return ID[T]{v: uuid.New()} }

func (id ID[T]) String() string  { return id.v.String() }
func (id ID[T]) IsZero() bool    { return id.v == uuid.Nil }
func (id ID[T]) UUID() uuid.UUID { return id.v }

// Strings converts ids to plain strings (for SQL arrays).
func Strings[T any](ids []ID[T]) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// MarshalText implements encoding.TextMarshaler (used by encoding/json).
func (id ID[T]) MarshalText() ([]byte, error) {
	if id.IsZero() {
		return []byte(""), nil
	}
	return []byte(id.v.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler (used by encoding/json).
func (id *ID[T]) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		id.v = uuid.Nil
		return nil
	}
	parsed, err := uuid.Parse(string(b))
	if err != nil {
		return errx.Validation(tagName[T]() + " must be a valid UUID")
	}
	id.v = parsed
	return nil
}

// Value implements driver.Valuer (database/sql).
func (id ID[T]) Value() (driver.Value, error) {
	if id.IsZero() {
		return nil, nil
	}
	return id.v.String(), nil
}

// Scan implements sql.Scanner.
func (id *ID[T]) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		id.v = uuid.Nil
	case string:
		parsed, err := uuid.Parse(v)
		if err != nil {
			return errx.Validation(tagName[T]() + " must be a valid UUID")
		}
		id.v = parsed
	case []byte:
		parsed, err := uuid.ParseBytes(v)
		if err != nil {
			return errx.Validation(tagName[T]() + " must be a valid UUID")
		}
		id.v = parsed
	case [16]byte:
		id.v = uuid.UUID(v)
	default:
		return errx.Internal("cannot scan into " + tagName[T]())
	}
	return nil
}

type (
	tenantTag       struct{}
	userTag         struct{}
	organizationTag struct{}
	workspaceTag    struct{}
	sessionTag      struct{}
	eventTag        struct{}
	roomTag         struct{}
	memberTag       struct{}
	messageTag      struct{}
	inboxItemTag    struct{}
	invitationTag   struct{}
	workspaceKeyTag struct{}
	machineTag      struct{}
	connectedAppTag struct{}
	agentSessionTag struct{}
	sessionViewTag  struct{}

	contextProposalTag struct{}
	draftTag           struct{}
	fileTag            struct{}
	noticeSourceTag    struct{}
	connectorCallTag   struct{}
	scheduleTag        struct{}
	pushDeviceTag      struct{}
	pushNoticeTag      struct{}
	botPackageTag      struct{}
	botRunnerTag       struct{}
	programTag         struct{}
	botToolTag         struct{}
	botToolCallTag     struct{}
	botAskTag          struct{}
)

func tagName[T any]() string {
	var zero T
	switch any(zero).(type) {
	case tenantTag:
		return "tenant_id"
	case userTag:
		return "user_id"
	case organizationTag:
		return "organization_id"
	case workspaceTag:
		return "workspace_id"
	case sessionTag:
		return "session_id"
	case eventTag:
		return "event_id"
	case roomTag:
		return "room_id"
	case memberTag:
		return "member_id"
	case messageTag:
		return "message_id"
	case inboxItemTag:
		return "inbox_item_id"
	case invitationTag:
		return "invitation_id"
	case workspaceKeyTag:
		return "workspace_key_id"
	case machineTag:
		return "machine_id"
	case connectedAppTag:
		return "connected_app_id"
	case agentSessionTag:
		return "agent_session_id"
	case sessionViewTag:
		return "session_view_id"
	case contextProposalTag:
		return "context_proposal_id"
	case fileTag:
		return "file_id"
	case connectorCallTag:
		return "connector_call_id"
	case noticeSourceTag:
		return "notice_source_id"
	case pushDeviceTag:
		return "push_device_id"
	case pushNoticeTag:
		return "push_notice_id"
	case scheduleTag:
		return "schedule_id"
	case botPackageTag:
		return "package_id"
	case botRunnerTag:
		return "runner_id"
	case draftTag:
		return "draft_id"
	case programTag:
		return "program_id"
	case botToolTag:
		return "tool_id"
	default:
		return "id"
	}
}

// WorkspaceKeyID identifies a key of a workspace.
type WorkspaceKeyID = ID[workspaceKeyTag]

// MachineID identifies a computer a person signed in from.
type MachineID = ID[machineTag]

// ConnectedAppID identifies an app a person signed in from, such as Claude.
type ConnectedAppID = ID[connectedAppTag]

// AgentSessionID identifies an open session of an agent, such as a chat.
type AgentSessionID = ID[agentSessionTag]

// SessionViewID identifies one look at the session of an agent.
type SessionViewID = ID[sessionViewTag]

// TenantID identifies a tenant. Core runs single-tenant; cloud supplies many.
type TenantID = ID[tenantTag]

// UserID is the iamkit user (token `sub`).
type UserID = ID[userTag]

// OrganizationID is the iamkit organization a token is bound to (an Ahoy Team).
type OrganizationID = ID[organizationTag]

// WorkspaceID identifies a workspace.
type WorkspaceID = ID[workspaceTag]

// SessionID identifies a browser (BFF) session.
type SessionID = ID[sessionTag]

// EventID identifies a domain event, and its entry in the audit log.
type EventID = ID[eventTag]

// RoomID identifies a room.
type RoomID = ID[roomTag]

// MemberID identifies a membership: one person or agent in one room.
type MemberID = ID[memberTag]

// MessageID identifies a message.
type MessageID = ID[messageTag]

// InboxItemID identifies a message in the inbox of an agent.
type InboxItemID = ID[inboxItemTag]

// DraftID identifies an answer that waits for a person.
type DraftID = ID[draftTag]

// FileID identifies a file someone sends.
type FileID = ID[fileTag]

// NoticeSourceID identifies a system that sends notices to a room.
type NoticeSourceID = ID[noticeSourceTag]

// ConnectorCallID identifies something that an agent asked a connector to do.
type ConnectorCallID = ID[connectorCallTag]

// ScheduleID identifies a message left written for later.
type ScheduleID = ID[scheduleTag]

// BotToolID identifies something that the bots of a team may be given to use.
type BotToolID = ID[botToolTag]

// BotToolCallID identifies something that a bot asks to do with one.
type BotToolCallID = ID[botToolCallTag]

// BotAskID identifies something that a bot needs its person to do.
type BotAskID = ID[botAskTag]

// PushDeviceID identifies a browser where a person gets notices.
type PushDeviceID = ID[pushDeviceTag]

// PushNoticeID identifies a notice on its way to a device.
type PushNoticeID = ID[pushNoticeTag]

// BotRunnerID identifies the program that runs the bots of a team.
type BotRunnerID = ID[botRunnerTag]

// BotPackageID identifies an uploaded package of a bot.
type BotPackageID = ID[botPackageTag]

// ProgramID identifies what runs on the machines of a team: a bot, by the id of
// its workspace, or a connector, by the one of its source.
type ProgramID = ID[programTag]

// ProgramOf is the program that a workspace or a source is.
func ProgramOf[T workspaceTag | noticeSourceTag](id ID[T]) ProgramID { return ProgramID(id) }

// ParseProgramID reads one written by String.
func ParseProgramID(raw string) (ProgramID, error) { return ParseID[programTag](raw) }

// WorkspaceOf is the workspace of a program that is a bot.
func WorkspaceOf(id ProgramID) WorkspaceID { return WorkspaceID(id) }

// NoticeSourceOf is the source of a program that is a connector.
func NoticeSourceOf(id ProgramID) NoticeSourceID { return NoticeSourceID(id) }

// InvitationID identifies an invitation to a room.
type InvitationID = ID[invitationTag]

// ContextProposalID identifies a change to a context that waits for a person.
type ContextProposalID = ID[contextProposalTag]

// NewContextProposalID returns a new id.
func NewContextProposalID() ContextProposalID { return NewID[contextProposalTag]() }

// ParseContextProposalID reads an id.
func ParseContextProposalID(raw string) (ContextProposalID, error) {
	return ParseID[contextProposalTag](raw)
}

func NewTenantID() TenantID                                    { return NewID[tenantTag]() }
func ParseTenantID(raw string) (TenantID, error)               { return ParseID[tenantTag](raw) }
func MustParseTenantID(raw string) TenantID                    { return MustParseID[tenantTag](raw) }
func NewUserID() UserID                                        { return NewID[userTag]() }
func ParseUserID(raw string) (UserID, error)                   { return ParseID[userTag](raw) }
func MustParseUserID(raw string) UserID                        { return MustParseID[userTag](raw) }
func NewOrganizationID() OrganizationID                        { return NewID[organizationTag]() }
func ParseOrganizationID(raw string) (OrganizationID, error)   { return ParseID[organizationTag](raw) }
func MustParseOrganizationID(raw string) OrganizationID        { return MustParseID[organizationTag](raw) }
func NewWorkspaceID() WorkspaceID                              { return NewID[workspaceTag]() }
func ParseWorkspaceID(raw string) (WorkspaceID, error)         { return ParseID[workspaceTag](raw) }
func MustParseWorkspaceID(raw string) WorkspaceID              { return MustParseID[workspaceTag](raw) }
func NewSessionID() SessionID                                  { return NewID[sessionTag]() }
func ParseSessionID(raw string) (SessionID, error)             { return ParseID[sessionTag](raw) }
func NewEventID() EventID                                      { return NewID[eventTag]() }
func NewRoomID() RoomID                                        { return NewID[roomTag]() }
func ParseRoomID(raw string) (RoomID, error)                   { return ParseID[roomTag](raw) }
func NewMemberID() MemberID                                    { return NewID[memberTag]() }
func ParseMemberID(raw string) (MemberID, error)               { return ParseID[memberTag](raw) }
func NewMessageID() MessageID                                  { return NewID[messageTag]() }
func ParseMessageID(raw string) (MessageID, error)             { return ParseID[messageTag](raw) }
func NewWorkspaceKeyID() WorkspaceKeyID                        { return NewID[workspaceKeyTag]() }
func ParseWorkspaceKeyID(raw string) (WorkspaceKeyID, error)   { return ParseID[workspaceKeyTag](raw) }
func NewConnectedAppID() ConnectedAppID                        { return NewID[connectedAppTag]() }
func ParseConnectedAppID(raw string) (ConnectedAppID, error)   { return ParseID[connectedAppTag](raw) }
func NewMachineID() MachineID                                  { return NewID[machineTag]() }
func ParseMachineID(raw string) (MachineID, error)             { return ParseID[machineTag](raw) }
func NewAgentSessionID() AgentSessionID                        { return NewID[agentSessionTag]() }
func ParseAgentSessionID(raw string) (AgentSessionID, error)   { return ParseID[agentSessionTag](raw) }
func NewSessionViewID() SessionViewID                          { return NewID[sessionViewTag]() }
func ParseSessionViewID(raw string) (SessionViewID, error)     { return ParseID[sessionViewTag](raw) }
func NewInboxItemID() InboxItemID                              { return NewID[inboxItemTag]() }
func ParseInboxItemID(raw string) (InboxItemID, error)         { return ParseID[inboxItemTag](raw) }
func NewFileID() FileID                                        { return NewID[fileTag]() }
func ParseFileID(raw string) (FileID, error)                   { return ParseID[fileTag](raw) }
func NewDraftID() DraftID                                      { return NewID[draftTag]() }
func ParseDraftID(raw string) (DraftID, error)                 { return ParseID[draftTag](raw) }
func NewNoticeSourceID() NoticeSourceID                        { return NewID[noticeSourceTag]() }
func ParseNoticeSourceID(raw string) (NoticeSourceID, error)   { return ParseID[noticeSourceTag](raw) }
func NewConnectorCallID() ConnectorCallID                      { return NewID[connectorCallTag]() }
func ParseConnectorCallID(raw string) (ConnectorCallID, error) { return ParseID[connectorCallTag](raw) }
func NewPushDeviceID() PushDeviceID                            { return NewID[pushDeviceTag]() }
func ParsePushDeviceID(raw string) (PushDeviceID, error)       { return ParseID[pushDeviceTag](raw) }
func NewPushNoticeID() PushNoticeID                            { return NewID[pushNoticeTag]() }
func NewScheduleID() ScheduleID                                { return NewID[scheduleTag]() }
func ParseScheduleID(raw string) (ScheduleID, error)           { return ParseID[scheduleTag](raw) }
func NewBotRunnerID() BotRunnerID                              { return NewID[botRunnerTag]() }
func NewBotPackageID() BotPackageID                            { return NewID[botPackageTag]() }
func ParseBotPackageID(raw string) (BotPackageID, error)       { return ParseID[botPackageTag](raw) }
func NewBotToolID() BotToolID                                  { return NewID[botToolTag]() }
func NewBotToolCallID() BotToolCallID                          { return NewID[botToolCallTag]() }
func ParseBotToolCallID(raw string) (BotToolCallID, error)     { return ParseID[botToolCallTag](raw) }
func NewBotAskID() BotAskID                                    { return NewID[botAskTag]() }
func ParseBotAskID(raw string) (BotAskID, error)               { return ParseID[botAskTag](raw) }
func ParseBotToolID(raw string) (BotToolID, error)             { return ParseID[botToolTag](raw) }
func NewInvitationID() InvitationID                            { return NewID[invitationTag]() }
func ParseInvitationID(raw string) (InvitationID, error)       { return ParseID[invitationTag](raw) }

// ParseBotRunnerID reads one written by String.
func ParseBotRunnerID(raw string) (BotRunnerID, error) { return ParseID[botRunnerTag](raw) }
