package covers_test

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
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// monday is Monday, 9 November 2026: Petra's usual offering at 08:30 in the first window goes on for Anna, and Petra holds a special offering from 08:00 to
// 09:00 on that day. Another teacher stands in.
type monday struct {
	t                        *testing.T
	pool                     *pgxpool.Pool
	clock                    *clocktest.FakeClock
	svc                      *special.Service
	off                      *offerings.Service
	admin                    context.Context
	epoch, usual, version    string
	petra, stand, other      string
	emma, anna, child, coach string
	day                      *epochsv1.SpecialDay
}

func newMonday(t *testing.T) *monday {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = p
	m := &monday{t: t, pool: pool, clock: clk, off: off, svc: special.NewService(command.Runner{Feature: "epochs", Pool: pool, Clock: clk, Log: log})}
	m.admin = session.WithPrincipal(context.Background(), session.Principal{SessionID: "s", Roles: authz.RoleSchoolAdmin,
		UserID: m.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))})
	m.epoch = m.id(`SELECT epoch_id::text FROM epochs WHERE number = 2 ORDER BY active_period LIMIT 1`)
	m.petra = m.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	student := func(name string) string {
		return m.id(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
	}
	m.emma, m.anna = student("Emma Vogel"), student("Anna Nussbaum")
	m.coach = m.id(`SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid`, m.anna)
	free := `SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id <> ALL($2::uuid[]) ORDER BY user_id LIMIT 1`
	m.stand = m.id(free, int32(authz.RoleTeacher), []string{m.petra, m.coach})
	m.other = m.id(free, int32(authz.RoleTeacher), []string{m.petra, m.coach, m.stand})
	// Anna has an account of her own.
	m.child = m.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY student_id LIMIT 1`)
	m.exec(`UPDATE students SET user_id = NULL WHERE user_id = $1::uuid`, m.child)
	m.exec(`UPDATE students SET user_id = $1::uuid WHERE student_id = $2::uuid`, m.child, m.anna)

	made := must[*epochsv1.CreateOfferingResponse](t)(off.CreateOffering(m.admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: m.petra,
		ModuleId: m.id(`SELECT module_id::text FROM modules WHERE title = 'Mathematik: Prozentrechnen'`), Fields: m.fields(1, "", "")}))
	m.usual = made.Offering.Id
	must[*epochsv1.ReleaseOfferingResponse](t)(off.ReleaseOffering(m.admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual, OverrideReason: "test"}))
	for _, id := range []string{m.emma, m.anna} {
		must[*epochsv1.EnrolResponse](t)(p.Enrol(m.admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: id, OfferingId: m.usual}))
	}
	m.day = m.special("Projektwoche Wald", "Hütte bauen", m.petra)
	m.exec(`DELETE FROM notifications`)
	return m
}

// fields are the usual offering in the first window, or at a time of its own.
func (m *monday) fields(weekday int32, start, end string) *epochsv1.OfferingFields {
	f := &epochsv1.OfferingFields{EpochId: m.epoch, Weekday: weekday, OwnStart: start, OwnEnd: end}
	if start == "" {
		f.FirstWindow, f.LastWindow = 1, 1
	}
	return f
}

// special releases a special day for Emma's class on Monday with an offering of a teacher.
func (m *monday) special(name, title, teacher string) *epochsv1.SpecialDay {
	m.t.Helper()
	class := m.id(`SELECT class_id::text FROM classes WHERE name = '5./6. Klasse' ORDER BY class_id LIMIT 1`)
	d := must[*epochsv1.SaveSpecialDayResponse](m.t)(m.svc.SaveSpecialDay(m.admin, &epochsv1.SaveSpecialDayRequest{IdempotencyKey: key(), Fields: &epochsv1.SpecialDayFields{
		EpochId: m.epoch, Name: name, FirstDay: nine(), LastDay: nine(), ClassIds: []string{class}, Times: []*epochsv1.SpecialDayTime{{StartsAt: "08:00", EndsAt: "12:00"}},
		WindowOpens: timestamppb.New(time.Date(2026, 10, 12, 8, 0, 0, 0, clock.Zurich)), WindowCloses: timestamppb.New(time.Date(2026, 10, 16, 18, 0, 0, 0, clock.Zurich))}})).Day
	d = must[*epochsv1.ReleaseSpecialDayResponse](m.t)(m.svc.ReleaseSpecialDay(m.admin, &epochsv1.ReleaseSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion})).Day
	must[*epochsv1.SaveSpecialOfferingResponse](m.t)(m.svc.SaveSpecialOffering(m.admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id,
		Fields: &epochsv1.SpecialOfferingFields{Title: title, Days: []*commonv1.LocalDate{nine()}, StartsAt: "08:00", EndsAt: "09:00", TeacherIds: []string{teacher}}}))
	return d
}

func nine() *commonv1.LocalDate { return &commonv1.LocalDate{Year: 2026, Month: 11, Day: 9} }

func key() string { return uuid.New().String() }

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (m *monday) id(sql string, args ...any) string {
	m.t.Helper()
	var id string
	if err := m.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		m.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (m *monday) exec(sql string, args ...any) {
	m.t.Helper()
	if _, err := m.pool.Exec(context.Background(), sql, args...); err != nil {
		m.t.Fatalf("%s: %v", sql, err)
	}
}

// decide lets the school admin decide on the page of a special day; with neither she takes back that m.stand stands in.
func (m *monday) decide(d *epochsv1.SpecialDay, dropped bool, substitute string) {
	m.t.Helper()
	must[*epochsv1.SetOfferingCoverResponse](m.t)(m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: m.usual,
		Date: nine(), Dropped: dropped, SubstituteId: substitute, WasSubstituteId: m.stand}))
}

func (m *monday) quiet() {
	m.t.Helper()
	m.exec(`DELETE FROM notifications`)
	m.exec(`DELETE FROM domain_events`)
}

// told is what somebody heard about the decisions: "cover gone 08:30–09:30".
func (m *monday) told(user string) string {
	m.t.Helper()
	rows := must[[]notice](m.t)(m.notices(user))
	var out []string
	for _, n := range rows {
		out = append(out, strings.TrimSpace(strings.TrimPrefix(n.kind, "epochs.special_")+" "+n.after)+" "+n.before)
	}
	return strings.Join(out, ", ")
}

type notice struct{ kind, after, before string }

func (m *monday) notices(user string) (out []notice, err error) {
	rows, err := m.pool.Query(context.Background(), `SELECT kind, payload FROM notifications WHERE user_id = $1::uuid AND kind = ANY($2) ORDER BY notification_id`, user, []string{covers.KindCover, covers.KindDropped})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n notice
		var raw []byte
		if err := rows.Scan(&n.kind, &raw); err != nil {
			return nil, err
		}
		p, err := notify.ParseParams(raw)
		if err != nil {
			return nil, err
		}
		n.after, n.before = p.After, p.Before
		out = append(out, n)
	}
	return out, rows.Err()
}

// state is what every reader finds on the Monday: whether the offering is dropped, whether somebody stands in for Petra, whether she has it in her own week,
// and whether Anna has it.
func (m *monday) state() string {
	m.t.Helper()
	return m.id(`SELECT concat_ws(' ', CASE WHEN EXISTS (SELECT 1 FROM lesson_drops) THEN 'dropped' END, CASE WHEN EXISTS (SELECT 1 FROM lesson_substitutes) THEN 'covered' END,
		CASE WHEN EXISTS (SELECT 1 FROM teacher_days(ARRAY[$1::uuid], '2026-11-09', '2026-11-10') WHERE stands_in) THEN 'stands in' END,
		CASE WHEN EXISTS (SELECT 1 FROM student_lessons(ARRAY[$2::uuid], '2026-11-09', '2026-11-09') WHERE lesson_id = $3::uuid) THEN 'Anna' END)`, m.stand, m.anna, m.usual)
}

// heard is how many notices about a decision there are, whoever got them.
func (m *monday) heard() string {
	m.t.Helper()
	return m.id(`SELECT count(*)::text FROM notifications WHERE kind = ANY($1)`, []string{covers.KindCover, covers.KindDropped, covers.KindSubstitute})
}

func (m *monday) update(f *epochsv1.OfferingFields, teacher string) {
	m.t.Helper()
	must[*epochsv1.UpdateOfferingResponse](m.t)(m.off.UpdateOffering(m.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual, Fields: f, TeacherId: teacher}))
}

// windows gives the first window of the Monday other times, through the settings of the school.
func (m *monday) windows(start, end string) {
	m.t.Helper()
	usages := &settings.Usages{}
	usages.Add(offerings.Usage{})
	usages.AddEffects(plans.WindowEffects{})
	svc := settingsrpc.NewService(m.pool, m.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.MailDomain("")).WithUsages(usages)
	cur := must[*corev1.GetSchoolSettingsResponse](m.t)(svc.GetSchoolSettings(m.admin, &corev1.GetSchoolSettingsRequest{})).Settings
	var list []*corev1.TimeWindow
	for _, w := range cur.TimeWindows {
		if w.GridId != "" && w.GridId != m.id(`SELECT default_time_grid_id()::text`) {
			continue
		}
		w = proto.Clone(w).(*corev1.TimeWindow)
		if w.Weekday == 1 && w.Position == 1 {
			w.StartsAt, w.EndsAt = start, end
		}
		list = append(list, w)
	}
	if out := must[*corev1.SaveTimeWindowsResponse](m.t)(svc.SaveTimeWindows(m.admin, &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Version, TimeWindows: list,
		OverrideReason: "test"})); len(out.Warnings) != 0 {
		m.t.Fatalf("held back: %v", out.Warnings)
	}
}

// What counts is asked at every read: a substitute whose clash, time or person is another now counts nowhere, the lesson is open again, and nobody hears of it.
// Changed back, she counts again. A dropped lesson stays dropped, because the children were told so, as long as there is the lesson on that day.
func TestFits(t *testing.T) {
	const covered, dropped = "covered stands in Anna", "dropped"
	for name, x := range map[string]struct {
		change, back func(m *monday)
		// What is left of a substitute by a decision, of an entry of the view *Team* and of a dropped lesson.
		substitute, entry, dropped string
	}{
		"another weekday":  {func(m *monday) { m.update(m.fields(2, "", ""), "") }, nil, "", "", ""},
		"later on the day": {func(m *monday) { m.update(m.fields(1, "14:00", "15:00"), "") }, nil, "Anna", "Anna", dropped},
		"a little later":   {func(m *monday) { m.update(m.fields(1, "08:45", "09:45"), "") }, nil, "Anna", "Anna", dropped},
		"the same again":   {func(m *monday) { m.update(m.fields(1, "", ""), "") }, nil, covered, covered, dropped},
		"another teacher":  {func(m *monday) { m.update(m.fields(1, "", ""), m.other) }, func(m *monday) { m.update(m.fields(1, "", ""), m.petra) }, "Anna", "Anna", dropped},
		"cancelled": {func(m *monday) {
			must[*epochsv1.CancelOfferingResponse](t)(m.off.CancelOffering(m.admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual}))
		}, nil, "", "", ""},
		"other windows of the grid":  {func(m *monday) { m.windows("09:05", "09:40") }, func(m *monday) { m.windows("08:30", "09:30") }, "Anna", "Anna", dropped},
		"the special day is deleted": {func(m *monday) { m.remove(m.day) }, nil, "Anna", covered, dropped},
		"the special offering in the afternoon": {func(m *monday) { m.exec(`UPDATE special_offerings SET starts_at = '14:00', ends_at = '15:00'`) },
			func(m *monday) { m.exec(`UPDATE special_offerings SET starts_at = '08:00', ends_at = '09:00'`) }, "Anna", covered, dropped},
		"who stands in teaches it now": {func(m *monday) {
			f := m.fields(1, "", "")
			f.SecondTeacherId = m.stand
			m.update(f, "")
		}, nil, "Anna", "Anna", dropped},
		"her account is locked": {func(m *monday) { m.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, m.stand) },
			func(m *monday) { m.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, m.stand) }, "Anna", "Anna", dropped},
		"she leaves the school": {func(m *monday) { m.leaves(m.stand) }, nil, "Anna", "Anna", dropped},
		"she is no teacher any more": {func(m *monday) {
			m.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, m.stand, int32(authz.RoleCareStaff))
		}, func(m *monday) {
			m.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, m.stand, int32(authz.RoleTeacher))
		}, "Anna", covered, dropped},
		"somebody else leaves": {func(m *monday) { m.leaves(m.other) }, nil, covered, covered, dropped},
		"Anna belongs to the special day": {func(m *monday) {
			m.exec(`INSERT INTO special_day_students (special_day_id, student_id) VALUES ($1::uuid, $2::uuid)`, m.day.Id, m.anna)
		}, func(m *monday) { m.exec(`DELETE FROM special_day_students`) }, "", "", dropped},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, way := range []struct {
				name, before, after string
				decide              func(m *monday)
			}{
				{"a substitute", covered, x.substitute, func(m *monday) { m.decide(m.day, false, m.stand) }},
				{"an entry of the view Team", covered, x.entry, func(m *monday) {
					if err := m.enter(m.stand, ""); err != nil {
						t.Fatal(err)
					}
				}},
				{"dropped", dropped, x.dropped, func(m *monday) { m.decide(m.day, true, "") }},
			} {
				m := newMonday(t)
				way.decide(m)
				if got := m.state(); got != way.before {
					t.Fatalf("%s: %q, want %q", way.name, got, way.before)
				}
				m.quiet()
				x.change(m)
				if got, n := m.state(), m.heard(); got != way.after || n != "0" {
					t.Errorf("%s: %q, want %q; %s notices", way.name, got, way.after, n)
				}
				if x.back == nil {
					continue
				}
				x.back(m)
				if got := m.state(); got != way.before {
					t.Errorf("%s, changed back: %q, want %q", way.name, got, way.before)
				}
			}
		})
	}
}

// remove deletes a special day.
func (m *monday) remove(d *epochsv1.SpecialDay) {
	m.t.Helper()
	d = must[*epochsv1.GetSpecialDayResponse](m.t)(m.svc.GetSpecialDay(m.admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Day
	must[*epochsv1.DeleteSpecialDayResponse](m.t)(m.svc.DeleteSpecialDay(m.admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
}

// enter lets the office enter somebody at the usual offering on the view *Team* of the day sheet for Petra.
func (m *monday) enter(person, seen string) error {
	m.t.Helper()
	_, err := m.team().SaveSubstitute(m.admin, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: nine(), DutyId: m.usual, ReplacedId: m.petra, PersonId: person, Seen: seen, Anyway: true})
	return err
}

func (m *monday) team() *daysheet.TeamService {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return daysheet.NewTeamService(daysheet.NewService(m.pool, m.clock, log), command.Runner{Pool: m.pool, Clock: m.clock, Log: log})
}

// children are whom somebody finds in the lessons she stands in at on the Monday, by an entry (duty.Lessons) and by a decision (duty.Teaching).
func (m *monday) children(user string) string {
	m.t.Helper()
	day := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	one := must[[]string](m.t)((daysheet.Lessons{}).StandsInLesson(context.Background(), m.pool, day, user))
	two := must[bool](m.t)((daysheet.Teaching{}).Teaches(context.Background(), m.pool, day, user, m.anna))
	return fmt.Sprint(slices.Contains(one, m.anna), " ", two)
}

// Whoever stands in finds the children as long as the entry fits, not one moment longer: by an entry of the view *Team* in this one lesson alone, by a decision
// as a teacher of theirs.
func TestFits_whoSeesTheChildren(t *testing.T) {
	m := newMonday(t)
	if got := m.children(m.stand); got != "false false" {
		t.Fatalf("before: %s", got)
	}
	if err := m.enter(m.stand, ""); err != nil {
		t.Fatal(err)
	}
	if got := m.children(m.stand); got != "true false" {
		t.Errorf("entered: %s", got)
	}
	m.update(m.fields(1, "08:45", "09:45"), "")
	if got := m.children(m.stand); got != "false false" {
		t.Errorf("entered, at another time: %s", got)
	}
	m.decide(m.day, false, m.stand)
	if got := m.children(m.stand); got != "false true" {
		t.Errorf("by a decision: %s", got)
	}
	m.update(m.fields(1, "14:00", "15:00"), "")
	if got := m.children(m.stand); got != "false false" {
		t.Errorf("by a decision, in the afternoon: %s", got)
	}
}

// An entry for a coaching counts while the coaching takes place on the day, at its time and with its coach.
func TestFits_coaching(t *testing.T) {
	for name, x := range map[string]struct {
		change, want string
	}{
		"as it is":                {`UPDATE coaching_appointments SET note = 'x' WHERE appointment_id = $1::uuid`, "1"},
		"every second week":       {`UPDATE coaching_appointments SET repeat = 'BIWEEKLY' WHERE appointment_id = $1::uuid`, "1"},
		"the week beside it":      {`UPDATE coaching_appointments SET repeat = 'BIWEEKLY', first_day = '2026-11-02' WHERE appointment_id = $1::uuid`, "0"},
		"ends before":             {`UPDATE coaching_appointments SET last_day = '2026-11-02' WHERE appointment_id = $1::uuid`, "0"},
		"another weekday":         {`UPDATE coaching_appointments SET weekday = 2 WHERE appointment_id = $1::uuid`, "0"},
		"another time":            {`UPDATE coaching_appointments SET starts_at = '15:15' WHERE appointment_id = $1::uuid`, "0"},
		"another coach":           {`UPDATE coaching_appointments SET coach_user_id = (SELECT user_id FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier') WHERE appointment_id = $1::uuid`, "0"},
		"removed with everything": {`DELETE FROM coaching_appointments WHERE appointment_id = $1::uuid`, "0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMonday(t)
			coaching := m.id(`INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, starts_at, ends_at, repeat, first_day, updated_at, row_version)
				VALUES ($1::uuid, default_time_grid_id(), 1, '15:00', '15:45', 'WEEKLY', '2026-10-26', $2, 1) RETURNING appointment_id::text`, m.petra, m.clock.Now())
			m.exec(`INSERT INTO coaching_appointment_students VALUES ($1::uuid, $2::uuid)`, coaching, m.anna)
			must[*epochsv1.SaveSubstituteResponse](t)(m.team().SaveSubstitute(m.admin, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: nine(), DutyId: coaching,
				ReplacedId: m.petra, PersonId: m.stand, Anyway: true}))
			m.exec(x.change, coaching)
			if got := m.id(`SELECT count(*)::text FROM lesson_substitutes WHERE lesson_id = $1::uuid`, coaching); got != x.want {
				t.Errorf("%s stand in, want %s", got, x.want)
			}
		})
	}
}

// staff_works_on says of one person what onsite.WorkersOn lists.
func TestStaffWorksOn_likeTheList(t *testing.T) {
	m := newMonday(t)
	bg := context.Background()
	m.exec(`INSERT INTO staff_members (user_id, updated_at) SELECT user_id, $1 FROM users ON CONFLICT DO NOTHING`, m.clock.Now())
	m.exec(`INSERT INTO staff_members (first_name, last_name, last_day, updated_at) VALUES ('Vera', 'Vogt', '2026-11-08', $1), ('Karl', 'Kurz', '2026-11-09', $1), ('Lena', 'Lang', '2027-01-31', $1)`, m.clock.Now())
	m.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, m.other)
	m.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, m.stand, int32(authz.RoleDPOAuditor))
	for _, day := range []string{"2026-11-08", "2026-11-09", "2026-11-10"} {
		var want []string
		for _, w := range must[[]onsite.Person](t)(onsite.WorkersOn(bg, m.pool, must[time.Time](t)(time.Parse(time.DateOnly, day)))) {
			want = append(want, w.ID)
		}
		slices.Sort(want)
		if got := m.id(`SELECT string_agg(coalesce(user_id, member_id)::text, ' ' ORDER BY coalesce(user_id, member_id)::text) FROM staff_members WHERE staff_works_on(member_id, $1::date)`, day); got != strings.Join(want, " ") {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
}

// The view *Team* on the day of a special day: Petra has her special offering, and who stands in by the decision is changed at the special day.
func TestTeamDay_specialDay(t *testing.T) {
	m := newMonday(t)
	m.exec(`UPDATE special_offerings SET released = true`)
	shown := func() string {
		got := must[*epochsv1.GetTeamDayResponse](t)(m.team().GetTeamDay(m.admin, &epochsv1.GetTeamDayRequest{Date: nine()}))
		var out []string
		seen := map[string]bool{}
		for _, p := range got.People {
			var duties []*epochsv1.TeamDuty
			for _, c := range p.Cells {
				duties = append(duties, c.Duties...)
			}
			for _, d := range duties {
				if p.PersonId != m.petra && p.PersonId != m.stand || d.Coaching || seen[p.PersonId+d.Id] {
					continue
				}
				seen[p.PersonId+d.Id] = true
				who := map[string]string{m.petra: "Petra", m.stand: "stand"}[p.PersonId]
				out = append(out, fmt.Sprintf("%s %s %s special=%v sub=%v open=%v", who, d.Title, d.StartsAt, d.Special, d.SubstituteId == m.stand, d.Open))
			}
		}
		slices.Sort(out)
		return strings.Join(out, "\n")
	}
	const both = "Petra Hütte bauen 08:00 special=true sub=false open=false\nPetra Mathematik: Prozentrechnen 08:30 special="
	if got := shown(); got != both+"false sub=false open=false" {
		t.Errorf("before: %s", got)
	}
	m.decide(m.day, false, m.stand)
	if got := shown(); got != both+"true sub=true open=false\nstand Mathematik: Prozentrechnen 08:30 special=true sub=true open=false" {
		t.Errorf("with a decision: %s", got)
	}
	if err := m.enter(m.other, m.stand); status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "special_day" {
		t.Errorf("another one here: %v", err)
	}
	if got := m.id(`SELECT count(*)::text FROM lesson_substitutes WHERE replaced_id = $1::uuid AND person_id = $2::uuid AND special`, m.petra, m.stand); got != "1" {
		t.Errorf("%s times in the one source", got)
	}
}

// A decision takes the place of what stood before, and whom that concerned hears: of an entry of the view *Team* too, when it is about the same person.
func TestDecide_replacesAnEntry(t *testing.T) {
	entries := func(m *monday) string {
		return m.id(`SELECT count(*)::text FROM notifications WHERE user_id = $1::uuid AND kind = $2`, m.stand, covers.KindSubstitute)
	}
	for name, x := range map[string]struct {
		dropped     bool
		substitute  func(m *monday) string
		state, told string
	}{
		"dropped":         {true, func(*monday) string { return "" }, "dropped", "1"},
		"somebody else":   {false, func(m *monday) string { return m.other }, "covered Anna", "1"},
		"nothing decided": {false, func(*monday) string { return "" }, "covered stands in Anna", "0"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			if err := m.enter(m.stand, ""); err != nil {
				t.Fatal(err)
			}
			m.quiet()
			m.decide(m.day, x.dropped, x.substitute(m))
			if a, b := m.state(), entries(m); a != x.state || b != x.told {
				t.Errorf("%q and she heard %s times, want %q and %s", a, b, x.state, x.told)
			}
		})
	}
}

// Two teachers hold the offering. The second one is at the special day only after the decision: the substitute stands in for the first alone, so the school
// admin decides again, and then she stands in for both.
func TestDecide_twoTeachers(t *testing.T) {
	m := newMonday(t)
	f := m.fields(1, "", "")
	f.SecondTeacherId = m.other
	m.update(f, "")
	m.decide(m.day, false, m.stand)
	shown := func() string {
		c := must[*epochsv1.GetSpecialDayResponse](t)(m.svc.GetSpecialDay(m.admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: m.day.Id})).Clashes
		return fmt.Sprint(len(c), " ", c[0].SubstituteId == m.stand, " ", m.id(`SELECT count(*)::text FROM lesson_substitutes`))
	}
	if got := shown(); got != "1 true 1" {
		t.Errorf("for one: %s", got)
	}
	m.exec(`INSERT INTO special_offering_teachers (offering_id, user_id) SELECT offering_id, $1::uuid FROM special_offerings`, m.other)
	if got := shown(); got != "1 false 1" {
		t.Errorf("the second one is away too: %s", got)
	}
	m.quiet()
	m.decide(m.day, false, m.stand)
	if a, b := shown(), m.told(m.stand); a != "1 true 2" || b != "cover 08:30–09:30" {
		t.Errorf("for both: %s, she heard %q", a, b)
	}
}

// Two special days on one day show one decision: whoever replaces it on the page of the other takes it back for the people it concerned, and it stays as long
// as it fits one of the two.
func TestDecide_twoSpecialDays(t *testing.T) {
	m := newMonday(t)
	other := m.special("Sporttag", "Lauf", m.petra)
	shown := func(d *epochsv1.SpecialDay) string {
		c := must[*epochsv1.GetSpecialDayResponse](t)(m.svc.GetSpecialDay(m.admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Clashes
		if len(c) != 1 {
			t.Fatalf("%d offerings to decide about", len(c))
		}
		return fmt.Sprint(c[0].Dropped, " ", c[0].SubstituteId)
	}
	m.decide(m.day, false, m.stand)
	if a, b := shown(m.day), shown(other); a != "false "+m.stand || b != a {
		t.Errorf("the pages show %q and %q", a, b)
	}
	m.quiet()
	m.decide(other, true, "")
	if a, b, c := m.told(m.stand), m.told(m.petra), m.told(m.coach); a != "cover gone 08:30–09:30" || b != a || c != "dropped 08:30–09:30" {
		t.Errorf("who stood in heard %q, Petra %q, the coach %q", a, b, c)
	}
	if got := m.state(); got != "dropped" {
		t.Errorf("after the other page: %s", got)
	}
	// It still fits the first special day when the second goes, and says nothing.
	m.quiet()
	m.remove(other)
	if a, b := shown(m.day), m.told(m.coach); a != "true " || b != "" {
		t.Errorf("after the other was deleted: %q, the coach heard %q", a, b)
	}
	m.remove(m.day)
	if a, b := m.heard(), m.state(); a != "0" || b != "dropped" {
		t.Errorf("after both: %s notices, %s", a, b)
	}
}

// Whichever statement fails, a decision and the notices about it are undone together.
func TestDecide_everyFailedStatement(t *testing.T) {
	m := newMonday(t)
	pool, cut := testfx.Faulty(t, m.pool)
	broken := special.NewService(command.Runner{Feature: "epochs", Pool: pool, Clock: m.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	const state = `SELECT concat_ws('/', (SELECT string_agg(c::text, ',' ORDER BY c.cover_id) FROM lesson_covers c), (SELECT count(*) FROM staff_members), (SELECT count(*) FROM notifications),
		(SELECT count(*) FROM background_jobs), (SELECT count(*) FROM domain_events))`
	decide := func(dropped bool, substitute string) func() error {
		return func() error {
			_, err := broken.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id, OfferingId: m.usual, Date: nine(), Dropped: dropped, SubstituteId: substitute})
			return err
		}
	}
	if err := m.enter(m.stand, ""); err != nil {
		t.Fatal(err)
	}
	cut.EveryStatement(t, m.pool, "somebody else than the one entered", state, decide(false, m.other))
	m.decide(m.day, false, m.stand)
	cut.EveryStatement(t, m.pool, "dropped in the place of a substitute", state, decide(true, ""))
}

// leaves ends the access of somebody of the team, as the job of the exit does.
func (m *monday) leaves(user string) {
	m.t.Helper()
	bg, now := context.Background(), m.clock.Now()
	if err := pgx.BeginFunc(bg, m.pool, func(tx pgx.Tx) error {
		if _, err := people.EndStaffAccess(bg, tx, now, m.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)), user); err != nil {
			return err
		}
		return m.office().Changed(bg, tx, now, user)
	}); err != nil {
		m.t.Fatal(err)
	}
}

// office is the people service with what the feature registers, in its order.
func (m *monday) office() *people.Service {
	hooks := &people.Hooks{}
	hooks.AddLifecycle(offerings.Handover{})
	hooks.AddLifecycle(special.Handover{})
	hooks.AddContacts(m.svc)
	return people.NewService(m.pool, m.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "").WithHooks(hooks)
}

// Petra leaves before the special day, and one teacher takes over all she holds: the clash is the same with the successor, so a dropped lesson stays dropped.
// Whoever stood in did so for Petra, so the lesson is open again. Nobody hears of a decision.
func TestHandOver(t *testing.T) {
	for name, want := range map[string]string{"dropped": "dropped", "with a substitute": "Anna"} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			if name == "dropped" {
				m.decide(m.day, true, "")
			} else {
				m.decide(m.day, false, m.stand)
			}
			m.quiet()
			bg, now := context.Background(), m.clock.Now()
			if err := pgx.BeginFunc(bg, m.pool, func(tx pgx.Tx) error {
				out, err := m.office().HandOver(bg, tx, now, people.HandoverPlan{From: m.petra, Successor: people.Taker{ID: m.other, Teaches: true},
					LastDay: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)}, notify.NewBatch("", now))
				if err == nil && len(out.Open) > 0 {
					t.Errorf("open: %v", out.Open)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if a, b := m.state(), m.heard(); a != want || b != "0" {
				t.Errorf("after the hand-over: %q, want %q; %s notices", a, want, b)
			}
		})
	}
}

// The epoch is moved, with a reason, so that the special day lies after its end: there is no lesson, so nobody stands in.
func TestFits_epochWithOtherDays(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, false, m.stand)
	m.quiet()
	var first, opens, closes time.Time
	if err := m.pool.QueryRow(context.Background(), `SELECT lower(active_period), lower(enrolment_window), upper(enrolment_window) FROM epochs WHERE epoch_id = $1::uuid`, m.epoch).
		Scan(&first, &opens, &closes); err != nil {
		t.Fatal(err)
	}
	day := func(t time.Time) *commonv1.LocalDate { return command.WireDay(t) }
	epochs := catalog.NewService(m.pool, m.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	out := must[*epochsv1.SaveEpochResponse](t)(epochs.SaveEpoch(m.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: m.epoch, OverrideReason: "test", Dates: &epochsv1.EpochDates{
		FirstDay: day(first), LastDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 6}, ClosingFirstDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2},
		ClosingLastDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 6}, EnrolmentFirstDay: day(opens.In(clock.Zurich)), EnrolmentLastDay: day(closes.In(clock.Zurich)),
		EnrolmentClosesAt: closes.In(clock.Zurich).Format("15:04")}}))
	if len(out.Warnings) != 0 {
		t.Fatalf("held back: %v", out.Warnings)
	}
	if a, b := m.state(), m.heard(); a != "" || b != "0" {
		t.Errorf("after the epoch moved: %q, %s notices", a, b)
	}
}

// Two people decide about the same lesson at the same moment, on the page of the special day and on the view *Team*: one after the other, so one decision stands,
// the page shows it, and whoever stood in for that moment has heard that she does not.
func TestDecide_atTheSameTime(t *testing.T) {
	m := newMonday(t)
	for round := range 8 {
		m.exec(`DELETE FROM lesson_covers`)
		m.quiet()
		calls := []func() error{
			func() error {
				_, err := m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id, OfferingId: m.usual, Date: nine(), Dropped: true})
				return err
			},
			func() error {
				_, err := m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id, OfferingId: m.usual, Date: nine(), SubstituteId: m.stand})
				return err
			},
			func() error { return m.enter(m.other, "") },
		}
		done := make(chan error, len(calls))
		for _, call := range calls {
			go func() { done <- call() }()
		}
		for range calls {
			// Who enters somebody on the view after a decision is told that it was decided, or that the lesson is not there.
			if err := <-done; err != nil && !slices.Contains([]codes.Code{codes.FailedPrecondition, codes.NotFound}, status.Code(err)) {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		// The last word a person heard is what holds for her.
		stand, other := strings.HasSuffix(m.told(m.stand), "cover 08:30–09:30"), m.id(`SELECT count(*)::text FROM notifications WHERE user_id = $1::uuid AND kind = $2`, m.other, covers.KindSubstitute)
		if got := m.state(); got != "dropped" && got != "covered stands in Anna" || stand != (got != "dropped") || other != "0" && other != "2" {
			t.Errorf("round %d: %q, who stands in heard %q, the other %s", round, got, m.told(m.stand), other)
		}
		if n := m.id(`SELECT count(*)::text FROM lesson_covers`); n != "1" {
			t.Errorf("round %d: %s decisions", round, n)
		}
	}
}

// back takes the dropped lesson back, on the page of a special day or, without one, on the view *Team*.
func (m *monday) back(d string) error {
	_, err := m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d, OfferingId: m.usual, Date: nine(), WasDropped: true})
	return err
}

// still is what the view *Team* says of lessons that are dropped although the reason is gone.
func (m *monday) still(ctx context.Context) string {
	m.t.Helper()
	got := must[*epochsv1.GetTeamDayResponse](m.t)(m.team().GetTeamDay(ctx, &epochsv1.GetTeamDayRequest{Date: nine()}))
	out := []string{}
	for _, x := range got.Dropped {
		out = append(out, fmt.Sprintf("%s %s–%s %s", x.Title, x.StartsAt, x.EndsAt, strings.Join(x.Teachers, ", ")))
	}
	return fmt.Sprintf("%v %s", got.MayTakeBack, strings.Join(out, "; "))
}

// listed is the usual offering on the page of the special day.
func (m *monday) listed() string {
	m.t.Helper()
	var out []string
	for _, c := range must[*epochsv1.GetSpecialDayResponse](m.t)(m.svc.GetSpecialDay(m.admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: m.day.Id})).Clashes {
		out = append(out, fmt.Sprintf("dropped=%v gone=%v %d %s", c.Dropped, c.ReasonGone, c.Children, strings.Join(c.TeacherNames, ", ")))
	}
	return strings.Join(out, "; ")
}

// own is what Petra reads of the dropped lesson: in her usual week, or on the special day.
func (m *monday) own() string {
	m.t.Helper()
	ctx := session.WithPrincipal(context.Background(), session.Principal{SessionID: "s", Roles: authz.RoleTeacher, UserID: m.petra})
	got := must[*epochsv1.GetSpecialWeekResponse](m.t)(m.svc.GetSpecialWeek(ctx, &epochsv1.GetSpecialWeekRequest{EpochId: m.epoch}))
	out := []string{}
	for _, x := range got.Changes {
		out = append(out, "usual week: "+x.Title)
	}
	for _, w := range got.Weeks {
		for _, x := range w.Lessons {
			if x.State == epochsv1.DayLessonState_DAY_LESSON_STATE_DROPPED {
				out = append(out, w.Name+": "+x.Title)
			}
		}
	}
	return strings.Join(out, "; ")
}

// The special offering is moved to the afternoon, or the whole special day is deleted: the lesson stays dropped, and it stands on the view *Team* of the day, and at
// the special day as long as there is one, until the school admin takes it back. Then the children it goes on for and their coaches hear that it takes place after all.
func TestDropped_reasonGone(t *testing.T) {
	const at, line = "epochs.special_dropped", "Mathematik: Prozentrechnen 08:30–09:30 Petra L."
	for name, x := range map[string]struct {
		change      func(m *monday)
		day         bool // it is taken back at the special day
		listed, own string
	}{
		"moved, taken back at the special day": {func(m *monday) { m.moved("14:00", "15:00") }, true, "dropped=true gone=true 1 Petra Lang", "Projektwoche Wald: Mathematik: Prozentrechnen"},
		"moved, taken back on the view Team":   {func(m *monday) { m.moved("14:00", "15:00") }, false, "dropped=true gone=true 1 Petra Lang", "Projektwoche Wald: Mathematik: Prozentrechnen"},
		"deleted":                              {func(m *monday) { m.remove(m.day) }, false, "", "usual week: Mathematik: Prozentrechnen"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			m.decide(m.day, true, "")
			if got := m.still(m.admin); got != "true " {
				t.Errorf("while the reason is there: %q", got)
			}
			first := m.told(m.child)
			m.quiet()
			x.change(m)
			if a, b := m.state(), m.told(m.child)+m.told(m.coach); a != "dropped" || b != "" {
				t.Errorf("after the change: %s, heard %q", a, b)
			}
			if got := m.still(m.admin); got != "true "+line {
				t.Errorf("on the view: %q", got)
			}
			teacher := session.WithPrincipal(context.Background(), session.Principal{SessionID: "s", Roles: authz.RoleTeacher, UserID: m.other})
			if got := m.still(teacher); got != "false "+line {
				t.Errorf("for a teacher: %q", got)
			}
			if got := m.own(); got != x.own {
				t.Errorf("Petra reads %q", got)
			}
			day := ""
			if x.listed != "" {
				if got := m.listed(); got != x.listed {
					t.Errorf("at the special day: %q", got)
				}
				// Nobody is away, so nobody stands in.
				_, err := m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id, OfferingId: m.usual, Date: nine(), SubstituteId: m.stand})
				if status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "reason_gone" {
					t.Errorf("a substitute: %v", err)
				}
				if x.day {
					day = m.day.Id
				}
			}
			m.quiet()
			if err := m.back(day); err != nil {
				t.Fatal(err)
			}
			if a, b := m.told(m.child), m.told(m.coach); first != "dropped 08:30–09:30" || a != "dropped on 08:30–09:30" || b != a {
				t.Errorf("Anna heard %q, then %q, the coach %q", first, a, b)
			}
			if a, b, c := m.state(), m.still(m.admin), m.id(`SELECT count(*)::text FROM domain_events WHERE type = $1`, covers.EventType); a != "Anna" || b != "true " || c == "0" {
				t.Errorf("taken back: %s, on the view %q, %s live events", a, b, c)
			}
			// The words on the page and in the mail.
			raw := []byte(m.id(`SELECT encode(payload, 'escape') FROM notifications WHERE user_id = $1::uuid AND kind = $2`, m.child, at))
			if !strings.Contains(string(raw), "Mathematik: Prozentrechnen") {
				t.Errorf("without its title: %q", raw)
			}
			// Once more says nothing.
			m.quiet()
			if err := m.back(day); err != nil || m.heard() != "0" {
				t.Errorf("once more: %v, %s notices", err, m.heard())
			}
		})
	}
}

// The view *Team* and the page of the special day still offer to take a dropped lesson back when its reason came back and somebody else let a substitute hold it:
// the click changes nothing.
func TestBack_whileSomebodyStandsIn(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, true, "")
	m.moved("14:00", "15:00")
	if got := m.still(m.admin); !strings.HasPrefix(got, "true Mathematik") {
		t.Fatalf("on the view: %q", got)
	}
	m.moved("08:00", "09:00")
	m.decide(m.day, false, m.stand)
	m.quiet()
	for name, day := range map[string]string{"the view Team": "", "the special day": m.day.Id} {
		if err := m.back(day); err != nil {
			t.Fatal(err)
		}
		if a, b := m.state(), m.heard(); a != "covered stands in Anna" || b != "0" {
			t.Errorf("%s: %s, %s notices", name, a, b)
		}
	}
}

// The page of the special day shows somebody who stands in, and by now it is somebody else, or the lesson is dropped: taking her back changes nothing. Whom the page
// shows is taken back.
func TestBack_aSubstitute(t *testing.T) {
	for name, x := range map[string]struct {
		since func(m *monday)
		state string
		told  string
	}{
		"as shown":      {func(*monday) {}, "Anna", "cover gone 08:30–09:30"},
		"somebody else": {func(m *monday) { m.decide(m.day, false, m.other) }, "covered Anna", ""},
		"dropped":       {func(m *monday) { m.decide(m.day, true, "") }, "dropped", ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			m.decide(m.day, false, m.stand)
			x.since(m)
			m.quiet()
			m.decide(m.day, false, "")
			if a, b := m.state(), m.told(m.stand); a != x.state || b != x.told || (b == "") != (m.heard() == "0") {
				t.Errorf("%s, she heard %q, %s notices", a, b, m.heard())
			}
		})
	}
}

// Without a special day a lesson is only taken back: nobody drops one or stands in.
func TestSetOfferingCover_withoutASpecialDay(t *testing.T) {
	m := newMonday(t)
	for name, x := range map[string]struct {
		req  *epochsv1.SetOfferingCoverRequest
		want string
	}{
		"dropped":           {&epochsv1.SetOfferingCoverRequest{OfferingId: m.usual, Dropped: true}, "special_day"},
		"a substitute":      {&epochsv1.SetOfferingCoverRequest{OfferingId: m.usual, SubstituteId: m.stand}, "special_day"},
		"a substitute gone": {&epochsv1.SetOfferingCoverRequest{OfferingId: m.usual, WasSubstituteId: m.stand}, "special_day"},
		"no offering":       {&epochsv1.SetOfferingCoverRequest{}, "offering"},
		"an unknown one":    {&epochsv1.SetOfferingCoverRequest{OfferingId: uuid.New().String(), WasDropped: true}, "offering"},
		"nothing to change": {&epochsv1.SetOfferingCoverRequest{OfferingId: m.usual, WasDropped: true}, ""},
	} {
		x.req.IdempotencyKey, x.req.Date = key(), nine()
		if _, err := m.svc.SetOfferingCover(m.admin, x.req); status.Convert(err).Message() != x.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := m.heard(); got != "0" {
		t.Errorf("%s notices", got)
	}
}

func (m *monday) moved(start, end string) {
	m.t.Helper()
	m.exec(`UPDATE special_offerings SET starts_at = $1::text::time, ends_at = $2::text::time`, start, end)
}

// Somebody was asked to stand in and the time of the offering changed, so it does not fit any more. Whoever decides anew tells her that she does not stand in, at the time
// she was told, on both ways; whoever stays hears only the new time. There is nothing left to take back.
func TestReplaced_whoDidNotFitAnyMore(t *testing.T) {
	entries := func(m *monday, user string) string {
		return m.id(`SELECT coalesce(string_agg(CASE WHEN position('08:45' IN encode(payload, 'escape')) > 0 THEN 'new' ELSE 'old' END, ' ' ORDER BY notification_id), '') FROM notifications
			WHERE user_id = $1::uuid AND kind = $2`, user, covers.KindSubstitute)
	}
	later := func(m *monday) {
		m.update(m.fields(1, "08:45", "09:45"), "")
		m.quiet()
	}
	for name, x := range map[string]struct {
		before, after func(m *monday)
		// What the first and the other person hear of the decisions, and of the entries.
		first, other, firstEntry, otherEntry string
	}{
		"a decision by a decision": {func(m *monday) { m.decide(m.day, false, m.stand) }, func(m *monday) { m.decide(m.day, false, m.other) }, "cover gone 08:30–09:30", "cover 08:45–09:45", "", ""},
		"a decision by dropping":   {func(m *monday) { m.decide(m.day, false, m.stand) }, func(m *monday) { m.decide(m.day, true, "") }, "cover gone 08:30–09:30", "", "", ""},
		"a decision taken back":    {func(m *monday) { m.decide(m.day, false, m.stand) }, func(m *monday) { m.decide(m.day, false, "") }, "", "", "", ""},
		"a decision, the same one": {func(m *monday) { m.decide(m.day, false, m.stand) }, func(m *monday) { m.decide(m.day, false, m.stand) }, "cover 08:45–09:45", "", "", ""},
		"a decision by an entry":   {func(m *monday) { m.decide(m.day, false, m.stand) }, func(m *monday) { m.entered(m.other) }, "", "", "old", "new"},
		"an entry by an entry":     {func(m *monday) { m.entered(m.stand) }, func(m *monday) { m.entered(m.other) }, "", "", "old", "new"},
		"an entry, the same one":   {func(m *monday) { m.entered(m.stand) }, func(m *monday) { m.entered(m.stand) }, "", "", "new", ""},
		"an entry by a decision":   {func(m *monday) { m.entered(m.stand) }, func(m *monday) { m.decide(m.day, false, m.other) }, "", "cover 08:45–09:45", "old", ""},
		"an entry by dropping":     {func(m *monday) { m.entered(m.stand) }, func(m *monday) { m.decide(m.day, true, "") }, "", "", "old", ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			x.before(m)
			later(m)
			x.after(m)
			got := []string{m.told(m.stand), m.told(m.other), entries(m, m.stand), entries(m, m.other)}
			if want := []string{x.first, x.other, x.firstEntry, x.otherEntry}; !slices.Equal(got, want) {
				t.Errorf("heard %q, want %q", got, want)
			}
		})
	}
}

// Another teacher took the offering over: the entry was for the one before, and whoever enters somebody anew tells the first one all the same.
func TestReplaced_anotherTeacher(t *testing.T) {
	m := newMonday(t)
	m.entered(m.stand)
	m.update(m.fields(1, "", ""), m.other)
	m.quiet()
	third := m.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id <> ALL($2::uuid[]) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher),
		[]string{m.petra, m.coach, m.stand, m.other})
	must[*epochsv1.SaveSubstituteResponse](t)(m.team().SaveSubstitute(m.admin, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: nine(), DutyId: m.usual, ReplacedId: m.other,
		PersonId: third, Anyway: true}))
	if got := m.id(`SELECT string_agg(n, ' ' ORDER BY n) FROM (SELECT CASE user_id WHEN $1::uuid THEN 'first' WHEN $2::uuid THEN 'third' ELSE 'somebody' END AS n FROM notifications WHERE kind = $3) x`,
		m.stand, third, covers.KindSubstitute); got != "first third" {
		t.Errorf("heard: %s", got)
	}
}

func (m *monday) entered(person string) {
	m.t.Helper()
	if err := m.enter(person, ""); err != nil {
		m.t.Fatal(err)
	}
}
