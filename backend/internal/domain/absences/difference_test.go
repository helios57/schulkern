package absences_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func day(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// A lost answer: the same command again reads the absence as it is and stores no category and no note a second time.
func TestRepeated_theAnswerComesFromTheRows(t *testing.T) {
	s := newSchool(t)
	req := &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.mael, CategoryId: s.category("ILLNESS"), Note: "Magenweh", SendRequest: true,
		Days: days(date(2026, 11, 16), date(2026, 11, 18), whole)}
	first, err := s.svc.ReportAbsence(s.as(reto), req)
	if err != nil || first.Absence.GetNote() != "Magenweh" || first.Request.GetNote() != "Magenweh" {
		t.Fatalf("the report: %v, %v", first, err)
	}
	if again, err := s.svc.ReportAbsence(s.as(reto), req); err != nil || !proto.Equal(first, again) {
		t.Errorf("the same again: %v, %v, want %v", again, err, first)
	}
	cut := &absencesv1.ChangeAbsenceRequest{IdempotencyKey: key(), AbsenceId: first.Absence.Id, Version: 1, BackDay: date(2026, 11, 18)}
	a, err := s.svc.ChangeAbsence(s.as(reto), cut)
	if b, again := s.svc.ChangeAbsence(s.as(reto), cut); err != nil || again != nil || !proto.Equal(a, b) || a.Absences[0].Note != "Magenweh" {
		t.Errorf("a change repeated: %v and %v, %v, %v", a, b, err, again)
	}
	decision := &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: first.Request.RequestId, Approve: true, Reason: "Magenweh, Telefon mit Reto"}
	c, err := s.requests.DecideOverrideRequest(s.as(andrea), decision)
	if d, again := s.requests.DecideOverrideRequest(s.as(andrea), decision); err != nil || again != nil || !proto.Equal(c, d) {
		t.Errorf("a decision repeated: %v and %v, %v, %v", c, d, err, again)
	}
	gone := &absencesv1.CancelAbsenceRequest{IdempotencyKey: key(), AbsenceId: first.Absence.Id, Version: 2}
	e, err := s.svc.CancelAbsence(s.as(reto), gone)
	if f, again := s.svc.CancelAbsence(s.as(reto), gone); err != nil || again != nil || !proto.Equal(e, f) || len(f.Absences) != 0 || spans(f.Freed) != "17–17" {
		t.Errorf("a withdrawal repeated: %v and %v, %v, %v", e, f, err, again)
	}
	// Whoever is restricted by then reads what she sent.
	s.restrict(reto)
	if again, err := s.svc.ReportAbsence(s.as(reto), req); err != nil || again.Request.GetState() != absencesv1.AbsenceState_ABSENCE_STATE_SENT || again.Absence.GetState() != 0 {
		t.Errorf("repeated under a restriction: %v, %v", again, err)
	}
	if n := s.one(`SELECT count(*)::text FROM processed_commands WHERE position(convert_to('Magenweh', 'UTF8') IN response) > 0`); n != "0" {
		t.Errorf("the note stands in %s stored answers", n)
	}
}

// A child who comes only in the morning on some days: an absence is about her own half-days, and the whole of them is a whole day.
func TestReport_onlyHerOwnHalfDays(t *testing.T) {
	s := newSchool(t)
	s.hooks.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return func(_ string, d time.Time) presence.Halves {
			switch d.Weekday() {
			case time.Wednesday:
				return presence.Halves{Morning: true}
			case time.Thursday:
				return presence.None
			}
			return presence.Whole
		}, nil
	})
	res, err := s.report(reto, s.mael, days(date(2026, 11, 17), date(2026, 11, 20), whole), "", false)
	if f := s.lastFact(); err != nil || len(f.Days) != 3 || f.Days[1].After != (presence.Halves{Morning: true}) || f.Days[2].Day.Day() != 20 || spans(res.Reported) != "17–20" {
		t.Errorf("Tuesday to Friday: %+v, %v, %v", f, res, err)
	}
	if res, err := s.report(sandra, s.mael, days(date(2026, 11, 18), date(2026, 11, 18), pm), "", false); err == nil || res != nil {
		t.Errorf("an afternoon on which Mael has no school: %v", res)
	}
	// Back on Wednesday afternoon, on which he has no school: Thursday does not count, so only Friday is free again.
	if res, err := s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: res.Absence.Id, Version: 1, BackDay: date(2026, 11, 18), BackAfternoon: true}); err != nil || spans(res.Freed) != "20–20" || s.lastFact().Days[0].Day.Day() != 20 {
		t.Errorf("back on Wednesday: %v, %v", res, err)
	}
	page := s.family(reto)
	if page.Children[0].NextDay.GetDay() != 17 {
		t.Errorf("the next day: %v", page.Children[0].NextDay)
	}
	s.clock.Set(at(2026, 11, 18, 21, 0))
	if page = s.family(reto); page.Children[0].NextDay.GetDay() != 20 {
		t.Errorf("the next day on Wednesday evening: %v", page.Children[0].NextDay)
	}
}

// REQ-CUST-SAFE-012: while a restriction names Reto he reads what he sent, once, whatever somebody else made of it; afterwards the page is
// like everyone's.
func TestRestricted_onlyWhatHeSent(t *testing.T) {
	s := newSchool(t)
	week := s.mustReport(reto, s.mael, days(date(2026, 11, 23), date(2026, 11, 27), whole))
	gone := s.mustReport(reto, s.mael, days(date(2026, 12, 1), date(2026, 12, 1), whole))
	own := s.mustReport(reto, s.mael, days(date(2026, 12, 3), date(2026, 12, 3), whole))
	if _, err := s.cancel(reto, own.Id, 1, ""); err != nil {
		t.Fatal(err)
	}
	past, err := s.report(reto, s.mael, days(date(2026, 11, 16), date(2026, 11, 16), whole), "", true)
	if err != nil {
		t.Fatal(err)
	}
	s.restrict(reto)
	// Sandra cuts his week in two on Wednesday and withdraws the other one; the office declines the day that is over.
	s.clock.Set(at(2026, 11, 25, 9, 0))
	if _, err := s.change(sandra, &absencesv1.ChangeAbsenceRequest{AbsenceId: week.Id, Version: 1, BackDay: date(2026, 11, 25), BackAfternoon: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cancel(sandra, gone.Id, 1, ""); err != nil {
		t.Fatal(err)
	}
	s.exec(`DELETE FROM notifications`)
	s.exec(`DELETE FROM domain_events`)
	s.decide(andrea, false, "War da")
	user := s.one(`SELECT user_id::text FROM users WHERE email = $1`, reto)
	if n := s.one(`SELECT ((SELECT count(*) FROM notifications WHERE user_id = $1::uuid) + (SELECT count(*) FROM domain_events WHERE 'user:' || $1 = ANY(scopes)))::text`, user); n != "0" {
		t.Errorf("%s notices or events of the decision reached Reto", n)
	}
	sent := absencesv1.AbsenceState_ABSENCE_STATE_SENT
	page := s.family(reto)
	var got []*absencesv1.AbsenceDays
	for _, a := range page.Absences {
		got = append(got, &absencesv1.AbsenceDays{FirstDay: a.FirstDay, LastDay: a.LastDay, Half: a.Half})
		if a.State != sent || a.Changeable || a.DecidedBy+a.DecisionReason+a.ClassName != "" || a.ReportedBy != "Reto Wyss" {
			t.Errorf("Reto reads %v", a)
		}
	}
	if spans(got) != "1–1,23–27,16–16" {
		t.Errorf("Reto's page: %s", spans(got))
	}
	_, err = s.svc.TakeBackReport(s.as(reto), &absencesv1.TakeBackReportRequest{IdempotencyKey: key(), RequestId: past.Request.RequestId})
	want(t, "taking back what is decided", err, codes.NotFound, "request")
	asked, err := s.report(reto, s.mael, days(date(2026, 11, 30), date(2026, 11, 30), whole), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.report(reto, s.mael, days(date(2026, 11, 30), date(2026, 11, 30), whole), "", false); err != nil || again.Request.RequestId != asked.Request.RequestId {
		t.Errorf("the same report twice: %v, %v", again, err)
	}
	_, err = s.svc.TakeBackReport(s.as(reto), &absencesv1.TakeBackReportRequest{IdempotencyKey: key(), RequestId: asked.Request.RequestId})
	want(t, "taking back a report that the school has", err, codes.FailedPrecondition, "with_school")
	s.decide(andrea, true, "Gesprochen mit Sandra Wyss")
	// A restriction that ends before the days of an absence changes nothing about it: once it covers only the 17th he reads the confirmed day, the
	// declined one with its reason and the week as it counts, and a report about another day needs no call.
	s.exec(`UPDATE pickup_restrictions SET valid_period = '[2026-11-17,2026-11-18)'`)
	s.mustReport(reto, s.mael, days(date(2026, 12, 7), date(2026, 12, 7), whole))
	if pre, err := s.preview(reto, s.mael, days(date(2026, 11, 17), date(2026, 11, 17), whole)); err != nil || !pre.WithSchool || len(pre.PastDays) != 0 {
		t.Errorf("the day of the restriction: %v, %v", pre, err)
	}
	states := map[string]absencesv1.AbsenceState{}
	for _, a := range s.family(reto).Absences {
		states[spans([]*absencesv1.AbsenceDays{{FirstDay: a.FirstDay, LastDay: a.LastDay, Half: a.Half}})] = a.State
	}
	if len(states) != 5 || states["7–7"] != absencesv1.AbsenceState_ABSENCE_STATE_ACTIVE || states["30–30"] != absencesv1.AbsenceState_ABSENCE_STATE_CONFIRMED || states["16–16"] != absencesv1.AbsenceState_ABSENCE_STATE_DECLINED ||
		states["23–24"] != absencesv1.AbsenceState_ABSENCE_STATE_ACTIVE || states["25–25am"] != absencesv1.AbsenceState_ABSENCE_STATE_ACTIVE {
		t.Errorf("after the restriction: %v", states)
	}
}

// inbox is every notice of a person, in German and in the order in which it came.
func (s *school) inbox(who string) (out []string) {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT n.kind, n.payload FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1 ORDER BY n.created_at, n.notification_id`, who)
	if err != nil {
		s.t.Fatal(err)
	}
	var kind string
	var payload []byte
	if _, err := pgx.ForEachRow(rows, []any{&kind, &payload}, func() error {
		p, err := notify.ParseParams(payload)
		out = append(out, absences.Renderers()[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: p, Student: &notify.Student{FirstName: "Mael", LastName: "Wyss"}}).What)
		return err
	}); err != nil {
		s.t.Fatal(err)
	}
	return out
}

// Two guardians report the same days that are over, one of them twice: each report is a request of its own with its own days, category and
// note, and nobody reads or takes back what somebody else sent.
func TestPastDays_everyReportIsARequestOfItsOwn(t *testing.T) {
	s := newSchool(t)
	first, err := s.report(reto, s.mael, days(date(2026, 11, 12), date(2026, 11, 16), whole), "Zahnarzt", true)
	if err != nil {
		t.Fatal(err)
	}
	asks := func(note string, d *absencesv1.AbsenceDays) string {
		t.Helper()
		res, err := s.svc.ReportAbsence(s.as(sandra), &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.mael, CategoryId: s.category("FAMILY"), Note: note, SendRequest: true, Days: d})
		if err != nil || res.Request.GetNote() != note || res.Request.Category.GetBuiltin() != "FAMILY" || res.Request.FirstDay.Day != d.FirstDay.Day || res.Request.Half != d.Half {
			t.Fatalf("Sandra reports: %v, %v", res, err)
		}
		return res.Request.RequestId
	}
	friday, monday := days(date(2026, 11, 13), date(2026, 11, 13), pm), days(date(2026, 11, 13), date(2026, 11, 16), whole)
	// The page of Sandra counts nothing as waiting that Reto sent.
	if pre, err := s.preview(sandra, s.mael, friday); err != nil || len(pre.WaitingDays) != 0 || len(pre.PastDays) != 1 {
		t.Fatalf("the preview: %v, %v", pre, err)
	}
	second, third := asks("Beerdigung", friday), asks("Beerdigung, zwei Tage", monday)
	if second == first.Request.RequestId || third == second || asks("Beerdigung", friday) != second {
		t.Error("a report is not a request of its own, or the very same one is asked about twice")
	}
	reads := func(who string) string {
		var out []string
		for _, a := range s.family(who).Absences {
			out = append(out, fmt.Sprintf("%d %s %s", a.FirstDay.Day, a.Category.GetBuiltin(), a.Note))
		}
		return strings.Join(out, " / ")
	}
	const hers = "13 FAMILY Beerdigung, zwei Tage / 13 FAMILY Beerdigung"
	if a, b := reads(reto), reads(sandra); a != "12 ILLNESS Zahnarzt" || (b != hers && b != "13 FAMILY Beerdigung / 13 FAMILY Beerdigung, zwei Tage") {
		t.Errorf("while all wait: %q and %q", a, b)
	}
	office := func() map[string]string {
		out := map[string]string{}
		for _, r := range s.open(andrea) {
			out[r.Id] = r.RequesterName + " " + r.Subject + " " + strings.Join(r.Facts, "|")
		}
		return out
	}
	if got := office(); len(got) != 3 || got[first.Request.RequestId] != "Reto Wyss 2026-11-12|2026-11-16|DAY ILLNESS||Zahnarzt||" ||
		got[second] != "Sandra Wyss 2026-11-13|2026-11-13|PM FAMILY||Beerdigung||" || got[third] != "Sandra Wyss 2026-11-13|2026-11-16|DAY FAMILY||Beerdigung, zwei Tage||" {
		t.Errorf("the office reads %q", got)
	}
	take := func(who, id string) error {
		_, err := s.svc.TakeBackReport(s.as(who), &absencesv1.TakeBackReportRequest{IdempotencyKey: key(), RequestId: id})
		return err
	}
	want(t, "no ID", take(reto, "x"), codes.InvalidArgument, "request_id")
	want(t, "another family's request", take(mirjam, first.Request.RequestId), codes.NotFound, "request")
	want(t, "the request of the other guardian", take(reto, second), codes.NotFound, "request")
	if err := take(reto, first.Request.RequestId); err != nil {
		t.Fatal(err)
	}
	want(t, "twice", take(reto, first.Request.RequestId), codes.NotFound, "request")
	if got := office(); reads(reto) != "" || len(got) != 2 || got[second] == "" || got[third] == "" {
		t.Errorf("after Reto took his back: %q, the office reads %q", reads(reto), got)
	}
	if len(s.facts) != 0 {
		t.Errorf("a report that never counted cascaded: %+v", s.facts)
	}
}

// The secretary decides each report alone: whoever made it reads the decision with its reason, the other guardian that the child was away and
// never why. Confirming days that count already changes nothing for the child and tells nobody but whoever made that report.
func TestDecision_ofTwoReportsAboutTheSameDays(t *testing.T) {
	s := newSchool(t)
	if _, err := s.report(reto, s.mael, days(date(2026, 11, 16), date(2026, 11, 16), whole), "Magenweh", true); err != nil {
		t.Fatal(err)
	}
	hers, err := s.report(sandra, s.mael, days(date(2026, 11, 13), date(2026, 11, 16), pm), "Stau", true)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`DELETE FROM notifications`)
	decide := func(who string, approve bool, reason string) {
		t.Helper()
		for _, r := range s.open(andrea) {
			if r.RequesterName == who {
				if _, err := s.requests.DecideOverrideRequest(s.as(andrea), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: r.Id, Approve: approve, Reason: reason}); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("no request of %s", who)
	}
	decide("Reto Wyss", true, "Das Magenweh hat der Arzt bestätigt")
	if got := s.inbox(reto); len(got) != 1 || got[0] != "Die nachträglich gemeldete Absenz von Mael ist bestätigt: Mo 16.11.2026. Begründung: «Das Magenweh hat der Arzt bestätigt»" {
		t.Errorf("Reto reads %q", got)
	}
	if got := s.inbox(sandra); len(got) != 1 || got[0] != "Mael war abgemeldet: Mo 16.11.2026." {
		t.Errorf("Sandra reads %q", got)
	}
	if n := s.one(`SELECT count(*)::text FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1 AND position(convert_to('Magenweh', 'UTF8') IN payload) > 0`, sandra); n != "0" {
		t.Errorf("the words of Reto stand in %s notices of Sandra", n)
	}
	for _, a := range s.family(sandra).Absences {
		if strings.Contains(a.String(), "Magenweh") {
			t.Errorf("Sandra's page: %v", a)
		}
	}
	// Hers goes on waiting, and the secretary reads which of its days count already.
	left := s.open(andrea)
	if len(left) != 1 || left[0].Id != hers.Request.RequestId || left[0].Facts[3] != "2026-11-16|2026-11-16|PM" {
		t.Fatalf("still to decide: %v", left)
	}
	if f := s.lastFact(); len(s.facts) != 1 || len(f.Days) != 1 {
		t.Fatalf("the first decision: %+v", s.facts)
	}
	decide("Sandra Wyss", true, "Danke")
	if f := s.lastFact(); len(s.facts) != 2 || len(f.Days) != 1 || !f.Days[0].Day.Equal(day(2026, 11, 13)) || f.Days[0].After != (presence.Halves{Afternoon: true}) {
		t.Errorf("the second decision changes Friday alone: %+v", s.facts)
	}
	if got := s.inbox(reto); len(got) != 2 || got[1] != "Mael war abgemeldet: Fr 13.11.2026, Nachmittag." {
		t.Errorf("Reto reads of Friday alone: %q", got)
	}

	// All days of the next one count already.
	if _, err := s.report(sandra, s.mael, days(date(2026, 11, 12), date(2026, 11, 12), whole), "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.report(reto, s.mael, days(date(2026, 11, 12), date(2026, 11, 12), whole), "", true); err != nil {
		t.Fatal(err)
	}
	decide("Sandra Wyss", true, "Telefon")
	facts, his, hersBefore := len(s.facts), len(s.inbox(reto)), len(s.inbox(sandra))
	decide("Reto Wyss", true, "Auch")
	if len(s.facts) != facts || len(s.inbox(reto)) != his+1 || len(s.inbox(sandra)) != hersBefore {
		t.Errorf("days that count already: %d facts more, Reto %q, Sandra %q", len(s.facts)-facts, s.inbox(reto), s.inbox(sandra))
	}
}

// A declined report was no absence: whoever sent it reads why, and the other guardian hears nothing, also when a report of her own waits. The
// reason of a decision is for the reporter and the office; a teacher reads why the child was away, not what the secretary answered.
func TestDecision_whoReadsTheReason(t *testing.T) {
	s := newSchool(t)
	monday := days(date(2026, 11, 16), date(2026, 11, 16), whole)
	for _, who := range []string{sandra, reto} {
		if _, err := s.report(who, s.mael, monday, "Bauchweh", true); err != nil {
			t.Fatal(err)
		}
	}
	s.exec(`DELETE FROM notifications`)
	for _, r := range s.open(andrea) {
		if _, err := s.requests.DecideOverrideRequest(s.as(andrea), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: r.Id, Approve: r.RequesterName == "Sandra Wyss", Reason: "Telefon mit " + r.RequesterName}); err != nil {
			t.Fatal(err)
		}
		if his, hers := s.inbox(reto), s.inbox(sandra); r.RequesterName == "Reto Wyss" && (len(his) == 0 || !strings.Contains(his[len(his)-1], "abgelehnt") || len(hers) != 1 || strings.Contains(hers[0], "Reto")) {
			t.Errorf("after Reto's was declined: he reads %q, she reads %q", his, hers)
		}
	}
	for who, reason := range map[string]string{lukas: "", andrea: "Telefon mit Sandra Wyss", karin: "Telefon mit Sandra Wyss"} {
		if list := s.list(who, date(2026, 11, 16)).Absences; len(list) != 1 || list[0].Note != "Bauchweh" || list[0].DecisionReason != reason {
			t.Errorf("%s reads %v", who, list)
		}
	}
}

// waits reports whether a statement waits for the lock between the reports and the calendar.
func (s *school) waits() {
	s.t.Helper()
	testfx.Eventually(s.t, "somebody waits for the calendar", func() bool {
		return s.one(`SELECT count(*)::text FROM pg_locks l JOIN pg_database d ON d.oid = l.database WHERE d.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted`) != "0"
	})
}

const bridge = `INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Brücke', '2026-11-27', '2026-11-27' FROM academic_years WHERE period @> '2026-11-27'::date`

// A report and a save of the calendar at the same moment: whichever is first, in the end the report and the features count by the new calendar.
func TestReport_whileTheCalendarIsSaved(t *testing.T) {
	ctx := context.Background()
	closed := settings.CalendarChange{Closed: []time.Time{day(2026, 11, 27)}}
	t.Run("the calendar first", func(t *testing.T) {
		s := newSchool(t)
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := s.svc.LockCalendar(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, bridge); err != nil {
			t.Fatal(err)
		}
		if err := s.svc.CalendarChanged(ctx, tx, closed, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
		type answer struct {
			res *absencesv1.ReportAbsenceResponse
			err error
		}
		done := make(chan answer, 1)
		go func() {
			res, err := s.report(reto, s.mael, days(date(2026, 11, 26), date(2026, 11, 27), whole), "", false)
			done <- answer{res, err}
		}()
		s.waits()
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if a := <-done; a.err != nil || spans(a.res.Reported) != "26–26" || a.res.Absence.LastDay.Day != 26 {
			t.Errorf("the report counts by the old calendar: %v, %v", a.res, a.err)
		}
	})
	t.Run("the report first", func(t *testing.T) {
		s := newSchool(t)
		reached, goOn := make(chan struct{}), make(chan struct{})
		s.during = func() { close(reached); <-goOn; s.during = nil }
		reported := make(chan error, 1)
		go func() {
			_, err := s.report(reto, s.mael, days(date(2026, 11, 26), date(2026, 11, 27), whole), "", false)
			reported <- err
		}()
		<-reached
		saved := make(chan error, 1)
		go func() {
			saved <- pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				if err := s.svc.LockCalendar(ctx, tx); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, bridge); err != nil {
					return err
				}
				return s.svc.CalendarChanged(ctx, tx, closed, s.clock.Now())
			})
		}()
		s.waits()
		close(goOn)
		if err := errors.Join(<-reported, <-saved); err != nil {
			t.Fatal(err)
		}
		if f := s.lastFact(); len(s.facts) != 2 || len(s.facts[0].Days) != 2 || len(f.Days) != 1 || !f.Days[0].Day.Equal(day(2026, 11, 27)) || f.Days[0].Before != presence.Whole || f.Days[0].After != presence.None {
			t.Errorf("the calendar did not see the report: %+v", s.facts)
		}
	})
}

// What is over is told as over: a day that the secretary confirms, and one that the office takes back.
func TestNotices_aboutDaysThatAreOver(t *testing.T) {
	s := newSchool(t)
	if _, err := s.report(reto, s.mael, days(date(2026, 11, 13), date(2026, 11, 16), whole), "", true); err != nil {
		t.Fatal(err)
	}
	s.decide(andrea, true, "Telefon")
	if text := s.text(absences.KindReported, i18n.DeCH); text != "Mael war abgemeldet: Fr 13.11.2026 bis Mo 16.11.2026." {
		t.Errorf("confirmed: %q", text)
	}
	a := s.mustReport(reto, s.mael, days(date(2026, 11, 17), date(2026, 11, 19), whole))
	s.clock.Set(at(2026, 11, 18, 9, 0))
	s.exec(`DELETE FROM notifications`)
	if _, err := s.cancel(andrea, a.Id, 1, "War da"); err != nil {
		t.Fatal(err)
	}
	got := s.one(`SELECT string_agg(convert_from(payload, 'UTF8'), ' / ' ORDER BY notification_id) FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1`, sandra)
	if s.told(absences.KindWithdrawn) != "Reto,Reto,Sandra,Sandra" || !strings.Contains(got, "2026-11-17|2026-11-17|DAY") || !strings.Contains(got, "2026-11-18|2026-11-19|DAY") {
		t.Errorf("Tuesday was, Wednesday and Thursday are to come: %q, told %q", got, s.told(absences.KindWithdrawn))
	}
}

// A corrected note is about the note: the days stay as they are, although the calendar would count other ones by now.
func TestChange_theNoteLeavesTheDays(t *testing.T) {
	s := newSchool(t)
	a := s.mustReport(reto, s.mael, days(date(2026, 11, 26), date(2026, 11, 27), whole))
	s.exec(bridge)
	facts, note := len(s.facts), "Zahnarzt"
	res, err := s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: a.Id, Version: 1, Note: &note})
	if err != nil || len(res.Absences) != 1 || res.Absences[0].LastDay.Day != 27 || res.Absences[0].Note != note || res.Absences[0].Version != 2 || len(s.facts) != facts {
		t.Errorf("the note: %v, %v", res, err)
	}
}

// A holiday that moves: a day inside a reported absence becomes a school day or stops being one. The features learn it, nobody gets a notice.
func TestCalendarChanged(t *testing.T) {
	s := newSchool(t)
	s.mustReport(reto, s.mael, days(date(2026, 11, 17), date(2026, 11, 27), whole))
	notices, facts := s.notices(), len(s.facts)
	follow := func(c settings.CalendarChange) {
		t.Helper()
		if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error { return s.svc.CalendarChanged(context.Background(), tx, c, s.clock.Now()) }); err != nil {
			t.Fatal(err)
		}
	}
	follow(settings.CalendarChange{Opened: []time.Time{day(2026, 11, 20)}, Closed: []time.Time{day(2026, 11, 19), day(2026, 12, 1)}})
	f := s.lastFact()
	if len(s.facts) != facts+1 || f.StudentID != s.mael || len(f.Days) != 2 || f.Days[0].Before != presence.Whole || f.Days[0].After != presence.None ||
		f.Days[1].Before != presence.None || f.Days[1].After != presence.Whole {
		t.Errorf("the fact: %+v", s.facts)
	}
	if len(s.together) != 1 || !slices.Equal(s.together[0], []string{s.mael}) {
		t.Errorf("locked before: %v", s.together)
	}
	follow(settings.CalendarChange{Closed: []time.Time{day(2026, 12, 1)}})
	if len(s.facts) != facts+1 || s.notices() != notices || len(s.together) != 1 {
		t.Error("a day outside every absence told somebody")
	}
}

// The whole way (ADR-24, UJ-03.S1): the composition root starts the absences and another feature, a guardian reports, and the handler of the
// other feature gets the fact in the same transaction.
func TestFeature_theFactReachesAnotherFeature(t *testing.T) {
	s := newSchool(t)
	var got []presence.AbsenceChanged
	inside := ""
	lunch := feature.Feature{Name: "lunch", Register: func(r *feature.Registrar) error {
		r.OnFact(presence.FactAbsenceChanged, func(ctx context.Context, tx pgx.Tx, f feature.Fact) error {
			got = append(got, f.(presence.AbsenceChanged))
			return tx.QueryRow(ctx, `SELECT count(*)::text FROM absences`).Scan(&inside)
		})
		return nil
	}}
	reg, err := feature.New([]feature.Feature{absences.Feature(), lunch}, []string{absences.Name, "lunch"})
	if err != nil {
		t.Fatal(err)
	}
	services, usages := registrar{}, &settings.Usages{}
	deps := feature.Deps{Pool: s.pool, Clock: s.clock, Log: quiet(), Overrides: override.NewRegistry(), Presence: s.hooks, Usages: usages}
	if err := reg.Start(deps, services, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	svc := services[absencesv1.AbsenceService_ServiceDesc.ServiceName].(absencesv1.AbsenceServiceServer)
	if _, err := svc.ReportAbsence(s.as(reto), &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.mael, CategoryId: s.category("ILLNESS"),
		Days: days(date(2026, 11, 18), date(2026, 11, 18), pm)}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].StudentID != s.mael || len(got[0].Days) != 1 || got[0].Days[0].After != (presence.Halves{Afternoon: true}) || inside != "1" {
		t.Errorf("the handler got %+v with %s rows", got, inside)
	}
	// The calendar reaches the feature on the same way.
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return usages.CalendarChanged(context.Background(), tx, settings.CalendarChange{Closed: []time.Time{day(2026, 11, 18)}}, s.clock.Now())
	}); err != nil || len(got) != 2 {
		t.Errorf("a new holiday: %+v, %v", got, err)
	}
	// Without the hooks nothing would follow from a report, so the installation does not start.
	reg, err = feature.New([]feature.Feature{absences.Feature()}, []string{absences.Name})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Start(feature.Deps{Presence: s.hooks}, registrar{}, jobs.NewRunner(nil, nil, nil)); err == nil {
		t.Error("the feature starts without the requests of the office")
	}
	if text := s.text(absences.KindReported, i18n.ItCH); text != "È stata segnalata l'assenza di Mael: Me 18.11.2026, pomeriggio." {
		t.Errorf("Sandra reads %q", text)
	}
}
