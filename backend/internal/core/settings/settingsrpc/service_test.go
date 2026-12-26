package settingsrpc_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *settingsrpc.Service
}

func newSite(t *testing.T, domain notify.MailDomain) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	return &site{t: t, pool: pool, clock: clk, svc: settingsrpc.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), domain)}
}

// as is the context of a call by a seeded persona.
func (s *site) as(persona string) context.Context {
	s.t.Helper()
	p, _ := seed.ByPersona(persona)
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s-" + persona, Roles: p.Roles})
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (s *site) audits() int {
	return s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED'`)
}

// fresh sets the version the form opened with to the current one.
func (s *site) fresh(req *corev1.SaveSchoolSettingsRequest) *corev1.SaveSchoolSettingsRequest {
	s.t.Helper()
	req.ExpectedVersion = int64(s.count(`SELECT coalesce((SELECT version FROM school_settings), 0)`))
	return req
}

// save saves as a form that opened with the current version.
func (s *site) save(ctx context.Context, req *corev1.SaveSchoolSettingsRequest) (*corev1.SaveSchoolSettingsResponse, error) {
	s.t.Helper()
	return s.svc.SaveSchoolSettings(ctx, s.fresh(req))
}

func (s *site) get() *corev1.SchoolSettings {
	s.t.Helper()
	out, err := s.svc.GetSchoolSettings(s.as(seed.Karin.Persona), &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.GetSettings()
}

var keys = func() func() string {
	var mu sync.Mutex
	n := 0
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		n++
		return "00000000-0000-4000-8000-" + strings.Repeat("0", 12-len(itoa(n))) + itoa(n)
	}
}()

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

func d(y, m, day int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(day)}
}

func school(name, short, privacy string) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_School{
		School: &corev1.SchoolIdentity{Name: name, ShortName: short, PrivacyUrl: privacy}}}
}

func code(err error) codes.Code { return status.Code(err) }

// Every signed-in person reads the settings; nobody without a session.
func TestGet_theSeededSettingsForEveryone(t *testing.T) {
	s := newSite(t, "")
	for _, persona := range []string{seed.Karin.Persona, seed.Mirjam.Persona, seed.Nora.Persona} {
		out, err := s.svc.GetSchoolSettings(s.as(persona), &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatalf("%s: %v", persona, err)
		}
		got := out.GetSettings()
		if got.GetSchool().GetShortName() != seed.SchoolShortName || got.GetSchool().GetPrivacyUrl() != "" ||
			got.GetSignIn().GetLoginGrade() != 9 || got.GetSignIn().GetMicrosoft() || got.GetSignIn().GetGoogle() {
			t.Fatalf("%s: %v", persona, got)
		}
		c := got.GetCalendar()
		if !proto.Equal(c.GetFirstDay(), d(2026, 8, 17)) || !proto.Equal(c.GetLastDay(), d(2027, 7, 2)) || len(c.GetHolidays()) != 8 ||
			c.GetHolidays()[6].GetName() != "Pfingstmontag" || !proto.Equal(c.GetHolidays()[6].GetLastDay(), d(2027, 5, 17)) {
			t.Fatalf("calendar %v", c)
		}
	}
	if _, err := s.svc.GetSchoolSettings(context.Background(), &corev1.GetSchoolSettingsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("without a session: %v", err)
	}
	if _, err := s.save(context.Background(), school("A", "B", "")); code(err) != codes.Unauthenticated {
		t.Fatalf("save without a session: %v", err)
	}
}

// UJ-17.S19: saved, audited once with before and after, live to the whole school.
func TestSaveSchool_auditedOnceAndLive(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	before := s.get().GetVersion()
	req := s.fresh(school(" Freie Spiel-Schule ", "Spielschule", " https://www.example.ch/datenschutz "))
	out, err := s.svc.SaveSchoolSettings(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	got := out.GetSettings()
	if got.GetSchool().GetName() != "Freie Spiel-Schule" || got.GetSchool().GetShortName() != "Spielschule" ||
		got.GetSchool().GetPrivacyUrl() != "https://www.example.ch/datenschutz" || got.GetVersion() != before+1 ||
		!out.GetSavedAt().AsTime().Equal(testfx.FixtureStart()) {
		t.Fatalf("saved %v at %v", got, out.GetSavedAt())
	}
	if school, err := settings.ReadSchool(context.Background(), s.pool); err != nil || school.ShortName != "Spielschule" || school.PrivacyURL == "" {
		t.Fatalf("read %v %v", school, err)
	}
	var field, was, is, kind, subject string
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `
		SELECT field, before_value, after_value, subject_kind, subject_id::text, actor_roles FROM admin_audit_log WHERE action = $1`,
		string(audit.SettingsChanged)).Scan(&field, &was, &is, &kind, &subject, &roles); err != nil {
		t.Fatal(err)
	}
	if field != "school" || !strings.Contains(was, `"short_name":"Spiel-Schule"`) || !strings.Contains(is, `"short_name":"Spielschule"`) ||
		kind != "SCHOOL" || subject != audit.SchoolID || roles != int32(authz.RoleSchoolAdmin) {
		t.Fatalf("audit %s %s → %s, %s %s %d", field, was, is, kind, subject, roles)
	}
	var payload []byte
	var scopes []string
	if err := s.pool.QueryRow(context.Background(), `SELECT payload, scopes FROM domain_events WHERE type = $1`, settingsrpc.EventType).
		Scan(&payload, &scopes); err != nil {
		t.Fatal(err)
	}
	ev := &corev1.SchoolSettingsChanged{}
	if err := proto.Unmarshal(payload, ev); err != nil || ev.GetSettings().GetSchool().GetShortName() != "Spielschule" ||
		len(scopes) != 1 || scopes[0] != "school" {
		t.Fatalf("event %v %v %v", ev, scopes, err)
	}

	// The same request again (a lost answer): the first answer, nothing twice.
	again, err := s.svc.SaveSchoolSettings(ctx, req)
	if err != nil || !proto.Equal(again, out) || s.audits() != 1 {
		t.Fatalf("retry: %v %v, %d audit rows", again, err, s.audits())
	}
	// Saving the same values with a new form changes nothing: no row, no event, the same version.
	same, err := s.save(ctx, school("Freie Spiel-Schule", "Spielschule", "https://www.example.ch/datenschutz"))
	if err != nil || same.GetSettings().GetVersion() != before+1 || s.audits() != 1 ||
		s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, settingsrpc.EventType) != 1 {
		t.Fatalf("unchanged save: %v %v", same, err)
	}
	// Clearing the privacy notice is a change.
	if out, err := s.save(ctx, school("Freie Spiel-Schule", "Spielschule", "")); err != nil || out.GetSettings().GetSchool().GetPrivacyUrl() != "" || s.audits() != 2 {
		t.Fatalf("clearing: %v %v", out, err)
	}
	// A key of another command, or of another person, is refused.
	if _, err := s.svc.SaveSchoolSettings(s.as(seed.Andrea.Persona), &corev1.SaveSchoolSettingsRequest{
		IdempotencyKey: req.GetIdempotencyKey(), Section: req.GetSection()}); code(err) != codes.InvalidArgument {
		t.Fatalf("a key of another person: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
		SELECT '00000000-0000-4000-9000-000000000001', user_id, 'CreateStudent', '\x'::bytea, $2 FROM users WHERE email = $1`,
		seed.Karin.Email, testfx.FixtureStart()); err != nil {
		t.Fatal(err)
	}
	other := school("A", "B", "")
	other.IdempotencyKey = "00000000-0000-4000-9000-000000000001"
	if _, err := s.svc.SaveSchoolSettings(ctx, other); code(err) != codes.InvalidArgument {
		t.Fatalf("a key of another command: %v", err)
	}
}

func TestSaveSchool_refusesBadInput(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	cases := map[string]*corev1.SaveSchoolSettingsRequest{
		"name":        school("  ", "S", ""),
		"short_name":  school("Schule", "", ""),
		"privacy_url": school("Schule", "S", "http://www.example.ch/datenschutz"),
	}
	for _, bad := range []string{"https://", "https://www.example.ch/da tenschutz", "https://user@www.example.ch/", "ftp://www.example.ch",
		"https://www.example.ch/" + strings.Repeat("a", 500), "https:///path"} {
		cases["privacy_url "+bad] = school("Schule", "S", bad)
	}
	cases["name long"] = school(strings.Repeat("n", 101), "S", "")
	cases["short_name long"] = school("Schule", strings.Repeat("s", 41), "")
	cases["name control"] = school("Sch\x00ule", "S", "")
	for what, req := range cases {
		_, err := s.svc.SaveSchoolSettings(ctx, req)
		want := strings.Fields(what)[0]
		if code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Errorf("%s: %v, want INVALID_ARGUMENT %s", what, err, want)
		}
	}
	if _, err := s.svc.SaveSchoolSettings(ctx, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys()}); code(err) != codes.InvalidArgument {
		t.Errorf("no section: %v", err)
	}
	if _, err := s.svc.SaveSchoolSettings(ctx, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: "nope", Section: school("A", "B", "").GetSection()}); code(err) != codes.InvalidArgument {
		t.Errorf("a key that is no UUID: %v", err)
	}
	if s.audits() != 0 || s.get().GetSchool().GetShortName() != seed.SchoolShortName {
		t.Fatal("a refused save changed something")
	}
}

// On the public demo the privacy notice must be on the demo's own domain.
func TestSaveSchool_demoKeepsItsLinksOnItsDomain(t *testing.T) {
	s := newSite(t, "demo.example.ch")
	ctx := s.as(seed.Karin.Persona)
	if _, err := s.save(ctx, school("Schule", "S", "https://www.example.ch/datenschutz")); code(err) != codes.FailedPrecondition ||
		status.Convert(err).Message() != "link_domain:demo.example.ch" {
		t.Fatalf("a foreign link on the demo: %v", err)
	}
	for _, ok := range []string{"https://demo.example.ch/datenschutz", "https://www.DEMO.example.ch/x"} {
		if _, err := s.save(ctx, school("Schule", "S", ok)); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
}

func calendar(year string, first, last *commonv1.LocalDate, holidays ...*corev1.Holiday) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Calendar{
		Calendar: &corev1.SchoolCalendar{YearId: year, FirstDay: first, LastDay: last, Holidays: holidays}}}
}

// UJ-17.S127: what follows the days of a school year runs in the transaction that changes them, only when they change; its refusal names the children and
// nothing is saved.
func TestSaveCalendar_whatFollowsTheYear(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	year := s.get().GetCalendar().GetYearId()
	var moves []string
	var refuse error
	s.svc.OnYearMoved(func(_ context.Context, _ pgx.Tx, _ time.Time, actor, id string, was, is settings.Calendar) error {
		moves = append(moves, fmt.Sprintf("%v %s %s", id == year, was.Last.Format(time.DateOnly), is.Last.Format(time.DateOnly)))
		return refuse
	})
	save := func(last *commonv1.LocalDate) error {
		_, err := s.save(ctx, calendar(year, d(2026, 8, 17), last))
		return err
	}
	if err := save(d(2027, 7, 9)); err != nil {
		t.Fatal(err)
	}
	if err := save(d(2027, 7, 9)); err != nil {
		t.Fatal(err)
	}
	refuse = &settings.YearInUseError{Names: []string{"Leo Keller", "A|B"}}
	if err := save(d(2027, 6, 25)); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "year_in_use:Leo Keller|A/B" {
		t.Errorf("the refusal: %v", err)
	}
	if got := s.get().GetCalendar().GetLastDay(); got.GetMonth() != 7 || got.GetDay() != 9 {
		t.Errorf("the last day is %v", got)
	}
	if want := []string{"true 2027-07-02 2027-07-09", "true 2027-07-09 2027-06-25"}; !slices.Equal(moves, want) {
		t.Errorf("followed %q, want %q", moves, want)
	}
}

// UJ-17.S20: the list is sorted, a single day is one date, incomplete entries are left out.
func TestSaveCalendar_sortedSingleDaysAndIncompleteEntries(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	var keep []*corev1.Holiday
	year := s.get().GetCalendar().GetYearId()
	for _, h := range s.get().GetCalendar().GetHolidays() {
		if h.GetName() != "Pfingstmontag" {
			keep = append(keep, h)
		}
	}
	keep = append(keep,
		&corev1.Holiday{Name: " Schulentwicklungstag ", FirstDay: d(2026, 11, 13)},
		&corev1.Holiday{Name: "Ohne Datum"},
		&corev1.Holiday{FirstDay: d(2026, 11, 20)},
		&corev1.Holiday{Name: "Rückwärts", FirstDay: d(2027, 6, 4), LastDay: d(2027, 6, 1)},
	)
	out, err := s.save(ctx, calendar(year, d(2026, 8, 17), d(2027, 7, 2), keep...))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, h := range out.GetSettings().GetCalendar().GetHolidays() {
		names = append(names, h.GetName())
		if h.GetName() == "Schulentwicklungstag" && !proto.Equal(h.GetLastDay(), d(2026, 11, 13)) ||
			h.GetName() == "Rückwärts" && !proto.Equal(h.GetLastDay(), d(2027, 6, 4)) {
			t.Errorf("%s: %v", h.GetName(), h)
		}
	}
	want := "Herbstferien,Schulentwicklungstag,Weihnachtsferien,Sportferien,Karfreitag bis Ostermontag,Frühlingsferien,Auffahrt und Brückentag,Rückwärts,Sommerferien"
	if strings.Join(names, ",") != want || s.audits() != 1 {
		t.Fatalf("holidays %v, %d audit rows", names, s.audits())
	}

	// A year into the next one (reported on its last day), a year of one day and an impossible holiday are refused.
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2026-08-17')`); err != nil {
		t.Fatal(err)
	}
	for what, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"last_overlap": calendar(year, d(2026, 8, 17), d(2027, 8, 20)),
		"last_day":     calendar(year, d(2026, 8, 17), d(2026, 8, 17)),
		"holiday":      calendar(year, d(2026, 8, 17), d(2027, 7, 2), &corev1.Holiday{Name: "X", FirstDay: d(2027, 2, 30)}),
		"year_id":      calendar("nope", d(2026, 8, 17), d(2027, 7, 2)),
	} {
		if _, err := s.save(ctx, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != what {
			t.Errorf("%s: %v", what, err)
		}
	}
	for what, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"first_day": calendar(year, d(2026, 2, 30), d(2027, 7, 2)),
		"last_day":  calendar(year, d(2026, 8, 17), d(0, 13, 1)),
		"holiday":   calendar(year, d(2026, 8, 17), d(2027, 7, 2), &corev1.Holiday{Name: strings.Repeat("x", 101), FirstDay: d(2027, 2, 1)}),
	} {
		if _, err := s.save(ctx, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != what {
			t.Errorf("%s: %v", what, err)
		}
	}
	if s.audits() != 1 {
		t.Fatalf("a refused calendar was audited: %d", s.audits())
	}
}

func signIn(ms, google bool, grade int32) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_SignIn{
		SignIn: &corev1.SignInSettings{Microsoft: ms, Google: google, LoginGrade: grade}}}
}

// UJ-17.S22: the login grade decides who will get a login.
func TestSaveSignIn_theLoginGradeMovesTheSixthGraders(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	notInvited := func() int {
		rows, _, err := people.List(context.Background(), s.pool, today, people.Filter{Kind: people.KindStudent, Status: people.StatusNotInvited, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Grade != 8 {
				t.Errorf("%s %s (grade %d) has no login to come", r.FirstName, r.LastName, r.Grade)
			}
		}
		return len(rows)
	}
	attention, err := people.CountAttention(context.Background(), s.pool, today)
	if err != nil || notInvited() != 0 {
		t.Fatal("before: students without a login to come", err)
	}
	out, err := s.save(ctx, signIn(true, true, 8))
	if err != nil || !out.GetSettings().GetSignIn().GetMicrosoft() || !out.GetSettings().GetSignIn().GetGoogle() || out.GetSettings().GetSignIn().GetLoginGrade() != 8 {
		t.Fatalf("%v %v", out, err)
	}
	after, err := people.CountAttention(context.Background(), s.pool, today)
	if err != nil || notInvited() != 4 || after.NotInvited != attention.NotInvited+4 || s.audits() != 1 {
		t.Fatalf("after: %d → %d not invited (%v), %d audit rows", attention.NotInvited, after.NotInvited, err, s.audits())
	}
	for _, grade := range []int32{0, 13} {
		if _, err := s.save(ctx, signIn(false, false, grade)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "login_grade" {
			t.Errorf("grade %d: %v", grade, err)
		}
	}
}

// Two admins opened the form on the same version and save at once: the first wins, the second is
// ABORTED and reloads, so no change is lost unseen (DATA-MODEL §1.6).
func TestSave_twoAtOnceOneIsStale(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	before := s.get().GetVersion()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	shorts := []string{"Eins", "Zwei"}
	for i, short := range shorts {
		wg.Go(func() {
			req := school("Spiel-Schule", short, "")
			req.ExpectedVersion = before
			_, errs[i] = s.svc.SaveSchoolSettings(ctx, req)
		})
	}
	wg.Wait()
	won := -1
	for i, err := range errs {
		switch {
		case err == nil:
			won = i
		case code(err) != codes.Aborted || status.Convert(err).Message() != "stale":
			t.Fatalf("save %d: %v, want ABORTED stale", i, err)
		}
	}
	if won < 0 || errs[1-won] == nil {
		t.Fatalf("want one success and one ABORTED: %v", errs)
	}
	got := s.get()
	if got.GetVersion() != before+1 || s.audits() != 1 || got.GetSchool().GetShortName() != shorts[won] {
		t.Fatalf("version %d → %d, %d audit rows, %q", before, got.GetVersion(), s.audits(), got.GetSchool().GetShortName())
	}
	// A form that opened before a change is stale too.
	old := school("Spiel-Schule", "Alt", "")
	old.ExpectedVersion = before
	if _, err := s.svc.SaveSchoolSettings(ctx, old); code(err) != codes.Aborted {
		t.Fatalf("an old form: %v", err)
	}
}

// In the summer, after the last school day of 2026/27, the year that has ended is never changed:
// the page shows no year, a save creates 2027/28, and 2026/27 keeps its classes and holidays.
func TestSaveCalendar_afterTheLastSchoolDayCreatesTheNextYear(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	ended := s.get().GetCalendar().GetYearId()
	s.clock.Set(time.Date(2027, 7, 10, 9, 0, 0, 0, time.UTC))
	shown := s.get().GetCalendar()
	if shown.GetYearId() != "" || shown.GetFirstDay() != nil || len(shown.GetHolidays()) != 0 {
		t.Fatalf("after the last school day the page shows %v", shown)
	}
	// A form opened before the year ended, saved after: the old year stays as it is.
	if _, err := s.save(ctx, calendar(ended, d(2027, 8, 16), d(2028, 6, 30))); code(err) != codes.Aborted {
		t.Fatalf("saving the year that has ended: %v", err)
	}
	out, err := s.save(ctx, calendar("", d(2027, 8, 16), d(2028, 6, 30), &corev1.Holiday{Name: "Herbstferien", FirstDay: d(2027, 10, 11), LastDay: d(2027, 10, 22)}))
	if err != nil {
		t.Fatal(err)
	}
	// It is in preparation (slice 11A.2a), so the page has no current year and shows it as the next one.
	next := out.GetSettings().GetNextCalendar()
	if out.GetSettings().GetCalendar().GetYearId() != "" || next.GetReleased() || next.GetYearId() == "" || next.GetYearId() == ended || !proto.Equal(next.GetFirstDay(), d(2027, 8, 16)) || len(next.GetHolidays()) != 1 {
		t.Fatalf("the next year: %v", next)
	}
	var name, period string
	var classes, holidays int
	if err := s.pool.QueryRow(context.Background(), `
		SELECT name, period::text, (SELECT count(*) FROM classes WHERE academic_year_id = y.academic_year_id),
		       (SELECT count(*) FROM school_holidays WHERE academic_year_id = y.academic_year_id)
		FROM academic_years y WHERE academic_year_id = $1::uuid`, ended).Scan(&name, &period, &classes, &holidays); err != nil {
		t.Fatal(err)
	}
	if name != "2026/27" || period != "[2026-08-17,2027-07-03)" || classes != 5 || holidays != 8 {
		t.Fatalf("2026/27 changed: %s %s, %d classes, %d holidays", name, period, classes, holidays)
	}
	// A second new year over the first is refused (overlap).
	if _, err := s.save(ctx, calendar("", d(2027, 8, 16), d(2028, 6, 30))); code(err) != codes.InvalidArgument {
		t.Fatalf("a second 2027/28: %v", err)
	}
}

func TestSettings_notInitialisedAndDatabaseErrors(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.svc.GetSchoolSettings(cancelled, &corev1.GetSchoolSettingsRequest{}); code(err) != codes.Internal {
		t.Errorf("get on a cancelled context: %v", err)
	}
	if _, err := s.save(cancelled, school("A", "B", "")); code(err) != codes.Internal {
		t.Errorf("save on a cancelled context: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.GetSchoolSettings(ctx, &corev1.GetSchoolSettingsRequest{}); code(err) != codes.FailedPrecondition {
		t.Errorf("get before init: %v", err)
	}
	if _, err := s.save(ctx, school("A", "B", "")); code(err) != codes.FailedPrecondition {
		t.Errorf("save before init: %v", err)
	}
}

// A typo puts the last school day before today (05.01.2027 for 05.07.2027, on 11.01.2027): refused
// at the field, for the year being edited and for a new one, and the year stays as it is. Saved, the
// year would end at once and could be neither edited nor entered again.
func TestSaveCalendar_aLastSchoolDayBeforeTodayIsRefused(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	before := s.get()
	year := before.GetCalendar().GetYearId()
	for what, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"the year":   calendar(year, d(2026, 8, 17), d(2027, 1, 10)),
		"a new year": calendar("", d(2026, 8, 17), d(2027, 1, 10)),
	} {
		if _, err := s.save(ctx, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "last_day" {
			t.Errorf("%s: %v, want INVALID_ARGUMENT last_day", what, err)
		}
	}
	if after := s.get(); !proto.Equal(after, before) || s.audits() != 0 {
		t.Fatalf("the year changed: %v → %v", before.GetCalendar(), after.GetCalendar())
	}
	// Today itself is still a school day.
	if _, err := s.save(ctx, calendar(year, d(2026, 8, 17), d(2027, 1, 11))); err != nil {
		t.Fatalf("the last school day today: %v", err)
	}
}

// The school-wide workload bands are set per level since slice 2D.25: saving the section is refused and changes nothing.
func TestSaveSchoolSettings_workloadBandsRefused(t *testing.T) {
	s := newSite(t, "")
	admin := s.as(seed.Karin.Persona)
	list := &corev1.WorkloadBandList{Bands: []*corev1.WorkloadBand{{FromTenths: 150, ToTenths: 180}, {FromTenths: 220, ToTenths: 240}, {FromTenths: 280, ToTenths: 280}}}
	_, err := s.save(admin, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_WorkloadBands{WorkloadBands: list}})
	if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "workload_bands" {
		t.Fatalf("the section: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'workload_bands'`); n != 0 {
		t.Errorf("%d audit rows", n)
	}
}

// UJ-17.S84, UJ-17.E65: on 2027-01-11 the school admin creates the next school year while 2026/27
// runs, changes it, and is refused a second one or one that begins before the current year ends.
func TestSaveCalendar_theNextYearWhileTheCurrentOneRuns(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	before := s.get()
	current := before.GetCalendar()
	if !before.GetCanCreateNextYear() || before.GetNextCalendar() != nil {
		t.Fatalf("before: can create %v, next %v", before.GetCanCreateNextYear(), before.GetNextCalendar())
	}
	rows := s.audits()

	// The first day must come after the last day of the current year; the last day after the first.
	for what, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"first_day": calendar("", d(2027, 7, 2), d(2028, 7, 31)),
		"last_day":  calendar("", d(2027, 8, 16), d(2027, 8, 16)),
	} {
		if _, err := s.save(ctx, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != what {
			t.Errorf("%s: %v", what, err)
		}
	}
	if s.audits() != rows {
		t.Fatalf("a refused year was audited")
	}

	holiday := &corev1.Holiday{Name: "Herbstferien", FirstDay: d(2027, 10, 11), LastDay: d(2027, 10, 22)}
	out, err := s.save(ctx, calendar("", d(2027, 8, 16), d(2028, 7, 31), holiday))
	if err != nil {
		t.Fatal(err)
	}
	got, next := out.GetSettings().GetCalendar(), out.GetSettings().GetNextCalendar()
	if !proto.Equal(got, current) || next.GetYearId() == "" || next.GetYearId() == current.GetYearId() ||
		!proto.Equal(next.GetFirstDay(), d(2027, 8, 16)) || !proto.Equal(next.GetLastDay(), d(2028, 7, 31)) ||
		len(next.GetHolidays()) != 1 || out.GetSettings().GetCanCreateNextYear() || s.audits() != rows+1 {
		t.Fatalf("created: %v next %v", got, next)
	}
	var name string
	if err := s.pool.QueryRow(context.Background(), `SELECT name FROM academic_years WHERE academic_year_id = $1::uuid`, next.GetYearId()).Scan(&name); err != nil || name != "2027/28" {
		t.Fatalf("name %q %v", name, err)
	}

	// At most one year lies ahead.
	if _, err := s.save(ctx, calendar("", d(2028, 8, 14), d(2029, 7, 31))); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "next_year_exists" {
		t.Fatalf("a second year ahead: %v", err)
	}
	// The next year changes until it begins; the current one is not touched, and the next one cannot reach into it.
	out, err = s.save(ctx, calendar(next.GetYearId(), d(2027, 8, 17), d(2028, 7, 28), holiday, &corev1.Holiday{Name: "Sportferien", FirstDay: d(2028, 2, 7), LastDay: d(2028, 2, 18)}))
	if err != nil {
		t.Fatal(err)
	}
	if n := out.GetSettings().GetNextCalendar(); !proto.Equal(n.GetFirstDay(), d(2027, 8, 17)) || len(n.GetHolidays()) != 2 ||
		!proto.Equal(out.GetSettings().GetCalendar(), current) || s.audits() != rows+2 {
		t.Fatalf("changed: %v", out.GetSettings().GetNextCalendar())
	}
	if _, err := s.save(ctx, calendar(next.GetYearId(), d(2027, 7, 1), d(2028, 7, 28))); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "first_day" {
		t.Fatalf("into the current year: %v", err)
	}
	// The running year extended into the next one is reported on its last day.
	if _, err := s.save(ctx, calendar(current.GetYearId(), d(2026, 8, 17), d(2027, 8, 20))); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "last_overlap" {
		t.Fatalf("the current year into the next: %v", err)
	}
	// Of the year in preparation the office alone hears; a change of the running one reaches the whole school.
	scopes := func() string {
		var list []string
		if err := s.pool.QueryRow(context.Background(), `SELECT scopes FROM domain_events WHERE type = $1 ORDER BY row_version DESC LIMIT 1`, settingsrpc.EventType).Scan(&list); err != nil {
			t.Fatal(err)
		}
		return strings.Join(list, " ")
	}
	if got := scopes(); got != "office" {
		t.Errorf("of the next year hear %s", got)
	}
	// Saving the same values again changes nothing.
	if _, err := s.save(ctx, calendar(next.GetYearId(), d(2027, 8, 17), d(2028, 7, 28), holiday, &corev1.Holiday{Name: "Sportferien", FirstDay: d(2028, 2, 7), LastDay: d(2028, 2, 18)})); err != nil || s.audits() != rows+2 {
		t.Fatalf("same values: %v, %d rows", err, s.audits())
	}
	// The audit rows of the creation and of the change carry the next year.
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'calendar' AND after_value LIKE '%"next":%'`); n != 2 {
		t.Fatalf("%d audit rows with the next year", n)
	}
	if _, err := s.save(ctx, calendar(current.GetYearId(), d(2026, 8, 17), d(2027, 7, 2))); err != nil || scopes() != "school" {
		t.Errorf("of the running year hear %s, %v", scopes(), err)
	}
}

// The next year acts only from its first day: before it every reader keeps the year that holds today,
// from it the new year is the one that holds today (UJ-17.S84), once it is released (slice 11A.2a).
func TestRead_theNextYearActsFromItsFirstDay(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	out, err := s.save(ctx, calendar("", d(2027, 8, 16), d(2028, 7, 31)))
	if err != nil {
		t.Fatal(err)
	}
	next, current := out.GetSettings().GetNextCalendar().GetYearId(), out.GetSettings().GetCalendar().GetYearId()
	// Until the release only the office reads that there is one; a teacher and everybody else read the year of today.
	if got, err := s.svc.GetSchoolSettings(s.as(seed.Lukas.Persona), &corev1.GetSchoolSettingsRequest{}); err != nil || got.GetSettings().GetNextCalendar() != nil ||
		got.GetSettings().GetCanCreateNextYear() || got.GetSettings().GetCalendar().GetYearId() != current {
		t.Fatalf("a teacher reads %v %v", got.GetSettings().GetNextCalendar(), err)
	}
	if got, err := s.svc.GetSchoolSettings(s.as(seed.Andrea.Persona), &corev1.GetSchoolSettingsRequest{}); err != nil || got.GetSettings().GetNextCalendar().GetYearId() != next ||
		got.GetSettings().GetNextCalendar().GetReleased() {
		t.Fatalf("the secretary reads %v %v", got.GetSettings().GetNextCalendar(), err)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE academic_years SET released_at = '2027-01-11' WHERE released_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.svc.GetSchoolSettings(s.as(seed.Lukas.Persona), &corev1.GetSchoolSettingsRequest{}); err != nil || got.GetSettings().GetNextCalendar().GetYearId() != next {
		t.Fatalf("released, a teacher reads %v %v", got.GetSettings().GetNextCalendar(), err)
	}
	for _, c := range []struct {
		now          time.Time
		shown, ahead string
		can          bool
	}{
		{time.Date(2027, 7, 2, 12, 0, 0, 0, clock.Zurich), current, next, false}, // the last day of 2026/27
		{time.Date(2027, 7, 20, 12, 0, 0, 0, clock.Zurich), next, "", false},     // summer: the next year is shown, none follows
		{time.Date(2027, 8, 16, 8, 0, 0, 0, clock.Zurich), next, "", true},       // its first day: it holds today
	} {
		s.clock.Set(c.now)
		got := s.get()
		if got.GetCalendar().GetYearId() != c.shown || got.GetNextCalendar().GetYearId() != c.ahead || got.GetCanCreateNextYear() != c.can {
			t.Errorf("on %s: shown %s next %s can %v, want %s %s %v", c.now.Format(time.DateOnly), got.GetCalendar().GetYearId(),
				got.GetNextCalendar().GetYearId(), got.GetCanCreateNextYear(), c.shown, c.ahead, c.can)
		}
	}
	// In the summer, with the next year shown and ahead, another year is refused; on the first day it may follow.
	s.clock.Set(time.Date(2027, 7, 20, 12, 0, 0, 0, clock.Zurich))
	if _, err := s.save(ctx, calendar("", d(2028, 8, 14), d(2029, 7, 31))); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "next_year_exists" {
		t.Fatalf("a year after the next one in the summer: %v", err)
	}
	s.clock.Set(time.Date(2027, 8, 16, 8, 0, 0, 0, clock.Zurich))
	if _, err := s.save(ctx, calendar("", d(2028, 8, 14), d(2029, 7, 31))); err != nil {
		t.Fatalf("the year after the one that runs: %v", err)
	}
}
