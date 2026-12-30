package notice

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

// Configuration is what an app lets an administrator of the team configure, and
// what they chose. It has no revision for one that never declared anything.
type Configuration struct {
	Specs    []setting.Spec
	Chosen   map[string]string // by setting, the secrets too
	Problems map[string]string // by setting: why the app cannot use what it has
	Revision int64             // grows with every change of what the app gets
	Taken    int64             // the last revision that the app said it has
	At       time.Time         // of the revision
	SeenAt   *time.Time        // when the app last asked for it
}

// ConfigurationView is what an administrator sees, who is never shown a secret.
type ConfigurationView struct {
	Configuration
	// Connected says that the app is there to take a change.
	Connected bool
}

// Readiness is whether an app has what it needs of its settings.
type Readiness string

// Readiness of an app; empty for one with nothing to configure.
const (
	SettingsReady     Readiness = "ready"
	SettingsAttention Readiness = "attention"
)

// ErrNoSettings is the answer for a connector that declared none.
func ErrNoSettings() error {
	return errx.Business("this connector has not declared any settings")
}

// ReadSpecs returns what an app declares as it is used, or what is wrong.
func ReadSpecs(specs []setting.Spec) ([]setting.Spec, error) {
	out := slices.Clone(specs)
	all := make([]*setting.Spec, len(out))
	for i := range out {
		all[i] = &out[i]
	}
	if err := setting.Read(all); err != nil {
		return nil, errx.Validation(err.Error()).WithDetail("field", "settings")
	}
	return out, nil
}

func (c Configuration) spec(id string) (setting.Spec, bool) {
	i := slices.IndexFunc(c.Specs, func(s setting.Spec) bool { return s.ID == id })
	if i < 0 {
		return setting.Spec{}, false
	}
	return c.Specs[i], true
}

// Declare returns c with other specs, from ReadSpecs, and whether that changes
// anything. What was chosen stays where it still fits. A secret never becomes
// something that is shown.
func (c Configuration) Declare(specs []setting.Spec, at time.Time) (Configuration, bool) {
	if c.Revision > 0 && sameSpecs(c.Specs, specs) {
		return c, false
	}
	chosen := map[string]string{}
	for _, s := range specs {
		was, declared := c.spec(s.ID)
		kept, ok := c.Chosen[s.ID]
		if !ok || !declared || (was.Type == setting.Secret) != (s.Type == setting.Secret) {
			continue
		}
		if value, err := s.Check(kept); err == nil {
			chosen[s.ID] = value
		}
	}
	return Configuration{Specs: specs, Chosen: chosen, Revision: c.Revision + 1, Taken: c.Taken, At: at, SeenAt: c.SeenAt}, true
}

func sameSpecs(a, b []setting.Spec) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && len(a) == len(b) && (len(a) == 0 || bytes.Equal(x, y))
}

// Choose returns c with those values, and whether that changes anything. What
// is not in them stays, and nil goes back to the default.
func (c Configuration) Choose(values map[string]*string, at time.Time) (Configuration, bool, error) {
	chosen := map[string]string{}
	maps.Copy(chosen, c.Chosen)
	for _, id := range slices.Sorted(maps.Keys(values)) {
		s, ok := c.spec(id)
		if !ok {
			return c, false, errx.Validation("this connector has no setting "+strconv.Quote(id)).WithDetail("field", id)
		}
		value, given, err := s.Take(values[id])
		if err != nil {
			return c, false, err
		}
		if delete(chosen, id); given {
			chosen[id] = value
		}
	}
	if maps.Equal(chosen, c.Chosen) {
		return c, false, nil
	}
	c.Chosen, c.Problems, c.Revision, c.At = chosen, nil, c.Revision+1, at
	return c, true, nil
}

// Complain returns c with what the app says of the values it has, in place of
// what it said before.
func (c Configuration) Complain(problems map[string]string) (Configuration, error) {
	said := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(problems)) {
		if _, ok := c.spec(id); !ok {
			return c, errx.Validation("there is no setting "+strconv.Quote(id)).WithDetail("field", "problems")
		}
		text := word(problems[id])
		if text == "" || len([]rune(text)) > maxNoteSize {
			return c, errx.Validation("a problem has between 1 and 300 characters").WithDetail("field", "problems")
		}
		said[id] = text
	}
	c.Problems = said
	return c, nil
}

// Value is what the app gets for s.
func (c Configuration) Value(s setting.Spec) string {
	if v, ok := c.Chosen[s.ID]; ok {
		return v
	}
	return string(s.Default)
}

// Values are all of them, by setting: an empty text where there is none.
func (c Configuration) Values() map[string]string {
	out := make(map[string]string, len(c.Specs))
	for _, s := range c.Specs {
		out[s.ID] = c.Value(s)
	}
	return out
}

// Lacks says that the app needs s and it has no value. One that is not shown is
// not needed.
func (c Configuration) Lacks(s setting.Spec) bool {
	return s.Required && c.Value(s) == "" && !setting.Hidden(c.Specs, c.Value)[s.ID]
}

// Readiness says whether someone has to look at the settings.
func (c Configuration) Readiness() Readiness {
	switch {
	case len(c.Specs) == 0:
		return ""
	case len(c.Problems) > 0, slices.ContainsFunc(c.Specs, c.Lacks):
		return SettingsAttention
	}
	return SettingsReady
}
