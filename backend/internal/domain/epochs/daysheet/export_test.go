package daysheet

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// SetMaxFile lets a test make the largest file small; it returns what restores it.
func SetMaxFile(n int) func() {
	old := maxFile
	maxFile = n
	return func() { maxFile = old }
}

// ErrInjected is what a failing database answers.
var ErrInjected = errors.New("injected")

// failing answers ErrInjected to the call that makes the count run out.
type failing struct {
	db    catalog.DB
	calls *int
}

func (f failing) hit() bool {
	*f.calls--
	return *f.calls == 0
}

func (f failing) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if f.hit() {
		return pgconn.CommandTag{}, ErrInjected
	}
	return f.db.Exec(ctx, sql, args...)
}

func (f failing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if f.hit() {
		return nil, ErrInjected
	}
	return f.db.Query(ctx, sql, args...)
}

type failedRow struct{}

func (failedRow) Scan(...any) error { return ErrInjected }

func (f failing) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if f.hit() {
		return failedRow{}
	}
	return f.db.QueryRow(ctx, sql, args...)
}

// FailAt makes the n-th call of the reads fail (n from 1) and returns what restores the pool; n is the number of calls left to
// pass, so a test counts upwards until a call passes.
func (s *Service) FailAt(n int) func() {
	calls := n
	s.db = failing{db: s.pool, calls: &calls}
	return func() { s.db = s.pool }
}
