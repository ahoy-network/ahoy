package cli

import "testing"

// A program starts again when the shape of a tool changes, and an access that
// is renewed changes none.
func TestARenewedAccessKeepsTheShape(t *testing.T) {
	g := &gadget{lent: lent{At: "1", Fresh: "a"}, listed: true, fresh: make(chan struct{})}
	before, _ := g.shape()
	_, _, renewed := g.access()
	g.renew(lent{At: "1", Fresh: "b", Headers: map[string]string{"Authorization": "Bearer b"}})
	after, _ := g.shape()
	headers, used, _ := g.access()
	if after != before || used != "b" || headers["Authorization"] != "Bearer b" {
		t.Errorf("it is %q after %q, with %v of %q", after, before, headers, used)
	}
	select {
	case <-renewed:
	default:
		t.Error("whoever waits for it is not told")
	}
}
