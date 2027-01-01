package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTheChatsAreChosenInAhoy(t *testing.T) {
	w := newWorld(t, "")
	usual, err := parseChats("+51 911 111 111, " + group.String())
	w.ok(err)
	w.ahoy.chosen.Revision = 1
	revision, err := w.b.configure(t.Context(), usual)
	w.ok(err)
	if c := w.b.chats.Load(); revision != 1 || c.direct || c.groups || !slices.Equal(c.only, usual.only) {
		t.Fatalf("what the program was started with is the default: %d %+v", revision, c)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- w.b.follow(ctx, revision) }()
	w.ahoy.mu.Lock()
	w.ahoy.chosen = settings{Revision: 2, Values: map[string]string{settingGroups: "true", settingOnly: "+51 999 888 777\nAna"}}
	w.ahoy.mu.Unlock()
	for deadline := time.Now().Add(5 * time.Second); !w.b.chats.Load().groups; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the change never arrived")
		}
	}
	if c := w.b.chats.Load(); c.direct || !slices.Equal(c.only, []string{"51999888777"}) {
		t.Fatalf("got %+v", c)
	}
	stop()
	<-ended
	w.ahoy.mu.Lock()
	defer w.ahoy.mu.Unlock()
	if len(w.ahoy.problems) == 0 || len(w.ahoy.problems[0]) != 0 {
		t.Fatalf("the first ones were good: %v", w.ahoy.problems)
	}
}

func TestTheListIsNotUsedWhenAnyoneComes(t *testing.T) {
	w := newWorld(t, "")
	w.ok(w.b.adopt(t.Context(), settings{Revision: 1, Values: map[string]string{settingDirect: "true", settingOnly: "Ana\n" + group.String()}}))
	if c := w.b.chats.Load(); !c.take("51999888777", false) || c.take(group.String(), true) {
		t.Fatalf("got %+v", c)
	}
	if got := w.ahoy.problems; len(got) != 1 || len(got[0]) != 0 {
		t.Fatalf("a problem of what nobody sees: %v", got)
	}
}

func TestWhatCannotBeReadIsSaid(t *testing.T) {
	for _, wrong := range []string{"Ana", "999888777"} {
		w := newWorld(t, "")
		w.ok(w.b.adopt(t.Context(), settings{Revision: 1, Values: map[string]string{settingOnly: wrong}}))
		if c := w.b.chats.Load(); c.direct || c.groups || len(c.only) > 0 {
			t.Fatalf("nothing was chosen, and something goes: %+v", c)
		}
		if got := w.ahoy.problems; len(got) != 1 || !strings.Contains(got[0][settingOnly], wrong) {
			t.Fatalf("got %v", got)
		}
	}
}

func TestTheAgentWaitsForTheRestOfWhatSomeoneWrites(t *testing.T) {
	w := newWorld(t, "")
	for chosen, want := range map[string]int{"8": 8, "0": 0, "": 0} {
		w.ok(w.b.adopt(t.Context(), settings{Values: map[string]string{settingDirect: "true", settingWait: chosen}}))
		if c := w.b.chats.Load(); c.wait != want {
			t.Errorf("chose %q: %d", chosen, c.wait)
		}
	}
}
