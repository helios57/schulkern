package absences

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
)

// The parts of a day as the table stores them.
const (
	wholeDay  = "DAY"
	morning   = "AM"
	afternoon = "PM"
)

func halves(part string) presence.Halves {
	switch part {
	case morning:
		return presence.Halves{Morning: true}
	case afternoon:
		return presence.Halves{Afternoon: true}
	}
	return presence.Whole
}

func wireHalf(part string) absencesv1.AbsenceHalf {
	switch part {
	case morning:
		return absencesv1.AbsenceHalf_ABSENCE_HALF_MORNING
	case afternoon:
		return absencesv1.AbsenceHalf_ABSENCE_HALF_AFTERNOON
	}
	return absencesv1.AbsenceHalf_ABSENCE_HALF_DAY
}

func partOf(h absencesv1.AbsenceHalf) (string, bool) {
	switch h {
	case absencesv1.AbsenceHalf_ABSENCE_HALF_DAY:
		return wholeDay, true
	case absencesv1.AbsenceHalf_ABSENCE_HALF_MORNING:
		return morning, true
	case absencesv1.AbsenceHalf_ABSENCE_HALF_AFTERNOON:
		return afternoon, true
	}
	return "", false
}

// span is the days of an absence: from First to Last inclusive, the same part of each.
type span struct {
	First, Last time.Time
	Part        string
}

// maxDays bounds a report: a year.
const maxDays = 366

func cleanSpan(w *absencesv1.AbsenceDays) (s span, err error) {
	var ok bool
	if s.First, ok = command.Day(w.GetFirstDay()); !ok {
		return s, command.Invalid("first_day")
	}
	if s.Last, ok = command.Day(w.GetLastDay()); !ok || s.Last.Before(s.First) || s.Last.Sub(s.First) > maxDays*24*time.Hour {
		return s, command.Invalid("last_day")
	}
	if s.Part, ok = partOf(w.GetHalf()); !ok {
		return s, command.Invalid("half")
	}
	return s, nil
}

func (s span) wire() *absencesv1.AbsenceDays {
	return &absencesv1.AbsenceDays{FirstDay: command.WireDay(s.First), LastDay: command.WireDay(s.Last), Half: wireHalf(s.Part)}
}

// text is the span as a notice, a request and the audit trail store it: "2027-05-14|2027-05-18|DAY".
func (s span) text() string { return command.ISO(s.First) + "|" + command.ISO(s.Last) + "|" + s.Part }

func parseSpan(text string) (s span, ok bool) {
	p := strings.Split(text, "|")
	if len(p) != 3 {
		return s, false
	}
	first, err1 := time.Parse(time.DateOnly, p[0])
	last, err2 := time.Parse(time.DateOnly, p[1])
	return span{First: first, Last: last, Part: p[2]}, err1 == nil && err2 == nil
}

func (s span) period() people.Days { return people.Days{From: s.First, To: s.Last.AddDate(0, 0, 1)} }

// from is what is left of the span from the day on, and before the day.
func (s span) split(day time.Time) (past, rest *span) {
	if s.First.Before(day) {
		p := s
		if !p.Last.Before(day) {
			p.Last = day.AddDate(0, 0, -1)
		}
		past = &p
	}
	if !s.Last.Before(day) {
		r := s
		if r.First.Before(day) {
			r.First = day
		}
		rest = &r
	}
	return past, rest
}

// before is what is left of the span when the child is back on the day, or on it only for the afternoon: at most two stretches.
func (s span) before(day time.Time, backAfternoon bool) []span {
	var out []span
	past, rest := s.split(day)
	if past != nil {
		out = append(out, *past)
	}
	if rest == nil || !backAfternoon || s.Part == afternoon {
		return out
	}
	last := span{First: day, Last: day, Part: morning}
	if s.Part == morning && len(out) == 1 {
		out[0].Last = day
		return out
	}
	return append(out, last)
}

// spansOf puts days in a row with the same half-days together, in the order of the child's own school days: Friday and the Tuesday after Whit
// Monday are one stretch. A day on which she attends only the morning counts as whole when she is away for it.
func spansOf(slots []presence.Slot, of func(presence.Slot) presence.Halves) []span {
	var out []span
	goesOn := false
	for _, x := range slots {
		h := of(x).And(x.Halves)
		part := wholeDay
		switch {
		case h == presence.None:
			goesOn = false
			continue
		case h == x.Halves:
		case h.Morning:
			part = morning
		default:
			part = afternoon
		}
		if n := len(out); goesOn && out[n-1].Part == part {
			out[n-1].Last = x.Day
			continue
		}
		out, goesOn = append(out, span{First: x.Day, Last: x.Day, Part: part}), true
	}
	return out
}

// trimmed is the span from its first to its last day that counts; ok is false when none does. So a report never reaches into days that nobody
// has counted, a new school year for one.
func (s span) trimmed(slots []presence.Slot) (span, bool) {
	in := slices.DeleteFunc(slices.Clone(slots), func(x presence.Slot) bool {
		return x.Day.Before(s.First) || x.Day.After(s.Last) || halves(s.Part).And(x.Halves) == presence.None
	})
	if len(in) == 0 {
		return s, false
	}
	s.First, s.Last = in[0].Day, in[len(in)-1].Day
	return s, true
}

// absence is a stored absence with the names a page shows.
type absence struct {
	span
	ID, StudentID, Student, Class string
	CategoryID, Builtin, Label    string
	Note, ReporterID, Reporter    string
	ReportedAt                    time.Time
	RequestID, Decider, Reason    string
	Version                       int64
	Withdrawn                     bool
	// Sent are the days as the reporter left them.
	Sent span
}

const selectAbsence = `
	SELECT a.first_day, a.last_day, a.part, a.absence_id::text, a.student_id::text, s.first_name || ' ' || s.last_name,
	       coalesce((SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = a.student_id AND e.active_period @> $1::date), ''),
	       a.category_id::text, coalesce(k.builtin, ''), coalesce(k.label, ''), coalesce(a.note, ''), coalesce(a.reported_by::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''), a.reported_at,
	       coalesce(a.request_id::text, ''), coalesce(d.first_name || ' ' || d.last_name, ''), coalesce(r.decision_reason, ''), a.row_version, a.cancelled_at IS NOT NULL, a.sent_first_day, a.sent_last_day, a.sent_part
	FROM absences a JOIN students s USING (student_id) JOIN absence_categories k USING (category_id) LEFT JOIN users u ON u.user_id = a.reported_by
	LEFT JOIN override_requests r ON r.request_id = a.request_id LEFT JOIN users d ON d.user_id = r.decided_by
	WHERE `

// counts is the condition that the absence a is not withdrawn.
const counts = `a.cancelled_at IS NULL AND `

func readAbsences(ctx context.Context, db command.Querier, day time.Time, where string, args ...any) ([]absence, error) {
	rows, err := db.Query(ctx, selectAbsence+where, append([]any{command.ISO(day)}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (a absence, err error) {
		err = row.Scan(&a.First, &a.Last, &a.Part, &a.ID, &a.StudentID, &a.Student, &a.Class, &a.CategoryID, &a.Builtin, &a.Label, &a.Note, &a.ReporterID, &a.Reporter,
			&a.ReportedAt, &a.RequestID, &a.Decider, &a.Reason, &a.Version, &a.Withdrawn, &a.Sent.First, &a.Sent.Last, &a.Sent.Part)
		return
	})
}

// wire is the absence for a reader; why tells whether she may know the category and the note, answer whether the reason of the decision, which
// can repeat why the child was away: that one reads whoever made the report, and the office, which decides.
func (a absence) wire(why, answer bool) *absencesv1.Absence {
	out := &absencesv1.Absence{Id: a.ID, RequestId: a.RequestID, StudentId: a.StudentID, StudentName: a.Student, ClassName: a.Class,
		FirstDay: command.WireDay(a.First), LastDay: command.WireDay(a.Last), Half: wireHalf(a.Part), ReportedBy: a.Reporter, ReportedAt: timestamppb.New(a.ReportedAt),
		State: absencesv1.AbsenceState_ABSENCE_STATE_ACTIVE, Version: a.Version}
	if a.RequestID != "" {
		out.State, out.DecidedBy = absencesv1.AbsenceState_ABSENCE_STATE_CONFIRMED, a.Decider
	}
	if why {
		out.Category, out.Note = &absencesv1.AbsenceCategory{Id: a.CategoryID, Builtin: a.Builtin, Label: a.Label}, a.Note
	}
	if answer {
		out.DecisionReason = a.Reason
	}
	return out
}

// reach are all days the absence is or was about.
func (a absence) reach() span {
	s := a.span
	if a.Sent.First.Before(s.First) {
		s.First = a.Sent.First
	}
	if a.Sent.Last.After(s.Last) {
		s.Last = a.Sent.Last
	}
	return s
}

// sent is the absence for its reporter while a pickup restriction names her: what she sent, and nothing about what became of it.
func (a absence) sent() *absencesv1.Absence {
	return &absencesv1.Absence{Id: a.ID, StudentId: a.StudentID, StudentName: a.Student, FirstDay: command.WireDay(a.Sent.First), LastDay: command.WireDay(a.Sent.Last), Half: wireHalf(a.Sent.Part),
		ReportedBy: a.Reporter, ReportedAt: timestamppb.New(a.ReportedAt), State: absencesv1.AbsenceState_ABSENCE_STATE_SENT,
		Category: &absencesv1.AbsenceCategory{Id: a.CategoryID, Builtin: a.Builtin, Label: a.Label}, Note: a.Note}
}

// covered are the half-days of each day from first to last on which the student is reported absent, without what came of the given requests.
func covered(ctx context.Context, db command.Querier, student string, first, last time.Time, without ...string) (map[time.Time]presence.Halves, error) {
	rows, err := db.Query(ctx, `
		SELECT d::date, a.part FROM absences a, generate_series(greatest(a.first_day, $2::date), least(a.last_day, $3::date), interval '1 day') d
		WHERE a.student_id = $1::uuid AND a.cancelled_at IS NULL AND a.first_day <= $3::date AND a.last_day >= $2::date AND coalesce(a.request_id::text, '') <> ALL($4::text[])`,
		student, command.ISO(first), command.ISO(last), append([]string{}, without...))
	if err != nil {
		return nil, err
	}
	out := map[time.Time]presence.Halves{}
	var day time.Time
	var part string
	_, err = pgx.ForEachRow(rows, []any{&day, &part}, func() error { out[day] = out[day].Or(halves(part)); return nil })
	return out, err
}

// lockStudent makes the commands on one child's absences wait for each other. It is taken before anything a handler of the fact locks. A save of
// the calendar waits for all of them and they for it (lockCalendar), so a report never counts a day by a calendar that is gone.
func lockStudent(ctx context.Context, tx pgx.Tx, student string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext('absences.calendar')), pg_advisory_xact_lock(hashtext('absences:' || $1))`, student)
	return err
}

func lockCalendar(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('absences.calendar'))`)
	return err
}

// category checks that the school offers the category.
func checkCategory(ctx context.Context, db command.Querier, id string) error {
	if !command.IsUUID(id) {
		return command.Invalid("category")
	}
	var there bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM absence_categories WHERE category_id = $1::uuid AND archived_at IS NULL)`, id).Scan(&there); err != nil {
		return err
	}
	if !there {
		return command.Invalid("category")
	}
	return nil
}

func readCategories(ctx context.Context, db command.Querier) ([]*absencesv1.AbsenceCategory, error) {
	rows, err := db.Query(ctx, `
		SELECT category_id::text, coalesce(builtin, ''), coalesce(label, '') FROM absence_categories WHERE archived_at IS NULL ORDER BY position, category_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*absencesv1.AbsenceCategory, error) {
		c := &absencesv1.AbsenceCategory{}
		return c, row.Scan(&c.Id, &c.Builtin, &c.Label)
	})
}

// one reads one absence, also a withdrawn one; NOT_FOUND for another ID.
func one(ctx context.Context, db command.Querier, day time.Time, id string) (absence, error) {
	if !command.IsUUID(id) {
		return absence{}, command.Invalid("absence_id")
	}
	list, err := readAbsences(ctx, db, day, `a.absence_id = $2::uuid`, id)
	if err != nil {
		return absence{}, err
	}
	if len(list) == 0 {
		return absence{}, command.Missing("absence")
	}
	return list[0], nil
}

// source tells core who is away because of an absence (presence.Source).
type source struct{}

// Source is the feature's presence.Source.
func Source() presence.Source { return source{} }

// Away are the absences of the day.
func (source) Away(ctx context.Context, db presence.Querier, first, last time.Time, students []string) ([]presence.Span, error) {
	rows, err := db.Query(ctx, `
		SELECT student_id::text, d::date, part, counts_since FROM absences, generate_series(greatest(first_day, $1::date), least(last_day, $2::date), interval '1 day') d
		WHERE cancelled_at IS NULL AND student_id = ANY($3::uuid[])`, command.ISO(first), command.ISO(last), students)
	if err != nil {
		return nil, err
	}
	var out []presence.Span
	var student, part string
	var day, since time.Time
	_, err = pgx.ForEachRow(rows, []any{&student, &day, &part, &since}, func() error {
		out = append(out, presence.Span{StudentID: student, Day: day, Halves: halves(part), Why: presence.Absent, Since: since})
		return nil
	})
	return out, err
}

func wireSpans(list []span) (out []*absencesv1.AbsenceDays) {
	for _, s := range list {
		out = append(out, s.wire())
	}
	return out
}

func texts(list []span) string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.text())
	}
	return strings.Join(out, ";")
}

func daysOf(slots []presence.Slot, fits func(presence.Slot) bool) (out []*commonDay) {
	for _, x := range slots {
		if fits(x) {
			out = append(out, command.WireDay(x.Day))
		}
	}
	return out
}
