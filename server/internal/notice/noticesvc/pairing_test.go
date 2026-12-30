package noticesvc_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/query"
)

func (w *world) pairing(app notice.Source) notice.PairingView {
	w.t.Helper()
	got, err := w.svc.WantPairing(ctx, w.tenant, w.ann, w.room, app.ID)
	w.ok(err)
	return got
}

func (w *world) pair(app notice.Source, p notice.Pair) bool {
	w.t.Helper()
	wanted, err := w.svc.Pair(ctx, app, p)
	w.ok(err)
	return wanted
}

func (w *world) listed(app notice.Source) notice.View {
	w.t.Helper()
	page, err := w.svc.List(ctx, w.tenant, w.ann, w.room, query.Pagination{})
	w.ok(err)
	i := slices.IndexFunc(page.Items, func(v notice.View) bool { return v.ID == app.ID })
	return page.Items[i]
}

func TestAPhoneIsLinkedFromTheChannel(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	if _, err := w.svc.WantPairing(ctx, w.tenant, w.ann, w.room, app.ID); code(err) != "BUSINESS" {
		t.Fatalf("it has nothing to link: %v", err)
	}
	w.events.Reset()
	if w.pair(app, notice.Pair{State: notice.PairingNeeded}) {
		t.Fatal("nobody looks yet")
	}
	if wanted, err := w.svc.PairingWanted(ctx, app, time.Millisecond); err != nil || wanted {
		t.Fatalf("got %v %v", wanted, err)
	}
	if got := w.pairing(app); got.State != notice.PairingNeeded || !got.Connected || got.Code != "" {
		t.Fatalf("got %+v", got)
	}
	if wanted, err := w.svc.PairingWanted(ctx, app, time.Millisecond); err != nil || !wanted {
		t.Fatalf("somebody looks: %v %v", wanted, err)
	}

	scan := notice.Pair{State: notice.PairingCode, Code: "2@abc", For: 20 * time.Second, How: "Linked devices"}
	if !w.pair(app, scan) {
		t.Fatal("somebody still looks")
	}
	if got := w.pairing(app); got.Code != "2@abc" || got.How != "Linked devices" {
		t.Fatalf("got %+v", got)
	}
	if got := w.listed(app); got.Pairing.State != notice.PairingCode || got.Pairing.Code != "" {
		t.Fatalf("the list has no code: %+v", got.Pairing)
	}
	w.now = w.now.Add(20 * time.Second)
	if got := w.pairing(app); got.State != notice.PairingNeeded || got.Code != "" {
		t.Fatalf("an old code is not shown: %+v", got)
	}
	w.now = w.now.Add(notice.WantedFor)
	if w.pair(app, scan) {
		t.Fatal("nobody looks any more")
	}
	if len(w.events.Types()) != 0 {
		t.Fatalf("got %v", w.events.Types())
	}

	w.pairing(app)
	if w.pair(app, notice.Pair{State: notice.PairingDone, Account: "+51 999"}) {
		t.Fatal("it is linked: no code is needed")
	}
	w.pair(app, notice.Pair{State: notice.PairingDone, Account: "+51 999"})
	if got := w.pairing(app); got.State != notice.PairingDone || got.Account != "+51 999" || got.Code != "" {
		t.Fatalf("got %+v", got)
	}
	w.pair(app, notice.Pair{State: notice.PairingNeeded, Problem: "the phone took it out"})
	if got := w.listed(app).Pairing; got.State != notice.PairingNeeded || got.Problem == "" || got.Account != "" {
		t.Fatalf("got %+v", got)
	}
	if got := w.events.Types(); !slices.Equal(got, []string{notice.EventSourcePaired, notice.EventSourcePaired}) {
		t.Fatalf("got %v", got)
	}
	w.now = w.now.Add(time.Hour)
	if w.pairing(app).Connected {
		t.Fatal("the connector is gone")
	}
}

func TestOnlyWhoManagesTheChannelSeesTheCode(t *testing.T) {
	w := newWorld(t)
	app := w.app("WhatsApp")
	w.pair(app, notice.Pair{State: notice.PairingCode, Code: "2@abc", For: time.Minute})
	if _, err := w.svc.WantPairing(ctx, w.tenant, w.bob, w.room, app.ID); code(err) != "FORBIDDEN" {
		t.Fatalf("got %v", err)
	}
	if wanted, err := w.svc.PairingWanted(ctx, app, time.Millisecond); err != nil || wanted {
		t.Fatalf("got %v %v", wanted, err)
	}
	w.ok(w.svc.Remove(ctx, w.tenant, w.ann, w.room, app.ID))
	if _, err := w.svc.Pair(ctx, app, notice.Pair{State: notice.PairingNeeded}); err == nil {
		t.Fatal("it was removed")
	}
}

func TestWhatAConnectorSaysOfItsAccount(t *testing.T) {
	long := strings.Repeat("x", 1001)
	for name, bad := range map[string]notice.Pair{
		"no state":            {},
		"no code":             {State: notice.PairingCode, For: time.Second},
		"a long code":         {State: notice.PairingCode, Code: long, For: time.Second},
		"no time":             {State: notice.PairingCode, Code: "a"},
		"too much time":       {State: notice.PairingCode, Code: "a", For: time.Hour},
		"a code once linked":  {State: notice.PairingDone, Code: "a"},
		"an account too soon": {State: notice.PairingNeeded, Account: "a"},
		"a long account":      {State: notice.PairingDone, Account: long},
		"a problem, linked":   {State: notice.PairingDone, Problem: "a"},
		"a long problem":      {State: notice.PairingNeeded, Problem: long},
	} {
		if err := bad.Validate(); code(err) != "VALIDATION" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
