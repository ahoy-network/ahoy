package filesvc_test

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/event/eventtest"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filemem"
	"github.com/ahoy-network/ahoy/server/internal/file/filesvc"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/txn"
)

type world struct {
	t      *testing.T
	svc    *filesvc.Service
	events *eventtest.Recorder
	now    time.Time
	tenant identity.TenantID
	ann    file.By
	laptop file.By // of ann
	spare  file.By // of ann
	bob    file.By
}

func newWorld(t *testing.T) *world {
	ann := file.By{User: identity.NewUserID()}
	w := &world{
		t: t, events: &eventtest.Recorder{}, now: time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC), tenant: identity.NewTenantID(), ann: ann,
		laptop: file.By{User: ann.User, Workspace: identity.NewWorkspaceID()}, spare: file.By{User: ann.User, Workspace: identity.NewWorkspaceID()},
		bob: file.By{User: identity.NewUserID()},
	}
	w.svc = filesvc.New(filemem.New(), filemem.NewStorage(), txn.Inline{}, w.events).WithClock(func() time.Time { return w.now })
	return w
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) refused(what string, err error, want errx.Type) {
	w.t.Helper()
	var e *errx.Error
	if !errors.As(err, &e) || e.Type != want {
		w.t.Fatalf("%s: want %s, got %v", what, want, err)
	}
}

func (w *world) upload(by file.By, name string, data []byte) file.File {
	w.t.Helper()
	f, err := w.svc.Start(w.t.Context(), w.tenant, by, file.Upload{Name: name, Size: int64(len(data))})
	w.ok(err)
	f, err = w.svc.Append(w.t.Context(), w.tenant, by, f.ID, file.Part{Data: data})
	w.ok(err)
	return f
}

func (w *world) set(change func(*file.Policy)) {
	w.t.Helper()
	p := file.DefaultPolicy()
	change(&p)
	_, err := w.svc.SetPolicy(w.t.Context(), w.tenant, w.ann.User, p)
	w.ok(err)
}

func (w *world) claim(by file.By, draft identity.DraftID, files ...file.File) error {
	c := file.Claim{By: by, Room: identity.NewRoomID(), Draft: draft}
	for _, f := range files {
		c.Files = append(c.Files, f.ID)
	}
	_, err := w.svc.Claim(w.t.Context(), w.tenant, c)
	return err
}

func (w *world) has(f file.File) bool {
	w.t.Helper()
	in, err := w.svc.Open(w.t.Context(), w.tenant, f.ID)
	if err != nil {
		w.refused("open", err, errx.TypeNotFound)
		return false
	}
	w.ok(in.Close())
	return true
}

func TestAFileArrivesInParts(t *testing.T) {
	w := newWorld(t)
	f, err := w.svc.Start(t.Context(), w.tenant, w.ann, file.Upload{Name: `C:\docs\pla` + "\u202e" + `n.pdf`, Size: 6})
	w.ok(err)
	if f.Name != "plan.pdf" {
		t.Fatalf("only the name, without what hides it: %q", f.Name)
	}
	put := func(by file.By, offset int64, data string) (file.File, error) {
		return w.svc.Append(t.Context(), w.tenant, by, f.ID, file.Part{Offset: offset, Data: []byte(data)})
	}
	_, err = put(w.ann, 3, "def")
	w.refused("a gap", err, errx.TypeConflict)
	_, err = put(w.bob, 0, "abc")
	w.refused("someone else", err, errx.TypeNotFound)
	_, err = put(w.laptop, 0, "abc")
	w.refused("an agent, for a file of its owner", err, errx.TypeNotFound)
	f, err = put(w.ann, 0, "abc")
	w.ok(err)
	if f.Ready() || w.has(f) {
		t.Fatal("half a file is not one")
	}
	w.refused("half a file", w.claim(w.ann, identity.DraftID{}, f), errx.TypeConflict)
	_, err = put(w.ann, 3, "defg")
	w.refused("more than it said", err, errx.TypeValidation)
	f, err = put(w.ann, 3, "def")
	w.ok(err)
	if !f.Ready() || f.Type != "" {
		t.Fatalf("complete, and no image: %+v", f)
	}
	// Nothing changes it once it is complete.
	if _, err = put(w.ann, 0, "XXX"); err != nil {
		t.Fatalf("a part again is harmless: %v", err)
	}
	in, err := w.svc.Open(t.Context(), w.tenant, f.ID)
	w.ok(err)
	if raw, _ := io.ReadAll(in); string(raw) != "abcdef" {
		t.Fatalf("content: %q", raw)
	}
}

func TestThumbnail(t *testing.T) {
	w := newWorld(t)
	noise := image.NewRGBA(image.Rect(0, 0, 900, 700))
	for i := range noise.Pix {
		noise.Pix[i] = byte(i * i >> 3)
		if i%4 == 3 {
			noise.Pix[i] = 255
		}
	}
	var picture bytes.Buffer
	w.ok((&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&picture, noise))
	whole := picture.Bytes()
	f, err := w.svc.Start(t.Context(), w.tenant, w.ann, file.Upload{Name: "photo.png", Size: int64(len(whole))})
	w.ok(err)
	_, _, err = w.svc.Thumbnail(t.Context(), w.tenant, f.ID)
	w.refused("half a file", err, errx.TypeNotFound)
	for at := 0; at < len(whole); at += file.PartBytes {
		_, err = w.svc.Append(t.Context(), w.tenant, w.ann, f.ID, file.Part{Offset: int64(at), Data: whole[at:min(at+file.PartBytes, len(whole))]})
		w.ok(err)
	}
	read := func(id identity.FileID) (file.Info, []byte) {
		t.Helper()
		info, in, err := w.svc.Thumbnail(t.Context(), w.tenant, id)
		w.ok(err)
		raw, err := io.ReadAll(in)
		w.ok(errors.Join(err, in.Close()))
		if int64(len(raw)) != info.Size {
			t.Fatalf("said %d bytes and gave %d", info.Size, len(raw))
		}
		return info, raw
	}
	// Many who open a conversation at once get the same one.
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() { _, _, _ = w.svc.Thumbnail(t.Context(), w.tenant, f.ID) })
	}
	all.Wait()
	small, raw := read(f.ID)
	if c, err := jpeg.DecodeConfig(bytes.NewReader(raw)); err != nil || c.Width != 771 || c.Height != 600 || small.Type != "image/jpeg" {
		t.Fatalf("%dx%d %+v %v", c.Width, c.Height, small, err)
	}

	light := w.upload(w.ann, "notes.txt", []byte("hello"))
	if info, raw := read(light.ID); string(raw) != "hello" || info.Type != "" {
		t.Fatalf("a file without one is itself: %+v", info)
	}
	_, _, err = w.svc.Thumbnail(t.Context(), identity.NewTenantID(), f.ID)
	w.refused("another tenant", err, errx.TypeNotFound)
	w.ok(w.svc.Cancel(t.Context(), w.tenant, w.ann, f.ID))
	_, _, err = w.svc.Thumbnail(t.Context(), w.tenant, f.ID)
	w.refused("a deleted one", err, errx.TypeNotFound)
}

func TestOnlyARealImageIsShown(t *testing.T) {
	w := newWorld(t)
	var picture bytes.Buffer
	w.ok(png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))))
	if f := w.upload(w.ann, "anything.bin", picture.Bytes()); f.Type != "image/png" || f.Width != 3 || f.Height != 2 {
		t.Fatalf("by its content: %+v", f)
	}
	for name, data := range map[string]string{"fake.png": "<script>alert(1)</script>", "drawing.svg": `<svg xmlns="http://www.w3.org/2000/svg"/>`, "cut.png": picture.String()[:12]} {
		if f := w.upload(w.ann, name, []byte(data)); f.Type != "" {
			t.Fatalf("%s is no image: %+v", name, f)
		}
	}
}

func TestWhatTheTeamAllows(t *testing.T) {
	w := newWorld(t)
	start := func(by file.By, size int64) error {
		_, err := w.svc.Start(t.Context(), w.tenant, by, file.Upload{Name: "a", Size: size})
		return err
	}
	w.refused("too large", start(w.ann, 26<<20), errx.TypeValidation)
	mine, its := w.upload(w.ann, "a", []byte("a")), w.upload(w.laptop, "b", []byte("b"))
	w.refused("an agent has to ask", w.claim(w.laptop, identity.DraftID{}, its), errx.TypeAuthorization)
	waiting := identity.NewDraftID()
	w.ok(w.claim(w.laptop, waiting, its))

	w.set(func(p *file.Policy) { p.People, p.Agents = false, file.AgentsNone })
	w.refused("people may not", start(w.ann, 1), errx.TypeAuthorization)
	w.refused("nor what was uploaded before", w.claim(w.ann, identity.DraftID{}, mine), errx.TypeAuthorization)
	w.refused("agents may not", start(w.laptop, 1), errx.TypeAuthorization)
	w.refused("nor what waited", w.claim(w.laptop, waiting, its), errx.TypeAuthorization)

	w.set(func(p *file.Policy) { p.Agents, p.MaxBytes, p.SpaceBytes = file.AgentsFree, 1<<20, 1<<20 })
	w.ok(w.claim(w.laptop, identity.DraftID{}, w.upload(w.laptop, "c", []byte("c"))))
	w.refused("no space left", start(w.ann, 1<<20), errx.TypeBusiness)
	if events := w.events.Types(); len(events) != 2 || events[0] != file.EventPolicyChanged {
		t.Fatalf("events: %v", events)
	}
	w.set(func(p *file.Policy) { p.Agents, p.MaxBytes, p.SpaceBytes = file.AgentsFree, 1<<20, 1<<20 })
	if len(w.events.Types()) != 2 {
		t.Fatal("the same policy changes nothing")
	}
	_, err := w.svc.SetPolicy(t.Context(), w.tenant, w.ann.User, file.Policy{Agents: "maybe", MaxBytes: 1 << 20, SpaceBytes: 1 << 30})
	w.refused("an unknown rule", err, errx.TypeValidation)
}

func TestTheStricterRuleApplies(t *testing.T) {
	for _, tc := range []struct{ team, own, want file.AgentRule }{
		{file.AgentsFree, file.AgentsAsk, file.AgentsAsk},
		{file.AgentsAsk, file.AgentsFree, file.AgentsAsk},
		{file.AgentsNone, file.AgentsFree, file.AgentsNone},
		{file.AgentsFree, file.AgentsNone, file.AgentsNone},
	} {
		if got := (file.Policy{Agents: tc.team}).ForAgent(tc.own); got != tc.want {
			t.Fatalf("%+v: %s", tc, got)
		}
	}
}

func TestAFileGoesOnce(t *testing.T) {
	w := newWorld(t)
	f, its := w.upload(w.ann, "a", []byte("a")), w.upload(w.laptop, "b", []byte("b"))
	w.refused("someone else's", w.claim(w.bob, identity.DraftID{}, f), errx.TypeNotFound)
	w.refused("another agent's", w.claim(w.spare, identity.NewDraftID(), its), errx.TypeNotFound)
	first := identity.NewDraftID()
	w.ok(w.claim(w.laptop, first, its))
	w.refused("in another draft", w.claim(w.laptop, identity.NewDraftID(), its), errx.TypeConflict)
	w.ok(w.claim(w.ann, first, its)) // the owner sends what their agent prepared

	w.ok(w.claim(w.ann, identity.DraftID{}, f))
	w.ok(w.claim(w.ann, identity.DraftID{}, f)) // a message that was not posted
	sent := identity.NewMessageID()
	w.ok(w.svc.KeepSent(t.Context(), w.tenant, sent, []identity.FileID{f.ID}))
	w.refused("sent", w.claim(w.ann, identity.DraftID{}, f), errx.TypeConflict)
	w.ok(w.svc.Cancel(t.Context(), w.tenant, w.ann, f.ID))
	if !w.has(f) {
		t.Fatal("what was sent is not cancelled")
	}
	w.ok(w.svc.DropSent(t.Context(), w.tenant, identity.NewMessageID(), []identity.FileID{f.ID}))
	if !w.has(f) {
		t.Fatal("another message does not take it away")
	}
	for range 2 {
		w.ok(w.svc.DropSent(t.Context(), w.tenant, sent, []identity.FileID{f.ID}))
	}
	if w.has(f) {
		t.Fatal("it goes with its message")
	}
}

func TestWhatNobodySentGoes(t *testing.T) {
	w := newWorld(t)
	forgotten, waiting, dropped := w.upload(w.ann, "a", []byte("a")), w.upload(w.laptop, "b", []byte("b")), w.upload(w.laptop, "c", []byte("c"))
	draft := identity.NewDraftID()
	w.ok(w.claim(w.laptop, draft, waiting, dropped))
	w.ok(w.svc.KeepWaiting(t.Context(), w.tenant, draft, []identity.FileID{waiting.ID, dropped.ID}))
	w.ok(w.svc.DropWaiting(t.Context(), w.tenant, draft, []identity.FileID{dropped.ID}))
	w.now = w.now.Add(file.Unsent)
	fresh := w.upload(w.ann, "d", []byte("d"))
	if w.has(forgotten) || w.has(dropped) || !w.has(waiting) || !w.has(fresh) {
		t.Fatal("only what waits, and what is new, stays")
	}
	if used, err := w.svc.Used(t.Context(), w.tenant); err != nil || used != 2 {
		t.Fatalf("used: %d %v", used, err)
	}
	w.ok(w.svc.Cancel(t.Context(), w.tenant, w.ann, fresh.ID))
	w.ok(w.svc.Cancel(t.Context(), w.tenant, w.ann, fresh.ID))
	if w.has(fresh) {
		t.Fatal("cancelled")
	}
}

func TestADeletedRoomTakesItsFiles(t *testing.T) {
	w := newWorld(t)
	f, g := w.upload(w.ann, "a", []byte("a")), w.upload(w.ann, "b", []byte("b"))
	in := identity.NewRoomID()
	for room, x := range map[identity.RoomID]file.File{in: f, identity.NewRoomID(): g} {
		_, err := w.svc.Claim(t.Context(), w.tenant, file.Claim{By: w.ann, Room: room, Files: []identity.FileID{x.ID}})
		w.ok(err)
	}
	w.ok(w.svc.ForgetRoom(t.Context(), w.tenant, in))
	if w.has(f) || !w.has(g) {
		t.Fatal("only the ones of that room")
	}
}
