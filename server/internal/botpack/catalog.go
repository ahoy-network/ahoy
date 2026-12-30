package botpack

import (
	"embed"
	"sync"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// The zips of the folders of connectors/, which are outside of this module. A
// test says when one is behind its folder, and makes it again with -update.
//
//go:embed catalog/*.zip
var catalogFiles embed.FS

// Known is a connector with code that comes with Ahoy.
type Known struct {
	ID string // the name of its folder in connectors/
	// Example is that it is there to be read and changed.
	Example  bool
	Manifest Manifest
	Content  []byte // its zip
}

// Catalog returns the connectors that come with Ahoy, in the order in which they
// are shown. A test reads them all.
var Catalog = sync.OnceValue(func() []Known {
	out := []Known{{ID: "whatsapp"}, {ID: "bookings", Example: true}}
	for i := range out {
		k := &out[i]
		var err error
		if k.Content, err = catalogFiles.ReadFile("catalog/" + k.ID + ".zip"); err != nil {
			panic(err)
		}
		if k.Manifest, err = Read(k.Content); err != nil {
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
	return Known{}, errx.NotFound("there is no such connector in the catalog")
}
