package bottool

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// Limits of what a tool can do.
const (
	MaxActions    = 1000
	MaxActionLen  = 128
	maxExceptions = 200
)

// Mode is what a bot may do with a tool, in general.
type Mode string

// Modes.
const (
	ModeAsk  Mode = "ask"  // it reads, and asks before anything else
	ModeRead Mode = "read" // it only reads
	ModeFree Mode = "free" // everything, by itself
)

// Permit is how a bot may use one action of a tool.
type Permit string

// Permits.
const (
	PermitFree  Permit = "free"  // by itself
	PermitAsk   Permit = "ask"   // whoever is in charge decides each time
	PermitNever Permit = "never" // it does not know that it exists
)

// Kind is what an action does.
type Kind string

// Kinds.
const (
	KindRead   Kind = "read"
	KindChange Kind = "change"
	KindDelete Kind = "delete" // or anything else that cannot be undone
)

// Action is something a tool can do, as the tool says.
type Action struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	// Reads is that it changes nothing, and Destroys that it may take something
	// away. Nil when the tool does not say.
	Reads    bool  `json:"reads,omitempty"`
	Destroys *bool `json:"destroys,omitempty"`
}

var takesAway = regexp.MustCompile(`(?i)(^|[^a-z])(delete|remove|destroy|drop|purge|erase|cancel|refund|merge|archive|trash|revoke)`)

// Kind returns what it does. One that the tool does not mark changes something.
func (a Action) Kind() Kind {
	switch {
	case a.Destroys != nil && *a.Destroys && !a.Reads:
		return KindDelete
	case a.Reads && (a.Destroys == nil || !*a.Destroys):
		return KindRead
	case a.Destroys == nil && takesAway.MatchString(a.Name):
		return KindDelete
	}
	return KindChange
}

func validAction(name string) bool {
	return name != "" && len(name) <= MaxActionLen && !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) })
}

// Rules are what a bot may do with a tool: a mode, and the actions that do not
// follow it.
type Rules struct {
	Mode       Mode
	Exceptions map[string]Permit
}

// Validate checks the input.
func (r Rules) Validate() error {
	if err := r.Mode.Validate(); err != nil {
		return err
	}
	if len(r.Exceptions) > maxExceptions {
		return errx.Validation("there are too many exceptions").WithDetail("field", "exceptions")
	}
	for name, g := range r.Exceptions {
		if !validAction(name) {
			return errx.Validation("an exception names one action").WithDetail("field", "exceptions")
		}
		if g != PermitFree && g != PermitAsk && g != PermitNever {
			return errx.Validation("an action is free, ask or never").WithDetail("field", "exceptions")
		}
	}
	return nil
}

// Validate checks the input.
func (m Mode) Validate() error {
	switch m {
	case ModeAsk, ModeRead, ModeFree:
		return nil
	}
	return errx.Validation("the mode is ask, read or free").WithDetail("field", "mode")
}

// Ruling is a change of the rules. What is not named stays as it was: another page
// may have changed it meanwhile.
type Ruling struct {
	Mode       Mode               // empty leaves it
	Exceptions map[string]*Permit // nil takes one away
}

// Validate checks the input.
func (r Ruling) Validate() error {
	if r.Mode != "" {
		if err := r.Mode.Validate(); err != nil {
			return err
		}
	}
	set := Rules{Mode: ModeAsk, Exceptions: map[string]Permit{}}
	for name, p := range r.Exceptions {
		if p != nil {
			set.Exceptions[name] = *p
		}
	}
	return set.Validate()
}

// With returns the rules once they are changed.
func (r Rules) With(c Ruling) Rules {
	out := Rules{Mode: r.Mode, Exceptions: map[string]Permit{}}
	if c.Mode != "" {
		out.Mode = c.Mode
	}
	maps.Copy(out.Exceptions, r.Exceptions)
	for name, p := range c.Exceptions {
		delete(out.Exceptions, name)
		if p != nil {
			out.Exceptions[name] = *p
		}
	}
	return out
}

// Free says whether nothing in them has to be asked or hidden.
func (r Rules) Free() bool {
	for _, g := range r.Exceptions {
		if g != PermitFree {
			return false
		}
	}
	return r.Mode == ModeFree
}

// Allowed is the rules of a bot as its program applies them, when it knows what
// each action says of itself.
type Allowed struct {
	Reads   Permit            `json:"reads"`   // those that say that they only read
	Changes Permit            `json:"changes"` // any other
	Actions map[string]Permit `json:"actions"` // these ones, whatever they say
}

// Allowed returns the rules for a tool. What it says of its actions is believed
// only of one that came with Ahoy: of any other, what it says that reads is asked.
func (r Rules) Allowed(t Tool) Allowed {
	out := Allowed{Reads: PermitFree, Changes: PermitAsk, Actions: map[string]Permit{}}
	switch r.Mode {
	case ModeFree:
		out.Changes = PermitFree
	case ModeRead:
		out.Changes = PermitNever
	}
	if !t.Reviewed && r.Mode != ModeFree {
		out.Reads = PermitAsk
	}
	if t.Reviewed {
		for _, name := range unmarkedReads[t.Name] {
			out.Actions[name] = out.Reads
		}
	}
	maps.Copy(out.Actions, r.Exceptions)
	return out
}

// Of returns how a bot may use an action.
func (a Allowed) Of(x Action) Permit {
	if g, ok := a.Actions[x.Name]; ok {
		return g
	}
	if x.Kind() == KindRead {
		return a.Reads
	}
	return a.Changes
}

// unmarkedReads are actions of the catalog that only read and do not say it.
var unmarkedReads = map[string][]string{
	"com.deepwiki/deepwiki": {"read_wiki_structure", "read_wiki_contents", "ask_question"},
}

// Known returns an action with what Ahoy knows of it.
func (t Tool) Known(a Action) Action {
	if t.Reviewed && slices.Contains(unmarkedReads[t.Name], a.Name) {
		a.Reads, a.Destroys = true, nil
	}
	return a
}

// Action returns one that the bot found, or one of which only its name is known.
func (c Connection) Action(t Tool, name string) Action {
	a := Action{Name: name}
	if i := slices.IndexFunc(c.Actions, func(x Action) bool { return x.Name == name }); i >= 0 {
		a = c.Actions[i]
	}
	return t.Known(a)
}
