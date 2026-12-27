package yearrpc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear/yearrpc"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *yearrpc.Service
	ctx  context.Context // Andrea, the secretary
	year string
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	if err := settings.SaveCalendar(context.Background(), pool, day(2027, 1, 11), settings.Calendar{First: day(2027, 8, 16), Last: day(2028, 7, 7)}); err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: pool, svc: yearrpc.NewService(pool, clocktest.NewFakeClock(testfx.FixtureStart()), slog.New(slog.NewTextHandler(io.Discard, nil))), ctx: as(t, pool, seed.Andrea)}
	s.year = s.text(`SELECT academic_year_id::text FROM academic_years WHERE NOT year_released(academic_year_id)`)
	return s
}

func (s *site) text(sql string, args ...any) string {
	s.t.Helper()
	var out string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (s *site) list(ctx context.Context) *corev1.ListYearStudentsResponse {
	s.t.Helper()
	out, err := s.svc.ListYearStudents(ctx, &corev1.ListYearStudentsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func find(list *corev1.ListYearStudentsResponse, first string) *corev1.YearStudent {
	for _, s := range list.GetStudents() {
		if s.GetFirstName() == first {
			return s
		}
	}
	return nil
}

func key() string { return uuid.New().String() }

func refused(err error, code codes.Code, message string) bool {
	return status.Code(err) == code && status.Convert(err).Message() == message
}

// UJ-07.S20, S6 (Go side): what the page of the children reads and saves.
func TestYearStudents(t *testing.T) {
	s := newSite(t)
	before := s.list(s.ctx)
	if len(before.GetStudents()) != 55 || before.GetYearName() != "2027/28" || len(before.GetClasses()) != 5 || len(before.GetLevels()) != 4 || len(before.GetCoaches()) == 0 {
		t.Fatalf("%d children, %d classes, %d levels, %d coaches", len(before.GetStudents()), len(before.GetClasses()), len(before.GetLevels()), len(before.GetCoaches()))
	}
	mara, jonas := find(before, "Mara"), find(before, "Jonas")
	if mara.GetState() != corev1.YearStudentState_YEAR_STUDENT_STATE_STAYS || mara.GetToday().GetGrade() != 2 || mara.GetNext().GetGrade() != 3 || mara.GetNext().GetClassName() != "Basisstufe" ||
		mara.GetNext().GetLevelName() == mara.GetToday().GetLevelName() || mara.GetProposal().GetCoachName() != "Miriam Hofer" || mara.GetVersion() != 0 || mara.GetChoice().Goes != nil {
		t.Errorf("Mara: %v", mara)
	}
	if jonas.GetState() != corev1.YearStudentState_YEAR_STUDENT_STATE_FINISHES || !jonas.GetProposalFinishes() {
		t.Errorf("Jonas: %v", jonas)
	}
	lang := s.text(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND roles & 4 <> 0`)
	k := key()
	req := &corev1.SaveYearStudentsRequest{IdempotencyKey: k, YearId: s.year, Students: []*corev1.YearStudentSave{
		{StudentId: mara.GetStudentId(), Choice: &corev1.YearChoice{Grade: proto.Int32(2), CoachUserId: &lang}}, {StudentId: jonas.GetStudentId(), Choice: &corev1.YearChoice{Goes: proto.Bool(false)}}}}
	saved, err := s.svc.SaveYearStudents(s.ctx, req)
	if err != nil || len(saved.GetVersions()) != 2 || saved.GetVersions()[0].GetVersion() == 0 {
		t.Fatalf("saving: %v %v", saved, err)
	}
	// The same call again answers the same and does nothing.
	if again, err := s.svc.SaveYearStudents(s.ctx, req); err != nil || !proto.Equal(again, saved) {
		t.Errorf("the call again: %v %v", again, err)
	}
	one, err := s.svc.ListYearStudents(s.ctx, &corev1.ListYearStudentsRequest{StudentId: mara.GetStudentId()})
	if err != nil || len(one.GetStudents()) != 1 {
		t.Fatal(err)
	}
	if got := one.GetStudents()[0]; got.GetChoice().GetGrade() != 2 || got.GetChoice().GetCoachUserId() != lang || got.GetNext().GetCoachName() != "Petra Lang" || got.GetNext().GetGrade() != 2 ||
		got.GetSetByName() != "Andrea Brunner" || got.GetSetAt() == nil || got.GetProposal().GetGrade() != 3 {
		t.Errorf("Mara after the save: %v", got)
	}
	if got := find(s.list(s.ctx), "Jonas"); got.GetState() != corev1.YearStudentState_YEAR_STUDENT_STATE_STAYS || got.GetChoice().Goes == nil || got.GetChoice().GetGoes() {
		t.Errorf("Jonas after the save: %v", got)
	}
	// One event for the office, with the year and nothing else.
	if got := s.text(`SELECT string_agg(scopes::text || ' ' || length(payload), ',') FROM domain_events WHERE type = $1 AND entity_id = $2::uuid`, yearrpc.EventType, s.year); got != "{office} 0" {
		t.Errorf("the events: %s", got)
	}
	call := func(year string, saves ...*corev1.YearStudentSave) error {
		_, err := s.svc.SaveYearStudents(s.ctx, &corev1.SaveYearStudentsRequest{IdempotencyKey: key(), YearId: year, Students: saves})
		return err
	}
	x := &corev1.YearStudentSave{StudentId: mara.GetStudentId(), Choice: &corev1.YearChoice{Goes: proto.Bool(true)}}
	current := s.text(`SELECT academic_year_id::text FROM academic_years WHERE year_released(academic_year_id)`)
	for name, c := range map[string]struct {
		err     error
		code    codes.Code
		message string
	}{
		"nobody":            {call(s.year), codes.InvalidArgument, "students"},
		"twice":             {call(s.year, x, &corev1.YearStudentSave{StudentId: strings.ToUpper(x.StudentId)}), codes.InvalidArgument, "students"},
		"an old version":    {call(s.year, x), codes.Aborted, "stale"},
		"the current year":  {call(current, x), codes.FailedPrecondition, "year_released"},
		"no year":           {call(key(), x), codes.NotFound, "year"},
		"no such grade":     {call(s.year, &corev1.YearStudentSave{StudentId: x.StudentId, Choice: &corev1.YearChoice{Grade: proto.Int32(13)}}), codes.InvalidArgument, "grade"},
		"without a session": {func() error { _, err := s.svc.SaveYearStudents(context.Background(), req); return err }(), codes.Unauthenticated, "no session"},
	} {
		if !refused(c.err, c.code, c.message) {
			t.Errorf("%s: %v", name, c.err)
		}
	}
	for name, id := range map[string]string{"no ID": "x", "nobody": key()} {
		if _, err := s.svc.ListYearStudents(s.ctx, &corev1.ListYearStudentsRequest{StudentId: id}); !refused(err, codes.NotFound, "student") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// UJ-07.S28 (Go side): a child who enters is only in the new year; her mother is known, linked from the first day on, and in no number of today.
func TestAddYearStudent(t *testing.T) {
	s := newSite(t)
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	before, err := people.CountAttention(context.Background(), s.pool, today)
	if err != nil {
		t.Fatal(err)
	}
	basis := s.text(`SELECT class_id::text FROM classes WHERE academic_year_id = $1::uuid AND name = 'Basisstufe'`, s.year)
	req := func(edit func(*corev1.AddYearStudentRequest)) *corev1.AddYearStudentRequest {
		r := &corev1.AddYearStudentRequest{IdempotencyKey: key(), YearId: s.year, FirstName: "Noa", LastName: "Zimmerli", BirthDate: &commonv1.LocalDate{Year: 2022, Month: 2, Day: 14}, Grade: 1,
			ClassId: basis, Locale: "de-CH", GuardianFirstName: "Vera", GuardianLastName: "Zimmerli", GuardianEmail: "vera.zimmerli@example.ch"}
		edit(r)
		return r
	}
	added, err := s.svc.AddYearStudent(s.ctx, req(func(*corev1.AddYearStudentRequest) {}))
	if err != nil {
		t.Fatal(err)
	}
	noa := find(s.list(s.ctx), "Noa")
	if noa.GetStudentId() != added.GetStudentId() || noa.GetState() != corev1.YearStudentState_YEAR_STUDENT_STATE_ENTERS || noa.GetNext().GetClassName() != "Basisstufe" ||
		noa.GetNext().GetCoachName() != "Miriam Hofer" || noa.GetToday() != nil || noa.GetIncomplete() {
		t.Errorf("Noa: %v", noa)
	}
	if noa.GetGuardianName() != "Vera Zimmerli" || noa.GetGuardianEmail() != "vera.zimmerli@example.ch" {
		t.Errorf("her mother: %v", noa)
	}
	if n := s.text(`SELECT count(*)::text FROM users WHERE last_name = 'Zimmerli'`); n != "0" {
		t.Errorf("%s accounts for a family that waits", n)
	}
	after, err := people.CountAttention(context.Background(), s.pool, today)
	if err != nil || after != before {
		t.Errorf("the numbers of today: %+v, before %+v, %v", after, before, err)
	}
	if n := s.text(`SELECT ((SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid) + (SELECT count(*) FROM notifications))::text`, added.GetStudentId()); n != "0" {
		t.Errorf("%s enrolments and notices", n)
	}
	// Without a guardian and a date of birth she is in the year too, and marked.
	if _, err := s.svc.AddYearStudent(s.ctx, req(func(r *corev1.AddYearStudentRequest) {
		r.FirstName, r.BirthDate, r.ClassId, r.GuardianEmail, r.GuardianFirstName, r.GuardianLastName, r.FirstDay = "Ilan", nil, "", "", "", "", &commonv1.LocalDate{Year: 2027, Month: 10, Day: 25}
	})); err != nil {
		t.Fatal(err)
	}
	if got := find(s.list(s.ctx), "Ilan"); !got.GetIncomplete() || got.GetFirstDay().GetMonth() != 10 {
		t.Errorf("Ilan: %v", got)
	}
	// UJ-19.S52: one who came for a trial is taken over; twice she is not.
	trial := s.text(`INSERT INTO trial_children (first_name, last_name, first_day, last_day, entered_at) VALUES ('Lina', 'Baumann', '2027-03-03', '2027-03-05', '2027-01-11') RETURNING trial_child_id::text`)
	lina := func(r *corev1.AddYearStudentRequest) {
		r.FirstName, r.LastName, r.GuardianEmail, r.TrialChildId, r.FirstDay = "Lina", "Baumann", "eva.baumann@example.ch", &trial, &commonv1.LocalDate{Year: 2027, Month: 8, Day: 23}
		r.GuardianTrialAddress = true
	}
	if _, err := s.svc.AddYearStudent(s.ctx, req(func(r *corev1.AddYearStudentRequest) { lina(r); r.FirstDay = nil })); !refused(err, codes.InvalidArgument, "first_day") {
		t.Errorf("a trial child without a first day: %v", err)
	}
	entered, err := s.svc.AddYearStudent(s.ctx, req(lina))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.text(`SELECT student_id::text FROM trial_children`); got != entered.GetStudentId() {
		t.Errorf("the trial child became %s", got)
	}
	if got := s.text(`SELECT concat_ws(' ', first_day, guardian_trial_address) FROM student_entries WHERE student_id = $1::uuid`, entered.GetStudentId()); got != "2027-08-23 t" {
		t.Errorf("what the entry keeps: %s", got)
	}
	if _, err := s.svc.AddYearStudent(s.ctx, req(lina)); status.Code(err) != codes.NotFound {
		t.Errorf("a trial child who is enrolled: %v", err)
	}
	for field, edit := range map[string]func(*corev1.AddYearStudentRequest){
		"birth_date": func(r *corev1.AddYearStudentRequest) {
			r.BirthDate = &commonv1.LocalDate{Year: 2022, Month: 2, Day: 30}
		},
		"first_day":      func(r *corev1.AddYearStudentRequest) { r.FirstDay = &commonv1.LocalDate{Year: 2027, Month: 6, Day: 1} },
		"locale":         func(r *corev1.AddYearStudentRequest) { r.Locale = "" },
		"first_name":     func(r *corev1.AddYearStudentRequest) { r.FirstName = " " },
		"grade":          func(r *corev1.AddYearStudentRequest) { r.Grade = 13 },
		"class_id":       func(r *corev1.AddYearStudentRequest) { r.ClassId = key() },
		"guardian_email": func(r *corev1.AddYearStudentRequest) { r.GuardianEmail = "vera" },
	} {
		if _, err := s.svc.AddYearStudent(s.ctx, req(edit)); !refused(err, codes.InvalidArgument, field) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if _, err := s.svc.AddYearStudent(s.ctx, req(func(r *corev1.AddYearStudentRequest) { r.FirstDay = &commonv1.LocalDate{Year: 2027, Month: 13, Day: 1} })); !refused(err, codes.InvalidArgument, "first_day") {
		t.Errorf("no day: %v", err)
	}
	taken := s.text(`SELECT email::text FROM users WHERE roles & 2 <> 0 ORDER BY email LIMIT 1`)
	if _, err := s.svc.AddYearStudent(s.ctx, req(func(r *corev1.AddYearStudentRequest) { r.GuardianEmail = taken })); !refused(err, codes.AlreadyExists, "email") {
		t.Errorf("the address of a student: %v", err)
	}
	if _, err := s.svc.AddYearStudent(s.ctx, req(func(r *corev1.AddYearStudentRequest) { r.YearId = key() })); !refused(err, codes.NotFound, "year") {
		t.Errorf("no year: %v", err)
	}
	if n := s.text(`SELECT count(*)::text FROM students WHERE last_name = 'Zimmerli'`); n != "2" {
		t.Errorf("%s children after the refusals", n)
	}
}

// UJ-07.S22, E27 (Go side): groups, classes, the reset and the empty year, over the calls of the page.
func TestYearClassesAndReset(t *testing.T) {
	s := newSite(t)
	admin := as(t, s.pool, seed.Karin)
	y := func() *corev1.YearPreparation {
		t.Helper()
		out, err := s.svc.GetYearPreparation(s.ctx, &corev1.GetYearPreparationRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.GetPreparation()
	}
	made, err := s.svc.SaveYearClass(s.ctx, &corev1.SaveYearClassRequest{IdempotencyKey: key(), YearId: s.year, Fields: &corev1.YearClassFields{Name: "OS 9", Places: 3}})
	if err != nil {
		t.Fatal(err)
	}
	var group *corev1.YearGroup
	for _, g := range y().GetGroups() {
		if g.GetFromClassName() == "OS 7/8" && g.GetGrade() == 11 {
			group = g
		}
	}
	move := &corev1.SetYearClassMoveRequest{IdempotencyKey: key(), YearId: s.year, FromClassId: group.GetFromClassId(), Grade: 11, ToClassId: made.GetClassId(), Version: group.GetVersion()}
	moved, err := s.svc.SetYearClassMove(s.ctx, move)
	if err != nil || moved.GetVersion() == group.GetVersion() {
		t.Fatalf("moving a group: %v %v", moved, err)
	}
	move.IdempotencyKey = key()
	if _, err := s.svc.SetYearClassMove(s.ctx, move); !refused(err, codes.Aborted, "stale") {
		t.Errorf("an old version: %v", err)
	}
	fields := &corev1.YearClassFields{Name: "OS 9", Places: 4}
	if _, err := s.svc.SaveYearClass(s.ctx, &corev1.SaveYearClassRequest{IdempotencyKey: key(), YearId: s.year, ClassId: made.GetClassId(), Fields: fields, Opened: &corev1.YearClassFields{Name: "OS 9"}}); !refused(err, codes.Aborted, "stale") {
		t.Errorf("a class somebody else saved: %v", err)
	}
	if _, err := s.svc.SaveYearClass(s.ctx, &corev1.SaveYearClassRequest{IdempotencyKey: key(), YearId: s.year, ClassId: made.GetClassId(), Fields: fields, Opened: &corev1.YearClassFields{Name: "OS 9", Places: 3}}); err != nil {
		t.Error(err)
	}
	remove := func(id string) error {
		_, err := s.svc.RemoveYearClass(s.ctx, &corev1.RemoveYearClassRequest{IdempotencyKey: key(), YearId: s.year, ClassId: id})
		return err
	}
	if err := remove(made.GetClassId()); !refused(err, codes.FailedPrecondition, "class_used") {
		t.Errorf("a class with children: %v", err)
	}
	spare, err := s.svc.SaveYearClass(s.ctx, &corev1.SaveYearClassRequest{IdempotencyKey: key(), YearId: s.year, Fields: &corev1.YearClassFields{Name: "Werkgruppe"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := remove(spare.GetClassId()); err != nil {
		t.Error(err)
	}
	preview := func() *corev1.PreviewYearResetResponse {
		t.Helper()
		out, err := s.svc.PreviewYearReset(admin, &corev1.PreviewYearResetRequest{YearId: s.year})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if p := preview(); p.GetMoves() != 1 || p.GetClasses() != 1 || p.GetChoices() != 0 || !p.GetRemovable() {
		t.Errorf("before the reset: %v", p)
	}
	if _, err := s.svc.ResetYearPreparation(admin, &corev1.ResetYearPreparationRequest{IdempotencyKey: key(), YearId: s.year}); !refused(err, codes.Aborted, "stale") {
		t.Errorf("a reset without what was seen: %v", err)
	}
	if _, err := s.svc.ResetYearPreparation(admin, &corev1.ResetYearPreparationRequest{IdempotencyKey: key(), YearId: s.year, State: preview().GetState()}); err != nil {
		t.Fatal(err)
	}
	if p := preview(); p.GetMoves() != 0 || p.GetClasses() != 0 || len(y().GetClasses()) != 5 {
		t.Errorf("after the reset: %v", p)
	}
	if _, err := s.svc.PreviewYearReset(admin, &corev1.PreviewYearResetRequest{YearId: key()}); !refused(err, codes.NotFound, "year") {
		t.Errorf("another year: %v", err)
	}
	has, failing := true, false
	s.svc.KeptBy(func(context.Context, schoolyear.Querier, string) (bool, error) {
		if failing {
			return false, errors.New("gone")
		}
		return has, nil
	})
	seen := preview().GetState()
	drop := func() error {
		_, err := s.svc.RemoveSchoolYear(admin, &corev1.RemoveSchoolYearRequest{IdempotencyKey: key(), YearId: s.year, State: seen})
		return err
	}
	if p := preview(); p.GetRemovable() {
		t.Error("a year with an epoch is removable")
	}
	if err := drop(); !refused(err, codes.FailedPrecondition, "year_not_empty") {
		t.Errorf("a year with an epoch: %v", err)
	}
	failing = true
	if _, err := s.svc.PreviewYearReset(admin, &corev1.PreviewYearResetRequest{YearId: s.year}); status.Code(err) != codes.Internal {
		t.Errorf("a feature that cannot answer: %v", err)
	}
	has, failing = false, false
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) VALUES ($1::uuid, 'Brücke', '2028-05-26', '2028-05-26')`, s.year); err != nil {
		t.Fatal(err)
	}
	if err := drop(); !refused(err, codes.Aborted, "stale") {
		t.Errorf("a holiday she has not seen goes with the year: %v", err)
	}
	now := preview()
	if now.GetHolidays() == 0 || now.GetState() == seen {
		t.Errorf("with one more holiday: %v", now)
	}
	seen = now.GetState()
	if err := drop(); err != nil {
		t.Fatal(err)
	}
	if y() != nil {
		t.Error("the year is still there")
	}
	if _, err := s.svc.ListYearStudents(s.ctx, &corev1.ListYearStudentsRequest{}); !refused(err, codes.NotFound, "year") {
		t.Errorf("the children of no year: %v", err)
	}
	for name, err := range map[string]error{
		"the reset": func() error {
			_, err := s.svc.ResetYearPreparation(admin, &corev1.ResetYearPreparationRequest{IdempotencyKey: key(), YearId: s.year})
			return err
		}(),
		"a class": func() error {
			_, err := s.svc.SaveYearClass(s.ctx, &corev1.SaveYearClassRequest{IdempotencyKey: key(), YearId: s.year})
			return err
		}(),
	} {
		if !refused(err, codes.NotFound, "year") {
			t.Errorf("%s of no year: %v", name, err)
		}
	}
}
