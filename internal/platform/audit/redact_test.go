package audit

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSensitiveKey(t *testing.T) {
	sensitive := []string{
		// reserve values
		"reserve", "reserve_minor", "reserveMinor", "Reserve Minor", "new_reserve", "auction.reserve_price",
		// vehicle identity
		"vin", "VIN", "vinNumber", "VINNumber", "vin_encrypted", "vin_hmac", "chassis", "chassis_no",
		"registration_no", "registration_number", "registrationNumber", "registration_no_encrypted",
		"reg_no", "number_plate", "licence_plate", "plate",
		// money destinations and identity
		"iban", "IBAN", "iban_encrypted", "bank_account", "account_number", "accountNo",
		"national_id", "nationalId", "national_id_hmac", "national_identity_number", "id_number", "identityNo",
		"cnic", "passport_number",
		// credentials
		"password", "new_password", "password_hash", "passwd", "token", "access_token", "reset_token",
		"token_hash", "csrfToken", "csrf", "secret", "totp_secret", "client_secret", "cookie", "set_cookie",
		"Authorization", "otp", "recovery_code", "recovery_codes", "verification_code", "api_key",
		"signingKey", "private_key", "credentials",
		// document contents
		"document_content", "document_contents", "file_content", "document_body", "document_base64",
		"file_data", "document_text", "upload_bytes", "contents", "content", "request_body", "body",
	}
	for _, key := range sensitive {
		if !SensitiveKey(key) {
			t.Errorf("SensitiveKey(%q) = false, want true", key)
		}
	}

	harmless := []string{
		"", "id", "auction_id", "listing_id", "lot_number", "amount_minor", "currency", "status",
		// words that merely contain a sensitive one
		"province", "moving", "driving_licence_seen", "template", "tokenised", "secretary",
		// public facts about a reserve
		"reserve_status", "reserve_met", "reserve_choice", "declared_no_reserve", "reserveStatus",
		// display suffixes
		"vin_last6", "iban_last4", "national_id_last4", "ibanLast4",
		// registration facts shown on the public page
		"registration_region", "registration_year", "registration_status",
		// codes and keys that are not credentials
		"reason_code", "resolution_code", "rejection_code", "rule_code", "dedupe_key", "idempotency_key",
		"original_key", "storage_key",
		// documents by reference, not by content
		"document_id", "document_type", "id_document_asset_id", "content_type", "detected_content_type",
		"byte_size", "sha256", "account_title", "bank_name", "session_id", "auth_method",
	}
	for _, key := range harmless {
		if SensitiveKey(key) {
			t.Errorf("SensitiveKey(%q) = true, want false", key)
		}
	}
}

func TestRedactMasksSensitiveKeysAtAnyDepth(t *testing.T) {
	type nested struct {
		VIN    string `json:"vin"`
		Colour string `json:"colour"`
	}
	userID := uuid.MustParse("7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e")
	when := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	input := map[string]any{
		"auction_id":     userID,
		"reserve_minor":  int64(850000000),
		"reserve_status": "reserve_met",
		"amount_minor":   int64(9007199254740993),
		"decided_at":     when,
		"vehicle":        nested{VIN: "JHMFC1F39MX012345", Colour: "white"},
		"changes": map[string]any{
			"iban":       map[string]any{"from": "PK36SCBL0000001123456702", "to": "PK70BANK0000123456789000"},
			"iban_last4": "9000",
			"bank_name":  "Sample Bank",
		},
		"attempts": []any{
			map[string]any{"ip": "203.0.113.7", "password": "hunter2"},
			map[string]string{"token": "abc", "method": "totp"},
		},
		"changed_fields": []string{"reserve_minor", "vin"},
		"note":           nil,
		"flagged":        true,
	}
	want := map[string]any{
		"auction_id":     "7d9f2c1e-8a44-4f0b-9a57-6a1e2b3c4d5e",
		"reserve_minor":  Redacted,
		"reserve_status": "reserve_met",
		"amount_minor":   json.Number("9007199254740993"),
		"decided_at":     "2026-12-24T13:00:00Z",
		"vehicle":        map[string]any{"vin": Redacted, "colour": "white"},
		"changes": map[string]any{
			"iban":       Redacted,
			"iban_last4": "9000",
			"bank_name":  "Sample Bank",
		},
		"attempts": []any{
			map[string]any{"ip": "203.0.113.7", "password": Redacted},
			map[string]any{"token": Redacted, "method": "totp"},
		},
		// Naming a field is fine; only its value is confidential.
		"changed_fields": []any{"reserve_minor", "vin"},
		"note":           nil,
		"flagged":        true,
	}
	got := Redact(input)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Redact mismatch\n got: %#v\nwant: %#v", got, want)
	}
	if input["reserve_minor"] != int64(850000000) || input["vehicle"].(nested).VIN == Redacted {
		t.Fatal("Redact modified its input")
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatalf("redacted metadata does not marshal: %v", err)
	}
}

func TestRedactHidesValuesOfChangesToSensitiveFields(t *testing.T) {
	got := Redact(map[string]any{
		"changes": []any{
			map[string]any{"field": "reserve_minor", "from": 800000000, "to": 850000000},
			map[string]any{"field": "mileage_km", "from": 38000, "to": 38400},
			map[string]any{"Column": "listing.vin", "old": "A", "new": "B"},
		},
		// A storage path that happens to contain a sensitive word is not a field
		// reference, and neither is free text.
		"object": map[string]any{"key": "documents/vin-photo.jpg", "size": 1024},
		"report": map[string]any{"field": "the reserve looks wrong", "severity": "low"},
	})
	want := map[string]any{
		"changes": []any{
			map[string]any{"field": "reserve_minor", "from": Redacted, "to": Redacted},
			map[string]any{"field": "mileage_km", "from": json.Number("38000"), "to": json.Number("38400")},
			map[string]any{"Column": "listing.vin", "old": Redacted, "new": Redacted},
		},
		"object": map[string]any{"key": "documents/vin-photo.jpg", "size": json.Number("1024")},
		"report": map[string]any{"field": "the reserve looks wrong", "severity": "low"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Redact mismatch\n got: %#v\nwant: %#v", got, want)
	}
}

func TestRedactDropsContentAndUnencodableValues(t *testing.T) {
	scan := make([]byte, 4096) // marshals to a long base64 string
	got := Redact(map[string]any{
		"short":    strings.Repeat("a", maxStringLength),
		"long":     strings.Repeat("é", maxStringLength+1),
		"upload":   scan,
		"ratio":    math.NaN(),
		"callback": func() {},
	})
	if got["short"] != strings.Repeat("a", maxStringLength) {
		t.Errorf("a string at the limit was altered")
	}
	if got["long"] != "[omitted: 513 characters]" {
		t.Errorf("long = %v", got["long"])
	}
	if got["upload"] != "[omitted: 5464 characters]" {
		t.Errorf("upload = %v", got["upload"])
	}
	if got["ratio"] != Unencodable || got["callback"] != Unencodable {
		t.Errorf("unencodable values: ratio=%v callback=%v", got["ratio"], got["callback"])
	}
}

func TestRedactOfNothingIsAnEmptyObject(t *testing.T) {
	if got := Redact(nil); got == nil || len(got) != 0 {
		t.Fatalf("Redact(nil) = %#v, want an empty map", got)
	}
}

func TestKeyWords(t *testing.T) {
	for key, want := range map[string]string{
		"reserve_minor":    "reserve minor",
		"reserveMinor":     "reserve minor",
		"Reserve-Minor":    "reserve minor",
		"VINNumber":        "vin number",
		"vinLast6":         "vin last6",
		"IBAN":             "iban",
		"nationalID":       "national id",
		"sha256Hex":        "sha256 hex",
		"listing.vin":      "listing vin",
		"  spaced  out  ":  "spaced out",
		"registration_no_": "registration no",
	} {
		if got := strings.Join(keyWords(key), " "); got != want {
			t.Errorf("keyWords(%q) = %q, want %q", key, got, want)
		}
	}
}
