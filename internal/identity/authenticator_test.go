package identity_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
)

// Authenticator data flags (WebAuthn section 6.1).
const (
	flagUserPresent  = 0x01
	flagUserVerified = 0x04
	flagBackupElig   = 0x08
	flagBackupState  = 0x10
	flagAttestedData = 0x40
)

// softAuthenticator is a WebAuthn authenticator and the browser around it, in
// software: one ES256 passkey that answers registration and assertion options the
// way a platform authenticator does, with attestation "none". Its fields can be
// bent to produce the answers a relying party must refuse.
type softAuthenticator struct {
	key        *ecdsa.PrivateKey
	credential []byte
	userHandle []byte
	rpID       string
	origin     string
	// counter is the signature counter of the last assertion.
	counter uint32
	// flags are sent with every answer, besides the attested-data flag.
	flags byte
}

func newSoftAuthenticator(t testing.TB, rpID, origin string) *softAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credential := make([]byte, 32)
	rand.Read(credential)
	return &softAuthenticator{
		key: key, credential: credential, rpID: rpID, origin: origin,
		flags: flagUserPresent | flagUserVerified | flagBackupElig | flagBackupState,
	}
}

func b64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

func unb64(t testing.TB, s string) []byte {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("%q is not base64url: %v", s, err)
	}
	return data
}

func (a *softAuthenticator) clientData(t testing.TB, ceremony, challenge string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": ceremony, "challenge": challenge, "origin": a.origin, "crossOrigin": false})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (a *softAuthenticator) authData(t testing.TB, flags byte, attested bool) []byte {
	t.Helper()
	rpHash := sha256.Sum256([]byte(a.rpID))
	data := append([]byte{}, rpHash[:]...)
	data = append(data, flags)
	data = binary.BigEndian.AppendUint32(data, a.counter)
	if !attested {
		return data
	}
	point, err := a.key.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{KeyType: int64(webauthncose.EllipticKey), Algorithm: int64(webauthncose.AlgES256)},
		Curve:         int64(webauthncose.P256), XCoord: point[1:33], YCoord: point[33:65],
	})
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, make([]byte, 16)...) // AAGUID: none
	data = binary.BigEndian.AppendUint16(data, uint16(len(a.credential)))
	data = append(data, a.credential...)
	return append(data, cose...)
}

// register answers the options of navigator.credentials.create().
func (a *softAuthenticator) register(t testing.TB, publicKey map[string]any) map[string]any {
	t.Helper()
	user := publicKey["user"].(map[string]any)
	a.userHandle = unb64(t, user["id"].(string))
	clientData := a.clientData(t, "webauthn.create", publicKey["challenge"].(string))
	attestation, err := webauthncbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": a.authData(t, a.flags|flagAttestedData, true),
	})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"id": b64(a.credential), "rawId": b64(a.credential), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON": b64(clientData), "attestationObject": b64(attestation), "transports": []string{"internal"},
		},
		"clientExtensionResults": map[string]any{},
	}
}

// assert answers the options of navigator.credentials.get() for the given
// challenge, advancing the signature counter by step.
func (a *softAuthenticator) assert(t testing.TB, challenge string, step uint32) map[string]any {
	t.Helper()
	a.counter += step
	clientData := a.clientData(t, "webauthn.get", challenge)
	authData := a.authData(t, a.flags, false)
	clientHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(append([]byte{}, authData...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"id": b64(a.credential), "rawId": b64(a.credential), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON": b64(clientData), "authenticatorData": b64(authData),
			"signature": b64(signature), "userHandle": b64(a.userHandle),
		},
		"clientExtensionResults": map[string]any{},
	}
}
