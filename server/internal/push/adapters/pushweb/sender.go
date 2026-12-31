// Package pushweb sends notices with the Web Push protocol (RFC 8030, 8291 and
// 8292), which every browser has a service for.
package pushweb

import (
	"context"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/push"
)

const (
	// keeps is for how long a service keeps a notice for a device that is off.
	keeps = 24 * time.Hour
	// project is who a service writes to when this server has no https address.
	project = "https://github.com/ahoy-network/ahoy"
)

// Sender implements push.Sender.
type Sender struct {
	http            *http.Client
	private, public string
	subscriber      string
}

var _ push.Sender = (*Sender)(nil)

// New returns a Sender. The key that browsers know this server by comes from
// secret, so every replica has the same.
func New(secret, publicURL string, transport http.RoundTripper) (*Sender, error) {
	key, err := keyFrom(secret)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(publicURL, "https://") {
		publicURL = project
	}
	return &Sender{
		http: &http.Client{
			Transport: transport, Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		private:    base64.RawURLEncoding.EncodeToString(key.Bytes()),
		public:     base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		subscriber: publicURL,
	}, nil
}

// keyFrom tries again in the rare case that the bytes are not a key.
func keyFrom(secret string) (*ecdh.PrivateKey, error) {
	var err error
	for i := range 8 {
		var raw []byte
		if raw, err = hkdf.Key(sha256.New, []byte(secret), nil, fmt.Sprintf("ahoy/push/v1/%d", i), 32); err != nil {
			break
		}
		var key *ecdh.PrivateKey
		if key, err = ecdh.P256().NewPrivateKey(raw); err == nil {
			return key, nil
		}
	}
	return nil, errx.Wrap(err, "derive the key for notices", errx.TypeInternal)
}

// PublicKey implements push.Sender.
func (s *Sender) PublicKey() string { return s.public }

// Safari shows this by itself; in other browsers sw.js of the web reads it.
type payload struct {
	WebPush      int          `json:"web_push"`
	Notification notification `json:"notification"`
	AppBadge     string       `json:"app_badge,omitempty"` // where WebKit reads it now
}

type notification struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Navigate string `json:"navigate"`
	Tag      string `json:"tag"`
	AppBadge string `json:"app_badge,omitempty"` // where its first versions did
}

// Send implements push.Sender.
func (s *Sender) Send(ctx context.Context, to push.Address, text push.Text) error {
	badge := ""
	if text.Pending != push.Unknown {
		badge = strconv.Itoa(text.Pending)
	}
	body, err := json.Marshal(payload{WebPush: 8030, AppBadge: badge, Notification: notification{
		Title: text.Title, Body: text.Body, Navigate: text.URL, Tag: text.Tag, AppBadge: badge,
	}})
	if err != nil {
		return errx.Wrap(err, "write a notice", errx.TypeInternal)
	}
	topic := sha256.Sum256([]byte(text.Tag))
	res, err := webpush.SendNotificationWithContext(ctx, body,
		&webpush.Subscription{Endpoint: to.Endpoint, Keys: webpush.Keys{Auth: to.Auth, P256dh: to.P256dh}},
		&webpush.Options{
			HTTPClient: s.http, Subscriber: s.subscriber, VAPIDPublicKey: s.public, VAPIDPrivateKey: s.private,
			TTL: int(keeps.Seconds()), Urgency: webpush.UrgencyHigh, Topic: base64.RawURLEncoding.EncodeToString(topic[:24]),
		})
	if err != nil {
		// What net/http says has the address, which is a secret.
		var at *url.Error
		if errors.As(err, &at) {
			err = at.Err
		}
		return errx.Wrap(err, "the service for notices did not answer", errx.TypeExternal)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return push.ErrGone()
	case res.StatusCode >= 300:
		why, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return errx.Wrap(fmt.Errorf("%s answered %d: %q", res.Request.URL.Hostname(), res.StatusCode, why),
			"the service for notices refused it", errx.TypeExternal)
	}
	return nil
}
