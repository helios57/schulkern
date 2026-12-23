package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// Who reads a conversation with a teacher (REQ-CUST-COMM-003, -014) is decided here and nowhere else. The form, the page, the list, what the
// caller may read, the delivery of a message, its notices and the automatic answer all ask seats, each for the instant it is about: a message
// written on Sunday reaches whoever reads on Monday.

// seat is the place of a teacher in the conversations about a student at an instant.
type seat struct {
	teacher, teacherName, student string
	// away is her absence at the instant; nil while she is here.
	away *absence
	// reader is who gets what arrives, she herself or her stand-in; "" while she is away and nobody can read for her.
	reader, readerName string
	// again is, without a reader, the first instant at which there may be one: she is back, or her stand-in is.
	again time.Time
}

// standsIn reports whether a colleague reads for the teacher.
func (x seat) standsIn() bool { return x.reader != "" && x.reader != x.teacher }

// seats are the places of the teachers of a student (or of the students of a teacher) at an instant: whoever teaches her in the school year of
// that day and has an active account with the role. While a teacher is away her stand-in reads, unless she cannot: her account is locked or
// gone, she has no longer the role, she is away herself, or she never reads about this child (noStandIn).
func (s *Service) seats(ctx context.Context, db querier, at time.Time, teacher, student string) ([]seat, error) {
	day := dayOf(at)
	relations, err := s.teaching(ctx, db, day, teacher, student)
	if err != nil || len(relations) == 0 {
		return nil, err
	}
	ids := make([]string, len(relations))
	for i, r := range relations {
		ids[i] = r.teacher
	}
	names, err := activeTeachers(ctx, db, at, ids)
	if err != nil {
		return nil, err
	}
	away, err := absencesAt(ctx, db, at, ids)
	if err != nil {
		return nil, err
	}
	deputies := []string{}
	for _, a := range away {
		if a.delegate != "" {
			deputies = append(deputies, a.delegate)
		}
	}
	can, err := activeTeachers(ctx, db, at, deputies)
	if err != nil {
		return nil, err
	}
	theirs, err := absencesAt(ctx, db, at, deputies)
	if err != nil {
		return nil, err
	}
	never, err := noStandIn(ctx, db, day, deputies)
	if err != nil {
		return nil, err
	}
	var out []seat
	for _, r := range relations {
		name, active := names[r.teacher]
		if !active {
			continue
		}
		x := seat{teacher: r.teacher, teacherName: name, student: r.student, reader: r.teacher, readerName: name}
		if a, is := away[r.teacher]; is {
			x.away, x.reader, x.readerName, x.again = &a, "", "", a.over()
			name, active := can[a.delegate]
			b, alsoAway := theirs[a.delegate]
			switch {
			case !active || never[a.delegate+" "+r.student]:
			case alsoAway:
				if b.over().Before(x.again) {
					x.again = b.over()
				}
			default:
				x.reader, x.readerName, x.again = a.delegate, name, time.Time{}
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// activeTeachers are the names of those of the accounts who are active and teachers.
func activeTeachers(ctx context.Context, db querier, now time.Time, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[]) AND status = 'ACTIVE' AND roles_at(user_id, roles, $3) & $2 <> 0`, ids, int32(authz.RoleTeacher), now)
	if err != nil {
		return nil, err
	}
	var id, name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil })
	return out, err
}

// noStandIn are the pairs "teacher child" of the teachers who never read for a colleague about a child: whoever is or ever was linked to her as a
// guardian, also when the link was deleted (what another guardian writes is not for them), and whom a pickup restriction of the child names
// now or later on.
func noStandIn(ctx context.Context, db querier, day time.Time, teachers []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(teachers) == 0 {
		return out, nil
	}
	list, err := column(ctx, db, `
		SELECT g.user_id::text || ' ' || sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE g.user_id = ANY($1::uuid[])
		UNION SELECT g.user_id::text || ' ' || h.student_id::text FROM guardian_link_history h JOIN guardians g USING (guardian_id) WHERE g.user_id = ANY($1::uuid[])`, teachers)
	if err != nil {
		return nil, err
	}
	for _, pair := range list {
		out[pair] = true
	}
	for _, teacher := range teachers {
		children, err := people.RestrictedFor(ctx, db, people.Days{From: day}, teacher)
		if err != nil {
			return nil, err
		}
		for child := range children {
			out[teacher+" "+child] = true
		}
	}
	return out, nil
}

// arrival is where and when a message reaches the place of a teacher when it is written (or looked at again) at an instant: whoever reads for
// her then has quiet hours of her own, and when these end somebody else may read. waits is the absence in which nobody can for a while; reader
// is all the same who gets the message in the end, the teacher or her stand-in.
type arrival struct {
	seat
	at    time.Time
	waits *absence
}

// arrivalOf follows a message to its reader; ok is false when the teacher does not teach the student at the instant.
func (s *Service) arrivalOf(ctx context.Context, db querier, now time.Time, teacher, student string) (a arrival, ok bool, err error) {
	at := now
	// Every step ends quiet hours or an absence; more of them in a row than this do not exist in a school year.
	for range 40 {
		list, err := s.seats(ctx, db, at, teacher, student)
		if err != nil {
			return a, false, err
		}
		if len(list) == 0 {
			// By then she has stopped teaching the child: who gets it is decided at that moment (deliver).
			break
		}
		a.seat, a.at, ok = list[0], at, true
		if a.reader == "" {
			if a.waits == nil {
				a.waits = a.away
			}
			at = a.again
			continue
		}
		hours, err := quietOf(ctx, db, []string{a.reader})
		if err != nil {
			return a, ok, err
		}
		next := hours[a.reader].ends(at)
		if !next.After(at) {
			break
		}
		at = next
	}
	a.at = at
	if a.reader == "" {
		a.reader, a.readerName = a.teacher, a.teacherName
	}
	return a, ok, nil
}

// place is a teacher of a conversation who takes part in it now, with where her next message arrives.
type place struct {
	arrival
	leads bool
}

// takingPart are the teachers of each conversation who take part now, the one it was written to first.
func (s *Service) takingPart(ctx context.Context, db querier, now time.Time, threads []thread) (map[string][]place, error) {
	students, reading := map[string]string{}, map[string][]seat{}
	for _, t := range threads {
		if t.kind != withTeacher {
			continue
		}
		students[t.id] = t.student
		if _, asked := reading[t.student]; asked {
			continue
		}
		list, err := s.seats(ctx, db, now, "", t.student)
		if err != nil {
			return nil, err
		}
		reading[t.student] = list
	}
	out := map[string][]place{}
	if len(students) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `SELECT x.thread_id::text, x.user_id::text, x.leads FROM thread_participants x JOIN users u USING (user_id)
		WHERE x.thread_id = ANY($1::uuid[]) ORDER BY x.leads DESC, u.last_name, u.first_name`, keys(students))
	if err != nil {
		return nil, err
	}
	var id, teacher string
	var leads bool
	_, err = pgx.ForEachRow(rows, []any{&id, &teacher, &leads}, func() error {
		if i := slices.IndexFunc(reading[students[id]], func(x seat) bool { return x.teacher == teacher }); i >= 0 {
			out[id] = append(out[id], place{arrival: arrival{seat: reading[students[id]][i]}, leads: leads})
		}
		return nil
	})
	return out, err
}

// placesOf are the teachers who take part in a conversation now, with where a message to each arrives.
func (s *Service) placesOf(ctx context.Context, db querier, now time.Time, t thread) ([]place, error) {
	all, err := s.takingPart(ctx, db, now, []thread{t})
	if err != nil {
		return nil, err
	}
	list := all[t.id]
	for i := range list {
		a, ok, err := s.arrivalOf(ctx, db, now, list[i].teacher, t.student)
		if err != nil {
			return nil, err
		}
		if ok {
			list[i].arrival = a
		}
	}
	return list, nil
}

// cover is a student about whom a teacher reads for a colleague who is away.
type cover struct {
	absence
	student string
}

// coversOf are the places on which the teacher reads for a colleague at an instant, and the absences they come from.
func (s *Service) coversOf(ctx context.Context, db querier, at time.Time, person string) ([]cover, []absence, error) {
	running, err := absences(ctx, db, runningAt+` AND o.delegate_user_id = $3::uuid ORDER BY t.last_name, t.first_name`, at, iso(dayOf(at)), person)
	if err != nil {
		return nil, nil, err
	}
	var out []cover
	var reads []absence
	for _, a := range running {
		list, err := s.seats(ctx, db, at, a.teacher, "")
		if err != nil {
			return nil, nil, err
		}
		before := len(out)
		for _, x := range list {
			if x.reader == person {
				out = append(out, cover{absence: a, student: x.student})
			}
		}
		if len(out) > before {
			reads = append(reads, a)
		}
	}
	return out, reads, nil
}

// midnight is the first moment of a day in Zurich.
func midnight(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, clock.Zurich)
}
