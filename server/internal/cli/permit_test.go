package cli_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// rule is what the bot may do with what it has, and what was decided.
func (o *office) rule(t *testing.T, mark string, s *shop, rules map[string]any, calls ...map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"mark": mark, "calls": calls, "items": []any{map[string]any{
		"id": "t0", "title": "Shop", "url": s.URL, "headers": map[string]string{"X-Api-Key": "k1"}, "at": "1", "rules": rules,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.kit = string(raw)
}

func (o *office) steps() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.put)
}

func (o *office) waitStep(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if slices.ContainsFunc(o.steps(), func(s string) bool { return strings.Contains(s, want) }) {
			return
		}
	}
	t.Fatalf("it never said %s: %v", want, o.steps())
}

// newRuled has a shop that says of each thing whether it only reads, and counts
// what it does.
func newRuled(t *testing.T) *shop {
	s := newShop(t, "buy", "secret")
	s.server.AddTool(&mcp.Tool{Name: "find", InputSchema: json.RawMessage(`{"type":"object"}`), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "from find"}}}, nil
	})
	return s
}

func decided(state, action, reason string) map[string]any {
	return map[string]any{
		"id": "c1", "tool": "t0", "room_id": "d1", "message_id": "msg-2", "action": action, "arguments": map[string]any{"what": "a hat"}, "state": state, "reason": reason,
	}
}

var asking = map[string]any{"reads": "free", "changes": "ask", "actions": map[string]string{"secret": "never"}}

func TestABotAsksBeforeItChangesSomething(t *testing.T) {
	o, s := newOffice(t), newRuled(t)
	o.rule(t, "1", s, asking)
	startBot(t, o, t.TempDir())
	if got := o.asks(t, "1", "lent"); got != "lent shop:buy,find" {
		t.Fatalf("it is shown %q", got)
	}
	if got := o.asks(t, "1b", "use shop secret"); !strings.Contains(got, "there is no tool secret") {
		t.Fatalf("what it may never do: %q", got)
	}
	if got := o.asks(t, "1c", "use shop find"); !strings.Contains(got, "from find") {
		t.Fatalf("what only reads: %q", got)
	}
	if got := o.asks(t, "2", "use shop buy"); !strings.Contains(got, "NOT done yet") || strings.Contains(got, "from buy") {
		t.Fatalf("what changes: %q", got)
	}
	if s.calls("buy") != 0 {
		t.Fatal("it was done without asking")
	}
	o.waitStep(t, `"action":"buy"`)
	if put := o.steps()[0]; !strings.Contains(put, `"do":"ask"`) || !strings.Contains(put, `"message_id":"msg-2"`) || !strings.Contains(put, `"room_id":"d1"`) {
		t.Fatalf("it asked with %s", put)
	}

	// Approved: it is done once, and the conversation goes on.
	o.rule(t, "2", s, asking, decided("approved", "buy", ""))
	said := o.next(t)
	if body, _ := said["body"].(string); body != "went on" || said["room_id"] != "d1" {
		t.Fatalf("it said %v", said)
	}
	o.waitStep(t, `"do":"end"`)
	o.rule(t, "3", s, asking, decided("running", "buy", ""))
	o.quiet(t)
	if n := s.calls("buy"); n != 1 {
		t.Fatalf("it was done %d times", n)
	}
}

func TestABotHearsWhatBecameOfWhatItAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		call  map[string]any
		rules map[string]any
		done  int
		gone  bool // the server says that it is over
		want  string
	}{
		"refused":          {call: decided("refused", "buy", "say refused"), want: "refused"},
		"cut":              {call: decided("running", "buy", ""), want: "was cut"},
		"over":             {call: decided("approved", "buy", ""), gone: true},
		"not possible now": {call: decided("approved", "buy", ""), rules: map[string]any{"reads": "free", "changes": "never"}, want: "it failed"},
	} {
		t.Run(name, func(t *testing.T) {
			o, s := newOffice(t), newRuled(t)
			o.over = tc.gone
			rules := tc.rules
			if rules == nil {
				rules = asking
			}
			o.rule(t, "1", s, rules, tc.call)
			startBot(t, o, t.TempDir())
			if tc.want == "" {
				o.waitStep(t, `"do":"start"`)
				o.quiet(t)
			} else if said := o.next(t); said["body"] != tc.want {
				t.Fatalf("it said %v, want %q", said["body"], tc.want)
			}
			if s.calls("buy") != 0 {
				t.Fatal("it was done")
			}
		})
	}
}

func TestABotTellsWhatAToolCanDo(t *testing.T) {
	o, s := newOffice(t), newRuled(t)
	o.rule(t, "1", s, asking)
	startBot(t, o, t.TempDir())
	o.waitTried(t, "t0 ok 3")
	o.mu.Lock()
	defer o.mu.Unlock()
	if want := `"name":"find","reads":true`; !strings.Contains(o.report, want) || !strings.Contains(o.report, `"secret"`) {
		t.Fatalf("it told %s", o.report)
	}
}
