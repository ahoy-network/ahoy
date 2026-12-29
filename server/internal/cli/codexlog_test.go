package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const codexThread = "01a2c404-0791-7441-ad04-5ba5ad754549"

// codexDesk is a machine with Codex, whose thread has a log.
type codexDesk struct {
	*rnessDesk
	home string
}

func newCodexDesk(t *testing.T, server string, lines ...string) *codexDesk {
	t.Helper()
	d := &codexDesk{rnessDesk: newRnessDesk(t, server), home: filepath.Join(t.TempDir(), "co[dex]")}
	t.Setenv("CODEX_HOME", d.home)
	d.log = d.logOf("2026-12-29T10-00-00-" + codexThread)
	d.put(d.log, "")
	d.add(codexLine("session_meta", `{"id":"`+codexThread+`","base_instructions":"HIDDEN"}`))
	d.add(lines...)
	return d
}

func (d *codexDesk) logOf(name string) string {
	return filepath.Join(d.home, "sessions", "2026", "12", "29", "rollout-"+name+".jsonl")
}

// attach opens a chat of Codex whose thread connects to a workspace.
func (d *codexDesk) attach() func() {
	tell, end := openMCP(d.t, d.machine, "--wake-codex", "codex")
	tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	tell(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"attach_workspace","arguments":{},"_meta":{"threadId":"` + codexThread + `"}}}`)
	return end
}

func codexLine(kind, payload string) string {
	return `{"timestamp":"2026-12-29T10:00:00.500Z","ordinal":1,"type":"` + kind + `","payload":` + payload + `}`
}

func codexItem(item string) string {
	return codexLine("event_msg", `{"type":"item_completed","thread_id":"x","turn_id":"y","item":`+item+`}`)
}

func codexSaid(text string) string {
	return codexItem(`{"type":"UserMessage","id":"u","content":[{"type":"text","text":"` + text + `"}]}`)
}

func codexCall(call, rest string) string {
	return codexLine("response_item", `{"type":"function_call","call_id":"`+call+`",`+rest+`}`)
}

func TestWhatIsShownOfAThreadOfCodex(t *testing.T) {
	o := newOwner(t)
	d := newCodexDesk(t, o.URL, codexSaid("one"), codexSaid("two"), codexSaid("three"), codexSaid("four"))
	o.look <- "v1"
	defer d.attach()()
	u := o.until(t, "the thread", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	if u.View != "v1" || !u.More || len(u.Entries) != 3 || u.Entries[0].Text != "two" {
		t.Fatalf("it starts with %+v", u)
	}

	d.add(codexCall("c1", `"name":"exec_command","arguments":"{\"cmd\":\"HIDDEN\"}"`))
	u = o.until(t, "the tool in use", func(u shownUpdate) bool { return len(u.Entries) > 0 })
	running := u.Entries[0]
	if running.Kind != "tool" || running.Tool != "exec_command" || running.State != "running" || running.Text != "" {
		t.Fatalf("a command starts as %+v", running)
	}

	d.add(
		codexItem(`{"type":"CommandExecution","id":"c1","command":["HIDDEN"],"parsed_cmd":[{"type":"read","cmd":"HIDDEN","name":"/home/HIDDEN/main.go"}],"status":"completed","aggregated_output":"HIDDEN","duration":{"secs":1,"nanos":200000000}}`),
		codexLine("response_item", `{"type":"function_call_output","call_id":"c1","output":"HIDDEN"}`),
		codexCall("c2", `"name":"exec_command","arguments":"HIDDEN"`),
		codexItem(`{"type":"CommandExecution","id":"c2","command":["HIDDEN"],"parsed_cmd":[{"type":"unknown","cmd":"HIDDEN"}],"status":"failed","exit_code":1}`),
		codexCall("c3", `"namespace":"mcp__ahoy","name":"inbox","arguments":"HIDDEN"`),
		codexItem(`{"type":"McpToolCall","id":"c3","server":"ahoy","tool":"inbox","arguments":{"a":"HIDDEN"},"status":"completed","result":{"content":["HIDDEN"]}}`),
		codexCall("c4", `"name":"view_image","arguments":"{\"path\":\"/home/HIDDEN/boat.png\"}"`),
		codexLine("response_item", `{"type":"function_call_output","call_id":"c4","output":"HIDDEN"}`),
		codexItem(`{"type":"FileChange","id":"c5","changes":{"/home/HIDDEN/a.go":{"type":"add","content":"HIDDEN"}},"status":"declined"}`),
		codexItem(`{"type":"WebSearch","id":"c6","query":"HIDDEN","action":{"type":"open_page","url":"https://x.test/HIDDEN?key=HIDDEN"}}`),
		codexLine("response_item", `{"type":"custom_tool_call","call_id":"s1","namespace":"functions","name":"exec","input":"HIDDEN"}`),
		codexItem(`{"type":"CommandExecution","id":"exec-1","command":["HIDDEN"],"parsed_cmd":[],"status":"completed"}`),
		codexItem(`{"type":"FileChange","id":"exec-2","changes":{"a":{"HIDDEN":1},"b":{}},"status":"completed"}`),
		codexLine("response_item", `{"type":"custom_tool_call_output","call_id":"s1","output":"HIDDEN"}`),
		codexLine("response_item", `{"type":"custom_tool_call","call_id":"s2","namespace":"functions","name":"exec","input":"HIDDEN"}`),
		codexLine("response_item", `{"type":"custom_tool_call_output","call_id":"s2","output":"HIDDEN"}`),
		codexCall("c7", `"name":"exec_command","arguments":"HIDDEN"`),
		codexItem(`{"type":"Reasoning","id":"r","summary_text":["HIDDEN"],"raw_content":["HIDDEN"]}`),
		codexLine("response_item", `{"type":"message","role":"user","content":[{"type":"input_text","text":"HIDDEN"}]}`),
		codexLine("world_state", `{"state":"HIDDEN"}`),
		codexItem(`{"type":"AgentMessage","id":"m","content":[{"type":"Text","text":"Done"}]}`),
		codexLine("event_msg", `{"type":"turn_aborted","reason":"interrupted","duration_ms":3000}`),
		codexItem(`{"type":"UserMessage","id":"w","content":[{"type":"text","text":"You have a new message in Ahoy. Read your inbox with the ahoy inbox tool and handle it."}]}`),
		codexItem(`{"type":"UserMessage","id":"i","content":[{"type":"text","text":"look"},{"type":"local_image","path":"/home/HIDDEN/x.png"}]}`),
		codexLine("event_msg", `{"type":"task_complete","last_agent_message":null,"error":{"message":"{\"error\":{\"message\":\"the model is down\"}}"},"duration_ms":11}`),
		codexLine("event_msg", `{"type":"user_message","message":"as before","images":[]}`),
		codexLine("event_msg", `{"type":"agent_message","message":"as before too"}`),
		codexLine("event_msg", `{"type":"task_complete","last_agent_message":"HIDDEN","duration_ms":7}`),
	)
	order, got := []string{running.ID}, map[string]shownEntry{running.ID: running}
	o.until(t, "all of it", func(u shownUpdate) bool {
		for _, e := range u.Entries {
			if _, ok := got[e.ID]; !ok {
				order = append(order, e.ID)
			}
			got[e.ID] = e
		}
		last := got[order[len(order)-1]]
		return last.Kind == "end" && last.State == "done"
	})
	for len(o.raw) > 0 {
		if raw := <-o.raw; strings.Contains(raw, "HIDDEN") {
			t.Fatalf("sent %s", raw)
		}
	}
	want := []shownEntry{
		{Kind: "tool", Tool: "exec_command", Text: "main.go", State: "done", Millis: 1200},
		{Kind: "tool", Tool: "exec_command", State: "failed"},
		{Kind: "tool", Tool: "mcp__ahoy__inbox", State: "done"},
		{Kind: "tool", Tool: "view_image", Text: "boat.png", State: "done"},
		{Kind: "tool", Tool: "apply_patch", Text: "a.go", State: "stopped"},
		{Kind: "tool", Tool: "web_search", Text: "x.test", State: "done"},
		{Kind: "tool", Tool: "exec_command", State: "done"},
		{Kind: "tool", Tool: "apply_patch", Text: "2 files", State: "done"},
		{Kind: "tool", Tool: "exec", State: "done"},
		{Kind: "tool", Tool: "exec_command", State: "stopped"},
		{Kind: "answer", Text: "Done"},
		{Kind: "end", State: "stopped", Millis: 3000},
		{Kind: "woken"},
		{Kind: "said", Text: "look", Images: 1},
		{Kind: "end", Text: "the model is down", State: "failed", Millis: 11},
		{Kind: "said", Text: "as before"},
		{Kind: "answer", Text: "as before too"},
		{Kind: "end", State: "done", Millis: 7},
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

// Going back in a thread starts another log for it.
func TestTheLogInUseOfAThreadOfCodexIsFollowed(t *testing.T) {
	o := newOwner(t)
	d := newCodexDesk(t, o.URL, codexSaid("before"))
	o.look <- "v1"
	defer d.attach()()
	o.until(t, "the thread", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })

	d.log = d.logOf("2026-12-29T11-00-00-" + codexThread + "_01a2c404-0000-7441-ad04-5ba5ad754549")
	d.put(d.log, codexSaid("another way")+"\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(d.log, later, later); err != nil {
		t.Fatal(err)
	}
	u := o.until(t, "the other log", func(u shownUpdate) bool { return u.Reset })
	if len(u.Entries) != 1 || u.Entries[0].Text != "another way" {
		t.Fatalf("it goes on with %+v", u)
	}
}

func TestAThreadOfCodexThatCannotBeRead(t *testing.T) {
	o := newOwner(t)
	d := newCodexDesk(t, o.URL)
	d.put(d.log, "something else\n")
	o.look <- "v1"
	defer d.attach()()
	if u := o.until(t, "why", func(shownUpdate) bool { return true }); u.Status != "unreadable" || !u.Reset {
		t.Fatalf("sent %+v", u)
	}
}
