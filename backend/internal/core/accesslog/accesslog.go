// Package accesslog is the access log of the health data (ADR-08, REQ-CUST-GOV-005, REQ-TECH-SEC-006; AUTH-AND-SECURITY §5): every
// read, write, deletion and refusal of a health-tier field is an entry of the schema `audit`, written in the transaction of the access.
// The schema belongs to a database role of its own; the app may only execute five functions, which this package wraps: it can add an
// entry, read the log for the DPO (itself an entry), check the hash chain, export it and prune what is older than its retention.
//
// The schema comes from `schulkern bootstrap` (Install), never from a migration.
package accesslog

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/alerts"
)

// DDL is the schema `audit`, version 1. A later version is a new file and a new step of the bootstrap.
//
//go:embed audit.sql
var DDL string

// Retention is how long an entry is kept (AUDIT_HEALTH, DATA-MODEL §5); the database keeps at least one year whatever is asked.
const RetentionYears = 2

// Action is what happened.
type Action string

// The actions. Denied is a refused access, Failed one whose data could not be opened.
const (
	Create Action = "CREATE"
	Update Action = "UPDATE"
	Read   Action = "READ"
	Delete Action = "DELETE"
	Denied Action = "DENIED"
	Failed Action = "FAILED"
	Export Action = "EXPORT"
)

// Entry is one access. It names fields, never what they hold.
type Entry struct {
	At time.Time
	// Actor is the person's account ("" for the system); Role the role she acted in, or the names of her roles joined by "|".
	Actor, Role string
	// Device is the paired device ("" for a personal session).
	Device  string
	Action  Action
	Student string // "" for an entry about the log itself
	Fields  []string
	// Purpose is a code in capital letters (EMERGENCY_CARD); the page names it.
	Purpose string
	// Reason is the reason of a single case, else "".
	Reason string
	// RefersTo is the number of the entry this one adds to, 0 for none.
	RefersTo int64
}

// Logged is a stored entry.
type Logged struct {
	No int64
	Entry
}

// Execer writes in the caller's transaction.
type Execer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Append adds an entry in the transaction of the access and returns its number. It locks the end of the chain until the transaction ends:
// call it last, after every other lock, and commit.
func Append(ctx context.Context, tx Execer, e Entry) (int64, error) {
	if e.Fields == nil {
		e.Fields = []string{}
	}
	var no int64
	err := tx.QueryRow(ctx, `SELECT audit.append($1, NULLIF($2, '')::uuid, $3, NULLIF($4, '')::uuid, $5, NULLIF($6, '')::uuid, $7::text[], $8, NULLIF($9, ''), NULLIF($10::bigint, 0))`,
		e.At, e.Actor, e.Role, e.Device, string(e.Action), e.Student, e.Fields, e.Purpose, e.Reason, e.RefersTo).Scan(&no)
	if err != nil {
		return 0, fmt.Errorf("accesslog: appending: %w", err)
	}
	return no, nil
}

// Query narrows the log. The zero value is everything, newest first.
type Query struct {
	Students []string // nil: every student; empty: none
	Actions  []Action
	// From is the first instant, To the first instant after it; zero for no limit.
	From, To time.Time
	Below    int64 // only entries with a smaller number; 0 for the newest
	Limit    int
}

// ReadForDPO lists entries, newest first, and writes that reader looked at the log: it needs a transaction that commits.
func ReadForDPO(ctx context.Context, tx pgx.Tx, now time.Time, reader string, q Query) ([]Logged, error) {
	var from, to *time.Time
	if !q.From.IsZero() {
		from = &q.From
	}
	if !q.To.IsZero() {
		to = &q.To
	}
	var actions []string
	for _, a := range q.Actions {
		actions = append(actions, string(a))
	}
	rows, err := tx.Query(ctx, `
		SELECT entry_no, at, coalesce(actor_id::text, ''), actor_role, coalesce(device_id::text, ''), action, coalesce(student_id::text, ''), fields, purpose,
		       coalesce(reason, ''), coalesce(refers_to, 0)
		FROM audit.read_for_dpo($1, $2::uuid, $3::uuid[], $4::text[], $5, $6, NULLIF($7::bigint, 0), NULLIF($8::integer, 0))`,
		now, reader, q.Students, actions, from, to, q.Below, q.Limit)
	if err != nil {
		return nil, fmt.Errorf("accesslog: reading: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Logged, error) {
		var l Logged
		var action string
		err := r.Scan(&l.No, &l.At, &l.Actor, &l.Role, &l.Device, &action, &l.Student, &l.Fields, &l.Purpose, &l.Reason, &l.RefersTo)
		l.Action = Action(action)
		return l, err
	})
	if err != nil {
		return nil, fmt.Errorf("accesslog: reading: %w", err)
	}
	return out, nil
}

// Check is the result of a check of the whole chain.
type Check struct {
	// Entries is how many entries fit, LastNo the number of the newest entry ever written, LastHash its hash.
	Entries, LastNo int64
	LastHash        []byte
	// Changed are the numbers of the entries that do not fit, Missing the first number of every gap (or of a cut end), both in order.
	Changed, Missing []int64
	// Incidents is how many the operator closed (Settle) or caused with a backup (Restored); LostIncidents how many more were known before: another log stands in the
	// place of the one that counted them.
	Incidents, LostIncidents int
}

// Valid reports whether the chain is whole.
func (c Check) Valid() bool {
	return len(c.Changed) == 0 && len(c.Missing) == 0 && c.LostIncidents == 0
}

// Broken are the numbers of all breaks, in order.
func (c Check) Broken() []int64 {
	out := append(slices.Clone(c.Changed), c.Missing...)
	slices.Sort(out)
	return slices.Compact(out)
}

// First is the number of the first break, 0 for a whole chain, and whether that entry is missing.
func (c Check) First() (no int64, missing bool) {
	all := c.Broken()
	if len(all) == 0 {
		return 0, false
	}
	return all[0], slices.Contains(c.Missing, all[0])
}

// Verify computes the whole chain again, alone: whether an older log stands in the place of the real one only RunCheck can tell.
func Verify(ctx context.Context, db Execer) (c Check, err error) { return verify(ctx, db, seen{}) }

func verify(ctx context.Context, db Execer, k seen) (c Check, err error) {
	if err := db.QueryRow(ctx, `SELECT checked, last_no, last_hash, changed, missing, incidents, lost_incidents FROM audit.verify_chain($1, $2, $3)`, k.No, k.Hash, k.Incidents).
		Scan(&c.Entries, &c.LastNo, &c.LastHash, &c.Changed, &c.Missing, &c.Incidents, &c.LostIncidents); err != nil {
		return Check{}, fmt.Errorf("accesslog: checking the chain: %w", err)
	}
	return c, nil
}

// seen are the ends of the chain that a check without a break or a backup saw.
type seen struct {
	No        []int64
	Hash      [][]byte
	Incidents []int32
}

// highest is the highest number of an entry and of incidents that was seen.
func (k seen) highest() (no int64, incidents int) {
	for i := range k.No {
		no, incidents = max(no, k.No[i]), max(incidents, int(k.Incidents[i]))
	}
	return no, incidents
}

// seenUpTo reads them. A restored database from before the release that keeps them has none.
func seenUpTo(ctx context.Context, db Execer, now time.Time) (k seen, err error) {
	if ok, err := tracked(ctx, db); err != nil || !ok {
		return k, err
	}
	if err := db.QueryRow(ctx, `
		SELECT coalesce(array_agg(no), '{}'), coalesce(array_agg(hash), '{}'), coalesce(array_agg(incidents), '{}') FROM (
			SELECT last_no, last_hash, incidents FROM access_log_checks
			WHERE at <= $1 AND last_no > 0 AND NOT no_schema AND lost_incidents = 0 AND cardinality(changed || missing) = 0
			UNION SELECT log_head, log_hash, log_incidents FROM backup_runs WHERE kind = 'BACKUP' AND ok AND finished_at <= $1 AND log_head > 0) AS x (no, hash, incidents)`, now).
		Scan(&k.No, &k.Hash, &k.Incidents); err != nil {
		return k, fmt.Errorf("accesslog: reading what was seen of the log: %w", err)
	}
	return k, nil
}

// Prune removes the entries from before the day the retention names, the oldest first, and returns how many. The checkpoint it leaves keeps
// the rest checkable.
func Prune(ctx context.Context, db Execer, now time.Time) (int64, error) {
	var n int64
	if err := db.QueryRow(ctx, `SELECT audit.prune($1, $2)`, now, now.AddDate(-RetentionYears, 0, 0)).Scan(&n); err != nil {
		return 0, fmt.Errorf("accesslog: pruning: %w", err)
	}
	return n, nil
}

// Installed reports whether the schema is there: a database that a bootstrap of an earlier version prepared has none.
func Installed(ctx context.Context, db Execer) (bool, error) {
	var ok bool
	if err := db.QueryRow(ctx, `SELECT to_regnamespace('audit') IS NOT NULL`).Scan(&ok); err != nil {
		return false, fmt.Errorf("accesslog: looking for the schema: %w", err)
	}
	return ok, nil
}

// InstallDB is what Install needs: a transaction of the superuser.
type InstallDB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Install applies the DDL as superuser (`schulkern bootstrap`, version 2). The roles schulkern_app and schulkern_audit_owner exist.
func Install(ctx context.Context, tx InstallDB) error {
	if _, err := tx.Exec(ctx, DDL); err != nil {
		return fmt.Errorf("the schema audit: %w", err)
	}
	return nil
}

// End is the end of the chain as a backup holds it.
type End struct {
	No        int64  `json:"no"`   // the number of the newest entry ever written
	Hash      string `json:"hash"` // its hash, hex
	Incidents int    `json:"incidents,omitempty"`
}

// WriteExport writes the log as lines of JSON (audit.export_since from the start) and returns how many entries there are and the end of the chain: no entries
// before an end above 0 is a log that somebody emptied.
func WriteExport(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, w io.Writer) (entries int64, end End, err error) {
	rows, err := db.Query(ctx, `SELECT * FROM audit.export_since(0)`)
	if err != nil {
		return 0, End{}, fmt.Errorf("accesslog: exporting: %w", err)
	}
	out := bufio.NewWriter(w)
	n := int64(-1) // the first line is the head
	var line string
	if _, err := pgx.ForEachRow(rows, []any{&line}, func() error {
		if n++; n == 0 {
			var h exportHead
			if err := json.Unmarshal([]byte(line), &h); err != nil {
				return err
			}
			end = End{No: h.HeadNo, Hash: h.HeadHash, Incidents: h.Incidents}
		}
		_, err := out.WriteString(line + "\n")
		return err
	}); err != nil {
		return 0, End{}, fmt.Errorf("accesslog: exporting: %w", err)
	}
	if err := out.Flush(); err != nil {
		return 0, End{}, fmt.Errorf("accesslog: exporting: %w", err)
	}
	return n, end, nil
}

type exportHead struct {
	CheckpointNo   int64  `json:"checkpoint_no"`
	CheckpointHash string `json:"checkpoint_hash"`
	HeadNo         int64  `json:"head_no"`
	HeadHash       string `json:"head_hash"`
	Incidents      int    `json:"incidents"`
	// Settled are the breaks an operator settled, by entry, with the digest of what stood there (hex).
	Settled map[int64]string `json:"settled"`
}

// Import puts an export back into a new schema as superuser (a restored database, OPERATIONS-AND-DEPLOYMENT §5), with the numbers, instants
// and hashes it had, so the chain is the same chain. It refuses a schema that holds entries.
func Import(ctx context.Context, tx pgx.Tx, r io.Reader) (int64, error) {
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit.entries) OR (SELECT last_no > 0 FROM audit.head)`).Scan(&used); err != nil {
		return 0, fmt.Errorf("accesslog: importing: %w", err)
	}
	if used {
		return 0, errors.New("accesslog: importing: the log is not empty")
	}
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 1<<30) // the head names every settled entry, and there may be many
	if !lines.Scan() {
		return 0, errors.New("accesslog: importing: the export is empty")
	}
	var h exportHead
	if err := json.Unmarshal(lines.Bytes(), &h); err != nil {
		return 0, errors.New("accesslog: importing: the first line is not the head of an export")
	}
	for table, end := range map[string]struct {
		no   int64
		hash string
	}{"head": {h.HeadNo, h.HeadHash}, "checkpoint": {h.CheckpointNo, h.CheckpointHash}} {
		hash, err := hex.DecodeString(end.hash)
		if err != nil || len(hash) != 32 {
			return 0, errors.New("accesslog: importing: the first line is not the head of an export")
		}
		if _, err := tx.Exec(ctx, `UPDATE `+pgx.Identifier{"audit", table}.Sanitize()+` SET last_no = $1, last_hash = $2`, end.no, hash); err != nil {
			return 0, fmt.Errorf("accesslog: importing: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE audit.head SET incidents = $1`, h.Incidents); err != nil {
		return 0, fmt.Errorf("accesslog: importing: %w", err)
	}
	for no, found := range h.Settled {
		if _, err := tx.Exec(ctx, `INSERT INTO audit.settled (entry_no, found) VALUES ($1, decode($2, 'hex'))`, no, found); err != nil {
			return 0, fmt.Errorf("accesslog: importing: %w", err)
		}
	}
	var n int64
	for lines.Scan() {
		if _, err := tx.Exec(ctx, `
			INSERT INTO audit.entries SELECT (x->>'entry_no')::bigint, timestamptz 'epoch' + (x->>'at')::bigint * interval '1 microsecond', (x->>'actor_id')::uuid,
			       x->>'actor_role', (x->>'device_id')::uuid, x->>'action', (x->>'student_id')::uuid, ARRAY(SELECT json_array_elements_text(x->'fields')),
			       x->>'purpose', x->>'reason', (x->>'refers_to')::bigint, decode(x->>'entry_hash', 'hex')
			FROM (SELECT $1::json) AS j (x)`, lines.Text()); err != nil {
			return 0, fmt.Errorf("accesslog: importing entry %d: %w", n+1, err)
		}
		n++
	}
	if err := lines.Err(); err != nil {
		return 0, fmt.Errorf("accesslog: importing: %w", err)
	}
	return n, nil
}

// tracked reports whether the database keeps the checks: a restored one from before that release gets the table only when the app starts.
func tracked(ctx context.Context, db Execer) (ok bool, err error) {
	if err := db.QueryRow(ctx, `SELECT to_regclass('public.access_log_checks') IS NOT NULL`).Scan(&ok); err != nil {
		return false, fmt.Errorf("accesslog: looking for the checks: %w", err)
	}
	return ok, nil
}

// Settle closes an incident as superuser (`schulkern settle-access-log`): what does not fit now is remembered as it is, an entry says which entries, who closed
// it and why, and the check and the retention go on. It returns the number of that entry and the breaks. The alarm about it is raised in the same transaction,
// so everybody learns of the breaks, also when nobody was told of them yet.
func Settle(ctx context.Context, tx CheckDB, now time.Time, by, reason string) (entry int64, broken []int64, err error) {
	k, err := seenUpTo(ctx, tx, now)
	if err != nil {
		return 0, nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT settled_by, broken FROM audit.settle($1, $2, $3, $4, $5, $6)`, now, by, reason, k.No, k.Hash, k.Incidents).Scan(&entry, &broken); err != nil {
		return 0, nil, fmt.Errorf("accesslog: settling: %w", err)
	}
	if err := alerts.Raise(ctx, tx, now, alerts.Alarm{Kind: alerts.ChainSettled, Entry: entry, Episode: "settled"}); err != nil {
		return 0, nil, fmt.Errorf("accesslog: settling: %w", err)
	}
	return entry, broken, nil
}

// Restored notes as superuser that the log came back from a backup, which is an incident like any other: what was written after the backup is lost. The log goes on
// after the highest number seen, here or by newer backups (newer), so the loss stays visible as a gap and no number is used twice. An entry says who did
// it, which backup and which numbers are lost, and everybody who learns of a break is told so. The restored log is checked at once.
func Restored(ctx context.Context, tx CheckDB, now time.Time, by, backup string, newer End) error {
	k, err := seenUpTo(ctx, tx, now)
	if err != nil {
		return err
	}
	no, incidents := k.highest()
	var last int64
	if err := tx.QueryRow(ctx, `SELECT last_no FROM audit.head FOR UPDATE`).Scan(&last); err != nil {
		return fmt.Errorf("accesslog: noting the restore: %w", err)
	}
	note := by + " · " + backup
	if no = max(no, newer.No, last); no > last {
		note += fmt.Sprintf(" · %d–%d", last+1, no)
	}
	if _, err := tx.Exec(ctx, `UPDATE audit.head SET last_no = $1, incidents = greatest(incidents, $2) + 1`, no, max(incidents, newer.Incidents)); err != nil {
		return fmt.Errorf("accesslog: noting the restore: %w", err)
	}
	entry, err := Append(ctx, tx, Entry{At: now, Role: "OPERATOR", Action: Update, Fields: []string{"access_log"}, Purpose: "RESTORED", Reason: note})
	if err != nil {
		return err
	}
	if no > last {
		// The gap is known, like one that was settled; a break that the backup held already is not.
		if _, err := tx.Exec(ctx, `INSERT INTO audit.settled (entry_no, found) SELECT $1, ''::bytea UNION ALL SELECT e.entry_no, audit.hash_of(e.entry_hash, e) FROM audit.entries e WHERE e.entry_no = $2
			ON CONFLICT (entry_no) DO UPDATE SET found = EXCLUDED.found`, last+1, entry); err != nil {
			return fmt.Errorf("accesslog: noting the restore: %w", err)
		}
	}
	if err := alerts.Raise(ctx, tx, now, alerts.Alarm{Kind: alerts.LogRestored, Entry: entry, Episode: "restored", Detail: note}); err != nil {
		return fmt.Errorf("accesslog: noting the restore: %w", err)
	}
	if ok, err := tracked(ctx, tx); err != nil || !ok {
		return err
	}
	_, err = RunCheck(ctx, tx, now)
	return err
}
