package secrets

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"time"
)

// minTokenBytes is the least entropy a token may have: 128 bits.
const minTokenBytes = 16

// NewToken returns a URL-safe random token made of nBytes of entropy and the
// SHA-256 hash to store in its place. It panics if nBytes is less than 16, because a
// shorter token is a programming error that must not reach production.
func NewToken(nBytes int) (token string, hash []byte) {
	if nBytes < minTokenBytes {
		panic("secrets: a token needs at least 16 random bytes")
	}
	raw := make([]byte, nBytes)
	rand.Read(raw) // never fails; see crypto/rand
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, HashToken(token)
}

// HashToken returns the SHA-256 of a token as it is stored and looked up. Tokens
// are high-entropy random values, so a plain hash is sufficient: there is nothing to
// brute-force.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// ConstantTimeEqual compares two secrets without revealing, through timing, how
// much of them matches.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

var (
	// ErrSignatureInvalid means the signature does not belong to the value.
	ErrSignatureInvalid = errors.New("secrets: signature is not valid")
	// ErrSignatureExpired means the signature was valid but its time has passed.
	ErrSignatureExpired = errors.New("secrets: signature has expired")
)

// SignURLValue returns a signature that ties value to an expiry time. value is
// whatever the link must not allow to change, such as "GET /v1/media/<id>/original".
// The result is URL-safe and travels as a query parameter.
func (k *Keyring) SignURLValue(value string, expiresAt time.Time) string {
	expires := expiresAt.Unix()
	mac := k.urlMAC(value, expires)
	return strconv.FormatInt(expires, 10) + "." + base64.RawURLEncoding.EncodeToString(mac)
}

// VerifyURLValue checks a signature made by SignURLValue for the same value. now is
// the time to judge expiry against.
func (k *Keyring) VerifyURLValue(value, signature string, now time.Time) error {
	expiresText, macText, found := strings.Cut(signature, ".")
	if !found {
		return ErrSignatureInvalid
	}
	expires, err := strconv.ParseInt(expiresText, 10, 64)
	if err != nil {
		return ErrSignatureInvalid
	}
	mac, err := base64.RawURLEncoding.DecodeString(macText)
	if err != nil || !hmac.Equal(mac, k.urlMAC(value, expires)) {
		return ErrSignatureInvalid
	}
	// Checked after the signature so that only a genuine link learns it has expired.
	if !now.Before(time.Unix(expires, 0)) {
		return ErrSignatureExpired
	}
	return nil
}

func (k *Keyring) urlMAC(value string, expires int64) []byte {
	mac := hmac.New(sha256.New, k.urlKey)
	// The expiry has a fixed width, so it cannot run into the value.
	var prefix [8]byte
	binary.BigEndian.PutUint64(prefix[:], uint64(expires))
	mac.Write(prefix[:])
	mac.Write([]byte(value))
	return mac.Sum(nil)
}
