// Package secrets protects sensitive values at rest and issues the random tokens the
// application hands out.
//
// A [Keyring] is built once from the configuration and offers three independent
// facilities, each with its own key:
//
//   - Field encryption. [Keyring.Encrypt] seals a value with AES-256-GCM under the
//     active data key and returns a self-describing envelope that records the key
//     id; [Keyring.Decrypt] opens envelopes written with any configured key. To
//     rotate, add a new key, make it active, and keep the old one until every value
//     has been re-encrypted. The additional data binds a ciphertext to its place
//     (for example "bidder_profiles.national_id:" + user id), so a value copied into
//     another row or column does not decrypt.
//   - Blind indexes. [Keyring.BlindIndex] is a keyed HMAC of a normalised value. It
//     lets the database find or reject duplicate VINs, national ids and IBANs
//     without storing or comparing plaintext.
//   - Signed URL values. [Keyring.SignURLValue] and [Keyring.VerifyURLValue] make
//     short-lived links that cannot be altered or reused after they expire.
//
// Random tokens ([NewToken]) are returned to the caller once; only their SHA-256
// ([HashToken]) is stored, so a database leak does not reveal usable tokens.
//
// Encrypted columns are stored next to a blind index (*_hmac) and a short display
// suffix (*_last4, vin_last6); [Last4] and [Last6] produce the suffix from the same
// normalised form the blind index uses.
package secrets
