package person

import (
	"strings"
	"time"
	"unicode"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// Limits of a profile, in characters.
const (
	MaxNameLen     = 80
	MaxTitleLen    = 80
	MaxStatusLen   = 100
	MaxLocationLen = 80
	MaxAboutLen    = 500
)

// Profile is what a person says of themselves to the team. All but the name
// may be empty.
type Profile struct {
	Name     string
	Title    string // what they do
	Status   string // what they are up to
	Location string
	Timezone string // an IANA name, like America/Lima
	About    string
}

// Trimmed is the profile without spaces around each field.
func (p Profile) Trimmed() Profile {
	return Profile{
		Name: strings.TrimSpace(p.Name), Title: strings.TrimSpace(p.Title), Status: strings.TrimSpace(p.Status),
		Location: strings.TrimSpace(p.Location), Timezone: strings.TrimSpace(p.Timezone), About: strings.TrimSpace(p.About),
	}
}

// hidden reports whether r shows nothing or turns the text around, which would
// let a name pass for another. The joiners stay: emoji and some scripts use them.
func hidden(r rune) bool {
	const nonJoiner, joiner = '\u200c', '\u200d'
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != nonJoiner && r != joiner
}

// Validate checks the input.
func (p Profile) Validate() error {
	p = p.Trimmed()
	if p.Name == "" {
		return errx.Validation("name is required").WithDetail("field", "name")
	}
	for _, f := range []struct {
		field, text string
		limit       int
		lines       bool
	}{
		{"name", p.Name, MaxNameLen, false},
		{"title", p.Title, MaxTitleLen, false},
		{"status", p.Status, MaxStatusLen, false},
		{"location", p.Location, MaxLocationLen, false},
		{"about", p.About, MaxAboutLen, true},
	} {
		if len([]rune(f.text)) > f.limit {
			return errx.Validation(f.field+" is too long").WithDetail("field", f.field)
		}
		if strings.ContainsFunc(f.text, func(r rune) bool { return hidden(r) && (!f.lines || r != '\n') }) {
			return errx.Validation(f.field+" has characters that cannot be shown").WithDetail("field", f.field)
		}
	}
	// "Local" is the zone of the server, whichever that is.
	if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "Local" {
		return errx.Validation("timezone must be a name like America/Lima").WithDetail("field", "timezone")
	}
	return nil
}

// With is the person with that profile, and the fields that changed.
func (p Person) With(profile Profile) (merged Person, changed []string) {
	merged = p
	merged.Profile = profile.Trimmed()
	for _, f := range []struct{ field, was, is string }{
		{"name", p.Name, merged.Name},
		{"title", p.Title, merged.Title},
		{"status", p.Status, merged.Status},
		{"location", p.Location, merged.Location},
		{"timezone", p.Timezone, merged.Timezone},
		{"about", p.About, merged.About},
	} {
		if f.was != f.is {
			changed = append(changed, f.field)
		}
	}
	if merged.Name != p.Name {
		merged.NameChosen = true
	}
	return merged, changed
}
