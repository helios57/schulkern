package meals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/people"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The one-time import of the subscriptions (slice 3A.7; REQ-CUST-OPS-018, REQ-TECH-SYS-011; UJ-03.S14, E13): the list of any school that
// kept only the number of meals per week. The file is untrusted input: size and rows are capped and every value is checked.

const (
	// ImportKind is the kind of the runs in sync_runs.
	ImportKind = "meals"
	// ImportFile is the name of the file.
	ImportFile   = "meal_subscriptions.csv"
	maxImportCSV = 120 << 10 // one message holds 256 KiB
	maxDetail    = 200
)

// ImportColumns are the fixed headers of the file.
var ImportColumns = []string{adapters.IDColumn, "meals_per_week", "period", "discount_percent", "discount_reason", "site"}

var importOptional = map[string]bool{"discount_percent": true, "discount_reason": true, "site": true}

// MealImportService implements MealImportService.
type MealImportService struct {
	mealsv1.UnimplementedMealImportServiceServer
	*Service
}

// importRow is a row that becomes a subscription.
type importRow struct {
	state *state
	sub   subscription
}

// importing is what a file does to the subscriptions as they are now.
type importing struct {
	run    *mealsv1.MealImportRun
	issues []adapters.Problem
	detail []string // of the issue at the same place
	who    []string
	rows   []importRow
}

func (i *importing) problem(line int, column, code, who, detail string) {
	if utf8.RuneCountInString(detail) > maxDetail {
		detail = string([]rune(detail)[:maxDetail])
	}
	if utf8.RuneCountInString(who) > maxDetail {
		who = string([]rune(who)[:maxDetail])
	}
	i.issues = append(i.issues, adapters.Problem{File: ImportFile, Line: line, Column: column, Code: code})
	i.who, i.detail = append(i.who, who), append(i.detail, detail)
	if code == "exists" {
		i.run.Present++
	} else {
		i.run.Errors++
	}
}

// importStart is the first day of the imported subscriptions: the first one whose cutoff has not passed, or in the summer the first day of
// the next school year.
func importStart(c Calendar, today time.Time) (time.Time, bool) {
	if _, ok := c.Year(today); ok {
		return today, true
	}
	var next time.Time
	for _, y := range c.Years {
		if y.From.After(today) && (next.IsZero() || y.From.Before(next)) {
			next = y.From
		}
	}
	return next, !next.IsZero()
}

// percent reads "12", "12.5" or "12,5 %" in hundredths; an empty cell is no reduction.
func percent(v string) (int64, bool) {
	v = strings.TrimSpace(strings.TrimSuffix(strings.Replace(v, ",", ".", 1), "%"))
	if v == "" {
		return 0, true
	}
	whole, frac, _ := strings.Cut(v, ".")
	if len(frac) > 2 || len(whole) > 3 || strings.ContainsAny(whole+frac, "+-") {
		return 0, false
	}
	n, err := strconv.ParseInt(whole+(frac + "00")[:2], 10, 64)
	return n, err == nil && whole != "" && n <= 10000
}

// firstDays are the first n meal weekdays of a site.
func firstDays(served Weekdays, n int) (w Weekdays) {
	for i := range 5 {
		if day := Weekdays(1 << i); served&day != 0 && w.Count() < n {
			w |= day
		}
	}
	return w
}

// evaluate compares the file with the subscriptions. With lock it takes the lock of every student of the file, in the order of the IDs.
func evaluate(ctx context.Context, tx pgx.Tx, now time.Time, csv []byte, lock bool) (*importing, rules, error) {
	out := &importing{run: &mealsv1.MealImportRun{}}
	r, err := readRules(ctx, tx, lock)
	if err != nil {
		return nil, r, err
	}
	calendar, err := readCalendar(ctx, tx)
	if err != nil {
		return nil, r, err
	}
	table := adapters.ReadTable(ImportFile, csv, ImportColumns, importOptional)
	out.run.Rows, out.run.IgnoredColumns = int32(table.Count), table.Ignored
	for _, p := range table.Problems {
		out.problem(p.Line, p.Column, p.Code, p.ExternalID, "")
	}
	first, open := importStart(calendar, r.openDay(now))
	if !open && !table.Fatal {
		out.problem(0, "", "period_over", "", "")
	}
	if table.Fatal || !open {
		return out, r, nil
	}

	ids := map[string]string{} // external ID -> student
	var external []string
	for _, row := range table.Rows {
		external = append(external, row.Get(adapters.IDColumn))
	}
	found, err := tx.Query(ctx, `SELECT external_id, student_id::text FROM students WHERE external_id = ANY($1) ORDER BY student_id`, external)
	if err != nil {
		return nil, r, err
	}
	pairs, err := pgx.CollectRows(found, pgx.RowToStructByPos[struct{ External, Student string }])
	if err != nil {
		return nil, r, err
	}
	for _, p := range pairs {
		ids[p.External] = p.Student
		if lock {
			if err := lockStudent(ctx, tx, p.Student); err != nil {
				return nil, r, err
			}
		}
	}

	taken := map[string]bool{}
	for _, row := range table.Rows {
		ext := row.Get(adapters.IDColumn)
		id, known := ids[ext]
		if !known {
			code := "student_unknown"
			if ext == "" {
				code = "id_missing"
			}
			out.problem(row.Line, adapters.IDColumn, code, ext, ext)
			continue
		}
		st, err := readState(ctx, tx, id, r, dayOf(now))
		if err != nil {
			return nil, r, err
		}
		name := st.firstName + " " + st.lastName
		sub, column, code, detail, err := importPlan(ctx, tx, row, r, calendar, st, first)
		if err != nil {
			return nil, r, err
		}
		switch {
		case code != "":
			out.problem(row.Line, column, code, name, detail)
		case taken[id]:
			out.problem(row.Line, adapters.IDColumn, "duplicate", name, ext)
		case slices.ContainsFunc(st.subscriptions, func(x subscription) bool { return x.Last == nil || !x.Last.Before(first) }):
			out.problem(row.Line, "", "exists", name, "")
			taken[id] = true
		case !st.eatsAtAll(sub):
			out.problem(row.Line, "", "no_meals", name, "")
		default:
			taken[id] = true
			out.rows = append(out.rows, importRow{st, sub})
			w := wireSubscription(sub)
			w.DiscountReason = sub.Reason
			site, _ := r.site(sub.Site)
			out.run.NewRows = append(out.run.NewRows, &mealsv1.MealImportRow{Name: name, Site: site.Name, Subscription: w})
		}
	}
	out.run.Added = int32(len(out.rows))
	out.run.Committable = len(out.rows) > 0
	return out, r, nil
}

// importPlan is the subscription of a row; code names the first problem with its column.
func importPlan(ctx context.Context, db querier, row adapters.Row, r rules, c Calendar, st *state, first time.Time) (sub subscription, column, code, detail string, err error) {
	sub = subscription{StudentID: st.id, Menu: "STANDARD", First: first, Unconfirmed: true}
	fail := func(col, what, value string) (subscription, string, string, string, error) {
		return sub, col, what, value, nil
	}
	n, bad := strconv.Atoi(row.Get("meals_per_week"))
	if bad != nil || n < 1 || n > 5 {
		return fail("meals_per_week", "meals_invalid", row.Get("meals_per_week"))
	}
	sub.Kind = strings.ToUpper(row.Get("period"))
	switch {
	case !slices.Contains(periodNames[1:], sub.Kind):
		return fail("period", "period_unknown", row.Get("period"))
	case !slices.Contains(r.Periods, sub.Kind):
		return fail("period", "period_not_offered", sub.Kind)
	}
	var ok bool
	if sub.Discount, ok = percent(row.Get("discount_percent")); !ok {
		return fail("discount_percent", "discount_invalid", row.Get("discount_percent"))
	}
	if sub.Discount > 0 {
		sub.Reason = row.Get("discount_reason")
		if sub.Reason == "" {
			return fail("discount_reason", "reason_missing", "")
		}
		if utf8.RuneCountInString(sub.Reason) > MaxText {
			return fail("discount_reason", "value_too_long", "")
		}
	}
	if !st.attends(first) {
		return fail(adapters.IDColumn, "student_left", row.Get(adapters.IDColumn))
	}
	if name := row.Get("site"); name != "" {
		i := slices.IndexFunc(r.Sites, func(x site) bool { return strings.EqualFold(x.Name, name) })
		if i < 0 {
			return fail("site", "site_unknown", name)
		}
		sub.Site = r.Sites[i].ID
	}
	home, err := siteOf(ctx, db, st.id, first)
	if err != nil {
		return sub, "", "", "", err
	}
	if sub.Site == "" {
		sub.Site = r.place(home)
	}
	sub.Chosen = sub.Site != r.place(home)
	served := r.served(sub.Site, first)
	if n > served.Count() {
		at, _ := r.site(sub.Site)
		return fail("meals_per_week", "too_many_meals", fmt.Sprintf("%d|%s", served.Count(), at.Name))
	}
	sub.Weekdays = firstDays(served, n)
	span, ok := c.Period(sub.Kind, first)
	if !ok {
		return fail("period", "period_over", sub.Kind)
	}
	if !Rolling(sub.Kind) {
		sub.Last = &span.To
	}
	return sub, "", "", "", nil
}

func fingerprint(csv []byte) []byte {
	sum := sha256.Sum256(csv)
	return sum[:]
}

func checkCSV(csv []byte) error {
	switch {
	case len(csv) == 0:
		return invalid("file")
	case len(csv) > maxImportCSV:
		return invalid("too_large")
	}
	return nil
}

// report is the run as sync_runs keeps it: the problems are rows of sync_issues.
func (i *importing) report() ([]byte, error) { return proto.Marshal(i.run) }

func (i *importing) store(ctx context.Context, tx pgx.Tx, runID string) error {
	rows := make([][]any, len(i.issues))
	for n, p := range i.issues {
		rows[n] = []any{runID, n, p.File, p.Line, p.Column, p.Code, i.who[n], i.detail[n]}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"sync_issues"},
		[]string{"run_id", "position", "file", "line", "column_name", "code", "external_id", "detail"}, pgx.CopyFromRows(rows))
	return err
}

// loadRun reads a run with its report and its problems.
func loadRun(ctx context.Context, db querier, id string) (*mealsv1.MealImportRun, error) {
	out := &mealsv1.MealImportRun{}
	var report []byte
	var applied bool
	var at time.Time
	var by string
	if err := db.QueryRow(ctx, `
		SELECT r.report, r.status = 'APPLIED', coalesce(r.applied_at, r.created_at), coalesce(u.first_name || ' ' || u.last_name, '')
		FROM sync_runs r LEFT JOIN users u ON u.user_id = coalesce(r.applied_by, r.created_by) WHERE r.run_id = $1::uuid`, id).Scan(&report, &applied, &at, &by); err != nil {
		return nil, err
	}
	if err := proto.Unmarshal(report, out); err != nil {
		return nil, err
	}
	out.Id, out.Applied, out.At, out.ByName = id, applied, timestamppb.New(at), by
	rows, err := db.Query(ctx, `SELECT line, column_name, code, external_id, detail FROM sync_issues WHERE run_id = $1::uuid ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	out.Issues, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*mealsv1.MealImportIssue, error) {
		i := &mealsv1.MealImportIssue{}
		return i, row.Scan(&i.Line, &i.Column, &i.Code, &i.Who, &i.Detail)
	})
	return out, err
}

// DryRunMealImport compares the file with the subscriptions and stores the run; nothing else changes.
func (s MealImportService) DryRunMealImport(ctx context.Context, req *mealsv1.DryRunMealImportRequest) (*mealsv1.DryRunMealImportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkCSV(req.GetCsv()); err != nil {
		return nil, err
	}
	now, out := s.clock.Now(), &mealsv1.DryRunMealImportResponse{}
	err = s.done("DryRunMealImport", pgx.BeginFunc(ctx, s.pool, people.Asking(ctx, func(tx pgx.Tx) error {
		i, _, err := evaluate(ctx, tx, now, req.GetCsv(), false)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sync_runs WHERE kind = $1 AND status = 'DRY_RUN' AND created_by = $2::uuid`, ImportKind, p.UserID); err != nil {
			return err
		}
		report, err := i.report()
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO sync_runs (kind, status, files, report, committable, created_by, created_at)
			VALUES ($1, 'DRY_RUN', $2, $3, $4, $5::uuid, $6) RETURNING run_id::text`,
			ImportKind, fingerprint(req.GetCsv()), report, i.run.Committable, p.UserID, now).Scan(&id); err != nil {
			return err
		}
		if err := i.store(ctx, tx, id); err != nil {
			return err
		}
		out.Run, err = loadRun(ctx, tx, id)
		return err
	})))

	if err != nil {
		return nil, err
	}
	return out, nil
}

// ApplyMealImport commits a dry run. The settings row and the students are locked in the order of every other command.
func (s MealImportService) ApplyMealImport(ctx context.Context, req *mealsv1.ApplyMealImportRequest) (*mealsv1.ApplyMealImportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkCSV(req.GetCsv()); err != nil {
		return nil, err
	}
	if !isUUID(req.GetRunId()) {
		return nil, status.Error(codes.NotFound, "run")
	}
	now, out := s.clock.Now(), &mealsv1.ApplyMealImportResponse{}
	err = s.done("ApplyMealImport", pgx.BeginFunc(ctx, s.pool, people.Asking(ctx, func(tx pgx.Tx) error {
		// Like the roster: subscriptions that bill a whole school ask for a fresh second factor.
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return stepUp(err)
		}
		var applied, committable bool
		var stored []byte
		err := tx.QueryRow(ctx, `SELECT status = 'APPLIED', files, committable FROM sync_runs WHERE run_id = $1::uuid AND kind = $2 FOR UPDATE`,
			req.GetRunId(), ImportKind).Scan(&applied, &stored, &committable)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return status.Error(codes.NotFound, "run")
		case err != nil:
			return err
		case applied: // committed before: the same answer
			out.Run, err = loadRun(ctx, tx, req.GetRunId())
			return err
		case !committable:
			return refused("not_committable")
		case !bytes.Equal(stored, fingerprint(req.GetCsv())):
			return refused("files_changed")
		}
		i, r, err := evaluate(ctx, tx, now, req.GetCsv(), true)
		if err != nil {
			return err
		}
		for _, row := range i.rows {
			if err := start(ctx, tx, now, row.state, &row.sub, p.UserID); err != nil {
				return err
			}
			if _, err := s.settle(ctx, tx, now, row.state.id, r, p.UserID, time.Time{}); err != nil {
				return err
			}
			if err := announceFrom(ctx, tx, now, row.state.id, row.sub); err != nil {
				return err
			}
		}
		if err := s.enqueue(ctx, tx, now); err != nil {
			return err
		}
		// What the dry run promised: another number tells the school admin that something changed between the two.
		promised, err := loadRun(ctx, tx, req.GetRunId())
		if err != nil {
			return err
		}
		i.run.Previewed = promised.GetAdded()
		report, err := i.report()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sync_runs SET status = 'APPLIED', files = NULL, report = $2, applied_by = $3::uuid, applied_at = $4 WHERE run_id = $1::uuid`,
			req.GetRunId(), report, p.UserID, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sync_issues WHERE run_id = $1::uuid`, req.GetRunId()); err != nil {
			return err
		}
		if err := i.store(ctx, tx, req.GetRunId()); err != nil {
			return err
		}
		if out.Run, err = loadRun(ctx, tx, req.GetRunId()); err != nil {
			return err
		}
		// Last again: still her session, held until the commit.
		return stepUp(auth.StepUpHeld(ctx, tx, p.SessionID, now))
	})))

	if err != nil {
		return nil, err
	}
	return out, nil
}

// stepUp is what a call without a fresh second factor, or without a session, answers.
func stepUp(err error) error {
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return refused(auth.StepUpRequired)
	case errors.Is(err, auth.ErrNoSession):
		return status.Error(codes.Unauthenticated, "no session")
	}
	return err
}

// confirmed answers the question about the weekdays for the student: also a row that ends today asks no more.
func confirmed(ctx context.Context, tx pgx.Tx, studentID string) error {
	_, err := tx.Exec(ctx, `UPDATE meal_subscriptions SET weekdays_unconfirmed = false WHERE student_id = $1::uuid AND weekdays_unconfirmed`, studentID)
	return err
}

// ConfirmWeekdays says that the weekdays an import chose are right (*Stimmt so*).
func (s *Service) ConfirmWeekdays(ctx context.Context, req *mealsv1.ConfirmWeekdaysRequest) (*mealsv1.ConfirmWeekdaysResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetSubscriptionId()) {
		return nil, invalid("subscription_id")
	}
	out := &mealsv1.ConfirmWeekdaysResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "ConfirmWeekdays", out, func(tx pgx.Tx, now time.Time) error {
		c, err := mayChange(ctx, tx, p, req.GetStudentId(), dayOf(now))
		if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if !c.staff && r.ByOffice {
			return refused("weekdays_office")
		}
		if err := lockStudent(ctx, tx, req.GetStudentId()); err != nil {
			return err
		}
		var there bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meal_subscriptions WHERE subscription_id = $1::uuid AND student_id = $2::uuid)`,
			req.GetSubscriptionId(), req.GetStudentId()).Scan(&there); err != nil {
			return err
		}
		if !there {
			return status.Error(codes.NotFound, "subscription")
		}
		if err := confirmed(ctx, tx, req.GetStudentId()); err != nil {
			return err
		}
		if err := announce(ctx, tx, now, req.GetStudentId(), dayOf(now), dayOf(now)); err != nil {
			return err
		}
		out.Student, err = answer(ctx, tx, now, r, c, req.GetStudentId())
		return err
	}, studentAgain(ctx, p, req.GetStudentId(), &out.Student))

	if err != nil {
		return nil, err
	}
	return out, nil
}
