package cli_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// claudeDesk is a machine with Claude Code, whose hooks say where its log is.
type claudeDesk struct {
	*rnessDesk
	server string
	lines  int
}

func newClaudeDesk(t *testing.T, server string) *claudeDesk {
	t.Helper()
	d := &claudeDesk{rnessDesk: newRnessDesk(t, server), server: server}
	d.Parent = func() int { return agentPID }
	d.move("one")
	return d
}

// move starts another log, as /clear does.
func (d *claudeDesk) move(name string) {
	d.t.Helper()
	d.log = filepath.Join(d.Home, ".claude", "projects", "work", name+".jsonl")
	d.put(d.log, "")
	d.hook("idle", `{"hook_event_name":"SessionStart","transcript_path":`+strconv.Quote(d.log)+`}`)
}

func (d *claudeDesk) hook(state, input string) {
	d.t.Helper()
	in := d.In
	defer func() { d.In = in }()
	d.In = strings.NewReader(input)
	if said := d.run(d.t, 0, "state", state); said != "" {
		d.t.Fatalf("it said %q", said)
	}
}

// writes adds lines, each with an id of its own and the second it is of.
func (d *claudeDesk) writes(lines ...string) {
	d.t.Helper()
	for _, l := range lines {
		d.lines++
		n := strconv.Itoa(d.lines)
		d.add(`{"parentUuid":"p","isSidechain":false,"uuid":"l` + n + `","timestamp":"2026-12-29T10:00:` + strconv.Itoa(10+d.lines) + `Z",` + l + `}`)
	}
}

func claudeSaid(text string) string {
	return `"type":"user","origin":{"kind":"human"},"message":{"content":"` + text + `"}`
}

func claudeAnswer(block string) string {
	return `"type":"assistant","message":{"model":"m","content":[` + block + `]}`
}

func claudeUse(id, name, input string) string {
	return claudeAnswer(`{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}`)
}

func claudeResult(id, rest string) string {
	return `"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `",` + rest + `}]},"toolUseResult":{"stdout":"HIDDEN"}`
}

func claudeNotice(text string) string {
	return `"type":"user","origin":{"kind":"task-notification"},"message":{"content":"` + text + `"}`
}

const claudeWake = `<task-notification>\n<summary>Stop hook feedback</summary>\n</task-notification>\n<system-reminder>\nStop hook blocking error from command \"x\": You have a new message in Ahoy. Read your inbox with the ahoy inbox tool, answer it.\n</system-reminder>`

func TestWhatIsShownOfASessionOfClaudeCode(t *testing.T) {
	o := newOwner(t)
	d := newClaudeDesk(t, o.URL)
	d.writes(claudeSaid("one"), claudeSaid("two"), claudeSaid("three"), claudeSaid("four"))
	o.look <- "v1"
	defer d.open()()
	u := o.until(t, "the session", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	if u.View != "v1" || !u.More || len(u.Entries) != 3 || u.Entries[0].Text != "two" {
		t.Fatalf("it starts with %+v", u)
	}

	d.writes(claudeUse("t1", "Bash", `{"command":"HIDDEN","description":"Run the tests"}`))
	u = o.until(t, "the tool in use", func(u shownUpdate) bool { return len(u.Entries) > 0 })
	running := u.Entries[0]
	if running.Tool != "Bash" || running.State != "running" || running.Text != "Run the tests" {
		t.Fatalf("a tool starts as %+v", running)
	}

	d.add(
		`{"type":"ai-title","aiTitle":"The launch","sessionId":"x"}`,
		`{"type":"custom-title","customTitle":"My launch","sessionId":"x"}`,
		`{"type":"ai-title","aiTitle":"Another","sessionId":"x"}`,
		`{"type":"last-prompt","lastPrompt":"HIDDEN","sessionId":"x"}`,
		`{"parentUuid":"p","isSidechain":true,"uuid":"s","type":"user","origin":{"kind":"human"},"message":{"content":"HIDDEN"}}`,
	)
	d.writes(
		claudeResult("t1", `"content":"HIDDEN","is_error":false`),
		claudeUse("t2", "Read", `{"file_path":"/home/HIDDEN/main.go"}`),
		claudeUse("t3", "mcp__plugin_ahoy_ahoy__send_message", `{"body":"HIDDEN","description":"HIDDEN"}`),
		claudeResult("t2", `"content":"HIDDEN","is_error":true`),
		claudeResult("t3", `"content":[{"type":"text","text":"HIDDEN"}]`),
		`"type":"attachment","attachment":{"type":"queued_command","prompt":"and this","origin":{"kind":"human"}}`,
		`"type":"attachment","attachment":{"type":"skill_listing","prompt":"HIDDEN","content":"HIDDEN"}`,
		claudeAnswer(`{"type":"thinking","thinking":"HIDDEN"}`),
		claudeAnswer(`{"type":"text","text":"Done"}`),
		`"type":"system","subtype":"turn_duration","durationMs":774`,
		claudeNotice(claudeWake),
		claudeUse("t4", "Bash", `{"command":"HIDDEN"}`),
		claudeResult("t4", `"content":"The user doesn't want to proceed with this tool use. HIDDEN","is_error":true`),
		`"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}`,
		claudeNotice(`<task-notification>\n<task-id>HIDDEN</task-id>\n<summary>Agent \"Look\" finished</summary>\n</task-notification>`),
		`"type":"assistant","isApiErrorMessage":true,"message":{"model":"<synthetic>","content":[{"type":"text","text":"API Error: 400 it is down"}]}`,
		claudeSaid(`<command-message>greet</command-message>\n<command-name>/greet</command-name>\n<command-args>the team</command-args>`),
		`"type":"user","isMeta":true,"message":{"content":[{"type":"text","text":"HIDDEN"}]}`,
		`"type":"user","isCompactSummary":true,"message":{"content":"HIDDEN"}`,
		`"type":"user","message":{"content":"<bash-stdout>HIDDEN</bash-stdout>"}`,
		`"type":"user","message":{"content":"<system-reminder>\nHIDDEN\n</system-reminder>"}`,
		`"type":"user","origin":{"kind":"human"},"message":{"content":[{"type":"text","text":"look"},{"type":"image","source":{"data":"HIDDEN"}},{"type":"text","text":"<system-reminder>HIDDEN</system-reminder>"}]}`,
		claudeUse("t5", "WebFetch", `{"url":"https://x.test/HIDDEN?key=HIDDEN","prompt":"HIDDEN"}`),
		`"type":"system","subtype":"turn_duration","durationMs":5`,
	)
	order, got, title := []string{running.ID}, map[string]shownEntry{running.ID: running}, ""
	o.until(t, "all of it", func(u shownUpdate) bool {
		for _, e := range u.Entries {
			if _, ok := got[e.ID]; !ok {
				order = append(order, e.ID)
			}
			got[e.ID] = e
		}
		title = u.Title
		last := got[order[len(order)-1]]
		return last.Kind == "end" && last.Millis == 5
	})
	for len(o.raw) > 0 {
		if raw := <-o.raw; strings.Contains(raw, "HIDDEN") {
			t.Fatalf("sent %s", raw)
		}
	}
	if title != "My launch" {
		t.Errorf("its title is %q", title)
	}
	want := []shownEntry{
		{Kind: "tool", Tool: "Bash", Text: "Run the tests", State: "done", Millis: 1000},
		{Kind: "tool", Tool: "Read", Text: "main.go", State: "failed", Millis: 2000},
		{Kind: "tool", Tool: "mcp__ahoy__send_message", State: "done", Millis: 2000},
		{Kind: "said", Text: "and this"},
		{Kind: "answer", Text: "Done"},
		{Kind: "end", State: "done", Millis: 774},
		{Kind: "woken"},
		{Kind: "tool", Tool: "Bash", State: "stopped", Millis: 1000},
		{Kind: "end", State: "stopped", Millis: 3000},
		{Kind: "note", Text: `Agent "Look" finished`},
		{Kind: "end", Text: "API Error: 400 it is down", State: "failed", Millis: 1000},
		{Kind: "said", Text: "/greet the team"},
		{Kind: "said", Text: "look", Images: 1},
		{Kind: "tool", Tool: "WebFetch", Text: "x.test", State: "stopped"},
		{Kind: "end", State: "done", Millis: 5},
	}
	if len(order) != len(want) {
		t.Fatalf("%d entries, want %d: %+v", len(order), len(want), got)
	}
	for i, w := range want {
		e := got[order[i]]
		if e.ID = ""; e != w {
			t.Errorf("entry %d: %+v, want %+v", i, e, w)
		}
	}
}

func TestTheSessionOfClaudeCodeIsFollowedAfterClear(t *testing.T) {
	o := newOwner(t)
	d := newClaudeDesk(t, o.URL)
	d.writes(claudeSaid("before"))
	o.look <- "v1"
	end := d.open()
	o.until(t, "the session", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	d.move("two")
	d.writes(claudeSaid("after"))
	for {
		u := o.until(t, "the other one", func(u shownUpdate) bool { return len(u.Entries) > 0 })
		if u.Entries[0].Text == "after" {
			break
		}
	}
	// A hook that does not say it, or says something else, changes nothing.
	d.hook("working", "")
	d.hook("working", `{"transcript_path":"elsewhere/x.jsonl"}`)
	d.writes(claudeSaid("more"))
	if u := o.until(t, "what is said later", func(u shownUpdate) bool { return len(u.Entries) > 0 }); u.Reset || u.Entries[0].Text != "more" {
		t.Fatalf("it goes on with %+v", u)
	}
	end()
	if _, err := os.Stat(filepath.Join(d.Dir, "chats", "4242.log")); !os.IsNotExist(err) {
		t.Errorf("the note outlived the chat: %v", err)
	}
}
