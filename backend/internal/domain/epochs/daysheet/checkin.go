package daysheet

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The check-in of a module (REQ-CUST-SAFE-016, UJ-09.S100): whoever teaches it, or the office, ticks its children and finishes it. Who is missing then is told
// to the module's teachers and the child's coach alone; no parent hears of it, there is no deadline, and it opens no case.

// KindModuleMissing is the notice about a child who is missing in a module, or has arrived after it was finished (Params.After "here"): subject the child,
// Params.Subject the module, Before the time.
const KindModuleMissing = "epochs.module_missing"

// participant is a child of a module on a day with what was ticked.
type participant struct {
	id, name, class string
	// coaches are her coach and whoever stands in for the coach on the day.
	coaches []string
	here    *bool
	by      string
	at      *time.Time
	excused bool
}

func clockOf(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(clock.Zurich).Format("15:04")
}

func (p participant) state() epochsv1.ModuleTickState {
	switch {
	case p.here != nil && *p.here:
		return epochsv1.ModuleTickState_MODULE_TICK_STATE_HERE
	case p.excused:
		return epochsv1.ModuleTickState_MODULE_TICK_STATE_EXCUSED
	case p.here != nil:
		return epochsv1.ModuleTickState_MODULE_TICK_STATE_MISSING
	}
	return epochsv1.ModuleTickState_MODULE_TICK_STATE_OPEN
}

// participants are the children of the offerings on a day by first name: whoever has a confirmed place, is at no special day and is at the
// school then (student_lessons).
func (s *Service) participants(ctx context.Context, db catalog.DB, day time.Time, offerings []offering) (map[string][]participant, error) {
	ids := make([]string, len(offerings))
	starts, ends := map[string]string{}, map[string]string{}
	for i, o := range offerings {
		ids[i], starts[o.ID], ends[o.ID] = o.ID, o.Start, o.End
	}
	r := &reader{ctx: ctx, db: db}
	type row struct {
		offering string
		participant
	}
	list := rows(r, `
		SELECT en.lesson_id::text, st.student_id::text, st.first_name || ' ' || st.last_name, c.name, ARRAY(SELECT x.id::text FROM (SELECT coalesce(e.coach_user_id, c.class_teacher_user_id) AS id
		           UNION SELECT coach_deputy_for(coalesce(e.coach_user_id, c.class_teacher_user_id), st.student_id, $2::date)) x WHERE x.id IS NOT NULL ORDER BY 1),
		       t.here, coalesce(u.first_name || ' ' || u.last_name, ''), t.marked_at
		FROM student_lessons(NULL, $2::date, $2::date) en JOIN students st ON st.student_id = en.student_id
		JOIN student_enrollments e ON e.student_id = st.student_id AND e.active_period @> $2::date JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN module_ticks t ON t.offering_id = en.lesson_id AND t.day = $2::date AND t.student_id = st.student_id LEFT JOIN users u ON u.user_id = t.marked_by
		WHERE en.lesson_id = ANY($1::uuid[]) AND en.kind = 'OFFERING'
		ORDER BY st.first_name COLLATE "und-x-icu", st.last_name COLLATE "und-x-icu", st.student_id`, func(q pgx.CollectableRow) (x row, err error) {
		err = q.Scan(&x.offering, &x.id, &x.name, &x.class, &x.coaches, &x.here, &x.by, &x.at)
		return x, err
	}, ids, dateText(day))
	if r.err != nil {
		return nil, r.err
	}
	students := make([]string, len(list))
	for i, x := range list {
		students[i] = x.id
	}
	times, err := settings.ReadDay(ctx, db)
	if err != nil {
		return nil, err
	}
	stays, err := s.presence.Stays(ctx, db, day, times, students)
	if err != nil {
		return nil, err
	}
	// The instant that decides who is excused: now, inside the time of the module; on another day its beginning.
	now := s.clock.Now()
	at := func(o string) string {
		if clock := clockOf(&now); day.Equal(catalog.Day(now)) && clock > starts[o] {
			return min(clock, ends[o])
		}
		return starts[o]
	}
	out := map[string][]participant{}
	for _, x := range list {
		when := at(x.offering)
		x.excused = slices.ContainsFunc(stays[x.id], func(y presence.Stay) bool {
			if when == ends[x.offering] { // over: what held until its end
				return y.Why != presence.Expected && y.From < when && when <= y.Until
			}
			return y.Why != presence.Expected && y.From <= when && when < y.Until
		})
		out[x.offering] = append(out[x.offering], x.participant)
	}
	return out, nil
}

// checks are the finished check-ins of a day: when and by whom.
func checks(ctx context.Context, db catalog.DB, day time.Time) (map[string][2]string, error) {
	r := &reader{ctx: ctx, db: db}
	out := map[string][2]string{}
	for _, x := range rows(r, `SELECT c.offering_id::text, c.done_at, coalesce(u.first_name || ' ' || u.last_name, '') FROM module_checks c LEFT JOIN users u ON u.user_id = c.done_by WHERE c.day = $1::date`,
		func(q pgx.CollectableRow) (x [3]string, err error) {
			var at time.Time
			err = q.Scan(&x[0], &at, &x[2])
			x[1] = clockOf(&at)
			return x, err
		}, dateText(day)) {
		out[x[0]] = [2]string{x[1], x[2]}
	}
	return out, r.err
}

type teacherOf struct {
	offering, id, name string
	// teacher: she is a teacher of the school; whoever stands in need not be one.
	teacher bool
}

// teachersOf are who holds the offerings on a day, with whoever stands in (teacher_lessons).
func teachersOf(ctx context.Context, db catalog.DB, day time.Time, offerings []string) ([]teacherOf, error) {
	r := &reader{ctx: ctx, db: db}
	list := rows(r, `SELECT t.lesson_id::text, u.user_id::text, u.first_name || ' ' || u.last_name, roles_at(u.user_id, u.roles, $2::date + interval '12 hours') & $3 <> 0
		FROM teacher_lessons(NULL, $2::date, $2::date) t JOIN users u ON u.user_id = t.user_id
		WHERE t.lesson_id = ANY($1::uuid[]) ORDER BY u.last_name COLLATE "und-x-icu", u.first_name, u.user_id`,
		func(q pgx.CollectableRow) (x teacherOf, err error) {
			err = q.Scan(&x.offering, &x.id, &x.name, &x.teacher)
			return x, err
		}, offerings, dateText(day), int32(authz.RoleTeacher))
	return list, r.err
}

// entered are the offerings in which somebody who is neither a teacher nor of the office stands in today by an entry of the view *Team*: their participants are
// all she reads and checks in here, and only on the day itself (REQ-CUST-GOV-102). nil for a teacher and the office, who are not narrowed; PERMISSION_DENIED
// "daysheet" for whoever has none.
func entered(ctx context.Context, db catalog.DB, p session.Principal, now, day time.Time) (map[string]bool, error) {
	if authz.Allow(command.Subject(p), authz.ActionDaySheet) {
		return nil, nil
	}
	out := map[string]bool{}
	if authz.Allow(command.Subject(p), authz.ActionModuleCheckIn) && day.Equal(catalog.Day(now)) {
		r := &reader{ctx: ctx, db: db}
		for _, id := range rows(r, `SELECT x.lesson_id::text FROM lesson_substitutes x JOIN module_offerings o ON o.offering_id = x.lesson_id WHERE x.day = $1::date AND x.user_id = $2::uuid`,
			pgx.RowTo[string], dateText(day), p.UserID) {
			out[id] = true
		}
		if r.err != nil {
			return nil, r.err
		}
	}
	if len(out) == 0 {
		return nil, status.Error(codes.PermissionDenied, "daysheet")
	}
	return out, nil
}

// ListModuleCheckIns are the modules of a date. See the contract in daysheet.proto.
func (s *Service) ListModuleCheckIns(ctx context.Context, req *epochsv1.ListModuleCheckInsRequest) (*epochsv1.ListModuleCheckInsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(command.Subject(p), authz.ActionModuleCheckIn) {
		return nil, status.Error(codes.PermissionDenied, "daysheet")
	}
	day, _ := dayOf(req.GetDate())
	if req.GetDate() == nil {
		return nil, status.Error(codes.InvalidArgument, "date")
	}
	now := s.clock.Now()
	only, err := entered(ctx, s.db, p, now, day)
	if err != nil {
		return nil, s.done("reading who stands in", err)
	}
	v, found, err := s.resolve(ctx, s.db, now, "", req.GetDate(), 0, req.GetGridId(), p.UserID)
	if err != nil {
		return nil, s.done("finding the epoch", err)
	}
	out := &epochsv1.ListModuleCheckInsResponse{}
	if !found {
		return out, nil
	}
	if out.Modules, err = s.modulesOf(ctx, p, v, now, only); err != nil {
		return nil, s.done("reading the modules of a date", err)
	}
	return out, nil
}

// modulesOf are the modules of the date; only narrows them to those in which the reader stands in, also when they stand in no window of the grid.
func (s *Service) modulesOf(ctx context.Context, p session.Principal, v *view, now time.Time, only map[string]bool) ([]*epochsv1.ModuleCheckIn, error) {
	list, err := v.offerings(ctx, s.db)
	if err != nil {
		return nil, err
	}
	at := map[string][]int{}
	list = slices.DeleteFunc(list, func(o offering) bool {
		at[o.ID], _ = placed(o, v.grid.ID, v.windows)
		if only != nil {
			return !only[o.ID]
		}
		return len(at[o.ID]) == 0
	})
	slices.SortStableFunc(list, func(a, b offering) int {
		if d := slices.Compare(at[a.ID], at[b.ID]); d != 0 {
			return d
		}
		return strings.Compare(people.Sorted(a.Title), people.Sorted(b.Title))
	})
	ids := make([]string, len(list))
	for i, o := range list {
		ids[i] = o.ID
	}
	children, err := s.participants(ctx, s.db, v.date, list)
	if err != nil {
		return nil, err
	}
	teachers, err := teachersOf(ctx, s.db, v.date, ids)
	if err != nil {
		return nil, err
	}
	done, err := checks(ctx, s.db, v.date)
	if err != nil {
		return nil, err
	}
	coaches, err := coached(ctx, s.db, v.date, p.UserID)
	if err != nil {
		return nil, err
	}
	office := p.Roles&authz.Office != 0
	var out []*epochsv1.ModuleCheckIn
	for _, o := range list {
		m := &epochsv1.ModuleCheckIn{OfferingId: o.ID, Title: o.Title, Times: o.Start + "–" + o.End, Colour: o.colour()}
		for _, i := range at[o.ID] {
			m.WindowIds = append(m.WindowIds, v.windows[i].ID)
		}
		for _, t := range teachers {
			if t.offering == o.ID {
				m.Teachers, m.Mine = append(m.Teachers, t.name), m.Mine || t.id == p.UserID
			}
		}
		all := office || m.Mine
		m.MayTick = all && v.date.Equal(catalog.Day(now))
		if all {
			m.Done, m.DoneBy = done[o.ID][0], done[o.ID][1]
		}
		for _, c := range children[o.ID] {
			w := &epochsv1.ModuleChild{StudentId: c.id, Name: c.name, ClassName: c.class}
			if all || coaches[c.id] {
				if w.State = c.state(); w.State == epochsv1.ModuleTickState_MODULE_TICK_STATE_HERE {
					w.By, w.Clock = c.by, clockOf(c.at)
				}
			}
			m.Children = append(m.Children, w)
		}
		out = append(out, m)
	}
	return out, nil
}

// held is a module of today that somebody checks in.
type held struct {
	offering
	epoch    string
	teachers []string // who hears of who is missing
	children []participant
	done     bool
}

// hold finds a module of today for its teacher or the office and locks its check-in until the end of the transaction.
func (s *Service) hold(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string) (held, error) {
	var h held
	if !isUUID(id) {
		return h, status.Error(codes.InvalidArgument, "offering_id")
	}
	today := catalog.Day(now)
	if _, err := entered(ctx, tx, p, now, today); err != nil {
		return h, err
	}
	e, err := inEpoch(ctx, tx, today)
	if err != nil {
		return h, err
	}
	v := &view{epoch: e, date: today, weekday: weekdayOf(today)}
	offerings, err := v.offerings(ctx, tx)
	if err != nil {
		return h, err
	}
	i := slices.IndexFunc(offerings, func(o offering) bool { return strings.EqualFold(o.ID, id) })
	if i < 0 {
		return h, status.Error(codes.NotFound, "offering")
	}
	list, err := teachersOf(ctx, tx, today, []string{id})
	if err != nil {
		return h, err
	}
	// Whoever stands in for the module today checks it in like its teachers (REQ-CUST-GOV-102), and hears of who is missing when she is a teacher.
	mine := false
	for _, t := range list {
		if mine = mine || t.id == p.UserID; t.teacher {
			h.teachers = append(h.teachers, t.id)
		}
	}
	if p.Roles&authz.Office == 0 && !mine {
		return h, status.Error(codes.PermissionDenied, "offering")
	}
	h.offering, h.epoch = offerings[i], e.ID
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('module_check:' || $1))`, h.ID); err != nil {
		return h, err
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_checks WHERE offering_id = $1::uuid AND day = $2::date)`, h.ID, dateText(today)).Scan(&h.done); err != nil {
		return h, err
	}
	children, err := s.participants(ctx, tx, today, offerings[i:i+1])
	h.children = children[h.ID]
	return h, err
}

// tell writes the notice about a child to the module's teachers, her coach and the coach's deputy, but not to whoever did it.
func (h held) tell(ctx context.Context, tx pgx.Tx, batch *notify.Batch, c participant, after string) error {
	users := slices.Compact(slices.Sorted(slices.Values(slices.Concat(h.teachers, c.coaches))))
	_, err := batch.Add(ctx, tx, notify.Notice{Kind: KindModuleMissing, SubjectKind: notify.SubjectStudent, SubjectID: c.id, RelatedID: h.ID,
		Params: notify.Params{Subject: h.Title, Before: h.Start, After: after}}, users...)
	return err
}

// TickModule ticks a child, or takes the tick back. See the contract in daysheet.proto.
func (s *Service) TickModule(ctx context.Context, req *epochsv1.TickModuleRequest) (*epochsv1.TickModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.TickModuleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "TickModule", out, func(tx pgx.Tx, now time.Time) error {
		if !isUUID(req.GetStudentId()) {
			return status.Error(codes.InvalidArgument, "student_id")
		}
		h, err := s.hold(ctx, tx, p, now, req.GetOfferingId())
		if err != nil {
			return err
		}
		i := slices.IndexFunc(h.children, func(c participant) bool { return strings.EqualFold(c.id, req.GetStudentId()) })
		if i < 0 {
			return status.Error(codes.NotFound, "student")
		}
		c, today := h.children[i], catalog.Day(now)
		if !req.GetHere() {
			if h.done {
				return status.Error(codes.FailedPrecondition, "done")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM module_ticks WHERE offering_id = $1::uuid AND day = $2::date AND student_id = $3::uuid`, h.ID, dateText(today), c.id); err != nil {
				return err
			}
			return changed(ctx, tx, now, today, h.epoch)
		}
		if c.here != nil && *c.here {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO module_ticks (offering_id, day, student_id, here, marked_by, marked_at) VALUES ($1::uuid, $2::date, $3::uuid, true, $4::uuid, $5)
			ON CONFLICT (offering_id, day, student_id) DO UPDATE SET here = true, marked_by = EXCLUDED.marked_by, marked_at = EXCLUDED.marked_at`, h.ID, dateText(today), c.id, p.UserID, now); err != nil {
			return err
		}
		if c.here != nil {
			batch := notify.NewBatch(p.UserID, now)
			if err := h.tell(ctx, tx, batch, c, "here"); err != nil {
				return err
			}
			if err := batch.Close(ctx, tx); err != nil {
				return err
			}
		}
		return changed(ctx, tx, now, today, h.epoch)
	})
	if err != nil {
		return nil, s.done("ticking in a module", err)
	}
	s.woken()
	return out, nil
}

func (s *Service) woken() {
	if s.wake != nil {
		s.wake()
	}
}

// FinishModule finishes the check-in of a module. See the contract in daysheet.proto.
func (s *Service) FinishModule(ctx context.Context, req *epochsv1.FinishModuleRequest) (*epochsv1.FinishModuleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.FinishModuleResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "FinishModule", out, func(tx pgx.Tx, now time.Time) error {
		h, err := s.hold(ctx, tx, p, now, req.GetOfferingId())
		if err != nil {
			return err
		}
		if h.done {
			return status.Error(codes.FailedPrecondition, "done")
		}
		var missing []participant
		var ids []string
		for _, c := range h.children {
			if c.state() == epochsv1.ModuleTickState_MODULE_TICK_STATE_OPEN {
				missing, ids = append(missing, c), append(ids, c.id)
			}
		}
		slices.Sort(ids)
		if said := slices.Sorted(slices.Values(req.GetMissingIds())); !slices.Equal(slices.Compact(said), ids) {
			return status.Error(codes.Aborted, "stale")
		}
		today := catalog.Day(now)
		if _, err := tx.Exec(ctx, `INSERT INTO module_checks (offering_id, day, done_by, done_at) VALUES ($1::uuid, $2::date, $3::uuid, $4)`, h.ID, dateText(today), p.UserID, now); err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		for _, c := range missing {
			if _, err := tx.Exec(ctx, `INSERT INTO module_ticks (offering_id, day, student_id, here, marked_by, marked_at) VALUES ($1::uuid, $2::date, $3::uuid, false, $4::uuid, $5)`,
				h.ID, dateText(today), c.id, p.UserID, now); err != nil {
				return err
			}
			if err := h.tell(ctx, tx, batch, c, ""); err != nil {
				return err
			}
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		return changed(ctx, tx, now, today, h.epoch)
	})
	if err != nil {
		return nil, s.done("finishing the check-in of a module", err)
	}
	s.woken()
	return out, nil
}
