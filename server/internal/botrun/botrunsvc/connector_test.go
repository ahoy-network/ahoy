package botrunsvc_test

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
)

// connector is one of ann, with its code in place.
func (w *world) connector() identity.ProgramID {
	w.t.Helper()
	app := notice.Source{ID: identity.NewNoticeSourceID(), Tenant: w.tenant, Kind: notice.KindApp, Name: "Bookings", CreatedBy: w.ann}
	w.connectors.All = append(w.connectors.All, app)
	var raw bytes.Buffer
	z := zip.NewWriter(&raw)
	for name, body := range map[string]string{"connector.yaml": "{version: 1, name: Bookings}", "Dockerfile": "FROM scratch"} {
		out, err := z.Create(name)
		w.ok(err)
		_, err = out.Write([]byte(body))
		w.ok(err)
	}
	w.ok(z.Close())
	p, err := w.packs.Start(w.ctx, w.tenant, w.ann, botpack.Upload{Size: int64(raw.Len())})
	w.ok(err)
	_, err = w.packs.Append(w.ctx, w.tenant, w.ann, p.ID, botpack.Part{Data: raw.Bytes()})
	w.ok(err)
	id := identity.ProgramOf(app.ID)
	_, err = w.packs.Install(w.ctx, w.tenant, w.ann, w.bot, p.ID)
	w.refused("in a bot", err, errx.TypeValidation)
	_, err = w.packs.Install(w.ctx, w.tenant, w.ann, id, p.ID)
	w.ok(err)
	return id
}

func desired(work botrun.Work, id identity.ProgramID) botrun.Desired {
	for _, d := range work.Bots {
		if d.Program == id {
			return d
		}
	}
	return botrun.Desired{}
}

func TestAConnectorRunsNextToABot(t *testing.T) {
	w := newWorld(t)
	w.set("key", "x")
	w.ask(botrun.ActionOn)
	before := desired(w.work(""), w.bot)

	id := w.connector()
	_, err := w.svc.Ask(w.ctx, w.tenant, w.bob, id, botrun.Ask{Action: botrun.ActionOn})
	w.refused("someone else", err, errx.TypeNotFound)
	_, err = w.svc.Ask(w.ctx, w.tenant, w.ann, id, botrun.Ask{Action: botrun.ActionOn})
	w.ok(err)

	work := w.work("")
	got := desired(work, id)
	if !got.On || got.Handle != "Bookings" || got.MemoryMB != 256 || got.Environments != 1 {
		t.Errorf("got %+v", got)
	}
	if after := desired(work, w.bot); after.Revision != before.Revision || after.Restarts != before.Restarts || after.Package != before.Package || !after.On {
		t.Errorf("the bot changed: %+v, before %+v", after, before)
	}
	if _, err := w.svc.Key(w.ctx, w.runner, id, 1); err != nil {
		t.Error(err)
	}
	all, err := w.svc.All(w.ctx, w.tenant)
	w.ok(err)
	kinds, memory := map[identity.ProgramID]botpack.Kind{}, map[identity.ProgramID]int{}
	for _, x := range all {
		kinds[x.Run.Program], memory[x.Run.Program] = x.Kind, x.MemoryMB
	}
	if memory[id] != 256 || memory[w.bot] != 512 {
		t.Errorf("they may use %v", memory)
	}
	if len(kinds) != 2 || kinds[id] != botpack.KindConnector || kinds[w.bot] != botpack.KindBot {
		t.Errorf("listed %v", kinds)
	}
}

// Another key would end the one that the connector has where it runs now.
func TestAMachineThatAConnectorLeftMakesItNoKey(t *testing.T) {
	w := newWorld(t)
	id := w.connector()
	_, err := w.svc.Ask(w.ctx, w.tenant, w.ann, id, botrun.Ask{Action: botrun.ActionOn})
	w.ok(err)
	other := w.another("Other")
	w.ok(w.svc.Move(w.ctx, w.tenant, w.bob, id, other.ID))
	_, err = w.svc.Key(w.ctx, other, id, 1)
	w.ok(err)
	_, err = w.svc.Key(w.ctx, w.runner, id, 1)
	w.refused("the machine it left", err, errx.TypeConflict)
	_, err = w.svc.Ask(w.ctx, w.tenant, w.ann, id, botrun.Ask{Action: botrun.ActionOff})
	w.ok(err)
	_, err = w.svc.Key(w.ctx, other, id, 1)
	w.refused("one that is off", err, errx.TypeConflict)
	if w.keys.issued != 1 || len(w.keys.good) != 1 {
		t.Errorf("made %d keys, and %d work", w.keys.issued, len(w.keys.good))
	}
}

func TestNothingIsLeftOfAConnectorWhoseChannelWent(t *testing.T) {
	w := newWorld(t)
	id := w.connector()
	_, err := w.svc.Ask(w.ctx, w.tenant, w.ann, id, botrun.Ask{Action: botrun.ActionOn})
	w.ok(err)
	w.connectors.All = nil
	w.ok(w.packs.ForgetGone(w.ctx, w.tenant))
	w.ok(w.svc.ForgetGone(w.ctx, w.tenant))
	if got := desired(w.work(""), id); !got.Gone || got.On {
		t.Fatalf("its machine still has it: %+v", got)
	}
	if _, err := w.packs.Of(w.ctx, w.tenant, id); err == nil {
		t.Error("its package is still there")
	}
	w.ok(w.svc.Report(w.ctx, w.runner, id, botrun.Report{State: botrun.StateStopped, Gone: true}))
	if left := w.work("").Bots; len(left) != 0 {
		t.Errorf("left %+v", left)
	}
	if _, err := w.packs.Of(w.ctx, w.tenant, w.bot); err != nil {
		t.Errorf("the bot lost its package: %v", err)
	}
}
