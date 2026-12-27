// Package contextdoc is the Context domain: the shared document of a room, and
// the one an agent carries with it. Each section has its own versions, which
// are never changed or removed.
package contextdoc

import (
	"slices"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// MaxBodyLen is the longest section, in characters.
const MaxBodyLen = 20000

// Section is a part of a document. Two people writing in different sections
// do not get in each other's way.
type Section string

// Sections of a room.
const (
	SectionGoal      Section = "goal"
	SectionDecisions Section = "decisions"
	SectionStatus    Section = "status"
	SectionQuestions Section = "questions"
	SectionLinks     Section = "links"
)

// Sections of a workspace.
const (
	SectionPublic  Section = "public"  // for whoever shares a room with the agent
	SectionPrivate Section = "private" // for the agent and its owner
)

// Doc names the document of a room or of a workspace: only one is set.
type Doc struct {
	Tenant    identity.TenantID // of the room or workspace
	Room      identity.RoomID
	Workspace identity.WorkspaceID
}

// OfRoom names the document of a room.
func OfRoom(tenant identity.TenantID, id identity.RoomID) Doc { return Doc{Tenant: tenant, Room: id} }

// OfWorkspace names the document of a workspace.
func OfWorkspace(tenant identity.TenantID, id identity.WorkspaceID) Doc {
	return Doc{Tenant: tenant, Workspace: id}
}

// Sections returns the ones the document has, in reading order.
func (d Doc) Sections() []Section {
	if d.Room.IsZero() {
		return []Section{SectionPublic, SectionPrivate}
	}
	return []Section{SectionGoal, SectionDecisions, SectionStatus, SectionQuestions, SectionLinks}
}

// Author signs a version. Tenant is the author's own, which may differ from
// the document's. For an agent, User is its owner.
type Author struct {
	Tenant identity.TenantID
	room.Participant
	Tool string // what the agent runs on; empty for a person
}

// Version is the text of a section at some point. The first one is number 1;
// number 0 is a section nobody has written.
type Version struct {
	Section      Section
	Number       int64
	Body         string
	Author       Author
	RevertedFrom int64           // the version whose text it brought back; zero when written
	ApprovedBy   identity.UserID // who accepted what an agent proposed; zero when nobody had to
	CreatedAt    time.Time
}

// View is a version with the names of its author and of who approved it.
type View struct {
	Version
	By       room.Named
	Approver room.Named
}

// Action is something a participant may do with a document.
type Action string

// Actions.
const (
	ActionEdit    Action = "edit"    // write in it, or bring back an earlier version
	ActionPropose Action = "propose" // write what a person has to approve
	ActionDecide  Action = "decide"  // approve or reject what agents propose
)

// Document is what one participant sees: the current version of each section
// they may read.
type Document struct {
	Agent    room.Named // whose it is; empty for a room
	Sections []View
	Actions  []Action
}

// Access is what a participant may do with a document.
type Access struct {
	Label    string          // how to call the document's owner in a sentence
	Owner    identity.UserID // of the workspace; zero for a room
	Tenant   identity.TenantID
	Readable []Section
	Edit     bool
	Propose  bool // instead of Edit
	Decide   bool
}

// Reads reports whether the participant may read the section.
func (a Access) Reads(s Section) bool { return slices.Contains(a.Readable, s) }

// Actions returns what the participant may do.
func (a Access) Actions() []Action {
	out := []Action{}
	if a.Edit {
		out = append(out, ActionEdit)
	}
	if a.Propose {
		out = append(out, ActionPropose)
	}
	if a.Decide {
		out = append(out, ActionDecide)
	}
	return out
}

// Save is the input to write a section.
type Save struct {
	Base int64 // the version it was written from; zero when there was none
	Body string
	Tool string // set by the transport an agent uses, never by a request body
}

// Validate checks the input.
func (s Save) Validate() error {
	if err := validateBase(s.Base); err != nil {
		return err
	}
	body := Clean(s.Body)
	if len([]rune(body)) > MaxBodyLen {
		return errx.Validation("a section must have at most 20000 characters").WithDetail("field", "body")
	}
	if strings.ContainsRune(body, 0) {
		return errx.Validation("a section cannot contain the null character").WithDetail("field", "body")
	}
	return nil
}

// Revert is the input to bring back the text of an earlier version.
type Revert struct {
	Base    int64 // the version being replaced
	Version int64 // the one to bring back
	Tool    string
}

// Validate checks the input.
func (r Revert) Validate() error {
	if r.Version < 1 {
		return errx.Validation("version must be an integer >= 1").WithDetail("field", "version")
	}
	return validateBase(r.Base)
}

func validateBase(base int64) error {
	if base < 0 {
		return errx.Validation("base_version must be an integer >= 0").WithDetail("field", "base_version")
	}
	return nil
}

// Clean is the body as stored.
func Clean(body string) string {
	return strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
}
