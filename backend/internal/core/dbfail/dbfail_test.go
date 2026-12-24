package dbfail_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A person who leaves a page while it loads is no error in the log (#105); a query that fails is one, without its text.
func TestInternal(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	ctx, leave := context.WithCancel(context.Background())
	leave()
	_, left := pool.Exec(ctx, `SELECT 1`)
	// What PostgreSQL itself says about a statement that somebody stops.
	_, stopped := pool.Exec(context.Background(), `DO $$ BEGIN RAISE EXCEPTION 'stopped' USING ERRCODE = '57014'; END $$`)
	_, broken := pool.Exec(context.Background(), `SELECT 'geheim'::integer`)
	for name, tc := range map[string]struct {
		err error
		log string
	}{
		"she left before the query": {left, ""},
		"she left during the query": {fmt.Errorf("listing: %w", stopped), ""},
		"the query is wrong":        {broken, `level=ERROR msg="lists: listing the children failed" class=database`},
		"something else":            {errors.New("geheim"), `level=ERROR msg="lists: listing the children failed" class=database`},
	} {
		var log bytes.Buffer
		err := dbfail.Internal(slog.New(slog.NewTextHandler(&log, nil)), "lists", "listing the children", tc.err)
		if tc.err == nil || status.Code(err) != codes.Internal || !strings.Contains(log.String(), tc.log) || tc.log == "" && log.Len() > 0 || strings.Contains(log.String(), "geheim") {
			t.Errorf("%s (%v): %v, log %q", name, tc.err, err, log.String())
		}
	}
}
