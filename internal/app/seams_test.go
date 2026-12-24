package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// seamModule is a domain that offers executors and resolvers.
type seamModule struct {
	executors map[dualcontrol.Action]dualcontrol.Executor
	resolvers map[casework.Type]casework.Resolver
}

func (seamModule) Register(*httpx.Router)                               {}
func (seamModule) RegisterJobs(*jobs.Registry)                          {}
func (seamModule) Background() []func(context.Context) error            { return nil }
func (m seamModule) CaseResolvers() map[casework.Type]casework.Resolver { return m.resolvers }
func (m seamModule) ApprovalExecutors() map[dualcontrol.Action]dualcontrol.Executor {
	return m.executors
}

func noExecutor(context.Context, pgx.Tx, dualcontrol.Approval) error { return nil }

func noResolver(context.Context, pgx.Tx, casework.Case, casework.ResolveInput) error { return nil }

// seamApp is an application with nothing but the services seams connect to.
func seamApp(log *bytes.Buffer) *App {
	return &App{deps: platform.Deps{
		Logger:    slog.New(slog.NewTextHandler(log, nil)),
		Approvals: dualcontrol.New(),
		Cases:     casework.New(),
	}}
}

func TestSeamsAreConnectedForTheirOwners(t *testing.T) {
	var log bytes.Buffer
	a := seamApp(&log)
	connected := make(map[string]bool)

	bidding := domain{"bidding", seamModule{
		executors: map[dualcontrol.Action]dualcontrol.Executor{dualcontrol.ActionCancelLiveAuction: noExecutor},
		resolvers: map[casework.Type]casework.Resolver{casework.TypeSuspiciousBidding: noResolver},
	}}
	if err := a.connectApprovals(bidding, connected); err != nil {
		t.Fatalf("connectApprovals: %v", err)
	}
	if err := a.connectCases(bidding, connected); err != nil {
		t.Fatalf("connectCases: %v", err)
	}
	// Both services refuse a second registration, which shows the first happened.
	mustPanic(t, "an executor for", func() { a.deps.Approvals.Register(dualcontrol.ActionCancelLiveAuction, noExecutor) })
	mustPanic(t, "a resolver for", func() { a.deps.Cases.RegisterResolver(casework.TypeSuspiciousBidding, noResolver) })

	// What is still open is said at start-up; what is connected is not, and the
	// optional seams are not nagged about.
	a.logOpenSeams(connected)
	logged := log.String()
	for _, open := range []string{"change_payout_destination", "owner=vehicles", "dispute", "default_review", "settlement_exception", "owner=settlement"} {
		if !strings.Contains(logged, open) {
			t.Errorf("the start-up log does not mention the open seam %q:\n%s", open, logged)
		}
	}
	for _, quiet := range []string{"cancel_live_auction", "suspicious_bidding", "support_request", "case_type=report"} {
		if strings.Contains(logged, quiet) {
			t.Errorf("the start-up log mentions %q, which is connected or optional:\n%s", quiet, logged)
		}
	}
}

func TestSeamsRefuseTheWrongOwner(t *testing.T) {
	tests := []struct {
		name   string
		domain domain
		want   string
	}{
		{
			"an executor for another domain's action",
			domain{"media", seamModule{executors: map[dualcontrol.Action]dualcontrol.Executor{dualcontrol.ActionCancelLiveAuction: noExecutor}}},
			`the media domain returns an executor for "cancel_live_auction", which belongs to the bidding domain`,
		},
		{
			"an executor for an action nobody owns",
			domain{"vehicles", seamModule{executors: map[dualcontrol.Action]dualcontrol.Executor{"delete_everything": noExecutor}}},
			`"delete_everything", which belongs to no domain`,
		},
		{
			"a nil executor",
			domain{"vehicles", seamModule{executors: map[dualcontrol.Action]dualcontrol.Executor{dualcontrol.ActionChangePayoutDestination: nil}}},
			`a nil executor for "change_payout_destination"`,
		},
		{
			"a resolver for another domain's cases",
			domain{"bidding", seamModule{resolvers: map[casework.Type]casework.Resolver{casework.TypeDispute: noResolver}}},
			`the bidding domain returns a resolver for "dispute" cases, which belong to the settlement domain`,
		},
		{
			"a nil resolver",
			domain{"settlement", seamModule{resolvers: map[casework.Type]casework.Resolver{casework.TypeDispute: nil}}},
			`a nil resolver for "dispute" cases`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := seamApp(&bytes.Buffer{})
			connected := make(map[string]bool)
			err := a.connectApprovals(tc.domain, connected)
			if err == nil {
				err = a.connectCases(tc.domain, connected)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want one containing %q", err, tc.want)
			}
			if len(connected) != 0 {
				t.Errorf("a refused seam was connected: %v", connected)
			}
		})
	}
}

// Every seam of the architecture document has an owner that is a real domain.
func TestSeamOwnersAreDomains(t *testing.T) {
	names := make(map[string]bool)
	for _, d := range (domains{}).all() {
		names[d.name] = true
	}
	if len(names) != 8 {
		t.Fatalf("domains = %v, want the eight of the architecture document", names)
	}
	for action, s := range approvalSeams {
		if !names[s.owner] {
			t.Errorf("%s is owned by %q, which is not a domain", action, s.owner)
		}
	}
	for _, caseType := range casework.Types() {
		s, ok := caseSeams[caseType]
		if !ok || !names[s.owner] {
			t.Errorf("case type %s has no owning domain (%+v)", caseType, s)
		}
	}
}

func mustPanic(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		if message, _ := recover().(string); !strings.Contains(message, want) {
			t.Errorf("panic = %q, want one containing %q", message, want)
		}
	}()
	fn()
}
