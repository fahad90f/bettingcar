package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Purposes of webauthn_challenges rows. A challenge made for one ceremony is not
// accepted by another.
const (
	challengeRegister = "register"
	challengeLogin    = "login"
	challengeReauth   = "reauth"
)

// newWebAuthn configures the relying party. Every ceremony asks for a discoverable
// credential and for user verification (the device's PIN or biometric): that is
// what lets a passkey stand for a second factor, and what staff and fresh
// verification require.
func newWebAuthn(deps platform.Deps) (*webauthn.WebAuthn, error) {
	cfg := deps.Config
	name := cfg.WebAuthnRPName
	if name == "" {
		name = deps.Market.Brand.Name
	}
	required := true
	return webauthn.New(&webauthn.Config{
		RPID:                  cfg.WebAuthnRPID,
		RPDisplayName:         name,
		RPOrigins:             cfg.WebAuthnRPOrigins,
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: &required,
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Timeout: challengeTTL, TimeoutUVD: challengeTTL},
			Registration: webauthn.TimeoutConfig{Timeout: challengeTTL, TimeoutUVD: challengeTTL},
		},
	})
}

// passkeyUser is an account as the WebAuthn library sees it. Its user handle is
// the account id: random, stable and meaningless to anyone else.
type passkeyUser struct {
	id          uuid.UUID
	email       string
	displayName string
	credentials []webauthn.Credential
	// rows maps a credential id to its row, for the update after an assertion.
	rows map[string]store.ListCredentialsRow
}

func (u *passkeyUser) WebAuthnID() []byte                         { return u.id[:] }
func (u *passkeyUser) WebAuthnName() string                       { return u.email }
func (u *passkeyUser) WebAuthnDisplayName() string                { return u.displayName }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// loadPasskeyUser reads an account's passkeys in the library's form.
func (m *Module) loadPasskeyUser(ctx context.Context, id uuid.UUID, email, displayName string) (*passkeyUser, error) {
	rows, err := m.q.ListCredentials(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("identity: reading passkeys: %w", err)
	}
	user := &passkeyUser{id: id, email: email, displayName: displayName, rows: make(map[string]store.ListCredentialsRow, len(rows))}
	for _, row := range rows {
		// Every passkey was registered with user verification, so the flags that
		// are not stored are known.
		flags := protocol.FlagUserPresent | protocol.FlagUserVerified
		if row.BackupEligible {
			flags |= protocol.FlagBackupEligible
		}
		if row.BackupState {
			flags |= protocol.FlagBackupState
		}
		transports := make([]protocol.AuthenticatorTransport, len(row.Transports))
		for i, transport := range row.Transports {
			transports[i] = protocol.AuthenticatorTransport(transport)
		}
		user.credentials = append(user.credentials, webauthn.Credential{
			ID:                row.CredentialID,
			PublicKey:         row.PublicKey,
			AttestationFormat: row.AttestationType,
			Transport:         transports,
			Flags:             webauthn.NewCredentialFlags(flags),
			Authenticator:     webauthn.Authenticator{AAGUID: row.Aaguid, SignCount: uint32(row.SignCount)},
		})
		user.rows[string(row.CredentialID)] = row
	}
	return user, nil
}

// passkeyOptions is the contract's PasskeyOptions.
type passkeyOptions struct {
	ChallengeID uuid.UUID `json:"challenge_id"`
	PublicKey   any       `json:"public_key"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// saveChallenge keeps the server's half of a ceremony until the browser answers.
func (m *Module) saveChallenge(ctx context.Context, purpose string, userID *uuid.UUID, session *webauthn.SessionData, publicKey any) (passkeyOptions, error) {
	data, err := json.Marshal(session)
	if err != nil {
		return passkeyOptions{}, fmt.Errorf("identity: encoding a passkey challenge: %w", err)
	}
	row, err := m.q.CreateChallenge(ctx, store.CreateChallengeParams{UserID: userID, Purpose: purpose, SessionData: data, Ttl: challengeTTL})
	if err != nil {
		return passkeyOptions{}, fmt.Errorf("identity: storing a passkey challenge: %w", err)
	}
	return passkeyOptions{ChallengeID: row.ID, PublicKey: publicKey, ExpiresAt: row.ExpiresAt}, nil
}

// takeChallenge uses a stored challenge up, whatever becomes of the attempt, and
// returns its session data when it is the right kind, still live and, for a
// ceremony that belongs to an account, that account's.
func (m *Module) takeChallenge(ctx context.Context, id uuid.UUID, purpose string, owner *uuid.UUID) (webauthn.SessionData, error) {
	var session webauthn.SessionData
	row, err := m.q.TakeChallenge(ctx, id)
	if isNotFound(err) {
		return session, errChallengeExpired
	}
	if err != nil {
		return session, fmt.Errorf("identity: reading a passkey challenge: %w", err)
	}
	sameOwner := (owner == nil && row.UserID == nil) || (owner != nil && row.UserID != nil && *owner == *row.UserID)
	if row.Purpose != purpose || !row.Live || !sameOwner {
		return session, errChallengeExpired
	}
	if err := json.Unmarshal(row.SessionData, &session); err != nil {
		return session, fmt.Errorf("identity: decoding a passkey challenge: %w", err)
	}
	return session, nil
}

type passkeyAnswerInput struct {
	ChallengeID uuid.UUID       `json:"challenge_id"`
	Credential  json.RawMessage `json:"credential"`
	Name        *string         `json:"name"`
}

func decodePasskeyAnswer(w http.ResponseWriter, r *http.Request) (passkeyAnswerInput, error) {
	var in passkeyAnswerInput
	if err := decode(w, r, &in); err != nil {
		return in, err
	}
	var invalid problems
	if in.ChallengeID == uuid.Nil {
		invalid.add("challenge_id", "required", "Send the challenge_id of the ceremony.")
	}
	if len(in.Credential) == 0 || in.Credential[0] != '{' {
		invalid.add("credential", "required", "Send the credential the browser returned.")
	}
	return in, invalid.err()
}

// beginPasskeyLogin starts a sign-in that names no account: the browser offers
// the passkeys it holds for this site.
func (m *Module) beginPasskeyLogin(w http.ResponseWriter, r *http.Request) error {
	assertion, session, err := m.passkeys.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return fmt.Errorf("identity: starting a passkey sign-in: %w", err)
	}
	options, err := m.saveChallenge(r.Context(), challengeLogin, nil, session, assertion.Response)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, options)
}

// finishPasskeyLogin verifies an assertion and signs the caller in. The ceremony
// verified the user, so the session has passed a second factor.
func (m *Module) finishPasskeyLogin(w http.ResponseWriter, r *http.Request) error {
	in, err := decodePasskeyAnswer(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	session, err := m.takeChallenge(ctx, in.ChallengeID, challengeLogin, nil)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil {
		return errPasskeyRefused
	}

	var owner *passkeyUser
	_, credential, err := m.passkeys.ValidatePasskeyLogin(func(_, userHandle []byte) (webauthn.User, error) {
		id, err := uuid.FromBytes(userHandle)
		if err != nil {
			return nil, errors.New("the user handle is not an account id")
		}
		account, err := m.q.GetUser(ctx, id)
		if err != nil {
			return nil, errors.New("no such account")
		}
		owner, err = m.loadPasskeyUser(ctx, id, account.Email, account.DisplayName)
		return owner, err
	}, session, parsed)
	if err != nil || owner == nil {
		return m.refusePasskey(ctx, r, nil, err, errPasskeyRefused)
	}
	if credential.Authenticator.CloneWarning {
		return m.refusePasskey(ctx, r, &owner.id, errors.New("the signature counter did not advance"), errPasskeyRefused)
	}
	stored := owner.rows[string(credential.ID)]

	var (
		issued  issuedSession
		refusal error
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentialsByID(ctx, owner.id)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		recorded, err := q.RecordPasskeyUse(ctx, store.RecordPasskeyUseParams{
			ID: stored.ID, UserID: owner.id, SignCount: int64(credential.Authenticator.SignCount),
			BackupState: credential.Flags.BackupState, PreviousSignCount: stored.SignCount,
		})
		if err != nil {
			return fmt.Errorf("identity: recording the use of a passkey: %w", err)
		}
		// Another request used the passkey with the same counter a moment ago.
		if recorded == 0 {
			refusal = errPasskeyRefused
			return nil
		}
		switch account.Status {
		case statusActive:
		case statusSuspended:
			refusal = m.accountSuspended(account.StatusReason)
			return nil
		default:
			refusal = errPasskeyRefused
			return nil
		}
		if err := q.NoteSuccessfulLogin(ctx, owner.id); err != nil {
			return fmt.Errorf("identity: recording a sign-in: %w", err)
		}
		if err := recordEvent(ctx, q, "login_succeeded", &owner.id, "", metaOf(r), map[string]any{"method": "passkey"}); err != nil {
			return err
		}
		// A sign-in that was waiting for its second step is complete as well.
		if err := withdrawTokens(ctx, q, owner.id, purposePendingSignIn); err != nil {
			return err
		}
		issued, err = m.startSession(ctx, tx, r, owner.id, authn.MethodPasskey, authn.MFAPasskey)
		return err
	})
	if err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	m.clearPendingCookie(w, r)
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, signedIn)
}

// refusePasskey records why an assertion was not accepted and returns the answer
// for the caller, which never says why.
func (m *Module) refusePasskey(ctx context.Context, r *http.Request, userID *uuid.UUID, cause error, answer *apperr.Error) error {
	detail := map[string]any{}
	if cause != nil {
		// The library's errors describe the ceremony, not the person.
		if protocolErr, ok := errors.AsType[*protocol.Error](cause); ok {
			detail["why"] = protocolErr.Details
		} else {
			detail["why"] = cause.Error()
		}
	}
	if err := recordEvent(ctx, m.q, "passkey_refused", userID, "", metaOf(r), detail); err != nil {
		return err
	}
	return answer
}

// beginPasskeyReauth starts a fresh verification limited to the account's own
// passkeys.
func (m *Module) beginPasskeyReauth(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p := principal(r)
	user, err := m.loadPasskeyUser(ctx, p.UserID, p.Email, p.DisplayName)
	if err != nil {
		return err
	}
	if len(user.credentials) == 0 {
		return errNoPasskeys
	}
	assertion, session, err := m.passkeys.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return fmt.Errorf("identity: starting a passkey verification: %w", err)
	}
	options, err := m.saveChallenge(ctx, challengeReauth, &p.UserID, session, assertion.Response)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, options)
}

// finishPasskeyReauth gives the session a fresh verification. The assertion
// verified the user, so it also counts as the session's second factor.
func (m *Module) finishPasskeyReauth(w http.ResponseWriter, r *http.Request) error {
	in, err := decodePasskeyAnswer(w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	p := principal(r)
	session, err := m.takeChallenge(ctx, in.ChallengeID, challengeReauth, &p.UserID)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil {
		return errPasskeyNotVerified
	}
	user, err := m.loadPasskeyUser(ctx, p.UserID, p.Email, p.DisplayName)
	if err != nil {
		return err
	}
	credential, err := m.passkeys.ValidateLogin(user, session, parsed)
	if err != nil {
		return m.refusePasskey(ctx, r, &p.UserID, err, errPasskeyNotVerified)
	}
	if credential.Authenticator.CloneWarning {
		return m.refusePasskey(ctx, r, &p.UserID, errors.New("the signature counter did not advance"), errPasskeyNotVerified)
	}
	stored := user.rows[string(credential.ID)]

	var (
		issued  issuedSession
		refusal error
		now     time.Time
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		recorded, err := m.q.WithTx(tx).RecordPasskeyUse(ctx, store.RecordPasskeyUseParams{
			ID: stored.ID, UserID: p.UserID, SignCount: int64(credential.Authenticator.SignCount),
			BackupState: credential.Flags.BackupState, PreviousSignCount: stored.SignCount,
		})
		if err != nil {
			return fmt.Errorf("identity: recording the use of a passkey: %w", err)
		}
		if recorded == 0 {
			refusal = errPasskeyNotVerified
			return nil
		}
		if err := m.deps.Auth.Sessions.MarkMFA(ctx, tx, p.SessionID, authn.MFAPasskey); err != nil {
			return err
		}
		if now, err = pg.ClockNow(ctx, tx); err != nil {
			return err
		}
		issued, err = m.rotateSession(ctx, tx, p.SessionID)
		return err
	})
	if err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, freshAuth{FreshUntil: now.Add(FreshWindow)})
}

// beginPasskeyRegistration starts adding a passkey. The options exclude the
// passkeys the account has, so an authenticator is not registered twice.
func (m *Module) beginPasskeyRegistration(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p := principal(r)
	account, err := m.q.GetCredentials(ctx, p.Email)
	if err != nil {
		return fmt.Errorf("identity: reading the account: %w", err)
	}
	if err := checkFactorChange(p, store.GetCredentialsByIDRow(account)); err != nil {
		return err
	}
	user, err := m.loadPasskeyUser(ctx, p.UserID, p.Email, p.DisplayName)
	if err != nil {
		return err
	}
	if len(user.credentials) >= maxPasskeys {
		return errPasskeyLimit
	}
	creation, session, err := m.passkeys.BeginRegistration(user,
		webauthn.WithExclusions(webauthn.Credentials(user.credentials).CredentialDescriptors()),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation))
	if err != nil {
		return fmt.Errorf("identity: starting a passkey registration: %w", err)
	}
	options, err := m.saveChallenge(ctx, challengeRegister, &p.UserID, session, creation.Response)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, options)
}

// passkeyView is the contract's Passkey.
type passkeyView struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Synced     bool       `json:"synced"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// finishPasskeyRegistration verifies the attestation and saves the passkey.
func (m *Module) finishPasskeyRegistration(w http.ResponseWriter, r *http.Request) error {
	in, err := decodePasskeyAnswer(w, r)
	if err != nil {
		return err
	}
	name := "Passkey"
	if in.Name != nil {
		var ok bool
		if name, ok = cleanName(*in.Name, 1, 60); !ok {
			return apperr.Validation(apperr.Field("name", "invalid", "Enter a name of 1 to 60 characters."))
		}
	}
	ctx := r.Context()
	p := principal(r)
	session, err := m.takeChallenge(ctx, in.ChallengeID, challengeRegister, &p.UserID)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(in.Credential)
	if err != nil {
		return errPasskeyVerification
	}
	user := &passkeyUser{id: p.UserID, email: p.Email, displayName: p.DisplayName}
	credential, err := m.passkeys.CreateCredential(user, session, parsed)
	if err != nil {
		return m.refusePasskey(ctx, r, &p.UserID, err, errPasskeyVerification)
	}
	transports := make([]string, len(credential.Transport))
	for i, transport := range credential.Transport {
		transports[i] = string(transport)
	}

	var (
		saved  store.InsertPasskeyRow
		issued issuedSession
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		// The account row is locked, so two registrations cannot both pass the limit.
		account, err := q.GetCredentialsByID(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		if err := checkFactorChange(p, account); err != nil {
			return err
		}
		count, err := q.CountPasskeys(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: counting passkeys: %w", err)
		}
		if count >= maxPasskeys {
			return errPasskeyLimit
		}
		saved, err = q.InsertPasskey(ctx, store.InsertPasskeyParams{
			UserID:          p.UserID,
			CredentialID:    credential.ID,
			PublicKey:       credential.PublicKey,
			AttestationType: credential.AttestationFormat,
			Aaguid:          credential.Authenticator.AAGUID,
			SignCount:       int64(credential.Authenticator.SignCount),
			Transports:      transports,
			BackupEligible:  credential.Flags.BackupEligible,
			BackupState:     credential.Flags.BackupState,
			Name:            name,
		})
		if err != nil {
			return err
		}
		if err := recordEvent(ctx, q, "passkey_added", &p.UserID, "", metaOf(r), nil); err != nil {
			return err
		}
		if err := notifySecurity(ctx, tx, p.UserID, "passkey_added", metaOf(r)); err != nil {
			return err
		}
		// The ceremony verified the user with the new authenticator: the session
		// has shown a second factor, and gets a new token for it.
		if err := m.deps.Auth.Sessions.MarkMFA(ctx, tx, p.SessionID, authn.MFAPasskey); err != nil {
			return err
		}
		issued, err = m.rotateSession(ctx, tx, p.SessionID)
		return err
	})
	if pg.IsUniqueViolation(err, "webauthn_credentials_credential_id_key") {
		return errPasskeyRegistered
	}
	if err != nil {
		if _, refused := apperr.As(err); refused {
			return err
		}
		return fmt.Errorf("identity: saving a passkey: %w", err)
	}
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusCreated, passkeyView{
		ID: saved.ID, Name: saved.Name, Synced: saved.BackupState, CreatedAt: saved.CreatedAt, LastUsedAt: saved.LastUsedAt,
	})
}

func (m *Module) listPasskeys(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	p := principal(r)
	rows, err := m.q.ListPasskeys(r.Context(), store.ListPasskeysParams{UserID: p.UserID, PageLimit: page.Limit(), PageOffset: page.Offset()})
	if err != nil {
		return fmt.Errorf("identity: listing passkeys: %w", err)
	}
	total, err := m.q.CountPasskeys(r.Context(), p.UserID)
	if err != nil {
		return fmt.Errorf("identity: counting passkeys: %w", err)
	}
	items := make([]passkeyView, 0, len(rows))
	for _, row := range rows {
		items = append(items, passkeyView{ID: row.ID, Name: row.Name, Synced: row.BackupState, CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

type passkeyPatch struct {
	Name string `json:"name"`
}

func (m *Module) renamePasskey(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in passkeyPatch
	if err := decode(w, r, &in); err != nil {
		return err
	}
	name, ok := cleanName(in.Name, 1, 60)
	if !ok {
		return apperr.Validation(apperr.Field("name", "invalid", "Enter a name of 1 to 60 characters."))
	}
	// Ownership is part of the statement: another account's passkey is not found.
	row, err := m.q.RenamePasskey(r.Context(), store.RenamePasskeyParams{ID: id, UserID: principal(r).UserID, Name: name})
	if isNotFound(err) {
		return apperr.NotFound("passkey")
	}
	if err != nil {
		return fmt.Errorf("identity: renaming a passkey: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, passkeyView{ID: row.ID, Name: row.Name, Synced: row.BackupState, CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt})
}

// deletePasskey removes a passkey unless that would leave the account without a
// way in, or a staff account without a second factor.
func (m *Module) deletePasskey(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	p := principal(r)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentialsByID(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		exists, err := q.PasskeyExists(ctx, store.PasskeyExistsParams{ID: id, UserID: p.UserID})
		if err != nil {
			return fmt.Errorf("identity: reading a passkey: %w", err)
		}
		if !exists {
			return apperr.NotFound("passkey")
		}
		if err := checkFactorChange(p, account); err != nil {
			return err
		}
		count, err := q.CountPasskeys(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: counting passkeys: %w", err)
		}
		if count == 1 {
			if account.PasswordHash == nil {
				return errLastSignInMethod
			}
			if account.IsStaff && !account.TOTPEnabled {
				return errSecondFactorRequired
			}
		}
		if _, err := q.DeletePasskey(ctx, store.DeletePasskeyParams{ID: id, UserID: p.UserID}); err != nil {
			return fmt.Errorf("identity: removing a passkey: %w", err)
		}
		if err := recordEvent(ctx, q, "passkey_removed", &p.UserID, "", metaOf(r), nil); err != nil {
			return err
		}
		return notifySecurity(ctx, tx, p.UserID, "passkey_removed", metaOf(r))
	})
	if err != nil {
		return err
	}
	return httpx.OK(w)
}
