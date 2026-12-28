package plans

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// CoachingEventType is the live event of a changed appointment.
const CoachingEventType = "schulkern.epochs.v1.CoachingAppointmentChanged"

// CoachingAuditField is the field of the audit rows of an appointment.
const CoachingAuditField = "coaching"

// The longest note and reason.
const (
	maxCoachingNote   = 120
	maxCoachingReason = 500
)

// draft is the appointment of a request, checked for its form.
type draft struct {
	id, coach, window, starts, ends, repeat, note string
	students                                      []string
	weekday                                       int
	first                                         time.Time
	last                                          *time.Time
	// from is the day a change of a stored appointment begins (*ab*); with it first is worked out from the stored appointment.
	from *time.Time
}

// clock reads "HH:MM".
func hhmm(s string) bool {
	t, err := time.Parse("15:04", s)
	return err == nil && t.Format("15:04") == s
}

// draftOf checks the form of the appointment of a request: INVALID_ARGUMENT names the field. A change of a stored appointment
// begins on from, today when it is not set, so no call rewrites the weeks before.
func draftOf(in *epochsv1.CoachingAppointment, from *commonv1.LocalDate, today time.Time) (draft, error) {
	bad := func(field string) (draft, error) { return draft{}, status.Error(codes.InvalidArgument, field) }
	d := draft{id: in.GetId(), coach: in.GetCoachUserId(), window: in.GetWindowId(), starts: in.GetStartsAt(), ends: in.GetEndsAt(),
		repeat: repeatOf[in.GetRepeat()], note: in.GetNote(), weekday: int(in.GetWeekday())}
	if (d.id != "" && !isUUID(d.id)) || (d.coach != "" && !isUUID(d.coach)) {
		return bad("appointment_id")
	}
	if len(in.GetStudentIds()) == 0 {
		return bad("student_ids")
	}
	for _, s := range in.GetStudentIds() {
		if !isUUID(s) {
			return bad("student_ids")
		}
		if !slices.Contains(d.students, s) {
			d.students = append(d.students, s)
		}
	}
	if d.weekday < 1 || d.weekday > 5 {
		return bad("weekday")
	}
	if d.window != "" && !isUUID(d.window) {
		return bad("window_id")
	}
	switch {
	case d.window == "" && (!hhmm(d.starts) || !hhmm(d.ends) || d.starts >= d.ends):
		return bad("time")
	}
	if d.repeat == "" {
		return bad("repeat")
	}
	if d.id != "" && from == nil {
		d.from = &today
	} else if from != nil {
		// A change from a day on names the stored appointment, and its first day follows from that day.
		day, ok := catalogDay(from)
		if !ok || d.id == "" {
			return bad("from_day")
		}
		d.from = &day
	}
	first, ok := catalogDay(in.GetFirstDay())
	if (d.from == nil || d.repeat == repeatOnce) && (!ok || int(first.Weekday()) != d.weekday) {
		return bad("first_day")
	}
	d.first = first
	if in.GetLastDay() != nil {
		last, ok := catalogDay(in.GetLastDay())
		if !ok || (d.from == nil && (last.Before(first) || (d.repeat == repeatOnce && !last.Equal(first)))) {
			return bad("last_day")
		}
		d.last = &last
	}
	if utf8.RuneCountInString(d.note) > maxCoachingNote {
		return bad("note")
	}
	return d, nil
}

// catalogDay reads a calendar day; an unset or impossible one is not ok.
func catalogDay(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil {
		return time.Time{}, false
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return t, d.GetYear() >= 1900 && d.GetYear() <= 9999 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
}

// mayChange tells whether the caller changes the appointments of the student today: the school admin always, a teacher for the
// students she acts as coach for (her own coachees, or a coach she is the deputy of). Anyone else is PERMISSION_DENIED "student".
func (c *CoachingService) mayChange(ctx context.Context, db querier, now time.Time, p session.Principal, student string) error {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil
	}
	if p.Roles.Has(authz.RoleTeacher) {
		if ok, err := asCoach(ctx, db, now, student, p.UserID); err != nil || ok {
			return err
		}
	}
	return status.Error(codes.PermissionDenied, "student")
}

// resolved is an appointment of a request checked against the data: the new row, the stored one it replaces and the grid settings.
type resolved struct {
	next, prev *appt
	// split: the change begins after the stored appointment's first day, so the stored one ends the day before and next is a new row;
	// view is the stored one as the notices and the audit read it (from the day the change begins).
	split bool
	view  *appt
	// fewer: the change only takes students out (tail: from a day on, so the others keep the stored appointment untouched and the
	// students taken out get a copy of it that ends the day before).
	fewer, tail bool
	// keeps: the appointment itself stays as it is (grid, window, time, repetition, days, coach), only the note or the students change;
	// read before a tail takes the stored first day.
	keeps bool
	grid  gridCoaching
	names map[string]string
	off   []span
}

// resolve checks the request against the data in the caller's transaction: the stored appointment, the students and the caller's
// right to change them, the grid and its settings (coaching_off), the window. The students' rows are locked first, so two saves of
// the maximum run one after the other, and so do a save and a coach move.
func (c *CoachingService) resolve(ctx context.Context, tx execQuerier, now time.Time, p session.Principal, d draft) (resolved, error) {
	var r resolved
	if d.window != "" {
		// The grid, then its window, and both before any appointment: the order in which the settings remove a grid (its row, its
		// windows) and save the windows (they lock them, count their uses and write appointments). The window's kind and times stay until
		// the commit.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM time_grids WHERE time_grid_id = (SELECT grid_id FROM time_windows WHERE time_window_id = $1::uuid) FOR KEY SHARE`, d.window); err != nil {
			return r, err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM time_windows WHERE time_window_id = $1::uuid FOR SHARE`, d.window); err != nil {
			return r, err
		}
	}
	if d.id != "" {
		var err error
		if r.prev, err = lockAppointment(ctx, tx, d.id, d.students); err != nil {
			return r, err
		}
		for _, s := range r.prev.students {
			if err := c.mayChange(ctx, tx, now, p, s); err != nil {
				return r, err
			}
		}
		if err := r.fromDay(&d, now); err != nil {
			return r, err
		}
	} else if err := people.LockStudents(ctx, tx, d.students); err != nil {
		return r, err
	}
	// The coach is read after the lock: a coach move that ran meanwhile is seen.
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[])`, d.students)
	if err != nil {
		return r, err
	}
	r.names = map[string]string{}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { r.names[id] = name; return nil }); err != nil {
		return r, err
	}
	for _, s := range d.students {
		if _, ok := r.names[s]; !ok {
			return r, status.Error(codes.NotFound, "student")
		}
		if err := c.mayChange(ctx, tx, now, p, s); err != nil {
			return r, err
		}
	}
	if err := c.oneCoach(ctx, tx, now, p, r, d); err != nil {
		return r, err
	}
	if d.repeat == repeatOnce {
		d.last = &d.first
	}
	next := &appt{id: d.id, weekday: d.weekday, window: d.window, starts: d.starts, ends: d.ends, repeat: d.repeat, first: d.first,
		note: d.note, students: d.students}
	// The coach: a stored appointment keeps hers (the school admin may name another); a new one belongs to the coach of its students (a
	// deputy acts for her, never as the coach), the school admin may name the coach.
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	switch {
	case admin && d.coach != "":
		next.coach = d.coach
	case r.prev != nil:
		next.coach = r.prev.coach
	default:
		if err := tx.QueryRow(ctx, `SELECT coalesce(`+catalog.CoachSQL("$1::uuid", "$2::date")+`::text, $3)`, d.students[0], catalog.Day(now).Format(time.DateOnly), p.UserID).
			Scan(&next.coach); err != nil {
			return r, err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, next.coach).Scan(&next.coachName); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return r, status.Error(codes.InvalidArgument, "coach_user_id")
		}
		return r, err
	}
	next.last, next.lastSet = d.first, d.last != nil
	if d.last != nil {
		next.last = *d.last
	} else if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT upper(period) - 1 FROM released_years WHERE period @> $1::date), $1::date)`,
		d.first.Format(time.DateOnly)).Scan(&next.last); err != nil {
		return r, err
	}
	// Whether the appointment itself stays: a stored window keeps its times.
	base := r.base()
	same := base != nil && next.window == base.window
	if same && next.window != "" {
		next.starts, next.ends = base.starts, base.ends
	}
	same = same && next.sameTime(base)
	r.next = next
	r.fewer = same && next.note == base.note && len(next.students) < len(base.students) && len(r.joining()) == 0
	if r.fewer {
		// Students are only taken out: nothing of the others is checked, whatever became of their grid or its settings since.
		next.grid = base.grid
		if r.grid, err = coachingOf(ctx, tx, next.grid); err != nil {
			return r, err
		}
	} else if err := c.place(ctx, tx, now, &r); err != nil {
		return r, err
	}
	r.keeps = same && next.grid == base.grid
	if r.off, err = holidays(ctx, tx); err != nil {
		return r, err
	}
	switch {
	case r.split && r.fewer:
		r.tail, next.id, next.first = true, r.prev.id, r.prev.first
	case r.split:
		next.id = ""
	}
	return r, nil
}

// joining are the students the change adds to the stored appointment; all of them for a new one.
func (r resolved) joining() []string {
	if r.prev == nil {
		return r.next.students
	}
	return slices.DeleteFunc(slices.Clone(r.next.students), func(s string) bool { return slices.Contains(r.prev.students, s) })
}

// oneCoach refuses to enter a group, or to add to one, students who have different coaches (a deputy with coachees of her own and of the
// coach she stands in for): an appointment has one coach, and her successor could not change it. The school admin may.
func (c *CoachingService) oneCoach(ctx context.Context, tx querier, now time.Time, p session.Principal, r resolved, d draft) error {
	r.next = &appt{students: d.students}
	if p.Roles.Has(authz.RoleSchoolAdmin) || len(r.joining()) == 0 {
		return nil
	}
	var coaches int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT `+catalog.CoachSQL("s.student_id", "$2::date")+`)::integer FROM students s WHERE s.student_id = ANY($1::uuid[])`,
		d.students, catalog.Day(now).Format(time.DateOnly)).Scan(&coaches); err != nil {
		return err
	}
	if coaches > 1 {
		return status.Error(codes.InvalidArgument, "coaching_mixed_coaches")
	}
	return nil
}

// place finds the grid of the students on the first day (one for all; a student not enrolled is not found), whose Coaching-Termine must
// be on, and the times of the window, which must be one of that grid and weekday and no fixed block.
func (c *CoachingService) place(ctx context.Context, tx querier, now time.Time, r *resolved) error {
	next := r.next
	rows, err := tx.Query(ctx, `
		SELECT student_week_grid_id(s.student_id, $2::date)::text, EXISTS (SELECT 1 FROM student_enrollments se WHERE se.student_id = s.student_id
		       AND se.active_period @> $3::date)
		FROM students s WHERE s.student_id = ANY($1::uuid[])`, next.students, next.first.Format(time.DateOnly), catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return err
	}
	grids, enrolled := map[string]bool{}, true
	var in bool
	if _, err := pgx.ForEachRow(rows, []any{&next.grid, &in}, func() error { grids[next.grid], enrolled = true, enrolled && in; return nil }); err != nil {
		return err
	}
	if !enrolled {
		return status.Error(codes.NotFound, "student")
	}
	if len(grids) != 1 {
		return status.Error(codes.InvalidArgument, "coaching_mixed_grids")
	}
	if r.grid, err = coachingOf(ctx, tx, next.grid); err != nil {
		return err
	}
	if !r.grid.enabled {
		return status.Error(codes.FailedPrecondition, "coaching_off")
	}
	if next.window == "" {
		return nil
	}
	var kind string
	var wd int
	err = tx.QueryRow(ctx, `SELECT weekday, kind, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI') FROM time_windows
		WHERE time_window_id = $1::uuid AND grid_id = $2::uuid`, next.window, next.grid).Scan(&wd, &kind, &next.starts, &next.ends)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && wd != next.weekday) {
		return status.Error(codes.InvalidArgument, "window_id")
	}
	if err != nil {
		return err
	}
	if kind == "FIXED" {
		return status.Error(codes.FailedPrecondition, "coaching_fixed_block")
	}
	return nil
}

// before is the stored appointment as the notices and the audit read it: from the day a change begins; for a student left out of a
// group from a day on, the stored one with the day she leaves on.
func (r resolved) before() *appt {
	switch {
	case r.tail:
		b := *r.prev
		b.leaves = r.view.first
		return &b
	case r.split:
		return r.view
	}
	return r.prev
}

// fromDay works out the first day of a change from a day on: the first day of the new weekday on or after the day; an appointment that
// has not begun keeps its first week, in which the new weekday may lie before the stored one. It keeps the rhythm of a stored
// appointment every second week when weekday and repetition stay, and decides whether the stored appointment is split (the change
// begins after its first day). INVALID_ARGUMENT "from_day": a day before the Monday of the current week, after the stored last day or
// after the day of a one-off; "first_day": a one-off whose own date is not on its weekday or lies before the day the change begins.
func (r *resolved) fromDay(d *draft, now time.Time) error {
	prev, from := r.prev, *d.from
	if from.Before(weekOf(catalog.Day(now))) || from.After(prev.last) || (prev.repeat == repeatOnce && from.After(prev.first)) {
		return status.Error(codes.InvalidArgument, "from_day")
	}
	lower := laterDay(from, weekOf(prev.first))
	switch {
	case d.repeat == repeatOnce:
		// A one-off names its own date (it may move), on its weekday and not before the day the change begins.
		if int(d.first.Weekday()) != d.weekday || d.first.Before(from) {
			return status.Error(codes.InvalidArgument, "first_day")
		}
	case prev.repeat == repeatBiweekly && d.repeat == repeatBiweekly && d.weekday == prev.weekday:
		d.first = prev.occurrenceOnOrAfter(lower)
	default:
		d.first = occurrenceOnOrAfter(lower, d.weekday)
	}
	if d.last != nil && d.last.Before(d.first) {
		return status.Error(codes.InvalidArgument, "last_day")
	}
	r.split = from.After(prev.first)
	if r.split {
		r.view = prev.from(from)
	}
	return nil
}

// base is the stored appointment as it goes on from the day the change begins; nil for a new one.
func (r resolved) base() *appt {
	if r.split {
		return r.view
	}
	return r.prev
}

// warnings lists the warnings the change creates (ask), and all there are about its students. Where the appointment itself stays, only the students who join are checked, each for
// herself: what concerns the appointment (its window, its days, the coach's own offerings) and the others was answered when it was
// entered, and a note or a student taken out creates none.
func (c *CoachingService) warnings(ctx context.Context, tx querier, r resolved) (ask, all []*epochsv1.CoachingWarning, err error) {
	if !r.keeps {
		all, err = c.warningsOf(ctx, tx, r.next, r.grid, r.names, r.off)
		return all, all, err
	}
	a := *r.next
	if a.students = r.joining(); len(a.students) == 0 {
		return nil, nil, nil
	}
	all, err = c.warningsOf(ctx, tx, &a, r.grid, r.names, r.off)
	return slices.DeleteFunc(slices.Clone(all), func(w *epochsv1.CoachingWarning) bool { return w.StudentId == "" }), all, err
}

// exceptions are the students for whom the saved appointment is an exception. Where the appointment itself stays, everybody keeps what she had, and
// one who joins gets what is about her; what is about the appointment was answered with its own reason. fresh are those this save makes.
func (r resolved) exceptions(all []*epochsv1.CoachingWarning, reason string) (now, fresh map[string]exception) {
	if !r.keeps {
		now = exceptionsOf(all, r.next.students, reason)
		return now, now
	}
	if reason == "" {
		reason = r.prev.reason
	}
	if reason != "" {
		fresh = exceptionsOf(all, r.joining(), reason)
	}
	now = map[string]exception{}
	for _, s := range r.next.students {
		if x, ok := r.prev.exceptions[s]; ok {
			now[s] = x
		}
	}
	maps.Copy(now, fresh)
	return now, fresh
}

// weekOf is the Monday of the week of a day: a change from a day on never reaches before the current week.
func weekOf(day time.Time) time.Time {
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

// occurrenceOnOrAfter is the first day of the weekday (1 Monday to 5 Friday) on or after the day.
func occurrenceOnOrAfter(day time.Time, weekday int) time.Time {
	return day.AddDate(0, 0, (weekday-int(day.Weekday())+7)%7)
}

// occurrenceOnOrAfter is the first day of the stored appointment on or after the day, in its rhythm (a one-off has its day only).
func (a *appt) occurrenceOnOrAfter(day time.Time) time.Time {
	step := 7
	if a.repeat == repeatBiweekly {
		step = 14
	}
	d := a.first
	for d.Before(day) && step > 0 && a.repeat != repeatOnce {
		d = d.AddDate(0, 0, step)
	}
	return d
}

// over tells whether the appointment has no day on or after the day.
func (a *appt) over(day time.Time) bool {
	next := a.occurrenceOnOrAfter(day)
	return next.Before(day) || next.After(a.last)
}

// from is the appointment as it goes on from a day: the same appointment whose first day is its first occurrence on or after the day
// (the stored one is not changed).
func (a *appt) from(day time.Time) *appt {
	v := *a
	v.first = a.occurrenceOnOrAfter(laterDay(day, a.first))
	return &v
}

// SaveCoachingAppointment enters or changes an appointment, once per idempotency key.
func (c *CoachingService) SaveCoachingAppointment(ctx context.Context, req *epochsv1.SaveCoachingAppointmentRequest) (*epochsv1.SaveCoachingAppointmentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	s := c.s
	d, err := draftOf(req.GetAppointment(), req.GetFromDay(), catalog.Day(s.clock.Now()))
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > maxCoachingReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	out := &epochsv1.SaveCoachingAppointmentResponse{}
	if req.GetCheckOnly() {
		now := s.clock.Now()
		err := catalog.Retried(func() error {
			tx, err := s.pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(ctx) }()
			r, err := c.resolve(ctx, tx, now, p, d)
			if err != nil {
				return err
			}
			if err := c.endStored(ctx, tx, now, r); err != nil {
				return err
			}
			out.Warnings, _, err = c.warnings(ctx, tx, r)
			return err
		})
		if err != nil {
			return nil, s.done("checking an appointment", err)
		}
		return out, nil
	}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveCoachingAppointment", out, func(tx pgx.Tx, now time.Time) error {
		r, err := c.resolve(ctx, tx, now, p, d)
		if err != nil {
			return err
		}
		// A split ends the stored appointment first, so the checks count the weeks as they will be.
		if err := c.endStored(ctx, tx, now, r); err != nil {
			return err
		}
		ask, all, err := c.warnings(ctx, tx, r)
		if err != nil {
			return err
		}
		out.Warnings = ask
		if reason == "" && slices.ContainsFunc(ask, func(w *epochsv1.CoachingWarning) bool { return !w.Hint }) {
			return status.Error(codes.FailedPrecondition, "coaching_warnings")
		}
		next := r.next
		var fresh map[string]exception
		next.version, next.colour = now.UnixMicro(), r.grid.colour
		next.exceptions, fresh = r.exceptions(all, reason)
		for _, s := range next.students {
			// The row keeps one reason, for the binary before.
			if x, ok := next.exceptions[s]; ok && next.reason == "" {
				next.reason = x.reason
			}
		}
		if r.keeps && r.prev.reason != "" {
			// An appointment that stays as it is keeps the reason it was entered with.
			next.reason = r.prev.reason
		}
		before := r.before()
		if r.tail {
			leavers := slices.DeleteFunc(slices.Clone(r.prev.students), func(x string) bool { return slices.Contains(next.students, x) })
			if _, err := splitOff(ctx, tx, now, r.prev, leavers, r.view.first); err != nil {
				return err
			}
		}
		if err := c.store(ctx, tx, now, p, next, splitPrev(r)); err != nil {
			return err
		}
		if err := c.audited(ctx, tx, now, p, next, before, fresh); err != nil {
			return err
		}
		if err := c.tellStudents(ctx, tx, now, p, next, before, r.grid); err != nil {
			return err
		}
		if err := c.changed(ctx, tx, now, next, r.prev); err != nil {
			return err
		}
		if err := standIns(ctx, tx, now, p, covers.SettleDays); err != nil {
			return err
		}
		for _, s := range next.students {
			next.names = append(next.names, r.names[s])
		}
		out.Appointment = next.proto(true)
		return nil
	})
	if err != nil {
		return nil, s.done("saving an appointment", err)
	}
	return out, nil
}

// splitPrev is the stored appointment a save replaces in place: none for a split, whose changed appointment is a new row.
func splitPrev(r resolved) *appt {
	if r.split && !r.tail {
		return nil
	}
	return r.prev
}

// endStored ends a stored appointment the change splits on the day before the change (its first day stays, so does its students).
func (c *CoachingService) endStored(ctx context.Context, tx pgx.Tx, now time.Time, r resolved) error {
	if !r.split || r.tail {
		return nil
	}
	return endAppointment(ctx, tx, now, r.prev, r.view.first)
}

// splitOff copies a stored appointment for the students that left it from a day on: the copy ends the day before, so they keep the
// days before (the stored one goes on for the others, unchanged). It returns the ID of the copy.
func splitOff(ctx context.Context, tx execQuerier, now time.Time, stored *appt, leavers []string, from time.Time) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, window_id, starts_at, ends_at, repeat, first_day, last_day, note,
		       override_reason, created_by, updated_at, row_version)
		SELECT coach_user_id, grid_id, weekday, window_id, starts_at, ends_at, repeat, first_day, $2, note, override_reason, created_by, $3, $4
		FROM coaching_appointments WHERE appointment_id = $1::uuid RETURNING appointment_id::text`,
		stored.id, from.AddDate(0, 0, -1), now, now.UnixMicro()).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO coaching_appointment_students (appointment_id, student_id, override_reason, override_codes)
		SELECT $1::uuid, student_id, override_reason, override_codes FROM coaching_appointment_students WHERE appointment_id = $3::uuid AND student_id = ANY($2::uuid[])`,
		id, leavers, stored.id)
	return id, err
}

// execQuerier is the part of a transaction the appointment writes need: the follow-up of a coach move gets one from core.
type execQuerier interface {
	querier
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// endAppointment ends the appointment on the day before a day (which is after its first day), never later than it ended already.
func endAppointment(ctx context.Context, tx execQuerier, now time.Time, a *appt, from time.Time) error {
	last := from.AddDate(0, 0, -1)
	if last.After(a.last) {
		last = a.last
	}
	_, err := tx.Exec(ctx, `UPDATE coaching_appointments SET last_day = $2, updated_at = $3, row_version = $4 WHERE appointment_id = $1::uuid`,
		a.id, last, now, now.UnixMicro())
	return err
}

// store writes the appointment and its students: a new row, or the stored one changed in place.
func (c *CoachingService) store(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a, prev *appt) error {
	var window, starts, ends *string
	if a.window != "" {
		window = &a.window
	} else {
		starts, ends = &a.starts, &a.ends
	}
	var last *time.Time
	if a.lastSet {
		last = &a.last
	}
	reason := &a.reason
	if a.reason == "" {
		reason = nil
	}
	if prev == nil {
		err := tx.QueryRow(ctx, `
			INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, window_id, starts_at, ends_at, repeat, first_day, last_day, note,
			       override_reason, created_by, updated_by, updated_at, row_version)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5::time, $6::time, $7, $8, $9, $10, $11, $12::uuid, $12::uuid, $13, $14)
			RETURNING appointment_id::text`,
			a.coach, a.grid, a.weekday, window, starts, ends, a.repeat, a.first, last, a.note, reason, p.UserID, now, a.version).Scan(&a.id)
		if err != nil {
			return err
		}
	} else {
		a.id = prev.id
		if _, err := tx.Exec(ctx, `
			UPDATE coaching_appointments SET coach_user_id = $2::uuid, grid_id = $3::uuid, weekday = $4, window_id = $5::uuid, starts_at = $6::time,
			       ends_at = $7::time, repeat = $8, first_day = $9, last_day = $10, note = $11, override_reason = $12, updated_by = $13::uuid,
			       updated_at = $14, row_version = $15
			WHERE appointment_id = $1::uuid`,
			a.id, a.coach, a.grid, a.weekday, window, starts, ends, a.repeat, a.first, last, a.note, reason, p.UserID, now, a.version); err != nil {
			return err
		}
	}
	// The new students first: the appointment goes with its last student row (migration 0154).
	for _, s := range a.students {
		x := a.exceptions[s]
		if _, err := tx.Exec(ctx, `
			INSERT INTO coaching_appointment_students (appointment_id, student_id, override_reason, override_codes)
			VALUES ($1::uuid, $2::uuid, nullif($3, ''), coalesce($4::text[], '{}'))
			ON CONFLICT (appointment_id, student_id) DO UPDATE SET override_reason = EXCLUDED.override_reason, override_codes = EXCLUDED.override_codes`,
			a.id, s, x.reason, x.codes); err != nil {
			return err
		}
	}
	if prev == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid AND NOT (student_id = ANY($2::uuid[]))`, a.id, a.students)
	return err
}

// audited writes one row per student concerned, the removed ones included: before and after as text. A student whose appointment stays
// as it was (another one joins or leaves the group) gets none. A reason stands with those the change makes an exception.
func (c *CoachingService) audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a, prev *appt, fresh map[string]exception) error {
	all := slices.Clone(a.students)
	if prev != nil {
		for _, s := range prev.students {
			if !slices.Contains(all, s) {
				all = append(all, s)
			}
		}
	}
	for _, s := range all {
		var before, after string
		if prev != nil && slices.Contains(prev.students, s) {
			if slices.Contains(a.students, s) && a.sameTime(prev) && a.note == prev.note {
				continue
			}
			view := *prev
			if !prev.leaves.IsZero() && !slices.Contains(a.students, s) {
				view.first = prev.leaves // taken out of a group: from the day she leaves on, like a removal
			}
			before = view.text()
		}
		if slices.Contains(a.students, s) {
			after = a.text()
		}
		reason := fresh[s].reason
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.CoachingChanged,
			SubjectKind: audit.KindStudent, SubjectID: s, RelatedID: a.id, Field: CoachingAuditField, Before: before, After: after,
			Reason: reason, Override: reason != ""}); err != nil {
			return err
		}
	}
	return nil
}

// text is the appointment as an audit row shows it: "2 11:00-12:00 WEEKLY 2026-10-20..2026-12-18 note".
func (a *appt) text() string {
	last := a.last.Format(time.DateOnly)
	if !a.lastSet {
		last = ""
	}
	return strings.TrimSpace(string(rune('0'+a.weekday)) + " " + a.starts + "-" + a.ends + " " + a.repeat + " " + a.first.Format(time.DateOnly) + ".." + last + " " + a.note)
}

// DeleteCoachingAppointment removes an appointment from a day on (today when none is named), once per idempotency key.
func (c *CoachingService) DeleteCoachingAppointment(ctx context.Context, req *epochsv1.DeleteCoachingAppointmentRequest) (*epochsv1.DeleteCoachingAppointmentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	s := c.s
	if !isUUID(req.GetAppointmentId()) {
		return nil, status.Error(codes.InvalidArgument, "appointment_id")
	}
	from := catalog.Day(s.clock.Now())
	if req.GetFromDay() != nil {
		var ok bool
		if from, ok = catalogDay(req.GetFromDay()); !ok {
			return nil, status.Error(codes.InvalidArgument, "from_day")
		}
	}
	out := &epochsv1.DeleteCoachingAppointmentResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "DeleteCoachingAppointment", out, func(tx pgx.Tx, now time.Time) error {
		prev, err := lockAppointment(ctx, tx, req.GetAppointmentId(), nil)
		if err != nil {
			return err
		}
		for _, st := range prev.students {
			if err := c.mayChange(ctx, tx, now, p, st); err != nil {
				return err
			}
		}
		g, err := coachingOf(ctx, tx, prev.grid)
		if err != nil {
			return err
		}
		// From a day on: an appointment that began before the day ends the day before (a one-off goes whole). A day with no day of
		// the appointment on or after it would remove nothing and is refused.
		view := prev
		if from.Before(weekOf(catalog.Day(now))) || prev.over(from) {
			return status.Error(codes.InvalidArgument, "from_day")
		}
		if prev.repeat != repeatOnce && from.After(prev.first) {
			view = prev.from(from)
			if err := endAppointment(ctx, tx, now, prev, view.first); err != nil {
				return err
			}
		} else {
			if err := standIns(ctx, tx, now, p, func(ctx context.Context, db catalog.DB, now time.Time, b *notify.Batch) error {
				return covers.EndCoaching(ctx, db, now, b, prev.id)
			}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM coaching_appointments WHERE appointment_id = $1::uuid`, prev.id); err != nil {
				return err
			}
		}
		gone := &appt{id: prev.id}
		if err := c.audited(ctx, tx, now, p, gone, view, nil); err != nil {
			return err
		}
		if err := c.tellStudents(ctx, tx, now, p, gone, view, g); err != nil {
			return err
		}
		if err := standIns(ctx, tx, now, p, covers.SettleDays); err != nil {
			return err
		}
		return c.changed(ctx, tx, now, gone, prev)
	})
	if err != nil {
		return nil, s.done("removing an appointment", err)
	}
	return out, nil
}

// standIns tells whoever stands in for a coaching on a day that it changed (covers).
func standIns(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, settle func(context.Context, catalog.DB, time.Time, *notify.Batch) error) error {
	b := notify.NewBatch(p.UserID, now)
	if err := settle(ctx, tx, now, b); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// changed sends the live event of an appointment (its ID only) to the coach, the circle of every student concerned, the office
// and the teachers, who read the appointments (a payload safe for all its scopes).
func (c *CoachingService) changed(ctx context.Context, tx pgx.Tx, now time.Time, a, prev *appt) error {
	scopes := []string{events.ScopeOffice, events.ScopeTeachers, events.UserScope(a.coach)}
	all := slices.Clone(a.students)
	if prev != nil {
		all = append(all, prev.students...)
		scopes = append(scopes, events.UserScope(prev.coach))
	}
	for _, s := range all {
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), s)
		if err != nil {
			return err
		}
		for _, u := range circle {
			if sc := events.UserScope(u); !slices.Contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
	}
	payload, _ := proto.Marshal(&epochsv1.CoachingAppointmentChanged{AppointmentId: a.id})
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: CoachingEventType, EntityID: a.id, RowVersion: now.UnixMicro(), Payload: payload})
}
