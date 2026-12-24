package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// Job kinds the sandbox runs after commit.
const (
	// KindSandboxDeliver sends signed events to the webhook endpoint, in the
	// order its payload lists them.
	KindSandboxDeliver = "settlement.sandbox_deliver"
	// KindSandboxSettle completes a payment that was left processing.
	KindSandboxSettle = "settlement.sandbox_settle"
)

// The sandbox's own words for the state of a payment (sandbox_psp.payments.status).
const (
	sandboxRequiresAction    = "requires_action"
	sandboxProcessing        = "processing"
	sandboxSucceeded         = "succeeded"
	sandboxFailed            = "failed"
	sandboxRefunded          = "refunded"
	sandboxPartiallyRefunded = "partially_refunded"
)

// Outcome is how the person on the sandbox's hosted page lets a payment end.
type Outcome string

const (
	// OutcomeSucceed: the payment succeeds and one event says so.
	OutcomeSucceed Outcome = "succeed"
	// OutcomeFail: the attempt fails.
	OutcomeFail Outcome = "fail"
	// OutcomeDelay: the payment is left processing and succeeds later.
	OutcomeDelay Outcome = "delay"
	// OutcomeSucceedDuplicateEvent: the payment succeeds and the same event is
	// delivered twice.
	OutcomeSucceedDuplicateEvent Outcome = "succeed_duplicate_event"
	// OutcomeSucceedEventsOutOfOrder: the payment succeeds and the event saying so
	// arrives before the older event that said it was pending.
	OutcomeSucceedEventsOutOfOrder Outcome = "succeed_events_out_of_order"
)

// Outcomes lists every outcome the hosted page offers.
func Outcomes() []Outcome {
	return []Outcome{OutcomeSucceed, OutcomeFail, OutcomeDelay, OutcomeSucceedDuplicateEvent, OutcomeSucceedEventsOutOfOrder}
}

// Limits of the delay outcome.
const (
	DefaultSandboxDelay = 30 * time.Second
	MinSandboxDelay     = 5 * time.Second
	MaxSandboxDelay     = time.Hour
)

// ErrAlreadyDecided means the payment on the hosted page has already been
// completed, one way or the other.
var ErrAlreadyDecided = errors.New("payments: the sandbox payment has already been decided")

// SandboxConfig says where the sandbox lives and whom it reports to.
type SandboxConfig struct {
	// WebhookURL is the merchant's webhook endpoint: the public address of this
	// API followed by the webhook path for the sandbox.
	WebhookURL string
	// WebhookSecret is the secret shared with the merchant.
	WebhookSecret string
	// HostedPageURL is the address of the hosted payment page; the checkout token
	// is appended to it as a path segment.
	HostedPageURL string
	// MerchantName is shown on the hosted page.
	MerchantName string
	// HTTP sends the deliveries. Nil means a client with a ten-second timeout.
	HTTP *http.Client
	// Logger receives delivery failures. Nil means slog.Default().
	Logger *slog.Logger
}

// Sandbox is the local payment provider. Its ledger (sandbox_psp.payments and
// sandbox_psp.events) is the provider's truth and is kept apart from the
// marketplace's own tables: the marketplace learns what happened to a payment the
// way it would from a real provider, through signed webhook deliveries over HTTP
// and through FetchPayment.
type Sandbox struct {
	pool     *pgxpool.Pool
	cfg      SandboxConfig
	tokenKey []byte
}

var _ Provider = (*Sandbox)(nil)

// NewSandbox returns the sandbox provider on pool.
func NewSandbox(pool *pgxpool.Pool, cfg SandboxConfig) *Sandbox {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	cfg.WebhookURL = strings.TrimRight(cfg.WebhookURL, "/")
	cfg.HostedPageURL = strings.TrimRight(cfg.HostedPageURL, "/")
	// Checkout tokens are derived from the sandbox's secret under their own label,
	// so a token can never double as a webhook signature.
	mac := hmac.New(sha256.New, []byte(cfg.WebhookSecret))
	mac.Write([]byte("alder sandbox: checkout tokens"))
	return &Sandbox{pool: pool, cfg: cfg, tokenKey: mac.Sum(nil)}
}

// Key implements Provider.
func (s *Sandbox) Key() string { return config.PaymentsSandbox }

// Sandbox implements Provider.
func (s *Sandbox) Sandbox() bool { return true }

// checkoutToken is the unguessable name of an order's hosted page. It is derived
// from the order and the sandbox's secret, so asking for the same order's checkout
// again gives the same page, and nothing but the hash of the token is stored.
func (s *Sandbox) checkoutToken(merchantOrder uuid.UUID) string {
	mac := hmac.New(sha256.New, s.tokenKey)
	mac.Write([]byte(merchantOrder.String()))
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

const (
	tokenPrefix = "psb_"
	// tokenLength is the prefix plus 32 bytes in unpadded base64url.
	tokenLength = len(tokenPrefix) + 43
	refPrefix   = "sbx_pay_"
	eventPrefix = "evt_sbx_"
)

var refEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// refForToken is the payment reference of a checkout token: a one-way digest, so
// the reference, which staff and webhook events carry, does not open the page.
func refForToken(token string) string {
	sum := sha256.Sum256([]byte("alder sandbox: payment reference of " + token))
	return refPrefix + refEncoding.EncodeToString(sum[:10])
}

func eventIDFor(what string) string {
	sum := sha256.Sum256([]byte("alder sandbox: event for " + what))
	return eventPrefix + refEncoding.EncodeToString(sum[:10])
}

func newEventID() (string, error) {
	var random [10]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("payments: sandbox event id: %w", err)
	}
	return eventPrefix + refEncoding.EncodeToString(random[:]), nil
}

// CreateCheckout implements Provider.
func (s *Sandbox) CreateCheckout(ctx context.Context, req CheckoutRequest) (Checkout, error) {
	if req.AmountMinor <= 0 || !money.Known(req.Currency) {
		return Checkout{}, fmt.Errorf("payments: sandbox checkout for order %s: the amount or currency is not valid", req.MerchantOrder)
	}
	token := s.checkoutToken(req.MerchantOrder)
	ref := refForToken(token)
	q := store.New(s.pool)
	var description *string
	if req.Description != "" {
		description = &req.Description
	}
	if err := q.SandboxInsertPayment(ctx, store.SandboxInsertPaymentParams{
		Ref: ref, MerchantOrder: req.MerchantOrder.String(), AmountMinor: req.AmountMinor,
		Currency: req.Currency, Description: description, ReturnURL: req.ReturnURL,
	}); err != nil {
		return Checkout{}, fmt.Errorf("payments: sandbox checkout for order %s: %w", req.MerchantOrder, err)
	}
	payment, err := q.SandboxGetPayment(ctx, ref)
	if err != nil {
		return Checkout{}, fmt.Errorf("payments: sandbox checkout for order %s: %w", req.MerchantOrder, err)
	}
	if payment.MerchantOrder != req.MerchantOrder.String() || payment.AmountMinor != req.AmountMinor || payment.Currency != req.Currency {
		return Checkout{}, fmt.Errorf("payments: sandbox checkout for order %s: a payment exists for other terms", req.MerchantOrder)
	}
	return Checkout{ProviderRef: ref, RedirectURL: s.cfg.HostedPageURL + "/" + token}, nil
}

// FetchPayment implements Provider.
func (s *Sandbox) FetchPayment(ctx context.Context, ref string) (Payment, error) {
	row, err := store.New(s.pool).SandboxGetPayment(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrPaymentNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("payments: sandbox payment %s: %w", ref, err)
	}
	return sandboxPayment(row)
}

func sandboxPayment(row store.SandboxPspPayment) (Payment, error) {
	merchantOrder, err := uuid.Parse(row.MerchantOrder)
	if err != nil {
		return Payment{}, fmt.Errorf("payments: sandbox payment %s has no usable merchant order", row.Ref)
	}
	payment := Payment{
		Ref: row.Ref, MerchantOrder: merchantOrder, AmountMinor: row.AmountMinor, Currency: row.Currency,
		ProviderStatus: row.Status, RefundedMinor: row.RefundedMinor, UpdatedAt: row.UpdatedAt,
	}
	switch row.Status {
	case sandboxRequiresAction:
		payment.Status = StatusCreated
	case sandboxProcessing:
		payment.Status = StatusPending
	case sandboxSucceeded:
		payment.Status = StatusSucceeded
	case sandboxFailed:
		payment.Status = StatusFailed
	case sandboxPartiallyRefunded:
		payment.Status = StatusPartiallyRefunded
	case sandboxRefunded:
		payment.Status = StatusRefunded
	default:
		return Payment{}, fmt.Errorf("payments: sandbox payment %s has the unknown status %q", row.Ref, row.Status)
	}
	return payment, nil
}

// Refund implements Provider. The sandbox returns the money at once, in its own
// ledger, and reports it twice like a real provider: in the answer to this call
// and in a signed payment_refunded event.
func (s *Sandbox) Refund(ctx context.Context, req RefundRequest) (Payment, error) {
	if req.IdempotencyKey == "" {
		return Payment{}, fmt.Errorf("%w: a refund needs an idempotency key", ErrRefundRefused)
	}
	var result Payment
	err := pg.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.SandboxLockPayment(ctx, req.ProviderRef)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPaymentNotFound
		}
		if err != nil {
			return err
		}
		eventID := eventIDFor("refund " + req.ProviderRef + " " + req.IdempotencyKey)
		if _, err := q.SandboxGetEvent(ctx, eventID); err == nil {
			// The same request again: it was carried out once and is not repeated.
			result, err = sandboxPayment(row)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		switch {
		case row.Status != sandboxSucceeded && row.Status != sandboxPartiallyRefunded:
			return fmt.Errorf("%w: the payment is %s", ErrRefundRefused, row.Status)
		case req.Currency != row.Currency:
			return fmt.Errorf("%w: the payment is in %s", ErrRefundRefused, row.Currency)
		case req.AmountMinor <= 0 || req.AmountMinor > row.AmountMinor-row.RefundedMinor:
			return fmt.Errorf("%w: the amount is more than what remains of the payment", ErrRefundRefused)
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		refunded := row.RefundedMinor + req.AmountMinor
		status := sandboxPartiallyRefunded
		if refunded == row.AmountMinor {
			status = sandboxRefunded
		}
		row, err = q.SandboxSetPaymentState(ctx, store.SandboxSetPaymentStateParams{
			Ref: row.Ref, Status: status, RefundedMinor: refunded, SettleAfter: row.SettleAfter, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		if err := s.emit(ctx, tx, row, eventID, EventPaymentRefunded, now); err != nil {
			return err
		}
		if err := enqueueDelivery(ctx, tx, eventID); err != nil {
			return err
		}
		result, err = sandboxPayment(row)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrPaymentNotFound) || errors.Is(err, ErrRefundRefused) {
			return Payment{}, err
		}
		return Payment{}, fmt.Errorf("payments: sandbox refund of %s: %w", req.ProviderRef, err)
	}
	return result, nil
}

// ParseWebhook implements Provider.
func (s *Sandbox) ParseWebhook(_ context.Context, req WebhookRequest) (Event, error) {
	return parseWebhook([]string{s.cfg.WebhookSecret}, req)
}

// HostedPayment is a payment as the sandbox's hosted page shows it.
type HostedPayment struct {
	Ref           string
	MerchantOrder uuid.UUID
	MerchantName  string
	Description   string
	AmountMinor   int64
	Currency      string
	// Status is the sandbox's own word for the payment's state.
	Status string
	// Decidable is true while the payment waits for an outcome.
	Decidable bool
	// ReturnURL is where the page sends the buyer afterwards.
	ReturnURL string
	CreatedAt time.Time
}

// HostedPayment returns the payment a checkout token opens, or ErrPaymentNotFound.
// The token is the only credential: whoever holds the address of the page may see
// and complete the payment, as on a real provider's hosted page.
func (s *Sandbox) HostedPayment(ctx context.Context, token string) (HostedPayment, error) {
	ref, ok := refOfToken(token)
	if !ok {
		return HostedPayment{}, ErrPaymentNotFound
	}
	row, err := store.New(s.pool).SandboxGetPayment(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return HostedPayment{}, ErrPaymentNotFound
	}
	if err != nil {
		return HostedPayment{}, fmt.Errorf("payments: sandbox hosted page: %w", err)
	}
	return s.hosted(row)
}

func refOfToken(token string) (string, bool) {
	if len(token) != tokenLength || !strings.HasPrefix(token, tokenPrefix) {
		return "", false
	}
	return refForToken(token), true
}

func (s *Sandbox) hosted(row store.SandboxPspPayment) (HostedPayment, error) {
	merchantOrder, err := uuid.Parse(row.MerchantOrder)
	if err != nil {
		return HostedPayment{}, fmt.Errorf("payments: sandbox payment %s has no usable merchant order", row.Ref)
	}
	hosted := HostedPayment{
		Ref: row.Ref, MerchantOrder: merchantOrder, MerchantName: s.cfg.MerchantName,
		AmountMinor: row.AmountMinor, Currency: row.Currency, Status: row.Status,
		Decidable: row.Status == sandboxRequiresAction, ReturnURL: row.ReturnURL, CreatedAt: row.CreatedAt,
	}
	if row.Description != nil {
		hosted.Description = *row.Description
	}
	return hosted, nil
}

// Decide ends the payment on the hosted page the way outcome says. The sandbox's
// ledger changes here; the marketplace hears of it afterwards, from the events
// this enqueues for delivery. delay applies to OutcomeDelay only.
func (s *Sandbox) Decide(ctx context.Context, token string, outcome Outcome, delay time.Duration) (HostedPayment, error) {
	ref, ok := refOfToken(token)
	if !ok {
		return HostedPayment{}, ErrPaymentNotFound
	}
	if outcome == OutcomeDelay {
		if delay == 0 {
			delay = DefaultSandboxDelay
		}
		if delay < MinSandboxDelay || delay > MaxSandboxDelay {
			return HostedPayment{}, fmt.Errorf("payments: sandbox delay %s is outside %s to %s", delay, MinSandboxDelay, MaxSandboxDelay)
		}
	}

	var result HostedPayment
	err := pg.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.SandboxLockPayment(ctx, ref)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPaymentNotFound
		}
		if err != nil {
			return err
		}
		if row.Status != sandboxRequiresAction {
			return ErrAlreadyDecided
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		// The sandbox dates its events a millisecond apart so that their order is
		// never in doubt, whatever order they are delivered in.
		later := now.Add(time.Millisecond)

		set := func(status string, at time.Time, settleAfter *time.Time) error {
			row, err = q.SandboxSetPaymentState(ctx, store.SandboxSetPaymentStateParams{
				Ref: row.Ref, Status: status, RefundedMinor: row.RefundedMinor, SettleAfter: settleAfter, UpdatedAt: at,
			})
			return err
		}
		first, err := newEventID()
		if err != nil {
			return err
		}

		switch outcome {
		case OutcomeSucceed, OutcomeSucceedDuplicateEvent:
			if err := set(sandboxSucceeded, now, nil); err != nil {
				return err
			}
			if err := s.emit(ctx, tx, row, first, EventPaymentSucceeded, now); err != nil {
				return err
			}
			deliveries := []string{first}
			if outcome == OutcomeSucceedDuplicateEvent {
				deliveries = append(deliveries, first)
			}
			err = enqueueDelivery(ctx, tx, deliveries...)

		case OutcomeFail:
			if err := set(sandboxFailed, now, nil); err != nil {
				return err
			}
			if err := s.emit(ctx, tx, row, first, EventPaymentFailed, now); err != nil {
				return err
			}
			err = enqueueDelivery(ctx, tx, first)

		case OutcomeDelay:
			settleAfter := now.Add(delay)
			if err := set(sandboxProcessing, now, &settleAfter); err != nil {
				return err
			}
			if err := s.emit(ctx, tx, row, first, EventPaymentPending, now); err != nil {
				return err
			}
			if err := enqueueDelivery(ctx, tx, first); err != nil {
				return err
			}
			_, err = jobs.Enqueue(ctx, tx, KindSandboxSettle, settlePayload{Ref: row.Ref},
				jobs.RunAt(settleAfter), jobs.DedupeKey(KindSandboxSettle+":"+row.Ref))

		case OutcomeSucceedEventsOutOfOrder:
			second, idErr := newEventID()
			if idErr != nil {
				return idErr
			}
			// While the payment is processing the sandbox writes the pending event;
			// a millisecond later it succeeds.
			if err := set(sandboxProcessing, now, nil); err != nil {
				return err
			}
			if err := s.emit(ctx, tx, row, first, EventPaymentPending, now); err != nil {
				return err
			}
			if err := set(sandboxSucceeded, later, nil); err != nil {
				return err
			}
			if err := s.emit(ctx, tx, row, second, EventPaymentSucceeded, later); err != nil {
				return err
			}
			// The newer event travels first.
			err = enqueueDelivery(ctx, tx, second, first)

		default:
			return fmt.Errorf("payments: unknown sandbox outcome %q", outcome)
		}
		if err != nil {
			return err
		}
		result, err = s.hosted(row)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrPaymentNotFound) || errors.Is(err, ErrAlreadyDecided) {
			return HostedPayment{}, err
		}
		return HostedPayment{}, fmt.Errorf("payments: sandbox outcome for %s: %w", ref, err)
	}
	return result, nil
}

// emit writes an event about the payment as it stands into the sandbox's ledger.
func (s *Sandbox) emit(ctx context.Context, tx pgx.Tx, row store.SandboxPspPayment, id string, eventType EventType, created time.Time) error {
	body, err := json.Marshal(wireBody{
		ID:      id,
		Type:    eventType,
		Created: created.UTC().Format(time.RFC3339Nano),
		Data: wireBodyData{
			PaymentRef:    row.Ref,
			MerchantOrder: row.MerchantOrder,
			Amount:        money.Format(row.AmountMinor, row.Currency),
			Currency:      row.Currency,
			Refunded:      money.Format(row.RefundedMinor, row.Currency),
		},
	})
	if err != nil {
		return err
	}
	_, err = store.New(tx).SandboxInsertEvent(ctx, store.SandboxInsertEventParams{
		ID: id, PaymentRef: row.Ref, Type: string(eventType), Payload: body, CreatedAt: created, DeliverAfter: created,
	})
	return err
}

type deliverPayload struct {
	// EventIDs are delivered one after another, in this order. An id may appear
	// twice: a provider that retries sends the same event again.
	EventIDs []string `json:"event_ids"`
}

type settlePayload struct {
	Ref string `json:"ref"`
}

func enqueueDelivery(ctx context.Context, tx pgx.Tx, eventIDs ...string) error {
	_, err := jobs.Enqueue(ctx, tx, KindSandboxDeliver, deliverPayload{EventIDs: eventIDs})
	return err
}

// RegisterJobs adds the sandbox's two jobs: delivering events and completing a
// delayed payment.
func (s *Sandbox) RegisterJobs(reg *jobs.Registry) {
	reg.Register(KindSandboxDeliver, s.deliverJob)
	reg.Register(KindSandboxSettle, s.settleJob)
}

// deliverJob posts each event to the merchant's webhook endpoint over HTTP, signed
// as the contract describes. A delivery the merchant does not acknowledge fails
// the job, which is retried later: the merchant then sees some events again, as
// it would from any provider, and must not mind.
func (s *Sandbox) deliverJob(ctx context.Context, job jobs.Job) error {
	var payload deliverPayload
	if err := job.Decode(&payload); err != nil {
		return err
	}
	q := store.New(s.pool)
	for _, id := range payload.EventIDs {
		body, err := q.SandboxGetEventBody(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return jobs.Permanent(fmt.Errorf("payments: sandbox event %s does not exist", id))
		}
		if err != nil {
			return err
		}
		if err := s.deliver(ctx, []byte(body)); err != nil {
			reason := err.Error()
			if markErr := q.SandboxMarkEventFailed(ctx, store.SandboxMarkEventFailedParams{ID: id, LastError: &reason}); markErr != nil {
				s.cfg.Logger.WarnContext(ctx, "the sandbox could not record a failed delivery", "event_id", id, "error", markErr.Error())
			}
			return fmt.Errorf("payments: delivering sandbox event %s: %w", id, err)
		}
		if err := q.SandboxMarkEventDelivered(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// deliver sends one signed request. The signing time is the database clock, the
// clock the receiver judges freshness by.
func (s *Sandbox) deliver(ctx context.Context, body []byte) error {
	signedAt, err := pg.ClockNow(ctx, s.pool)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header = signedHeader(s.cfg.WebhookSecret, signedAt, body)
	response, err := s.cfg.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("the webhook endpoint answered %d", response.StatusCode)
	}
	return nil
}

// settleJob completes a payment that the delay outcome left processing.
func (s *Sandbox) settleJob(ctx context.Context, job jobs.Job) error {
	var payload settlePayload
	if err := job.Decode(&payload); err != nil {
		return err
	}
	return pg.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.SandboxLockPayment(ctx, payload.Ref)
		if errors.Is(err, pgx.ErrNoRows) {
			return jobs.Permanent(fmt.Errorf("payments: sandbox payment %s does not exist", payload.Ref))
		}
		if err != nil {
			return err
		}
		if row.Status != sandboxProcessing {
			return nil // settled by an earlier run of this job
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if row.SettleAfter != nil && now.Before(*row.SettleAfter) {
			return fmt.Errorf("payments: sandbox payment %s is not due to settle until %s", row.Ref, row.SettleAfter.Format(time.RFC3339))
		}
		row, err = q.SandboxSetPaymentState(ctx, store.SandboxSetPaymentStateParams{
			Ref: row.Ref, Status: sandboxSucceeded, RefundedMinor: row.RefundedMinor, SettleAfter: row.SettleAfter, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		eventID := eventIDFor("settlement of " + row.Ref)
		if err := s.emit(ctx, tx, row, eventID, EventPaymentSucceeded, now); err != nil {
			return err
		}
		return enqueueDelivery(ctx, tx, eventID)
	})
}
