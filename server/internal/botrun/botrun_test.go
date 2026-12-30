package botrun_test

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestWhatIsAskedIsNeverLostNorRepeated(t *testing.T) {
	at := time.Now()
	r := botrun.Run{}
	do := func(a botrun.Action, changes bool) {
		t.Helper()
		next, changed, err := r.Do(a, at)
		if err != nil || changed != changes {
			t.Fatalf("%s: changed %v, %v", a, changed, err)
		}
		r = next
	}
	if _, _, err := r.Do(botrun.ActionRestart, at); err == nil {
		t.Error("one that is off was restarted")
	}
	do(botrun.ActionOff, false)
	do(botrun.ActionOn, true)
	do(botrun.ActionOn, false)
	do(botrun.ActionRestart, true)
	do(botrun.ActionRestart, true)
	do(botrun.ActionWipe, true)
	if !r.On || r.Restarts != 2 || r.Wipes != 1 {
		t.Errorf("got %+v", r)
	}
}

func TestCurrentIsAboutWhatIsWantedNow(t *testing.T) {
	up := botrun.Report{State: botrun.StateRunning, Revision: 3, Restarts: 1, Wipes: 1}
	for name, c := range map[string]struct {
		run  botrun.Run
		want bool
	}{
		"nothing said, off":  {botrun.Run{}, true},
		"nothing said, on":   {botrun.Run{On: true}, false},
		"as wanted":          {botrun.Run{On: true, Restarts: 1, Wipes: 1, Report: up}, true},
		"to be restarted":    {botrun.Run{On: true, Restarts: 2, Wipes: 1, Report: up}, false},
		"to be wiped":        {botrun.Run{On: true, Restarts: 1, Wipes: 2, Report: up}, false},
		"to be turned off":   {botrun.Run{Runner: identity.NewBotRunnerID(), Restarts: 1, Wipes: 1, Report: up}, false},
		"to be turned on":    {botrun.Run{On: true}, false},
		"off, and nowhere":   {botrun.Run{Wipes: 1}, true},
		"off":                {botrun.Run{Report: botrun.Report{State: botrun.StateStopped}}, true},
		"stopped and wanted": {botrun.Run{On: true, Report: botrun.Report{State: botrun.StateStopped, Revision: 3}}, false},
	} {
		if got := c.run.Current(3); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if (botrun.Run{On: true, Restarts: 1, Wipes: 1, Report: up}).Current(4) {
		t.Error("another version is wanted")
	}
}

func TestAReportKeepsTheEndOfWhatFailed(t *testing.T) {
	r := botrun.Report{Detail: strings.Repeat("ñ", botrun.MaxDetailBytes) + "a\x00b\xff the end "}.Tidy()
	if !strings.HasSuffix(r.Detail, "ab the end") || len(r.Detail) > botrun.MaxDetailBytes || !utf8.ValidString(r.Detail) {
		t.Errorf("%d bytes, ends %q", len(r.Detail), r.Detail[len(r.Detail)-20:])
	}
	for _, bad := range []botrun.Report{{}, {State: "odd"}, {State: botrun.StateRunning, Wipes: -1}} {
		if bad.Validate() == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestSecretsNameTheirTeam(t *testing.T) {
	team := identity.NewTenantID()
	secret, err := botrun.NewSecret(team)
	if err != nil {
		t.Fatal(err)
	}
	if got, hash, err := botrun.ParseSecret(secret); err != nil || got != team || string(hash) != string(botrun.HashOf(secret)) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{"", "ahr_", "ahk_" + secret[4:], secret[:len(secret)-1], "ahr_x_" + secret[len(secret)-43:]} {
		if _, _, err := botrun.ParseSecret(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestARunnerThatSaysNothingIsSilent(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	id := identity.NewBotRunnerID()
	for want, r := range map[botrun.RunnerState]botrun.Runner{
		botrun.RunnerNone:   {},
		botrun.RunnerOnline: {ID: id, SeenAt: ago(botrun.SilentAfter - time.Second)},
		botrun.RunnerSilent: {ID: id, SeenAt: ago(botrun.SilentAfter + time.Second)},
	} {
		if got := r.State(now); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	if (botrun.Runner{ID: id}).State(now) != botrun.RunnerSilent {
		t.Error("one that never came is there")
	}
}

func TestABotThatMovesStartsWithoutFiles(t *testing.T) {
	a, b, at := identity.NewBotRunnerID(), identity.NewBotRunnerID(), time.Now()
	r := botrun.Run{}.MoveTo(a, at)
	if r.Wipes != 0 || r.Runner != a || r.Left != nil {
		t.Errorf("the first time there is nothing to delete: %+v", r)
	}
	r.On, r.Report = true, botrun.Report{State: botrun.StateRunning}
	r = r.MoveTo(b, at)
	if !r.On || r.Runner != b || !slices.Equal(r.Left, []identity.BotRunnerID{a}) || r.Report.State != "" || r.Report.Wipes >= r.Wipes {
		t.Errorf("moved: %+v", r)
	}
	r = r.MoveTo(a, at)
	if r.Runner != a || !slices.Equal(r.Left, []identity.BotRunnerID{b}) || r.Report.Wipes >= r.Wipes {
		t.Errorf("back, where what it had may still be: %+v", r)
	}
	if r = r.Without(b); r.Nowhere() || !r.On {
		t.Errorf("the one it left has nothing: %+v", r)
	}
	if r = r.Without(a); !r.Nowhere() || r.On || !r.Current(1) {
		t.Errorf("nowhere: %+v", r)
	}
}

func TestABotUsesTheOnlyMachineThereIs(t *testing.T) {
	now := time.Now()
	one, two := botrun.Runner{ID: identity.NewBotRunnerID(), SeenAt: &now}, botrun.Runner{ID: identity.NewBotRunnerID()}
	for name, c := range map[string]struct {
		run   botrun.Run
		all   []botrun.Runner
		id    identity.BotRunnerID
		state botrun.RunnerState
	}{
		"none":       {botrun.Run{}, nil, identity.BotRunnerID{}, botrun.RunnerNone},
		"only one":   {botrun.Run{}, []botrun.Runner{one}, one.ID, botrun.RunnerOnline},
		"not chosen": {botrun.Run{}, []botrun.Runner{one, two}, identity.BotRunnerID{}, botrun.RunnerUnchosen},
		"chosen":     {botrun.Run{Runner: two.ID}, []botrun.Runner{one, two}, two.ID, botrun.RunnerSilent},
	} {
		if got, state := botrun.Of(c.run, c.all, now); got.ID != c.id || state != c.state {
			t.Errorf("%s: got %v, %s", name, got.ID, state)
		}
	}
}
