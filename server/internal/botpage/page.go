// Package botpage is the BotPages domain: who gets into the pages that a bot
// has on the web. A page is a port of an environment of the bot, with an
// address of its own.
package botpage

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/panel"
)

const (
	// PassLasts is how long the person in charge has to get in once Ahoy sends
	// them to the page.
	PassLasts = time.Minute
	// VisitLasts is how long they stay without opening it from Ahoy again.
	VisitLasts = 12 * time.Hour
	// ViewLasts is how long a panel may say who looks at it without asking Ahoy
	// again. Whether they still see it is decided on every request.
	ViewLasts = 5 * time.Minute
)

// EnterPath is where a page takes a pass, in the field "pass" of a form. It is
// not in the address, which stays in histories and logs.
const EnterPath = "/.ahoy/enter"

// CertificatePath is where a proxy that asks for a certificate for each page
// finds out whether a name, in "domain", is of one. No page has it.
const CertificatePath = "/.ahoy/certificate"

// PanelScript is the script of Ahoy that a panel loads to know who looks at it.
const PanelScript = "/.ahoy/panel.js"

// Page is one that is on.
type Page struct {
	botpack.PlacePage
	Tenant identity.TenantID
	Port   int
	Path   string // where it begins
	// Public is that anyone with the address gets in, and the bot decides.
	Public bool
	// Channel is that it is a panel. The page itself is the same for anyone who
	// has its address, and says nothing of anybody; what it asks its connector
	// carries who looks.
	Channel bool
	// Beside is that Ahoy may show it beside the conversation with its bot. It
	// is still only for the person in charge.
	Beside bool
}

// Seen is a panel for someone who sees it.
type Seen struct {
	Address string // where it begins
	Token   string // what the panel shows to say who looks
	Viewer  panel.Viewer
}

// NotFound is the answer for a page that is not there, that is off, or that the
// caller may not know of.
func NotFound() error { return errx.NotFound("page not found") }

// ErrClosed is the answer to whoever is not in charge of the bot now.
func ErrClosed() error {
	return errx.Forbidden("this page opens from Ahoy, for who is in charge of it")
}
