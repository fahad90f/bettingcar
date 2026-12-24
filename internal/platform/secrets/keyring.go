package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

var (
	// ErrMalformed means the bytes are not an envelope produced by Encrypt.
	ErrMalformed = errors.New("secrets: ciphertext is malformed")
	// ErrUnknownKey means the envelope names a key that is not configured, usually
	// because a key was removed before its values were re-encrypted.
	ErrUnknownKey = errors.New("secrets: ciphertext was encrypted with a key that is not configured")
	// ErrAuthentication means the ciphertext or its additional data was altered.
	ErrAuthentication = errors.New("secrets: ciphertext failed authentication")
)

// Envelope layout:
//
//	version (1 byte) | key id length (1 byte) | key id | nonce (12 bytes) | ciphertext and tag
//
// The header (everything before the nonce) is authenticated together with the
// caller's additional data, so the key id cannot be swapped.
const (
	envelopeVersion = 1
	nonceSize       = 12
	maxKeyIDLen     = 255
)

// Keyring holds the keys from the configuration. It is safe for concurrent use.
type Keyring struct {
	activeID string
	aeads    map[string]cipher.AEAD
	blindKey []byte
	urlKey   []byte
}

// NewKeyring builds the keyring from the configuration's data encryption keys,
// blind index key and URL signing key.
func NewKeyring(cfg config.Config) (*Keyring, error) {
	k := &Keyring{
		activeID: cfg.DataEncryptionActiveKey,
		aeads:    make(map[string]cipher.AEAD, len(cfg.DataEncryptionKeys)),
		blindKey: slices.Clone(cfg.BlindIndexKey),
		urlKey:   slices.Clone(cfg.URLSigningKey),
	}
	for id, key := range cfg.DataEncryptionKeys {
		if id == "" || len(id) > maxKeyIDLen {
			return nil, fmt.Errorf("secrets: data encryption key id %q must be 1 to %d bytes", id, maxKeyIDLen)
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, fmt.Errorf("secrets: data encryption key %q: %w", id, err)
		}
		k.aeads[id] = aead
	}
	if _, ok := k.aeads[k.activeID]; !ok {
		return nil, fmt.Errorf("secrets: active data encryption key %q is not configured", k.activeID)
	}
	if len(k.blindKey) != config.KeyLen {
		return nil, fmt.Errorf("secrets: blind index key must be %d bytes", config.KeyLen)
	}
	if len(k.urlKey) != config.KeyLen {
		return nil, fmt.Errorf("secrets: URL signing key must be %d bytes", config.KeyLen)
	}
	return k, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != config.KeyLen {
		return nil, fmt.Errorf("must be %d bytes, got %d", config.KeyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// ActiveKeyID returns the id of the key used for new ciphertexts.
func (k *Keyring) ActiveKeyID() string { return k.activeID }

// Encrypt seals plaintext under the active key. aad is authenticated but not stored:
// the same value must be supplied to Decrypt. Every call uses a fresh random nonce,
// so equal plaintexts give different ciphertexts.
func (k *Keyring) Encrypt(plaintext, aad []byte) []byte {
	header := append([]byte{envelopeVersion, byte(len(k.activeID))}, k.activeID...)
	nonce := make([]byte, nonceSize)
	rand.Read(nonce) // never fails; see crypto/rand

	aead := k.aeads[k.activeID]
	out := make([]byte, 0, len(header)+nonceSize+len(plaintext)+aead.Overhead())
	out = append(out, header...)
	out = append(out, nonce...)
	return aead.Seal(out, nonce, plaintext, authenticated(header, aad))
}

// Decrypt opens an envelope written by Encrypt with any configured key.
func (k *Keyring) Decrypt(ciphertext, aad []byte) ([]byte, error) {
	header, body, err := splitEnvelope(ciphertext)
	if err != nil {
		return nil, err
	}
	keyID := string(header[2:])
	aead, ok := k.aeads[keyID]
	if !ok {
		return nil, fmt.Errorf("%w (key id %q)", ErrUnknownKey, keyID)
	}
	if len(body) < nonceSize+aead.Overhead() {
		return nil, ErrMalformed
	}
	plaintext, err := aead.Open(nil, body[:nonceSize], body[nonceSize:], authenticated(header, aad))
	if err != nil {
		return nil, ErrAuthentication
	}
	return plaintext, nil
}

// KeyID returns the id of the key an envelope was encrypted with. A re-encryption
// job compares it with ActiveKeyID to find values that still use an older key.
func KeyID(ciphertext []byte) (string, error) {
	header, _, err := splitEnvelope(ciphertext)
	if err != nil {
		return "", err
	}
	return string(header[2:]), nil
}

func splitEnvelope(ciphertext []byte) (header, body []byte, err error) {
	if len(ciphertext) < 2 || ciphertext[0] != envelopeVersion || ciphertext[1] == 0 {
		return nil, nil, ErrMalformed
	}
	headerLen := 2 + int(ciphertext[1])
	if len(ciphertext) < headerLen {
		return nil, nil, ErrMalformed
	}
	return ciphertext[:headerLen], ciphertext[headerLen:], nil
}

// authenticated returns the data bound to a ciphertext. The header is
// length-prefixed, so it cannot be confused with the start of aad.
func authenticated(header, aad []byte) []byte {
	return append(slices.Clone(header), aad...)
}

// String keeps key material out of anything that prints a Keyring.
func (k *Keyring) String() string {
	return fmt.Sprintf("secrets.Keyring{active: %q, keys: %d}", k.activeID, len(k.aeads))
}

// GoString keeps %#v as safe as %v.
func (k *Keyring) GoString() string { return k.String() }

// LogValue keeps key material out of structured logs.
func (k *Keyring) LogValue() slog.Value { return slog.StringValue(k.String()) }
