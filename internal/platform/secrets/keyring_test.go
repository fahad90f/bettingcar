package secrets

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

func testKeyring(t *testing.T) *Keyring {
	t.Helper()
	k, err := NewKeyring(config.ForTest())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func key(fill byte) []byte { return bytes.Repeat([]byte{fill}, config.KeyLen) }

// keyringWith builds a keyring with the given data keys; the first id is active.
func keyringWith(t *testing.T, active string, keys map[string][]byte) *Keyring {
	t.Helper()
	cfg := config.ForTest()
	cfg.DataEncryptionKeys = keys
	cfg.DataEncryptionActiveKey = active
	k, err := NewKeyring(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	k := testKeyring(t)
	tests := []struct {
		name      string
		plaintext []byte
		aad       []byte
	}{
		{"national id", []byte("35202-1234567-1"), []byte("bidder_profiles.national_id:3f6c")},
		{"iban", []byte("PK36SCBL0000001123456702"), []byte("payout_destinations.iban:9a1e")},
		{"empty plaintext", []byte{}, []byte("context")},
		{"no additional data", []byte("JHMFC1F39KX000001"), nil},
		{"binary", []byte{0, 1, 2, 255, 254}, []byte{0}},
		{"long value", bytes.Repeat([]byte("x"), 100_000), []byte("big")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ciphertext := k.Encrypt(tt.plaintext, tt.aad)
			if len(tt.plaintext) > 0 && bytes.Contains(ciphertext, tt.plaintext) {
				t.Fatal("ciphertext contains the plaintext")
			}
			got, err := k.Decrypt(ciphertext, tt.aad)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			if !bytes.Equal(got, tt.plaintext) {
				t.Errorf("round trip changed the value: %q", got)
			}
		})
	}
}

func TestEncryptIsRandomised(t *testing.T) {
	k := testKeyring(t)
	seen := make(map[string]bool)
	for range 200 {
		seen[string(k.Encrypt([]byte("same value"), []byte("same context")))] = true
	}
	if len(seen) != 200 {
		t.Errorf("%d distinct ciphertexts out of 200; equal plaintexts must not be recognisable", len(seen))
	}
}

func TestEnvelopeRecordsTheKey(t *testing.T) {
	k := testKeyring(t)
	ciphertext := k.Encrypt([]byte("value"), nil)

	id, err := KeyID(ciphertext)
	if err != nil || id != "test-2" || id != k.ActiveKeyID() {
		t.Errorf("KeyID = %q, %v; want the active key test-2", id, err)
	}
	wantPrefix := append([]byte{1, byte(len("test-2"))}, "test-2"...)
	if !bytes.HasPrefix(ciphertext, wantPrefix) {
		t.Errorf("envelope starts with %x, want %x", ciphertext[:len(wantPrefix)], wantPrefix)
	}
	if got, want := len(ciphertext), len(wantPrefix)+12+len("value")+16; got != want {
		t.Errorf("envelope is %d bytes, want header + nonce + value + tag = %d", got, want)
	}
}

func TestDecryptRejectsAnotherContext(t *testing.T) {
	k := testKeyring(t)
	ciphertext := k.Encrypt([]byte("35202-1234567-1"), []byte("bidder_profiles.national_id:user-1"))

	for _, aad := range [][]byte{[]byte("bidder_profiles.national_id:user-2"), []byte("seller_profiles.national_id:user-1"), nil, {}} {
		if _, err := k.Decrypt(ciphertext, aad); !errors.Is(err, ErrAuthentication) {
			t.Errorf("Decrypt with additional data %q: error = %v, want ErrAuthentication", aad, err)
		}
	}
}

func TestDecryptRejectsEveryTamperedByte(t *testing.T) {
	k := testKeyring(t)
	aad := []byte("listings.vin:42")
	original := k.Encrypt([]byte("JHMFC1F39KX000001"), aad)

	for i := range original {
		tampered := bytes.Clone(original)
		tampered[i] ^= 0x01
		if got, err := k.Decrypt(tampered, aad); err == nil {
			t.Fatalf("flipping a bit in byte %d went unnoticed; decrypted %q", i, got)
		}
	}
	for cut := range len(original) {
		if _, err := k.Decrypt(original[:cut], aad); err == nil {
			t.Fatalf("an envelope truncated to %d bytes was accepted", cut)
		}
	}
	if _, err := k.Decrypt(append(bytes.Clone(original), 0), aad); !errors.Is(err, ErrAuthentication) {
		t.Errorf("an envelope with a trailing byte: error = %v, want ErrAuthentication", err)
	}
}

func TestDecryptClassifiesBadInput(t *testing.T) {
	k := testKeyring(t)
	valid := k.Encrypt([]byte("value"), nil)
	otherVersion := bytes.Clone(valid)
	otherVersion[0] = 2

	tests := []struct {
		name string
		in   []byte
		want error
	}{
		{"nil", nil, ErrMalformed},
		{"one byte", []byte{1}, ErrMalformed},
		{"unknown version", otherVersion, ErrMalformed},
		{"empty key id", []byte{1, 0, 1, 2, 3}, ErrMalformed},
		{"key id longer than the data", []byte{1, 200, 'a', 'b'}, ErrMalformed},
		{"header only", valid[:8], ErrMalformed},
		{"too short for a nonce and tag", valid[:8+12+15], ErrMalformed},
		{"key that is not configured", append([]byte{1, 3}, "old-and-then-some-bytes-to-fill-nonce-and-tag"...), ErrUnknownKey},
		{"plaintext passed by mistake", []byte("JHMFC1F39KX000001"), ErrMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := k.Decrypt(tt.in, nil); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
	if _, err := KeyID([]byte("garbage")); !errors.Is(err, ErrMalformed) {
		t.Errorf("KeyID of garbage: error = %v, want ErrMalformed", err)
	}
}

func TestKeyRotation(t *testing.T) {
	aad := []byte("payout_destinations.iban:7")
	iban := []byte("PK36SCBL0000001123456702")

	// Before rotation there is one key.
	before := keyringWith(t, "2025", map[string][]byte{"2025": key(1)})
	old := before.Encrypt(iban, aad)

	// A new key is added and made active; the old key stays to read old values.
	during := keyringWith(t, "2026", map[string][]byte{"2025": key(1), "2026": key(2)})
	got, err := during.Decrypt(old, aad)
	if err != nil || !bytes.Equal(got, iban) {
		t.Fatalf("value written before the rotation: %q, %v", got, err)
	}
	fresh := during.Encrypt(got, aad)
	if id, _ := KeyID(fresh); id != "2026" {
		t.Errorf("re-encrypted value uses key %q, want the new active key", id)
	}
	if id, _ := KeyID(old); id != "2025" {
		t.Errorf("old value reports key %q, want 2025 so a re-encryption job can find it", id)
	}

	// Once everything is re-encrypted the old key is removed.
	after := keyringWith(t, "2026", map[string][]byte{"2026": key(2)})
	if got, err := after.Decrypt(fresh, aad); err != nil || !bytes.Equal(got, iban) {
		t.Errorf("re-encrypted value after the old key was removed: %q, %v", got, err)
	}
	_, err = after.Decrypt(old, aad)
	if !errors.Is(err, ErrUnknownKey) || !strings.Contains(err.Error(), `"2025"`) {
		t.Errorf("value still under the removed key: error = %v, want ErrUnknownKey naming the key", err)
	}

	// The same id with different key material must not decrypt.
	impostor := keyringWith(t, "2026", map[string][]byte{"2026": key(9)})
	if _, err := impostor.Decrypt(fresh, aad); !errors.Is(err, ErrAuthentication) {
		t.Errorf("wrong key under the right id: error = %v, want ErrAuthentication", err)
	}
}

func TestNewKeyringValidatesTheConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*config.Config)
		want   string
	}{
		{"no keys", func(c *config.Config) { c.DataEncryptionKeys = nil }, "active data encryption key"},
		{"active key missing", func(c *config.Config) { c.DataEncryptionActiveKey = "gone" }, `active data encryption key "gone" is not configured`},
		{"short data key", func(c *config.Config) { c.DataEncryptionKeys["test-1"] = key(1)[:16] }, `data encryption key "test-1": must be 32 bytes, got 16`},
		{"key id too long", func(c *config.Config) { c.DataEncryptionKeys[strings.Repeat("k", 256)] = key(1) }, "must be 1 to 255 bytes"},
		{"short blind index key", func(c *config.Config) { c.BlindIndexKey = key(1)[:31] }, "blind index key must be 32 bytes"},
		{"missing URL signing key", func(c *config.Config) { c.URLSigningKey = nil }, "URL signing key must be 32 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.ForTest()
			tt.mutate(&cfg)
			_, err := NewKeyring(cfg)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestKeyringDoesNotShareMemoryWithTheConfiguration(t *testing.T) {
	cfg := config.ForTest()
	k, err := NewKeyring(cfg)
	if err != nil {
		t.Fatal(err)
	}
	index := k.BlindIndex(PurposeVIN, "JHMFC1F39KX000001")
	signature := k.SignURLValue("v", farFuture)

	clear(cfg.BlindIndexKey)
	clear(cfg.URLSigningKey)

	if !bytes.Equal(k.BlindIndex(PurposeVIN, "JHMFC1F39KX000001"), index) {
		t.Error("the blind index changed when the configuration's key slice was overwritten")
	}
	if err := k.VerifyURLValue("v", signature, farFuture.Add(-1)); err != nil {
		t.Errorf("signature no longer verifies after the configuration's key slice was overwritten: %v", err)
	}
}

func TestKeyringNeverPrintsKeys(t *testing.T) {
	k := testKeyring(t)
	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("ready", "keyring", k)

	for verb, out := range map[string]string{
		"%v":   fmt.Sprintf("%v", k),
		"%+v":  fmt.Sprintf("%+v", k),
		"%#v":  fmt.Sprintf("%#v", k),
		"slog": logged.String(),
	} {
		if !strings.Contains(out, `secrets.Keyring{active: \"test-2\", keys: 2}`) && !strings.Contains(out, `secrets.Keyring{active: "test-2", keys: 2}`) {
			t.Errorf("%s printed %q, want only the summary", verb, out)
		}
	}
}
