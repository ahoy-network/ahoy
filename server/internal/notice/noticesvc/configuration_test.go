package noticesvc_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/setting"
)

func (w *world) configure(app notice.Source, values map[string]*string) notice.ConfigurationView {
	w.t.Helper()
	got, err := w.svc.Configure(ctx, w.tenant, w.ann, app.ID, values)
	w.ok(err)
	return got
}

func TestAConnectorIsConfiguredFromTheServer(t *testing.T) {
	w := newWorld(t)
	app, text := w.app("Mail"), func(s string) *string { return &s }
	if _, err := w.svc.Configured(ctx, w.tenant, w.ann, app.ID); code(err) != "BUSINESS" {
		t.Fatalf("it has nothing to configure: %v", err)
	}
	if _, err := w.svc.Settings(ctx, app, 0, time.Millisecond); code(err) != "BUSINESS" {
		t.Fatalf("it declared nothing: %v", err)
	}
	if got := w.listed(app); got.Settings != "" {
		t.Fatalf("got %q", got.Settings)
	}
	w.events.Reset()

	specs := []setting.Spec{{ID: "from", Name: "From", Type: setting.Text, Default: "shop"}, {ID: "token", Name: "Token", Type: setting.Secret, Required: true}}
	first, err := w.svc.DeclareSettings(ctx, app, specs)
	w.ok(err)
	if first.Revision != 1 || !maps.Equal(first.Values(), map[string]string{"from": "shop", "token": ""}) {
		t.Fatalf("got %+v", first)
	}
	if again, err := w.svc.DeclareSettings(ctx, app, specs); err != nil || again.Revision != 1 {
		t.Fatalf("starting again changes nothing: %+v %v", again, err)
	}
	if got := w.listed(app); got.Settings != notice.SettingsAttention {
		t.Fatalf("it needs a token: %q", got.Settings)
	}
	if same, err := w.svc.Settings(ctx, app, 1, time.Millisecond); err != nil || same.Revision != 1 {
		t.Fatalf("nothing changed: %+v %v", same, err)
	}

	view := w.configure(app, map[string]*string{"token": text("s3cret")})
	if view.Revision != 2 || view.Taken != 1 || !view.Connected || view.Readiness() != notice.SettingsReady {
		t.Fatalf("got %+v", view)
	}
	if view = w.configure(app, map[string]*string{"token": text("s3cret")}); view.Revision != 2 {
		t.Fatalf("the same value is no change: %+v", view)
	}
	if got := w.events.Types(); !slices.Equal(got, []string{notice.EventSourceChanged}) {
		t.Fatalf("got %v", got)
	}
	got, err := w.svc.Settings(ctx, app, 1, time.Hour)
	w.ok(err)
	if got.Revision != 2 || got.Values()["token"] != "s3cret" || got.Values()["from"] != "shop" {
		t.Fatalf("got %+v", got)
	}

	if err := w.svc.Complain(ctx, app, 1, map[string]string{"token": "it expired"}); code(err) != "CONFLICT" {
		t.Fatalf("of the values before: %v", err)
	}
	if err := w.svc.Complain(ctx, app, 2, map[string]string{"nothing": "x"}); code(err) != "VALIDATION" {
		t.Fatalf("got %v", err)
	}
	w.ok(w.svc.Complain(ctx, app, 2, map[string]string{"token": "it expired"}))
	if got := w.listed(app); got.Settings != notice.SettingsAttention {
		t.Fatalf("got %q", got.Settings)
	}
	if view = w.configure(app, map[string]*string{"token": text("another")}); len(view.Problems) != 0 || view.Revision != 3 {
		t.Fatalf("what it said was of the value before: %+v", view)
	}
	for _, bad := range []map[string]*string{{"color": text("red")}, {"from": text("a\nb")}} {
		if _, err := w.svc.Configure(ctx, w.tenant, w.ann, app.ID, bad); code(err) != "VALIDATION" {
			t.Errorf("%v: %v", bad, err)
		}
	}

	next, err := w.svc.DeclareSettings(ctx, app, []setting.Spec{{ID: "token", Name: "Token", Type: setting.Text}, {ID: "from", Name: "Sender", Type: setting.Text}})
	w.ok(err)
	if got := next.Values(); got["token"] != "" || got["from"] != "" {
		t.Fatalf("a secret never becomes something that is shown: %v", got)
	}
	next, err = w.svc.DeclareSettings(ctx, app, nil)
	w.ok(err)
	if next.Revision != 5 || w.listed(app).Settings != "" {
		t.Fatalf("got %+v", next)
	}
}

func TestANewVersionAsksInAnotherWayAndKeepsWhatWasChosen(t *testing.T) {
	w := newWorld(t)
	app, text := w.app("WhatsApp"), func(s string) *string { return &s }
	_, err := w.svc.DeclareSettings(ctx, app, []setting.Spec{
		{ID: "groups", Name: "Every group", Type: setting.Boolean, Default: "false"},
		{ID: "only", Name: "Only these", Type: setting.Text, Multiline: true},
	})
	w.ok(err)
	w.configure(app, map[string]*string{"groups": text("true"), "only": text("+51 1\n\n+51 2\n")})
	next, err := w.svc.DeclareSettings(ctx, app, []setting.Spec{
		{ID: "groups", Name: "Groups?", Type: setting.Select, Default: "false", Options: []setting.Option{{Value: "false", Name: "No"}, {Value: "true", Name: "Yes"}}},
		{ID: "only", Name: "Numbers", Type: setting.List, Required: true, When: &setting.When{ID: "groups", Is: "false"}},
	})
	w.ok(err)
	if got := next.Values(); got["groups"] != "true" || got["only"] != "+51 1\n+51 2" {
		t.Fatalf("got %v", got)
	}
	if view := w.configure(app, map[string]*string{"only": text("")}); view.Readiness() != notice.SettingsReady {
		t.Fatalf("one that is not shown is not needed: %+v", view)
	}
	if view := w.configure(app, map[string]*string{"groups": nil}); view.Readiness() != notice.SettingsAttention {
		t.Fatalf("it is shown again, and has nothing: %+v", view)
	}
}

func TestTheSettingsOfAPrivateChannelAreOfItsPeople(t *testing.T) {
	w := newWorld(t)
	secret := w.channel(w.ann, "secret", room.VisibilityPrivate)
	issued, err := w.svc.Create(ctx, w.tenant, w.ann, secret, notice.Create{Name: "WhatsApp", Kind: notice.KindApp})
	w.ok(err)
	_, err = w.svc.DeclareSettings(ctx, issued.Source, []setting.Spec{{ID: "only", Name: "Numbers", Type: setting.Text}})
	w.ok(err)
	for who, want := range map[identity.UserID]string{w.ann: "", w.bob: "FORBIDDEN"} {
		if _, err := w.svc.Configured(ctx, w.tenant, who, issued.Source.ID); code(err) != want {
			t.Errorf("read: %v, want %q", err, want)
		}
		if _, err := w.svc.Configure(ctx, w.tenant, who, issued.Source.ID, nil); code(err) != want {
			t.Errorf("write: %v, want %q", err, want)
		}
	}
	if _, err := w.svc.Configured(ctx, identity.NewTenantID(), w.ann, issued.Source.ID); code(err) != "NOT_FOUND" {
		t.Errorf("another server: %v", err)
	}
}
