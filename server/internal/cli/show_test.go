package cli_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const at = `"at":"2026-12-28T10:00:00Z"`

type shownEntry struct {
	ID, Kind, Text, Tool, State string
	Images                      int
	Cut                         bool
	Millis                      int64 `json:"ms"`
}

type shownUpdate struct {
	View, Status, Title string
	Reset, More         bool
	Entries             []shownEntry
	Doing               struct{ What, Text string }
}

// owner is a server whose person looks at the view it is given.
type owner struct {
	*httptest.Server
	look   chan string // the view from now on
	seen   chan shownUpdate
	raw    chan string
	status chan int // of the next updates, instead of taking them
}

func newOwner(t *testing.T) *owner {
	t.Helper()
	o := &owner{look: make(chan string, 1), seen: make(chan shownUpdate, 1000), raw: make(chan string, 1000), status: make(chan int, 10)}
	view := ""
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mcp/session" && r.Header.Get("Ahoy-Session") == "":
			w.WriteHeader(http.StatusBadRequest)
		case r.URL.Path == "/mcp/session" && r.Method == http.MethodGet:
			select {
			case view = <-o.look: // only one asks at a time
			case <-time.After(10 * time.Millisecond):
			}
			_, _ = fmt.Fprintf(w, `{"view":%q,"entries":3}`, view)
		case r.URL.Path == "/mcp/session":
			select {
			case status := <-o.status:
				w.WriteHeader(status)
				return
			default:
			}
			raw, _ := io.ReadAll(r.Body)
			var u shownUpdate
			if err := json.Unmarshal(raw, &u); err != nil {
				t.Errorf("sent %s", raw)
			}
			o.raw <- string(raw)
			o.seen <- u
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/mcp" && r.Method == http.MethodPost:
			w.Header().Set("Mcp-Session-Id", "s")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(o.Close)
	return o
}

// until returns the first update that is what the test waits for.
func (o *owner) until(t *testing.T, what string, is func(shownUpdate) bool) shownUpdate {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case u := <-o.seen:
			if is(u) {
				return u
			}
		case <-timeout:
			t.Fatalf("%s was not sent", what)
		}
	}
}

// desk is a machine with rness, in a session with a log.
type rnessDesk struct {
	*machine
	t         *testing.T
	log, live string
	now       atomic.Pointer[string] // what the plugin has to say
}

func newRnessDesk(t *testing.T, server string, lines ...string) *rnessDesk {
	t.Helper()
	d := &rnessDesk{machine: newWaiter(t, server), t: t}
	d.Home = t.TempDir()
	d.Wait = pause(5 * time.Millisecond)
	d.live = filepath.Join(d.Dir, "chats", "one.session")
	d.log = filepath.Join(d.Home, ".rness", "sessions", "S1", "session.v1.jsonl")
	d.put(filepath.Join(d.Dir, "settings.json"), `{"show_sessions":true}`)
	d.put(d.log, "")
	d.add(lines...)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for ; t.Context().Err() == nil; time.Sleep(time.Millisecond) {
			if _, err := os.Stat(d.live + ".watched"); err != nil || d.now.Load() == nil {
				continue
			}
			_ = os.WriteFile(d.live+".part", []byte(*d.now.Load()), 0o600)
			_ = os.Rename(d.live+".part", d.live)
		}
	}()
	t.Cleanup(func() { <-stopped })
	return d
}

// says is what the plugin of rness writes, while it is asked to.
func (d *rnessDesk) says(what string) { d.now.Store(&what) }

func (d *rnessDesk) put(path, text string) {
	d.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		d.t.Fatal(err)
	}
}

func (d *rnessDesk) add(lines ...string) {
	d.t.Helper()
	f, err := os.OpenFile(d.log, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for _, l := range lines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			d.t.Fatal(err)
		}
	}
}

func (d *rnessDesk) open(args ...string) func() {
	tell, end := openMCP(d.t, d.machine, args...)
	tell(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	return end
}

func said(id, text string) string {
	return `{"id":"` + id + `",` + at + `,"type":"user/message","intent":"followup","content":[{"kind":"text","text":"` + text + `"}]}`
}

func TestMCPShowsTheSessionWhileItsOwnerLooks(t *testing.T) {
	o := newOwner(t)
	d := newRnessDesk(t, o.URL,
		`{"id":"0",`+at+`,"type":"session/title","title":"The launch"}`,
		said("1", "one"), said("2", "two"), said("3", "three"), said("4", "four"))
	defer d.open("--rness-session", d.live)()
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(d.live + ".watched"); err == nil || len(o.seen) != 0 {
		t.Fatalf("with nobody looking it sent %d and asked the plugin: %v", len(o.seen), err == nil)
	}

	o.look <- "v1"
	d.says(`{"session":"S1","what":"","since":0,"text":""}`)
	u := o.until(t, "the session", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	if u.View != "v1" || u.Title != "The launch" || !u.More || len(u.Entries) != 3 || u.Entries[0].Text != "two" {
		t.Fatalf("it starts with %+v", u)
	}

	d.says(`{"session":"S1","what":"writing","since":1798452000,"text":"I am on"}`)
	o.until(t, "what it writes", func(u shownUpdate) bool { return u.Doing.What == "writing" && u.Doing.Text == "I am on" })
	d.add(`{"id":"5",` + at + `,"type":"assistant/message","content":[{"kind":"text","text":"I am on it"}]}`)
	u = o.until(t, "the answer", func(u shownUpdate) bool { return len(u.Entries) > 0 })
	if u.Reset || u.Entries[0].Kind != "answer" || u.Entries[0].Text != "I am on it" || u.Doing.Text != "" {
		t.Fatalf("the answer, once and not twice: %+v", u)
	}

	o.status <- http.StatusBadGateway
	d.add(said("6", "six"))
	u = o.until(t, "it all again after a cut", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	if u.Entries[len(u.Entries)-1].Text != "six" {
		t.Fatalf("after a cut: %+v", u)
	}

	o.status <- http.StatusConflict
	d.add(said("6b", "again"))
	o.until(t, "it all again after a refusal", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })

	o.look <- ""
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(d.live + ".watched"); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the plugin still writes once nobody looks")
		}
	}
	for len(o.seen) > 0 {
		<-o.seen
	}
	d.add(said("7", "seven"))
	time.Sleep(50 * time.Millisecond)
	if len(o.seen) != 0 {
		t.Fatal("it sends once nobody looks")
	}
}

func TestMCPSaysWhyItDoesNotShowTheSession(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(d *rnessDesk) []string
		want    string
	}{
		"the person said no": {func(d *rnessDesk) []string {
			d.put(filepath.Join(d.Dir, "settings.json"), `{"show_sessions":false}`)
			return []string{"--rness-session", d.live}
		}, "off"},
		"set up before this existed": {func(d *rnessDesk) []string {
			_ = os.Remove(filepath.Join(d.Dir, "settings.json"))
			return []string{"--rness-session", d.live}
		}, "off"},
		"another agent":        {func(*rnessDesk) []string { return nil }, "unsupported"},
		"the plugin is silent": {func(d *rnessDesk) []string { return []string{"--rness-session", d.live} }, "unreadable"},
		"a log it does not know": {func(d *rnessDesk) []string {
			d.put(d.log, "something else\n")
			d.says(`{"session":"S1"}`)
			return []string{"--rness-session", d.live}
		}, "unreadable"},
		"a path instead of a session": {func(d *rnessDesk) []string {
			d.says(`{"session":"../sessions/S1"}`)
			return []string{"--rness-session", d.live}
		}, "unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOwner(t)
			d := newRnessDesk(t, o.URL, said("1", "secret"))
			o.look <- "v1"
			defer d.open(c.prepare(d)...)()
			u := o.until(t, "why", func(shownUpdate) bool { return true })
			if u.Status != c.want || !u.Reset || len(u.Entries) != 0 {
				t.Fatalf("sent %+v", u)
			}
		})
	}
}

func TestWhatIsShownOfASession(t *testing.T) {
	o := newOwner(t)
	d := newRnessDesk(t, o.URL, "")
	d.says(`{"session":"S1"}`)
	o.look <- "v1"
	defer d.open("--rness-session", d.live)()
	o.until(t, "the start", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	for len(o.raw) > 0 {
		<-o.raw
	}

	d.add(
		`{"id":"a",`+at+`,"type":"turn/started","turn":1}`,
		`{"id":"b",`+at+`,"type":"user/message","intent":"followup","content":[{"kind":"text","text":"You have a new message in Ahoy. Read your inbox with the ahoy inbox tool and handle it."}]}`,
		`{"id":"c",`+at+`,"type":"user/message","intent":"inject","source":{"kind":"hook","event":"x"},"content":[{"kind":"text","text":"HIDDEN"}]}`,
		`{"id":"d",`+at+`,"type":"user/message","intent":"followup","source":{"kind":"context","name":"x","identity":"y"},"content":[{"kind":"text","text":"HIDDEN"}]}`,
		`{"id":"e",`+at+`,"type":"user/message","intent":"steer","source":{"kind":"job_completion","id":"x"},"content":[{"kind":"text","text":"Job done\nHIDDEN"}]}`,
		`{"id":"f",`+at+`,"type":"user/message","intent":"steer","content":[{"kind":"text","text":"look"},{"kind":"image","attachment":{}}]}`,
		`{"id":"g",`+at+`,"type":"assistant/message","content":[{"kind":"thinking","text":"HIDDEN"},{"kind":"text","text":"Sure"},`+
			`{"kind":"tool_use","call":"t1","name":"Bash","args":{"command":"HIDDEN","description":"Run the tests"}},`+
			`{"kind":"tool_use","call":"t2","name":"Read","args":{"path":"/home/HIDDEN/main.go"}},`+
			`{"kind":"tool_use","call":"t3","name":"web_fetch","args":{"url":"https://x.test/HIDDEN?key=HIDDEN"}},`+
			`{"kind":"tool_use","call":"t4","name":"Write","args":{"content":"HIDDEN"}},`+
			`{"kind":"tool_use","call":"t5","name":"mcp__db__run","args":{"query":"HIDDEN","description":"HIDDEN","name":"HIDDEN"}}]}`,
		`{"id":"h",`+at+`,"type":"tool/result","call":"t1","is_error":false,"duration_ms":1200,"output":"HIDDEN","content":[{"kind":"text","text":"HIDDEN"}],"presentation":{"exit_code":1}}`,
		`{"id":"i",`+at+`,"type":"tool/result","call":"t2","is_error":false,"duration_ms":5,"output":"HIDDEN"}`,
		`{"id":"j",`+at+`,"type":"tool/result","call":"t3","is_error":true,"output":"HIDDEN"}`,
		`{"id":"k",`+at+`,"type":"assistant/attempt","outcome":{"kind":"error","message":"the model is down"}}`,
		`{"id":"l","at":"2026-12-28T10:00:03Z","type":"turn/ended","turn":1,"outcome":"failed"}`,
		said("m", strings.Repeat("é", 40<<10)),
	)
	got := map[string]shownEntry{}
	o.until(t, "all of it", func(u shownUpdate) bool {
		for _, e := range u.Entries {
			got[e.ID] = e
		}
		return got["m"].ID != ""
	})
	for len(o.raw) > 0 {
		if raw := <-o.raw; strings.Contains(raw, "HIDDEN") {
			t.Fatalf("sent %s", raw)
		}
	}
	for id, want := range map[string]shownEntry{
		"b":   {Kind: "woken"},
		"e":   {Kind: "note", Text: "Job done"},
		"f":   {Kind: "said", Text: "look", Images: 1},
		"g":   {Kind: "answer", Text: "Sure"},
		"g.0": {Kind: "tool", Tool: "Bash", Text: "Run the tests", State: "failed", Millis: 1200},
		"g.1": {Kind: "tool", Tool: "Read", Text: "main.go", State: "done", Millis: 5},
		"g.2": {Kind: "tool", Tool: "web_fetch", Text: "x.test", State: "failed"},
		"g.3": {Kind: "tool", Tool: "Write", State: "stopped"},
		"g.4": {Kind: "tool", Tool: "mcp__db__run", State: "stopped"},
		"l":   {Kind: "end", Text: "the model is down", State: "failed", Millis: 3000},
	} {
		if want.ID = id; got[id] != want {
			t.Errorf("%s: %+v, want %+v", id, got[id], want)
		}
	}
	if long := got["m"]; !long.Cut || len(long.Text) != 64<<10 {
		t.Errorf("a long text: cut %v, %d bytes", long.Cut, len(long.Text))
	}
	if len(got) != 11 {
		t.Errorf("%d entries", len(got))
	}
}

func TestALongLogIsReadFromItsEnd(t *testing.T) {
	o := newOwner(t)
	d := newRnessDesk(t, o.URL, said("1", "first"))
	filler := `{"id":"x",` + at + `,"type":"hook/result","stderr_summary":"` + strings.Repeat("x", 1<<20) + `"}`
	d.add(said("2", "two"), said("3", "three"), filler, filler, filler, said("4", "four"))
	d.says(`{"session":"S1"}`)
	o.look <- "v1"
	defer d.open("--rness-session", d.live)()
	u := o.until(t, "the end of it", func(u shownUpdate) bool { return u.Reset && u.Status == "shown" })
	if len(u.Entries) != 3 || u.Entries[0].Text != "two" || u.Entries[2].Text != "four" || !u.More {
		t.Fatalf("it starts with %+v", u)
	}
}
