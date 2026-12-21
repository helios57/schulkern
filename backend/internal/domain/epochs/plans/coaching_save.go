package plans

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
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
}

// clock reads "HH:MM".
func hhmm(s string) bool {
	t, err := time.Parse("15:04", s)
	return err == nil && t.Format("15:04") == s
}

// draftOf checks the form of the appointment of a request: INVALID_ARGUMENT names the field.
func draftOf(in *epochsv1.CoachingAppointment) (draft, error) {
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
	first, ok := catalogDay(in.GetFirstDay())
	if !ok || int(first.Weekday()) != d.weekday {
		return bad("first_day")
	}
	d.first = first
	if in.GetLastDay() != nil {
		last, ok := catalogDay(in.GetLastDay())
		if !ok || last.Before(first) || (d.repeat == repeatOnce && !last.Equal(first)) {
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
	grid       gridCoaching
	names      map[string]string
	off        []span
}

// resolve checks the request against the data in the caller's transaction: the stored appointment, the students and the caller's
// right to change them, the grid and its settings (coaching_off), the window. The students' rows are locked, so two saves of
// the maximum run one after the other.
func (c *CoachingService) resolve(ctx context.Context, tx querier, now time.Time, p session.Principal, d draft) (resolved, error) {
	var r resolved
	if d.id != "" {
		found, err := loadAppts(ctx, tx, `a.appointment_id = $1::uuid`, true, d.id)
		if err != nil {
			return r, err
		}
		if len(found) == 0 {
			return r, status.Error(codes.NotFound, "appointment")
		}
		r.prev = found[0]
		for _, s := range r.prev.students {
			if err := c.mayChange(ctx, tx, now, p, s); err != nil {
				return r, err
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY student_id FOR UPDATE`, d.students)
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
	// The students' grid on the first day: one grid for all (a student not enrolled is not found).
	day := d.first.Format(time.DateOnly)
	rows, err = tx.Query(ctx, `
		SELECT student_grid_id(s.student_id, $2::date)::text, EXISTS (SELECT 1 FROM student_enrollments se WHERE se.student_id = s.student_id
		       AND se.active_period @> $3::date)
		FROM students s WHERE s.student_id = ANY($1::uuid[])`, d.students, day, catalog.Day(now).Format(time.DateOnly))
	if err != nil {
		return r, err
	}
	grids, enrolled := map[string]bool{}, true
	var grid string
	var in bool
	if _, err := pgx.ForEachRow(rows, []any{&grid, &in}, func() error { grids[grid], enrolled = true, enrolled && in; return nil }); err != nil {
		return r, err
	}
	if !enrolled {
		return r, status.Error(codes.NotFound, "student")
	}
	if len(grids) != 1 {
		return r, status.Error(codes.FailedPrecondition, "coaching_mixed_grids")
	}
	for g := range grids {
		grid = g
	}
	if r.grid, err = coachingOf(ctx, tx, grid); err != nil {
		return r, err
	}
	if !r.grid.enabled {
		return r, status.Error(codes.FailedPrecondition, "coaching_off")
	}
	next := &appt{id: d.id, grid: grid, weekday: d.weekday, window: d.window, starts: d.starts, ends: d.ends, repeat: d.repeat, first: d.first,
		note: d.note, students: d.students}
	if d.window != "" {
		var kind string
		var wd int
		err := tx.QueryRow(ctx, `SELECT weekday, kind, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI') FROM time_windows
			WHERE time_window_id = $1::uuid AND grid_id = $2::uuid`, d.window, grid).Scan(&wd, &kind, &next.starts, &next.ends)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && wd != d.weekday) {
			return r, status.Error(codes.InvalidArgument, "window_id")
		}
		if err != nil {
			return r, err
		}
		if kind == "FIXED" {
			return r, status.Error(codes.FailedPrecondition, "coaching_fixed_block")
		}
	}
	// The coach: a stored appointment keeps hers (the school admin may name another); a new one belongs to the coach of the first
	// student (a deputy acts for her, never as the coach), the school admin may name the coach.
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	switch {
	case r.prev != nil:
		next.coach = r.prev.coach
		if admin && d.coach != "" {
			next.coach = d.coach
		}
	case admin && d.coach != "":
		next.coach = d.coach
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
	} else if d.repeat == repeatOnce {
		next.last, next.lastSet = d.first, true
	} else if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT upper(period) - 1 FROM academic_years WHERE period @> $1::date), $1::date)`, day).Scan(&next.last); err != nil {
		return r, err
	}
	if r.off, err = holidays(ctx, tx); err != nil {
		return r, err
	}
	r.next = next
	return r, nil
}

// SaveCoachingAppointment enters or changes an appointment, once per idempotency key.
func (c *CoachingService) SaveCoachingAppointment(ctx context.Context, req *epochsv1.SaveCoachingAppointmentRequest) (*epochsv1.SaveCoachingAppointmentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	s := c.s
	d, err := draftOf(req.GetAppointment())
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
		err := func() error {
			tx, err := s.pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(ctx) }()
			r, err := c.resolve(ctx, tx, now, p, d)
			if err != nil {
				return err
			}
			out.Warnings, err = c.warningsOf(ctx, tx, r.next, r.grid, r.names, r.off)
			return err
		}()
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
		if out.Warnings, err = c.warningsOf(ctx, tx, r.next, r.grid, r.names, r.off); err != nil {
			return err
		}
		if len(out.Warnings) > 0 && reason == "" {
			return status.Error(codes.FailedPrecondition, "coaching_warnings")
		}
		if len(out.Warnings) == 0 {
			reason = ""
		}
		next := r.next
		next.version, next.reason = now.UnixMicro(), reason
		if err := c.store(ctx, tx, now, p, next, r.prev); err != nil {
			return err
		}
		if err := c.audited(ctx, tx, now, p, next, r.prev, reason); err != nil {
			return err
		}
		if err := c.tellStudents(ctx, tx, now, p, next, r.prev, r.grid); err != nil {
			return err
		}
		if err := c.changed(ctx, tx, now, next, r.prev); err != nil {
			return err
		}
		next.coachName = r.next.coachName
		out.Appointment = next.proto(true)
		return nil
	})
	if err != nil {
		return nil, s.done("saving an appointment", err)
	}
	return out, nil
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
	if _, err := tx.Exec(ctx, `
		INSERT INTO coaching_appointment_students (appointment_id, student_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, a.id, a.students); err != nil {
		return err
	}
	if prev == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM coaching_appointment_students WHERE appointment_id = $1::uuid AND NOT (student_id = ANY($2::uuid[]))`, a.id, a.students)
	return err
}

// audited writes one row per student concerned, the removed ones included: before and after as text.
func (c *CoachingService) audited(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a, prev *appt, reason string) error {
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
			before = prev.text()
		}
		if slices.Contains(a.students, s) {
			after = a.text()
		}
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

// DeleteCoachingAppointment removes an appointment with all its days, once per idempotency key.
func (c *CoachingService) DeleteCoachingAppointment(ctx context.Context, req *epochsv1.DeleteCoachingAppointmentRequest) (*epochsv1.DeleteCoachingAppointmentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	s := c.s
	if !isUUID(req.GetAppointmentId()) {
		return nil, status.Error(codes.InvalidArgument, "appointment_id")
	}
	out := &epochsv1.DeleteCoachingAppointmentResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "DeleteCoachingAppointment", out, func(tx pgx.Tx, now time.Time) error {
		found, err := loadAppts(ctx, tx, `a.appointment_id = $1::uuid`, true, req.GetAppointmentId())
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return status.Error(codes.NotFound, "appointment")
		}
		prev := found[0]
		for _, st := range prev.students {
			if err := c.mayChange(ctx, tx, now, p, st); err != nil {
				return err
			}
		}
		g, err := coachingOf(ctx, tx, prev.grid)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM coaching_appointments WHERE appointment_id = $1::uuid`, prev.id); err != nil {
			return err
		}
		gone := &appt{id: prev.id}
		if err := c.audited(ctx, tx, now, p, gone, prev, ""); err != nil {
			return err
		}
		if err := c.tellStudents(ctx, tx, now, p, gone, prev, g); err != nil {
			return err
		}
		return c.changed(ctx, tx, now, gone, prev)
	})
	if err != nil {
		return nil, s.done("removing an appointment", err)
	}
	return out, nil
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
