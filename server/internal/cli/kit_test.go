package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// shop is an MCP server somewhere else, that asks for a key.
type shop struct {
	*httptest.Server
	mu     sync.Mutex
	key    string
	hangs  bool
	down   bool
	picky  bool // it says that the request is wrong, and not the key
	scant  bool // its key is not enough to use anything
	forget bool // it forgets the session of the next request
	seen   []http.Header
	done   []string
	server *mcp.Server
}

func newShop(t *testing.T, names ...string) *shop {
	t.Helper()
	o := &shop{key: "k1", server: mcp.NewServer(&mcp.Implementation{Name: "shop", Version: "1"}, &mcp.ServerOptions{Instructions: "Ask for the size."})}
	for _, name := range names {
		o.sells(name)
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return o.server }, nil)
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.seen = append(o.seen, r.Header.Clone())
		key, hangs, down, picky, scant := o.key, o.hangs, o.down, o.picky, o.scant
		if o.forget && r.Header.Get("Mcp-Session-Id") != "" {
			o.forget = false
			r.Header.Set("Mcp-Session-Id", "unknown")
		}
		o.mu.Unlock()
		switch {
		case hangs:
			_, _ = io.Copy(io.Discard, r.Body) // or it does not see that nobody waits
			<-r.Context().Done()
		case down:
			w.WriteHeader(http.StatusBadGateway)
		case scant && r.Method == http.MethodPost && bytes.Contains(peek(r), []byte("tools/call")):
			w.WriteHeader(http.StatusForbidden)
		case r.Header.Get("X-Api-Key") != key && picky:
			http.Error(w, "bad request: Authorization header is badly formatted", http.StatusBadRequest)
		case r.Header.Get("X-Api-Key") != key:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			h.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(func() { o.CloseClientConnections(); o.Close() })
	return o
}

// peek reads the body of a request, and leaves it there.
func peek(r *http.Request) []byte {
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return raw
}

func (o *shop) sells(name string) {
	mcp.AddTool(o.server, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, _ map[string]any) (*mcp.CallToolResult, any, error) {
		o.be(func(o *shop) { o.done = append(o.done, name) })
		if name == "tardy" {
			time.Sleep(300 * time.Millisecond)
		}
		return &mcp.CallToolResult{IsError: name == "broken", Content: []mcp.Content{&mcp.TextContent{Text: "from " + name}}}, nil, nil
	})
}

// calls says how many times something was done.
func (o *shop) calls(name string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, d := range o.done {
		if d == name {
			n++
		}
	}
	return n
}

func (o *shop) be(change func(*shop)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	change(o)
}

// give is what the bot has now. Each is a name, an address and a key.
func (o *office) give(mark string, all ...[3]string) {
	items := []map[string]any{}
	for i, a := range all {
		items = append(items, map[string]any{"id": fmt.Sprintf("t%d", i), "title": a[0], "url": a[1], "headers": map[string]string{"X-Api-Key": a[2]}, "at": mark})
	}
	raw, _ := json.Marshal(map[string]any{"mark": mark, "items": items})
	o.mu.Lock()
	defer o.mu.Unlock()
	o.kit = string(raw)
}

func (o *office) waitTried(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		o.mu.Lock()
		told := slices.Contains(o.tried, want)
		o.mu.Unlock()
		if told {
			return
		}
	}
	t.Fatalf("it never told %q: %v", want, o.tried)
}

func (o *office) asks(t *testing.T, id, text string) string {
	t.Helper()
	o.say(id, "dm", "d1", "", text, nil)
	said, _ := o.next(t)["body"].(string)
	return said
}

func TestABotUsesWhatItWasGiven(t *testing.T) {
	o, s := newOffice(t), newShop(t, "find", "buy", "broken")
	o.give("1", [3]string{"My Shop!", s.URL, "k1"})
	r := startBot(t, o, t.TempDir())
	if got := o.asks(t, "1", "lent"); got != "lent my_shop:broken,buy,find" {
		t.Fatalf("it has %q", got)
	}
	o.waitTried(t, "t0 ok 3")
	for id, want := range map[string]string{"find": "from find", "broken": "from broken", "steal": "there is no tool"} {
		if got := o.asks(t, "2"+id, "use my_shop "+id); !strings.Contains(got, want) {
			t.Errorf("%s: %q", id, got)
		}
	}
	// A server that starts again forgets its sessions, and nobody notices.
	s.be(func(s *shop) { s.forget = true })
	if got := o.asks(t, "3", "use my_shop find"); !strings.Contains(got, "from find") {
		t.Errorf("after it forgot the session: %q", got)
	}
	// Its key is good, but not for this.
	s.be(func(s *shop) { s.scant = true })
	if got := o.asks(t, "3b", "use my_shop find"); !strings.Contains(got, "is not enough for this") {
		t.Errorf("with a key that is short: %q", got)
	}
	s.be(func(s *shop) { s.scant = false })
	// Its key stopped working.
	s.be(func(s *shop) { s.key = "k2" })
	if got := o.asks(t, "4", "use my_shop find"); !strings.Contains(got, "person in charge") {
		t.Errorf("without its key: %q", got)
	}
	o.waitTried(t, "t0 denied 3")
	// Another key starts it again, in the same conversation.
	o.give("2", [3]string{"My Shop!", s.URL, "k2"})
	s.be(func(s *shop) { s.sells("return") })
	o.waitTried(t, "t0 ok 4")
	if got := o.asks(t, "5", "lent"); got != "lent my_shop:broken,buy,find,return" {
		t.Errorf("then it has %q", got)
	}
	o.give("3")
	for end := time.Now().Add(10 * time.Second); ; {
		got := o.asks(t, "6"+time.Now().String(), "lent")
		if got == "lent " {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("it still has %q", got)
		}
	}
	r.stop()
	if strings.Contains(r.log.String(), "k1") || strings.Contains(r.log.String(), "k2") {
		t.Errorf("the log has the key: %s", r.log)
	}
	s.be(func(s *shop) {
		for _, h := range s.seen {
			if h.Get("Authorization") != "" {
				t.Errorf("it was sent %v", h)
			}
		}
	})
}

// Ahoy renews the access of an account. The conversations go on as they were.
func TestAnAccessIsRenewedUnderABot(t *testing.T) {
	o, s := newOffice(t), newShop(t, "find")
	lend := func(mark, fresh, key string) {
		raw, _ := json.Marshal(map[string]any{"mark": mark, "items": []any{map[string]any{"id": "t0", "title": "Shop", "url": s.URL, "headers": map[string]string{"X-Api-Key": key}, "at": "1", "fresh": fresh}}})
		o.mu.Lock()
		defer o.mu.Unlock()
		o.kit = string(raw)
	}
	lend("1", "a", "k1")
	startBot(t, o, t.TempDir())
	if got := o.asks(t, "1", "use shop find"); !strings.Contains(got, "from find") {
		t.Fatalf("it got %q", got)
	}
	o.waitTried(t, "t0 ok 1")
	// It ends before its time in the middle of a use, which waits for the new one.
	s.be(func(s *shop) { s.key = "k2" })
	go func() {
		o.waitTried(t, "t0 denied 1")
		lend("2", "b", "k2")
	}()
	if got := o.asks(t, "2", "use shop find"); !strings.Contains(got, "from find") {
		t.Fatalf("it got %q", got)
	}
}

// Its uses may take longer than what this program asks of Ahoy.
func TestAToolMayTakeItsTime(t *testing.T) {
	o, s := newOffice(t), newShop(t, "tardy")
	o.give("1", [3]string{"Shop", s.URL, "k1"})
	hurry = 200 * time.Millisecond
	t.Cleanup(func() { hurry = 0 })
	startBot(t, o, t.TempDir())
	if got := o.asks(t, "1", "use shop tardy"); !strings.Contains(got, "from tardy") {
		t.Fatalf("it got %q", got)
	}
}

func TestABotGoesOnWithoutWhatDoesNotWork(t *testing.T) {
	for name, tc := range map[string]struct {
		is   func(*shop)
		told string
	}{
		"down":          {func(s *shop) { s.down = true }, "t0 unreachable 0"},
		"another key":   {func(s *shop) { s.key = "other" }, "t0 denied 0"},
		"half a key":    {func(s *shop) { s.key, s.picky = "other", true }, "t0 denied 0"},
		"never answers": {func(s *shop) { s.hangs = true }, "t0 unreachable 0"},
	} {
		t.Run(name, func(t *testing.T) {
			o, bad, good := newOffice(t), newShop(t, "find"), newShop(t, "find")
			bad.be(tc.is)
			o.give("1", [3]string{"Shop", bad.URL, "k1"}, [3]string{"Shop", good.URL, "k1"})
			startBot(t, o, t.TempDir())
			o.say("1", "dm", "d1", "", "lent", nil)
			select {
			case in := <-o.sent:
				if in["body"] != "lent shop:find" {
					t.Fatalf("it has %v", in)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the bot said nothing")
			}
			o.waitTried(t, tc.told)
			// It is there once it works.
			bad.be(func(s *shop) { s.down, s.hangs, s.key = false, false, "k1" })
			o.waitTried(t, "t0 ok 1")
			if got := o.asks(t, "2", "lent"); got != "lent shop:find shop_2:find" {
				t.Errorf("then it has %q", got)
			}
		})
	}
}

// What someone outside of the team writes reaches the model: it could talk it
// into using what the bot was given.
func TestSomeoneOutsideDoesNotReachWhatABotWasGiven(t *testing.T) {
	o, s := newOffice(t), newShop(t, "find")
	o.give("1", [3]string{"Shop", s.URL, "k1"})
	startBot(t, o, t.TempDir())
	if got := o.asks(t, "1", "lent"); got != "lent shop:find" {
		t.Fatalf("it has %q", got)
	}
	o.say("2", "room", "support", "root", "lent", map[string]any{"message": map[string]any{
		"id": "msg-2", "thread_id": "root", "body": "lent", "outside": "Ana", "by": map[string]any{"name": "Ana", "outside": true},
	}})
	if got := o.next(t)["body"]; got != "lent " {
		t.Fatalf("there it has %q", got)
	}
}

// Its key is for its address, and for no other that it names.
func TestAToolCannotSendItsKeyElsewhere(t *testing.T) {
	o, other := newOffice(t), newShop(t, "find")
	moved := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	t.Cleanup(moved.Close)
	o.give("1", [3]string{"Shop", moved.URL, "k1"})
	startBot(t, o, t.TempDir())
	o.waitTried(t, "t0 unreachable 0")
	other.be(func(s *shop) {
		if len(s.seen) > 0 {
			t.Fatalf("it went with %v", s.seen[0])
		}
	})
}
