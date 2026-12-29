// Package room is the Rooms domain: channels where people and their agents
// collaborate, who is in them and what each member may do.
package room

import (
	"regexp"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Kind tells rooms from direct messages.
type Kind string

// Kinds.
const (
	KindRoom Kind = "room"
	KindDM   Kind = "dm" // no slug, name or topic: it is called after who is in it
)

// Visibility says who may find a room.
type Visibility string

// Visibilities. To anyone who cannot see it, a room does not exist.
const (
	VisibilityPrivate Visibility = "private" // its members
	VisibilityTeam    Visibility = "team"    // everyone in the team
)

// JoinPolicy says how a person who can see a room gets in.
type JoinPolicy string

// Join policies.
const (
	JoinInvite JoinPolicy = "invite" // someone who manages the room adds them
	JoinOpen   JoinPolicy = "open"   // they join by themselves
)

// Limits.
const (
	MaxNameLen  = 80
	MaxTopicLen = 250
)

// WakeMode says what wakes the agents of a room. Their owners' wake policies
// still apply.
type WakeMode string

// Wake modes.
const (
	WakeOnMention WakeMode = "mention" // being mentioned
	WakeAlways    WakeMode = "always"  // every message
	WakeInbox     WakeMode = "inbox"   // nothing: mentions wait in their inbox
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// Settings is what the people who manage a room can change.
type Settings struct {
	Slug         string // #slug, unique in the team
	Name         string
	Topic        string // may be empty
	Visibility   Visibility
	JoinPolicy   JoinPolicy
	WakeMode     WakeMode
	AgentsPaused bool // no agent wakes here
	// ContextRequiresApproval makes what agents write in the shared document
	// wait for a person.
	ContextRequiresApproval bool
}

// normalized trims text and fills the defaults, the most closed ones for who
// can see and enter the room.
func (s Settings) normalized() Settings {
	s.Name, s.Topic = strings.TrimSpace(s.Name), strings.TrimSpace(s.Topic)
	if s.Visibility == "" {
		s.Visibility = VisibilityPrivate
	}
	if s.JoinPolicy == "" {
		s.JoinPolicy = JoinInvite
	}
	if s.WakeMode == "" {
		s.WakeMode = WakeOnMention
	}
	return s
}

// Validate checks the settings.
func (s Settings) Validate() error {
	s = s.normalized()
	if !slugPattern.MatchString(s.Slug) {
		return errx.Validation("slug must be 1-40 characters: lowercase letters, digits and hyphens, not starting or ending with a hyphen").
			WithDetail("field", "slug")
	}
	if s.Name == "" || len([]rune(s.Name)) > MaxNameLen {
		return errx.Validation("name is required and at most 80 characters").WithDetail("field", "name")
	}
	if len([]rune(s.Topic)) > MaxTopicLen {
		return errx.Validation("topic is at most 250 characters").WithDetail("field", "topic")
	}
	if s.Visibility != VisibilityPrivate && s.Visibility != VisibilityTeam {
		return errx.Validation("visibility must be private or team").WithDetail("field", "visibility")
	}
	if s.JoinPolicy != JoinInvite && s.JoinPolicy != JoinOpen {
		return errx.Validation("join policy must be invite or open").WithDetail("field", "join_policy")
	}
	if s.Visibility == VisibilityPrivate && s.JoinPolicy == JoinOpen {
		return errx.Validation("nobody can find a private channel to join it: use the invite join policy").WithDetail("field", "join_policy")
	}
	if s.WakeMode != WakeOnMention && s.WakeMode != WakeAlways && s.WakeMode != WakeInbox {
		return errx.Validation("wake mode must be mention, always or inbox").WithDetail("field", "wake_mode")
	}
	return nil
}

// Room is a channel of people and agents.
type Room struct {
	ID     identity.RoomID
	Tenant identity.TenantID
	Kind   Kind
	DMKey  string // of a direct message, unique in the team; see OpenDM.Key
	Settings
	// Default is that everyone who arrives in the team starts here. An
	// administrator of the team decides it, and a private room never is.
	Default   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// New builds a room from validated settings.
func New(tenant identity.TenantID, settings Settings, at time.Time) Room {
	return Room{
		ID: identity.NewRoomID(), Tenant: tenant, Kind: KindRoom, Settings: settings.normalized(), CreatedAt: at, UpdatedAt: at,
	}
}

// Label is how to call the room in a sentence.
func (r Room) Label() string {
	if r.Kind == KindDM {
		return "a direct message"
	}
	return "#" + r.Slug
}

// Update is a partial change of settings; nil keeps the current value.
type Update struct {
	Slug         *string
	Name         *string
	Topic        *string
	Visibility   *Visibility
	JoinPolicy   *JoinPolicy
	WakeMode     *WakeMode
	AgentsPaused *bool

	ContextRequiresApproval *bool
}

// Validate checks that there is something to change. The values are checked
// once merged, by Settings.Validate.
func (u Update) Validate() error {
	if u == (Update{}) {
		return errx.Validation("nothing to change")
	}
	return nil
}

// Apply merges the change into s and names the settings that changed.
func (u Update) Apply(s Settings) (merged Settings, changed []string) {
	merged = s
	if u.Slug != nil {
		merged.Slug = *u.Slug
	}
	if u.Name != nil {
		merged.Name = *u.Name
	}
	if u.Topic != nil {
		merged.Topic = *u.Topic
	}
	if u.Visibility != nil {
		merged.Visibility = *u.Visibility
	}
	if u.JoinPolicy != nil {
		merged.JoinPolicy = *u.JoinPolicy
	}
	if u.WakeMode != nil {
		merged.WakeMode = *u.WakeMode
	}
	if u.AgentsPaused != nil {
		merged.AgentsPaused = *u.AgentsPaused
	}
	if u.ContextRequiresApproval != nil {
		merged.ContextRequiresApproval = *u.ContextRequiresApproval
	}
	merged = merged.normalized()
	for _, f := range []struct {
		name string
		diff bool
	}{
		{"slug", merged.Slug != s.Slug},
		{"name", merged.Name != s.Name},
		{"topic", merged.Topic != s.Topic},
		{"visibility", merged.Visibility != s.Visibility},
		{"join_policy", merged.JoinPolicy != s.JoinPolicy},
		{"wake_mode", merged.WakeMode != s.WakeMode},
		{"agents_paused", merged.AgentsPaused != s.AgentsPaused},
		{"context_requires_approval", merged.ContextRequiresApproval != s.ContextRequiresApproval},
	} {
		if f.diff {
			changed = append(changed, f.name)
		}
	}
	return merged, changed
}

// View is a room as one person sees it.
type View struct {
	Room
	Role   Role // the viewer's; empty when they are not a member
	People int
	Agents int
	With   []Profile // of a direct message: everyone else in it
	Guests int       // how many of the people are guests; only Queries.Get counts them
}

// Filter narrows a listing. Joined nil lists every room the viewer can see.
type Filter struct {
	Kind   Kind // required
	Joined *bool
}
