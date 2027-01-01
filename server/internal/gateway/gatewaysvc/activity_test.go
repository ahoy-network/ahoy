package gatewaysvc_test

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/live"
	"github.com/ahoy-network/ahoy/server/internal/team"
)

// notices keeps what was announced.
type notices struct {
	mu   sync.Mutex
	said []live.Notice
}

func (n *notices) Announce(_ context.Context, x live.Notice) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.said = append(n.said, x)
	return nil
}

// take returns what was announced since the last time.
func (n *notices) take() []live.Notice {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.said
	n.said = nil
	return out
}

func TestWhoHearsWhatAnAgentIsDoing(t *testing.T) {
	w := newWorld(t)
	for name, tc := range map[string]struct {
		handle string
		want   live.Notice
	}{
		"one the team may see": {"laptop", live.Notice{Tenant: w.tenant, Topic: live.TopicActivity}},
		"a private one":        {"spare", live.Notice{Tenant: w.tenant, Topic: live.TopicActivity, Users: []identity.UserID{w.agents["spare"].Owner}}},
	} {
		chat := w.attached("ann", tc.handle)
		for range 2 { // telling the same again is no news
			w.ok(w.svc.Report(ctx, chat, agentsession.Told{State: agentsession.StateWorking}))
		}
		if got := w.told.take(); !reflect.DeepEqual(got, []live.Notice{tc.want}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestReportsThatChangeNothing(t *testing.T) {
	w := newWorld(t)
	w.ok(w.svc.Report(ctx, w.account("ann"), agentsession.Told{State: agentsession.StateWorking})) // in no workspace
	chat := w.attached("ann", "laptop")
	if err := w.svc.Report(ctx, chat, agentsession.Told{State: "dancing"}); code(err) != "VALIDATION" {
		t.Errorf("no such state: %v", err)
	}
	w.team.set(chat.Owner, team.Standing{})
	if err := w.svc.Report(ctx, chat, agentsession.Told{State: agentsession.StateWorking}); code(err) != "FORBIDDEN" {
		t.Errorf("an owner who left: %v", err)
	}
	if got := w.told.take(); len(got) != 0 {
		t.Errorf("announced %+v", got)
	}
}
