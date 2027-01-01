package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const (
	// maxFile is what Ahoy takes, unless its server chose less.
	maxFile = 25 << 20
	// atOnce is how many conversations go to Ahoy at the same time.
	atOnce = 4
	// tries is how many times something that fails without a clear reason is
	// tried before giving up.
	tries = 5
	// apart is the least time between two messages that are sent. WhatsApp
	// blocks numbers that write as a machine does.
	apart = 1200 * time.Millisecond
)

// phone is what the connector asks of WhatsApp.
type phone interface {
	// own returns the addresses of the number that is linked, and its name.
	own() (number, hidden types.JID, name string)
	// numberOf returns the number behind a hidden address, if it is known.
	numberOf(ctx context.Context, hidden types.JID) types.JID
	groupName(ctx context.Context, group types.JID) string
	fetch(ctx context.Context, from whatsmeow.DownloadableMessage, to whatsmeow.File) error
	give(ctx context.Context, content io.Reader, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	send(ctx context.Context, to types.JID, id string, m *waE2E.Message) error
	// ready waits until messages can be sent.
	ready(ctx context.Context) error
}

// bridge carries messages both ways.
type bridge struct {
	ahoy   *ahoy
	store  *store
	chats  atomic.Pointer[chats] // who runs it may change them at any moment
	dir    string                // for files on their way
	came   chan struct{}
	apart  time.Duration
	failed map[string]int // the tries of each item
	last   time.Time
	// problem is why no phone is linked, for who links one.
	problem string
}

func newBridge(a *ahoy, s *store, dir string) *bridge {
	return &bridge{ahoy: a, store: s, dir: dir, came: make(chan struct{}, 1), apart: apart, failed: map[string]int{}}
}

// who returns the id that a person has in Ahoy and, when it is known, their
// number. The id is the number, or the hidden address of whoever shows no other.
func (b *bridge) who(ctx context.Context, p phone, addresses ...types.JID) (id, number string, err error) {
	var known []string
	var hidden string
	add := func(j types.JID) {
		if j.IsEmpty() {
			return
		}
		if j.Server == types.DefaultUserServer && number == "" {
			number = j.User
		}
		if j.Server == types.HiddenUserServer && hidden == "" {
			hidden = j.String()
		}
		if text := j.String(); !slices.Contains(known, text) {
			known = append(known, text)
		}
	}
	for _, j := range addresses {
		j = j.ToNonAD()
		add(j)
		if j.Server == types.HiddenUserServer {
			add(p.numberOf(ctx, j).ToNonAD())
		}
	}
	id = number
	if id == "" {
		id = hidden
	}
	if id == "" {
		return "", "", errors.New("a message of nobody")
	}
	id, err = b.store.identify(ctx, known, id)
	return id, number, err
}

func same(a, b types.JID) bool {
	return !a.IsEmpty() && !b.IsEmpty() && a.User == b.User && a.Server == b.Server
}

// receive writes down a message of WhatsApp. Only then may WhatsApp forget it:
// with an error it delivers it again.
func (b *bridge) receive(ctx context.Context, p phone, e *events.Message) error {
	info := e.Info
	chat := info.Chat.ToNonAD()
	group := chat.Server == types.GroupServer
	if !group && chat.Server != types.DefaultUserServer && chat.Server != types.HiddenUserServer {
		return nil // a status, a channel of WhatsApp or its assistant
	}
	number, hidden, own := p.own()
	if !group && (same(chat, number.ToNonAD()) || same(chat, hidden.ToNonAD())) {
		return nil // what one writes to oneself
	}
	if info.IsFromMe {
		if sent, err := b.store.wasSent(ctx, info.ID); err != nil || sent {
			return err
		}
	}

	m, id, before := e.Message, info.ID, ""
	from := origin{Chat: chat.String(), Sender: info.Sender.ToNonAD().String(), Message: info.ID}
	if change := m.GetProtocolMessage(); change.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT && change.GetEditedMessage() != nil {
		m, before = change.GetEditedMessage(), "[Edited] "
		id = fmt.Sprintf("%s-%d", id, info.Timestamp.UnixMilli())
		if first := change.GetKey().GetID(); first != "" {
			from.Message = first
		}
	}
	text, attached := textOf(m), mediaOf(m)
	if e.IsViewOnce {
		// Its sender chose that it is not kept.
		text, attached = "[Something to be seen once: open it in the phone]", nil
	}
	if before != "" {
		attached = nil // the same file as before
	}
	if text == "" && attached == nil {
		return nil
	}

	out := arrival{Message: message{Text: quoteOf(m) + before + text}}
	if text == "" {
		out.Message.Text = strings.TrimSpace(quoteOf(m))
	}
	allowed := b.chats.Load()
	if group {
		out.Message.Thread = chat.String()
		if !allowed.take(out.Message.Thread, true) {
			return nil
		}
		out.Message.Title = line(p.groupName(ctx, chat), maxTitle)
		out.Message.Quiet = !allowed.hearAll && !addresses(m, number, hidden)
	} else {
		other := []types.JID{chat, info.SenderAlt}
		if info.IsFromMe {
			other[1] = info.RecipientAlt
		}
		thread, number, err := b.who(ctx, p, other...)
		if err != nil {
			return err
		}
		if !allowed.take(thread, false) && (number == "" || !allowed.take(number, false)) {
			return nil
		}
		out.Message.Thread = thread
		if number != "" {
			out.Message.Title = "+" + number
		}
		if name := line(info.PushName, maxName); name != "" && !info.IsFromMe {
			out.Message.Title = strings.TrimSpace(name + " " + out.Message.Title)
		}
	}
	out.Message.ID = clip(out.Message.Thread+"/"+id, 200)

	if info.IsFromMe {
		out.Message.Team = true
		if own = line(own, maxName); own == "" {
			own = "WhatsApp"
		}
		out.Message.From = &person{ID: number.User, Name: own}
	} else {
		writer, number, err := b.who(ctx, p, info.Sender, info.SenderAlt)
		if err != nil {
			return err
		}
		name := line(info.PushName, maxName)
		if name == "" && number != "" {
			name = "+" + number
		}
		if name == "" {
			name = "Someone"
		}
		out.Message.From = &person{ID: writer, Name: name}
		if !out.Message.Quiet {
			out.Message.Wait = allowed.wait
		}
		out.Origin = &from
	}
	if attached != nil {
		raw, err := proto.Marshal(m)
		if err != nil {
			return err
		}
		out.Media = raw
	}
	if err := b.store.keep(ctx, out); err != nil {
		return err
	}
	b.wake()
	return nil
}

func (b *bridge) wake() {
	select {
	case b.came <- struct{}{}:
	default:
	}
}

// deliver takes to Ahoy what is written down, each conversation in its order,
// until ctx ends or Ahoy no longer knows the connector.
func (b *bridge) deliver(ctx context.Context, p phone) error {
	for {
		first, err := b.store.waiting(ctx)
		if err != nil {
			return err
		}
		if len(first) == 0 {
			select {
			case <-b.came:
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		var all sync.WaitGroup
		wrong := make([]error, len(first))
		slots := make(chan struct{}, atOnce)
		for i, a := range first {
			slots <- struct{}{}
			all.Go(func() {
				defer func() { <-slots }()
				wrong[i] = b.bring(ctx, p, a)
			})
		}
		all.Wait()
		if err := errors.Join(wrong...); err != nil {
			return err
		}
	}
}

func (b *bridge) bring(ctx context.Context, p phone, a arrival) error {
	if len(a.Media) > 0 {
		id, note, err := b.carry(ctx, p, a)
		if err != nil {
			return err
		}
		if id != "" {
			a.Message.Files = []string{id}
		} else {
			a.Message.Text = strings.TrimSpace(a.Message.Text + "\n" + note)
		}
	}
	id, err := b.ahoy.post(ctx, a.Message)
	if err != nil {
		if final(err) {
			return err
		}
		slog.Error("Ahoy does not take a message, and it is left out", "id", a.Message.ID, "error", err)
	} else if a.Origin != nil {
		if err := b.store.markBrought(ctx, id, *a.Origin); err != nil {
			return err
		}
	}
	return b.store.drop(ctx, a)
}

// final is an error that stops the connector: it was removed, or it is closing.
func final(err error) bool {
	var no *refusal
	return !errors.As(err, &no) || no.Status == http.StatusUnauthorized
}

// room is a file that refuses to grow past what is kept, whatever size its
// sender declared.
type room struct {
	whatsmeow.File
	most int64
}

var errTooLarge = errors.New("it is too large")

func (r room) Write(p []byte) (int, error) {
	at, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	if at+int64(len(p)) > r.most {
		return 0, errTooLarge
	}
	return r.File.Write(p)
}

func (r room) WriteAt(p []byte, at int64) (int, error) {
	if at+int64(len(p)) > r.most {
		return 0, errTooLarge
	}
	return r.File.WriteAt(p, at)
}

func (b *bridge) temp() (*os.File, func(), error) {
	f, err := os.CreateTemp(b.dir, "file-*")
	if err != nil {
		return nil, nil, err
	}
	return f, func() { _ = f.Close(); _ = os.Remove(f.Name()) }, nil
}

// carry takes the file of an arrival to Ahoy, or returns what to say in its place.
func (b *bridge) carry(ctx context.Context, p phone, a arrival) (id, note string, err error) {
	m := &waE2E.Message{}
	if err := proto.Unmarshal(a.Media, m); err != nil {
		return "", "", err
	}
	f := mediaOf(m)
	if f == nil {
		return "", "[A file that could not be read]", nil
	}
	lost := func(why string) string { return fmt.Sprintf("[%s: %s. Open it in the phone]", f.name, why) }
	if f.size > maxFile {
		return "", lost("too large"), nil
	}
	to, done, err := b.temp()
	if err != nil {
		return "", "", err
	}
	defer done()
	for try := 1; ; try++ {
		if err := to.Truncate(0); err != nil {
			return "", "", err
		}
		if _, err := to.Seek(0, io.SeekStart); err != nil {
			return "", "", err
		}
		// What comes is the file with its padding and its signature.
		err := p.fetch(ctx, f.of, room{File: to, most: maxFile + 32})
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if errors.Is(err, errTooLarge) {
			return "", lost("too large"), nil
		}
		gone := errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith403) || errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith404) || errors.Is(err, whatsmeow.ErrMediaDownloadFailedWith410)
		if gone || try == tries {
			slog.Warn("a file of WhatsApp could not be downloaded", "id", a.Message.ID, "error", err)
			return "", lost("it could not be downloaded"), nil
		}
		if !sleep(ctx, time.Duration(try)*b.ahoy.pause) {
			return "", "", ctx.Err()
		}
	}
	size, err := to.Seek(0, io.SeekEnd)
	if err != nil {
		return "", "", err
	}
	if size == 0 {
		return "", lost("it is empty"), nil
	}
	id, err = b.ahoy.upload(ctx, f.name, size, to)
	if err != nil {
		if final(err) {
			return "", "", err
		}
		slog.Warn("Ahoy does not take a file", "id", a.Message.ID, "error", err)
		return "", lost("Ahoy does not take it"), nil
	}
	return id, "", nil
}

// answer sends what Ahoy has for outside, until ctx ends or Ahoy no longer
// knows the connector. While WhatsApp is away nothing is asked for.
func (b *bridge) answer(ctx context.Context, p phone) error {
	for {
		if err := p.ready(ctx); err != nil {
			return err
		}
		todo, err := b.ahoy.outbox(ctx)
		if err != nil {
			return err
		}
		// Calls first: an agent waits for them, and not for long.
		for _, c := range todo.Calls {
			if err := b.do(ctx, p, c); err != nil {
				return err
			}
		}
		for _, it := range todo.Items {
			if err := b.reply(ctx, p, it); err != nil {
				return err
			}
		}
	}
}

// reply sends one item. One that fails without a clear reason is left without
// an answer, and Ahoy gives it again.
func (b *bridge) reply(ctx context.Context, p phone, it item) error {
	problem := ""
	if err := b.sendItem(ctx, p, it); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var no *refusal
		switch {
		case errors.As(err, &no) && no.Status == http.StatusUnauthorized:
			return err
		case errors.As(err, &no) && no.Status == http.StatusNotFound:
			return nil // it was taken back
		case errors.Is(err, whatsmeow.ErrNotConnected), errors.Is(err, whatsmeow.ErrNotLoggedIn):
			return nil // it is not the message
		case errors.Is(err, errNoChat):
			problem = "this conversation is not one of WhatsApp"
		case errors.Is(err, whatsmeow.ErrRecipientNotOnWhatsApp):
			problem = "this number is not on WhatsApp"
		case errors.Is(err, whatsmeow.ErrNoPermissionInGroup):
			problem = "this number may not write in the group"
		default:
			b.failed[it.ID]++
			slog.Warn("WhatsApp did not take a message", "id", it.ID, "try", b.failed[it.ID], "error", err)
			if b.failed[it.ID] < tries {
				return nil
			}
			problem = "WhatsApp did not take it: " + err.Error()
		}
	}
	delete(b.failed, it.ID)
	return b.ahoy.settle(ctx, it.ID, problem)
}

var errNoChat = errors.New("no such chat")

// chatOf returns where a thread is, which is what its name says.
func chatOf(thread string) (types.JID, error) {
	if thread != "" && strings.Trim(thread, "0123456789") == "" {
		return types.NewJID(thread, types.DefaultUserServer), nil
	}
	j, err := types.ParseJID(thread)
	if err != nil || j.User == "" || (j.Server != types.GroupServer && j.Server != types.HiddenUserServer) {
		return types.JID{}, errNoChat
	}
	return j, nil
}

// idOf is the id in WhatsApp of a part of an item. It is always the same, so
// one that is sent twice is shown once.
func idOf(item string, part int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s/%d", item, part))
	return whatsmeow.WebMessageIDPrefix + strings.ToUpper(hex.EncodeToString(sum[:9]))
}

func (b *bridge) sendItem(ctx context.Context, p phone, it item) error {
	to, err := chatOf(it.Thread)
	if err != nil {
		return err
	}
	text := written(it.Text)
	for part := range len(it.Files) + 1 {
		id := idOf(it.ID, part)
		if sent, err := b.store.wasSent(ctx, id); err != nil {
			return err
		} else if sent || (part == 0 && text == "") {
			continue
		}
		m := &waE2E.Message{Conversation: proto.String(text)}
		if part > 0 {
			if m, err = b.fileMessage(ctx, p, it.Files[part-1]); err != nil {
				return err
			}
		}
		if err := b.send(ctx, p, to, id, m); err != nil {
			return err
		}
		if err := b.store.markSent(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// send sends a message to WhatsApp, some time after the one before.
func (b *bridge) send(ctx context.Context, p phone, to types.JID, id string, m *waE2E.Message) error {
	if wait := time.Until(b.last.Add(b.apart + rand.N(b.apart/2+1))); wait > 0 && !sleep(ctx, wait) {
		return ctx.Err()
	}
	if err := p.send(ctx, to, id, m); err != nil {
		return err
	}
	b.last = time.Now()
	return nil
}

// fileMessage takes a file to WhatsApp, and returns the message that shows it.
func (b *bridge) fileMessage(ctx context.Context, p phone, f file) (*waE2E.Message, error) {
	content, done, err := b.temp()
	if err != nil {
		return nil, err
	}
	defer done()
	if err := b.ahoy.download(ctx, f.ID, content); err != nil {
		return nil, err
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	image := f.Type == "image/jpeg" || f.Type == "image/png" // it shows no other
	kind := whatsmeow.MediaDocument
	if image {
		kind = whatsmeow.MediaImage
	}
	up, err := p.give(ctx, content, kind)
	if err != nil {
		return nil, err
	}
	mimetype := f.Type
	if mimetype == "" {
		mimetype = "application/octet-stream"
	}
	if image {
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
			URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, Mimetype: &mimetype,
			FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: &up.FileLength,
		}}, nil
	}
	return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		URL: &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey, Mimetype: &mimetype,
		FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: &up.FileLength, FileName: &f.Name, Title: &f.Name,
	}}, nil
}
