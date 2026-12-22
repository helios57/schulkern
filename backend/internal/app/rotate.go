package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// RotateKeysUsage is the usage of the rotation of the field keys.
const RotateKeysUsage = "usage: schulkern rotate-keys"

// SealedColumns are all columns of sealed values: core's and those of every feature of the catalog, enabled or not.
func SealedColumns() []sealed.Column {
	out := []sealed.Column{auth.Sealed, people.Sealed, adapters.Sealed}
	for _, f := range Catalog() {
		out = append(out, f.Sealed...)
	}
	return out
}

// RotateKeysCommand is `schulkern rotate-keys` (UJ-12.S5, OPERATIONS-AND-DEPLOYMENT §5.5): after the new key stands first in SCHULKERN_FIELD_KEYS and
// the installation was restarted, it seals every value of an older key with the new one while people work. It can be stopped and run again. Its
// output counts values per column and names no person and no key; it fails while a value does not open, because the old keys must stay then.
func RotateKeysCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	if len(args) > 0 {
		return errors.New(RotateKeysUsage)
	}
	cfg, err := pgx.ParseConfig(getenv("SCHULKERN_DB_URL"))
	if getenv("SCHULKERN_DB_URL") == "" || err != nil {
		return errors.New("rotate-keys: SCHULKERN_DB_URL is required")
	}
	if getenv("SCHULKERN_FIELD_KEYS") == "" {
		return errors.New("rotate-keys: SCHULKERN_FIELD_KEYS is required, the new key first and the old ones behind it")
	}
	keys, err := crypto.ParseKeys(getenv("SCHULKERN_FIELD_KEYS"))
	if err != nil {
		return fmt.Errorf("rotate-keys: SCHULKERN_FIELD_KEYS: %w", err)
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("rotate-keys: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	results, runErr := sealed.Rotate(ctx, conn, keys, c.Now(), SealedColumns())
	var closed, late []string
	for _, r := range results {
		if _, err := fmt.Fprintf(out, "schulkern rotate-keys: %s: %d re-encrypted with v%d, %d were already.\n", r.Name(), r.Rotated, keys.Version(), r.Current); err != nil {
			return err
		}
		if r.Unreadable > 0 {
			closed = append(closed, fmt.Sprintf("%d of %s", r.Unreadable, r.Name()))
		}
		if r.Late > 0 {
			late = append(late, fmt.Sprintf("%d of %s", r.Late, r.Name()))
		}
	}
	if runErr != nil {
		return fmt.Errorf("rotate-keys: %w; what is done stays, run it again", runErr)
	}
	if len(closed) > 0 {
		return fmt.Errorf("rotate-keys: these values do not open with the configured keys and were left as they are: %s; keep every old key, put a missing one back and run it again",
			strings.Join(closed, ", "))
	}
	if len(late) > 0 {
		return fmt.Errorf("rotate-keys: these values were saved with an older key meanwhile: %s; restart every instance with the new key first and run it again", strings.Join(late, ", "))
	}
	_, err = fmt.Fprintf(out, "schulkern rotate-keys: every value is sealed with v%d; the older keys can be removed from SCHULKERN_FIELD_KEYS; keep them offline as long as a backup from before is kept.\n", keys.Version())
	return err
}
