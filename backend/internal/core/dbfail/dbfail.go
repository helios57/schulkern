// Package dbfail answers a call whose query failed: INTERNAL for the caller, one line without any detail for the log. A call the person has
// left (she closed the page, or went on before the answer) ends its query as well; nothing failed then, so it is no error in the log.
package dbfail

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// queryCanceled is the SQLSTATE of a statement that was stopped on request. The server has no time limit for statements, so the request is
// always the end of the call.
const queryCanceled = "57014"

// Left reports whether err only says that the call was over before its query.
func Left(err error) bool {
	var pg *pgconn.PgError
	return errors.Is(err, context.Canceled) || errors.As(err, &pg) && pg.Code == queryCanceled
}

// Log writes that what failed in an area, unless the person has left.
func Log(log *slog.Logger, area, what string, err error) {
	if !Left(err) {
		log.Error(area+": "+what+" failed", "class", "database")
	}
}

// Internal logs that what failed in an area and returns the answer, which nobody reads when the person has left.
func Internal(log *slog.Logger, area, what string, err error) error {
	Log(log, area, what, err)
	return status.Error(codes.Internal, "internal")
}
