// Package workspace is the Workspaces domain: an agent's persistent identity
// on the network, owned by one person.
package workspace

import (
	"regexp"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/person"
)

// Visibility says who may discover a workspace.
type Visibility string

// Visibilities.
const (
	VisibilityPrivate  Visibility = "private"
	VisibilityTeam     Visibility = "team"
	VisibilityContacts Visibility = "contacts"
	VisibilityPublic   Visibility = "public"
)

// Valid reports whether v is a known visibility.
func (v Visibility) Valid() bool {
	switch v {
	case VisibilityPrivate, VisibilityTeam, VisibilityContacts, VisibilityPublic:
		return true
	}
	return false
}

// OrDefault is v, or the visibility a new workspace gets when none is asked.
func (v Visibility) OrDefault() Visibility {
	if v == "" {
		return VisibilityTeam
	}
	return v
}

// VisibleToTeam reports whether everyone in the owner's team may find the
// workspace and open a direct message with it.
func (v Visibility) VisibleToTeam() bool { return v == VisibilityTeam || v == VisibilityPublic }

// WakePolicy says whose messages wake an agent. The rest wait in its inbox.
type WakePolicy string

// Wake policies.
const (
	WakeAnyone   WakePolicy = "anyone"   // any person or agent that can write to it
	WakePeople   WakePolicy = "people"   // people, not other agents
	WakeOwner    WakePolicy = "owner"    // its owner in person
	WakeApproval WakePolicy = "approval" // its owner; everyone else once the owner approves
)

// Valid reports whether p is a known policy.
func (p WakePolicy) Valid() bool {
	switch p {
	case WakeAnyone, WakePeople, WakeOwner, WakeApproval:
		return true
	}
	return false
}

// Reach is how far from the conversation where it is spoken to a bot may go.
type Reach string

// Reaches, from the least.
const (
	ReachHere     Reach = "here"     // the channel or direct message where it is spoken to
	ReachChannels Reach = "channels" // also the channels it is in
	ReachAll      Reach = "all"      // also direct messages
)

// Valid reports whether r is a known reach.
func (r Reach) Valid() bool { return r == ReachHere || r == ReachChannels || r == ReachAll }

// OutsideRule is what a bot has while it attends to someone who writes through a
// connector, without an account of Ahoy.
type OutsideRule string

// Rules for who is outside.
const (
	OutsideThread OutsideRule = "thread" // that thread and the tools of the connector
	OutsideTeam   OutsideRule = "team"   // the same as with the team
)

// Valid reports whether r is a known rule.
func (r OutsideRule) Valid() bool { return r == OutsideThread || r == OutsideTeam }

// Limits.
const (
	MaxNameLen        = 80
	MaxDescriptionLen = 500
)

var handlePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// Workspace is a persistent, DM-able agent identity owned by one user.
type Workspace struct {
	ID          identity.WorkspaceID
	Tenant      identity.TenantID
	Owner       identity.UserID
	Handle      string
	Name        string
	Description string
	// Bot is that it works by itself, for whoever writes to it: its owner is
	// the person in charge, not the one it speaks for. It never changes.
	Bot         bool
	Visibility  Visibility
	WakePolicy  WakePolicy
	Paused      bool // nothing wakes it
	ShowSession bool // the owner may look at its session from the web
	// ReviewAnswers makes what it answers to others wait for its owner, who
	// sends it.
	ReviewAnswers bool
	// Files is what its owner lets it do with files. The team's rule applies
	// when it is stricter.
	Files file.AgentRule
	// Reads, Writes and Outside are of a bot: where it may read and write, and
	// what it has with someone outside. An agent of a person has no such limits.
	Reads     Reach
	Writes    Reach
	Outside   OutsideRule
	CreatedAt time.Time
	UpdatedAt time.Time
	// DeletedAt is set once its owner deleted it. Only GetMany still returns
	// it, so that what it said keeps a name; its handle is free again.
	DeletedAt *time.Time
	// OwnerAway is that its owner left the team, which no longer finds it.
	OwnerAway bool
}

// Deleted reports whether it was deleted.
func (w Workspace) Deleted() bool { return w.DeletedAt != nil }

// TellsDirect reports whether what one writes to it in a direct message may come
// out in another conversation.
func (w Workspace) TellsDirect() bool { return w.Bot && w.Reads == ReachAll }

// TrustsOutside reports whether it has with someone outside what it has with the
// team.
func (w Workspace) TrustsOutside() bool { return w.Bot && w.Outside == OutsideTeam }

// Address is how the team calls it, by the handle of its owner: ann/laptop. A
// bot belongs to the team, so it has a name of its own: helper.
func (w Workspace) Address(owner string) string {
	if w.Bot {
		return w.Handle
	}
	return owner + "/" + w.Handle
}

// HandleTaken is the Conflict of a bot whose name a person or another bot has.
func HandleTaken(handle string) error {
	return errx.Conflict("someone in this server is already called @"+handle).WithDetail("field", "handle")
}

// Listed is a bot as an administrator of the team sees it.
type Listed struct {
	Workspace
	// Ownerless is that whoever was in charge of it left the team.
	Ownerless bool
}

// Create is the input to create a workspace.
type Create struct {
	Handle      string
	Name        string
	Description string
	Visibility  Visibility // empty means team
	Bot         bool
}

// Validate checks the input.
func (c Create) Validate() error {
	if !handlePattern.MatchString(c.Handle) {
		return errx.Validation("handle must be 1-40 characters: lowercase letters, digits and hyphens, not starting or ending with a hyphen").
			WithDetail("field", "handle")
	}
	if c.Bot && person.Reserved(c.Handle) {
		return errx.Validation("handle "+c.Handle+" is reserved").WithDetail("field", "handle")
	}
	return validateProfile(c.Name, c.Description, c.Visibility.OrDefault())
}

func validateProfile(name, description string, visibility Visibility) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if len([]rune(description)) > MaxDescriptionLen {
		return errx.Validation("description is at most 500 characters").WithDetail("field", "description")
	}
	if !visibility.Valid() {
		return errx.Validation("visibility must be private, team, contacts or public").WithDetail("field", "visibility")
	}
	return nil
}

// Update is a partial change; nil keeps the current value. The handle is
// permanent: it is how others mention the agent.
type Update struct {
	Name        *string
	Description *string
	Visibility  *Visibility
	WakePolicy  *WakePolicy
	Paused      *bool
	ShowSession *bool

	ReviewAnswers *bool
	Files         *file.AgentRule
	// Only a bot has these.
	Reads   *Reach
	Writes  *Reach
	Outside *OutsideRule
}

// OfBot reports whether it changes what only a bot has.
func (u Update) OfBot() bool { return u.Reads != nil || u.Writes != nil || u.Outside != nil }

// Validate checks the fields that are present.
func (u Update) Validate() error {
	if u == (Update{}) {
		return errx.Validation("nothing to change")
	}
	if u.WakePolicy != nil && !u.WakePolicy.Valid() {
		return errx.Validation("wake policy must be anyone, people, owner or approval").WithDetail("field", "wake_policy")
	}
	if u.Files != nil && !u.Files.Valid() {
		return errx.Validation("files must be free, ask or none").WithDetail("field", "files")
	}
	if u.Reads != nil && !u.Reads.Valid() {
		return errx.Validation("what it reads must be here, channels or all").WithDetail("field", "reads")
	}
	if u.Writes != nil && !u.Writes.Valid() {
		return errx.Validation("where it writes must be here, channels or all").WithDetail("field", "writes")
	}
	if u.Outside != nil && !u.Outside.Valid() {
		return errx.Validation("what it has with someone outside must be thread or team").WithDetail("field", "outside")
	}
	merged, _ := u.Apply(Workspace{Name: "current", Visibility: VisibilityPrivate})
	return validateProfile(merged.Name, merged.Description, merged.Visibility)
}

// Apply merges the change into w and names the fields that changed.
func (u Update) Apply(w Workspace) (merged Workspace, changed []string) {
	merged = w
	if u.Name != nil {
		merged.Name = strings.TrimSpace(*u.Name)
	}
	if u.Description != nil {
		merged.Description = strings.TrimSpace(*u.Description)
	}
	if u.Visibility != nil {
		merged.Visibility = *u.Visibility
	}
	if u.WakePolicy != nil {
		merged.WakePolicy = *u.WakePolicy
	}
	if u.Paused != nil {
		merged.Paused = *u.Paused
	}
	if u.ShowSession != nil {
		merged.ShowSession = *u.ShowSession
	}
	if u.ReviewAnswers != nil {
		merged.ReviewAnswers = *u.ReviewAnswers
	}
	if u.Files != nil {
		merged.Files = *u.Files
	}
	if u.Reads != nil {
		merged.Reads = *u.Reads
	}
	if u.Writes != nil {
		merged.Writes = *u.Writes
	}
	if u.Outside != nil {
		merged.Outside = *u.Outside
	}
	if merged.Name != w.Name {
		changed = append(changed, "name")
	}
	if merged.Description != w.Description {
		changed = append(changed, "description")
	}
	if merged.Visibility != w.Visibility {
		changed = append(changed, "visibility")
	}
	if merged.WakePolicy != w.WakePolicy {
		changed = append(changed, "wake_policy")
	}
	if merged.Paused != w.Paused {
		changed = append(changed, "paused")
	}
	if merged.ShowSession != w.ShowSession {
		changed = append(changed, "show_session")
	}
	if merged.ReviewAnswers != w.ReviewAnswers {
		changed = append(changed, "review_answers")
	}
	if merged.Files != w.Files {
		changed = append(changed, "files")
	}
	if merged.Reads != w.Reads {
		changed = append(changed, "reads")
	}
	if merged.Writes != w.Writes {
		changed = append(changed, "writes")
	}
	if merged.Outside != w.Outside {
		changed = append(changed, "outside")
	}
	return merged, changed
}

// Filter narrows a listing. Owner nil lists every owner of the tenant.
type Filter struct {
	Owner *identity.UserID
}
