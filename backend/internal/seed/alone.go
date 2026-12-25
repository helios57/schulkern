package seed

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// alone is the transaction of the reset for the services that write the results of its offerings. They take one lock per offering, so that two teachers of it
// write one after the other. The offerings of the reset are new in its own transaction, so nobody can wait for such a lock, and each would only fill the lock
// table of the server until the end (maxResetLocks). The locks of rows stay.
type alone struct{ pgx.Tx }

func (a alone) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := a.Tx.Begin(ctx)
	return alone{tx}, err
}

func (a alone) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "SELECT pg_advisory_xact_lock(") {
		return pgconn.CommandTag{}, nil
	}
	return a.Tx.Exec(ctx, sql, args...)
}
