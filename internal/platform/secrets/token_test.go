package secrets

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

var farFuture = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)

func TestNewToken(t *testing.T) {
	for _, n := range []int{16, 20, 32, 64} {
		token, hash := NewToken(n)

		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != n {
			t.Errorf("NewToken(%d) = %q: decodes to %d bytes, %v", n, token, len(raw), err)
		}
		if strings.ContainsAny(token, "+/= \n") {
			t.Errorf("token %q is not URL-safe", token)
		}
		want := sha256.Sum256([]byte(token))
		if !bytes.Equal(hash, want[:]) || !bytes.Equal(hash, HashToken(token)) {
			t.Errorf("NewToken(%d): the returned hash is not the SHA-256 of the token", n)
		}
	}
}

func TestTokensAreUnique(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		token, _ := NewToken(32)
		if seen[token] {
			t.Fatal("NewToken returned the same token twice")
		}
		seen[token] = true
	}
}

func TestNewTokenRefusesWeakTokens(t *testing.T) {
	for _, n := range []int{-1, 0, 8, 15} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("NewToken(%d) returned a token with less than 128 bits of entropy", n)
				}
			}()
			NewToken(n)
		}()
	}
}

func TestHashTokenIsDeterministicAndSensitive(t *testing.T) {
	a := HashToken("kQ3v0b5mJ0fPq1jv6m0X8Q")
	if len(a) != sha256.Size || !bytes.Equal(a, HashToken("kQ3v0b5mJ0fPq1jv6m0X8Q")) {
		t.Error("HashToken must return the same 32 bytes for the same token")
	}
	if bytes.Equal(a, HashToken("kQ3v0b5mJ0fPq1jv6m0X8q")) {
		t.Error("tokens that differ in case must hash differently")
	}
}

func TestConstantTimeEqual(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"csrf-token", "csrf-token", true},
		{"csrf-token", "csrf-tokeN", false},
		{"csrf-token", "csrf-token-longer", false},
		{"csrf-token", "", false},
		{"", "", true},
	}
	for _, tt := range tests {
		if got := ConstantTimeEqual(tt.a, tt.b); got != tt.want {
			t.Errorf("ConstantTimeEqual(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestSignedURLValue(t *testing.T) {
	k := testKeyring(t)
	issued := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	expires := issued.Add(5 * time.Minute)
	value := "GET /v1/media/7d0c/original"
	signature := k.SignURLValue(value, expires)

	if strings.ContainsAny(signature, "+/=&?# ") {
		t.Errorf("signature %q is not safe in a query string", signature)
	}

	cfg := config.ForTest()
	cfg.URLSigningKey = key(5)
	otherKey, err := NewKeyring(cfg)
	if err != nil {
		t.Fatal(err)
	}
	expiry, mac, _ := strings.Cut(signature, ".")
	later := strconv.FormatInt(expires.Add(24*time.Hour).Unix(), 10)

	tests := []struct {
		name      string
		keyring   *Keyring
		value     string
		signature string
		now       time.Time
		want      error
	}{
		{"valid when issued", k, value, signature, issued, nil},
		{"valid one second before expiry", k, value, signature, expires.Add(-time.Second), nil},
		{"expired at the expiry instant", k, value, signature, expires, ErrSignatureExpired},
		{"expired later", k, value, signature, expires.Add(time.Hour), ErrSignatureExpired},
		{"another value", k, "GET /v1/media/0000/original", signature, issued, ErrSignatureInvalid},
		{"value with a suffix", k, value + "?download=1", signature, issued, ErrSignatureInvalid},
		{"expiry extended by the client", k, value, later + "." + mac, issued, ErrSignatureInvalid},
		{"signature from another key", otherKey, value, signature, issued, ErrSignatureInvalid},
		{"truncated signature", k, value, signature[:len(signature)-2], issued, ErrSignatureInvalid},
		{"no separator", k, value, expiry + mac, issued, ErrSignatureInvalid},
		{"expiry is not a number", k, value, "soon." + mac, issued, ErrSignatureInvalid},
		{"signature is not base64", k, value, expiry + ".!!!", issued, ErrSignatureInvalid},
		{"empty", k, value, "", issued, ErrSignatureInvalid},
		// A forged signature must not learn whether its expiry would have been accepted.
		{"forged and expired", k, value, "1." + mac, issued, ErrSignatureInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.keyring.VerifyURLValue(tt.value, tt.signature, tt.now)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSignedValueAndExpiryCannotBeRearranged(t *testing.T) {
	// "report-1" expiring at T and "report-" + anything else must not share a MAC:
	// the expiry is bound with a fixed width, not concatenated as text.
	k := testKeyring(t)
	a := k.SignURLValue("asset-1", time.Unix(1_800_000_000, 0))
	b := k.SignURLValue("asset-11", time.Unix(800_000_000, 0))
	_, macA, _ := strings.Cut(a, ".")
	_, macB, _ := strings.Cut(b, ".")
	if macA == macB {
		t.Error("distinct (value, expiry) pairs produced the same MAC")
	}
}
