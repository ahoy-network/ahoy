// Package botpage is the BotPages domain: who gets into the pages that a bot
// has on the web. A page is a port of an environment of the bot, with an
// address of its own.
package botpage

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

const (
	// PassLasts is how long the person in charge has to get in once Ahoy sends
	// them to the page.
	PassLasts = time.Minute
	// VisitLasts is how long they stay without opening it from Ahoy again.
	VisitLasts = 12 * time.Hour
)

// EnterPath is where a page takes a pass, in the field "pass" of a form. It is
// not in the address, which stays in histories and logs.
const EnterPath = "/.ahoy/enter"

// CertificatePath is where a proxy that asks for a certificate for each page
// finds out whether a name, in "domain", is of one. No page has it.
const CertificatePath = "/.ahoy/certificate"

// Page is one that is on.
type Page struct {
	botpack.PlacePage
	Tenant identity.TenantID
	Port   int
	Path   string // where it begins
	// Public is that anyone with the address gets in, and the bot decides.
	Public bool
}

// NotFound is the answer for a page that is not there, that is off, or that the
// caller may not know of.
func NotFound() error { return errx.NotFound("page not found") }

// ErrClosed is the answer to whoever is not in charge of the bot now.
func ErrClosed() error {
	return errx.Forbidden("this page opens from Ahoy, for who is in charge of the bot")
}
