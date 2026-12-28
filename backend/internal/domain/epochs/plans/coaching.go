package plans

// The coaching appointments of a coach for her coachees (slice 2F.9d; REQ-CUST-ACAD-054; UJ-16.S56, E46, E47, UJ-15.S49, E36;
// ADR-23, ADR-27; DATA-MODEL §4): CoachingService. This file holds the appointment as the service reads it, the read rules and
// ListCoachingAppointments; coaching_save.go the changes, coaching_check.go the warnings and coaching_notice.go the notices.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// CoachingService implements epochs.v1 CoachingService on the planner's database, clock and command store.
type CoachingService struct {
	epochsv1.UnimplementedCoachingServiceServer
	s *Service
}

// The stored repetitions (coaching_appointments.repeat).
const (
	repeatWeekly   = "WEEKLY"
	repeatBiweekly = "BIWEEKLY"
	repeatOnce     = "ONCE"
)

var repeatOf = map[epochsv1.CoachingRepeat]string{
	epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY:   repeatWeekly,
	epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY: repeatBiweekly,
	epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE:     repeatOnce,
}

var repeatEnum = map[string]epochsv1.CoachingRepeat{
	repeatWeekly:   epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY,
	repeatBiweekly: epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY,
	repeatOnce:     epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE,
}

// appt is a stored appointment with its students; last is resolved (the last day of the school year when none is stored).
type appt struct {
	id, coach, coachName, grid, window string
	weekday                            int
	starts, ends                       string
	repeat                             string
	first, last                        time.Time
	lastSet                            bool
	note, reason                       string
	version                            int64
	students, names                    []string
	// exceptions are the students of *Ausnahme*, by ID; colour is that of the cards of the grid.
	exceptions map[string]exception
	colour     int32
	// leaves is, on a copy read by the notices, the day students left out of a group stop having it.
	leaves time.Time
}

// exception is why an appointment was saved over warnings about a student: their codes (none for one from before the codes were kept) and the
// reason given.
type exception struct {
	codes  []string
	reason string
}

const apptSelect = `
	SELECT a.appointment_id::text, a.coach_user_id::text, u.first_name || ' ' || u.last_name, a.grid_id::text, a.weekday,
	       coalesce(a.window_id::text, ''), coalesce(to_char(coalesce(a.starts_at, w.starts_at), 'HH24:MI'), ''),
	       coalesce(to_char(coalesce(a.ends_at, w.ends_at), 'HH24:MI'), ''), a.repeat, a.first_day, a.last_day,
	       coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM released_years y WHERE y.period @> a.first_day), a.first_day),
	       a.note, coalesce(a.override_reason, ''), a.row_version,
	       coalesce((SELECT g.colour FROM coaching_grid_settings g WHERE g.grid_id = a.grid_id), 0)::integer
	FROM coaching_appointments a JOIN users u ON u.user_id = a.coach_user_id
	LEFT JOIN time_windows w ON w.time_window_id = a.window_id `

// loadAppts reads the appointments that match the condition (SQL over a), with their students, by weekday, start and first day.
// A lock reads them FOR UPDATE.
func loadAppts(ctx context.Context, db querier, where string, lock bool, args ...any) ([]*appt, error) {
	q := apptSelect + `WHERE ` + where + ` ORDER BY a.weekday, coalesce(a.starts_at, w.starts_at), a.first_day, a.appointment_id`
	if lock {
		q += ` FOR UPDATE OF a`
	}
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*appt, error) {
		var a appt
		var stored *time.Time
		err := r.Scan(&a.id, &a.coach, &a.coachName, &a.grid, &a.weekday, &a.window, &a.starts, &a.ends, &a.repeat, &a.first, &stored,
			&a.last, &a.note, &a.reason, &a.version, &a.colour)
		a.lastSet = stored != nil
		return &a, err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	ids := make([]string, len(list))
	for i, a := range list {
		ids[i] = a.id
	}
	rows, err = db.Query(ctx, `
		SELECT s.appointment_id::text, s.student_id::text, st.first_name || ' ' || st.last_name, coalesce(s.override_reason, ''), s.override_codes
		FROM coaching_appointment_students s JOIN students st ON st.student_id = s.student_id
		WHERE s.appointment_id = ANY($1::uuid[]) ORDER BY st.last_name, st.first_name, st.student_id`, ids)
	if err != nil {
		return nil, err
	}
	type member struct {
		appt, student, name string
		exception
	}
	members, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m member, err error) {
		err = r.Scan(&m.appt, &m.student, &m.name, &m.reason, &m.codes)
		return
	})
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		for _, a := range list {
			if a.id == m.appt {
				a.students, a.names = append(a.students, m.student), append(a.names, m.name)
				if m.reason != "" {
					if a.exceptions == nil {
						a.exceptions = map[string]exception{}
					}
					a.exceptions[m.student] = m.exception
				}
			}
		}
	}
	return list, nil
}

// proto is the appointment on the wire; the exceptions with their reasons are read by the coach and the school admin only.
func (a *appt) proto(withReason bool) *epochsv1.CoachingAppointment {
	out := &epochsv1.CoachingAppointment{
		Id: a.id, CoachUserId: a.coach, CoachName: a.coachName, GridId: a.grid, Weekday: int32(a.weekday), WindowId: a.window,
		StartsAt: a.starts, EndsAt: a.ends, Repeat: repeatEnum[a.repeat], FirstDay: catalog.DateProto(a.first),
		LastDay: catalog.DateProto(a.last), Note: a.note, StudentIds: a.students, StudentNames: a.names, RowVersion: a.version, Colour: a.colour,
	}
	if withReason {
		for i, s := range a.students {
			if x, ok := a.exceptions[s]; ok {
				out.Exceptions = append(out.Exceptions, &epochsv1.CoachingException{StudentId: s, StudentName: a.names[i], Codes: x.codes, Reason: x.reason})
			}
		}
		out.OverrideReason = firstReason(out)
	}
	return out
}

func firstReason(a *epochsv1.CoachingAppointment) string {
	if len(a.Exceptions) == 0 {
		return ""
	}
	return a.Exceptions[0].Reason
}

// span is a first and last day, both inclusive.
type span struct{ first, last time.Time }

// holidays lists the school holidays of every school year.
func holidays(ctx context.Context, db querier) ([]span, error) {
	rows, err := db.Query(ctx, `SELECT first_day, last_day FROM school_holidays ORDER BY first_day`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s span, err error) {
		err = r.Scan(&s.first, &s.last)
		return
	})
}

// days are the days the appointment takes place on: its weekday from the first day, every week or every second week, to the last
// day, without the days of a school holiday (they are not shown, REQ-CUST-ACAD-054).
func (a *appt) days(off []span) []time.Time {
	step := 7
	switch a.repeat {
	case repeatBiweekly:
		step = 14
	case repeatOnce:
		step = 1 << 20
	}
	var out []time.Time
	for d := a.first; !d.After(a.last) && len(out) < 400; d = d.AddDate(0, 0, step) {
		if !slices.ContainsFunc(off, func(s span) bool { return !d.Before(s.first) && !d.After(s.last) }) {
			out = append(out, d)
		}
	}
	return out
}

// takesPlaceIn tells whether the appointment has a day in the epoch that is no school holiday: one whose days all fall in
// holidays is not listed, drawn or printed.
func (a *appt) takesPlaceIn(off []span, e catalog.Epoch) bool {
	return slices.ContainsFunc(a.days(off), func(d time.Time) bool { return !d.Before(e.First) && !d.After(e.Last) })
}

// endsIn tells whether the appointment ends while the epoch runs: without its last day it would have a further day in the epoch.
func (a *appt) endsIn(off []span, e catalog.Epoch) bool {
	if a.repeat == repeatOnce || !a.last.Before(e.Last) {
		return false
	}
	on := *a
	on.last = e.Last
	return slices.ContainsFunc(on.days(off), func(d time.Time) bool { return d.After(a.last) })
}

// within are the days that lie in a span.
func within(days []time.Time, s span) []time.Time {
	return slices.DeleteFunc(slices.Clone(days), func(d time.Time) bool { return d.Before(s.first) || d.After(s.last) })
}

// timesOverlap tells whether two times of one day overlap: each starts before the other ends (touching ends do not).
func timesOverlap(s1, e1, s2, e2 string) bool {
	return s1 != "" && s2 != "" && s1 < e2 && s2 < e1
}

// reads names the student whose appointments the caller reads: herself, a child of a guardian with custody or the academic view
// (not information only), every student for the office, and a student enrolled today for every teacher and the school admin
// (ADR-27, every teacher reads every student's school data). Anyone else is PERMISSION_DENIED "student".
func (c *CoachingService) reads(ctx context.Context, db querier, now time.Time, p session.Principal, requested string) (string, error) {
	if requested != "" && !isUUID(requested) {
		return "", status.Error(codes.InvalidArgument, "student_id")
	}
	var own string
	err := db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&own)
	if err != nil && err != pgx.ErrNoRows {
		return "", err
	}
	if own != "" && (requested == "" || requested == own) {
		return own, nil
	}
	denied := status.Error(codes.PermissionDenied, "student")
	if requested == "" || own != "" {
		return "", denied
	}
	rel, err := people.Relations(ctx, db, catalog.Day(now), p.UserID)
	if err != nil {
		return "", err
	}
	if rel.WhereaboutsWithheld(requested) {
		return "", denied
	}
	if p.Roles.Has(authz.RoleGuardian) && rel.GuardianOf(requested) {
		if rel.ActsFor(requested) {
			return requested, nil
		}
		return "", denied
	}
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, requested).Scan(&exists); err != nil || !exists {
		return "", denied
	}
	if p.Roles&authz.Office != 0 {
		return requested, nil
	}
	if ok, err := teacherReads(ctx, db, now, p, requested); err != nil || ok {
		return requested, err
	}
	return "", denied
}

// ListCoachingAppointments lists the appointments of one student or one coach that meet an epoch.
func (c *CoachingService) ListCoachingAppointments(ctx context.Context, req *epochsv1.ListCoachingAppointmentsRequest) (*epochsv1.ListCoachingAppointmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	s := c.s
	now := s.clock.Now()
	coach := req.GetCoachUserId()
	if coach != "" && (!isUUID(coach) || req.GetStudentId() != "") {
		return nil, status.Error(codes.InvalidArgument, "coach_user_id")
	}
	var deputy people.StandIns
	if coach != "" && coach != p.UserID && !p.Roles.Has(authz.RoleSchoolAdmin) {
		// Her deputy reads her appointments during her period.
		if deputy, err = people.StandsInFor(ctx, s.pool, catalog.Day(now), p.UserID); err != nil {
			return nil, s.done("finding the deputy", err)
		}
		if _, ok := deputy[coach]; !ok {
			return nil, status.Error(codes.PermissionDenied, "coach")
		}
	}
	student := ""
	if coach == "" {
		if student, err = c.reads(ctx, s.pool, now, p, req.GetStudentId()); err != nil {
			return nil, s.done("finding the student", err)
		}
	}
	e, err := epochByID(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	where := `a.first_day <= $1::date AND coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM released_years y WHERE y.period @> a.first_day), a.first_day) >= $2::date
		AND coalesce((SELECT g.enabled FROM coaching_grid_settings g WHERE g.grid_id = a.grid_id), false)`
	args := []any{e.Last.Format(time.DateOnly), e.First.Format(time.DateOnly)}
	out := &epochsv1.ListCoachingAppointmentsResponse{}
	if coach != "" {
		where += ` AND a.coach_user_id = $3::uuid`
		args = append(args, coach)
	} else {
		where += ` AND EXISTS (SELECT 1 FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id AND s.student_id = $3::uuid)`
		args = append(args, student)
		grid, _, err := studentGrid(ctx, s.pool, student, e, now)
		if err != nil {
			return nil, s.done("finding the grid", err)
		}
		g, err := coachingOf(ctx, s.pool, grid)
		if err != nil {
			return nil, s.done("reading the settings", err)
		}
		out.Enabled, out.MarkedWindowIds, out.OwnWindows = g.enabled, g.marked, g.own
	}
	list, err := loadAppts(ctx, s.pool, where, false, args...)
	if err != nil {
		return nil, s.done("listing the appointments", err)
	}
	off, err := holidays(ctx, s.pool)
	if err != nil {
		return nil, s.done("reading the holidays", err)
	}
	reason := p.Roles.Has(authz.RoleSchoolAdmin) || coach != ""
	staff := p.Roles&(authz.RoleTeacher|authz.Office|authz.RoleSchoolAdmin) != 0
	for _, a := range list {
		// Whoever stands in at single coachees reads the appointments of these.
		if deputy != nil && !slices.ContainsFunc(a.students, func(id string) bool { return deputy.Covers(coach, id) }) {
			continue
		}
		// An appointment whose days all fall in school holidays is kept for the coach and the school admin (so it can be seen and
		// removed) and marked; the family never sees it.
		held := !a.takesPlaceIn(off, e)
		if held && !(coach != "" || p.Roles.Has(authz.RoleSchoolAdmin) || a.coach == p.UserID) {
			continue
		}
		pa := a.proto(reason || a.coach == p.UserID)
		if deputy != nil {
			// And of a group the exceptions of these alone, as on the page of a child.
			pa.Exceptions = slices.DeleteFunc(pa.Exceptions, func(x *epochsv1.CoachingException) bool { return !deputy.Covers(coach, x.StudentId) })
			pa.OverrideReason = firstReason(pa)
		}
		pa.StartsInEpoch = !a.first.Before(e.First.AddDate(0, 0, 7))
		pa.EndsInEpoch = a.endsIn(off, e)
		if held {
			pa.InHolidays = true
			out.Appointments = append(out.Appointments, pa)
			continue
		}
		students := a.students
		if student != "" {
			students = []string{student}
			// An exception is a mark of the student it is about, whoever else is in the group.
			pa.Exceptions = slices.DeleteFunc(pa.Exceptions, func(x *epochsv1.CoachingException) bool { return x.StudentId != student })
			pa.OverrideReason = firstReason(pa)
			// A family reads its child only: the other students of a group appointment stay unnamed.
			if !staff {
				pa.StudentIds, pa.StudentNames = []string{student}, nil
				if i := slices.Index(a.students, student); i >= 0 {
					pa.StudentNames = []string{a.names[i]}
				}
			}
		}
		found, err := c.overlapsOf(ctx, s.pool, a, students, coach != "", off, catalog.Day(now))
		if err != nil {
			return nil, s.done("checking the overlaps", err)
		}
		for _, f := range found {
			// The week shows this epoch alone, so the mark stands only where the other card stands too; an overlap in another epoch is named.
			if len(within(f.days, span{e.First, e.Last})) == 0 {
				x := &epochsv1.CoachingOverlap{EpochNumber: int32(f.epoch), Title: f.title}
				if f.epoch > 0 && !slices.ContainsFunc(pa.Elsewhere, func(o *epochsv1.CoachingOverlap) bool { return o.EpochNumber == x.EpochNumber && o.Title == x.Title }) {
					pa.Elsewhere = append(pa.Elsewhere, x)
				}
				continue
			}
			pa.Overlap = true
			if f.offering != "" && f.student == student && !slices.Contains(pa.OverlapOfferingIds, f.offering) {
				pa.OverlapOfferingIds = append(pa.OverlapOfferingIds, f.offering)
			}
		}
		slices.SortStableFunc(pa.Elsewhere, func(a, b *epochsv1.CoachingOverlap) int { return int(a.EpochNumber - b.EpochNumber) })
		out.Appointments = append(out.Appointments, pa)
	}
	return out, nil
}

// coachingCards reads the appointments of the students that meet the epoch, by student: the cards of the week plan PDF. The
// appointments of a grid with Coaching-Termine off are left out.
func coachingCards(ctx context.Context, db querier, e catalog.Epoch, students []string) (map[string][]*epochsv1.CoachingAppointment, error) {
	list, err := shownIn(ctx, db, e, `EXISTS (SELECT 1 FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id AND s.student_id = ANY($3::uuid[]))`, students)
	if err != nil {
		return nil, err
	}
	out := map[string][]*epochsv1.CoachingAppointment{}
	for _, a := range list {
		for _, s := range a.students {
			if slices.Contains(students, s) {
				out[s] = append(out[s], a.proto(false))
			}
		}
	}
	return out, nil
}

// coachsOwn lists the appointments of a coach that a week of the epoch shows (her timetable on *Start*).
func coachsOwn(ctx context.Context, db querier, e catalog.Epoch, coach string) ([]*epochsv1.CoachingAppointment, error) {
	list, err := shownIn(ctx, db, e, `a.coach_user_id = $3::uuid`, coach)
	if err != nil {
		return nil, err
	}
	out := make([]*epochsv1.CoachingAppointment, len(list))
	for i, a := range list {
		out[i] = a.proto(false)
	}
	return out, nil
}

// shownIn reads the appointments that match the condition (SQL over a, with $3) and that a week of the epoch shows: their grid has
// Coaching-Termine on and they take place on a day of the epoch that is no school holiday.
func shownIn(ctx context.Context, db querier, e catalog.Epoch, where string, arg any) ([]*appt, error) {
	list, err := loadAppts(ctx, db, `a.first_day <= $1::date AND coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM released_years y WHERE y.period @> a.first_day), a.first_day) >= $2::date
		AND coalesce((SELECT g.enabled FROM coaching_grid_settings g WHERE g.grid_id = a.grid_id), false) AND `+where,
		false, e.Last.Format(time.DateOnly), e.First.Format(time.DateOnly), arg)
	if err != nil || len(list) == 0 {
		return nil, err // most students have none, and an enrolment asks for every pick
	}
	off, err := holidays(ctx, db)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(a *appt) bool { return !a.takesPlaceIn(off, e) }), nil
}

// coachesAt tells whether the choice lies at the time of an appointment of the student in the epoch: the hint *Coaching* of an
// enrolment (no CLASH, REQ-CUST-ACAD-054).
func coachesAt(ctx context.Context, db querier, e catalog.Epoch, student string, c choice) (bool, error) {
	if c.weekday == 0 || c.starts == "" {
		return false, nil
	}
	cards, err := coachingCards(ctx, db, e, []string{student})
	if err != nil {
		return false, err
	}
	for _, a := range cards[student] {
		if int(a.GetWeekday()) == c.weekday && timesOverlap(a.GetStartsAt(), a.GetEndsAt(), c.starts, c.ends) {
			return true, nil
		}
	}
	return false, nil
}

// CoachingDay is an agreed coaching appointment on a day. With is whom it is with: the coach for a child, the children for the coach.
type CoachingDay struct {
	Day                    time.Time
	ID, Starts, Ends, With string
}

// CoachingDays lists the appointments of a child, or of a coach, on the days from first to last, as her usual week shows them (REQ-CUST-ACAD-054). The
// other children of a group stay unnamed to the family; an appointment whose children the caller may not see is none.
func CoachingDays(ctx context.Context, db querier, student, coach string, first, last time.Time) ([]CoachingDay, error) {
	where, who := `a.coach_user_id = $3::uuid`, coach
	if student != "" {
		where, who = `EXISTS (SELECT 1 FROM coaching_appointment_students s WHERE s.appointment_id = a.appointment_id AND s.student_id = $3::uuid)`, student
	}
	list, err := shownIn(ctx, db, catalog.Epoch{Dates: catalog.Dates{First: first, Last: last}}, where, who)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	off, err := holidays(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []CoachingDay
	for _, a := range list {
		with := a.coachName
		if student == "" {
			with = strings.Join(a.names, ", ")
		}
		if len(a.students) == 0 {
			continue
		}
		for _, d := range within(a.days(off), span{first, last}) {
			out = append(out, CoachingDay{Day: d, ID: a.id, Starts: a.starts, Ends: a.ends, With: with})
		}
	}
	return out, nil
}
