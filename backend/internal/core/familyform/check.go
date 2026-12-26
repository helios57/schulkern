package familyform

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The yearly check (REQ-CUST-GOV-081, UJ-17.S190 to S192, E190). It names no school year, because one in preparation does not exist outside the office. From the first
// check on every child has a row in family_form_asks; a child without one is new, and her family gets the form on the next morning. One confirmation of one
// guardian is enough, and until it comes what the school has holds on.

// JobDaily asks the families of new children and reminds those who still owe their answer, every morning at eight.
const JobDaily = "familyform.daily"

const (
	dailyHour = 8
	maxRemind = 1000
	dayShown  = "02.01.2006"
)

// Start registers the job of the morning and plans the next one.
func (s *Service) Start(ctx context.Context, r *jobs.Runner) error {
	r.Register(JobDaily, func(ctx context.Context, _ jobs.Job) error {
		return jobs.Classify("database", s.daily(ctx))
	})
	return NextMorning(ctx, s.pool, s.clock.Now())
}

// NextMorning plans the job of the next morning, once there has been a check: before the first one nobody is asked anything.
func NextMorning(ctx context.Context, db interface {
	jobs.DB
	people.Querier
}, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT EXISTS (SELECT 1 FROM family_form_checks)`)
	if err != nil {
		return err
	}
	if any, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool]); err != nil || !any {
		return err
	}
	z := now.In(clock.Zurich)
	at := time.Date(z.Year(), z.Month(), z.Day(), dailyHour, 0, 0, 0, clock.Zurich)
	if !at.After(z) {
		at = time.Date(z.Year(), z.Month(), z.Day()+1, dailyHour, 0, 0, 0, clock.Zurich)
	}
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobDaily, RunAt: at, IdempotencyKey: JobDaily + ":" + at.Format(time.DateOnly)})
}

// check is the yearly check that runs, else the last one.
type check struct {
	id         string
	deadline   time.Time
	remindDays []int32
	entryDays  int32
	startedAt  time.Time
	startedBy  string
	endedAt    *time.Time
	version    int64
}

func (c check) running() bool { return c.id != "" && c.endedAt == nil }

// says is the check for the audit trail.
func (c check) says() string {
	if !c.running() {
		return ""
	}
	return fmt.Sprintf("%s; %s; %d", command.ISO(c.deadline), strings.Trim(fmt.Sprint(c.remindDays), "[]"), c.entryDays)
}

// readCheck returns the zero value while there never was one.
func readCheck(ctx context.Context, tx pgx.Tx) (c check, err error) {
	err = tx.QueryRow(ctx, `
		SELECT c.check_id::text, c.deadline, c.remind_days::int[], c.entry_days::int, c.started_at, coalesce(u.first_name || ' ' || u.last_name, ''), c.ended_at, c.row_version
		FROM family_form_checks c LEFT JOIN users u ON u.user_id = c.started_by ORDER BY c.ended_at IS NULL DESC, c.started_at DESC, c.check_id DESC LIMIT 1`).
		Scan(&c.id, &c.deadline, &c.remindDays, &c.entryDays, &c.startedAt, &c.startedBy, &c.endedAt, &c.version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return c, err
}

// expected are the children who are at the school and those who are enrolled for a later day, each with the day whose class is hers.
func expected(ctx context.Context, tx pgx.Tx, today time.Time) (map[string]time.Time, error) {
	here, _, err := attending.At(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT student_id::text, min(lower(active_period)) FROM student_enrollments WHERE lower(active_period) > $1::date GROUP BY student_id`, command.ISO(today))
	if err != nil {
		return nil, err
	}
	var id string
	var day time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &day}, func() error {
		if _, ok := here[id]; !ok {
			here[id] = day
		}
		return nil
	})
	return here, err
}

// owed is a child whose family has not confirmed.
type owed struct {
	Student, Check  string
	Asked, Deadline time.Time
	Reminded        *time.Time
	// Due: a reminder that the program sends has its day, and it has not been sent yet.
	Due bool
}

// open reads who still owes an answer, without the children who have left; due counts the days before the deadline of remindDays.
func open(ctx context.Context, tx pgx.Tx, today time.Time, remindDays []int32) ([]owed, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.student_id::text, coalesce(o.check_id::text, ''), o.asked_at, o.deadline, o.reminded_at,
		       EXISTS (SELECT 1 FROM unnest($2::int[]) d WHERE o.deadline - d <= $1::date AND o.deadline - d > coalesce(o.last_reminder, (o.asked_at AT TIME ZONE 'Europe/Zurich')::date))
		FROM family_form_open o ORDER BY o.student_id`, command.ISO(today), remindDays)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[owed])
	if err != nil || len(list) == 0 {
		return nil, err
	}
	_, left, err := attending.At(ctx, tx, today)
	return slices.DeleteFunc(list, func(o owed) bool { _, gone := left[o.Student]; return gone }), err
}

// ask writes that the families of the children are asked from now on, until the deadline; check is "" for children who came later.
func ask(ctx context.Context, tx pgx.Tx, now time.Time, check string, deadline time.Time, students []string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO family_form_asks (student_id, check_id, asked_at, deadline) SELECT id, NULLIF($2, '')::uuid, $3, $4::date FROM unnest($1::uuid[]) id
		ON CONFLICT (student_id) DO UPDATE SET check_id = EXCLUDED.check_id, asked_at = EXCLUDED.asked_at, deadline = EXCLUDED.deadline, last_reminder = NULL, reminded_at = NULL`,
		students, check, now, command.ISO(deadline))
	return err
}

// request is a notice to the guardians with custody of a child.
type request struct {
	student, kind string
	until         time.Time
}

// tellFamilies tells the guardians with custody, with one email each however many children they have. It returns how many accounts are told, and the children
// nobody of whom reads it in the portal.
func tellFamilies(ctx context.Context, tx pgx.Tx, now time.Time, actor string, list []request) (guardians int, unreached []string, err error) {
	var ids []string
	for _, r := range list {
		ids = append(ids, r.student)
	}
	who, err := people.InformedCustodians(ctx, tx, command.Today(now), ids)
	if err != nil {
		return 0, nil, err
	}
	batch, told := notify.NewBatch(actor, now), map[string]bool{}
	for _, r := range list {
		var to []string
		reads := false
		for _, g := range who[r.student] {
			to, reads = append(to, g.UserID), reads || g.SignedIn
		}
		if !reads {
			unreached = append(unreached, r.student)
		}
		got, err := batch.Add(ctx, tx, notify.Notice{Kind: r.kind, SubjectKind: notify.SubjectStudent, SubjectID: r.student, Params: notify.Params{Until: r.until.Format(dayShown)}}, to...)
		if err != nil {
			return 0, nil, err
		}
		for _, u := range got {
			told[u] = true
		}
	}
	return len(told), unreached, batch.Close(ctx, tx)
}

// daily asks the families of the children who came since the first check, and sends the reminders that are due: after an outage the one that was missed, once.
func (s *Service) daily(ctx context.Context) error {
	now := s.clock.Now()
	today := command.Today(now)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		c, err := readCheck(ctx, tx)
		if err != nil || c.id == "" {
			return err
		}
		list, err := s.askNew(ctx, tx, now, c)
		if err != nil {
			return err
		}
		all, err := open(ctx, tx, today, c.remindDays)
		if err != nil {
			return err
		}
		var due []string
		for _, o := range all {
			if o.Due {
				due, list = append(due, o.Student), append(list, request{o.Student, KindReminder, o.Deadline})
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE family_form_asks SET last_reminder = $2::date, reminded_at = $3 WHERE student_id = ANY($1::uuid[])`, due, command.ISO(today), now); err != nil {
			return err
		}
		if len(list) > 0 {
			if _, _, err := tellFamilies(ctx, tx, now, "", list); err != nil {
				return err
			}
			if err := announce(ctx, tx, now, ""); err != nil {
				return err
			}
		}
		return NextMorning(ctx, tx, now)
	})
}

// askNew asks for the children without a row, as soon as they have a guardian with custody.
func (s *Service) askNew(ctx context.Context, tx pgx.Tx, now time.Time, c check) ([]request, error) {
	today := command.Today(now)
	all, err := expected(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id FROM unnest($1::text[]) id WHERE NOT EXISTS (SELECT 1 FROM family_form_asks a WHERE a.student_id = id::uuid) ORDER BY id`, slices.Collect(maps.Keys(all)))
	if err != nil {
		return nil, err
	}
	fresh, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	who, err := people.InformedCustodians(ctx, tx, today, fresh)
	if err != nil {
		return nil, err
	}
	until := today.AddDate(0, 0, int(c.entryDays))
	if c.running() && c.deadline.After(until) {
		until = c.deadline
	}
	var ids []string
	var out []request
	for _, id := range fresh {
		if len(who[id]) > 0 {
			ids, out = append(ids, id), append(out, request{id, KindEntry, until})
		}
	}
	return out, ask(ctx, tx, now, "", until, ids)
}

// remindDays reads the days before the deadline, the earliest reminder first.
func remindDays(list []int32) ([]int32, error) {
	out := slices.Clone(list)
	slices.SortFunc(out, func(a, b int32) int { return int(b - a) })
	out = slices.Compact(out)
	if len(out) > 5 || slices.ContainsFunc(out, func(d int32) bool { return d < 0 || d > 60 }) {
		return nil, command.Invalid("remind_days")
	}
	return append([]int32{}, out...), nil
}

// SaveFamilyFormCheck starts, changes or ends the check. See the contract in family_form.proto.
func (s *Service) SaveFamilyFormCheck(ctx context.Context, req *corev1.SaveFamilyFormCheckRequest) (*corev1.SaveFamilyFormCheckResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	in, id := req.GetCheck(), ""
	if in.GetId() != "" {
		if id, err = canonical(in.GetId(), "check_id"); err != nil {
			return nil, err
		}
	}
	remind, err := remindDays(in.GetRemindDays())
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveFamilyFormCheckResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveFamilyFormCheck", out, func(tx pgx.Tx, now time.Time) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		was, err := readCheck(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case id == "" && was.running():
			return command.Refused("open")
		case id != "" && (id != was.id || !was.running()):
			return command.Missing("check")
		case id != "" && was.version != in.GetRowVersion():
			return command.Stale()
		}
		if id != "" && req.GetEnd() {
			return end(ctx, tx, now, p, was)
		}
		today := command.Today(now)
		deadline, ok := command.Day(in.GetDeadline())
		// One that runs keeps a deadline that is over.
		if !ok || !(deadline.After(today) || id != "" && deadline.Equal(was.deadline)) || deadline.After(today.AddDate(1, 0, 0)) {
			return command.Invalid("deadline")
		}
		if in.GetEntryDays() < 1 || in.GetEntryDays() > 90 {
			return command.Invalid("entry_days")
		}
		next := check{id: id, deadline: deadline, remindDays: remind, entryDays: in.GetEntryDays()}
		var list []request
		if id == "" {
			next.id = uuid.NewV7().String()
			if _, err := tx.Exec(ctx, `INSERT INTO family_form_checks (check_id, deadline, remind_days, entry_days, started_by, started_at) VALUES ($1::uuid, $2::date, $3::int[], $4, $5::uuid, $6)`,
				next.id, command.ISO(deadline), remind, next.entryDays, p.UserID, now); err != nil {
				return err
			}
			all, err := expected(ctx, tx, today)
			if err != nil {
				return err
			}
			ids := slices.Sorted(maps.Keys(all))
			if err := ask(ctx, tx, now, next.id, deadline, ids); err != nil {
				return err
			}
			for _, x := range ids {
				list = append(list, request{x, KindDue, deadline})
			}
			if err := NextMorning(ctx, tx, now); err != nil {
				return err
			}
		} else if list, err = change(ctx, tx, today, was, next); err != nil {
			return err
		}
		guardians, _, err := tellFamilies(ctx, tx, now, p.UserID, list)
		if err != nil {
			return err
		}
		out.Children, out.Guardians = int32(len(list)), int32(guardians)
		return audited(ctx, tx, now, p, was.says(), next.says())
	})
}

// change saves other dates; another deadline moves for everybody who was asked with the check, and whoever still owes an answer hears of it.
func change(ctx context.Context, tx pgx.Tx, today time.Time, was, next check) ([]request, error) {
	if _, err := tx.Exec(ctx, `UPDATE family_form_checks SET deadline = $2::date, remind_days = $3::int[], entry_days = $4, row_version = row_version + 1 WHERE check_id = $1::uuid`,
		next.id, command.ISO(next.deadline), next.remindDays, next.entryDays); err != nil || next.deadline.Equal(was.deadline) {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE family_form_asks SET deadline = $2::date WHERE check_id = $1::uuid AND asked_at IS NOT NULL`, next.id, command.ISO(next.deadline)); err != nil {
		return nil, err
	}
	all, err := open(ctx, tx, today, nil)
	var out []request
	for _, o := range all {
		if o.Check == next.id {
			out = append(out, request{o.Student, KindDue, next.deadline})
		}
	}
	return out, err
}

// end ends the check: nobody owes an answer to it any more. A family that came later still owes hers.
func end(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, c check) error {
	if _, err := tx.Exec(ctx, `UPDATE family_form_checks SET ended_at = $2, row_version = row_version + 1 WHERE check_id = $1::uuid`, c.id, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE family_form_asks SET asked_at = NULL, deadline = NULL WHERE check_id = $1::uuid`, c.id); err != nil {
		return err
	}
	return audited(ctx, tx, now, p, c.says(), "")
}

// GetFamilyFormCheck reads the check and who has not confirmed. See the contract in family_form.proto.
func (s *Service) GetFamilyFormCheck(ctx context.Context, _ *corev1.GetFamilyFormCheckRequest) (*corev1.GetFamilyFormCheckResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.GetFamilyFormCheckResponse{MayChange: p.Roles.Has(authz.RoleSchoolAdmin)}
	return out, s.run.Read(ctx, "reading the yearly check", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		c, err := readCheck(ctx, tx)
		if err != nil || c.id == "" {
			return err
		}
		out.Check = &corev1.FamilyFormCheck{Id: c.id, Deadline: command.WireDay(c.deadline), RemindDays: c.remindDays, EntryDays: c.entryDays, StartedAt: timestamppb.New(c.startedAt),
			StartedByName: c.startedBy, RowVersion: c.version}
		if c.endedAt != nil {
			out.Check.EndedAt = timestamppb.New(*c.endedAt)
		}
		all, err := open(ctx, tx, today, nil)
		if err != nil {
			return err
		}
		if c.running() {
			if out.Asked, out.Confirmed, err = counts(ctx, tx, today, c, all); err != nil {
				return err
			}
		}
		return s.rows(ctx, tx, today, p, all, out)
	})
}

// counts says how many children the check asks about who have not left, and how many of them are confirmed.
func counts(ctx context.Context, tx pgx.Tx, today time.Time, c check, all []owed) (asked, confirmed int32, err error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text FROM family_form_asks WHERE check_id = $1::uuid`, c.id)
	if err != nil {
		return 0, 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, 0, err
	}
	_, left, err := attending.At(ctx, tx, today)
	if err != nil {
		return 0, 0, err
	}
	for _, id := range ids {
		if _, gone := left[id]; !gone {
			asked++
		}
	}
	confirmed = asked
	for _, o := range all {
		if o.Check == c.id {
			confirmed--
		}
	}
	return asked, confirmed, nil
}

// rows fills in the children of the list with their class, site, level and guardians, and what the filter offers.
func (s *Service) rows(ctx context.Context, tx pgx.Tx, today time.Time, p session.Principal, all []owed, out *corev1.GetFamilyFormCheckResponse) error {
	own, err := people.OwnChildren(ctx, tx, today, p.UserID)
	if err != nil {
		return err
	}
	days, err := expected(ctx, tx, today)
	if err != nil {
		return err
	}
	of, ids := map[string]owed{}, []string{}
	for _, o := range all {
		if !own[o.Student] {
			of[o.Student], ids = o, append(ids, o.Student)
		}
	}
	maps.DeleteFunc(days, func(id string, _ time.Time) bool { _, ok := of[id]; return !ok })
	list, err := people.ListedOn(ctx, tx, days)
	if err != nil {
		return err
	}
	who, err := people.InformedCustodians(ctx, tx, today, ids)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, x := range list {
		o := of[x.ID]
		has[x.SiteID], has[x.LevelID] = true, true
		row := &corev1.FamilyFormOpen{StudentId: x.ID, FirstName: x.FirstName, LastName: x.LastName, ClassName: x.ClassName, SiteId: x.SiteID, LevelId: x.LevelID,
			AskedAt: timestamppb.New(o.Asked), Deadline: command.WireDay(o.Deadline), Entered: o.Check == ""}
		if o.Reminded != nil {
			row.RemindedAt = timestamppb.New(*o.Reminded)
		}
		for _, g := range who[x.ID] {
			row.Guardians = append(row.Guardians, &corev1.FamilyFormGuardian{UserId: g.UserID, Name: g.Name, SignedIn: g.SignedIn})
		}
		out.Open = append(out.Open, row)
	}
	sites, err := people.Sites(ctx, tx)
	if err != nil {
		return err
	}
	for _, x := range sites {
		if has[x.ID] {
			out.Sites = append(out.Sites, &corev1.FamilyFormPlace{Id: x.ID, Name: x.Name})
		}
	}
	levels, err := settings.ReadLevels(ctx, tx)
	for _, x := range levels {
		if has[x.ID] {
			out.Levels = append(out.Levels, &corev1.FamilyFormPlace{Id: x.ID, Name: x.Name})
		}
	}
	return err
}

// RemindFamilyForms reminds by hand. See the contract in family_form.proto.
func (s *Service) RemindFamilyForms(ctx context.Context, req *corev1.RemindFamilyFormsRequest) (*corev1.RemindFamilyFormsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range req.GetStudentIds() {
		if id, err = canonical(id, "student_ids"); err != nil {
			return nil, err
		}
		want[id] = true
	}
	if len(want) == 0 || len(want) > maxRemind {
		return nil, command.Invalid("student_ids")
	}
	out := &corev1.RemindFamilyFormsResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemindFamilyForms", out, func(tx pgx.Tx, now time.Time) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
		if err != nil {
			return err
		}
		all, err := open(ctx, tx, command.Today(now), nil)
		if err != nil {
			return err
		}
		var list []request
		var ids []string
		for _, o := range all {
			if want[o.Student] && !own[o.Student] {
				list, ids = append(list, request{o.Student, KindReminder, o.Deadline}), append(ids, o.Student)
			}
		}
		if len(list) == 0 {
			return nil
		}
		_, unreached, err := tellFamilies(ctx, tx, now, p.UserID, list)
		if err != nil {
			return err
		}
		out.Children, out.Unreached = int32(len(list)-len(unreached)), int32(len(unreached))
		if _, err := tx.Exec(ctx, `UPDATE family_form_asks SET reminded_at = $2 WHERE student_id = ANY($1::uuid[])`, ids, now); err != nil {
			return err
		}
		return announce(ctx, tx, now, "")
	})
}
