// Package chores serves schulkern.core.v1.ChoreService, the chore lists of a class (*Ämtli*; slice
// 1D.1; REQ-CUST-OPS-019; UJ-19.S1, S2, S3, S20, E1). The class teacher (the school admin for every
// class) keeps the chores of the school year, assigns students of the class for whole school weeks
// and checks them week by week; the secretary and every teacher read every class; a student and her guardians with
// custody or academic view read her own chores. An assignment tells the family and, when the school
// admin made it, the class teacher (PROFILES §3, *Changes and who is informed*); a check is live
// only. Weeks are their Mondays; "today" is the injected clock in Zurich.
package chores

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event of a change (payload ChoresChanged).
var EventType = string((&corev1.ChoresChanged{}).ProtoReflect().Descriptor().FullName())

// The limits of a chore (DATA-MODEL, chores) and of the weekly grid PDF.
const (
	MaxName   = 60
	MaxNote   = 200
	MaxWeeks  = 6
	weekHours = 7 * 24 * time.Hour
)

// Service implements ChoreService.
type Service struct {
	corev1.UnimplementedChoreServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// wake starts the job runner after a commit that queued the neutral emails of notices.
	wake func()
}

// NewService returns the service. wake is the job runner's Wake (nil for none).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func()) *Service {
	if wake == nil {
		wake = func() {}
	}
	return &Service{pool: pool, clock: c, log: log, wake: wake}
}

// today is the school's date in Zurich on the injected clock.
func (s *Service) today() time.Time {
	now := s.clock.Now().In(clock.Zurich)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// Monday is the Monday of the week of a day.
func Monday(d time.Time) time.Time {
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// Week is the ISO week number of a day.
func Week(d time.Time) int {
	_, w := d.ISOWeek()
	return w
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// done maps an error of a transaction to the answer: a status error as it is, anything else is
// INTERNAL (logged without detail).
func (s *Service) done(what string, err error) error {
	if err == nil {
		return nil
	}
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return dbfail.Internal(s.log, "chores", what, err)
}

// class is a class of the current school year as the chores see it, with the caller's rights.
type class struct {
	id, name, teacher, yearID string
	from, to                  time.Time // the school year, to exclusive
	edit, read                bool
}

// Querier reads in a transaction or the pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// access reads a class of the current school year and decides: the school admin and the class
// teacher change its chores, the secretary, every teacher and care person read them (PROFILES §3, ADR-27); NOT_FOUND for no such class,
// PERMISSION_DENIED for anyone else.
func (s *Service) access(ctx context.Context, db Querier, p session.Principal, classID string, write bool) (class, error) {
	if !isUUID(classID) {
		return class{}, status.Error(codes.InvalidArgument, "class_id")
	}
	c := class{id: classID}
	err := db.QueryRow(ctx, `
		SELECT c.name, coalesce(c.class_teacher_user_id::text, ''), y.academic_year_id::text, lower(y.period), upper(y.period)
		FROM classes c JOIN academic_years y USING (academic_year_id)
		WHERE c.class_id = $1::uuid AND y.period @> $2::date`, classID, s.today().Format(time.DateOnly)).
		Scan(&c.name, &c.teacher, &c.yearID, &c.from, &c.to)
	if errors.Is(err, pgx.ErrNoRows) {
		return class{}, status.Error(codes.NotFound, "class")
	}
	if err != nil {
		return class{}, err
	}
	c.edit = p.Roles.Has(authz.RoleSchoolAdmin) || (p.Roles.Has(authz.RoleTeacher) && c.teacher == p.UserID)
	c.read = c.edit || p.Roles&(authz.RoleTeacher|authz.RoleCareStaff|authz.RoleSecretary) != 0
	if !c.read || (write && !c.edit) {
		return class{}, status.Error(codes.PermissionDenied, "class")
	}
	return c, nil
}

// ListChoreClasses returns the classes of the current school year whose chores the caller reads.
func (s *Service) ListChoreClasses(ctx context.Context, _ *corev1.ListChoreClassesRequest) (*corev1.ListChoreClassesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	all := p.Roles&(authz.Office|authz.RoleTeacher|authz.RoleCareStaff) != 0
	rows, err := s.pool.Query(ctx, `
		SELECT c.class_id::text, c.name, coalesce(c.class_teacher_user_id = $1::uuid, false)
		FROM classes c JOIN academic_years y USING (academic_year_id)
		WHERE y.period @> $2::date AND c.archived_at IS NULL AND ($3 OR c.class_teacher_user_id = $1::uuid)
		ORDER BY c.name`, p.UserID, s.today().Format(time.DateOnly), all)
	if err != nil {
		return nil, s.done("listing classes", err)
	}
	out := &corev1.ListChoreClassesResponse{}
	var id, name string
	var own bool
	_, err = pgx.ForEachRow(rows, []any{&id, &name, &own}, func() error {
		out.Classes = append(out.Classes, &corev1.ChoreClass{ClassId: id, Name: name,
			Editable: p.Roles.Has(authz.RoleSchoolAdmin) || (own && p.Roles.Has(authz.RoleTeacher))})
		return nil
	})
	if err != nil {
		return nil, s.done("listing classes", err)
	}
	return out, nil
}

// GetClassChores returns the class view: the active chores and the students with their assignments.
func (s *Service) GetClassChores(ctx context.Context, req *corev1.GetClassChoresRequest) (*corev1.GetClassChoresResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.GetClassChoresResponse{}
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		c, err := s.access(ctx, tx, p, req.GetClassId(), false)
		if err != nil {
			return err
		}
		out.ClassId, out.ClassName, out.Editable = c.id, c.name, c.edit
		rows, err := tx.Query(ctx, `
			SELECT chore_id::text, name, note FROM chores
			WHERE class_id = $1::uuid AND academic_year_id = $2::uuid AND archived_at IS NULL ORDER BY name`, c.id, c.yearID)
		if err != nil {
			return err
		}
		var ch corev1.Chore
		if _, err := pgx.ForEachRow(rows, []any{&ch.Id, &ch.Name, &ch.Note}, func() error {
			out.Chores = append(out.Chores, &corev1.Chore{Id: ch.Id, Name: ch.Name, Note: ch.Note})
			return nil
		}); err != nil {
			return err
		}
		out.Students, err = s.classStudents(ctx, tx, c)
		return err
	})
	if err != nil {
		return nil, s.done("reading the class", err)
	}
	return out, nil
}

// classStudents reads the students of the class today with their assignments of the class's chores.
func (s *Service) classStudents(ctx context.Context, db Querier, c class) ([]*corev1.ChoreStudent, error) {
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.last_name
		FROM student_enrollments e JOIN students s USING (student_id)
		WHERE e.class_id = $1::uuid AND e.active_period @> $2::date
		ORDER BY s.last_name, s.first_name, s.student_id`, c.id, s.today().Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	students, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChoreStudent, error) {
		var st corev1.ChoreStudent
		return &st, r.Scan(&st.StudentId, &st.FirstName, &st.LastName)
	})
	if err != nil {
		return nil, err
	}
	return students, assignments(ctx, db, students, `ch.class_id = $2::uuid`, c.id)
}

// assignments fills the students' assignments of the chores the condition selects ($1 the student
// IDs, $2 its argument), with their checks and the count of nicht erledigt.
func assignments(ctx context.Context, db Querier, students []*corev1.ChoreStudent, cond string, arg any) error {
	if len(students) == 0 {
		return nil
	}
	ids := make([]string, len(students))
	byID := map[string]*corev1.ChoreStudent{}
	for i, st := range students {
		ids[i] = st.StudentId
		byID[st.StudentId] = st
	}
	rows, err := db.Query(ctx, `
		SELECT a.assignment_id::text, a.student_id::text, ch.chore_id::text, ch.name, ch.note, ch.archived_at IS NOT NULL,
		       a.first_week, a.last_week,
		       coalesce(array_agg(k.week_start ORDER BY k.week_start) FILTER (WHERE k.week_start IS NOT NULL), '{}'),
		       coalesce(array_agg(k.done ORDER BY k.week_start) FILTER (WHERE k.week_start IS NOT NULL), '{}')
		FROM chore_assignments a JOIN chores ch USING (chore_id)
		LEFT JOIN chore_checks k USING (assignment_id)
		WHERE a.student_id = ANY($1::uuid[]) AND `+cond+`
		GROUP BY a.assignment_id, a.student_id, a.first_week, a.last_week, ch.chore_id
		ORDER BY a.first_week, ch.name, a.assignment_id`, ids, arg)
	if err != nil {
		return err
	}
	var a corev1.ChoreAssignment
	var student string
	var first, last time.Time
	var weeks []time.Time
	var dones []bool
	_, err = pgx.ForEachRow(rows, []any{&a.Id, &student, &a.ChoreId, &a.ChoreName, &a.Note, &a.ChoreArchived, &first, &last, &weeks, &dones}, func() error {
		out := &corev1.ChoreAssignment{Id: a.Id, ChoreId: a.ChoreId, ChoreName: a.ChoreName, Note: a.Note, ChoreArchived: a.ChoreArchived,
			FirstWeek: date(first), LastWeek: date(last)}
		st := byID[student]
		for i, w := range weeks {
			out.Checks = append(out.Checks, &corev1.ChoreCheck{WeekStart: date(w), Done: dones[i]})
			if !dones[i] {
				st.NotDone++
			}
		}
		st.Assignments = append(st.Assignments, out)
		return nil
	})
	return err
}

// ListFamilyChores returns the caller's own chores and those of her children (custody or academic
// view, not information only) in the current school year.
func (s *Service) ListFamilyChores(ctx context.Context, _ *corev1.ListFamilyChoresRequest) (*corev1.ListFamilyChoresResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	today := s.today().Format(time.DateOnly)
	out := &corev1.ListFamilyChoresResponse{}
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT s.student_id::text, s.first_name, s.last_name FROM students s
			WHERE s.user_id = $1::uuid OR EXISTS (
				SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
				WHERE sg.student_id = s.student_id AND g.user_id = $1::uuid AND sg.valid_period @> $2::date
				  AND NOT sg.info_only AND (sg.custody OR sg.academic_view))
			ORDER BY s.first_name, s.last_name, s.student_id`, p.UserID, today)
		if err != nil {
			return err
		}
		if out.Students, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChoreStudent, error) {
			var st corev1.ChoreStudent
			return &st, r.Scan(&st.StudentId, &st.FirstName, &st.LastName)
		}); err != nil {
			return err
		}
		return assignments(ctx, tx, out.Students,
			`ch.academic_year_id = (SELECT academic_year_id FROM academic_years WHERE period @> $2::date)`, today)
	})
	if err != nil {
		return nil, s.done("reading the family's chores", err)
	}
	return out, nil
}

// command runs a change once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in
// processed_commands in the change's own transaction, so a repeated request gets the first answer.
// after runs once the change committed.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message,
	do func(tx pgx.Tx, now time.Time) error) error {
	if !isUUID(key) {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return status.Error(codes.InvalidArgument, "idempotency_key")
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		if err := people.AskAgain(ctx, tx); err != nil {
			return err
		}
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// changed writes the live event of a change: to the class teacher, the office and the given accounts.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, c class, entityID string, version int64, userIDs ...string) error {
	payload, err := proto.Marshal(&corev1.ChoresChanged{ClassId: c.id})
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, id := range append(userIDs, c.teacher) {
		if id != "" && !slices.Contains(scopes, events.UserScope(id)) {
			scopes = append(scopes, events.UserScope(id))
		}
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: entityID, RowVersion: version, Payload: payload})
}

// AddChore adds a chore to a class of the current school year.
func (s *Service) AddChore(ctx context.Context, req *corev1.AddChoreRequest) (*corev1.AddChoreResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	name, note := strings.TrimSpace(req.GetName()), strings.TrimSpace(req.GetNote())
	if name == "" || utf8.RuneCountInString(name) > MaxName {
		return nil, status.Error(codes.InvalidArgument, "name")
	}
	if utf8.RuneCountInString(note) > MaxNote {
		return nil, status.Error(codes.InvalidArgument, "note")
	}
	out := &corev1.AddChoreResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "AddChore", out, func(tx pgx.Tx, now time.Time) error {
		c, err := s.access(ctx, tx, p, req.GetClassId(), true)
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO chores (class_id, academic_year_id, name, note, created_by, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid, $6) RETURNING chore_id::text`, c.id, c.yearID, name, note, p.UserID, now).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return status.Error(codes.AlreadyExists, "name")
		}
		if err != nil {
			return err
		}
		out.Chore = &corev1.Chore{Id: id, Name: name, Note: note}
		return changed(ctx, tx, now, c, id, 1)
	})
	if err != nil {
		return nil, s.done("adding a chore", err)
	}
	return out, nil
}

// chore is a chore with its class, read for a change.
type chore struct {
	id, name string
	archived bool
	version  int64
	class    class
}

// loadChore reads a chore of the current school year and checks the caller's right to change it.
func (s *Service) loadChore(ctx context.Context, tx pgx.Tx, p session.Principal, choreID string) (chore, error) {
	if !isUUID(choreID) {
		return chore{}, status.Error(codes.InvalidArgument, "chore_id")
	}
	ch := chore{id: choreID}
	var classID string
	err := tx.QueryRow(ctx, `
		SELECT class_id::text, name, archived_at IS NOT NULL, row_version FROM chores WHERE chore_id = $1::uuid FOR UPDATE`, choreID).
		Scan(&classID, &ch.name, &ch.archived, &ch.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return chore{}, status.Error(codes.NotFound, "chore")
	}
	if err != nil {
		return chore{}, err
	}
	ch.class, err = s.access(ctx, tx, p, classID, true)
	return ch, err
}

// family are the accounts that hear of a student's chores: her own and those of the guardians who are told about her today (guardian_is_told).
func family(ctx context.Context, db Querier, studentID string, today time.Time) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL
		UNION
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		ORDER BY 1`, studentID, today.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// week reads a week's Monday; ok is false for anything else.
func week(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil {
		return time.Time{}, false
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	ok := d.GetYear() >= 1900 && d.GetYear() <= 9999 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) &&
		t.Day() == int(d.GetDay()) && t.Weekday() == time.Monday
	return t, ok
}

func date(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// AssignChore assigns a student of the chore's class for whole school weeks and tells the family and
// the class teacher (the actor is never told).
func (s *Service) AssignChore(ctx context.Context, req *corev1.AssignChoreRequest) (*corev1.AssignChoreResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	first, ok1 := week(req.GetFirstWeek())
	last, ok2 := week(req.GetLastWeek())
	if !ok1 || !ok2 || last.Before(first) {
		return nil, status.Error(codes.InvalidArgument, "weeks")
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	today := s.today()
	out := &corev1.AssignChoreResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "AssignChore", out, func(tx pgx.Tx, now time.Time) error {
		ch, err := s.loadChore(ctx, tx, p, req.GetChoreId())
		if err != nil {
			return err
		}
		if ch.archived {
			return status.Error(codes.FailedPrecondition, "archived")
		}
		// The weeks lie in the school year (its first Monday on or before the first day).
		if first.Before(Monday(ch.class.from)) || !last.Before(ch.class.to) {
			return status.Error(codes.InvalidArgument, "weeks")
		}
		var member bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM student_enrollments
			               WHERE student_id = $1::uuid AND class_id = $2::uuid AND active_period @> $3::date)`,
			req.GetStudentId(), ch.class.id, today.Format(time.DateOnly)).Scan(&member); err != nil {
			return err
		}
		if !member {
			return status.Error(codes.FailedPrecondition, "not_in_class")
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO chore_assignments (chore_id, student_id, first_week, last_week, created_by, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid, $6) RETURNING assignment_id::text`,
			ch.id, req.GetStudentId(), first, last, p.UserID, now).Scan(&out.AssignmentId); err != nil {
			return err
		}
		fam, err := family(ctx, tx, req.GetStudentId(), today)
		if err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		if _, err := batch.Add(ctx, tx, notify.Notice{
			Kind: notify.KindChoreAssigned, SubjectKind: notify.SubjectStudent, SubjectID: req.GetStudentId(),
			Params: notify.Params{Before: strconv.Itoa(Week(first)) + "-" + strconv.Itoa(Week(last)), After: ch.name},
		}, append(fam, ch.class.teacher)...); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		return changed(ctx, tx, now, ch.class, out.AssignmentId, 1, fam...)
	})
	if err != nil {
		return nil, s.done("assigning a chore", err)
	}
	s.wake()
	return out, nil
}

// SetChoreCheck marks a week of an assignment erledigt or nicht erledigt: live only.
func (s *Service) SetChoreCheck(ctx context.Context, req *corev1.SetChoreCheckRequest) (*corev1.SetChoreCheckResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetAssignmentId()) {
		return nil, status.Error(codes.InvalidArgument, "assignment_id")
	}
	w, ok := week(req.GetWeekStart())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "week_start")
	}
	today := s.today()
	out := &corev1.SetChoreCheckResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetChoreCheck", out, func(tx pgx.Tx, now time.Time) error {
		var choreID, studentID string
		var first, last time.Time
		err := tx.QueryRow(ctx, `
			SELECT chore_id::text, student_id::text, first_week, last_week FROM chore_assignments WHERE assignment_id = $1::uuid`,
			req.GetAssignmentId()).Scan(&choreID, &studentID, &first, &last)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "assignment")
		}
		if err != nil {
			return err
		}
		ch, err := s.loadChore(ctx, tx, p, choreID)
		if err != nil {
			return err
		}
		if w.Before(first) || w.After(last) {
			return status.Error(codes.FailedPrecondition, "outside_assignment")
		}
		if w.After(Monday(today)) {
			return status.Error(codes.FailedPrecondition, "week_not_started")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO chore_checks (assignment_id, week_start, done, checked_by, checked_at)
			VALUES ($1::uuid, $2, $3, $4::uuid, $5)
			ON CONFLICT (assignment_id, week_start) DO UPDATE SET done = EXCLUDED.done, checked_by = EXCLUDED.checked_by, checked_at = EXCLUDED.checked_at`,
			req.GetAssignmentId(), w, req.GetDone(), p.UserID, now); err != nil {
			return err
		}
		var version int64
		if err := tx.QueryRow(ctx, `
			UPDATE chore_assignments SET row_version = row_version + 1 WHERE assignment_id = $1::uuid RETURNING row_version`,
			req.GetAssignmentId()).Scan(&version); err != nil {
			return err
		}
		fam, err := family(ctx, tx, studentID, today)
		if err != nil {
			return err
		}
		return changed(ctx, tx, now, ch.class, req.GetAssignmentId(), version, fam...)
	})
	if err != nil {
		return nil, s.done("checking a chore", err)
	}
	return out, nil
}

// RemoveChore takes a chore off the active list: archived when it has checks, deleted otherwise.
func (s *Service) RemoveChore(ctx context.Context, req *corev1.RemoveChoreRequest) (*corev1.RemoveChoreResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveChoreResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveChore", out, func(tx pgx.Tx, now time.Time) error {
		ch, err := s.loadChore(ctx, tx, p, req.GetChoreId())
		if err != nil {
			return err
		}
		if ch.archived {
			out.Archived = true
			return nil
		}
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM chore_checks k JOIN chore_assignments a USING (assignment_id) WHERE a.chore_id = $1::uuid)`,
			ch.id).Scan(&out.Archived); err != nil {
			return err
		}
		if out.Archived {
			_, err = tx.Exec(ctx, `UPDATE chores SET archived_at = $2, row_version = row_version + 1 WHERE chore_id = $1::uuid`, ch.id, now)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM chores WHERE chore_id = $1::uuid`, ch.id)
		}
		if err != nil {
			return err
		}
		return changed(ctx, tx, now, ch.class, ch.id, ch.version+1)
	})
	if err != nil {
		return nil, s.done("removing a chore", err)
	}
	return out, nil
}

// errWeeks is the answer to a grid of no weeks or more than MaxWeeks.
var errWeeks = status.Error(codes.InvalidArgument, "weeks")

// ExportChoreGrid returns the weekly grid of a class as an A4 portrait PDF.
func (s *Service) ExportChoreGrid(ctx context.Context, req *corev1.ExportChoreGridRequest) (*corev1.ExportChoreGridResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	first, ok1 := week(req.GetFirstWeek())
	last, ok2 := week(req.GetLastWeek())
	if !ok1 || !ok2 || last.Before(first) || last.Sub(first) >= MaxWeeks*weekHours {
		return nil, errWeeks
	}
	var out *corev1.ExportChoreGridResponse
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		c, err := s.access(ctx, tx, p, req.GetClassId(), false)
		if err != nil {
			return err
		}
		students, err := s.classStudents(ctx, tx, c)
		if err != nil {
			return err
		}
		var locale, school string
		if err := tx.QueryRow(ctx, `
			SELECT u.preferred_locale, coalesce((SELECT name FROM school_settings LIMIT 1), '')
			FROM users u WHERE u.user_id = $1::uuid`, p.UserID).Scan(&locale, &school); err != nil {
			return err
		}
		doc, err := grid(locale, school, c.name, first, last, students)
		if err != nil {
			return err
		}
		out = &corev1.ExportChoreGridResponse{Pdf: doc,
			FileName: fmt.Sprintf("chores-%d-w%02d-%02d.pdf", first.Year(), Week(first), Week(last))}
		return nil
	})
	if err != nil {
		return nil, s.done("the weekly grid", err)
	}
	return out, nil
}
