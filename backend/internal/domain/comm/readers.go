package comm

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Who reads a conversation with a teacher (REQ-CUST-COMM-003) is decided here and nowhere else. The form, the page, the list, what the caller may
// read and the delivery of a message all ask seats.

// seat is a teacher of a student who reads what is written to her about the student.
type seat struct {
	relation
	name string
}

// seats are the teachers of a student (or the students of a teacher) at an instant: whoever teaches her in the school year of that day and has an
// active account with the role.
func (s *Service) seats(ctx context.Context, db querier, at time.Time, teacher, student string) ([]seat, error) {
	relations, err := s.teaching(ctx, db, dayOf(at), teacher, student)
	if err != nil || len(relations) == 0 {
		return nil, err
	}
	ids := make([]string, len(relations))
	for i, r := range relations {
		ids[i] = r.teacher
	}
	rows, err := db.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[]) AND status = 'ACTIVE' AND roles_at(user_id, roles, $3) & $2 <> 0`, ids, int32(authz.RoleTeacher), at)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var id, name string
	if _, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return nil, err
	}
	var out []seat
	for _, r := range relations {
		if name, active := names[r.teacher]; active {
			out = append(out, seat{relation: r, name: name})
		}
	}
	return out, nil
}

// place is a teacher of a conversation who takes part in it now; leads marks the one it was written to.
type place struct {
	seat
	leads bool
}

// takingPart are the teachers of each conversation who take part now, the one it was written to first.
func (s *Service) takingPart(ctx context.Context, db querier, now time.Time, threads ...thread) (map[string][]place, error) {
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
			out[id] = append(out[id], place{seat: reading[students[id]][i], leads: leads})
		}
		return nil
	})
	return out, err
}

// midnight is the first moment of a day in Zurich.
func midnight(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, clock.Zurich)
}
