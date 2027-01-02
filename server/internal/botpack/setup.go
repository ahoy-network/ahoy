package botpack

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// PartBytes is the most of a package that is uploaded at once.
const PartBytes = 512 << 10

// Package is an uploaded zip. It is of who uploaded it until it is installed.
type Package struct {
	ID        identity.BotPackageID
	Tenant    identity.TenantID
	By        identity.UserID
	Size      int64
	Received  int64
	Manifest  *Manifest          // once it is complete
	Program   identity.ProgramID // the bot it was installed in; zero before
	CreatedAt time.Time
}

// Upload announces a package.
type Upload struct{ Size int64 }

// Validate implements the input contract.
func (u Upload) Validate() error {
	if u.Size < 1 {
		return refused("the package is empty")
	}
	if u.Size > MaxBytes {
		return refused("the package is larger than 20 MB")
	}
	return nil
}

// Part is a piece of a package, and where it starts.
type Part struct {
	Offset int64
	Data   []byte
}

// Validate implements the input contract.
func (p Part) Validate() error {
	if p.Offset < 0 || len(p.Data) == 0 || len(p.Data) > PartBytes {
		return errx.Validation("a part has between 1 byte and " + strconv.Itoa(PartBytes>>10) + " KB")
	}
	return nil
}

// Take adds a part. It says false for one that arrived before.
func (p *Package) Take(part Part) (bool, error) {
	end := part.Offset + int64(len(part.Data))
	switch {
	case end <= p.Received:
		return false, nil
	case part.Offset != p.Received:
		return false, errx.Conflict("the package continues at another place").WithDetail("received", p.Received)
	case end > p.Size:
		return false, errx.Validation("the package is larger than what was announced")
	}
	p.Received = end
	return true, nil
}

// NotFound is the answer for a package or a setup the caller cannot see.
func NotFound() error { return errx.NotFound("bot package not found") }

// Secret is a value that is never shown again, and who wrote it.
type Secret struct {
	Value string
	By    identity.UserID
}

// Setup is the package a bot has and what the person in charge chose. What they
// did not choose follows the package, also when another version comes.
type Setup struct {
	Tenant        identity.TenantID
	Program       identity.ProgramID
	Package       identity.BotPackageID
	Manifest      Manifest
	Values        map[string]string // by setting
	Secrets       map[string]Secret // by setting
	Conversations int               // zero follows the package
	Environments  int               // zero follows the package
	WhileWorking  WhileWorking      // empty follows the package
	TurnMinutes   int               // zero follows the package
	BotCanAsk     *bool             // for a turn; nil follows the package
	Published     map[string]bool   // the public pages that the person turned on
	Revision      int64             // grows with every change
	UpdatedAt     time.Time
}

// Configure is what the person in charge changes. What is not in it stays.
type Configure struct {
	// Values are by setting; nil goes back to what the package says.
	Values map[string]*string
	// Conversations and Environments go back to the package with zero.
	Conversations *int
	Environments  *int
	// WhileWorking goes back to the package when it is empty.
	WhileWorking *WhileWorking
	// TurnMinutes goes back to the package with zero.
	TurnMinutes *int
	BotCanAsk   *bool
	// Published turns public pages on or off.
	Published map[string]bool
}

// Validate implements the input contract. The rest depends on the package.
func (c Configure) Validate() error {
	if len(c.Values) > setting.MaxSpecs || len(c.Published) > MaxPages {
		return errx.Validation("too many settings")
	}
	if c.WhileWorking != nil && !c.WhileWorking.known() {
		return errx.Validation("what it does while it works is steer or queue").WithDetail("field", "while_working")
	}
	return nil
}

// Setting returns one of the package by its id.
func (m Manifest) Setting(id string) (Setting, bool) {
	i := slices.IndexFunc(m.Settings, func(s Setting) bool { return s.ID == id })
	if i < 0 {
		return Setting{}, false
	}
	return m.Settings[i], true
}

// Install returns s with another version of the package. What was chosen stays
// where it still fits.
func (s Setup) Install(id identity.BotPackageID, m Manifest, at time.Time) Setup {
	values, secrets := map[string]string{}, map[string]Secret{}
	for _, x := range m.Settings {
		if x.Type == setting.Secret {
			if kept, ok := s.Secrets[x.ID]; ok {
				secrets[x.ID] = kept
			}
		} else if kept, ok := s.Values[x.ID]; ok {
			if v, err := x.Check(kept); err == nil {
				values[x.ID] = v
			}
		}
	}
	published := map[string]bool{}
	for _, p := range m.Pages {
		if p.Access == AccessPublic && s.Published[p.ID] {
			published[p.ID] = true
		}
	}
	s.Package, s.Manifest, s.Values, s.Secrets, s.Published = id, m, values, secrets, published
	s.Conversations = min(s.Conversations, m.Scale.Conversations.Max)
	s.Environments = min(s.Environments, m.Scale.Environments.Max)
	if _, ok := m.Turns(); !ok {
		s.TurnMinutes, s.BotCanAsk = 0, nil
	}
	s.Revision, s.UpdatedAt = s.Revision+1, at
	return s
}

// Configure returns s with what by changed, and the names of what did.
func (s Setup) Configure(by identity.UserID, c Configure, at time.Time) (Setup, []string, error) {
	values, secrets, changed := maps.Clone(s.Values), maps.Clone(s.Secrets), []string{}
	for _, id := range slices.Sorted(maps.Keys(c.Values)) {
		x, ok := s.Manifest.Setting(id)
		if !ok {
			return s, nil, errx.Validation("there is no setting "+strconv.Quote(id)).WithDetail("field", id)
		}
		v, chosen, err := x.Take(c.Values[id])
		if err != nil {
			return s, nil, err
		}
		if !chosen {
			_, had := values[id]
			_, hid := secrets[id]
			delete(values, id)
			delete(secrets, id)
			if had || hid {
				changed = append(changed, id)
			}
			continue
		}
		if x.Type == setting.Secret {
			secrets[id] = Secret{Value: v, By: by}
		} else if was, had := values[id]; had && was == v {
			continue
		} else {
			values[id] = v
		}
		changed = append(changed, id)
	}
	for _, n := range []struct {
		name  string
		to    *int
		has   *int
		limit Range
	}{
		{"conversations", c.Conversations, &s.Conversations, s.Manifest.Scale.Conversations},
		{"environments", c.Environments, &s.Environments, s.Manifest.Scale.Environments},
	} {
		if n.to == nil || *n.to == *n.has {
			continue
		}
		if *n.to < 0 || *n.to > n.limit.Max {
			return s, nil, errx.Validation(n.name+" goes from 1 to "+strconv.Itoa(n.limit.Max)).WithDetail("field", n.name)
		}
		*n.has = *n.to
		changed = append(changed, n.name)
	}
	if c.WhileWorking != nil && *c.WhileWorking != s.WhileWorking {
		s.WhileWorking = *c.WhileWorking
		changed = append(changed, "while_working")
	}
	published := maps.Clone(s.Published)
	if published == nil {
		published = map[string]bool{}
	}
	for _, id := range slices.Sorted(maps.Keys(c.Published)) {
		if p, ok := s.Manifest.Page(id); !ok || p.Access != AccessPublic {
			return s, nil, errx.Validation("there is no public page "+strconv.Quote(id)).WithDetail("field", id)
		}
		if published[id] == c.Published[id] {
			continue
		}
		if delete(published, id); c.Published[id] {
			published[id] = true
		}
		changed = append(changed, id)
	}
	if len(changed) > 0 {
		s.Values, s.Secrets, s.Published, s.Revision, s.UpdatedAt = values, secrets, published, s.Revision+1, at
	}
	turns, err := s.chooseTurns(c)
	if err != nil {
		return s, nil, err
	}
	if len(turns) > 0 {
		s.UpdatedAt = at
	}
	return s, append(changed, turns...), nil
}

// chooseTurns keeps what c says of the turns. Ahoy applies it, so the bot does
// not start again for it.
func (s *Setup) chooseTurns(c Configure) ([]string, error) {
	if c.TurnMinutes == nil && c.BotCanAsk == nil {
		return nil, nil
	}
	if _, ok := s.Manifest.Turns(); !ok {
		return nil, errx.Validation("this bot has no page that is used by turns").WithDetail("field", "turn_minutes")
	}
	var changed []string
	if n := c.TurnMinutes; n != nil && *n != s.TurnMinutes {
		if *n != 0 && (*n < MinTurnMinutes || *n > MaxTurnMinutes) {
			return nil, errx.Validation("a turn lasts from "+strconv.Itoa(MinTurnMinutes)+" to "+strconv.Itoa(MaxTurnMinutes)+" minutes").WithDetail("field", "turn_minutes")
		}
		s.TurnMinutes = *n
		changed = append(changed, "turn_minutes")
	}
	if may := c.BotCanAsk; may != nil && (s.BotCanAsk == nil || *s.BotCanAsk != *may) {
		s.BotCanAsk = may
		changed = append(changed, "bot_can_ask")
	}
	return changed, nil
}

// Turns is how the turns of the bot are, and false when it has none.
func (s Setup) Turns() (Turns, bool) {
	t, ok := s.Manifest.Turns()
	if !ok {
		return t, false
	}
	t.Minutes = cmp.Or(s.TurnMinutes, t.Minutes)
	if s.BotCanAsk != nil {
		t.BotCanAsk = *s.BotCanAsk
	}
	return t, true
}

// Value is what the bot gets for a setting, a secret too.
func (s Setup) Value(x Setting) string {
	if x.Type == setting.Secret {
		return s.Secrets[x.ID].Value
	}
	if v, ok := s.Values[x.ID]; ok {
		return v
	}
	return string(x.Default)
}

// Missing are the settings the bot needs and has no value for. One that is not
// shown is not needed.
func (s Setup) Missing() []string {
	specs := make([]setting.Spec, len(s.Manifest.Settings))
	for i, x := range s.Manifest.Settings {
		specs[i] = x.Spec
	}
	hidden := setting.Hidden(specs, func(x setting.Spec) string { return s.Value(Setting{Spec: x}) })
	out := []string{}
	for _, x := range s.Manifest.Settings {
		if x.Required && s.Value(x) == "" && !hidden[x.ID] {
			out = append(out, x.ID)
		}
	}
	return out
}

// While is what the bot does with what is said while it works.
func (s Setup) While() WhileWorking {
	return cmp.Or(s.WhileWorking, s.Manifest.WhileWorking, WhileSteer)
}

// AtOnce is how many conversations each environment has, and how many
// environments there are.
func (s Setup) AtOnce() (conversations, environments int) {
	conversations, environments = s.Conversations, s.Environments
	if conversations == 0 {
		conversations = s.Manifest.Scale.Conversations.Default
	}
	if environments == 0 {
		environments = s.Manifest.Scale.Environments.Default
	}
	return conversations, environments
}
