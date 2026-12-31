// Package appearance is how Ahoy looks for a person, in every team of theirs
// and on every device. Whether it is light or dark is of each device, and the
// server does not know it.
package appearance

import (
	"regexp"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// Appearance is what a person chose.
type Appearance struct {
	// Theme names one of those that the web has. Empty is that of Ahoy, and so
	// is one that the web does not know.
	Theme string
}

var themeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const maxThemeName = 40

// Validate implements the validation of an input.
func (a Appearance) Validate() error {
	if a.Theme != "" && (len(a.Theme) > maxThemeName || !themeName.MatchString(a.Theme)) {
		return errx.Validation("theme must be the name of a theme").WithDetail("field", "theme")
	}
	return nil
}
