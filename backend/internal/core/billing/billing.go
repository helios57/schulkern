// Package billing is the way out of core's billable_lines (ADR-24, BillingSink; REQ-TECH-SYS-011, REQ-CUST-OPS-004): a feature writes
// the lines, and exactly one consumer takes each of them once (consumed_at): the feature finance with its invoices or, in a school
// without it, the CSV for the school's own accounting. A taken line is never rewritten; a later correction is a further line.
//
// Until a line is taken it is a draft: the feature may still delete it when the booking behind it is taken back, so a consumer keeps nothing
// of a line it has not taken. A credit belongs to its charge: while the charge is open it counts to the charge's month and leaves with it, and
// once the charge has left it goes to whoever paid that, whatever the guardians' rights are by then. Within an account a credit never exceeds what was billed, but it may exceed what is left to take in its month:
// the lines it corrects can have left with an earlier month. An invoice can therefore end below zero.
package billing

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrInvoiced is the refusal of a CSV export while the feature finance turns the lines into invoices.
var ErrInvoiced = errors.New("billing: the lines go into the invoices of finance")

// Sink says who takes the lines. The zero value is ready: the CSV of the feature that wrote them.
type Sink struct{ invoiced atomic.Bool }

// Invoice is called at start by the feature that turns the lines into invoices; from then on no CSV takes a line.
func (s *Sink) Invoice() { s.invoiced.Store(true) }

// Invoiced reports whether a feature turns the lines into invoices. A nil Sink has none.
func (s *Sink) Invoiced() bool { return s != nil && s.invoiced.Load() }

// Querier is a transaction or a pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Tx is what taking lines needs.
type Tx interface {
	Querier
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Month is a month with lines, by the first day a line bills; New are the lines nobody has taken yet.
type Month struct {
	First time.Time
	New   int
}

// Line is a line as an accounting reads it.
type Line struct {
	ID, Kind string
	// ExternalID is the ID of the student or staff member in the school's other system; "" where she has none and for a cost centre.
	ExternalID string
	// DebtorEmail is who pays: the guardians with billing today (several joined with "; "), or the staff member. "" for a cost centre. A
	// line that was taken, and the credit of one, keeps who paid it.
	DebtorEmail string
	CostCentre  string
	Site        string
	From, To    time.Time
	Quantity    int
	Unit        int64 // Rappen
	Discount    int64 // hundredths of a percent
	Amount      int64 // Rappen
	Text        string
	Calculation string
	// StudentID or DebtorID names whose line it is; both are "" for a cost centre.
	StudentID, DebtorID string
	// Payers are the accounts behind DebtorEmail.
	Payers []string
	// Days are the days the line bills or credits, one per unit; nil for a line that bills no single days.
	Days []time.Time
	// SourceID is the record of the feature behind the line, such as the subscription; "" for none.
	SourceID string
	// PeriodFrom and PeriodTo are the billing period the line belongs to.
	PeriodFrom, PeriodTo time.Time
	// Account groups the lines of a student that correct each other ("MONTH:2026-11"); "" where the feature has none.
	Account string
}

// Selection names lines nobody has taken yet. Feature is required; every other field that is set narrows it.
type Selection struct {
	Feature string
	// Month: the lines whose first day lies in the month of this day; the credit of an open charge goes with the charge.
	Month time.Time
	// SourceID: the lines of this record, such as a subscription.
	SourceID string
	// PeriodFrom and PeriodTo, both or none: the lines whose billing period lies within these days.
	PeriodFrom, PeriodTo time.Time
	// IDs: these lines, as New listed them; nil for all.
	IDs []string
	// PaidOn: only lines that somebody pays on this day: a staff member, a cost centre, or a student with a guardian who has the right
	// billing. The others wait until the school has entered one.
	PaidOn time.Time
	// UnpaidOn: only those others.
	UnpaidOn time.Time
}

// charge is the line that bills the meals or hours the credit l takes back: the last one over one of its days at its price.
const charge = `FROM billable_lines t WHERE l.unit_rappen < 0 AND t.student_id = l.student_id AND t.account_key = l.account_key AND t.unit_rappen = -l.unit_rappen
	AND t.discount_percent = l.discount_percent AND t.service_days && l.service_days AND t.line_id < l.line_id ORDER BY t.line_id DESC LIMIT 1`

// first is the day that decides in which month a line leaves: its first one, for the credit of an open charge the charge's.
const first = `coalesce((SELECT CASE WHEN t.consumed_at IS NULL THEN t.service_from END ` + charge + `), l.service_from)`

// paid is the condition on a line that somebody pays it on the day $?.
const paid = `(l.student_id IS NULL OR l.payer_user_ids IS NOT NULL OR (SELECT t.payer_user_ids ` + charge + `) IS NOT NULL OR EXISTS (SELECT 1 FROM student_guardians sg WHERE sg.student_id = l.student_id AND sg.billing AND sg.valid_period @> ?::date))`

// where are the conditions on the alias l, whose arguments start at $1.
func (s Selection) where() (string, []any) {
	sql, args := `l.kind LIKE $1 || '.%' AND l.consumed_at IS NULL`, []any{s.Feature}
	add := func(condition string, values ...any) {
		for _, v := range values {
			args = append(args, v)
			condition = strings.Replace(condition, "?", "$"+strconv.Itoa(len(args)), 1)
		}
		sql += " AND " + condition
	}
	if !s.Month.IsZero() {
		add(first+" >= ? AND "+first+" < ?", next(s.Month.AddDate(0, 0, -s.Month.Day())), next(s.Month))
	}
	if s.SourceID != "" {
		add("l.source_id = ?::uuid", s.SourceID)
	}
	if !s.PeriodFrom.IsZero() {
		add("l.period_from >= ? AND l.period_to <= ?", s.PeriodFrom, s.PeriodTo)
	}
	if s.IDs != nil {
		add("l.line_id = ANY(?::uuid[])", s.IDs)
	}
	if !s.PaidOn.IsZero() {
		add(paid, s.PaidOn)
	}
	if !s.UnpaidOn.IsZero() {
		add("NOT "+paid, s.UnpaidOn)
	}
	return sql, args
}

// Months are the months that have lines of the kinds "<feature>.…", newest first.
func Months(ctx context.Context, db Querier, feature string) ([]Month, error) {
	rows, err := db.Query(ctx, `
		SELECT date_trunc('month', `+first+`::timestamp)::date, count(*) FILTER (WHERE l.consumed_at IS NULL)::int
		FROM billable_lines l WHERE l.kind LIKE $1 || '.%' GROUP BY 1 ORDER BY 1 DESC`, feature)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Month])
}

// who are the guardians who pay for a student on the day $1.
const who = `FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users gu ON gu.user_id = g.user_id
	           WHERE sg.student_id = l.student_id AND sg.billing AND sg.valid_period @> $1::date`

const (
	payerIDs    = `coalesce(l.payer_user_ids, (SELECT t.payer_user_ids ` + charge + `), (SELECT array_agg(gu.user_id ORDER BY gu.last_name, gu.first_name, gu.user_id) ` + who + `), CASE WHEN l.debtor_user_id IS NOT NULL THEN ARRAY[l.debtor_user_id] END)`
	payerEmails = `coalesce(l.payer_emails, (SELECT t.payer_emails ` + charge + `), (SELECT string_agg(gu.email::text, '; ' ORDER BY gu.last_name, gu.first_name, gu.user_id) ` + who + `), (SELECT d.email::text FROM users d WHERE d.user_id = l.debtor_user_id))`
)

const columns = `
	SELECT l.line_id::text, l.kind, coalesce(st.external_id, u.external_id, ''), coalesce(` + payerEmails + `, ''),
	       coalesce(l.cost_centre, ''), coalesce(s.name, ''), l.service_from, l.service_to, l.quantity, l.unit_rappen,
	       (l.discount_percent * 100)::bigint, l.amount_rappen, l.text, l.calculation, coalesce(l.student_id::text, ''), coalesce(l.debtor_user_id::text, ''),
	       coalesce(` + payerIDs + `, '{}')::text[], l.service_days,
	       coalesce(l.source_id::text, ''), l.period_from, l.period_to, coalesce(l.account_key, '')
	FROM billable_lines l LEFT JOIN students st USING (student_id) LEFT JOIN users u ON u.user_id = l.debtor_user_id LEFT JOIN sites s ON s.site_id = l.site_id
	WHERE `

const order = ` ORDER BY l.service_from, l.created_at, l.line_id`

func lines(ctx context.Context, db Querier, today time.Time, where string, args ...any) ([]Line, error) {
	rows, err := db.Query(ctx, columns+where+order, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Line])
}

// next is the first day of the month after day.
func next(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, day.Location())
}

// open are the IDs of the lines of a selection, in the order in which every transaction holds them.
func open(ctx context.Context, db Querier, s Selection, lock string) ([]string, error) {
	where, args := s.where()
	rows, err := db.Query(ctx, `SELECT l.line_id::text FROM billable_lines l WHERE `+where+` ORDER BY l.line_id`+lock, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

const listed = `l.line_id = ANY($2::uuid[])`

// Exported are the lines an export took, as they left, with who paid them.
func Exported(ctx context.Context, db Querier, exportID string) ([]Line, error) {
	return lines(ctx, db, time.Time{}, `l.export_id = $2::uuid`, exportID)
}

// Mark notes that the export took the lines, so its file can be made again.
func Mark(ctx context.Context, tx Tx, exportID string, taken []Line) error {
	ids := make([]string, len(taken))
	for i, l := range taken {
		ids[i] = l.ID
	}
	_, err := tx.Exec(ctx, `UPDATE billable_lines SET export_id = $1::uuid WHERE line_id = ANY($2::uuid[])`, exportID, ids)
	return err
}

// New are the lines of the selection; today decides who pays for a student.
func New(ctx context.Context, db Querier, s Selection, today time.Time) ([]Line, error) {
	ids, err := open(ctx, db, s, "")
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return lines(ctx, db, today, listed, ids)
}

// Hold is New for a transaction that takes some of the lines afterwards: the lines are held until it ends, so they are still there.
func Hold(ctx context.Context, tx Tx, s Selection, today time.Time) ([]Line, error) {
	ids, err := open(ctx, tx, s, " FOR UPDATE")
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return lines(ctx, tx, today, listed, ids)
}

// ErrGone means that some of the lines asked for by their IDs were taken or deleted meanwhile; nothing was taken.
var ErrGone = errors.New("billing: some of the lines are gone")

// Take takes the lines of the selection and marks them consumed at now. Two calls at the same time wait for each other on the rows, and the
// second finds them taken: a line leaves exactly once. ErrGone when IDs names a line that is not there any more. Who pays is written on
// the line.
func Take(ctx context.Context, tx Tx, now time.Time, s Selection, today time.Time) ([]Line, error) {
	ids, err := open(ctx, tx, s, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	if s.IDs != nil && len(ids) != len(s.IDs) {
		return nil, ErrGone
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE billable_lines l SET consumed_at = $3, payer_user_ids = `+payerIDs+`, payer_emails = `+payerEmails+`
		WHERE l.line_id = ANY($2::uuid[])`, today, ids, now); err != nil {
		return nil, err
	}
	return lines(ctx, tx, today, listed, ids)
}
