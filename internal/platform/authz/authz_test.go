package authz

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/db"
)

// wantGrants restates the role table from the architecture document. It is written
// out in full so that any change to the table has to be made twice, on purpose.
var wantGrants = map[string][]Permission{
	RoleSupport:        {ViewRecords, ViewUsers, ModerateQuestions, HandleReports, HandleSupport},
	RoleReviewer:       {ReviewSellers, ReviewBidders, ReviewListings, ReviewMedia, ViewPrivateDocuments},
	RoleAuctionManager: {ManageAuctions, RequestLiveCancellation},
	RoleFinance:        {ManageSettlements, IssueRefunds, ReleasePayouts, RequestPayoutDestinationChange},
	RoleCompliance: {
		ReviewSuspiciousBidding, HandleDisputes, ViewUsers, SuspendUsers, ViewRecords,
		ApproveLiveCancellation, ApprovePayoutDestinationChange,
	},
}

func TestRoleTable(t *testing.T) {
	for role, want := range wantGrants {
		for _, permission := range allPermissions {
			allowed := slices.Contains(want, permission)
			if got := Can([]string{role}, permission); got != allowed {
				t.Errorf("Can(%s, %s) = %v, want %v", role, permission, got, allowed)
			}
		}
	}
}

func TestAdminHoldsEveryPermission(t *testing.T) {
	for _, permission := range declaredPermissions(t) {
		if !Can([]string{RoleAdmin}, permission) {
			t.Errorf("admin lacks %s", permission)
		}
	}
}

func TestSpecificDenials(t *testing.T) {
	tests := []struct {
		role       string
		permission Permission
	}{
		{RoleReviewer, ReleasePayouts},
		{RoleReviewer, ManageSettlements},
		{RoleReviewer, ManageAuctions},
		{RoleSupport, ViewPrivateDocuments},
		{RoleSupport, SuspendUsers},
		{RoleSupport, ReleasePayouts},
		{RoleSupport, ViewAuditLog},
		{RoleAuctionManager, ApproveLiveCancellation},
		{RoleAuctionManager, ReviewListings},
		{RoleAuctionManager, ViewPrivateDocuments},
		{RoleFinance, ApprovePayoutDestinationChange},
		{RoleFinance, ViewPrivateDocuments},
		{RoleFinance, ManageAuctions},
		{RoleCompliance, ReleasePayouts},
		{RoleCompliance, RequestLiveCancellation},
		{RoleCompliance, ViewPrivateDocuments},
		{RoleCompliance, ManageStaff},
		{RoleCompliance, ViewAuditLog},
	}
	for _, tt := range tests {
		if Can([]string{tt.role}, tt.permission) {
			t.Errorf("%s must not be granted %s", tt.role, tt.permission)
		}
	}
}

func TestOnlyAdminManagesStaffAndReadsTheAuditLog(t *testing.T) {
	for _, role := range Roles() {
		for _, permission := range []Permission{ManageStaff, ViewAuditLog} {
			if got, want := Can([]string{role}, permission), role == RoleAdmin; got != want {
				t.Errorf("Can(%s, %s) = %v, want %v", role, permission, got, want)
			}
		}
	}
}

func TestTwoPersonActionsAreSplitAcrossRoles(t *testing.T) {
	pairs := [][2]Permission{
		{RequestLiveCancellation, ApproveLiveCancellation},
		{RequestPayoutDestinationChange, ApprovePayoutDestinationChange},
	}
	for _, role := range Roles() {
		if role == RoleAdmin {
			continue // holds everything; the approval record refuses the same person twice
		}
		for _, pair := range pairs {
			if Can([]string{role}, pair[0]) && Can([]string{role}, pair[1]) {
				t.Errorf("%s can both request and approve (%s, %s)", role, pair[0], pair[1])
			}
		}
	}
	for _, pair := range pairs {
		for _, permission := range pair {
			holders := 0
			for _, role := range Roles() {
				if role != RoleAdmin && Can([]string{role}, permission) {
					holders++
				}
			}
			if holders == 0 {
				t.Errorf("no role besides admin holds %s, so the approval could never get two people", permission)
			}
		}
	}
}

func TestCanWithSeveralOrNoRoles(t *testing.T) {
	tests := []struct {
		name       string
		roles      []string
		permission Permission
		want       bool
	}{
		{"member of the public", nil, ViewRecords, false},
		{"empty role list", []string{}, HandleSupport, false},
		{"unknown role", []string{"superuser"}, ViewRecords, false},
		{"empty role name", []string{""}, ViewRecords, false},
		{"role names are exact", []string{"Admin"}, ManageStaff, false},
		{"second role grants it", []string{RoleSupport, RoleFinance}, ReleasePayouts, true},
		{"first role grants it", []string{RoleFinance, RoleSupport}, ReleasePayouts, true},
		{"neither role grants it", []string{RoleSupport, RoleReviewer}, ReleasePayouts, false},
		{"unknown permission", []string{RoleAdmin}, Permission("database.drop"), false},
		{"empty permission", []string{RoleAdmin}, Permission(""), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Can(tt.roles, tt.permission); got != tt.want {
				t.Errorf("Can(%v, %q) = %v, want %v", tt.roles, tt.permission, got, tt.want)
			}
		})
	}
}

func TestPermissions(t *testing.T) {
	if got := Permissions(nil); len(got) != 0 {
		t.Errorf("no roles should grant nothing, got %v", got)
	}
	got := Permissions([]string{RoleSupport, RoleCompliance})
	want := []Permission{
		ApproveLiveCancellation, ModerateQuestions, HandleReports, HandleSupport,
		ReviewSuspiciousBidding, HandleDisputes, ApprovePayoutDestinationChange,
		ViewUsers, SuspendUsers, ViewRecords,
	}
	if !slices.Equal(got, want) {
		t.Errorf("Permissions(support, compliance) = %v, want %v (declaration order, no duplicates)", got, want)
	}
	if got := Permissions([]string{RoleAdmin}); !slices.Equal(got, allPermissions) {
		t.Errorf("Permissions(admin) = %v, want every permission", got)
	}
}

func TestPermissionNamesAreUniqueAndWellFormed(t *testing.T) {
	name := regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)
	seen := make(map[Permission]bool)
	for _, permission := range allPermissions {
		if seen[permission] {
			t.Errorf("%s is listed twice", permission)
		}
		seen[permission] = true
		if !name.MatchString(string(permission)) {
			t.Errorf("%q is not of the form resource.action", permission)
		}
	}
}

// TestEveryDeclaredPermissionIsListed guards the admin grant: a new constant that
// is not added to allPermissions would silently be denied to everyone.
func TestEveryDeclaredPermissionIsListed(t *testing.T) {
	declared := declaredPermissions(t)
	if len(declared) < 20 {
		t.Fatalf("found only %d Permission constants; the source scan is broken", len(declared))
	}
	for _, permission := range declared {
		if !slices.Contains(allPermissions, permission) {
			t.Errorf("%s is declared but missing from allPermissions", permission)
		}
	}
	if len(declared) != len(allPermissions) {
		t.Errorf("%d permissions declared, %d listed", len(declared), len(allPermissions))
	}
}

// TestRolesMatchTheSchema keeps the role names in step with the CHECK constraint on
// staff_roles.role.
func TestRolesMatchTheSchema(t *testing.T) {
	sql, err := fs.ReadFile(db.Migrations, "migrations/00002_identity.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`role\s+text NOT NULL CHECK \(role IN \(([^)]*)\)\)`).FindSubmatch(sql)
	if m == nil {
		t.Fatal("could not find the staff_roles.role CHECK constraint in the identity migration")
	}
	var inSchema []string
	for name := range strings.SplitSeq(string(m[1]), ",") {
		inSchema = append(inSchema, strings.Trim(strings.TrimSpace(name), "'"))
	}
	if !slices.Equal(inSchema, Roles()) {
		t.Errorf("schema roles = %v, Roles() = %v", inSchema, Roles())
	}
	for _, role := range Roles() {
		if !IsRole(role) {
			t.Errorf("IsRole(%q) = false", role)
		}
	}
	if IsRole("member") || IsRole("") {
		t.Error("IsRole accepted a name that is not a staff role")
	}
}

// declaredPermissions reads every constant of type Permission from authz.go.
func declaredPermissions(t *testing.T) []Permission {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "authz.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found []Permission
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if ident, ok := spec.Type.(*ast.Ident); !ok || ident.Name != "Permission" {
			return true
		}
		for _, value := range spec.Values {
			if lit, ok := value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				found = append(found, Permission(strings.Trim(lit.Value, `"`)))
			}
		}
		return true
	})
	return found
}
