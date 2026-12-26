// Package secretbox seals small secrets (session tokens at rest, the login
// state cookie) with AES-256-GCM. The key is derived from the configured
// session secret, so rotating the secret invalidates everything it sealed.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

// Box seals and opens byte strings.
type Box struct{ aead cipher.AEAD }

// MinSecretLen is the minimum accepted secret length in bytes.
const MinSecretLen = 32

// New derives a Box from secret (at least MinSecretLen bytes).
func New(secret string) (*Box, error) {
	if len(secret) < MinSecretLen {
		return nil, errors.New("secretbox: secret must be at least 32 bytes")
	}
	key := sha256.Sum256([]byte("ahoy/secretbox/v1:" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plain; the random nonce is prepended to the output.
func (b *Box) Seal(plain []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plain, nil), nil
}

// Open decrypts the output of Seal.
func (b *Box) Open(sealed []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, errors.New("secretbox: ciphertext too short")
	}
	return b.aead.Open(nil, sealed[:n], sealed[n:], nil)
}

// SealString is Seal to base64url text (cookie-safe).
func (b *Box) SealString(plain []byte) (string, error) {
	out, err := b.Seal(plain)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// OpenString opens the output of SealString.
func (b *Box) OpenString(s string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	return b.Open(raw)
}
