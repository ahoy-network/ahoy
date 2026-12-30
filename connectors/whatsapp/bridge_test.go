package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

var (
	me    = types.NewJID("51900000001", types.DefaultUserServer)
	ana   = types.NewJID("51999888777", types.DefaultUserServer)
	anaID = types.NewJID("123456789012345", types.HiddenUserServer)
	group = types.NewJID("120363000000000001", types.GroupServer)
)

// pretendPhone is WhatsApp without WhatsApp.
type pretendPhone struct {
	mu      sync.Mutex
	numbers map[types.JID]types.JID
	content []byte
	fetches []error // of each try; then it works
	sends   []error
	sent    []sentMessage
	given   []byte
}

type sentMessage struct {
	to types.JID
	id string
	m  *waE2E.Message
}

func (p *pretendPhone) own() (types.JID, types.JID, string) { return me, meHidden, "The shop" }
func (p *pretendPhone) numberOf(_ context.Context, hidden types.JID) types.JID {
	return p.numbers[hidden]
}
func (p *pretendPhone) groupName(context.Context, types.JID) string { return "Family" }
func (p *pretendPhone) ready(ctx context.Context) error             { return ctx.Err() }

func next(errs *[]error) error {
	if len(*errs) == 0 {
		return nil
	}
	err := (*errs)[0]
	*errs = (*errs)[1:]
	return err
}

func (p *pretendPhone) fetch(_ context.Context, _ whatsmeow.DownloadableMessage, to whatsmeow.File) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := next(&p.fetches); err != nil {
		_, _ = to.Write([]byte("half of it"))
		return err
	}
	_, err := to.Write(p.content)
	return err
}

func (p *pretendPhone) give(_ context.Context, content io.Reader, _ whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	raw, err := io.ReadAll(content)
	p.given = raw
	return whatsmeow.UploadResponse{URL: "https://media", FileLength: uint64(len(raw))}, err
}

func (p *pretendPhone) send(_ context.Context, to types.JID, id string, m *waE2E.Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := next(&p.sends); err != nil {
		return err
	}
	p.sent = append(p.sent, sentMessage{to, id, m})
	return nil
}

// pretendAhoy keeps the contract, and refuses what it would.
type pretendAhoy struct {
	mu       sync.Mutex
	messages []message
	uploads  map[string][]byte
	sizes    map[string]int64
	settled  map[string]string
	outbox   []item
	trouble  []int // what the next requests answer instead
	lose     bool  // the next part arrives, and its answer does not
	paired   []pairing
	looking  int // how many more times someone waits for a code
	declared []setting
	chosen   settings
	problems []map[string]string
}

func (a *pretendAhoy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	refuse := func(status int, code string, received int64) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": code, "details": map[string]any{"received": received}}})
	}
	if len(a.trouble) > 0 {
		status := a.trouble[0]
		a.trouble = a.trouble[1:]
		refuse(status, "TROUBLE", 0)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/connect/v1")
	id := path[strings.LastIndex(path, "/")+1:]
	raw, _ := io.ReadAll(r.Body)
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	state := func(id string) upload {
		n := int64(len(a.uploads[id]))
		return upload{ID: id, Received: n, Ready: n == a.sizes[id], PartBytes: 4}
	}
	switch {
	case r.Header.Get("Authorization") != "Bearer key":
		refuse(http.StatusUnauthorized, "AUTHORIZATION", 0)
	case r.Method == http.MethodPost && path == "/messages":
		var m message
		_ = json.Unmarshal(raw, &m)
		a.messages = append(a.messages, m)
		answer(map[string]string{"id": "in-ahoy-" + m.ID})
	case r.Method == http.MethodPost && path == "/files":
		var f file
		_ = json.Unmarshal(raw, &f)
		id := f.Name
		a.sizes[id], a.uploads[id] = f.Size, nil
		answer(state(id))
	case path == "/pairing":
		if r.Method == http.MethodPut {
			var p pairing
			_ = json.Unmarshal(raw, &p)
			a.paired = append(a.paired, p)
		}
		a.looking--
		answer(wanted{Wanted: a.looking >= 0})
	case strings.HasPrefix(path, "/calls/"):
		var said struct{ State, Error string }
		_ = json.Unmarshal(raw, &said)
		a.settled[id] = strings.TrimSpace(said.State + " " + said.Error)
		w.WriteHeader(http.StatusNoContent)
	case path == "/settings":
		switch r.Method {
		case http.MethodPut:
			var said struct{ Settings []setting }
			_ = json.Unmarshal(raw, &said)
			a.declared = said.Settings
		case http.MethodPost:
			var said struct{ Problems map[string]string }
			_ = json.Unmarshal(raw, &said)
			a.problems = append(a.problems, said.Problems)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		values := map[string]string{}
		for _, s := range a.declared {
			values[s.ID] = s.Default
		}
		maps.Copy(values, a.chosen.Values)
		answer(settings{Revision: a.chosen.Revision, Values: values})
	case r.Method == http.MethodPut:
		at, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if at != len(a.uploads[id]) {
			refuse(http.StatusConflict, "CONFLICT", int64(len(a.uploads[id])))
			return
		}
		a.uploads[id] = append(a.uploads[id], raw...)
		if a.lose {
			a.lose = false
			refuse(http.StatusBadGateway, "LOST", 0)
			return
		}
		answer(state(id))
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/files/"):
		_, _ = w.Write([]byte("content of " + id))
	case r.Method == http.MethodGet && path == "/outbox":
		answer(map[string]any{"items": a.outbox, "calls": []any{}})
		a.outbox = nil
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/outbox/"):
		var said struct{ State, Error string }
		_ = json.Unmarshal(raw, &said)
		a.settled[id] = strings.TrimSpace(said.State + " " + said.Error)
		w.WriteHeader(http.StatusNoContent)
	default:
		refuse(http.StatusNotFound, "NOT_FOUND", 0)
	}
}

type world struct {
	t     *testing.T
	ahoy  *pretendAhoy
	phone *pretendPhone
	b     *bridge
}

func newWorld(t *testing.T, allowed string) *world {
	t.Helper()
	w := &world{t: t, ahoy: &pretendAhoy{uploads: map[string][]byte{}, sizes: map[string]int64{}, settled: map[string]string{}},
		phone: &pretendPhone{numbers: map[types.JID]types.JID{}, content: []byte("a photo")}}
	server := httptest.NewServer(w.ahoy)
	t.Cleanup(server.Close)
	s, err := openStore(t.Context(), t.TempDir())
	w.ok(err)
	t.Cleanup(func() { _ = s.close() })
	c, err := parseChats(allowed)
	w.ok(err)
	a := newAhoy(server.URL, "key")
	a.pause = time.Millisecond
	w.b = newBridge(a, s, t.TempDir())
	w.b.chats.Store(&c)
	w.b.apart = 0
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func text(s string) *waE2E.Message { return &waE2E.Message{Conversation: &s} }

func from(chat, sender types.JID, id string, m *waE2E.Message) *events.Message {
	return &events.Message{Message: m, Info: types.MessageInfo{
		MessageSource: types.MessageSource{Chat: chat, Sender: sender, IsGroup: chat.Server == types.GroupServer},
		ID:            id, PushName: "Ana", Timestamp: time.UnixMilli(1000),
	}}
}

func mine(e *events.Message) *events.Message {
	e.Info.IsFromMe, e.Info.Sender = true, me
	return e
}

func (w *world) arrive(all ...*events.Message) {
	w.t.Helper()
	for _, e := range all {
		w.ok(w.b.receive(w.t.Context(), w.phone, e))
	}
}

// deliver runs until nothing waits.
func (w *world) deliver() []message {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.b.deliver(ctx, w.phone) }()
	for {
		left, err := w.b.store.waiting(w.t.Context())
		w.ok(err)
		if len(left) == 0 {
			break
		}
		select {
		case err := <-done:
			w.t.Fatalf("it stopped: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
	w.ahoy.mu.Lock()
	defer w.ahoy.mu.Unlock()
	return w.ahoy.messages
}

func TestAConversationGoesToItsThread(t *testing.T) {
	w := newWorld(t, "")
	w.ahoy.trouble = []int{503, 429, 502}
	quoted := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("This one"), ContextInfo: &waE2E.ContextInfo{QuotedMessage: text("Which?\nTell me")}}}
	w.arrive(from(ana, ana, "1", text("Hello")), from(ana, ana, "1", text("Hello")), from(ana, ana, "2", quoted), mine(from(ana, me, "3", text("From the phone"))))
	got := w.deliver()
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	if m := got[0]; m.Thread != "51999888777" || m.ID != "51999888777/1" || m.Title != "Ana +51999888777" || *m.From != (person{"51999888777", "Ana"}) || m.Text != "Hello" || m.Team {
		t.Errorf("got %+v %+v", m, m.From)
	}
	if got[1].Text != "> Which? Tell me\n\nThis one" {
		t.Errorf("the quote: %q", got[1].Text)
	}
	if m := got[2]; !m.Team || *m.From != (person{"51900000001", "The shop"}) || m.Thread != "51999888777" {
		t.Errorf("from the phone: %+v %+v", m, m.From)
	}
}

// WhatsApp says who writes with a number, with a hidden address, or with both.
func TestAPersonKeepsTheirThread(t *testing.T) {
	w := newWorld(t, "")
	w.arrive(from(anaID, anaID, "1", text("hidden")))
	both := from(anaID, anaID, "2", text("both"))
	both.Info.SenderAlt = ana
	w.arrive(both, from(ana, ana, "3", text("number")))
	for _, m := range w.deliver() {
		if m.Thread != anaID.String() || m.From.ID != anaID.String() {
			t.Errorf("got %+v %+v", m, m.From)
		}
	}
	other := newWorld(t, "")
	other.phone.numbers[anaID] = ana
	other.arrive(from(anaID, anaID, "1", text("x")))
	if got := other.deliver(); got[0].Thread != "51999888777" {
		t.Errorf("a number that is known: %+v", got[0])
	}
}

func TestWhichChatsGoToTheChannel(t *testing.T) {
	status := from(types.StatusBroadcastJID, ana, "s", text("status"))
	self := mine(from(me, me, "me", text("note to self")))
	reaction := from(ana, ana, "r", &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("👍")}})
	luis := types.NewJID("51911111111", types.DefaultUserServer)
	for allowed, want := range map[string][]string{
		"":                                 {"51999888777", "51911111111"},
		"direct":                           {"51999888777", "51911111111"},
		"groups":                           {group.String()},
		"direct, groups":                   {"51999888777", "51911111111", group.String()},
		"+51 911-111-111":                  {"51911111111"},
		group.String() + ", +51 999888777": {"51999888777", group.String()},
	} {
		w := newWorld(t, allowed)
		w.arrive(status, self, reaction, from(ana, ana, "1", text("a")), from(luis, luis, "2", text("b")), from(group, ana, "3", text("c")))
		var got []string
		for _, m := range w.deliver() {
			got = append(got, m.Thread)
			if m.Thread == group.String() && (m.Title != "Family" || m.From.ID != "51999888777") {
				t.Errorf("in a group: %+v %+v", m, m.From)
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", allowed, got, want)
		}
	}
	if _, err := parseChats("everyone"); err == nil {
		t.Error("a word that means nothing was taken")
	}
}

func photo(size uint64) *waE2E.Message {
	return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("Do you have it?"), Mimetype: proto.String("image/jpeg"), FileLength: &size}}
}

func TestFilesThatArrive(t *testing.T) {
	w := newWorld(t, "")
	w.phone.fetches = []error{errors.New("cut")}
	w.ahoy.lose = true
	w.arrive(from(ana, ana, "1", photo(7)))
	got := w.deliver()
	if len(got) != 1 || !slices.Equal(got[0].Files, []string{"photo.jpg"}) || got[0].Text != "Do you have it?" || string(w.ahoy.uploads["photo.jpg"]) != "a photo" {
		t.Errorf("got %+v %q", got, w.ahoy.uploads)
	}
	for name, x := range map[string]struct {
		size    uint64
		fetches []error
		content []byte
		once    bool
		want    string
	}{
		"declared too large": {size: maxFile + 1, want: "too large"},
		"larger than said":   {size: 5, content: make([]byte, maxFile+33), want: "too large"},
		"gone":               {size: 5, fetches: []error{whatsmeow.ErrMediaDownloadFailedWith410}, want: "could not be downloaded"},
		"empty":              {size: 0, content: []byte{}, want: "empty"},
		"to be seen once":    {size: 5, once: true, want: "seen once"},
	} {
		w := newWorld(t, "")
		w.phone.fetches, w.phone.content = x.fetches, x.content
		e := from(ana, ana, "1", photo(x.size))
		e.IsViewOnce = x.once
		w.arrive(e, from(ana, ana, "2", text("still here")))
		got := w.deliver()
		if len(got) != 2 || len(got[0].Files) != 0 || !strings.Contains(got[0].Text, x.want) || got[1].Text != "still here" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// What Ahoy will never take does not stop the rest; a connector that was
// removed stops, and loses nothing.
func TestWhatAhoyRefuses(t *testing.T) {
	w := newWorld(t, "")
	w.ahoy.trouble = []int{400}
	w.arrive(from(ana, ana, "1", text("bad")), from(ana, ana, "2", text("good")))
	if got := w.deliver(); len(got) != 1 || got[0].Text != "good" {
		t.Errorf("got %+v", got)
	}
	w.b.ahoy.key = "removed"
	w.arrive(from(ana, ana, "3", text("later")))
	if err := known(w.b.deliver(t.Context(), w.phone)); !errors.Is(err, errKey) {
		t.Errorf("got %v", err)
	}
	if left, err := w.b.store.waiting(t.Context()); err != nil || len(left) != 1 {
		t.Errorf("it was lost: %v %v", left, err)
	}
}

func (w *world) reply(it item) {
	w.t.Helper()
	w.ok(w.b.reply(w.t.Context(), w.phone, it))
}

func TestAnswersGoOutOnce(t *testing.T) {
	w := newWorld(t, "")
	it := item{ID: "i-1", Thread: "51999888777", Text: "**Yes**, we have it", Files: []file{{ID: "f1", Name: "a.jpg", Type: "image/jpeg"}, {ID: "f2", Name: "b.pdf", Type: "application/pdf"}}}
	w.phone.sends = []error{nil, errors.New("cut")}
	w.reply(it) // the text goes, the photo does not
	if len(w.phone.sent) != 1 || len(w.ahoy.settled) != 0 {
		t.Fatalf("got %+v %v", w.phone.sent, w.ahoy.settled)
	}
	w.reply(it)
	w.reply(it) // Ahoy did not hear that it was sent
	if len(w.phone.sent) != 3 || w.ahoy.settled["i-1"] != "sent" {
		t.Fatalf("got %+v %v", w.phone.sent, w.ahoy.settled)
	}
	first, image, document := w.phone.sent[0], w.phone.sent[1].m.GetImageMessage(), w.phone.sent[2].m.GetDocumentMessage()
	if first.to != ana || first.m.GetConversation() != "*Yes*, we have it" || image == nil || document.GetFileName() != "b.pdf" || string(w.phone.given) != "content of f2" {
		t.Errorf("got %+v %v %v", first, image, document)
	}
	// WhatsApp tells the program what it sent itself.
	w.arrive(mine(from(ana, me, first.id, text("*Yes*, we have it"))))
	if got := w.deliver(); len(got) != 0 {
		t.Errorf("it came back: %+v", got)
	}
}

func TestAnswersThatCannotGo(t *testing.T) {
	cut := errors.New("cut")
	for name, x := range map[string]struct {
		thread string
		sends  []error
		times  int
		want   string
	}{
		"another service":  {thread: "order 1042", times: 1, want: "failed this conversation is not one of WhatsApp"},
		"no such number":   {thread: "519", sends: []error{fmt.Errorf("%w: x", whatsmeow.ErrRecipientNotOnWhatsApp)}, times: 1, want: "failed this number is not on WhatsApp"},
		"out of the group": {thread: group.String(), sends: []error{whatsmeow.ErrNoPermissionInGroup}, times: 1, want: "failed this number may not write in the group"},
		"while it is away": {thread: "519", sends: slices.Repeat([]error{whatsmeow.ErrNotConnected}, 9), times: 9, want: ""},
		"not yet":          {thread: "519", sends: slices.Repeat([]error{cut}, 9), times: tries - 1, want: ""},
		"never":            {thread: "519", sends: slices.Repeat([]error{cut}, 9), times: tries, want: "failed WhatsApp did not take it: cut"},
		"to a hidden one":  {thread: anaID.String(), times: 1, want: "sent"},
	} {
		w := newWorld(t, "")
		w.phone.sends = x.sends
		for range x.times {
			w.reply(item{ID: "i", Thread: x.thread, Text: "hi"})
		}
		if got := w.ahoy.settled["i"]; got != x.want {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}

func TestTheMarksOfWhatsApp(t *testing.T) {
	for in, want := range map[string]string{
		"**bold** and *soft* *twice* ~~no~~":    "*bold* and _soft_ _twice_ ~no~",
		"## Prices\n- one\n* two":               "*Prices*\n- one\n* two",
		"[the menu](https://x.pe/a)":            "the menu (https://x.pe/a)",
		"[https://x.pe](https://x.pe)":          "https://x.pe",
		"2*3*4 and `**code**`":                  "2*3*4 and `**code**`",
		"```\n# not a title\n**x**\n```\n**y**": "```\n# not a title\n**x**\n```\n*y*",
		"## **Both**":                           "*Both*",
		"snake_case_name":                       "snake_case_name",
	} {
		if got := written(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestWhatIsNotText(t *testing.T) {
	voice := &waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true), Mimetype: proto.String("audio/ogg; codecs=opus")}}
	if f := mediaOf(voice); f.name != "voice-message.ogg" {
		t.Errorf("got %+v", f)
	}
	for in, want := range map[string]string{"../../etc/passwd": "passwd", `C:\a\b.pdf`: "b.pdf", "": "document.pdf", "..": "document.pdf", "a\u202Efdp.exe": "afdp.exe"} {
		m := &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{FileName: proto.String(in), Mimetype: proto.String("application/pdf")}}
		if f := mediaOf(m); f.name != want {
			t.Errorf("%q: %q", in, f.name)
		}
	}
	card := &waE2E.Message{ContactMessage: &waE2E.ContactMessage{DisplayName: proto.String("Luis"), Vcard: proto.String("BEGIN:VCARD\nTEL;waid=519:+51 911\nEND:VCARD")}}
	if got := textOf(card); got != "[Contact] Luis +51 911" {
		t.Errorf("got %q", got)
	}
	edited := from(ana, ana, "1", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: text("size 39")}})
	w := newWorld(t, "")
	w.arrive(from(ana, ana, "1", text("size 38")), edited)
	if got := w.deliver(); len(got) != 2 || got[1].Text != "[Edited] size 39" {
		t.Errorf("got %+v", got)
	}
}
