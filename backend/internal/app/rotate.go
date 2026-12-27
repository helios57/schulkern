package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// RotateKeysUsage is the usage of the rotation of the field keys.
const RotateKeysUsage = "usage: schulkern rotate-keys [--leave-damaged] [--lost v<number>]"

// SealedColumns are all columns of sealed values: core's and those of every feature of the catalog, enabled or not.
func SealedColumns() []sealed.Column {
	out := []sealed.Column{auth.Sealed, auth.SealedNext, people.Sealed, adapters.Sealed, push.Sealed, documents.Children.Sealed, documents.Team.Sealed, childlists.Sealed}
	out = append(out, familyform.Sealed...)
	out = append(out, papers.Sealed...)
	out = append(out, letters.Sealed...)
	for _, f := range Catalog() {
		out = append(out, f.Sealed...)
	}
	return out
}

// giveUp reads which values the operator gives up.
func giveUp(args []string) (sealed.GiveUp, error) {
	var give sealed.GiveUp
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--leave-damaged":
			give.Damaged = true
		case "--lost":
			i++
			if i == len(args) || !strings.HasPrefix(args[i], "v") {
				return give, errors.New(RotateKeysUsage)
			}
			v, err := strconv.ParseUint(args[i][1:], 10, 16)
			if err != nil || v == 0 {
				return give, errors.New(RotateKeysUsage)
			}
			give.Lost = append(give.Lost, uint16(v))
		default:
			return give, errors.New(RotateKeysUsage)
		}
	}
	return give, nil
}

// RotateKeysCommand is `schulkern rotate-keys` (UJ-12.S5, OPERATIONS-AND-DEPLOYMENT §5.5): after the new key stands first in SCHULKERN_FIELD_KEYS and
// the server started with it, it seals every value of an older key with the new one while people work. It can be stopped and run again. Its output counts values
// per column and names no person and no key. Nothing starts when the running server works with other keys, when the first key is not the newest one, or while a
// value does not open: each of these ends in values that nobody can read once the old key is gone.
func RotateKeysCommand(ctx context.Context, getenv func(string) string, c clock.Clock, args []string, out io.Writer) error {
	give, err := giveUp(args)
	if err != nil {
		return err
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
	ids := keys.IDs()
	for _, k := range ids[1:] {
		if k.Version > ids[0].Version {
			return fmt.Errorf("rotate-keys: SCHULKERN_FIELD_KEYS starts with v%d and holds v%d behind it: the newest key has the highest number and stands first; nothing was changed", ids[0].Version, k.Version)
		}
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("rotate-keys: the database cannot be reached with SCHULKERN_DB_URL")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	server, err := runningKeys(ctx, conn)
	if err != nil {
		return fmt.Errorf("rotate-keys: reading the keys of the running server: %w", err)
	}
	if why := sameKeys(ids, server); why != "" {
		return fmt.Errorf("rotate-keys: %s; start the server with exactly these keys first (OPERATIONS-AND-DEPLOYMENT §5.5); nothing was changed", why)
	}
	results, runErr := sealed.Rotate(ctx, conn, keys, c.Now(), SealedColumns(), give)
	lost := map[string]int{}
	var late []string
	for _, r := range results {
		if _, err := fmt.Fprintf(out, "schulkern rotate-keys: %s: %d re-encrypted with v%d, %d were already.\n", r.Name(), r.Rotated, keys.Version(), r.Current); err != nil {
			return err
		}
		maps.Copy(lost, r.GivenUp)
		if r.Late > 0 {
			late = append(late, fmt.Sprintf("%d of %s", r.Late, r.Name()))
		}
	}
	if runErr != nil && len(results) > 0 {
		return fmt.Errorf("rotate-keys: %w; what is done stays, run it again", runErr)
	}
	if runErr != nil {
		return fmt.Errorf("rotate-keys: %w", runErr)
	}
	if len(late) > 0 {
		return fmt.Errorf("rotate-keys: these values were saved with an older key meanwhile: %s; start every server with the new key first and run it again", strings.Join(late, ", "))
	}
	which := "every value"
	if len(lost) > 0 {
		which = "every other value"
		if _, err := fmt.Fprintf(out, "schulkern rotate-keys: given up, to be entered anew: %s (which ones: OPERATIONS-AND-DEPLOYMENT §5.5).\n", sealed.Counts(lost)); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "schulkern rotate-keys: "+which+" is sealed with v%d; the older keys can be removed from SCHULKERN_FIELD_KEYS; keep them offline as long as a backup from before is kept.\n", keys.Version())
	return err
}
