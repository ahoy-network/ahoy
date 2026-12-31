package bottooltest

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
)

// Doors is a bottool.Doors for tests: the realms by the address of their tool.
// Without one, nobody signs in to a tool.
type Doors struct {
	Realms map[string]bottool.Realm
	Lasts  time.Duration // each access
	Now    func() time.Time

	// Holds makes each renewal wait, once it is taken, until it is closed.
	Holds chan struct{}

	mu    sync.Mutex
	fails error // the next renewals
	given int
	Seen  []string // what was asked
}

var _ bottool.Doors = (*Doors)(nil)

// Fail makes the renewals fail with err, or work again with nil.
func (d *Doors) Fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fails = err
}

// Find implements bottool.Doors.
func (d *Doors) Find(_ context.Context, address string) (bottool.Realm, error) {
	if r, ok := d.Realms[address]; ok {
		return r, nil
	}
	return bottool.Realm{}, bottool.ErrNoSignIn
}

// Introduce implements bottool.Doors.
func (d *Doors) Introduce(_ context.Context, r bottool.Realm, redirect string) (bottool.App, error) {
	d.saw("introduce " + redirect)
	return bottool.App{Issuer: r.Issuer, ID: "ahoy-there"}, nil
}

// Enter implements bottool.Doors.
func (d *Doors) Enter(_ context.Context, a bottool.Attempt, code, _ string) (bottool.Grant, error) {
	d.saw("enter " + code)
	if code == "bad" {
		return bottool.Grant{}, bottool.ErrOver
	}
	return d.give(bottool.Grant{Token: a.Token, Resource: a.Resource, App: a.App}), nil
}

// Renew implements bottool.Doors.
func (d *Doors) Renew(ctx context.Context, g bottool.Grant) (bottool.Grant, error) {
	d.saw("renew " + g.Refresh)
	if d.Holds != nil {
		<-d.Holds
	}
	if err := ctx.Err(); err != nil {
		return g, err
	}
	d.mu.Lock()
	err := d.fails
	d.mu.Unlock()
	if err != nil {
		return g, err
	}
	return d.give(g), nil
}

// Asked returns what was asked since the last time.
func (d *Doors) Asked() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.Seen
	d.Seen = nil
	return out
}

func (d *Doors) saw(what string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Seen = append(d.Seen, what)
}

func (d *Doors) give(g bottool.Grant) bottool.Grant {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.given++
	g.Access, g.Refresh = fmt.Sprintf("access-%d", d.given), fmt.Sprintf("refresh-%d", d.given)
	return g.Lasting(d.Now(), d.Lasts)
}
