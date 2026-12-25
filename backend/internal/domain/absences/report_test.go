package absences_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UJ-03.S73, E6: over a weekend and Whit Monday only the school days count; the cascade gets exactly these; the other guardian learns the
// days, never why.
func TestReport_overAWeekendAndAHoliday(t *testing.T) {
	s := newSchool(t)
	s.clock.Set(at(2027, 5, 13, 18, 0))
	span := days(date(2027, 5, 14), date(2027, 5, 18), whole)
	pre, err := s.preview(reto, s.mael, span)
	if err != nil || len(pre.Days) != 2 || pre.Days[0].Day != 14 || pre.Days[1].Day != 18 || len(pre.PastDays) != 0 || strings.Join(pre.Informed, ",") != "Sandra Wyss" || pre.WithSchool {
		t.Fatalf("the preview: %v, %v", pre, err)
	}
	res, err := s.report(reto, s.mael, span, "38.8 °C Fieber", false)
	if err != nil || res.Absence.GetState() != absencesv1.AbsenceState_ABSENCE_STATE_ACTIVE || !res.Absence.Changeable {
		t.Fatalf("the report: %v, %v", res, err)
	}
	f := s.lastFact()
	if f.StudentID != s.mael || len(f.Days) != 2 || f.Days[0].After != presence.Whole || f.Days[0].Before != presence.None || f.Days[1].Day.Day() != 18 {
		t.Errorf("the fact: %+v", f)
	}
	if who := s.told(absences.KindReported); who != "Sandra" {
		t.Errorf("told: %q", who)
	}
	if spans(res.Reported) != "14–18" {
		t.Errorf("what the page says: %v", res.Reported)
	}
	if text := s.text(absences.KindReported, i18n.DeCH); text != "Mael ist abgemeldet: Fr 14.05.2027 bis Di 18.05.2027." {
		t.Errorf("Sandra reads %q", text)
	}
	s.secret("Fieber", "ILLNESS", s.category("ILLNESS"))

	// Sandra sees the absence and who reported it, not why; Reto sees all of it.
	if a := s.family(sandra).Absences; len(a) != 1 || a[0].Category != nil || a[0].Note != "" || a[0].ReportedBy != "Reto Wyss" || !a[0].Changeable {
		t.Errorf("Sandra's page: %v", a)
	}
	if a := s.family(reto).Absences; len(a) != 1 || a[0].Category.GetBuiltin() != "ILLNESS" || a[0].Note != "38.8 °C Fieber" {
		t.Errorf("Reto's page: %v", a)
	}
	// Sandra reports Monday to Wednesday: only Wednesday is new; the same again is nothing.
	if res, err = s.report(sandra, s.mael, days(date(2027, 5, 17), date(2027, 5, 19), whole), "", false); err != nil || res.Absence == nil {
		t.Fatalf("an overlapping report: %v, %v", res, err)
	}
	if f = s.lastFact(); len(f.Days) != 1 || f.Days[0].Day.Day() != 19 || spans(res.Reported) != "19–19" {
		t.Errorf("the second fact: %+v, the page: %v", f, res.Reported)
	}
	if text := s.text(absences.KindReported, i18n.DeCH); text != "Mael ist abgemeldet: Mi 19.05.2027." {
		t.Errorf("Reto reads %q", text)
	}
	facts, notices := len(s.facts), s.notices()
	if res, err = s.report(sandra, s.mael, days(date(2027, 5, 18), date(2027, 5, 18), am), "", false); err != nil || !res.Already || res.Absence != nil {
		t.Errorf("reported already: %v, %v", res, err)
	}
	if len(s.facts) != facts || s.notices() != notices {
		t.Error("a report of what is reported already told somebody")
	}
	if pre, err = s.preview(reto, s.mael, days(date(2027, 5, 18), date(2027, 5, 20), whole)); err != nil || len(pre.ReportedDays) != 2 || len(pre.Days) != 1 {
		t.Errorf("the preview after both: %v, %v", pre, err)
	}
	// One absence withdrawn, the other one still covers Tuesday: only Friday comes back.
	mine := s.one(`SELECT absence_id::text FROM absences WHERE first_day = '2027-05-14'`)
	left, err := s.cancel(reto, mine, 1, "")
	if err != nil || spans(left.Freed) != "14–14" || spans(left.StillAbsent) != "18–18" {
		t.Fatalf("one of two withdrawn: %v, %v", left, err)
	}
	if f = s.lastFact(); len(f.Days) != 1 || f.Days[0].Day.Day() != 14 || f.Days[0].After != presence.None {
		t.Errorf("after one of two is withdrawn: %+v", f)
	}
	if text := s.text(absences.KindWithdrawn, i18n.DeCH); text != "Mael wird wieder erwartet: Fr 14.05.2027. Weiterhin abgemeldet: Di 18.05.2027." {
		t.Errorf("Sandra reads %q", text)
	}
}

func TestReport_refused(t *testing.T) {
	s := newSchool(t)
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid
		AND guardian_id = (SELECT guardian_id FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2)`, s.mael, reto)
	today := days(date(2026, 11, 17), date(2026, 11, 17), whole)
	for _, c := range []struct {
		what, who, student string
		days               *absencesv1.AbsenceDays
		code               codes.Code
		message            string
	}{
		{"an info-only guardian", reto, s.mael, today, codes.PermissionDenied, "student"},
		{"another family", mirjam, s.mael, today, codes.PermissionDenied, "student"},
		{"a child that does not exist", mirjam, key(), today, codes.PermissionDenied, "student"},
		{"the coach", lukas, s.leo, today, codes.PermissionDenied, "student"},
		{"the secretary", andrea, s.leo, today, codes.PermissionDenied, "student"},
		{"no ID", mirjam, "x", today, codes.InvalidArgument, "student_id"},
		{"no first day", mirjam, s.leo, days(nil, date(2026, 11, 17), whole), codes.InvalidArgument, "first_day"},
		{"the last day before the first", mirjam, s.leo, days(date(2026, 11, 18), date(2026, 11, 17), whole), codes.InvalidArgument, "last_day"},
		{"two years", mirjam, s.leo, days(date(2026, 11, 18), date(2028, 11, 17), whole), codes.InvalidArgument, "last_day"},
		{"no part of the day", mirjam, s.leo, days(date(2026, 11, 17), date(2026, 11, 17), 0), codes.InvalidArgument, "half"},
		{"a weekend", mirjam, s.leo, days(date(2026, 11, 21), date(2026, 11, 22), whole), codes.FailedPrecondition, "no_school_day"},
		{"the summer after the year", mirjam, s.leo, days(date(2027, 7, 12), date(2027, 7, 16), whole), codes.FailedPrecondition, "no_school_day"},
	} {
		_, err := s.report(c.who, c.student, c.days, "", false)
		want(t, c.what, err, c.code, c.message)
	}
	_, err := s.report(mirjam, s.leo, today, strings.Repeat("x", 501), false)
	want(t, "a long note", err, codes.InvalidArgument, "note")
	for _, id := range []string{"x", key()} {
		_, err := s.svc.ReportAbsence(s.as(mirjam), &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.leo, Days: today, CategoryId: id})
		want(t, "the category "+id, err, codes.InvalidArgument, "category")
	}
	if n := s.one(`SELECT ((SELECT count(*) FROM absences) + (SELECT count(*) FROM notifications) + (SELECT count(*) FROM override_requests))::text`); n != "0" || len(s.facts) != 0 {
		t.Errorf("%s rows after the refusals", n)
	}
	_, err = s.preview(reto, s.mael, today)
	want(t, "the preview of an info-only guardian", err, codes.PermissionDenied, "student")
	_, err = s.preview(mirjam, s.leo, nil)
	want(t, "a preview without days", err, codes.InvalidArgument, "first_day")
	if f := s.family(reto); len(f.Children) != 0 || len(f.Absences) != 0 {
		t.Errorf("the page of an info-only guardian: %v", f)
	}
}

// UJ-03.E8: days that are over become a request to the secretary; the days from today on count at once; only the confirmation cascades.
func TestReport_daysThatAreOver(t *testing.T) {
	s := newSchool(t)
	span := days(date(2026, 11, 16), date(2026, 11, 18), whole) // Monday to Wednesday, it is Tuesday
	res, err := s.report(mirjam, s.leo, span, "Bauchweh", false)
	if err != nil || len(res.Warnings) != 1 || res.Warnings[0] != "PAST_DATE" || res.Absence != nil || s.one(`SELECT count(*)::text FROM absences`) != "0" {
		t.Fatalf("the warning: %v, %v", res, err)
	}
	if pre, err := s.preview(mirjam, s.leo, span); err != nil || len(pre.PastDays) != 1 || len(pre.Days) != 2 {
		t.Errorf("the preview: %v, %v", pre, err)
	}
	if res, err = s.report(mirjam, s.leo, span, "Bauchweh", true); err != nil || res.Absence.GetFirstDay().GetDay() != 17 || res.Request.GetState() != absencesv1.AbsenceState_ABSENCE_STATE_REQUESTED || res.Request.LastDay.Day != 16 {
		t.Fatalf("both parts: %v, %v", res, err)
	}
	if f := s.lastFact(); len(s.facts) != 1 || len(f.Days) != 2 || f.Days[0].Day.Day() != 17 {
		t.Errorf("the cascade before the decision: %+v", s.facts)
	}
	if who := s.told(absences.KindRequested); who != "Andrea" {
		t.Errorf("told of the request: %q", who)
	}
	// The same report again waits once, and the page says that these days wait before she sends them.
	if pre, err := s.preview(mirjam, s.leo, days(date(2026, 11, 16), date(2026, 11, 16), whole)); err != nil || len(pre.WaitingDays) != 1 || len(pre.PastDays) != 0 {
		t.Errorf("the preview of days that wait: %v, %v", pre, err)
	}
	if again, err := s.report(mirjam, s.leo, days(date(2026, 11, 16), date(2026, 11, 16), whole), "Bauchweh", true); err != nil || again.Request.GetRequestId() != res.Request.RequestId || s.one(`SELECT count(*)::text FROM override_requests`) != "1" {
		t.Errorf("asked twice: %v, %v", again, err)
	}
	if r := s.open(andrea); len(r) != 1 || r[0].Subject != "2026-11-16|2026-11-16|DAY" || strings.Join(r[0].Facts, "|") != "ILLNESS||Bauchweh||" ||
		r[0].OwnerRole != corev1.OwnerRole_OWNER_ROLE_OFFICE || strings.Join(r[0].OwnerNames, ",") != "Andrea Brunner" || !r[0].Decidable {
		t.Fatalf("what Andrea reads: %v", r)
	}
	if r := s.open(lukas); len(r) != 0 {
		t.Errorf("the coach reads the request: %v", r)
	}
	s.decide(andrea, true, "Mit der Klassenlehrperson geklärt")
	if f := s.lastFact(); len(s.facts) != 2 || len(f.Days) != 1 || f.Days[0].Day.Day() != 16 {
		t.Errorf("the cascade of the confirmation: %+v", s.facts)
	}
	if text := s.text(absences.KindDecided, i18n.DeCH); s.told(absences.KindDecided) != "Mirjam" || !strings.Contains(text, "bestätigt: Mo 16.11.2026. Begründung: «Mit der Klassenlehrperson geklärt»") {
		t.Errorf("Mirjam reads %q", text)
	}
	confirmed := absencesv1.AbsenceState_ABSENCE_STATE_CONFIRMED
	if a := s.family(mirjam).Absences; len(a) != 2 || a[0].State != confirmed && a[1].State != confirmed {
		t.Errorf("Mirjam's page: %v", a)
	}
	if got := s.one(`SELECT after_value || ' ' || reason || ' ' || override FROM admin_audit_log WHERE action = 'ABSENCE_CONFIRMED'`); got != "2026-11-16|2026-11-16|DAY Mit der Klassenlehrperson geklärt true" {
		t.Errorf("the audit row: %q", got)
	}
	// The school knows it since the confirmation, not since the report.
	monday := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	reg := &presence.Hooks{}
	reg.AddSource(absences.Source())
	if d, err := reg.On(context.Background(), s.pool, monday, []string{s.leo}); err != nil || d[s.leo].Morning.Why != presence.Absent || !d[s.leo].Morning.Since.Equal(s.clock.Now()) {
		t.Errorf("what core knows of Monday: %+v, %v", d, err)
	}
	// Another day is declined: nothing cascades, and the page says so.
	s.clock.Set(at(2026, 11, 17, 9, 0))
	if _, err = s.report(mirjam, s.leo, days(date(2026, 11, 13), date(2026, 11, 13), pm), "", true); err != nil {
		t.Fatal(err)
	}
	s.decide(karin, false, "Leo war im Unterricht")
	if a := s.family(mirjam).Absences; len(s.facts) != 2 || a[0].State != absencesv1.AbsenceState_ABSENCE_STATE_DECLINED || a[0].DecisionReason != "Leo war im Unterricht" || a[0].DecidedBy != "Karin Tobler" || a[0].Half != pm {
		t.Errorf("after the refusal: %v", a)
	}
	s.secret("Bauchweh")
	// Without a secretary the school admin owns the rule.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE email = $1`, andrea)
	if _, err = s.report(mirjam, s.leo, days(date(2026, 11, 12), date(2026, 11, 12), whole), "", true); err != nil || strings.Join(s.open(karin)[0].OwnerNames, ",") != "Karin Tobler" {
		t.Errorf("without a secretary: %v", err)
	}
}

// REQ-CUST-SAFE-012, UJ-09.E56: what a guardian reports whom a pickup restriction names waits for the office. She reads no effect, no reason
// and no decision; the other guardian hears of it only once it is confirmed.
func TestReport_ofARestrictedGuardian(t *testing.T) {
	s := newSchool(t)
	s.mustReport(sandra, s.mael, days(date(2026, 11, 19), date(2026, 11, 19), whole))
	own := s.mustReport(reto, s.mael, days(date(2026, 11, 20), date(2026, 11, 20), whole))
	s.restrict(reto)
	s.exec(`DELETE FROM notifications`)
	s.exec(`DELETE FROM domain_events`)
	s.facts = nil
	s.hooks.AddSource(absences.Source())
	span := days(date(2026, 11, 17), date(2026, 11, 19), whole)
	pre, err := s.preview(reto, s.mael, span)
	if err != nil || !proto.Equal(pre, &absencesv1.PreviewAbsenceResponse{WithSchool: true}) {
		t.Fatalf("the preview: %v, %v", pre, err)
	}
	with, sent := absencesv1.AbsenceState_ABSENCE_STATE_WITH_SCHOOL, absencesv1.AbsenceState_ABSENCE_STATE_SENT
	res, err := s.report(reto, s.mael, span, "", false)
	if err != nil || res.Absence != nil || res.Already || res.Request.GetState() != with {
		t.Fatalf("the report: %v, %v", res, err)
	}
	if len(s.facts) != 0 || s.told(absences.KindReported) != "" || s.told(absences.KindRestrictedReported) != "Andrea,Karin" {
		t.Errorf("before the call: %d facts, told %q and %q", len(s.facts), s.told(absences.KindReported), s.told(absences.KindRestrictedReported))
	}
	if d, err := s.hooks.On(context.Background(), s.pool, time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), []string{s.mael}); err != nil || !d[s.mael].Morning.Expected() {
		t.Errorf("Mael is not expected before the call: %+v, %v", d, err)
	}
	// His page holds his two reports, the earlier one as he sent it, and not what Sandra reported.
	page := s.family(reto)
	if len(page.Children) != 1 || len(page.Absences) != 2 || page.Absences[0].State != sent || page.Absences[1].State != with || page.Absences[0].Changeable {
		t.Errorf("Reto's page: %v", page)
	}
	if r := s.open(andrea); len(r) != 1 || r[0].Warnings[0] != absences.WarnRestricted {
		t.Errorf("what Andrea reads: %v", r)
	}
	s.decide(andrea, true, "Gesprochen mit Sandra Wyss")
	if f := s.lastFact(); len(f.Days) != 2 || s.told(absences.KindReported) != "Sandra" {
		t.Errorf("after the call: %+v, told %q", f, s.told(absences.KindReported))
	}
	// His page is the same as before; no notice and no event reached him after his own report.
	if again := s.family(reto); len(again.Absences) != 2 || again.Absences[1].State != with || again.Absences[1].DecidedBy+again.Absences[1].DecisionReason != "" {
		t.Errorf("Reto's page after the decision: %v", again.Absences)
	}
	user := s.one(`SELECT user_id::text FROM users WHERE email = $1`, reto)
	if n := s.one(`SELECT count(*)::text FROM notifications WHERE user_id = $1::uuid`, user); n != "0" {
		t.Errorf("Reto has %s notices", n)
	}
	if n := s.one(`SELECT count(*)::text FROM domain_events WHERE 'user:' || $1 = ANY(scopes)`, user); n != "1" {
		t.Errorf("%s events reached Reto, want the one of his own report", n)
	}
	_, err = s.cancel(reto, own.Id, 1, "")
	want(t, "Reto withdraws his own earlier report", err, codes.FailedPrecondition, "with_school")
	// Without another guardian with custody there is nobody to call: only the school admin decides.
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2)`, s.mael, sandra)
	if res, err = s.report(reto, s.mael, days(date(2026, 11, 24), date(2026, 11, 24), whole), "", false); err != nil || len(s.open(andrea)) != 0 || len(s.open(karin)) != 1 {
		t.Errorf("without another guardian: %v, %v, %v", res, err, s.open(andrea))
	}
}

// Mael does not come on Thursdays from next week on, and Reto must not learn it from the form: it opens on the next day of the school, lists no days
// and takes a report about such a day like any other. The office reads that Mael has no lessons then and closes the report; nothing changes.
func TestReport_ofARestrictedGuardianAboutADayWithoutLessons(t *testing.T) {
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
	s.clock.Set(at(2026, 11, 18, 21, 0))
	s.restrict(reto)
	for who, next := range map[string]int32{reto: 19, sandra: 20} {
		if c := s.family(who).Children[0]; c.NextDay.GetDay() != next {
			t.Errorf("%s: the form opens on %v, want the %dth", who, c.NextDay, next)
		}
	}
	for _, x := range []struct {
		span *absencesv1.AbsenceDays
		free string
	}{
		{days(date(2026, 11, 19), date(2026, 11, 19), whole), "2026-11-19|2026-11-19|DAY"},
		{days(date(2026, 11, 25), date(2026, 11, 26), pm), "2026-11-25|2026-11-26|PM"},
		{days(date(2026, 11, 24), date(2026, 11, 24), whole), ""},
		{days(date(2026, 11, 24), date(2026, 11, 27), whole), "2026-11-26|2026-11-26|DAY"},
	} {
		if pre, err := s.preview(reto, s.mael, x.span); err != nil || !proto.Equal(pre, &absencesv1.PreviewAbsenceResponse{WithSchool: true}) {
			t.Errorf("the preview of %v: %v, %v", x.span, pre, err)
		}
		res, err := s.report(reto, s.mael, x.span, "", false)
		if err != nil || res.Request.GetState() != absencesv1.AbsenceState_ABSENCE_STATE_WITH_SCHOOL {
			t.Fatalf("the report of %v: %v, %v", x.span, res, err)
		}
		if r := s.open(andrea); len(r) != 1 || r[0].Facts[4] != x.free {
			t.Errorf("the office reads of %v: %v", x.span, r)
		}
		s.facts = nil
		s.decide(andrea, true, "Gesprochen mit Sandra Wyss")
		if comes := x.free != "2026-11-19|2026-11-19|DAY" && x.free != "2026-11-25|2026-11-26|PM"; (len(s.facts) > 0) != comes {
			t.Errorf("confirmed %v: %+v", x.span, s.facts)
		}
	}
	// Days on which nobody has school are refused, for him as for everyone.
	_, err := s.report(reto, s.mael, days(date(2026, 11, 21), date(2026, 11, 22), whole), "", false)
	want(t, "a weekend", err, codes.FailedPrecondition, "no_school_day")
}

// Two guardians report the same day in the same moment: one absence, one notice, one cascade.
func TestReport_twoGuardiansAtOnce(t *testing.T) {
	s := newSchool(t)
	facts := make(chan feature.Fact, 2)
	svc := absences.NewService(command.Runner{Feature: absences.Name, Pool: s.pool, Clock: s.clock, Log: quiet()}, absences.Options{Publish: func(_ context.Context, _ pgx.Tx, f feature.Fact) error {
		facts <- f
		return nil
	}})
	type answer struct {
		res *absencesv1.ReportAbsenceResponse
		err error
	}
	answers, category := make(chan answer, 2), s.category("ILLNESS")
	for _, ctx := range []context.Context{s.as(reto), s.as(sandra)} {
		go func() {
			res, err := svc.ReportAbsence(ctx, &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.mael, CategoryId: category, Days: days(date(2026, 11, 18), date(2026, 11, 18), whole)})
			answers <- answer{res, err}
		}()
	}
	saved, already := 0, 0
	for range 2 {
		a := <-answers
		if a.err != nil {
			t.Fatal(a.err)
		}
		if a.res.Absence != nil {
			saved++
		}
		if a.res.Already {
			already++
		}
	}
	if saved != 1 || already != 1 || len(facts) != 1 || s.notices() != "1" {
		t.Errorf("%d saved, %d already, %d facts, %s notices", saved, already, len(facts), s.notices())
	}
}

// On the first day of school the classes of the new year are not entered yet (REQ-CUST-GOV-072): Leo's mother reports him absent, the office finds it on the
// day, and a month later, when the year is settled without him, he is no child of the school any more. Who left within the year cannot be reported.
func TestReport_beforeTheNewClassesAreEntered(t *testing.T) {
	s := newSchool(t)
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-03-01') WHERE student_id = $1::uuid`, s.mael)
	s.clock.Set(at(2027, 8, 16, 7, 0))
	if c := s.family(mirjam).Children; len(c) != 2 || c[0].FirstName != "Leo" || c[0].NextDay.GetDay() != 16 {
		t.Fatalf("Mirjam's children: %v", c)
	}
	if c := s.family(reto).Children; len(c) != 0 {
		t.Errorf("Mael left in spring: %v", c)
	}
	s.mustReport(mirjam, s.leo, days(date(2027, 8, 16), date(2027, 8, 17), whole))
	list, err := s.svc.ListAbsences(s.as(andrea), &absencesv1.ListAbsencesRequest{})
	if err != nil || len(list.Absences) != 1 || list.Absences[0].StudentId != s.leo {
		t.Errorf("the office reads %v, %v", list, err)
	}
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-16,2028-07-08)', 6, class_id FROM classes WHERE name = 'Neu'`, s.mael)
	s.clock.Set(at(2027, 9, 14, 7, 0))
	if c := s.family(mirjam).Children; len(c) != 2 {
		t.Errorf("while the classes are entered: %v", c)
	}
	s.clock.Set(at(2027, 9, 15, 7, 0))
	if c := s.family(mirjam).Children; len(c) != 0 {
		t.Errorf("a month after school began: %v", c)
	}
}
