package pg

import (
	"errors"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
)

// SQLSTATE codes the application reacts to.
const (
	codeRestrictViolation   = "23001"
	codeForeignKeyViolation = "23503"
	codeUniqueViolation     = "23505"
	codeCheckViolation      = "23514"
	codeSerializationFailed = "40001"
	codeDeadlockDetected    = "40P01"
)

// IsUniqueViolation reports whether err is a unique constraint failure. With
// constraint names it reports true only for one of those constraints, which is how a
// caller tells "this email is taken" from an unrelated duplicate.
func IsUniqueViolation(err error, constraints ...string) bool {
	return violates(err, codeUniqueViolation, constraints)
}

// IsCheckViolation reports whether err is a check constraint failure, optionally
// for one of the named constraints. The schema's guard triggers raise this code,
// without a constraint name, when a business invariant would be broken.
func IsCheckViolation(err error, constraints ...string) bool {
	return violates(err, codeCheckViolation, constraints)
}

// IsForeignKeyViolation reports whether err is a foreign key failure, optionally
// for one of the named constraints.
func IsForeignKeyViolation(err error, constraints ...string) bool {
	return violates(err, codeForeignKeyViolation, constraints)
}

// IsRestrictViolation reports whether err came from an attempt to change something
// the schema keeps immutable: an append-only record, a published fee schedule, a
// frozen listing. The guard triggers raise it.
func IsRestrictViolation(err error) bool {
	return violates(err, codeRestrictViolation, nil)
}

// IsSerializationOrDeadlock reports whether the transaction failed only because of
// concurrent activity and can be retried from the start.
func IsSerializationOrDeadlock(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (pgErr.Code == codeSerializationFailed || pgErr.Code == codeDeadlockDetected)
}

// ConstraintName returns the constraint named by a database error, or "" when err is
// not a constraint failure or was raised by a trigger.
func ConstraintName(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.ConstraintName
	}
	return ""
}

func violates(err error, code string, constraints []string) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok || pgErr.Code != code {
		return false
	}
	return len(constraints) == 0 || slices.Contains(constraints, pgErr.ConstraintName)
}
