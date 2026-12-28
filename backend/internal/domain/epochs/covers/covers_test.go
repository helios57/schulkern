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
	"github.com/helios57/schulkern/backend/internal/core/override"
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

// decide lets the school admin decide on the page of a special day; nobody has heard anything afterwards.
func (m *monday) decide(d *epochsv1.SpecialDay, dropped bool, substitute string) {
	m.t.Helper()
	must[*epochsv1.SetOfferingCoverResponse](m.t)(m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: m.usual,
		Date: nine(), Dropped: dropped, SubstituteId: substitute}))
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
	rows, err := m.pool.Query(context.Background(), `SELECT kind, payload FROM notifications WHERE user_id = $1::uuid AND kind = ANY($2) ORDER BY notification_id`, user, []string{covers.KindCover, covers.KindDropped, covers.KindOpen})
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

// state is what the database says: the decision, whether the substitute has a lesson on the Monday, whether Anna has, and how many live events of special days
// went out.
func (m *monday) state() string {
	m.t.Helper()
	return m.id(`SELECT concat_ws(' ', coalesce((SELECT string_agg(decision, ',') FROM offering_covers), 'none'),
		'stands in ' || (SELECT count(*) FROM teacher_days(ARRAY[$1::uuid], '2026-11-09', '2026-11-10') WHERE stands_in),
		'Anna ' || coalesce((SELECT string_agg(to_char(day, 'DD'), ',') FROM student_lessons(ARRAY[$2::uuid], '2026-11-09', '2026-11-10') WHERE lesson_id = $3::uuid), '-'),
		'events ' || (SELECT count(*) FROM domain_events WHERE type = $4))`, m.stand, m.anna, m.usual, covers.EventType)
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

// A decision about a usual offering follows every change of the offering: one that does not fit any more goes, and whom it concerned hears; a substitute who
// stays hears of the new time.
func TestFollow(t *testing.T) {
	for name, x := range map[string]struct {
		change func(m *monday)
		// What is left of a substitute and of a dropped lesson, and who hears: the substitute and Petra, then the coach and Anna.
		substitute, stands, petra string
		dropped, coach            string
	}{
		"another weekday": {func(m *monday) { m.update(m.fields(2, "", ""), "") },
			"none stands in 0 Anna 10 events 1", "cover gone 08:30–09:30", "cover gone 08:30–09:30", "none stands in 0 Anna 10 events 1", ""},
		"later on the day": {func(m *monday) { m.update(m.fields(1, "14:00", "15:00"), "") },
			"none stands in 0 Anna 09 events 1", "cover gone 08:30–09:30", "cover gone 08:30–09:30", "none stands in 0 Anna 09 events 1", "dropped on 08:30–09:30"},
		"a little later": {func(m *monday) { m.update(m.fields(1, "08:45", "09:45"), "") },
			"SUBSTITUTE stands in 1 Anna 09 events 1", "cover 08:45–09:45", "", "DROPPED stands in 0 Anna - events 1", ""},
		"the same again": {func(m *monday) { m.update(m.fields(1, "", ""), "") }, "SUBSTITUTE stands in 1 Anna 09 events 0", "", "", "DROPPED stands in 0 Anna - events 0", ""},
		"another teacher": {func(m *monday) { m.update(m.fields(1, "", ""), m.other) },
			"none stands in 0 Anna 09 events 1", "cover gone 08:30–09:30", "", "none stands in 0 Anna 09 events 1", "dropped on 08:30–09:30"},
		"cancelled": {func(m *monday) {
			must[*epochsv1.CancelOfferingResponse](t)(m.off.CancelOffering(m.admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual}))
		}, "none stands in 0 Anna - events 1", "cover gone 08:30–09:30", "cover gone 08:30–09:30", "none stands in 0 Anna - events 1", ""},
		"other windows of the grid": {func(m *monday) { m.windows("09:05", "09:40") },
			"none stands in 0 Anna 09 events 1", "cover gone 08:30–09:30", "cover gone 08:30–09:30", "none stands in 0 Anna 09 events 1", "dropped on 08:30–09:30"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			m.decide(m.day, false, m.stand)
			m.quiet()
			x.change(m)
			if got := m.state(); got != x.substitute {
				t.Errorf("with a substitute: %s, want %s", got, x.substitute)
			}
			if a, b := m.told(m.stand), m.told(m.petra); a != x.stands || b != x.petra {
				t.Errorf("who stood in heard %q, Petra %q; want %q, %q", a, b, x.stands, x.petra)
			}
			m = newMonday(t)
			m.decide(m.day, true, "")
			m.quiet()
			x.change(m)
			if got := m.state(); got != x.dropped {
				t.Errorf("dropped: %s, want %s", got, x.dropped)
			}
			if a, b := m.told(m.coach), m.told(m.child); a != x.coach || b != x.coach {
				t.Errorf("the coach heard %q, Anna %q; want %q", a, b, x.coach)
			}
		})
	}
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

// entered is what an entry of the view *Team* became, and what whoever stood in heard of it.
func (m *monday) entered() string {
	m.t.Helper()
	left := m.id(`SELECT count(*) || ' ' || (SELECT count(*) FROM teacher_days(ARRAY[$1::uuid], '2026-11-09', '2026-11-10') WHERE stands_in) FROM day_substitutions`, m.stand)
	rows := must[pgx.Rows](m.t)(m.pool.Query(context.Background(), `SELECT payload FROM notifications WHERE user_id = $1::uuid AND kind = $2 ORDER BY notification_id`, m.stand, covers.KindSubstitute))
	for _, raw := range must[[][]byte](m.t)(pgx.CollectRows(rows, pgx.RowTo[[]byte])) {
		p := must[notify.Params](m.t)(notify.ParseParams(raw))
		left += ", " + p.After + " " + p.Before
	}
	return left
}

// An entry of the view *Team* follows every change of its offering in the same transaction, and whoever stands in hears.
func TestFollow_entry(t *testing.T) {
	for name, x := range map[string]struct {
		change func(m *monday)
		want   string
	}{
		"another weekday": {func(m *monday) { m.update(m.fields(2, "", ""), "") }, "0 0, out 2026-11-09|08:30–09:30"},
		"a new time":      {func(m *monday) { m.update(m.fields(1, "14:00", "15:00"), "") }, "1 1, in 2026-11-09|14:00–15:00"},
		"the same again":  {func(m *monday) { m.update(m.fields(1, "", ""), "") }, "1 1"},
		"cancelled": {func(m *monday) {
			must[*epochsv1.CancelOfferingResponse](t)(m.off.CancelOffering(m.admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual}))
		}, "0 0, out 2026-11-09|08:30–09:30"},
		"other windows of the grid": {func(m *monday) { m.windows("08:35", "09:40") }, "1 1, in 2026-11-09|08:35–09:40"},
		"dropped at a special day":  {func(m *monday) { m.decide(m.day, true, "") }, "0 0, out 2026-11-09|08:30–09:30"},
		"a decision for the same":   {func(m *monday) { m.decide(m.day, false, m.other) }, "0 0, out 2026-11-09|08:30–09:30"},
		"her account is locked": {func(m *monday) {
			m.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, m.stand)
			m.changed(m.stand)
		}, "0 0"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			if err := m.enter(m.stand, ""); err != nil {
				t.Fatal(err)
			}
			m.quiet()
			x.change(m)
			if got := m.entered(); got != x.want {
				t.Errorf("%q, want %q", got, x.want)
			}
		})
	}
}

// Whoever stands in for a coaching hears when it is removed, whole or from a day on; the entry of another lesson stays.
func TestFollow_coachingRemoved(t *testing.T) {
	for name, first := range map[string]string{"whole": "2026-11-09", "from the day on": "2026-10-26"} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			coaching := m.id(`INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, starts_at, ends_at, repeat, first_day, updated_at, row_version)
				VALUES ($1::uuid, default_time_grid_id(), 1, '15:00', '15:45', 'WEEKLY', $2::date, $3, 1) RETURNING appointment_id::text`, m.petra, first, m.clock.Now())
			m.exec(`INSERT INTO coaching_appointment_students VALUES ($1::uuid, $2::uuid)`, coaching, m.anna)
			if err := m.enter(m.stand, ""); err != nil {
				t.Fatal(err)
			}
			must[*epochsv1.SaveSubstituteResponse](t)(m.team().SaveSubstitute(m.admin, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: nine(), DutyId: coaching,
				ReplacedId: m.petra, PersonId: m.stand, Anyway: true}))
			m.quiet()
			c := plans.NewCoachingService(plans.NewService(m.pool, m.clock, slog.New(slog.NewTextHandler(io.Discard, nil))))
			must[*epochsv1.DeleteCoachingAppointmentResponse](t)(c.DeleteCoachingAppointment(m.admin, &epochsv1.DeleteCoachingAppointmentRequest{IdempotencyKey: key(),
				AppointmentId: coaching, FromDay: nine()}))
			if got := m.entered(); got != "1 1, out 2026-11-09|15:00–15:45" {
				t.Error(got)
			}
		})
	}
}

func (m *monday) changed(user string) {
	m.t.Helper()
	bg := context.Background()
	if err := pgx.BeginFunc(bg, m.pool, func(tx pgx.Tx) error { return m.svc.PeopleChanged(bg, tx, m.clock.Now(), user) }); err != nil {
		m.t.Fatal(err)
	}
}

// Somebody whose account is locked holds nothing for anybody: the decision of the special day goes, and the school admin decides again.
func TestFollow_substituteLocked(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, false, m.stand)
	m.quiet()
	m.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, m.stand)
	m.changed(m.stand)
	if got := m.state(); got != "none stands in 0 Anna 09 events 1" {
		t.Error(got)
	}
	if got := m.told(m.petra); got != "open 08:30–09:30" {
		t.Errorf("Petra heard %q", got)
	}
}

// The cancellation a teacher asked for is approved: that is no command of the offering, and the decision goes with it all the same.
func TestFollow_cancellationApproved(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, false, m.stand)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	requests := override.NewService(m.pool, m.clock, log, m.off.Overrides(), nil)
	petra := session.WithPrincipal(context.Background(), session.Principal{SessionID: "s", Roles: authz.RoleTeacher, UserID: m.petra})
	asked := must[*epochsv1.CancelOfferingResponse](t)(m.off.CancelOffering(petra, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual, OverrideReason: "Lager"}))
	if !asked.Requested {
		t.Fatal("no request")
	}
	m.quiet()
	must[*corev1.DecideOverrideRequestResponse](t)(requests.DecideOverrideRequest(m.admin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: asked.RequestId, Approve: true, Reason: "gut"}))
	if got := m.state(); got != "none stands in 0 Anna - events 1" {
		t.Error(got)
	}
	if got := m.told(m.stand); got != "cover gone 08:30–09:30" {
		t.Errorf("who stood in heard %q", got)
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

// A substitute who takes the offering over does not stand in for anybody any more, and what is over stays as it was.
func TestFollow_substituteTeachesIt(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, false, m.stand)
	m.clock.Set(time.Date(2026, 11, 10, 8, 0, 0, 0, clock.Zurich))
	m.update(m.fields(1, "", ""), m.other)
	if got := m.id(`SELECT string_agg(decision, ',') FROM offering_covers`); got != "SUBSTITUTE" {
		t.Errorf("the decision of yesterday: %s", got)
	}
	m.clock.Set(time.Date(2026, 11, 6, 8, 0, 0, 0, clock.Zurich))
	f := m.fields(1, "", "")
	f.SecondTeacherId = m.petra
	m.update(f, m.stand)
	if got := m.id(`SELECT coalesce(string_agg(decision, ','), 'none') FROM offering_covers`); got != "none" {
		t.Errorf("she stands in for herself: %s", got)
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
	if got := m.state(); got != "DROPPED stands in 0 Anna - events 2" {
		t.Errorf("both pages hear of it: %s", got)
	}
	// It still fits the first special day when the second goes, and says nothing.
	m.quiet()
	d := must[*epochsv1.GetSpecialDayResponse](t)(m.svc.GetSpecialDay(m.admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: other.Id})).Day
	must[*epochsv1.DeleteSpecialDayResponse](t)(m.svc.DeleteSpecialDay(m.admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
	if a, b := shown(m.day), m.told(m.coach); a != "true " || b != "" {
		t.Errorf("after the other was deleted: %q, the coach heard %q", a, b)
	}
	d = must[*epochsv1.GetSpecialDayResponse](t)(m.svc.GetSpecialDay(m.admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: m.day.Id})).Day
	must[*epochsv1.DeleteSpecialDayResponse](t)(m.svc.DeleteSpecialDay(m.admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
	if a, b := m.told(m.coach), m.state(); a != "dropped on 08:30–09:30" || !strings.HasPrefix(b, "none stands in 0 Anna 09") {
		t.Errorf("after both: the coach heard %q, %s", a, b)
	}
}

// A child whose change takes the clash away: the open pages hear that the decision is gone, also when no place got free.
func TestSettle_tellsThePages(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, false, m.stand)
	m.quiet()
	hooks := &people.Hooks{}
	hooks.AddContacts(m.svc)
	office := people.NewService(m.pool, m.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "").WithHooks(hooks)
	must[*corev1.SetStudentClassResponse](t)(office.SetStudentClass(m.admin, &corev1.SetStudentClassRequest{IdempotencyKey: key(), StudentId: m.anna, Grade: 7,
		ClassId: m.id(`SELECT class_id::text FROM classes WHERE name = '5./6. Klasse' ORDER BY class_id LIMIT 1`), Reason: "test"}))
	if got := m.state(); got != "none stands in 0 Anna - events 1" {
		t.Errorf("after Anna belongs to the special day: %s", got)
	}
}

// Whichever statement fails, the change of the offering and what follows it are undone together.
func TestFollow_everyFailedStatement(t *testing.T) {
	m := newMonday(t)
	pool, cut := testfx.Faulty(t, m.pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	broken := offerings.NewService(pool, m.clock, log)
	broken.Places = plans.NewService(pool, m.clock, log)
	const state = `SELECT concat_ws('/', (SELECT string_agg(c::text, ',' ORDER BY c.offering_id, c.day) FROM offering_covers c), (SELECT string_agg(o::text, ',' ORDER BY o.offering_id) FROM module_offerings o),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM background_jobs), (SELECT count(*) FROM domain_events))`
	move := func(f *epochsv1.OfferingFields) func() error {
		return func() error {
			_, err := broken.UpdateOffering(m.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual, Fields: f})
			return err
		}
	}
	m.decide(m.day, false, m.stand)
	cut.EveryStatement(t, m.pool, "a new time for the substitute", state, move(m.fields(1, "08:45", "09:45")))
	cut.EveryStatement(t, m.pool, "the substitute left", state, func() error {
		run := command.Runner{Feature: "epochs", Log: log}
		return run.Done("leaving", pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(context.Background(), `UPDATE users SET roles = 0, status = 'LOCKED' WHERE user_id = $1::uuid`, m.stand); err != nil {
				return err
			}
			return m.svc.PeopleChanged(context.Background(), tx, m.clock.Now(), m.stand)
		}))
	})
	m.decide(m.day, true, "")
	cut.EveryStatement(t, m.pool, "the decision goes", state, move(m.fields(1, "14:00", "15:00")))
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

// Petra leaves before the special day, and one teacher takes over all she holds, first the usual offering, then her two special ones: the clash is the same
// with the successor, so the decision stands and nobody hears of it.
func TestHandOver_keepsTheDecision(t *testing.T) {
	for name, dropped := range map[string]bool{"dropped": true, "with a substitute": false} {
		t.Run(name, func(t *testing.T) {
			m := newMonday(t)
			must[*epochsv1.SaveSpecialOfferingResponse](t)(m.svc.SaveSpecialOffering(m.admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id,
				Fields: &epochsv1.SpecialOfferingFields{Title: "Spuren", Days: []*commonv1.LocalDate{nine()}, StartsAt: "09:00", EndsAt: "10:00", TeacherIds: []string{m.petra}}}))
			want := "DROPPED stands in 0 Anna - events 2"
			if dropped {
				m.decide(m.day, true, "")
			} else {
				m.decide(m.day, false, m.stand)
				want = "SUBSTITUTE stands in 1 Anna 09 events 2"
			}
			m.quiet()
			bg, now := context.Background(), m.clock.Now()
			if err := pgx.BeginFunc(bg, m.pool, func(tx pgx.Tx) error {
				b := notify.NewBatch("", now)
				out, err := m.office().HandOver(bg, tx, now, people.HandoverPlan{From: m.petra, Successor: people.Taker{ID: m.other, Teaches: true},
					LastDay: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)}, b)
				if err == nil && len(out.Open) > 0 {
					t.Errorf("open: %v", out.Open)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if n := m.id(`SELECT count(*)::text FROM (SELECT user_id FROM special_offering_teachers UNION ALL SELECT user_id FROM module_offering_teachers WHERE offering_id = $2::uuid) x WHERE user_id = $1::uuid`, m.other, m.usual); n != "3" {
				t.Errorf("the successor holds %s of three offerings", n)
			}
			if got := m.state(); got != want {
				t.Errorf("after the hand-over: %s, want %s", got, want)
			}
			if a, b, c := m.told(m.stand), m.told(m.coach), m.told(m.child); a+b+c != "" {
				t.Errorf("who stands in heard %q, the coach %q, Anna %q", a, b, c)
			}
		})
	}
}

// The epoch is moved, with a reason, so that the special day lies after its end: there is no lesson to decide about, and who stood in and Petra hear.
func TestFollow_epochWithOtherDays(t *testing.T) {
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
	epochs.DaysMoved = covers.SettleNow
	out := must[*epochsv1.SaveEpochResponse](t)(epochs.SaveEpoch(m.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: m.epoch, OverrideReason: "test", Dates: &epochsv1.EpochDates{
		FirstDay: day(first), LastDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 6}, ClosingFirstDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 2},
		ClosingLastDay: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 6}, EnrolmentFirstDay: day(opens.In(clock.Zurich)), EnrolmentLastDay: day(closes.In(clock.Zurich)),
		EnrolmentClosesAt: closes.In(clock.Zurich).Format("15:04")}}))
	if len(out.Warnings) != 0 {
		t.Fatalf("held back: %v", out.Warnings)
	}
	if got := m.state(); got != "none stands in 0 Anna - events 1" {
		t.Errorf("after the epoch moved: %s", got)
	}
	if a, b := m.told(m.stand), m.told(m.petra); a != "cover gone 08:30–09:30" || b != a {
		t.Errorf("who stood in heard %q, Petra %q", a, b)
	}
}

// Whoever stands in leaves the school: the decision goes with her, and the school admin, who has to decide again, and Petra hear.
func TestFollow_substituteLeaves(t *testing.T) {
	m := newMonday(t)
	m.decide(m.day, false, m.stand)
	m.quiet()
	m.leaves(m.other) // somebody else
	if got := m.state(); got != "SUBSTITUTE stands in 1 Anna 09 events 0" {
		t.Errorf("after somebody else left: %s", got)
	}
	m.leaves(m.stand)
	if got := m.state(); got != "none stands in 0 Anna 09 events 1" {
		t.Errorf("after she left: %s", got)
	}
	admin := m.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	if a, b, c := m.told(admin), m.told(m.petra), m.told(m.stand); a != "open 08:30–09:30" || b != a || c != "" {
		t.Errorf("the school admin heard %q, Petra %q, who left %q", a, b, c)
	}
	if _, err := m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id, OfferingId: m.usual, Date: nine(), SubstituteId: m.stand}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("named again: %v", err)
	}
}

// A decision and a change of the offering at the same moment: whichever comes first, no decision is left that does not fit.
func TestHold_decisionDuringAChange(t *testing.T) {
	m := newMonday(t)
	for round := range 8 {
		m.update(m.fields(1, "", ""), "")
		done := make(chan error, 1)
		go func() {
			_, err := m.svc.SetOfferingCover(m.admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: m.day.Id, OfferingId: m.usual, Date: nine(), Dropped: true})
			done <- err
		}()
		_, err := m.off.UpdateOffering(m.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: m.usual, Fields: m.fields(1, "14:00", "15:00")})
		if decided := <-done; err != nil || decided != nil && status.Code(decided) != codes.NotFound {
			t.Fatalf("round %d: the change %v, the decision %v", round, err, decided)
		}
		if got := m.id(`SELECT count(*)::text FROM offering_covers`); got != "0" {
			t.Fatalf("round %d: %s decisions are left", round, got)
		}
	}
}
