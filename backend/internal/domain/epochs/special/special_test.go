package special_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/calendar"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	none       = epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_UNSPECIFIED
	pending    = epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_PENDING
	requested  = epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_REQUESTED
	confirmed  = epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_CONFIRMED
	waitlisted = epochsv1.SpecialEnrolmentState_SPECIAL_ENROLMENT_STATE_WAITLISTED
)

const middle, primary = "5./6. Klasse", "3./4. Klasse"

// site is the seeded school on 6 October 2026, with Epoch 2 (26.10. to 18.12.2026) ahead. The special week of the tests is 9 to 13 November.
type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *special.Service
	plans *plans.Service
	off   *offerings.Service
	sheet *daysheet.Service
	epoch string
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = p
	s := &site{t: t, pool: pool, clock: clk, plans: p, off: off, sheet: daysheet.NewService(pool, clk, log),
		svc: special.NewService(command.Runner{Feature: "epochs", Pool: pool, Clock: clk, Log: log})}
	s.epoch = s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2 ORDER BY active_period LIMIT 1`)
	return s
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func (s *site) staff(role authz.Role) context.Context {
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

func (s *site) user(name string) string {
	return s.id(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) student(name string) string {
	return s.id(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) parent(student string) string {
	return s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.custody AND u.status = 'ACTIVE' ORDER BY g.user_id LIMIT 1`, student)
}

func (s *site) class(name string) string {
	return s.id(`SELECT class_id::text FROM classes WHERE name = $1 ORDER BY class_id LIMIT 1`, name)
}

func code(err error) codes.Code { return status.Code(err) }

func key() string { return uuid.New().String() }

func date(m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: 2026, Month: int32(m), Day: int32(d)}
}

func (s *site) at(m, d, h int) {
	s.clock.Set(time.Date(2026, time.Month(m), d, h, 0, 0, 0, clock.Zurich))
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func refused[T any](t *testing.T, what string, code codes.Code, message string) func(T, error) {
	return func(_ T, err error) {
		t.Helper()
		if status.Code(err) != code || status.Convert(err).Message() != message {
			t.Errorf("%s: %v, want %s %q", what, err, code, message)
		}
	}
}

// week are the fields of the special week, for a class.
func (s *site) week(classes ...string) *epochsv1.SpecialDayFields {
	f := &epochsv1.SpecialDayFields{EpochId: s.epoch, Name: "Projektwoche Wald", FirstDay: date(11, 9), LastDay: date(11, 13), InYearReport: true,
		Times:       []*epochsv1.SpecialDayTime{{StartsAt: "08:00", EndsAt: "12:00"}, {Weekday: 3, StartsAt: "13:30", EndsAt: "15:30"}},
		WindowOpens: timestamppb.New(time.Date(2026, 10, 12, 8, 0, 0, 0, clock.Zurich)), WindowCloses: timestamppb.New(time.Date(2026, 10, 16, 18, 0, 0, 0, clock.Zurich))}
	for _, c := range classes {
		f.ClassIds = append(f.ClassIds, s.class(c))
	}
	return f
}

func (s *site) save(ctx context.Context, old *epochsv1.SpecialDay, f *epochsv1.SpecialDayFields) (*epochsv1.SpecialDay, error) {
	out, err := s.svc.SaveSpecialDay(ctx, &epochsv1.SaveSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: old.GetId(), RowVersion: old.GetRowVersion(), Fields: f})
	return out.GetDay(), err
}

func (s *site) release(ctx context.Context, d *epochsv1.SpecialDay) (*epochsv1.SpecialDay, error) {
	out, err := s.svc.ReleaseSpecialDay(ctx, &epochsv1.ReleaseSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion})
	return out.GetDay(), err
}

func offer(title string, max int32, days ...*commonv1.LocalDate) *epochsv1.SpecialOfferingFields {
	return &epochsv1.SpecialOfferingFields{Title: title, Days: days, StartsAt: "08:00", EndsAt: "12:00", MaxParticipants: max}
}

func (s *site) offer(ctx context.Context, d *epochsv1.SpecialDay, f *epochsv1.SpecialOfferingFields) *epochsv1.SpecialOffering {
	s.t.Helper()
	made := must[*epochsv1.SaveSpecialOfferingResponse](s.t)(s.svc.SaveSpecialOffering(ctx, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, Fields: f}))
	return must[*epochsv1.ReleaseSpecialOfferingResponse](s.t)(s.svc.ReleaseSpecialOffering(ctx, &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, RowVersion: made.Offering.RowVersion})).Offering
}

func (s *site) enrol(ctx context.Context, offering, student string, in bool) (epochsv1.SpecialEnrolmentState, error) {
	out, err := s.svc.SetSpecialEnrolment(ctx, &epochsv1.SetSpecialEnrolmentRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: student, Enrolled: in})
	return out.GetState(), err
}

// told are the kinds of the notices a person got, sorted, and forgets them.
func (s *site) told(user string) string {
	s.t.Helper()
	got := s.id(`SELECT coalesce(string_agg(replace(kind, 'epochs.special_', ''), ' ' ORDER BY kind), '') FROM notifications WHERE user_id = $1::uuid AND kind LIKE 'epochs.special_%'`, user)
	s.exec(`DELETE FROM notifications WHERE user_id = $1::uuid`, user)
	return got
}

func (s *site) draw() {
	s.t.Helper()
	rows := must[pgx.Rows](s.t)(s.pool.Query(context.Background(), `SELECT payload FROM background_jobs WHERE kind = $1 AND run_at <= $2`, special.JobDraw, s.clock.Now()))
	for _, b := range must[[][]byte](s.t)(pgx.CollectRows(rows, pgx.RowTo[[]byte])) {
		if err := s.svc.Jobs()[special.JobDraw](context.Background(), jobs.Job{Payload: b}); err != nil {
			s.t.Fatal(err)
		}
	}
}

// titles are the entries of a calendar on a day.
func (s *site) titles(student, teacher string, day int) string {
	s.t.Helper()
	q := ical.Asked{From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}
	var list []ical.Event
	var err error
	if student != "" {
		list, err = calendar.Source{}.StudentEvents(context.Background(), s.pool, q, student)
	} else {
		list, err = calendar.Source{}.TeacherEvents(context.Background(), s.pool, q, teacher)
	}
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		if z := e.Start.In(clock.Zurich); int(z.Month()) == 11 && z.Day() == day {
			out = append(out, e.Summary)
		}
	}
	return strings.Join(out, ", ")
}

// normal is an offering of Epoch 2 on Monday, 08:00 to 09:00, with the children in it.
func (s *site) normal(students ...string) (offering, teacher, title string) {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	title = "Mathematik: Prozentrechnen"
	module := s.id(`SELECT module_id::text FROM modules WHERE title = $1`, title)
	teacher = s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, title)
	made := must[*epochsv1.CreateOfferingResponse](s.t)(s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher, ModuleId: module,
		Fields: &epochsv1.OfferingFields{EpochId: s.epoch, Weekday: 1, OwnStart: "08:00", OwnEnd: "09:00"}}))
	must[*epochsv1.ReleaseOfferingResponse](s.t)(s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}))
	for _, id := range students {
		must[*epochsv1.EnrolResponse](s.t)(s.plans.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: id, OfferingId: made.Offering.Id}))
	}
	s.exec(`DELETE FROM notifications`)
	return made.Offering.Id, teacher, title
}

func (s *site) weeks(ctx context.Context, student string) []*epochsv1.SpecialWeek {
	s.t.Helper()
	return must[*epochsv1.GetSpecialWeekResponse](s.t)(s.svc.GetSpecialWeek(ctx, &epochsv1.GetSpecialWeekRequest{EpochId: s.epoch, StudentId: student})).Weeks
}

// Before the release nobody of a family finds the special week and the usual plan holds; from the release on it takes the place of the usual plan of the
// children it holds for, and of nobody else, in the calendar, on the day sheet and for the check-in; after the deletion the usual plan holds again.
// @UJ-17.E230
func TestSpecialDay_takesThePlaceOfThePlan(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	emma, leo := s.student("Emma Vogel"), s.student("Leo Keller")
	mother, leos := s.parent(emma), s.parent(leo)
	usual, teacher, title := s.normal(emma, leo)
	petra := s.user("Petra Lang")

	d := must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))
	if d.Released || d.Children < 9 || !slices.Equal(d.Audience, []string{middle}) || len(d.Fields.Times) != 2 {
		t.Fatalf("the draft: %v", d)
	}
	hut := s.offer(s.as(petra), d, offer("Hütte bauen", 0, date(11, 9), date(11, 10)))
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(s.as(petra), hut.Id, emma, true)); got != confirmed {
		t.Fatalf("the teacher enrols: %v", got)
	}
	if got := s.told(mother); got != "" {
		t.Errorf("before the release she heard: %s", got)
	}
	if w := s.weeks(s.as(mother), emma); len(w) != 0 {
		t.Errorf("a draft is visible to a family: %v", w)
	}
	if got := s.titles(emma, "", 9); got != title {
		t.Errorf("before the release: %q", got)
	}
	asks := func() bool {
		return must[catalog.Epoch](t)(catalog.Find(context.Background(), s.pool, s.epoch)).SpecialDays
	}
	if asks() {
		t.Error("the weeks ask for a draft")
	}
	refused[epochsv1.SpecialEnrolmentState](t, "a family enrols in a draft", codes.NotFound, "offering")(s.enrol(s.as(mother), hut.Id, emma, true))

	d = must[*epochsv1.SpecialDay](t)(s.release(admin, d))
	if got := s.told(mother); got != "released" {
		t.Errorf("at the release she heard: %q", got)
	}
	if !asks() {
		t.Error("the weeks do not ask for a released special day")
	}
	if got := s.told(leos); got != "" {
		t.Errorf("the mother of another class heard: %q", got)
	}
	if w := s.weeks(s.as(mother), emma); len(w) != 1 || len(w[0].Offerings) != 1 || w[0].Offerings[0].State != confirmed || w[0].Offerings[0].Enrolled != 0 {
		t.Errorf("her week: %v", w)
	}
	if w := s.weeks(s.as(leos), leo); len(w) != 0 {
		t.Errorf("Leo's week: %v", w)
	}
	refused[*epochsv1.GetSpecialWeekResponse](t, "another mother", codes.PermissionDenied, "student")(s.svc.GetSpecialWeek(s.as(leos), &epochsv1.GetSpecialWeekRequest{EpochId: s.epoch, StudentId: emma}))
	if w := s.weeks(s.as(petra), ""); len(w) != 1 || len(w[0].Offerings) != 0 || !strings.Contains(on(w[0].Lessons, 9), "08:00 Hütte bauen") {
		t.Errorf("Petra's own week: %v", w)
	}
	for _, x := range []struct {
		what, got, want string
	}{
		{"Emma on Monday", s.titles(emma, "", 9), "Hütte bauen"}, {"Emma on Tuesday", s.titles(emma, "", 10), "Hütte bauen"}, {"Emma on Wednesday", s.titles(emma, "", 11), ""},
		{"Emma a week later", s.titles(emma, "", 16), title}, {"Leo on Monday", s.titles(leo, "", 9), title}, {"the teacher", s.titles("", teacher, 9), title}, {"Petra", s.titles("", petra, 9), "Hütte bauen"},
	} {
		if x.got != x.want {
			t.Errorf("%s: %q, want %q", x.what, x.got, x.want)
		}
	}
	s.at(11, 9, 8)
	sheet := must[*epochsv1.GetDaySheetResponse](t)(s.sheet.GetDaySheet(admin, &epochsv1.GetDaySheetRequest{Date: date(11, 9)}))
	if got := cells(sheet, emma); got != "Hütte bauen" {
		t.Errorf("Emma on the sheet: %q", got)
	}
	if got := cells(sheet, leo); got != title {
		t.Errorf("Leo on the sheet: %q", got)
	}
	in := must[*epochsv1.ListModuleCheckInsResponse](t)(s.sheet.ListModuleCheckIns(admin, &epochsv1.ListModuleCheckInsRequest{Date: date(11, 9)}))
	i := slices.IndexFunc(in.Modules, func(m *epochsv1.ModuleCheckIn) bool { return m.OfferingId == usual })
	if i < 0 || len(in.Modules[i].Children) != 1 || in.Modules[i].Children[0].StudentId != leo {
		t.Errorf("the check-in of the usual offering: %v", in.Modules)
	}
	if ok := must[bool](t)(daysheet.Teaching{}.Teaches(context.Background(), s.pool, time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC), petra, emma)); !ok {
		t.Error("Petra teaches Emma in the special week")
	}

	refused[*epochsv1.DeleteSpecialDayResponse](t, "an old version", codes.Aborted, "stale")(s.svc.DeleteSpecialDay(admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion - 1}))
	must[*epochsv1.DeleteSpecialDayResponse](t)(s.svc.DeleteSpecialDay(admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
	if got := s.told(mother); got != "ended" {
		t.Errorf("after the deletion she heard: %q", got)
	}
	if got := s.told(petra); got != "teacher_day" {
		t.Errorf("after the deletion the teacher heard: %q", got)
	}
	if got := s.titles(emma, "", 9); got != title {
		t.Errorf("after the deletion: %q", got)
	}
	// When all of its children are away, the usual offering does not take place, and its teacher has nothing.
	d = must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle, primary)))
	must[*epochsv1.SpecialDay](t)(s.release(admin, d))
	if got := s.titles("", teacher, 9); got != "" {
		t.Errorf("an offering without children: %q", got)
	}
}

func cells(sheet *epochsv1.GetDaySheetResponse, id string) string {
	seen := []string{}
	for _, p := range sheet.Students {
		for _, c := range p.Cells {
			if p.StudentId == id && !slices.Contains(seen, c.Title) {
				seen = append(seen, c.Title)
			}
		}
	}
	return strings.Join(seen, ", ")
}

// Whoever it names more closely wins: a child by her name before her class, her class before her level; and a child who changes the class follows it.
// @UJ-17.E231
func TestSpecialDay_forWhom(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	emma, leo := s.student("Emma Vogel"), s.student("Leo Keller")
	level := s.id(`SELECT student_level_id($1::uuid, '2026-11-09', '2026-10-26')::text`, emma)
	of := func(name string, change func(f *epochsv1.SpecialDayFields)) string {
		f := s.week()
		f.Name = name
		change(f)
		return must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, f)))).Id
	}
	which := func(student string) string {
		return s.id(`SELECT coalesce((SELECT name FROM special_days WHERE special_day_id = special_day_of($1::uuid, '2026-11-09')), '')`, student)
	}
	of("everybody", func(f *epochsv1.SpecialDayFields) { f.Places = []*epochsv1.SpecialDayPlace{{}} })
	if which(emma) != "everybody" || which(leo) != "everybody" {
		t.Errorf("the whole school: Emma %q, Leo %q", which(emma), which(leo))
	}
	of("level", func(f *epochsv1.SpecialDayFields) { f.Places = []*epochsv1.SpecialDayPlace{{LevelId: level}} })
	if which(emma) != "level" {
		t.Errorf("her level: %q", which(emma))
	}
	of("class", func(f *epochsv1.SpecialDayFields) { f.ClassIds = []string{s.class(middle)} })
	of("child", func(f *epochsv1.SpecialDayFields) { f.StudentIds = []string{leo} })
	if which(emma) != "class" || which(leo) != "child" {
		t.Errorf("Emma %q, Leo %q", which(emma), which(leo))
	}
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, emma, s.class("OS 7/8"))
	if which(emma) != "level" {
		t.Errorf("after she changed the class: %q", which(emma))
	}
}

// Who may what, and what a form refuses.
// @UJ-17.E232
func TestSpecialDay_rights(t *testing.T) {
	s := newSite(t)
	admin, ruth, petra := s.staff(authz.RoleSchoolAdmin), s.as(s.user("Ruth Ammann")), s.as(s.user("Petra Lang"))
	refused[*epochsv1.SpecialDay](t, "a teacher who does not prepare epochs", codes.PermissionDenied, "preparer")(s.save(ruth, nil, s.week(middle)))
	s.exec(`INSERT INTO epoch_preparers (user_id, named_at) VALUES ($1::uuid, now())`, s.user("Petra Lang"))
	d := must[*epochsv1.SpecialDay](t)(s.save(petra, nil, s.week(middle)))
	for what, x := range map[string]func(f *epochsv1.SpecialDayFields){
		"name": func(f *epochsv1.SpecialDayFields) { f.Name = " " }, "days": func(f *epochsv1.SpecialDayFields) { f.LastDay = date(11, 8) },
		"audience": func(f *epochsv1.SpecialDayFields) { f.ClassIds = nil }, "times": func(f *epochsv1.SpecialDayFields) { f.Times[0].EndsAt = "07:00" },
		"window": func(f *epochsv1.SpecialDayFields) { f.WindowCloses = f.WindowOpens },
	} {
		f := s.week(middle)
		x(f)
		refused[*epochsv1.SpecialDay](t, what, codes.InvalidArgument, what)(s.save(admin, nil, f))
	}
	for what, x := range map[string]func(f *epochsv1.SpecialDayFields){
		"days":     func(f *epochsv1.SpecialDayFields) { f.LastDay = date(12, 24) },
		"audience": func(f *epochsv1.SpecialDayFields) { f.StudentIds = []string{key()} },
	} {
		f := s.week(middle)
		x(f)
		refused[*epochsv1.SpecialDay](t, "outside: "+what, codes.InvalidArgument, what)(s.save(admin, nil, f))
	}
	f := s.week(middle)
	f.EpochId = key()
	refused[*epochsv1.SpecialDay](t, "no epoch", codes.NotFound, "epoch")(s.save(admin, nil, f))
	refused[*epochsv1.SpecialDay](t, "an old form", codes.Aborted, "stale")(s.save(admin, &epochsv1.SpecialDay{Id: d.Id}, s.week(middle)))
	refused[*epochsv1.SpecialDay](t, "nothing there", codes.NotFound, "special_day")(s.save(admin, &epochsv1.SpecialDay{Id: key()}, s.week(middle)))

	draft := must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(ruth, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, Fields: offer("Hütte bauen", 0, date(11, 9))})).Offering
	seen := func(ctx context.Context) int {
		return len(must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(ctx, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Offerings)
	}
	lukas := s.as(s.user("Lukas Meier"))
	if seen(ruth) != 1 || seen(admin) != 1 || seen(petra) != 1 || seen(lukas) != 0 {
		t.Errorf("a draft is seen by its teacher, the office and who prepares: %d %d %d %d", seen(ruth), seen(admin), seen(petra), seen(lukas))
	}
	save := func(ctx context.Context, version int64, f *epochsv1.SpecialOfferingFields) (*epochsv1.SaveSpecialOfferingResponse, error) {
		return s.svc.SaveSpecialOffering(ctx, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: draft.Id, RowVersion: version, Fields: f})
	}
	refused[*epochsv1.SaveSpecialOfferingResponse](t, "a draft of somebody else", codes.NotFound, "offering")(save(lukas, 1, offer("x", 0, date(11, 9))))
	refused[*epochsv1.ListSpecialParticipantsResponse](t, "its children", codes.NotFound, "offering")(s.svc.ListSpecialParticipants(lukas, &epochsv1.ListSpecialParticipantsRequest{OfferingId: draft.Id}))
	refused[*epochsv1.SaveSpecialOfferingResponse](t, "an old form of an offering", codes.Aborted, "stale")(save(ruth, 9, offer("x", 0, date(11, 9))))
	for what, x := range map[string]func(f *epochsv1.SpecialOfferingFields){
		"title": func(f *epochsv1.SpecialOfferingFields) { f.Title = "" }, "days": func(f *epochsv1.SpecialOfferingFields) { f.Days = []*commonv1.LocalDate{date(11, 16)} },
		"times": func(f *epochsv1.SpecialOfferingFields) { f.StartsAt = "" }, "max": func(f *epochsv1.SpecialOfferingFields) { f.MaxParticipants = -1 },
		"room": func(f *epochsv1.SpecialOfferingFields) { f.RoomId = key() }, "teachers": func(f *epochsv1.SpecialOfferingFields) { f.TeacherIds = []string{key()} },
		"description": func(f *epochsv1.SpecialOfferingFields) { f.Description = strings.Repeat("x", 1001) },
	} {
		f := offer("x", 0, date(11, 9))
		x(f)
		refused[*epochsv1.SaveSpecialOfferingResponse](t, what, codes.InvalidArgument, what)(save(ruth, draft.RowVersion, f))
	}
	refused[*epochsv1.ReleaseSpecialOfferingResponse](t, "nobody else releases it", codes.NotFound, "offering")(s.svc.ReleaseSpecialOffering(lukas, &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: draft.Id, RowVersion: 1}))
	refused[*epochsv1.ReleaseSpecialOfferingResponse](t, "the secretary", codes.PermissionDenied, "offering")(s.svc.ReleaseSpecialOffering(s.staff(authz.RoleSecretary), &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: draft.Id, RowVersion: 1}))
	mother := s.as(s.parent(s.student("Emma Vogel")))
	refused[*epochsv1.GetSpecialDayResponse](t, "a family reads the page of the staff", codes.PermissionDenied, "staff")(s.svc.GetSpecialDay(mother, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id}))
	refused[*epochsv1.ListSpecialDaysResponse](t, "or the list", codes.PermissionDenied, "staff")(s.svc.ListSpecialDays(mother, nil))
	refused[*epochsv1.ListSpecialParticipantsResponse](t, "or the children", codes.PermissionDenied, "staff")(s.svc.ListSpecialParticipants(mother, nil))
	refused[*epochsv1.SetOfferingCoverResponse](t, "a teacher decides about another offering", codes.PermissionDenied, "cover")(s.svc.SetOfferingCover(ruth, nil))
	refused[*epochsv1.GetSpecialWeekResponse](t, "no epoch", codes.InvalidArgument, "epoch_id")(s.svc.GetSpecialWeek(ruth, nil))
	refused[*epochsv1.ListSpecialDaysResponse](t, "no epoch in the list", codes.InvalidArgument, "epoch_id")(s.svc.ListSpecialDays(ruth, &epochsv1.ListSpecialDaysRequest{EpochId: "x"}))
	refused[*epochsv1.ListSpecialDaysResponse](t, "an unknown epoch", codes.NotFound, "epoch")(s.svc.ListSpecialDays(ruth, &epochsv1.ListSpecialDaysRequest{EpochId: key()}))
	for who, ctx := range map[string]context.Context{"ruth": ruth, "petra": petra} {
		l := must[*epochsv1.ListSpecialDaysResponse](t)(s.svc.ListSpecialDays(ctx, &epochsv1.ListSpecialDaysRequest{EpochId: s.epoch}))
		if len(l.Days) != 1 || len(l.Epochs) < 5 || l.CanEdit != (who == "petra") || (len(l.Students) > 50) != l.CanEdit || (len(l.Grids) > 0) != l.CanEdit {
			t.Errorf("the list of %s: %d days, %d epochs, %v, %d children", who, len(l.Days), len(l.Epochs), l.CanEdit, len(l.Students))
		}
	}
	// Of her own child she reads and does as staff nothing: the mother of Emma gives the offering.
	children := func(ctx context.Context) []string {
		var got []string
		for _, c := range must[*epochsv1.ListSpecialParticipantsResponse](t)(s.svc.ListSpecialParticipants(ctx, &epochsv1.ListSpecialParticipantsRequest{OfferingId: draft.Id})).Children {
			got = append(got, c.StudentId)
		}
		return got
	}
	emma := s.student("Emma Vogel")
	if !slices.Contains(children(ruth), emma) {
		t.Error("Emma is not on the list")
	}
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-08-01', '2026-08-01') RETURNING guardian_id)
		INSERT INTO student_guardians SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM g`, s.user("Ruth Ammann"), emma)
	if slices.Contains(children(ruth), emma) {
		t.Error("a teacher finds her own child")
	}
	refused[epochsv1.SpecialEnrolmentState](t, "a teacher enrols her own child as staff", codes.PermissionDenied, "student")(s.enrol(ruth, draft.Id, emma, true))
	// The days move only when no offering would be left outside, and an offering goes with its notice to nobody while it is a draft.
	f = s.week(middle)
	f.FirstDay = date(11, 10)
	refused[*epochsv1.SpecialDay](t, "a day with an offering", codes.FailedPrecondition, "offering_days")(s.save(admin, d, f))
	must[*epochsv1.DeleteSpecialOfferingResponse](t)(s.svc.DeleteSpecialOffering(ruth, &epochsv1.DeleteSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: draft.Id, RowVersion: draft.RowVersion}))
	d = must[*epochsv1.SpecialDay](t)(s.save(admin, d, f))
	if got := s.told(s.parent(s.student("Emma Vogel"))); got != "" {
		t.Errorf("a draft was told: %s", got)
	}
}

// The window, the draw and the waitlist; the teacher's children count, and nobody of the family is told more than she needs.
// @UJ-17.E233
func TestSpecialDay_enrolment(t *testing.T) {
	s := newSite(t)
	admin, ruth := s.staff(authz.RoleSchoolAdmin), s.as(s.user("Ruth Ammann"))
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	hut := s.offer(ruth, d, offer("Hütte bauen", 2, date(11, 9)))
	other := s.offer(ruth, d, offer("Tierspuren", 0, date(11, 9)))
	var kids, parents []string
	for _, n := range []string{"Emma Vogel", "Julia Widmer", "Ben Kaufmann", "Marco Bieri"} {
		kids = append(kids, s.student(n))
		parents = append(parents, s.parent(kids[len(kids)-1]))
	}
	s.exec(`DELETE FROM notifications`)
	refused[epochsv1.SpecialEnrolmentState](t, "before the window", codes.FailedPrecondition, "not_open")(s.enrol(s.as(parents[0]), hut.Id, kids[0], true))
	refused[epochsv1.SpecialEnrolmentState](t, "a child it does not hold for", codes.NotFound, "student")(s.enrol(ruth, hut.Id, s.student("Leo Keller"), true))
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, kids[0], true)); got != confirmed {
		t.Fatalf("the teacher: %v", got)
	}
	if got := s.told(parents[0]); got != "place" {
		t.Errorf("her mother heard: %q", got)
	}
	s.at(10, 12, 9)
	for i, want := range []epochsv1.SpecialEnrolmentState{requested, requested, requested} {
		if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(s.as(parents[i+1]), hut.Id, kids[i+1], true)); got != want {
			t.Errorf("child %d: %v", i+1, got)
		}
	}
	refused[epochsv1.SpecialEnrolmentState](t, "somebody else's child", codes.PermissionDenied, "student")(s.enrol(s.as(parents[1]), hut.Id, kids[2], true))
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(s.as(parents[1]), other.Id, kids[1], true)); got != pending {
		t.Errorf("at the same time as another offering: %v", got)
	}
	if got := s.told(s.user("Ruth Ammann")); got != "pending" {
		t.Errorf("the teacher heard: %q", got)
	}
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, other.Id, kids[1], false)); got != none {
		t.Errorf("declined: %v", got)
	}
	if got := s.told(parents[1]); got != "place" {
		t.Errorf("declined, she heard: %q", got)
	}
	s.draw() // not due yet
	s.at(10, 16, 18)
	s.draw()
	s.draw() // once only
	in, out := 0, ""
	for i := 1; i < 4; i++ {
		switch st := s.weeks(s.as(parents[i]), kids[i])[0].Offerings; st[slices.IndexFunc(st, func(o *epochsv1.SpecialOffering) bool { return o.Id == hut.Id })].State {
		case confirmed:
			in++
		case waitlisted:
			out = kids[i]
		}
		if got := s.told(parents[i]); got != "place" {
			t.Errorf("after the draw she heard: %q", got)
		}
	}
	if in != 1 || out == "" {
		t.Fatalf("%d drawn beside the teacher's child", in)
	}
	refused[epochsv1.SpecialEnrolmentState](t, "no place left", codes.FailedPrecondition, "full")(s.enrol(ruth, hut.Id, out, true))
	refused[epochsv1.SpecialEnrolmentState](t, "a family gives a place back", codes.FailedPrecondition, "closed")(s.enrol(s.as(parents[0]), hut.Id, kids[0], false))
	f := s.week(middle)
	f.WindowCloses = timestamppb.New(time.Date(2026, 10, 20, 18, 0, 0, 0, clock.Zurich))
	d = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Day
	refused[*epochsv1.SpecialDay](t, "the window after the draw", codes.FailedPrecondition, "drawn")(s.save(admin, d, f))
	// A place gets free: the first on the waitlist has it.
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, kids[0], false))
	if got := s.id(`SELECT string_agg(status, ' ' ORDER BY status) FROM special_enrolments WHERE offering_id = $1::uuid`, hut.Id); got != "CONFIRMED CONFIRMED WAITLISTED" {
		t.Errorf("the waitlist: %s", got)
	}
	// After the window a family's wish waits; a larger maximum takes in who waits.
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(s.as(parents[0]), hut.Id, kids[0], true)); got != pending {
		t.Errorf("after the window: %v", got)
	}
	free := offer("Hütte bauen", 0, date(11, 9))
	hut = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(ruth, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Offerings[0]
	must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(ruth, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: hut.Id, RowVersion: hut.RowVersion, Fields: free}))
	list := must[*epochsv1.ListSpecialParticipantsResponse](t)(s.svc.ListSpecialParticipants(ruth, &epochsv1.ListSpecialParticipantsRequest{OfferingId: hut.Id})).Children
	if n := len(slices.DeleteFunc(slices.Clone(list), func(c *epochsv1.SpecialParticipant) bool { return c.State != confirmed })); n != 3 || !list[0].CanChange {
		t.Errorf("without a maximum %d have a place: %v", n, list)
	}
	s.at(11, 10, 8)
	refused[epochsv1.SpecialEnrolmentState](t, "it is over", codes.FailedPrecondition, "over")(s.enrol(ruth, hut.Id, kids[0], true))
}

// Petra holds a usual offering at the same time: the school admin drops it on that day or names somebody else, and only whom it concerns hears.
// @UJ-17.E234
func TestSpecialDay_cover(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	emma, anna := s.student("Emma Vogel"), s.student("Anna Nussbaum") // her coach is another teacher than that of the offering
	usual, teacher, title := s.normal(emma, anna)
	d := must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))
	f := offer("Hütte bauen", 0, date(11, 9))
	f.TeacherIds, f.RoomId = []string{teacher}, s.id(`SELECT room_id::text FROM rooms ORDER BY name LIMIT 1`)
	saved := must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, Fields: f}))
	if len(saved.Busy) != 1 || saved.Busy[0].Title != title || saved.Busy[0].Room {
		t.Errorf("what else she holds: %v", saved.Busy)
	}
	cover := func(dropped bool, substitute string) (*epochsv1.SetOfferingCoverResponse, error) {
		return s.svc.SetOfferingCover(admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: usual, Date: date(11, 9), Dropped: dropped, SubstituteId: substitute})
	}
	refused[*epochsv1.SetOfferingCoverResponse](t, "while it is a draft", codes.FailedPrecondition, "not_released")(cover(true, ""))
	must[*epochsv1.ReleaseSpecialOfferingResponse](t)(s.svc.ReleaseSpecialOffering(admin, &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: saved.Offering.Id, RowVersion: saved.Offering.RowVersion}))
	d = must[*epochsv1.SpecialDay](t)(s.release(admin, d))
	got := must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Clashes
	if len(got) != 1 || got[0].OfferingId != usual || got[0].Children != 1 || got[0].StartsAt != "08:00" || got[0].Dropped {
		t.Fatalf("the clash: %v", got)
	}
	coach := s.id(`SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid`, anna)
	annas, mother := s.parent(anna), s.parent(emma)
	s.exec(`DELETE FROM notifications`)
	if c := must[*epochsv1.SetOfferingCoverResponse](t)(cover(true, "")).Clashes; !c[0].Dropped {
		t.Errorf("dropped: %v", c)
	}
	if a, b, c := s.told(coach), s.told(annas), s.told(mother); a != "dropped" || b != "" || c != "" {
		t.Errorf("the coach heard %q, Anna's mother %q, Emma's %q", a, b, c)
	}
	if got := s.titles(anna, "", 9); got != "" {
		t.Errorf("Anna has %q", got)
	}
	if got := s.titles("", teacher, 9); got != "Hütte bauen" {
		t.Errorf("the teacher has %q", got)
	}
	stand := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher, coach)
	refused[*epochsv1.SetOfferingCoverResponse](t, "the teacher herself", codes.InvalidArgument, "substitute")(cover(false, teacher))
	refused[*epochsv1.SetOfferingCoverResponse](t, "both", codes.InvalidArgument, "substitute")(cover(true, stand))
	must[*epochsv1.SetOfferingCoverResponse](t)(cover(false, stand))
	must[*epochsv1.SetOfferingCoverResponse](t)(cover(false, stand)) // the same again says nothing
	if a, b, c := s.told(coach), s.told(stand), s.told(teacher); a != "dropped" || b != "cover" || c != "cover" {
		t.Errorf("the coach heard %q, who stands in %q, the teacher %q", a, b, c)
	}
	if got := s.titles("", stand, 9); got != title {
		t.Errorf("who stands in has %q", got)
	}
	if got := s.titles(anna, "", 9); got != title {
		t.Errorf("Anna has %q", got)
	}
	if ok := must[bool](t)(daysheet.Teaching{}.Teaches(context.Background(), s.pool, time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC), stand, anna)); !ok {
		t.Error("who stands in teaches Anna on that day")
	}
	wrong := &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: usual, Date: date(11, 10), Dropped: true}
	refused[*epochsv1.SetOfferingCoverResponse](t, "a day without a clash", codes.NotFound, "offering")(s.svc.SetOfferingCover(admin, wrong))
	wrong.IdempotencyKey, wrong.Date = key(), nil
	refused[*epochsv1.SetOfferingCoverResponse](t, "no day", codes.InvalidArgument, "date")(s.svc.SetOfferingCover(admin, wrong))
	// The special offering moves to another day: the decision does not fit any more, and nobody hears of it.
	saved.Offering = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Offerings[0]
	f.Days = []*commonv1.LocalDate{date(11, 10), date(11, 12)}
	must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: saved.Offering.Id, RowVersion: saved.Offering.RowVersion, Fields: f}))
	if a, n := s.told(stand), s.id(`SELECT count(*)::text FROM lesson_substitutes`); a != "" || n != "0" {
		t.Errorf("who stood in heard %q, %s stand in", a, n)
	}
	// The special offering is back on Monday, and the usual one moves to Tuesday, where the other clashes with it again: nobody stands in on either day.
	saved.Offering = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Offerings[0]
	f.Days = []*commonv1.LocalDate{date(11, 9), date(11, 10)}
	must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: saved.Offering.Id, RowVersion: saved.Offering.RowVersion, Fields: f}))
	must[*epochsv1.SetOfferingCoverResponse](t)(cover(false, stand))
	s.exec(`DELETE FROM notifications`)
	must[*epochsv1.UpdateOfferingResponse](t)(s.off.UpdateOffering(admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: usual,
		Fields: &epochsv1.OfferingFields{EpochId: s.epoch, Weekday: 2, OwnStart: "08:00", OwnEnd: "09:00"}}))
	if a, b, n := s.told(stand), s.titles("", stand, 9)+s.titles("", stand, 10), s.id(`SELECT count(*)::text FROM lesson_substitutes`); a != "" || b != "" || n != "0" {
		t.Errorf("after the usual offering moved who stood in heard %q and has %q, %s stand in", a, b, n)
	}
	// On Tuesday everything is decided until the day is over, and nothing after it, whatever holds by then.
	tuesday := func(r *epochsv1.SetOfferingCoverRequest) (*epochsv1.SetOfferingCoverResponse, error) {
		r.IdempotencyKey, r.OfferingId, r.Date = key(), usual, date(11, 10)
		return s.svc.SetOfferingCover(admin, r)
	}
	drop := func() *epochsv1.SetOfferingCoverRequest {
		return &epochsv1.SetOfferingCoverRequest{SpecialDayId: d.Id, Dropped: true}
	}
	back := func(day string) *epochsv1.SetOfferingCoverRequest {
		return &epochsv1.SetOfferingCoverRequest{SpecialDayId: day, WasDropped: true}
	}
	covered := func() *epochsv1.SetOfferingCoverRequest {
		return &epochsv1.SetOfferingCoverRequest{SpecialDayId: d.Id, SubstituteId: stand}
	}
	uncovered := func() *epochsv1.SetOfferingCoverRequest {
		return &epochsv1.SetOfferingCoverRequest{SpecialDayId: d.Id, WasSubstituteId: stand}
	}
	holds := func() string {
		return s.id(`SELECT concat((SELECT count(*) FROM lesson_drops), ' dropped, ', (SELECT count(*) FROM lesson_substitutes), ' covered')`)
	}
	for _, x := range []struct {
		before *epochsv1.SetOfferingCoverRequest
		holds  string
	}{
		{nil, "0 dropped, 0 covered"},
		{covered(), "0 dropped, 1 covered"},
		{drop(), "1 dropped, 0 covered"},
	} {
		s.clock.Set(time.Date(2026, 11, 10, 23, 0, 0, 0, clock.Zurich))
		if x.before != nil {
			must[*epochsv1.SetOfferingCoverResponse](t)(tuesday(x.before))
		}
		s.clock.Set(time.Date(2026, 11, 11, 0, 0, 0, 0, clock.Zurich))
		s.exec(`DELETE FROM notifications`)
		for name, r := range map[string]*epochsv1.SetOfferingCoverRequest{"dropped": drop(), "covered": covered(), "taken back": back(d.Id), "taken back on the view *Team*": back(""), "uncovered": uncovered()} {
			refused[*epochsv1.SetOfferingCoverResponse](t, "a day that is over, "+name, codes.InvalidArgument, "date")(tuesday(r))
		}
		if a, n := holds(), s.id(`SELECT count(*)::text FROM notifications`); a != x.holds || n != "0" {
			t.Errorf("after the day: %s, want %s, %s notices", a, x.holds, n)
		}
	}
	s.clock.Set(time.Date(2026, 11, 10, 23, 0, 0, 0, clock.Zurich))
	must[*epochsv1.SetOfferingCoverResponse](t)(tuesday(back("")))
	must[*epochsv1.SetOfferingCoverResponse](t)(tuesday(covered()))
	must[*epochsv1.SetOfferingCoverResponse](t)(tuesday(uncovered()))
	if got := holds(); got != "0 dropped, 0 covered" {
		t.Errorf("taken back at 23:00: %s", got)
	}
}

// A change of a released special week is told once: old and new dates to whom it held for, the release to who is new, the end to who is out of it.
// @UJ-17.E235
func TestSpecialDay_change(t *testing.T) {
	s := newSite(t)
	admin, ruth := s.staff(authz.RoleSchoolAdmin), s.as(s.user("Ruth Ammann"))
	emma, leo := s.student("Emma Vogel"), s.student("Leo Keller")
	mother, leos := s.parent(emma), s.parent(leo)
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	hut := s.offer(ruth, d, offer("Hütte bauen", 0, date(11, 9)))
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, emma, true))
	s.exec(`DELETE FROM notifications`)
	step := func(what string, change func(f *epochsv1.SpecialDayFields), mothers, leosMother, teacher string) {
		t.Helper()
		f := proto.Clone(d.Fields).(*epochsv1.SpecialDayFields)
		change(f)
		d = must[*epochsv1.SpecialDay](t)(s.save(admin, d, f))
		if a, b, c := s.told(mother), s.told(leos), s.told(s.user("Ruth Ammann")); a != mothers || b != leosMother || c != teacher {
			t.Errorf("%s: %q, %q, %q", what, a, b, c)
		}
	}
	step("only for the report", func(f *epochsv1.SpecialDayFields) { f.InYearReport = false }, "", "", "")
	step("a day longer", func(f *epochsv1.SpecialDayFields) { f.LastDay = date(11, 14) }, "changed", "", "teacher_day")
	step("another window", func(f *epochsv1.SpecialDayFields) {
		f.WindowCloses = timestamppb.New(time.Date(2026, 10, 19, 18, 0, 0, 0, clock.Zurich))
	}, "window", "", "teacher_day")
	step("another class", func(f *epochsv1.SpecialDayFields) { f.ClassIds = []string{s.class(primary)} }, "ended", "released", "teacher_day")
	if n := s.id(`SELECT count(*)::text FROM special_enrolments`); n != "0" {
		t.Errorf("%s enrolments of children it holds for no more", n)
	}
	// An offering that moves is told to its children, also with days apart.
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, leo, true))
	s.told(leos)
	f := offer("Hütte bauen", 0, date(11, 9), date(11, 12))
	must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(ruth, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: hut.Id, RowVersion: hut.RowVersion, Fields: f}))
	if got := s.told(leos); got != "offering_changed" {
		t.Errorf("a day more: %q", got)
	}
	must[*epochsv1.DeleteSpecialOfferingResponse](t)(s.svc.DeleteSpecialOffering(ruth, &epochsv1.DeleteSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: hut.Id, RowVersion: hut.RowVersion + 1}))
	if got := s.told(leos); got != "offering_changed" {
		t.Errorf("gone: %q", got)
	}
}

// The blocks of a special day are counted on each day by their start, as those of a week are; a time of every day has one number.
func TestSpecialDay_numbers(t *testing.T) {
	s := newSite(t)
	f := s.week("OS 7/8")
	f.Times = append(f.Times, &epochsv1.SpecialDayTime{StartsAt: "16:00", EndsAt: "17:00"}, &epochsv1.SpecialDayTime{Weekday: 1, StartsAt: "07:00", EndsAt: "07:45"})
	d := must[*epochsv1.SpecialDay](t)(s.save(s.staff(authz.RoleSchoolAdmin), nil, f))
	got := ""
	for _, x := range d.Fields.Times {
		got += fmt.Sprintf("%d %s W%d, ", x.Weekday, x.StartsAt, x.Number)
	}
	if got != "0 08:00 W2, 0 16:00 W3, 1 07:00 W1, 3 13:30 W2, " {
		t.Error(got)
	}
}
