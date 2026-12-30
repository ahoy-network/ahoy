package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

const (
	// sendWithin is how long WhatsApp has to take a message.
	sendWithin = time.Minute
	// keepWithin is how long writing down a message may take.
	keepWithin = 30 * time.Second

	// linkAgain is between one try to link a phone and the next.
	linkAgain = 3 * time.Second

	replacedPause, mostReplaced = 30 * time.Second, 10 * time.Minute
)

// line of the library in the log of the program.
type libraryLog struct{}

func (libraryLog) Warnf(m string, a ...any)  { slog.Warn("whatsapp: " + fmt.Sprintf(m, a...)) }
func (libraryLog) Errorf(m string, a ...any) { slog.Error("whatsapp: " + fmt.Sprintf(m, a...)) }
func (libraryLog) Infof(m string, a ...any)  { slog.Debug("whatsapp: " + fmt.Sprintf(m, a...)) }
func (libraryLog) Debugf(string, ...any)     {}
func (l libraryLog) Sub(string) waLog.Logger { return l }

// device is the number that is linked, as another device of it.
type device struct {
	client *whatsmeow.Client

	mu     sync.Mutex
	groups map[types.JID]string
}

var _ phone = (*device)(nil)

func (d *device) own() (number, hidden types.JID, name string) {
	return d.client.Store.GetJID(), d.client.Store.GetLID(), d.client.Store.PushName
}

func (d *device) numberOf(ctx context.Context, hidden types.JID) types.JID {
	number, err := d.client.Store.LIDs.GetPNForLID(ctx, hidden)
	if err != nil {
		return types.JID{}
	}
	return number
}

func (d *device) groupName(ctx context.Context, group types.JID) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if name, known := d.groups[group]; known {
		return name
	}
	info, err := d.client.GetGroupInfo(ctx, group)
	if err != nil {
		return "A group of WhatsApp"
	}
	d.groups[group] = info.Name
	return info.Name
}

func (d *device) fetch(ctx context.Context, from whatsmeow.DownloadableMessage, to whatsmeow.File) error {
	return d.client.DownloadToFile(ctx, from, to)
}

func (d *device) give(ctx context.Context, content io.Reader, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	return d.client.UploadReader(ctx, content, nil, kind)
}

func (d *device) send(ctx context.Context, to types.JID, id string, m *waE2E.Message) error {
	ctx, cancel := context.WithTimeout(ctx, sendWithin)
	defer cancel()
	_, err := d.client.SendMessage(ctx, to, m, whatsmeow.SendRequestExtra{ID: id})
	return err
}

func (d *device) ready(ctx context.Context) error {
	for !d.client.IsConnected() || !d.client.IsLoggedIn() {
		if !sleep(ctx, time.Second) {
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// ending is why a session with WhatsApp is over.
type ending struct {
	say   string // to the channel, when someone has to do something
	pause time.Duration
	other bool // another program has the same keys
	old   bool // WhatsApp wants a newer version
	// problem is why no phone is linked, for who links one.
	problem string
}

// keep holds the number linked and connected until ctx ends, or Ahoy no longer
// knows the connector.
func (b *bridge) keep(ctx context.Context, keys *sqlstore.Container) error {
	replaced := replacedPause
	for {
		end, err := b.session(ctx, keys)
		if err != nil {
			return err
		}
		if end.say != "" {
			slog.Error(end.say)
			notice := message{ID: fmt.Sprintf("whatsapp-%d", time.Now().Unix()), Text: end.say}
			if _, err := b.ahoy.post(ctx, notice); err != nil && final(err) {
				return err
			}
		}
		if end.problem != "" {
			b.problem = end.problem
		}
		if end.old {
			if version, err := whatsmeow.GetLatestVersion(ctx, nil); err == nil {
				wastore.SetWAVersion(*version)
			}
		}
		if end.other {
			end.pause, replaced = replaced, min(2*replaced, mostReplaced)
			slog.Error("another program is connected with the same keys", "again_in", end.pause)
		}
		if !sleep(ctx, end.pause) {
			return ctx.Err()
		}
	}
}

// session is one connection to WhatsApp, which the library renews by itself
// when the network fails.
func (b *bridge) session(ctx context.Context, keys *sqlstore.Container) (ending, error) {
	stored, err := keys.GetFirstDevice(ctx)
	if err != nil {
		return ending{}, fmt.Errorf("read the keys of WhatsApp: %w", err)
	}
	client := whatsmeow.NewClient(stored, libraryLog{})
	// WhatsApp forgets a message once it is told that it arrived, and that is
	// when it is written down here.
	client.SynchronousAck, client.EnableDecryptedEventBuffer, client.InitialAutoReconnect = true, true, true
	d := &device{client: client, groups: map[types.JID]string{}}
	ended := make(chan ending, 1)
	end := func(e ending) {
		select {
		case ended <- e:
		default:
		}
	}
	client.AddEventHandlerWithSuccessStatus(func(raw any) bool {
		switch e := raw.(type) {
		case *events.Message:
			// Not of ctx: one that arrives while it closes is written down.
			within, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepWithin)
			defer cancel()
			if err := b.receive(within, d, e); err != nil {
				slog.Error("a message was not written down; WhatsApp will deliver it again", "id", e.Info.ID, "error", err)
				return false
			}
		case *events.Connected:
			number, _, _ := d.own()
			slog.Info("Connected to WhatsApp", "number", "+"+number.User)
		case *events.Disconnected:
			slog.Warn("The connection to WhatsApp ended; connecting again")
		case *events.LoggedOut:
			end(ending{say: "WhatsApp is no longer linked: the phone or WhatsApp closed the session. Nothing comes in or goes out until an administrator links it again, in Server settings → Connectors.",
				problem: "The phone or WhatsApp closed the session.", pause: 5 * time.Second})
		case *events.TemporaryBan:
			end(ending{say: "WhatsApp blocked this number for a while: " + e.String(), pause: max(e.Expire, 10*time.Minute)})
		case *events.StreamReplaced:
			end(ending{other: true})
		case *events.ClientOutdated:
			end(ending{old: true, pause: time.Minute})
		case *events.ConnectFailure:
			slog.Error("WhatsApp refused the connection", "reason", e.Reason, "message", e.Message)
			end(ending{pause: 5 * time.Minute})
		}
		return true
	})
	defer client.Disconnect()
	if stored.ID == nil {
		linked, err := b.link(ctx, client)
		if err != nil {
			return ending{}, err
		}
		if !linked {
			select {
			case why := <-ended:
				return why, nil
			default:
				return ending{pause: linkAgain}, nil
			}
		}
	} else if err := client.Connect(); err != nil {
		slog.Warn("WhatsApp cannot be reached", "error", err)
		return ending{pause: 30 * time.Second}, nil
	}

	ctx, cancel := context.WithCancel(ctx)
	var telling sync.WaitGroup
	telling.Go(func() { b.linked(ctx, d) })
	stopped := make(chan error, 2)
	go func() { stopped <- b.deliver(ctx, d) }()
	go func() { stopped <- b.answer(ctx, d) }()
	var why ending
	left := 2
	select {
	case why = <-ended:
	case err = <-stopped:
		left--
	}
	cancel()
	for range left {
		<-stopped
	}
	telling.Wait()
	return why, err
}

const (
	howToScan = "In the phone: WhatsApp → Settings → Linked devices → Link a device"
	noCode    = "WhatsApp gave no code. Trying again."
)

// link waits until someone in Ahoy wants to link a phone, and shows them codes
// until one is scanned or they leave. Without a phone linked, it is asked again.
func (b *bridge) link(ctx context.Context, client *whatsmeow.Client) (linked bool, err error) {
	wanted, err := b.ahoy.pair(ctx, pairing{State: "needed", Problem: b.problem})
	for err == nil && !wanted {
		wanted, err = b.ahoy.pairingWanted(ctx)
	}
	if err != nil {
		return false, err
	}
	codes, err := client.GetQRChannel(ctx)
	if err != nil {
		return false, fmt.Errorf("ask WhatsApp for a code: %w", err)
	}
	if err := client.Connect(); err != nil {
		slog.Warn("WhatsApp cannot be reached", "error", err)
		b.problem = noCode
		return false, nil
	}
	return b.offer(ctx, codes)
}

// offer gives Ahoy each code while someone looks at it.
func (b *bridge) offer(ctx context.Context, codes <-chan whatsmeow.QRChannelItem) (linked bool, err error) {
	for c := range codes {
		switch c.Event {
		case whatsmeow.QRChannelEventCode:
			b.problem = ""
			wanted, err := b.ahoy.pair(ctx, pairing{State: "code", Code: c.Code, Seconds: int(c.Timeout.Seconds()), How: howToScan})
			if err != nil || !wanted {
				return false, err
			}
		case whatsmeow.QRChannelSuccess.Event:
			slog.Info("Linked")
			b.problem = ""
			return true, nil
		case whatsmeow.QRChannelTimeout.Event:
		case whatsmeow.QRChannelScannedWithoutMultidevice.Event:
			b.problem = "That phone has an old WhatsApp. Update it and scan again."
		default:
			slog.Warn("The code was not used", "why", c.Event, "error", c.Error)
			b.problem = noCode
		}
	}
	return false, ctx.Err()
}

// linked tells Ahoy which number it is, once WhatsApp lets it in.
func (b *bridge) linked(ctx context.Context, d *device) {
	if d.ready(ctx) != nil {
		return
	}
	number, _, _ := d.own()
	if _, err := b.ahoy.pair(ctx, pairing{State: "done", Account: "+" + number.User}); err != nil && ctx.Err() == nil {
		slog.Warn("Ahoy does not know that the phone is linked", "error", err)
	}
}

var errKey = errors.New("AHOY_KEY is not the key of a connector now: it is wrong, or the connector was removed")
