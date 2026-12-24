package settlement

import (
	"context"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// What the tests of package settlement_test need from inside the package: the
// periodic tasks, so that a test can run one exactly once, and a module whose
// provider is wrapped, so that a test can make something happen between the moment
// the provider answers and the moment its answer is applied.

// NewWithProvider builds the module as New does and wraps its payment provider.
func NewWithProvider(deps platform.Deps, wrap func(payments.Provider) payments.Provider) *Module {
	m := New(deps)
	m.provider = wrap(m.provider)
	return m
}

// ReviewOverduePayments runs the periodic default review once.
func (m *Module) ReviewOverduePayments(ctx context.Context) error {
	return m.reviewOverduePayments(ctx)
}

// SendPaymentReminders runs the periodic reminders once.
func (m *Module) SendPaymentReminders(ctx context.Context) error { return m.sendPaymentReminders(ctx) }

// ReconcileDueOrders runs the scheduled reconciliation once.
func (m *Module) ReconcileDueOrders(ctx context.Context) error { return m.reconcileDueOrders(ctx) }

// ReconcileOrder reconciles one order as the schedule does and returns the outcome.
func (m *Module) ReconcileOrder(ctx context.Context, orderID uuid.UUID) (string, error) {
	result, err := m.reconcileOrder(ctx, orderID, origin{actorKind: audit.ActorSystem})
	return result.Outcome, err
}
