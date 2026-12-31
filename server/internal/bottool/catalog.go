package bottool

import (
	"embed"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// What comes with Ahoy, each in a server.json like any other.
//
//go:embed catalog/*.json
var catalogFiles embed.FS

// Known is a tool that comes with Ahoy.
type Known struct {
	ID string // the name of its file
	Offer
	SignIn SignIn // how it was when this was written, for when it does not answer
}

// Catalog returns them in the order in which they are shown. A test reads them
// all.
var Catalog = sync.OnceValue(func() []Known {
	out := []Known{
		{ID: "github", SignIn: SignInApp}, {ID: "notion", SignIn: SignInOpen}, {ID: "linear", SignIn: SignInOpen}, {ID: "atlassian", SignIn: SignInOpen},
		{ID: "sentry", SignIn: SignInOpen}, {ID: "hubspot", SignIn: SignInApp}, {ID: "stripe", SignIn: SignInOpen},
		{ID: "context7", SignIn: SignInOpen}, {ID: "deepwiki"}, {ID: "huggingface", SignIn: SignInOpen},
	}
	for i := range out {
		k := &out[i]
		raw, err := catalogFiles.ReadFile("catalog/" + k.ID + ".json")
		if err != nil {
			panic(err)
		}
		if k.Offer, err = Read(string(raw)); err != nil {
			panic(k.ID + ": " + err.Error())
		}
	}
	return out
})

// KnownBy returns the one with that id.
func KnownBy(id string) (Known, error) {
	for _, k := range Catalog() {
		if k.ID == id {
			return k, nil
		}
	}
	return Known{}, errx.NotFound("there is no such tool in the catalog")
}
