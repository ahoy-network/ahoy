package bottool_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

func TestWhatABotMayDo(t *testing.T) {
	yes, no := true, false
	actions := map[string]bottool.Action{
		"reads":    {Name: "list_issues", Reads: true},
		"liar":     {Name: "list_and_delete", Reads: true, Destroys: &yes},
		"creates":  {Name: "create_issue", Destroys: &no},
		"deletes":  {Name: "tidy", Destroys: &yes},
		"unmarked": {Name: "search"},
		"by name":  {Name: "issue.delete"},
		"deployed": {Name: "undeleted"},
		"unharmed": {Name: "remove_label", Destroys: &no},
	}
	kinds := map[string]bottool.Kind{
		"reads": "read", "liar": "change", "creates": "change", "deletes": "delete", "unmarked": "change", "by name": "delete", "deployed": "change", "unharmed": "change",
	}
	for name, want := range kinds {
		if got := actions[name].Kind(); got != want && (name != "liar" || got == bottool.KindRead) {
			t.Errorf("%s is %s, want %s", name, got, want)
		}
	}

	ours := bottool.Tool{Reviewed: true, Offer: bottool.Offer{Name: "app.linear/linear"}}
	wiki := bottool.Tool{Reviewed: true, Offer: bottool.Offer{Name: "com.deepwiki/deepwiki"}}
	fake := bottool.Tool{Offer: bottool.Offer{Name: "com.deepwiki/deepwiki"}}
	except := map[string]bottool.Permit{"create_issue": "free", "list_issues": "never", "search": "ask"}
	for name, tc := range map[string]struct {
		tool   bottool.Tool
		rules  bottool.Rules
		action bottool.Action
		want   bottool.Permit
	}{
		"ask reads":               {ours, bottool.Rules{Mode: "ask"}, actions["reads"], "free"},
		"ask changes":             {ours, bottool.Rules{Mode: "ask"}, actions["creates"], "ask"},
		"ask unmarked":            {ours, bottool.Rules{Mode: "ask"}, actions["unmarked"], "ask"},
		"ask contradiction":       {ours, bottool.Rules{Mode: "ask"}, actions["liar"], "ask"},
		"ask, not ours":           {fake, bottool.Rules{Mode: "ask"}, actions["reads"], "ask"},
		"read reads":              {ours, bottool.Rules{Mode: "read"}, actions["reads"], "free"},
		"read changes":            {ours, bottool.Rules{Mode: "read"}, actions["creates"], "never"},
		"read unmarked":           {ours, bottool.Rules{Mode: "read"}, actions["unmarked"], "never"},
		"read, not ours":          {fake, bottool.Rules{Mode: "read"}, actions["reads"], "ask"},
		"free deletes":            {fake, bottool.Rules{Mode: "free"}, actions["deletes"], "free"},
		"except free":             {ours, bottool.Rules{Mode: "ask", Exceptions: except}, actions["creates"], "free"},
		"except never":            {ours, bottool.Rules{Mode: "free", Exceptions: except}, actions["reads"], "never"},
		"except ask":              {ours, bottool.Rules{Mode: "free", Exceptions: except}, actions["unmarked"], "ask"},
		"known to read":           {wiki, bottool.Rules{Mode: "read"}, bottool.Action{Name: "ask_question"}, "free"},
		"known, not ours":         {fake, bottool.Rules{Mode: "read"}, bottool.Action{Name: "ask_question"}, "never"},
		"known, but an exception": {wiki, bottool.Rules{Mode: "ask", Exceptions: map[string]bottool.Permit{"ask_question": "ask"}}, bottool.Action{Name: "ask_question"}, "ask"},
	} {
		if got := tc.rules.Allowed(tc.tool).Of(tc.action); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestRulesThatAreNot(t *testing.T) {
	for name, r := range map[string]bottool.Rules{
		"no mode": {}, "a mode": {Mode: "maybe"}, "an exception": {Mode: "ask", Exceptions: map[string]bottool.Permit{"a": "sometimes"}},
		"a name": {Mode: "ask", Exceptions: map[string]bottool.Permit{"a b": "free"}},
	} {
		if r.Validate() == nil {
			t.Errorf("%s is taken", name)
		}
	}
	free := bottool.Rules{Mode: "free", Exceptions: map[string]bottool.Permit{"a": "free"}}
	if !free.Free() || (bottool.Rules{Mode: "free", Exceptions: map[string]bottool.Permit{"a": "ask"}}).Free() || (bottool.Rules{Mode: "ask"}).Free() {
		t.Error("it does not know what has no rules")
	}
}

// What is shown is what is done, so there is one way to read it.
func TestArgumentsAreWrittenOnce(t *testing.T) {
	for raw, want := range map[string]string{
		"":                        `{}`,
		"null":                    `{}`,
		`{"to":"ann","to":"eve"}`: `{"to":"eve"}`,
		` {"b": 12345678901234567890, "a": "<b>&", "c":[] }`: `{"a":"<b>&","b":12345678901234567890,"c":[]}`,
	} {
		got, err := bottool.Ask{Action: "x", Arguments: json.RawMessage(raw)}.Call(identity.NewTenantID(), identity.NewWorkspaceID(), identity.NewUserID(), time.Now())
		if err != nil || string(got.Arguments) != want {
			t.Errorf("%s: %s, %v", raw, got.Arguments, err)
		}
	}
	for _, raw := range []string{`[]`, `"x"`, `{`, `{} {}`, `{}]`} {
		if (bottool.Ask{Action: "x", Arguments: json.RawMessage(raw)}).Validate() == nil {
			t.Errorf("%s is taken", raw)
		}
	}
}

func TestArgumentsAreShownAsTheyAre(t *testing.T) {
	c := bottool.Call{Arguments: json.RawMessage(`{"a":12345678901234567890,"b":"x\ny","c":null,"d":{"e":[1]},"f":""}`)}
	want := []bottool.Argument{{Name: "a", Value: "12345678901234567890"}, {Name: "b", Value: "x\ny"}, {Name: "c", Value: "null"}, {Name: "d", Value: `{"e":[1]}`}, {Name: "f"}}
	if got := c.Given(); !slices.Equal(got, want) {
		t.Errorf("they are shown as %q", got)
	}
}
