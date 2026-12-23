package media

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

const (
	// maxUploadBytes is the contract's ceiling for byte_size; the limit of a
	// purpose may be lower.
	maxUploadBytes = 25 * mebibyte

	maxFilenameRunes = 255
	// keptFilenameRunes is how much of a file name is kept for the uploader's
	// reference.
	keptFilenameRunes = 120
)

// uploadInput is the contract's UploadInput.
type uploadInput struct {
	Purpose      string  `json:"purpose"`
	ListingID    *string `json:"listing_id"`
	SettlementID *string `json:"settlement_id"`
	Category     *string `json:"category"`
	Slot         *string `json:"slot"`
	Filename     string  `json:"filename"`
	ContentType  string  `json:"content_type"`
	ByteSize     int64   `json:"byte_size"`
}

// reservation is a validated uploadInput.
type reservation struct {
	purpose      string
	rule         purposeRule
	listingID    *uuid.UUID
	settlementID *uuid.UUID
	category     *string
	slot         *string
	filename     string
	contentType  string
}

// createUpload reserves an asset for a file the caller is about to send.
func (m *Module) createUpload(w http.ResponseWriter, r *http.Request) error {
	principal, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return apperr.Unauthenticated()
	}
	var input uploadInput
	if err := httpx.DecodeJSON(w, r, &input, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	res, err := m.validateReservation(input)
	if err != nil {
		return err
	}

	ctx := r.Context()
	var created store.InsertReservationRow
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := m.checkTarget(ctx, q, principal, res); err != nil {
			return err
		}
		visibility := visibilityPrivate
		if res.rule.public {
			visibility = visibilityPublic
		}
		created, err = q.InsertReservation(ctx, store.InsertReservationParams{
			Owner:               principal.UserID,
			ListingID:           res.listingID,
			SettlementID:        res.settlementID,
			Purpose:             res.purpose,
			Visibility:          visibility,
			Category:            res.category,
			Slot:                res.slot,
			OriginalFilename:    &res.filename,
			DeclaredContentType: &res.contentType,
		})
		// The listing can be frozen between the check and the insert; the
		// schema then refuses a new public asset.
		if pg.IsRestrictViolation(err) {
			return errListingNotEditable
		}
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, UploadTicket{
		AssetID:              created.ID,
		UploadPath:           "/v1/uploads/" + created.ID.String() + "/content",
		Method:               http.MethodPut,
		MaxBytes:             res.rule.maxBytes,
		AcceptedContentTypes: res.rule.types,
		ExpiresAt:            created.CreatedAt.Add(reservationTTL),
	})
}

// validateReservation checks an input against the table of purposes and reports
// every problem at once.
func (m *Module) validateReservation(in uploadInput) (reservation, error) {
	var problems []apperr.FieldError
	invalid := func(field, code, message string) {
		problems = append(problems, apperr.Field(field, code, message))
	}

	res := reservation{purpose: in.Purpose, contentType: in.ContentType}
	rule, known := purposes[in.Purpose]
	if !known {
		invalid("purpose", "unknown_purpose", "Is not a purpose an upload can have.")
		return res, apperr.Validation(problems...)
	}
	res.rule = rule

	res.listingID = parseOptionalID(in.ListingID, "listing_id", invalid)
	res.settlementID = parseOptionalID(in.SettlementID, "settlement_id", invalid)
	switch rule.target {
	case targetListing:
		if in.ListingID == nil {
			invalid("listing_id", "required", "Is required for this purpose.")
		}
		if in.SettlementID != nil {
			invalid("settlement_id", "not_allowed", "Does not apply to this purpose.")
		}
	case targetSettlement:
		if in.SettlementID == nil {
			invalid("settlement_id", "required", "Is required for this purpose.")
		}
		if in.ListingID != nil {
			invalid("listing_id", "not_allowed", "Does not apply to this purpose.")
		}
	case targetAccount:
		if in.ListingID != nil {
			invalid("listing_id", "not_allowed", "Does not apply to this purpose.")
		}
		if in.SettlementID != nil {
			invalid("settlement_id", "not_allowed", "Does not apply to this purpose.")
		}
	}

	switch {
	case rule.public && in.Category == nil:
		invalid("category", "required", "Is required for photographs and public documents.")
	case !rule.public && in.Category != nil:
		invalid("category", "not_allowed", "Applies to photographs and public documents only.")
	case in.Category != nil && !slices.Contains(mediaCategories, *in.Category):
		invalid("category", "unknown_category", "Is not a gallery category.")
	default:
		res.category = in.Category
	}

	if in.Slot != nil {
		slot, known := m.deps.Market.PhotoSlot(*in.Slot)
		switch {
		case in.Purpose != PurposeListingPhoto:
			invalid("slot", "not_allowed", "Applies to listing photographs only.")
		case len(*in.Slot) > 40 || !slotPattern.MatchString(*in.Slot) || !known:
			invalid("slot", "unknown_slot", "Is not one of the guided photographs.")
		case in.Category != nil && slot.Category != *in.Category:
			// A guided photograph has its place in the gallery.
			invalid("slot", "category_mismatch", "This guided photograph belongs to the category "+slot.Category+".")
		default:
			res.slot = in.Slot
		}
	}

	if !validFilename(in.Filename) {
		invalid("filename", "invalid_filename", "Must be a file name of 1 to 255 characters, without a path.")
	}
	res.filename = sanitiseFilename(in.Filename)

	switch {
	case !slices.Contains(documentTypes, in.ContentType):
		invalid("content_type", "unknown_type", "Must be image/jpeg, image/png, image/webp or application/pdf.")
	case !slices.Contains(rule.types, in.ContentType):
		invalid("content_type", "not_accepted", "This purpose accepts "+strings.Join(rule.types, ", ")+".")
	}
	switch {
	case in.ByteSize < 1 || in.ByteSize > maxUploadBytes:
		invalid("byte_size", "out_of_range", fmt.Sprintf("Must be between 1 and %d bytes.", int64(maxUploadBytes)))
	case in.ByteSize > rule.maxBytes:
		invalid("byte_size", "too_large", fmt.Sprintf("This purpose accepts files of up to %d bytes.", rule.maxBytes))
	}

	if len(problems) > 0 {
		return res, apperr.Validation(problems...)
	}
	return res, nil
}

func parseOptionalID(raw *string, field string, invalid func(field, code, message string)) *uuid.UUID {
	if raw == nil {
		return nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil || len(*raw) != 36 {
		invalid(field, "invalid_uuid", "Must be a UUID.")
		return nil
	}
	return &id
}

// checkTarget decides, inside the reserving transaction, whether the caller may
// attach a file of this purpose to its target, and whether the target has room.
// A target the caller has nothing to do with is not found.
func (m *Module) checkTarget(ctx context.Context, q *store.Queries, principal authn.Principal, res reservation) error {
	count := store.CountActiveAssetsParams{
		Purpose:          res.purpose,
		TicketTtlSeconds: reservationTTL.Seconds(),
		ListingID:        res.listingID,
		SettlementID:     res.settlementID,
		Owner:            principal.UserID,
	}
	lockName, total := "account:"+principal.UserID.String(), res.rule.limit
	switch res.rule.target {
	case targetListing:
		if err := m.checkListing(ctx, q, principal, *res.listingID, res.purpose); err != nil {
			return err
		}
		lockName, total = "listing:"+res.listingID.String(), maxListingFiles
	case targetSettlement:
		if err := checkSettlement(ctx, q, principal.UserID, *res.settlementID); err != nil {
			return err
		}
		// A party's files are counted per party, so neither can fill the
		// settlement and shut the other out.
		lockName = "settlement:" + res.settlementID.String() + ":" + principal.UserID.String()
		total = maxSettlementFilesPerParty
	}
	if err := q.LockUploadTarget(ctx, lockName); err != nil {
		return fmt.Errorf("media: locking the upload target: %w", err)
	}
	held, err := q.CountActiveAssets(ctx, count)
	if err != nil {
		return fmt.Errorf("media: counting the files of the upload target: %w", err)
	}
	if held.OfPurpose >= int64(res.rule.limit) || held.Total >= int64(total) {
		return errMediaLimitReached
	}
	return nil
}

// checkListing applies the two ways a caller may attach to a listing: as its
// seller or a member of the seller's team, while the seller can still edit it;
// or as a reviewer adding the report of an inspection, while it is under review.
func (m *Module) checkListing(ctx context.Context, q *store.Queries, principal authn.Principal, listingID uuid.UUID, purpose string) error {
	asReviewer := purpose == PurposeInspectionReport && principal.Can(authz.ReviewListings) && principal.MFAVerified()
	listing, err := q.GetListingForUpload(ctx, store.GetListingForUploadParams{
		ID: listingID, Caller: principal.UserID, AsReviewer: asReviewer,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("listing")
	}
	if err != nil {
		return fmt.Errorf("media: reading the listing of an upload: %w", err)
	}
	if !listingAccepts(listing.Status, listing.FrozenAt, listing.OnSellerSide) {
		return errListingNotEditable
	}
	return nil
}

// listingAccepts reports whether a listing in this state takes new files from
// the seller's side or, otherwise, from a reviewer.
func listingAccepts(status string, frozenAt *time.Time, sellerSide bool) bool {
	if frozenAt != nil {
		return false
	}
	if sellerSide {
		return status == "draft" || status == "changes_requested"
	}
	return status == "submitted" || status == "changes_requested" || status == "approved"
}

func checkSettlement(ctx context.Context, q *store.Queries, caller, settlementID uuid.UUID) error {
	settlement, err := q.GetSettlementForUpload(ctx, store.GetSettlementForUploadParams{ID: settlementID, Caller: caller})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("settlement")
	}
	if err != nil {
		return fmt.Errorf("media: reading the settlement of an upload: %w", err)
	}
	if settlement.Status == "cancelled" || settlement.Status == "refunded" {
		return errSettlementNotOpen
	}
	return nil
}

// uploadContent receives the file of a reserved upload into quarantine.
//
// Every refusal is answered only after the rest of the body has been read. A
// browser that is still sending when the connection closes reports a network
// failure and never shows the answer.
func (m *Module) uploadContent(w http.ResponseWriter, r *http.Request) error {
	err := m.receiveUpload(w, r)
	if err != nil {
		_, _ = io.Copy(io.Discard, r.Body) // bounded by the router's body limit
	}
	return err
}

func (m *Module) receiveUpload(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	principal, ok := authn.PrincipalFrom(ctx)
	if !ok {
		return apperr.Unauthenticated()
	}
	id, err := httpx.PathUUID(r, "asset_id")
	if err != nil {
		return err
	}
	q := store.New(m.deps.Pool)
	row, err := q.GetAssetForCaller(ctx, store.GetAssetForCallerParams{ID: id, Caller: principal.UserID})
	// A reservation takes its file from the account that made it and no other.
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !row.IsUploader) {
		return apperr.NotFound("upload")
	}
	if err != nil {
		return fmt.Errorf("media: reading the reservation: %w", err)
	}
	asset := row.MediaAsset
	if asset.Status != StatusPendingUpload {
		return errUploadAlreadyReceived
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return err
	}
	if !now.Before(asset.CreatedAt.Add(reservationTTL)) {
		// The reservation was discarded at its expiry; the sweep removes the row.
		return apperr.NotFound("upload")
	}
	rule, known := purposes[asset.Purpose]
	if !known {
		return fmt.Errorf("media: asset %s has the unknown purpose %q", id, asset.Purpose)
	}
	// What was true when the upload was reserved must still be true.
	switch rule.target {
	case targetListing:
		// Somebody who has left the seller's team keeps no right to the listing;
		// the only other way in is a reviewer's inspection report.
		if !row.OnSellerSide && !(asset.Purpose == PurposeInspectionReport &&
			principal.Can(authz.ReviewListings) && principal.MFAVerified()) {
			return errForbidden
		}
		if row.ListingStatus == nil || !listingAccepts(*row.ListingStatus, row.ListingFrozenAt, row.OnSellerSide) {
			return errListingNotEditable
		}
	case targetSettlement:
		if err := checkSettlement(ctx, q, principal.UserID, *asset.SettlementID); err != nil {
			return err
		}
	}

	declared, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !slices.Contains(rule.types, declared) {
		return errUnsupportedMediaType
	}
	switch {
	case r.ContentLength < 0:
		return apperr.Validation(apperr.Field("Content-Length", "required", "Send the size of the file in the Content-Length header."))
	case r.ContentLength == 0:
		return apperr.Validation(apperr.Field("Content-Length", "empty", "The file is empty."))
	case r.ContentLength > rule.maxBytes:
		return errPayloadTooLarge
	}

	file, err := m.receive(ctx, id, r.Body, r.ContentLength, rule, declared)
	if err != nil {
		return err
	}
	filename := withExtension(deref(asset.OriginalFilename), file.contentType)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		if err := markReceived(ctx, tx, id, principal.UserID, file, declared, filename); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, JobProcess, assetJob{AssetID: id})
		return err
	})
	if err != nil {
		// Nothing points at the file, so it must not stay.
		m.discard(ctx, storage.Private, file.key)
		if pg.IsRestrictViolation(err) {
			return errListingNotEditable
		}
		return err
	}

	row, err = q.GetAssetForCaller(ctx, store.GetAssetForCallerParams{ID: id, Caller: principal.UserID})
	if err != nil {
		return fmt.Errorf("media: reading the received upload: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, m.ownerView(ctx, row.MediaAsset, row.ListingFrozenAt))
}

// markReceived records an arrived file on its reservation. It fails with
// errUploadAlreadyReceived when the reservation is no longer waiting: another
// request delivered first, or the reservation was withdrawn.
func markReceived(ctx context.Context, tx pgx.Tx, id, owner uuid.UUID, file receivedFile, declared, filename string) error {
	params := store.MarkReceivedParams{
		ID:                  id,
		Owner:               owner,
		OriginalKey:         &file.key,
		OriginalFilename:    &filename,
		DeclaredContentType: nonEmpty(declared),
		DetectedContentType: &file.contentType,
		ByteSize:            &file.size,
		Sha256:              file.sha256,
	}
	if file.width > 0 && file.height > 0 {
		width, height := int32(file.width), int32(file.height)
		params.Width, params.Height = &width, &height
	}
	_, err := store.New(tx).MarkReceived(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return errUploadAlreadyReceived
	}
	if err != nil {
		return fmt.Errorf("media: recording the received file: %w", err)
	}
	return nil
}

// receivedFile is a file that passed the arrival checks and is in quarantine.
type receivedFile struct {
	key         string
	size        int64
	sha256      []byte
	contentType string
	// width and height are what the header of an image claims; zero for a PDF.
	width, height int
}

var (
	// errOverLimit ends the reading of a body that is longer than its limit.
	errOverLimit = errors.New("media: the file is larger than its limit")
	// errNotStored tells the inspector that the file it was reading is gone.
	errNotStored = errors.New("media: the file could not be stored")
)

// limitedReader fails with errOverLimit as soon as more than its limit has been
// read. Unlike io.LimitReader it does not pass a truncated file off as whole.
type limitedReader struct {
	r    io.Reader
	left int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if l.left -= int64(n); l.left < 0 {
		return n, errOverLimit
	}
	return n, err
}

// countingHash feeds a hash and counts what went through it.
type countingHash struct {
	hash.Hash
	n int64
}

func (c *countingHash) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return c.Hash.Write(p)
}

// receive streams body into a new quarantine object and inspects it on the way
// through: one pass, in constant memory. size is the announced length, or -1.
//
// The bytes go to storage and, through a pipe, to the inspector, which reads the
// type from the signature, the dimensions from the header and follows the file's
// structure to its end. The moment it refuses the file the pipe breaks, storage
// stops receiving, and nothing is kept. declared, when given, is the type the
// sender announced; the file must be that and one the purpose accepts.
//
// The error is one of this domain's refusals, or a failure to store.
func (m *Module) receive(ctx context.Context, asset uuid.UUID, body io.Reader, size int64, rule purposeRule, declared string) (receivedFile, error) {
	file := receivedFile{key: quarantineKey(asset)}
	digest := &countingHash{Hash: sha256.New()}

	pipeOut, pipeIn := io.Pipe()
	type verdict struct {
		found inspection
		err   error
	}
	verdicts := make(chan verdict, 1)
	go func() {
		found, err := inspect(pipeOut, func(contentType string) error {
			if !slices.Contains(rule.types, contentType) || (declared != "" && contentType != declared) {
				return errFileTypeMismatch
			}
			return nil
		})
		if err != nil {
			// Breaking the pipe is what stops the upload.
			_ = pipeOut.CloseWithError(err)
		} else {
			// A container can end before the file does; the rest is still stored.
			_, _ = io.Copy(io.Discard, pipeOut)
		}
		verdicts <- verdict{found, err}
	}()

	source := io.TeeReader(io.TeeReader(&limitedReader{r: body, left: rule.maxBytes}, digest), pipeIn)
	// Stored without a type of its own: nothing is served from quarantine.
	putErr := m.putObject(ctx, storage.Private, file.key, source, size, storage.DefaultContentType)
	if putErr != nil {
		// Not putErr itself: a body that ended early would read to the inspector
		// like a file that is cut short, which is a different answer.
		_ = pipeIn.CloseWithError(errNotStored)
	} else {
		_ = pipeIn.Close()
	}
	inspected := <-verdicts

	if refusal := arrivalRefusal(inspected.err); refusal != nil || putErr != nil {
		m.discard(ctx, storage.Private, file.key)
		switch {
		case refusal != nil:
			return receivedFile{}, refusal
		case errors.Is(putErr, errOverLimit):
			return receivedFile{}, errPayloadTooLarge
		case errors.Is(putErr, storage.ErrSizeMismatch), errors.Is(putErr, io.ErrUnexpectedEOF):
			return receivedFile{}, errUploadIncomplete
		}
		return receivedFile{}, fmt.Errorf("media: storing an upload: %w", putErr)
	}
	if inspected.err != nil {
		m.discard(ctx, storage.Private, file.key)
		return receivedFile{}, fmt.Errorf("media: inspecting an upload: %w", inspected.err)
	}
	if size >= 0 && digest.n != size {
		m.discard(ctx, storage.Private, file.key)
		return receivedFile{}, errUploadIncomplete
	}
	file.size = digest.n
	file.sha256 = digest.Sum(nil)
	file.contentType = inspected.found.contentType
	file.width, file.height = inspected.found.width, inspected.found.height
	return file, nil
}

// arrivalRefusal maps what the inspector found wrong with a file to the answer
// the uploader gets, or nil when it found nothing wrong with the file itself.
func arrivalRefusal(err error) error {
	switch {
	case errors.Is(err, errFileTypeMismatch), errors.Is(err, errUnknownType):
		return errFileTypeMismatch
	case errors.Is(err, errTooManyPixels):
		return errImageTooLarge
	case errors.Is(err, errDamaged):
		return errFileUnreadable
	case errors.Is(err, errAnimated):
		return errFileUnreadable.WithExtra("reason", "animated")
	}
	return nil
}

// validFilename applies the contract's rule for UploadInput.filename.
func validFilename(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > maxFilenameRunes || !utf8.ValidString(name) {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return r == '/' || r == '\\' || r < 0x20 })
}

// sanitiseFilename reduces a client-supplied name to something safe to keep and
// to suggest as the name of a download: the last path component, without control
// characters or the characters file systems reserve, of a bounded length. The
// name is kept for the uploader's reference only. It never names an object in
// storage and never appears on a public page.
func sanitiseFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), r == utf8.RuneError, strings.ContainsRune(`<>:"|?*`, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, " .")
	if runes := []rune(name); len(runes) > keptFilenameRunes {
		// The end of a name says what kind of file it is; keep it.
		ext := []rune(path.Ext(name))
		if len(ext) > 10 {
			ext = nil
		}
		name = strings.TrimRight(string(runes[:keptFilenameRunes-len(ext)]), " .") + string(ext)
	}
	if name == "" {
		return "upload"
	}
	return name
}

// extensions lists, per type, the endings a file name of that type may keep. The
// first is the one given to a name that has none of them.
var extensions = map[string][]string{
	TypeJPEG: {".jpg", ".jpeg", ".jpe", ".jfif"},
	TypePNG:  {".png"},
	TypeWebP: {".webp"},
	TypePDF:  {".pdf"},
}

// withExtension makes a file name end the way its content does, so that a
// download is never saved under a name that claims another kind of file.
func withExtension(name, contentType string) string {
	allowed := extensions[contentType]
	if len(allowed) == 0 || slices.Contains(allowed, strings.ToLower(path.Ext(name))) {
		return name
	}
	return name + allowed[0]
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
