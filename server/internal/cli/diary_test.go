package cli_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// work is what the pretend program tells of a turn. Its last piece says "end".
func work(session string, send func(any)) {
	tell := func(update map[string]any) {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": session, "update": update}})
	}
	piece := func(what, message, text string) {
		tell(map[string]any{"sessionUpdate": what, "messageId": message, "content": map[string]any{"type": "text", "text": text}})
	}
	piece("agent_thought_chunk", "1", "let me ")
	piece("agent_thought_chunk", "1", "see")
	tell(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "a", "title": "ls /data", "status": "pending", "rawInput": map[string]any{"command": "ls /data"}})
	tell(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "a", "status": "completed", "content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "```console\none.txt\n```"}}}})
	tell(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r", "title": "ahoy: reply", "status": "completed"})
	tell(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "b", "title": "mcp__shop__cancel: order 7"})
	tell(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "b", "status": "failed", "rawOutput": "closed"})
	tell(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c", "title": "never ends"})
	tell(map[string]any{"sessionUpdate": "plan", "entries": []any{}})
	piece("agent_message_chunk", "2", "end")
}

type toldEntry struct {
	ID, Kind, Text, Tool, State, Talk, By, Input, Output string
}

type toldUpdate struct {
	View        string
	Reset, More bool
	Entries     []toldEntry
	Talks       []struct{ ID, Title, Room, Thread, State string }
}

// watch collects what the office is shown until it has what the test waits for.
func (o *office) watch(t *testing.T, is func(all []toldEntry, talks map[string]string) bool) ([]toldEntry, toldUpdate) {
	t.Helper()
	var all []toldEntry
	var first toldUpdate
	talks := map[string]string{}
	for timeout := time.After(10 * time.Second); ; {
		select {
		case raw := <-o.shown:
			var u toldUpdate
			if err := json.Unmarshal([]byte(raw), &u); err != nil {
				t.Fatal(err)
			}
			if u.Reset {
				all, first = nil, u
			}
			for _, e := range u.Entries {
				known := false
				for i := range all {
					if all[i].ID == e.ID {
						all[i], known = e, true
					}
				}
				if !known {
					all = append(all, e)
				}
			}
			for _, x := range u.Talks {
				talks[x.ID] = x.State
			}
			if is(all, talks) {
				return all, first
			}
		case <-timeout:
			t.Fatalf("shown only %+v %v", all, talks)
		}
	}
}

func finished(times int) func([]toldEntry, map[string]string) bool {
	return func(all []toldEntry, talks map[string]string) bool {
		ends := 0
		for _, e := range all {
			if e.Kind == "end" {
				ends++
			}
		}
		for _, state := range talks {
			if state != "" {
				return false
			}
		}
		return ends == times
	}
}

func TestBotShowsWhatItDoesToWhoeverLooks(t *testing.T) {
	o := newOffice(t)
	o.look("v1", 100)
	o.say("1", "room", "general", "", "work say done", nil)
	r := startBot(t, o, t.TempDir())
	defer r.stop()
	o.next(t)
	all, _ := o.watch(t, finished(1))
	var got []string
	for _, e := range all {
		if e.Talk != "general/msg-1" {
			t.Errorf("%+v is of no conversation", e)
		}
		got = append(got, strings.Join([]string{e.Kind, e.By, e.Tool, e.Text, e.State, e.Input, e.Output}, "|"))
	}
	want := []string{
		"said|Ann||work say done|||", "thought|||let me see|||",
		"tool|||ls /data|done|{\n  \"command\": \"ls /data\"\n}|one.txt", "tool||mcp__ahoy__reply||done||", "tool||mcp__shop__cancel|order 7|failed||closed", "tool|||never ends|stopped||",
		"answer|||end|||", "reply|||done|||", "end||||done||",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("shown\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Whoever comes later sees the last of what happened before.
	o.look("v2", 2)
	last, first := o.watch(t, func(all []toldEntry, _ map[string]string) bool { return len(all) > 0 })
	if first.View != "v2" || !first.More || len(last) != 2 || last[0].Kind != "reply" || len(first.Talks) != 1 || first.Talks[0].Title != "#general" {
		t.Errorf("a new view starts with %+v", first)
	}
}

func TestBotSendsNothingWhileNobodyLooks(t *testing.T) {
	o := newOffice(t)
	o.say("1", "room", "general", "", "work say done", nil)
	r := startBot(t, o, t.TempDir())
	o.next(t)
	o.waitClosed(t, "1")
	r.stop()
	select {
	case raw := <-o.shown:
		t.Errorf("sent %s", raw)
	default:
	}
}

func TestBotForgetsTheOldest(t *testing.T) {
	o := newOffice(t)
	o.say("1", "room", "general", "", "chatter say done", nil)
	r := startBot(t, o, t.TempDir())
	defer r.stop()
	o.next(t)
	o.waitClosed(t, "1")
	o.look("v1", 5000)
	all, first := o.watch(t, finished(1))
	if len(all) != 1000 || !first.More || all[0].Kind != "thought" {
		t.Errorf("%d are kept, more %v", len(all), first.More)
	}
}

// chatter is a turn with more pieces than are kept.
func chatter(session string, send func(any)) {
	for i := range 1200 {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": session, "update": map[string]any{
			"sessionUpdate": "agent_thought_chunk", "messageId": fmt.Sprint(i), "content": map[string]any{"type": "text", "text": "hm"},
		}}})
	}
}
