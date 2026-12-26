package yearrpc_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear/yearrpc"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// as is the context of a call by a seeded person.
func as(t *testing.T, pool *pgxpool.Pool, p seed.Person) context.Context {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: p.Roles})
}

// UJ-07.S3 (Go side): the page of the year in preparation, in numbers, groups and classes.
func TestGetYearPreparation(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := as(t, pool, seed.Karin)
	s := yearrpc.NewService(pool, clocktest.NewFakeClock(testfx.FixtureStart()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	none, err := s.GetYearPreparation(ctx, &corev1.GetYearPreparationRequest{})
	if err != nil || none.GetPreparation() != nil {
		t.Fatalf("without a next year: %v %v", none, err)
	}
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	if err := settings.SaveCalendar(ctx, pool, day(2027, 5, 10), settings.Calendar{First: day(2027, 8, 16), Last: day(2028, 7, 7)}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetYearPreparation(ctx, &corev1.GetYearPreparationRequest{})
	if err != nil {
		t.Fatal(err)
	}
	p := got.GetPreparation()
	if p.GetName() != "2027/28" || p.GetYearId() == "" || p.GetFirstDay().GetDay() != 16 || p.GetLastDay().GetMonth() != 7 ||
		p.GetChildren() != 46 || p.GetGoUp() != 46 || p.GetChangeLevel() != 8 || p.GetFinish() != 9 || p.GetEnter() != 0 || p.GetWithoutClass() != 0 {
		t.Errorf("%v", p)
	}
	classes := map[string]int32{}
	for _, c := range p.GetClasses() {
		classes[c.GetName()+" "+c.GetClassTeacherName()] = c.GetChildren()
	}
	for name, n := range map[string]int32{"Basisstufe Miriam Hofer": 7, "3./4. Klasse Lukas Meier": 8, "5./6. Klasse Daniel Ryser": 9, "OS 7/8 Petra Lang": 13, "OS 8/9 Simon Hunziker": 9} {
		if classes[name] != n {
			t.Errorf("%s: %d children, want %d; %v", name, classes[name], n, classes)
		}
	}
	if len(p.GetGroups()) != 10 {
		t.Errorf("%d groups", len(p.GetGroups()))
	}
	for _, g := range p.GetGroups() {
		if g.GetToClassId() == "" || g.GetNewGroup() || g.GetRuleDiffers() || g.GetChildren() == 0 {
			t.Errorf("%v", g)
		}
	}
	// A child who waits for the year is in it, without a class yet.
	if _, err := pool.Exec(ctx, `WITH s AS (INSERT INTO students (first_name, last_name, birth_date, preferred_locale, created_at, updated_at)
			VALUES ('Noa', 'Zimmerli', '2021-03-14', 'de-CH', '2027-06-02', '2027-06-02') RETURNING student_id)
		INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) SELECT student_id, '2027-08-16', 1, 'OFFICE', '2027-06-02' FROM s`); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetYearPreparation(ctx, &corev1.GetYearPreparationRequest{}); err != nil || got.GetPreparation().GetEnter() != 1 ||
		got.GetPreparation().GetChildren() != 47 || got.GetPreparation().GetWithoutClass() != 1 || got.GetPreparation().GetGoUp() != 46 {
		t.Errorf("with a child who enters: %v %v", got, err)
	}
	pool.Close()
	if _, err := s.GetYearPreparation(ctx, &corev1.GetYearPreparationRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("without a database: %v", err)
	}
}

// UJ-07.S34 (Go): the page reads the settings with what each last grade means, saves them over nobody else's, and the proposal follows at once.
func TestYearSettings(t *testing.T) {
	s := newSite(t)
	admin := as(t, s.pool, seed.Karin)
	read := func() *corev1.GetYearSettingsResponse {
		t.Helper()
		out, err := s.svc.GetYearSettings(admin, &corev1.GetYearSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := read()
	if len(first.Finish) != 13 || first.Finish[11] != 9 || first.Settings.LastGrade != 11 || first.Settings.CoachOnLevelChange != corev1.YearCoachRule_YEAR_COACH_RULE_KEEP {
		t.Fatalf("%v", first)
	}
	told := 0
	s.svc.Tells(func(context.Context, pgx.Tx, time.Time, string) error { told++; return nil })
	next := &corev1.YearSettings{LastGrade: 8, CoachOnLevelChange: corev1.YearCoachRule_YEAR_COACH_RULE_OPEN, ReleaseWaitMinutes: 10}
	save := func(now, opened *corev1.YearSettings) error {
		_, err := s.svc.SaveYearSettings(admin, &corev1.SaveYearSettingsRequest{IdempotencyKey: key(), Settings: now, Opened: opened})
		return err
	}
	if err := save(next, first.Settings); err != nil || told != 1 {
		t.Fatalf("%v, told %d times", err, told)
	}
	out, err := s.svc.GetYearPreparation(admin, &corev1.GetYearPreparationRequest{})
	if err != nil || out.Preparation.Finish != first.Finish[8] || !proto.Equal(read().Settings, next) {
		t.Errorf("%d finish, want %d (%v)", out.GetPreparation().GetFinish(), first.Finish[8], err)
	}
	if err := save(first.Settings, first.Settings); !refused(err, codes.Aborted, "stale") {
		t.Errorf("over another save: %v", err)
	}
	for field, bad := range map[string]*corev1.YearSettings{"last_grade": {LastGrade: 13, CoachOnLevelChange: 1}, "coach_on_level_change": {LastGrade: 8}, "release_wait_minutes": {LastGrade: 8, CoachOnLevelChange: 1, ReleaseWaitMinutes: 1441}} {
		if err := save(bad, next); !refused(err, codes.InvalidArgument, field) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if _, err := s.svc.SaveYearSettings(context.Background(), &corev1.SaveYearSettingsRequest{IdempotencyKey: key()}); err == nil {
		t.Error("without a session")
	}
	// The pages of the team are told in the same transaction: when that fails, nothing is saved.
	s.svc.Tells(func(context.Context, pgx.Tx, time.Time, string) error { return errors.New("down") })
	if err := save(first.Settings, next); status.Code(err) != codes.Internal || !proto.Equal(read().Settings, next) {
		t.Errorf("a save that tells nobody: %v", err)
	}
	s.svc.Tells(nil)
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM classes WHERE academic_year_id = (SELECT academic_year_id FROM academic_years WHERE name = '2027/28')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM academic_years WHERE name = '2027/28'`); err != nil {
		t.Fatal(err)
	}
	if err := save(first.Settings, next); err != nil || len(read().Finish) != 0 {
		t.Errorf("without a year in preparation: %v", err)
	}
	s.pool.Close()
	if _, err := s.svc.GetYearSettings(admin, &corev1.GetYearSettingsRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("without a database: %v", err)
	}
}
