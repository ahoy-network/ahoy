package picture

import (
	"regexp"
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Mascot is what an agent may have in the place of a picture: the web draws it
// from these names. One that the web does not know is drawn as another.
type Mascot struct {
	Character string
	Color     string
	Eyes      string
	Extra     string // what it wears
}

// MascotType is the content type of a stored mascot, which is no image.
const MascotType = "text/x-ahoy-mascot"

var partName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const maxPartName = 40

// Validate implements the validation of an input.
func (m Mascot) Validate() error {
	for _, part := range []struct{ field, name string }{
		{"character", m.Character}, {"color", m.Color}, {"eyes", m.Eyes}, {"extra", m.Extra},
	} {
		if len(part.name) > maxPartName || !partName.MatchString(part.name) {
			return errx.Validation(part.field+" must be the name of a part of a mascot").WithDetail("field", part.field)
		}
	}
	return nil
}

// For is the mascot as the picture of an agent.
func (m Mascot) For(tenant identity.TenantID, workspace identity.WorkspaceID, at time.Time) Picture {
	data := []byte(strings.Join([]string{m.Character, m.Color, m.Eyes, m.Extra}, "/"))
	return Picture{
		Tenant: tenant, Info: Info{Subject: OfAgent(workspace), Version: VersionOf(data), Mascot: m},
		ContentType: MascotType, Data: data, UpdatedAt: at,
	}
}

// ParseMascot reads the content of a stored one.
func ParseMascot(data string) Mascot {
	parts := strings.Split(data, "/")
	if len(parts) != 4 {
		return Mascot{}
	}
	return Mascot{Character: parts[0], Color: parts[1], Eyes: parts[2], Extra: parts[3]}
}
