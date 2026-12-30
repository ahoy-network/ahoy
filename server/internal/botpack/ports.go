package botpack

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Commands change packages and what is chosen for them.
type Commands interface {
	// Start announces a package. Another one of by that was never installed is
	// thrown away.
	Start(ctx context.Context, tenant identity.TenantID, by identity.UserID, input Upload) (Package, error)
	// Append adds the next part. With the last one the package is read: when
	// something is wrong with it, it is thrown away and the error says what.
	Append(ctx context.Context, tenant identity.TenantID, by identity.UserID, id identity.BotPackageID, input Part) (Package, error)
	// Take brings a connector of the catalog, as if by had uploaded its zip.
	Take(ctx context.Context, tenant identity.TenantID, by identity.UserID, known string) (Package, error)
	// Install puts a package of owner in a bot of theirs, in place of the one
	// it had. What was chosen stays where it still fits.
	Install(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID, id identity.BotPackageID) (Setup, error)
	// Configure changes what the person in charge chose.
	Configure(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID, input Configure) (Setup, error)

	// ForgetBot deletes what a deleted bot had.
	ForgetBot(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) error
	// ForgetGone does it for every program that is not there any more. Those of a
	// deleted room go without anyone naming them.
	ForgetGone(ctx context.Context, tenant identity.TenantID) error
	// ForgetSecrets deletes the secrets that from wrote in a bot that went to
	// someone else. Those of its new owner stay.
	ForgetSecrets(ctx context.Context, tenant identity.TenantID, from identity.UserID, workspace identity.ProgramID) error
}

// Queries read what a bot has.
type Queries interface {
	// Get is NotFound for a bot without a package, and to anyone but its owner.
	Get(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID) (Setup, error)
	// Manifest returns the bot.yaml that a bot was uploaded with, for whom Get
	// answers. What was chosen later is not in it.
	Manifest(ctx context.Context, tenant identity.TenantID, owner identity.UserID, workspace identity.ProgramID) (string, error)

	// What follows is for what runs the bots, which acts for nobody.

	// TenantOf returns where a bot with a package is, for who only knows the bot
	// by the address of a page.
	TenantOf(ctx context.Context, workspace identity.ProgramID) (identity.TenantID, error)
	// Of returns the setup of a bot, its secrets too.
	Of(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (Setup, error)
	// Revisions returns the revision of every setup of the tenant.
	Revisions(ctx context.Context, tenant identity.TenantID) (map[identity.ProgramID]int64, error)
	// Content returns the zip of a package installed in that bot.
	Content(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID, id identity.BotPackageID) ([]byte, error)
}

// Programs says what the ids of packages are of. Bots and connectors belong to
// other domains, which know who is in charge of each and whether it is there.
type Programs interface {
	// Get is NotFound for a program that is not there, and to anyone who is not
	// in charge of it now.
	Get(ctx context.Context, tenant identity.TenantID, user identity.UserID, id identity.ProgramID) (Program, error)
	// Look has an entry for each id: Gone for one that nobody has.
	Look(ctx context.Context, tenant identity.TenantID, ids []identity.ProgramID) (map[identity.ProgramID]Program, error)
}

// Repository persists packages and setups. Another tenant's are NotFound.
type Repository interface {
	Create(ctx context.Context, p Package) error
	// Lock returns a package and holds it until the transaction ends.
	Lock(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID) (Package, error)
	// AddPart stores a piece, and Update how much there is and what it declares.
	AddPart(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID, part Part) error
	Update(ctx context.Context, p Package) error
	Content(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID) ([]byte, error)
	Delete(ctx context.Context, tenant identity.TenantID, id identity.BotPackageID) error
	// DropUnused deletes the packages of by that were never installed.
	DropUnused(ctx context.Context, tenant identity.TenantID, by identity.UserID) error

	// Setup returns a secret that can no longer be opened as one never written.
	Setup(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (Setup, error)
	// LockSetup is Setup, and holds that of the bot until the transaction ends,
	// also when it has none.
	LockSetup(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) (Setup, error)
	SaveSetup(ctx context.Context, s Setup) error
	Revisions(ctx context.Context, tenant identity.TenantID) (map[identity.ProgramID]int64, error)
	// ForgetSetup deletes it, with its package.
	ForgetSetup(ctx context.Context, tenant identity.TenantID, workspace identity.ProgramID) error
}

// Finder finds the tenant of a bot, which the address of a page does not say.
type Finder interface {
	// FindTenant returns NotFound for a bot without a package.
	FindTenant(ctx context.Context, workspace identity.ProgramID) (identity.TenantID, error)
}

// Store is both.
type Store interface {
	Repository
	Finder
}
