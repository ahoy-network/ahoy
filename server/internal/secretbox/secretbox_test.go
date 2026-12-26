package secretbox_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/secretbox"
)

func TestRoundTrip(t *testing.T) {
	b, err := secretbox.New(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, plain := range []string{"", "hello", strings.Repeat("x", 5000)} {
		sealed, err := b.Seal([]byte(plain))
		if err != nil {
			t.Fatal(err)
		}
		got, err := b.Open(sealed)
		if err != nil || string(got) != plain {
			t.Fatalf("round trip %q: %q %v", plain, got, err)
		}
		text, _ := b.SealString([]byte(plain))
		if got, err := b.OpenString(text); err != nil || string(got) != plain {
			t.Fatalf("string round trip: %v", err)
		}
	}
}

func TestNonceIsRandom(t *testing.T) {
	b, _ := secretbox.New(strings.Repeat("k", 32))
	a, _ := b.Seal([]byte("same"))
	c, _ := b.Seal([]byte("same"))
	if string(a) == string(c) {
		t.Fatal("sealing twice must differ")
	}
}

func TestTamperAndWrongKey(t *testing.T) {
	b, _ := secretbox.New(strings.Repeat("k", 32))
	other, _ := secretbox.New(strings.Repeat("z", 32))
	sealed, _ := b.Seal([]byte("secret"))
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("another secret must not open it")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := b.Open(sealed); err == nil {
		t.Fatal("tampered data must fail")
	}
	for _, short := range [][]byte{nil, {1, 2, 3}} {
		if _, err := b.Open(short); err == nil {
			t.Fatal("short input must fail")
		}
	}
	if _, err := b.OpenString("!!notbase64!!"); err == nil {
		t.Fatal("bad base64 must fail")
	}
}

func TestShortSecretRejected(t *testing.T) {
	if _, err := secretbox.New("short"); err == nil {
		t.Fatal("short secrets must be rejected")
	}
}
