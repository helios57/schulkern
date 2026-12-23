package people

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// KeepAnAdmin is keepAnAdmin for the tests: a refusal no command of one active admin can reach
// (she never changes or locks herself), kept as a guard of the invariant.
var KeepAnAdmin = keepAnAdmin

// ListStudents and ClassList are the reads of the class list for the fault test (faults_test.go).
var (
	ListStudents   = listStudents
	ClassList      = classList
	ClassListLimit = classListLimit
)

// LockActorAnd is lockActorAnd for the test of its lock mode (roles_test.go).
func LockActorAnd(ctx context.Context, db TxDB, now time.Time, actorID, targetID string) error {
	_, err := lockActorAnd(ctx, db, now, actorID, targetID, authz.RoleSchoolAdmin)
	return err
}

// ApplyTerms is applyTerms for the fault test (roleterms_test.go).
func (s *Service) ApplyTerms(ctx context.Context, tx pgx.Tx, now time.Time, userID string) error {
	_, err := s.applyTerms(ctx, tx, now, userID)
	return err
}
