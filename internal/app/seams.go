package app

import (
	"fmt"
	"maps"
	"slices"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
)

// seam names the domain that owns a seam and says whether the product is
// incomplete while it is not connected.
type seam struct {
	owner    string
	required bool
}

// Who carries out each two-person action and who resolves each type of case, as
// set out under "Seams between domains" in docs/ARCHITECTURE.md.
var (
	approvalSeams = map[dualcontrol.Action]seam{
		dualcontrol.ActionCancelLiveAuction:       {owner: "bidding", required: true},
		dualcontrol.ActionChangePayoutDestination: {owner: "vehicles", required: true},
	}
	caseSeams = map[casework.Type]seam{
		casework.TypeDispute:             {owner: "settlement", required: true},
		casework.TypeDefaultReview:       {owner: "settlement", required: true},
		casework.TypeSettlementException: {owner: "settlement", required: true},
		casework.TypeSuspiciousBidding:   {owner: "bidding", required: true},
		// Reports and support requests resolve without consequences in another
		// domain's tables, so their owners may never need a resolver.
		casework.TypeReport:         {owner: "auctions"},
		casework.TypeSupportRequest: {owner: "admin"},
	}
)

// connect joins the domains at their seams.
//
// WIRING POINTS. Each seam below is connected by its owner, inside the owner's
// package, without a change to this file:
//
//   - bidding.SettlementOpener: implemented by settlement.Module.OpenForSoldAuction.
//   - bidding.AccountSuspender: implemented by identity.Module.SuspendAccounts.
//   - vehicles.ListingMedia: implemented by media.Module (relisting.go).
//   - Two-person actions: the owner returns the executor from its Module's
//     ApprovalExecutors method (platform.ApprovalExecutors).
//   - Case types: the owner returns the resolver from its Module's CaseResolvers
//     method (platform.CaseResolvers).
//
// A domain that returns an executor or resolver for something it does not own
// stops the application from starting. A required seam whose owner returns nothing
// yet is logged at start-up, and the platform refuses what depends on it
// (dualcontrol.ErrNoExecutor, casework.ErrNoResolver) rather than pretend.
func (a *App) connect() error {
	// A lot that sells opens its settlement inside the closing transaction.
	a.domains.bidding.SetSettlementOpener(a.domains.settlement)
	// A case that ends in suspensions has the identity domain carry them out.
	a.domains.bidding.SetAccountSuspender(a.domains.identity)
	// A deleted draft releases its uploads, and a relisting starts from copies.
	a.domains.vehicles.SetListingMedia(a.domains.media)

	connected := make(map[string]bool)
	for _, d := range a.domains.all() {
		if err := a.connectApprovals(d, connected); err != nil {
			return err
		}
		if err := a.connectCases(d, connected); err != nil {
			return err
		}
	}
	a.logOpenSeams(connected)
	return nil
}

func (a *App) connectApprovals(d domain, connected map[string]bool) error {
	provider, ok := d.module.(platform.ApprovalExecutors)
	if !ok {
		return nil
	}
	executors := provider.ApprovalExecutors()
	for _, action := range slices.Sorted(maps.Keys(executors)) {
		switch owner := approvalSeams[action].owner; {
		case owner != d.name:
			return fmt.Errorf("app: the %s domain returns an executor for %q, which belongs to %s",
				d.name, action, ownerOrNobody(owner))
		case executors[action] == nil:
			return fmt.Errorf("app: the %s domain returns a nil executor for %q", d.name, action)
		}
		a.deps.Approvals.Register(action, executors[action])
		connected[string(action)] = true
	}
	return nil
}

func (a *App) connectCases(d domain, connected map[string]bool) error {
	provider, ok := d.module.(platform.CaseResolvers)
	if !ok {
		return nil
	}
	resolvers := provider.CaseResolvers()
	for _, caseType := range slices.Sorted(maps.Keys(resolvers)) {
		switch owner := caseSeams[caseType].owner; {
		case owner != d.name:
			return fmt.Errorf("app: the %s domain returns a resolver for %q cases, which belong to %s",
				d.name, caseType, ownerOrNobody(owner))
		case resolvers[caseType] == nil:
			return fmt.Errorf("app: the %s domain returns a nil resolver for %q cases", d.name, caseType)
		}
		a.deps.Cases.RegisterResolver(caseType, resolvers[caseType])
		connected[string(caseType)] = true
	}
	return nil
}

// logOpenSeams says at start-up which required seams nothing is connected to, so
// that a refusal later on is no surprise.
func (a *App) logOpenSeams(connected map[string]bool) {
	for _, action := range slices.Sorted(maps.Keys(approvalSeams)) {
		if s := approvalSeams[action]; s.required && !connected[string(action)] {
			a.deps.Logger.Warn("two-person action is unavailable: its owner provides no executor yet",
				"action", string(action), "owner", s.owner)
		}
	}
	for _, caseType := range slices.Sorted(maps.Keys(caseSeams)) {
		if s := caseSeams[caseType]; s.required && !connected[string(caseType)] {
			a.deps.Logger.Warn("cases of this type cannot be resolved: their owner provides no resolver yet",
				"case_type", string(caseType), "owner", s.owner)
		}
	}
}

func ownerOrNobody(owner string) string {
	if owner == "" {
		return "no domain"
	}
	return "the " + owner + " domain"
}
