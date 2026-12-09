package offerings_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// today is a day of Epoch 1 and Epoch 2 of the fixture (Epoch 1 runs, Epoch 2's window is open).
var today = time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)

// UJ-17.S27: a window in use that gets another time tells the families of the enrolled students, their
// coaches and the offering's teachers once each; the warning before it writes and tells nobody.
func TestOfferings_windowChangeTellsOnce(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	made, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`), TeacherId: teacher,
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 1, FirstWindow: 4, LastWindow: 5}})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, made.Offering.Id)
	student := s.id(`SELECT s.student_id::text FROM students s JOIN student_guardians g ON g.student_id = s.student_id ORDER BY s.student_id LIMIT 1`)
	exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 22, 24, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz)`, student, epoch2)
	exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, created_at, updated_at)
		SELECT plan_id, $2::uuid, 'CONFIRMED', false, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz FROM epoch_plans WHERE student_id = $1::uuid`, student, made.Offering.Id)

	// A second student whose guardians are all info-only: her circle is told, they are not.
	other := s.id(`SELECT s.student_id::text FROM students s JOIN student_guardians g ON g.student_id = s.student_id
		WHERE s.student_id <> $1::uuid ORDER BY s.student_id LIMIT 1`, student)
	exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, other)
	exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 22, 24, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz)`, other, epoch2)
	exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, created_at, updated_at)
		SELECT plan_id, $2::uuid, 'CONFIRMED', false, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz FROM epoch_plans WHERE student_id = $1::uuid`, other, made.Offering.Id)

	offerings.RegisterTopics()
	svc := s.settingsService()
	cur, err := svc.GetSchoolSettings(karin, &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var grid []*corev1.TimeWindow
	for _, w := range cur.Settings.TimeWindows {
		w := windowOf(w)
		if w.Weekday == 1 && w.Position == 4 {
			w.StartsAt, w.EndsAt = "13:45", "14:45"
		}
		if w.Weekday == 1 && w.Position == 5 {
			w.StartsAt, w.EndsAt = "15:00", "16:00"
		}
		grid = append(grid, w)
	}
	req := func(reason string) *corev1.SaveTimeWindowsRequest {
		return &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version, TimeWindows: grid, OverrideReason: reason}
	}
	warned, err := svc.SaveTimeWindows(karin, req(" "))
	if err != nil || len(warned.InUse) != 2 || warned.InUse[0].Offerings != 1 || warned.InUse[0].Enrolments != 2 {
		t.Fatalf("the warning: %v %v", warned, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, offerings.KindWindowChanged); n != 0 {
		t.Fatalf("the warning told %d", n)
	}
	if _, err := svc.SaveTimeWindows(karin, req(strings.Repeat("x", 501))); code(err) != codes.InvalidArgument {
		t.Errorf("a reason of 501 characters: %v", err)
	}
	if _, err := svc.SaveTimeWindows(karin, req("Längere Mittagspause am Montag")); err != nil {
		t.Fatal(err)
	}
	// Exactly the circles of both students (her own account, guardians with custody or academic view who
	// are not info-only, the coach or class teacher) and the offering's teacher, one notice each.
	expected := func(sql string, args ...any) []string {
		t.Helper()
		rows, err := s.pool.Query(context.Background(), sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := expected(`SELECT DISTINCT u FROM (
		SELECT user_id::text AS u FROM students WHERE student_id = ANY($1::uuid[])
		UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		          WHERE sg.student_id = ANY($1::uuid[]) AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		UNION ALL SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se
		          JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = ANY($1::uuid[])
		UNION ALL SELECT $2::text) x WHERE u IS NOT NULL ORDER BY u`, []string{student, other}, teacher)
	got := expected(`SELECT user_id::text FROM notifications WHERE kind = $1 ORDER BY user_id`, offerings.KindWindowChanged)
	if !slices.Equal(got, want) || len(want) < 3 {
		t.Errorf("told %v, want %v", got, want)
	}
	for _, u := range expected(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		WHERE sg.student_id = $1::uuid AND sg.info_only`, other) {
		if !slices.Contains(want, u) && slices.Contains(got, u) {
			t.Errorf("the info-only guardian %s was told", u)
		}
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindWindowChanged, teacher); n != 1 {
		t.Errorf("the teacher got %d notices", n)
	}
	// A failing read of the circle or of the teachers fails the notice.
	moved := []settings.WindowChange{{Weekday: 1, Position: 4, OldStart: "13:30", OldEnd: "14:30", Start: "13:45", End: "14:45"}}
	for _, pass := range []int{1, 3} {
		if err := (offerings.Effects{}).Changed(context.Background(), &failing{Querier: s.pool, pass: pass}, moved, "", "", today); err == nil {
			t.Errorf("told after %d reads", pass)
		}
	}
	if err := (offerings.Effects{}).Changed(context.Background(), noWrite{s.pool}, moved, "", "", today); err == nil {
		t.Error("told without being able to write")
	}
	// The text: both windows, old and new, in each locale.
	r := offerings.WindowRenderers()[offerings.KindWindowChanged]
	for l, want := range map[i18n.Locale]string{i18n.DeCH: "Mo 13:30–14:30 → 13:45–14:45; Mo 14:45–15:45 → 15:00–16:00", i18n.En: "Mon 13:30–14:30 → 13:45–14:45"} {
		v := notify.View{Params: notify.Params{Before: "1 13:30 14:30 13:45 14:45;1 14:45 15:45 15:00 16:00"}}
		if got := r.Render(l, v).What; !strings.Contains(got, want) {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// Without a database the effects fail: the counts and the notices.
func TestOfferings_windowEffectsFail(t *testing.T) {
	s := newSite(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	moved := []settings.WindowChange{{Weekday: 1, Position: 4, OldStart: "13:30", OldEnd: "14:30", Start: "13:45", End: "14:45"}}
	if _, err := (offerings.Effects{}).Impact(gone, s.pool, moved, today); err == nil {
		t.Error("impact without a database")
	}
	if err := (offerings.Effects{}).Changed(gone, s.pool, moved, "", "r", today); err == nil {
		t.Error("told without a database")
	}
}

// failing lets the first calls through and fails the Query that comes after them.
type failing struct {
	settings.Querier
	pass int
}

func (f *failing) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if f.pass == 0 {
		return nil, context.DeadlineExceeded
	}
	f.pass--
	return f.Querier.Query(ctx, sql, args...)
}

// Every read of the effects can fail: the second change's count, the students and the teachers.
func TestOfferings_windowEffectsFailLate(t *testing.T) {
	s := newSite(t)
	two := []settings.WindowChange{
		{Weekday: 1, Position: 4, OldStart: "13:30", OldEnd: "14:30", Start: "13:45", End: "14:45"},
		{Weekday: 1, Position: 5, OldStart: "14:45", OldEnd: "15:45", Start: "15:00", End: "16:00"},
	}
	if _, err := (offerings.Effects{}).Impact(t.Context(), &failing{Querier: s.pool, pass: 1}, two, today); err == nil {
		t.Error("impact of the second change")
	}
	if got, err := (offerings.Effects{}).Impact(t.Context(), s.pool, two, today); err != nil || len(got) != 2 || got[0].Offerings != 0 {
		t.Errorf("nothing takes the windows: %v %v", got, err)
	}
	for pass := 0; pass < 2; pass++ {
		if err := (offerings.Effects{}).Changed(t.Context(), &failing{Querier: s.pool, pass: pass}, two, "", "", today); err == nil {
			t.Errorf("told after %d reads", pass)
		}
	}
	if err := (offerings.Effects{}).Changed(t.Context(), s.pool, two, "", "", today); err != nil {
		t.Errorf("told nobody: %v", err)
	}
}

// A locale without a table and a notice without windows render without a panic.
func TestOfferings_windowTextFallback(t *testing.T) {
	r := offerings.WindowRenderers()[offerings.KindWindowChanged]
	if got := r.Render(i18n.Locale("xx"), notify.View{Params: notify.Params{Before: "2 08:00 09:00 08:15 09:15;garbage;9 1 2 3 4"}}).What; !strings.Contains(got, "Di 08:00–09:00 → 08:15–09:15") || strings.Contains(got, "garbage") {
		t.Errorf("%q", got)
	}
}

// scanning answers every Query with a row the counts cannot read.
type scanning struct{ settings.Querier }

func (f scanning) Query(ctx context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return f.Querier.Query(ctx, `SELECT 'x', 'y'`)
}

func TestOfferings_windowImpactUnreadable(t *testing.T) {
	s := newSite(t)
	moved := []settings.WindowChange{{Weekday: 1, Position: 4}}
	if _, err := (offerings.Effects{}).Impact(t.Context(), scanning{s.pool}, moved, today); err == nil {
		t.Error("impact of a row that is no count")
	}
}

// noWrite reads but cannot write.
type noWrite struct{ settings.Querier }

func (noWrite) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, context.DeadlineExceeded
}

func (noWrite) QueryRow(context.Context, string, ...any) pgx.Row { return deadRow{} }

type deadRow struct{}

func (deadRow) Scan(...any) error { return context.DeadlineExceeded }

// Every read of the counts and of the uses can fail.
func TestOfferings_countsAndUsesFail(t *testing.T) {
	s := newSite(t)
	list := []*epochsv1.Offering{{Id: "00000000-0000-0000-0000-000000000001", ModuleId: "00000000-0000-0000-0000-000000000002"}}
	for pass := 0; pass < 3; pass++ {
		if err := offerings.FillCounts(t.Context(), &failing{Querier: s.pool, pass: pass}, testNow, list); err == nil {
			t.Errorf("counts after %d reads", pass)
		}
	}
	if _, err := (offerings.Usage{}).ListUses(t.Context(), &failing{Querier: s.pool}, today); err == nil {
		t.Error("uses without a database")
	}
	if _, err := (offerings.Usage{}).ListUses(t.Context(), scanning{s.pool}, today); err == nil {
		t.Error("uses of a row that is no count")
	}
}

// UJ-17.S27: an offering of an epoch that is over is neither counted nor told about a new time of its
// window; it still keeps the window in use (integrity).
func TestOfferings_windowChangeIgnoresEndedEpochs(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	lukas := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	epoch1 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	made, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`), TeacherId: lukas,
		Fields: &epochsv1.OfferingFields{EpochId: epoch1, Weekday: 1, FirstWindow: 4, LastWindow: 4}})
	if err != nil {
		t.Fatal(err)
	}
	moved := []settings.WindowChange{{Weekday: 1, Position: 4, OldStart: "13:30", OldEnd: "14:30", Start: "13:45", End: "14:45"}}
	ended := time.Date(2026, 10, 12, 10, 0, 0, 0, time.UTC) // Epoch 1 is over
	count := func(now time.Time) int {
		got, err := (offerings.Effects{}).Impact(t.Context(), s.pool, moved, now)
		if err != nil || len(got) != 1 {
			t.Fatalf("%v %v", got, err)
		}
		return got[0].Offerings
	}
	if n := count(today); n != 1 {
		t.Errorf("a running epoch counts: %d", n)
	}
	if n := count(ended); n != 0 {
		t.Errorf("an ended epoch counts: %d", n)
	}
	before := s.count(`SELECT count(*) FROM notifications`)
	if err := (offerings.Effects{}).Changed(t.Context(), s.pool, moved, "", "r", ended); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != before {
		t.Errorf("someone of an ended epoch was told: %d", n-before)
	}
	uses, err := (offerings.Usage{}).ListUses(t.Context(), s.pool, ended)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	if err := s.pool.QueryRow(t.Context(), `SELECT time_window_id::text FROM time_windows WHERE weekday = 1 AND position = 4`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if uses.Windows[id] == 0 || uses.WindowOpen[id] != 0 {
		t.Errorf("in use %d, open %d (%s)", uses.Windows[id], uses.WindowOpen[id], made.Offering.Id)
	}
}
