package admin

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

// freshVerification is how recently the person approving a two-person request must
// have proved who they are. It matches the lifetime the identity domain gives a
// fresh verification (FreshAuth.fresh_until in the contract).
const freshVerification = 10 * time.Minute

// Reason limits, from the contract's AdminReason. Surrounding space is ignored.
const (
	minReasonLength = 10
	maxReasonLength = 1000
)

// The refusals of a staff route. The wording follows package authn, so that a
// route guarded here answers exactly like one guarded by authn.RequireStaff.
var (
	errForbidden   = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")
	errMFARequired = apperr.Forbidden("mfa_required", "Verify your second factor to use the staff console.")
)

// casePermissions says which permission works each type of case, as the contract's
// listAdminCases sets out. A type that is missing here can be worked by nobody.
var casePermissions = map[casework.Type]authz.Permission{
	casework.TypeReport:              authz.HandleReports,
	casework.TypeSupportRequest:      authz.HandleSupport,
	casework.TypeSuspiciousBidding:   authz.ReviewSuspiciousBidding,
	casework.TypeDispute:             authz.HandleDisputes,
	casework.TypeSettlementException: authz.ManageSettlements,
	casework.TypeDefaultReview:       authz.ManageSettlements,
}

// caseTypeOrder is the order case types are tried and listed in.
var caseTypeOrder = []casework.Type{
	casework.TypeReport, casework.TypeSuspiciousBidding, casework.TypeDispute,
	casework.TypeSettlementException, casework.TypeDefaultReview, casework.TypeSupportRequest,
}

// approvalSeats names the two permissions of a two-person action: the one that asks
// (and may take the request back) and the one that decides.
type approvalSeats struct {
	request authz.Permission
	approve authz.Permission
}

var approvalPermissions = map[dualcontrol.Action]approvalSeats{
	dualcontrol.ActionCancelLiveAuction: {
		request: authz.RequestLiveCancellation, approve: authz.ApproveLiveCancellation,
	},
	dualcontrol.ActionChangePayoutDestination: {
		request: authz.RequestPayoutDestinationChange, approve: authz.ApprovePayoutDestinationChange,
	},
}

var approvalActionOrder = []dualcontrol.Action{
	dualcontrol.ActionCancelLiveAuction, dualcontrol.ActionChangePayoutDestination,
}

// anyCasePermission, anyApprovalPermission and the two narrower lists are what the
// routes require before a handler looks at a particular record.
var (
	anyCasePermission = []authz.Permission{
		authz.HandleReports, authz.HandleSupport, authz.ReviewSuspiciousBidding,
		authz.HandleDisputes, authz.ManageSettlements,
	}
	anyApprovalPermission = []authz.Permission{
		authz.RequestLiveCancellation, authz.ApproveLiveCancellation,
		authz.RequestPayoutDestinationChange, authz.ApprovePayoutDestinationChange,
	}
	anyApprovePermission = []authz.Permission{
		authz.ApproveLiveCancellation, authz.ApprovePayoutDestinationChange,
	}
	anyRequestPermission = []authz.Permission{
		authz.RequestLiveCancellation, authz.RequestPayoutDestinationChange,
	}
)

// requireAny admits staff whose roles grant at least one of the permissions and
// whose session has passed a second factor. It is authn.RequireStaff for the
// operations that several permissions open; the handler then checks the permission
// of the record it was asked for.
func requireAny(permissions ...authz.Permission) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			p, ok := authn.PrincipalFrom(r.Context())
			switch {
			case !ok:
				return apperr.Unauthenticated()
			case !canAny(p, permissions):
				return errForbidden
			case !p.MFAVerified():
				return errMFARequired
			}
			return next(w, r)
		}
	}
}

// requireStaffRole admits any member of staff whose session has passed a second
// factor, whatever their roles grant.
func requireStaffRole(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		p, ok := authn.PrincipalFrom(r.Context())
		switch {
		case !ok:
			return apperr.Unauthenticated()
		case !p.IsStaff || len(p.Roles) == 0:
			return errForbidden
		case !p.MFAVerified():
			return errMFARequired
		}
		return next(w, r)
	}
}

func canAny(p authn.Principal, permissions []authz.Permission) bool {
	for _, permission := range permissions {
		if p.Can(permission) {
			return true
		}
	}
	return false
}

// workableCaseTypes lists the case types the session's roles allow it to work.
func workableCaseTypes(p authn.Principal) []string {
	var types []string
	for _, caseType := range caseTypeOrder {
		if p.Can(casePermissions[caseType]) {
			types = append(types, string(caseType))
		}
	}
	return types
}

// canWorkCase reports whether the session may work cases of the type. An unknown
// type is refused.
func canWorkCase(p authn.Principal, caseType casework.Type) bool {
	permission, known := casePermissions[caseType]
	return known && p.Can(permission)
}

// visibleApprovalActions lists the actions whose requests the session may see: it
// holds either seat's permission.
func visibleApprovalActions(p authn.Principal) []string {
	var actions []string
	for _, action := range approvalActionOrder {
		seats := approvalPermissions[action]
		if p.Can(seats.request) || p.Can(seats.approve) {
			actions = append(actions, string(action))
		}
	}
	return actions
}

// staff returns the member of staff behind a request. The routes that call it are
// all guarded, so a missing principal is a wiring mistake and is refused rather
// than trusted.
func staff(r *http.Request) (authn.Principal, error) {
	p, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return authn.Principal{}, apperr.Unauthenticated()
	}
	return p, nil
}

// staffEntry starts the audit entry of something a member of staff did in this
// request.
func staffEntry(ctx context.Context, p authn.Principal, action, targetType, targetID string) audit.Entry {
	return audit.Entry{
		ActorUserID: &p.UserID,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  p.Roles,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		RequestID:   httpx.RequestIDFrom(ctx),
		IP:          httpx.ClientIPFrom(ctx),
	}
}

// checkReason trims a reason and reports what is wrong with it, if anything.
func checkReason(reason *string) (string, []apperr.FieldError) {
	if reason == nil {
		return "", []apperr.FieldError{apperr.Field("reason", "required", "Give a reason.")}
	}
	// Padding does not make a reason: the lower bound counts what is left of it.
	trimmed := strings.TrimSpace(*reason)
	switch {
	case utf8.RuneCountInString(trimmed) < minReasonLength:
		return "", []apperr.FieldError{apperr.Field("reason", "too_short", "Give a reason of at least 10 characters.")}
	case utf8.RuneCountInString(*reason) > maxReasonLength:
		return "", []apperr.FieldError{apperr.Field("reason", "too_long", "Keep the reason to 1000 characters.")}
	case !storable(trimmed):
		return "", []apperr.FieldError{apperr.Field("reason", "invalid_value", "The reason contains a character that cannot be stored.")}
	}
	return trimmed, nil
}

// storable reports whether text can be kept in the database as it is: valid UTF-8
// without a NUL character. Anything else is refused as invalid input, so that it
// neither fails a statement half way nor comes back in the text of a database
// error.
func storable(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

// validation turns collected field errors into the 400 the contract documents, or
// nil when there are none.
func validation(problems []apperr.FieldError) error {
	if len(problems) == 0 {
		return nil
	}
	return apperr.Validation(problems...)
}
