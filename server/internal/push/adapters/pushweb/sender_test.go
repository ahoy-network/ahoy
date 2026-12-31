package pushweb_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/push/adapters/pushweb"
	"github.com/ahoy-network/ahoy/server/internal/push/pushtest"
	"github.com/golang-jwt/jwt/v5"
)

// The private key of the browser in the example of RFC 8291.
const browserKey = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"

func decode(t *testing.T, s string) []byte {
	t.Helper()
	out, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// open does what a browser does with a message (RFC 8291 and 8188).
func open(t *testing.T, body []byte) []byte {
	t.Helper()
	must := func(out []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	salt, size := body[:16], int(body[20])
	if rs := binary.BigEndian.Uint32(body[16:20]); len(body)-21-size > int(rs) {
		t.Fatalf("a record of %d bytes says that it has %d", len(body)-21-size, rs)
	}
	from, sealed := body[21:21+size], body[21+size:]
	key, err := ecdh.P256().NewPrivateKey(decode(t, browserKey))
	if err != nil {
		t.Fatal(err)
	}
	server, err := ecdh.P256().NewPublicKey(from)
	if err != nil {
		t.Fatal(err)
	}
	info := "WebPush: info\x00" + string(key.PublicKey().Bytes()) + string(from)
	ikm := must(hkdf.Key(sha256.New, must(key.ECDH(server)), decode(t, pushtest.Address("").Auth), info, 32))
	block, err := aes.NewCipher(must(hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain := must(gcm.Open(nil, must(hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)), sealed, nil))
	return []byte(strings.TrimSuffix(strings.TrimRight(string(plain), "\x00"), "\x02"))
}

func TestOpenReadsTheExampleOfTheRFC(t *testing.T) {
	const message = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := string(open(t, decode(t, message))); got != "When I grow up, I want to be a watermelon" {
		t.Fatalf("read %q", got)
	}
}

func TestSend(t *testing.T) {
	var got *http.Request
	var body []byte
	status := http.StatusCreated
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"reason":"BadJwtToken"}`)
	}))
	defer service.Close()
	sender, err := pushweb.New(strings.Repeat("s", 32), "https://ahoy.test", http.DefaultTransport)
	if err != nil {
		t.Fatal(err)
	}
	again, err := pushweb.New(strings.Repeat("s", 32), "https://ahoy.test", http.DefaultTransport)
	if err != nil || again.PublicKey() != sender.PublicKey() {
		t.Fatalf("another replica has another key (%v)", err)
	}
	to := pushtest.Address("")
	to.Endpoint = service.URL + "/secret-address"
	text := push.Text{Title: "Bób wrote to you", Body: "Acme", URL: "https://ahoy.test/s/acme/dms/1", Tag: "a:b", Pending: 3}
	if err := sender.Send(t.Context(), to, text); err != nil {
		t.Fatal(err)
	}

	var said struct {
		WebPush      int    `json:"web_push"`
		AppBadge     string `json:"app_badge"`
		Notification struct {
			Title, Body, Navigate, Tag string
			AppBadge                   string `json:"app_badge"`
		}
	}
	if err := json.Unmarshal(open(t, body), &said); err != nil {
		t.Fatal(err)
	}
	n := said.Notification
	if said.WebPush != 8030 || n.Title != text.Title || n.Body != text.Body || n.Navigate != text.URL || n.Tag != text.Tag || n.AppBadge != "3" || said.AppBadge != "3" {
		t.Fatalf("said %+v", said)
	}
	uncounted := text
	uncounted.Pending = push.Unknown
	if err := sender.Send(t.Context(), to, uncounted); err != nil || strings.Contains(string(open(t, body)), "app_badge") {
		t.Fatalf("a number nobody knows: %s (%v)", open(t, body), err)
	}
	h := got.Header
	if h.Get("TTL") != "86400" || h.Get("Urgency") != "high" || len(h.Get("Topic")) != 32 || h.Get("Content-Encoding") != "aes128gcm" {
		t.Fatalf("headers %v", h)
	}

	// The service checks who sends with the key the browser was given.
	token, key, _ := strings.Cut(strings.TrimPrefix(h.Get("Authorization"), "vapid t="), ", k=")
	if key != sender.PublicKey() {
		t.Fatalf("signed with %q, and browsers have %q", key, sender.PublicKey())
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), decode(t, key))
	}, jwt.WithAudience(service.URL), jwt.WithExpirationRequired()); err != nil {
		t.Fatal(err)
	}
	if claims["sub"] != "https://ahoy.test" {
		t.Fatalf("claims %v", claims)
	}

	for code, want := range map[int]errx.Type{404: errx.TypeNotFound, 410: errx.TypeNotFound, 403: errx.TypeExternal, 429: errx.TypeExternal, 500: errx.TypeExternal, 302: errx.TypeExternal} {
		status = code
		err := sender.Send(t.Context(), to, text)
		var ex *errx.Error
		if !errors.As(err, &ex) || ex.Type != want {
			t.Errorf("%d: %v", code, err)
		}
		if strings.Contains(ex.Message, "BadJwtToken") {
			t.Errorf("clients are told what the service said: %s", ex.Message)
		}
	}
	service.Close()
	if err := sender.Send(t.Context(), to, text); err == nil || strings.Contains(err.Error(), "secret-address") {
		t.Fatalf("the error tells the address: %v", err)
	}
}
