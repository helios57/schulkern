package ical_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// The calendars of other people from the office (slice 5A.4; UJ-17.S44) on a clone. Who may call is the authorization matrix.

const (
	teachers = corev1.CalendarGroup_CALENDAR_GROUP_TEACHERS
	students = corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS
)

type officeSite struct {
	*site
	office *ical.Office
	woken  int
	ctx    context.Context // the school admin
	admin  string
}

func newOffice(t *testing.T) *officeSite {
	t.Helper()
	o := &officeSite{site: newSite(t, true)}
	o.office = ical.NewOffice(o.svc, func() { o.woken++ })
	o.admin = o.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	var roles int32
	if err := o.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, o.admin).Scan(&roles); err != nil {
		t.Fatal(err)
	}
	o.ctx = session.WithPrincipal(context.Background(), session.Principal{UserID: o.admin, SessionID: noSession, Roles: authz.Role(roles)})
	return o
}

func (o *officeSite) list(group corev1.CalendarGroup) []*corev1.PersonCalendar {
	o.t.Helper()
	got, err := o.office.ListPersonCalendars(o.ctx, &corev1.ListPersonCalendarsRequest{Group: group})
	if err != nil {
		o.t.Fatal(err)
	}
	return got.GetPeople()
}

func (o *officeSite) find(group corev1.CalendarGroup, id string) *corev1.PersonCalendar {
	o.t.Helper()
	for _, p := range o.list(group) {
		if p.GetPersonId() == id {
			return p
		}
	}
	o.t.Fatalf("%s is not in the list", id)
	return nil
}

func (o *officeSite) create(group corev1.CalendarGroup, id string) string {
	o.t.Helper()
	got, err := o.office.CreatePersonCalendarFeed(o.ctx, &corev1.CreatePersonCalendarFeedRequest{Group: group, PersonId: id})
	if err != nil {
		o.t.Fatal(err)
	}
	if !got.GetPerson().GetActive() || got.GetPerson().GetSince() == nil {
		o.t.Errorf("the answer: %v", got.GetPerson())
	}
	return fileOf(got.GetPath())
}

func (o *officeSite) renew(group corev1.CalendarGroup, id string) string {
	o.t.Helper()
	got, err := o.office.RenewPersonCalendarFeed(o.ctx, &corev1.RenewPersonCalendarFeedRequest{Group: group, PersonId: id})
	if err != nil {
		o.t.Fatal(err)
	}
	return fileOf(got.GetPath())
}

func (o *officeSite) fetched(file string) string {
	o.t.Helper()
	body, found, err := o.svc.Fetch(context.Background(), file)
	if err != nil {
		o.t.Fatal(err)
	}
	if !found {
		return ""
	}
	return string(body)
}

func (o *officeSite) number(sql string, args ...any) int {
	o.t.Helper()
	var n int
	if err := o.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		o.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (o *officeSite) studentWithoutLogin() string {
	return o.id(`SELECT s.student_id::text FROM students s JOIN student_enrollments e USING (student_id)
		WHERE s.user_id IS NULL AND e.active_period @> '2026-10-06'::date ORDER BY s.last_name, s.first_name LIMIT 1`)
}

func (o *officeSite) teacher() string {
	return o.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), o.admin)
}

func TestOffice_aChildWithoutALogin(t *testing.T) {
	o := newOffice(t)
	kid := o.studentWithoutLogin()
	before := o.find(students, kid)
	if before.GetActive() || before.GetClassName() == "" || before.GetName() == "" {
		t.Fatalf("before: %v", before)
	}
	first := o.create(students, kid)
	if body := o.fetched(first); !strings.Contains(body, "UID:u-"+kid) {
		t.Fatalf("the link shows another calendar:\n%s", body)
	}
	// Only the hash is kept, and nobody is told of a new link.
	if n := o.number(`SELECT count(*) FROM ical_feeds WHERE student_id = $1::uuid AND user_id IS NULL AND position(convert_to($2, 'UTF8') IN token_hash) = 0`,
		kid, strings.TrimSuffix(first, ".ics")); n != 1 {
		t.Errorf("%d rows", n)
	}
	if n := o.number(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices of a new link", n)
	}
	if !o.find(students, kid).GetActive() {
		t.Error("the list does not show the link")
	}
	if _, err := o.office.CreatePersonCalendarFeed(o.ctx, &corev1.CreatePersonCalendarFeedRequest{Group: students, PersonId: kid}); code(err) != codes.AlreadyExists {
		t.Errorf("a second link: %v", err)
	}

	second := o.renew(students, kid)
	if o.fetched(first) != "" || o.fetched(second) == "" {
		t.Error("the old link still works, or the new one does not")
	}
	// Her guardians with custody or academic view are told, nobody else, with an email each.
	family := o.number(`
		SELECT count(DISTINCT g.user_id) FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> '2026-10-06'::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		  AND u.status <> 'NOT_INVITED'`, kid)
	if told := o.number(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, notify.KindStudentCalendarRenewed, kid); told != family || family == 0 {
		t.Errorf("%d told, want %d", told, family)
	}
	if n := o.number(`SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); n != family || o.woken != 1 {
		t.Errorf("%d emails, woken %d times", n, o.woken)
	}
	// The audit trail names what was done, never the link.
	if n := o.number(`SELECT count(*) FROM admin_audit_log WHERE action IN ('CALENDAR_LINK_CREATED', 'CALENDAR_LINK_RENEWED') AND subject_id = $1::uuid
		AND actor_user_id = $2::uuid AND coalesce(before_value, '') = '' AND coalesce(after_value, '') = ''`, kid, o.admin); n != 2 {
		t.Errorf("%d audit rows", n)
	}

	// She gets a login: the link moves to her account, still works, and she finds and renews it herself.
	user := o.id(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		VALUES ('kind@example.ch', 'Kind', 'Neu', $1, 'ACTIVE', 'de-CH', $2, $2) RETURNING user_id::text`, int32(authz.RoleStudentOS), day(8))
	o.exec(`UPDATE students SET user_id = $2::uuid WHERE student_id = $1::uuid`, kid, user)
	if o.fetched(second) == "" {
		t.Error("the link died with the new account")
	}
	hers := o.as(user)
	if feeds := o.feeds(hers); len(feeds) != 1 || !feeds[0].GetActive() {
		t.Errorf("her own list: %v", feeds)
	}
	own, err := o.svc.RenewCalendarFeed(hers, &accountv1.RenewCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT})
	if err != nil {
		t.Fatal(err)
	}
	if o.fetched(second) != "" || o.fetched(fileOf(own.GetPath())) == "" {
		t.Error("her own renewal did not replace the link of the office")
	}
	// Now the office renews the link of her account, and she is told too.
	third := o.renew(students, kid)
	if o.fetched(fileOf(own.GetPath())) != "" || o.fetched(third) == "" {
		t.Error("the office did not renew the link of her account")
	}
	if n := o.number(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindStudentCalendarRenewed, user); n != 1 {
		t.Errorf("%d notices to herself", n)
	}
	// A locked account closes the link.
	o.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, user)
	if o.fetched(third) != "" {
		t.Error("the link of a locked account works")
	}
}

func TestOffice_aTeacher(t *testing.T) {
	o := newOffice(t)
	who := o.teacher()
	file, err := o.office.ExportPersonCalendar(o.ctx, &corev1.ExportPersonCalendarRequest{Group: teachers, PersonId: who})
	if err != nil {
		t.Fatal(err)
	}
	own, err := o.svc.ExportCalendar(o.as(who), &accountv1.ExportCalendarRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER})
	if err != nil || string(own.GetData()) != string(file.GetData()) || file.GetFileName() != own.GetFileName() || file.GetContentType() != ical.ContentType {
		t.Errorf("the file is not her own calendar: %v", err)
	}
	if n := o.number(`SELECT count(*) FROM admin_audit_log WHERE action = 'CALENDAR_EXPORTED' AND subject_id = $1::uuid AND subject_kind = 'STAFF'`, who); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// The link she made herself is the one the office renews; she is told, about her own account.
	mine, err := o.svc.CreateCalendarFeed(o.as(who), &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER})
	if err != nil {
		t.Fatal(err)
	}
	if !o.find(teachers, who).GetActive() {
		t.Error("the list does not show her own link")
	}
	fresh := o.renew(teachers, who)
	if o.fetched(fileOf(mine.GetPath())) != "" || !strings.Contains(o.fetched(fresh), "UID:t-"+who) {
		t.Error("the renewal did not replace her link")
	}
	if n := o.number(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_kind = 'ACCOUNT'`, notify.KindCalendarRenewed, who); n != 1 {
		t.Errorf("%d notices", n)
	}
	// A teacher who has not accepted her invitation yet gets a link that works.
	o.exec(`UPDATE users SET status = 'INVITED' WHERE user_id = $1::uuid`, who)
	if o.fetched(fresh) == "" {
		t.Error("the link of an invited teacher is dead")
	}
}

func TestOffice_refusals(t *testing.T) {
	o := newOffice(t)
	kid, teacher := o.studentWithoutLogin(), o.teacher()
	guardian, _ := o.guardian()
	link := func(ctx context.Context, group corev1.CalendarGroup, id string, renew bool) error {
		if renew {
			_, err := o.office.RenewPersonCalendarFeed(ctx, &corev1.RenewPersonCalendarFeedRequest{Group: group, PersonId: id})
			return err
		}
		_, err := o.office.CreatePersonCalendarFeed(ctx, &corev1.CreatePersonCalendarFeedRequest{Group: group, PersonId: id})
		return err
	}
	file := func(ctx context.Context, group corev1.CalendarGroup, id string) error {
		_, err := o.office.ExportPersonCalendar(ctx, &corev1.ExportPersonCalendarRequest{Group: group, PersonId: id})
		return err
	}
	list := func(ctx context.Context, group corev1.CalendarGroup) error {
		_, err := o.office.ListPersonCalendars(ctx, &corev1.ListPersonCalendarsRequest{Group: group})
		return err
	}
	key := session.WithPrincipal(context.Background(), session.Principal{UserID: o.admin, Roles: authz.RoleSchoolAdmin, APIKeyID: "k"})
	for name, c := range map[string]struct {
		err  error
		code codes.Code
		what string
	}{
		"no group, list":            {list(o.ctx, 0), codes.InvalidArgument, "group"},
		"no group, file":            {file(o.ctx, 0, kid), codes.InvalidArgument, "group"},
		"no group, link":            {link(o.ctx, 0, kid, false), codes.InvalidArgument, "group"},
		"a teacher among students":  {link(o.ctx, students, teacher, false), codes.NotFound, "person"},
		"a student among teachers":  {link(o.ctx, teachers, kid, false), codes.NotFound, "person"},
		"a guardian among teachers": {file(o.ctx, teachers, guardian), codes.NotFound, "person"},
		"no ID":                     {link(o.ctx, students, "x", true), codes.NotFound, "person"},
		"nothing to renew":          {link(o.ctx, students, kid, true), codes.NotFound, "feed"},
		"nobody, list":              {list(context.Background(), students), codes.Unauthenticated, ""},
		"nobody, file":              {file(context.Background(), students, kid), codes.Unauthenticated, ""},
		"nobody, link":              {link(context.Background(), students, kid, false), codes.Unauthenticated, ""},
		"an API key":                {link(key, students, kid, false), codes.PermissionDenied, "browser_only"},
	} {
		if code(c.err) != c.code || !strings.Contains(c.err.Error(), c.what) {
			t.Errorf("%s: %v", name, c.err)
		}
	}
	if n := o.number(`SELECT count(*) FROM ical_feeds`) + o.number(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Errorf("refusals left %d rows", n)
	}
	// A demo visitor sees the list and takes a file, but gets no link, which the next visitor would renew.
	sessionID := o.id(`
		INSERT INTO auth_sessions (user_id, session_hash, refresh_hash, generation, method, created_at, last_seen_at, session_expires_at, refresh_expires_at)
		VALUES ($1::uuid, '\x01', '\x02', 1, 'DEMO', $2, $2, $2, $2) RETURNING session_id::text`, o.admin, day(8))
	demo := session.WithPrincipal(context.Background(), session.Principal{UserID: o.admin, SessionID: sessionID, Roles: authz.RoleSchoolAdmin})
	if err := link(demo, students, kid, false); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "demo") {
		t.Errorf("a demo visitor: %v", err)
	}
	if got, err := o.office.ListPersonCalendars(demo, &corev1.ListPersonCalendarsRequest{Group: teachers}); err != nil || !got.GetDemo() {
		t.Errorf("the list of a demo visitor: %v, %v", got.GetDemo(), err)
	}
	// Without the table: no detail.
	o.exec(`ALTER TABLE ical_feeds RENAME TO gone`)
	for name, err := range map[string]error{"list": list(o.ctx, students), "file": file(o.ctx, students, kid), "link": link(o.ctx, students, kid, false)} {
		if code(err) != codes.Internal {
			t.Errorf("%s without the table: %v", name, err)
		}
	}
}

// Two offices renew at once: both succeed one after the other, and exactly the last link works.
func TestOffice_twoRenewalsAtOnce(t *testing.T) {
	o := newOffice(t)
	kid := o.studentWithoutLogin()
	first := o.create(students, kid)
	files := make([]string, 4)
	errs := make([]error, len(files))
	var wg sync.WaitGroup
	quiet := ical.NewOffice(o.svc, func() {})
	for i := range files {
		wg.Go(func() {
			got, err := quiet.RenewPersonCalendarFeed(o.ctx, &corev1.RenewPersonCalendarFeedRequest{Group: students, PersonId: kid})
			files[i], errs[i] = fileOf(got.GetPath()), err
		})
	}
	wg.Wait()
	alive := 0
	for i, f := range files {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if o.fetched(f) != "" {
			alive++
		}
	}
	if alive != 1 || o.fetched(first) != "" {
		t.Errorf("%d links work, the first one: %t", alive, o.fetched(first) != "")
	}
}

// A child who left has a dead link, which the office still finds and replaces, so the old one stays dead when she comes back.
func TestOffice_betweenAndAfterTheEnrolments(t *testing.T) {
	o := newOffice(t)
	kid := o.studentWithoutLogin()
	first := o.create(students, kid)
	class := o.id(`SELECT class_id::text FROM classes ORDER BY name LIMIT 1`)
	period := func(from, to string) {
		o.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, kid)
		o.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, daterange($2::date, $3::date), 4, $4::uuid)`,
			kid, from, to, class)
	}
	period("2025-08-18", "2026-10-06") // yesterday was the last day
	if o.fetched(first) != "" {
		t.Error("the link of a child who left works")
	}
	if p := o.find(students, kid); p.GetEnrolled() || !p.GetActive() || p.GetClassName() != "" {
		t.Errorf("a child who left: %v", p)
	}
	second := o.renew(students, kid)
	if o.fetched(second) != "" {
		t.Error("the new link of a child who left works")
	}
	period("2025-08-18", "2026-10-07") // today is the last day
	if o.fetched(second) == "" || o.fetched(first) != "" {
		t.Error("on the last day the link is dead, or the replaced one works")
	}
	period("2026-10-19", "2027-07-01") // the next enrolment is still to come
	if p := o.find(students, kid); o.fetched(second) == "" || !p.GetEnrolled() || p.GetClassName() == "" || p.GetGrade() != 4 {
		t.Errorf("before the next enrolment: %v", p)
	}
	// Without an enrolment and without a link she is not in the list.
	o.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, kid)
	o.exec(`DELETE FROM ical_feeds`)
	if _, err := o.office.CreatePersonCalendarFeed(o.ctx, &corev1.CreatePersonCalendarFeedRequest{Group: students, PersonId: kid}); code(err) != codes.NotFound {
		t.Errorf("a link for a child who left: %v", err)
	}
}

// A locked account gets no link, for a teacher and for a student with a login: it would be dead from the start.
func TestOffice_noLinkForALockedAccount(t *testing.T) {
	o := newOffice(t)
	student := o.id(`SELECT s.student_id::text FROM students s JOIN users u USING (user_id) JOIN student_enrollments e USING (student_id)
		WHERE u.status = 'ACTIVE' AND e.active_period @> '2026-10-06'::date ORDER BY s.student_id LIMIT 1`)
	refused := func(err error) bool {
		return code(err) == codes.FailedPrecondition && strings.HasSuffix(err.Error(), "locked")
	}
	for id, group := range map[string]corev1.CalendarGroup{o.teacher(): teachers, student: students} {
		o.create(group, id)
		if o.find(group, id).GetLocked() {
			t.Fatal("locked before")
		}
		o.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid OR user_id = (SELECT user_id FROM students WHERE student_id = $1::uuid)`, id)
		if !o.find(group, id).GetLocked() {
			t.Error("the list does not say that the account is locked")
		}
		if _, err := o.office.RenewPersonCalendarFeed(o.ctx, &corev1.RenewPersonCalendarFeedRequest{Group: group, PersonId: id}); !refused(err) {
			t.Errorf("renewing: %v", err)
		}
		o.exec(`DELETE FROM ical_feeds`)
		if _, err := o.office.CreatePersonCalendarFeed(o.ctx, &corev1.CreatePersonCalendarFeedRequest{Group: group, PersonId: id}); !refused(err) {
			t.Errorf("a new link: %v", err)
		}
	}
}

// On 5 July the school year is over and nobody is enrolled: every link answers an empty calendar, never 404, and nobody has left. A
// child who left in the spring has a dead link then too, and so has everyone without an enrolment once the next year is settled.
func TestLinks_betweenTwoSchoolYears(t *testing.T) {
	o := newOffice(t)
	o.svc = ical.NewService(o.pool, o.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), &ical.Sources{}) // no feature has a date in the summer
	o.office = ical.NewOffice(o.svc, func() {})
	own := o.id(`SELECT s.user_id::text FROM students s JOIN users u USING (user_id) JOIN student_enrollments e USING (student_id)
		WHERE u.status = 'ACTIVE' AND e.active_period @> '2026-10-06'::date ORDER BY s.student_id LIMIT 1`)
	kid := o.studentWithoutLogin()
	gone := o.id(`SELECT student_id::text FROM students WHERE user_id IS NULL AND student_id <> $1::uuid ORDER BY student_id LIMIT 1`, kid)
	made, err := o.svc.CreateCalendarFeed(o.as(own), &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT})
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]string{"with a login": fileOf(made.GetPath()), "without a login": o.create(students, kid)}
	left := o.create(students, gone)
	o.exec(`UPDATE academic_years SET period = daterange(lower(period), '2027-07-03') WHERE period @> '2026-10-06'::date`)
	o.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), CASE WHEN student_id = $1::uuid THEN '2027-03-01'::date ELSE '2027-07-03'::date END)
		WHERE active_period @> '2026-10-06'::date`, gone)

	o.clk.Set(time.Date(2027, time.July, 5, 9, 0, 0, 0, clock.Zurich))
	for who, file := range links {
		if body := o.fetched(file); !strings.Contains(body, "END:VCALENDAR") || strings.Contains(body, "BEGIN:VEVENT") {
			t.Errorf("5 July, %s: %q; want an empty calendar", who, body)
		}
	}
	if o.fetched(left) != "" {
		t.Error("5 July: the link of a child who left in the spring works")
	}
	if p := o.find(students, kid); !p.GetEnrolled() || p.GetClassName() == "" {
		t.Errorf("5 July in the office: %v", p)
	}
	if o.find(students, gone).GetEnrolled() {
		t.Error("5 July in the office: the child who left counts as enrolled")
	}
	if f := o.feeds(o.as(own)); len(f) != 1 || f[0].GetLeft() {
		t.Errorf("5 July on the account page: %v", f)
	}

	// The next year is entered and has begun, without a class and then with another child alone in it: still nobody has left. A month later she has, and
	// her own page says so.
	o.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-16', '2028-07-08'), '2026-08-17')`)
	works := func(when string, on time.Time, want bool) {
		t.Helper()
		o.clk.Set(on)
		for who, file := range links {
			if (o.fetched(file) != "") != want {
				t.Errorf("%s, %s: the link works: %t", when, who, !want)
			}
		}
		if p := o.find(students, kid); p.GetEnrolled() != want {
			t.Errorf("%s in the office: %v", when, p)
		}
		if f := o.feeds(o.as(own)); len(f) != 1 || f[0].GetLeft() == want {
			t.Errorf("%s on the account page: %v", when, f)
		}
	}
	works("in the summer", time.Date(2027, time.July, 20, 9, 0, 0, 0, clock.Zurich), true)
	works("without a class", time.Date(2027, time.August, 20, 9, 0, 0, 0, clock.Zurich), true)
	o.exec(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-20,2028-07-08)', 4, class_id FROM c`, gone)
	works("half imported", time.Date(2027, time.September, 18, 9, 0, 0, 0, clock.Zurich), true)
	works("once the year is settled", time.Date(2027, time.September, 19, 9, 0, 0, 0, clock.Zurich), false)
	if f := o.feeds(o.as(own)); len(f) != 1 || !f[0].GetLeft() || !f[0].GetActive() {
		t.Errorf("at last on the account page: %v", f)
	}
	if _, err := o.svc.RenewCalendarFeed(o.as(own), &accountv1.RenewCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT}); err != nil {
		t.Errorf("her old link cannot be ended: %v", err)
	}
	o.exec(`DELETE FROM ical_feeds`)
	if _, err := o.svc.CreateCalendarFeed(o.as(own), &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT}); code(err) != codes.FailedPrecondition {
		t.Errorf("a new link of a student who left: %v", err)
	}
}

// A link that somebody of the office makes while a pickup restriction that names her is recorded: she waits for the child, is asked for again and gets
// none, or she would hold one that says where the child is (REQ-CUST-SAFE-012).
func TestOffice_whileARestrictionIsRecorded(t *testing.T) {
	for name, renew := range map[string]bool{"a new link": false, "a renewed link": true} {
		t.Run(name, func(t *testing.T) {
			o := newOffice(t)
			kid := o.studentWithoutLogin()
			if renew {
				o.create(students, kid)
			}
			before := o.id(`SELECT coalesce(string_agg(encode(token_hash, 'hex'), ''), '') FROM ical_feeds`)
			method := "/schulkern.core.v1.OfficeCalendarService/" + map[bool]string{false: "Create", true: "Renew"}[renew] + "PersonCalendarFeed"
			ctx := namedfx.Began(t, o.ctx, o.pool, o.clk, method, &corev1.CreatePersonCalendarFeedRequest{Group: students, PersonId: kid})
			tx := namedfx.Recording(t, o.ctx, o.pool, o.clk, kid)
			done := make(chan error, 1)
			go func() {
				var err error
				if renew {
					_, err = o.office.RenewPersonCalendarFeed(ctx, &corev1.RenewPersonCalendarFeedRequest{Group: students, PersonId: kid})
				} else {
					_, err = o.office.CreatePersonCalendarFeed(ctx, &corev1.CreatePersonCalendarFeedRequest{Group: students, PersonId: kid})
				}
				done <- err
			}()
			testfx.Eventually(t, "the call waits for the child", testfx.Waiting(t, o.pool, 1))
			if err := tx.Commit(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := <-done; status.Code(err) != codes.PermissionDenied || status.Convert(err).Message() != "student" {
				t.Errorf("she gets %v", err)
			}
			if after := o.id(`SELECT coalesce(string_agg(encode(token_hash, 'hex'), ''), '') FROM ical_feeds`); after != before {
				t.Error("the link was saved")
			}
		})
	}
}
