package absences_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-03.S73, E2: shortened at half past ten by the other guardian, then withdrawn; each change cascades the half-days that change.
func TestChange_shortenedAndWithdrawnToday(t *testing.T) {
	s := newSchool(t)
	a := s.mustReport(reto, s.mael, days(date(2026, 11, 17), date(2026, 11, 17), whole))
	s.clock.Set(at(2026, 11, 17, 10, 30))
	res, err := s.change(sandra, &absencesv1.ChangeAbsenceRequest{AbsenceId: a.Id, Version: 1, BackDay: date(2026, 11, 17), BackAfternoon: true})
	if err != nil || len(res.Absences) != 1 || res.Absences[0].Half != am || res.Absences[0].Version != 2 || res.Absences[0].Category != nil {
		t.Fatalf("well again for the afternoon: %v, %v", res, err)
	}
	if f := s.lastFact(); len(f.Days) != 1 || f.Days[0].Before != presence.Whole || f.Days[0].After != (presence.Halves{Morning: true}) {
		t.Errorf("the fact: %+v", f)
	}
	if spans(res.Freed) != "17–17pm" || spans(res.StillAbsent) != "" {
		t.Errorf("what the page says: %v", res)
	}
	if text := s.text(absences.KindWithdrawn, i18n.En); s.told(absences.KindWithdrawn) != "Reto" || text != "Mael is expected again: Tue 17.11.2026, afternoon. Still reported absent: Tue 17.11.2026, morning." {
		t.Errorf("Reto reads %q", text)
	}
	_, err = s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: a.Id, Version: 1, BackDay: date(2026, 11, 17)})
	want(t, "an old form", err, codes.Aborted, "stale")
	if left, err := s.cancel(reto, a.Id, 2, ""); err != nil || len(left.Absences) != 0 {
		t.Fatalf("withdrawn: %v, %v", left, err)
	}
	if f := s.lastFact(); f.Days[0].After != presence.None || s.told(absences.KindWithdrawn) != "Reto,Sandra" ||
		s.text(absences.KindWithdrawn, i18n.FrCH) != "Mael est de nouveau attendu·e : Ma 17.11.2026, matin." {
		t.Errorf("the withdrawal: %+v, %q", f, s.text(absences.KindWithdrawn, i18n.FrCH))
	}
	_, err = s.cancel(reto, a.Id, 3, "")
	want(t, "withdrawn twice", err, codes.NotFound, "absence")
}

// In the middle of a week: two stretches are left, the days that are over belong to the office, which gives a reason.
func TestChange_inTheMiddleOfAWeek(t *testing.T) {
	s := newSchool(t)
	s.clock.Set(at(2026, 11, 22, 18, 0))
	week := s.mustReport(reto, s.mael, days(date(2026, 11, 23), date(2026, 11, 27), whole))
	s.clock.Set(at(2026, 11, 25, 9, 0))
	res, err := s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: week.Id, Version: 1, BackDay: date(2026, 11, 25), BackAfternoon: true})
	if err != nil || len(res.Absences) != 2 || res.Absences[0].LastDay.Day != 24 || res.Absences[1].Half != am || res.Absences[1].FirstDay.Day != 25 || res.Absences[1].Category == nil {
		t.Fatalf("back on Wednesday afternoon: %v, %v", res, err)
	}
	if f := s.lastFact(); len(f.Days) != 3 || f.Days[0].After != (presence.Halves{Morning: true}) || f.Days[2].After != presence.None {
		t.Errorf("the fact: %+v", f)
	}
	for _, c := range []struct {
		what, who string
		req       *absencesv1.ChangeAbsenceRequest
		code      codes.Code
		message   string
	}{
		{"a day that is over", reto, &absencesv1.ChangeAbsenceRequest{BackDay: date(2026, 11, 24)}, codes.FailedPrecondition, "day_past"},
		{"a day outside", reto, &absencesv1.ChangeAbsenceRequest{BackDay: date(2026, 11, 30)}, codes.InvalidArgument, "back_day"},
		{"the other guardian's reason", sandra, &absencesv1.ChangeAbsenceRequest{CategoryId: s.category("FAMILY")}, codes.PermissionDenied, "report"},
		{"an unknown category", reto, &absencesv1.ChangeAbsenceRequest{CategoryId: key()}, codes.InvalidArgument, "category"},
	} {
		c.req.AbsenceId, c.req.Version = week.Id, 2
		_, err := s.change(c.who, c.req)
		want(t, c.what, err, c.code, c.message)
	}
	_, err = s.cancel(reto, week.Id, 2, "")
	want(t, "withdrawing days that are over", err, codes.FailedPrecondition, "day_past")
	res, err = s.change(andrea, &absencesv1.ChangeAbsenceRequest{AbsenceId: week.Id, Version: 2, BackDay: date(2026, 11, 24)})
	if err != nil || len(res.Warnings) != 1 || len(res.Absences) != 0 {
		t.Fatalf("the office without a reason: %v, %v", res, err)
	}
	res, err = s.change(andrea, &absencesv1.ChangeAbsenceRequest{AbsenceId: week.Id, Version: 2, BackDay: date(2026, 11, 24), OverrideReason: "Mael war da"})
	if err != nil || len(res.Absences) != 1 || res.Absences[0].LastDay.Day != 23 || spans(res.Freed) != "24–24" {
		t.Fatalf("the office with a reason: %v, %v", res, err)
	}
	if got := s.one(`SELECT before_value || ' > ' || after_value || ' ' || reason FROM admin_audit_log WHERE action = 'ABSENCE_CHANGED'`); got != "2026-11-23|2026-11-24|DAY > 2026-11-23|2026-11-23|DAY Mael war da" {
		t.Errorf("the audit row: %q", got)
	}
	if left, err := s.cancel(karin, week.Id, 3, "Verwechslung"); err != nil || len(left.Absences) != 0 {
		t.Errorf("all of it, by the office: %v, %v", left, err)
	}
	// Cut on a Monday: what is left ends on the Friday before, not on Sunday.
	over := s.mustReport(reto, s.mael, days(date(2026, 12, 11), date(2026, 12, 14), whole))
	if res, err = s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: over.Id, Version: 1, BackDay: date(2026, 12, 14)}); err != nil || len(res.Absences) != 1 || res.Absences[0].LastDay.Day != 11 {
		t.Errorf("until Friday: %v, %v", res, err)
	}
	// Mornings only: the last one shortens the stretch, no second row.
	mornings := s.mustReport(reto, s.mael, days(date(2026, 11, 30), date(2026, 12, 4), am))
	if res, err = s.change(reto, &absencesv1.ChangeAbsenceRequest{AbsenceId: mornings.Id, Version: 1, BackDay: date(2026, 12, 2), BackAfternoon: true}); err != nil || len(res.Absences) != 1 || res.Absences[0].LastDay.Day != 2 {
		t.Errorf("mornings until Wednesday: %v, %v", res, err)
	}
}

// The category and the note alone tell nobody; whoever has no right learns nothing from an ID.
func TestChange_theNoteAndTheRights(t *testing.T) {
	s := newSchool(t)
	leo := s.mustReport(mirjam, s.leo, days(date(2026, 11, 26), date(2026, 11, 26), pm))
	facts, notices, note := len(s.facts), s.notices(), "Zahnarzt um zwei"
	res, err := s.change(mirjam, &absencesv1.ChangeAbsenceRequest{AbsenceId: leo.Id, Version: 1, CategoryId: s.category("APPOINTMENT"), Note: &note})
	if err != nil || res.Absences[0].Note != note || res.Absences[0].Category.Builtin != "APPOINTMENT" {
		t.Errorf("the note: %v, %v", res, err)
	}
	if len(s.facts) != facts || s.notices() != notices {
		t.Error("a new note told somebody")
	}
	for _, who := range []string{lukas, reto} {
		for _, id := range []string{leo.Id, key()} {
			_, err = s.change(who, &absencesv1.ChangeAbsenceRequest{AbsenceId: id, Version: 2})
			want(t, who+" changes", err, codes.PermissionDenied, "student")
			_, err = s.cancel(who, id, 2, "")
			want(t, who+" withdraws", err, codes.PermissionDenied, "student")
		}
	}
	_, err = s.cancel(mirjam, "x", 1, "")
	want(t, "no ID", err, codes.InvalidArgument, "absence_id")
	_, err = s.cancel(andrea, key(), 1, "")
	want(t, "an unknown one, for the office", err, codes.NotFound, "absence")
	long := strings.Repeat("x", 501)
	_, err = s.cancel(andrea, leo.Id, 2, long)
	want(t, "a long reason", err, codes.InvalidArgument, "override_reason")
	_, err = s.change(andrea, &absencesv1.ChangeAbsenceRequest{AbsenceId: leo.Id, Version: 2, OverrideReason: long})
	want(t, "a long reason of a change", err, codes.InvalidArgument, "override_reason")
	_, err = s.change(mirjam, &absencesv1.ChangeAbsenceRequest{AbsenceId: leo.Id, Version: 2, Note: &long})
	want(t, "a long new note", err, codes.InvalidArgument, "note")
	s.secret("Zahnarzt")
}

// UJ-03.E15: every teacher and the office read the day with category and note, a class narrows it, and whoever has left is not listed.
func TestList_ofADay(t *testing.T) {
	s := newSchool(t)
	if res, err := s.report(mirjam, s.leo, days(date(2026, 11, 17), date(2026, 11, 19), whole), "38.8 °C Fieber", false); err != nil || res.Absence == nil {
		t.Fatal(err)
	}
	s.mustReport(reto, s.mael, days(date(2026, 11, 18), date(2026, 11, 18), am))
	notices := s.notices()
	today := s.list("simon.hunziker@example.ch", nil)
	if len(today.Absences) != 1 || today.Absences[0].Note != "38.8 °C Fieber" || today.Absences[0].Category.Builtin != "ILLNESS" || today.Absences[0].Changeable || today.Absences[0].ClassName == "" || today.Day.Day != 17 {
		t.Fatalf("Simon's list: %v", today)
	}
	if wed := s.list(andrea, date(2026, 11, 18)); len(wed.Absences) != 2 || !wed.Absences[0].Changeable || wed.Absences[1].Half != am {
		t.Errorf("Wednesday: %v", wed)
	}
	if s.notices() != notices {
		t.Error("reading told somebody")
	}
	for _, c := range today.Classes {
		res, err := s.svc.ListAbsences(s.as(andrea), &absencesv1.ListAbsencesRequest{ClassId: c.Id})
		if err != nil || (len(res.Absences) == 1) != (c.Name == today.Absences[0].ClassName) {
			t.Errorf("the class %s: %v, %v", c.Name, res, err)
		}
	}
	if sat := s.list(lukas, date(2026, 11, 21)); !sat.NoSchool || len(sat.Absences) != 0 {
		t.Errorf("a Saturday: %v", sat)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-19') WHERE student_id = $1::uuid`, s.leo)
	if thu := s.list(lukas, date(2026, 11, 19)); len(thu.Absences) != 0 {
		t.Errorf("after Leo has left: %v", thu)
	}
	_, err := s.svc.ListAbsences(s.as(lukas), &absencesv1.ListAbsencesRequest{ClassId: "x"})
	want(t, "no class", err, codes.InvalidArgument, "class_id")
	_, err = s.svc.ListAbsences(s.as(lukas), &absencesv1.ListAbsencesRequest{Day: &commonv1.LocalDate{}})
	want(t, "no day", err, codes.InvalidArgument, "day")
}

// A child who does not attend the reported half-day is not absent: the list says what the day sheet says (core presence).
func TestList_onlyHalfDaysSheAttends(t *testing.T) {
	s := newSchool(t)
	s.mustReport(mirjam, s.leo, days(date(2026, 11, 17), date(2026, 11, 19), whole))
	s.mustReport(sandra, s.mael, days(date(2026, 11, 18), date(2026, 11, 18), am))
	s.hooks.AddSource(absences.Source())
	s.hooks.SetAttends(func(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
		return func(student string, d time.Time) presence.Halves {
			if d.Weekday() != time.Wednesday {
				return presence.Whole
			}
			if student == s.leo {
				return presence.None // his free day
			}
			return presence.Halves{Afternoon: true}
		}, nil
	})
	for d, want := range map[int]int{17: 1, 18: 0, 19: 1} {
		if got := s.list(lukas, date(2026, 11, d)); len(got.Absences) != want {
			t.Errorf("on the %dth: %v", d, got.Absences)
		}
	}
}

type effects struct{}

func (effects) AbsenceEffects(_ context.Context, _ presence.Querier, _ time.Time, p presence.AbsencePlan) ([]presence.Effect, error) {
	return []presence.Effect{{Title: "Mittagstisch", Text: string(p.Locale), Warning: p.Days[0].Day.Format(time.DateOnly)}}, nil
}

// A feature says what an absence does to it, in the reader's language; a handler that fails saves nothing (UJ-03.S1: one transaction).
func TestCascade_effectsAndAFailingHandler(t *testing.T) {
	s := newSchool(t)
	s.hooks.AddEffects(effects{})
	today := days(date(2026, 11, 17), date(2026, 11, 17), whole)
	if pre, err := s.preview(mirjam, s.leo, today); err != nil || len(pre.Effects) != 1 || pre.Effects[0].Text != "de-CH" || pre.Effects[0].Warning != "2026-11-17" {
		t.Errorf("the effects: %v, %v", pre, err)
	}
	svc := absences.NewService(command.Runner{Feature: absences.Name, Pool: s.pool, Clock: s.clock, Log: quiet()}, absences.Options{
		Publish: func(context.Context, pgx.Tx, feature.Fact) error { return errors.New("the lunch does not answer") }})
	_, err := svc.ReportAbsence(s.as(mirjam), &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.leo, Days: today, CategoryId: s.category("ILLNESS")})
	if status.Code(err) != codes.Internal || s.one(`SELECT ((SELECT count(*) FROM absences) + (SELECT count(*) FROM domain_events))::text`) != "0" {
		t.Errorf("a failing handler: %v", err)
	}
}

func TestEveryFailedStatementStopsTheCall(t *testing.T) {
	s := newSchool(t)
	pool, cut := testfx.Faulty(t, s.pool)
	s.wire(pool)
	state := `SELECT concat_ws('|', (SELECT string_agg(first_day || part || row_version || coalesce(cancelled_at::text, ''), ',' ORDER BY first_day, part) FROM absences), (SELECT count(*) FROM notifications),
		(SELECT count(*) FROM domain_events), (SELECT count(*) FROM admin_audit_log), (SELECT string_agg(status, ',' ORDER BY requested_at) FROM override_requests))`
	every := func(what string, do func() error) { t.Helper(); cut.EveryStatement(t, s.pool, what, state, do) }
	guardian, office, category := s.as(reto), s.as(andrea), s.category("ILLNESS")
	span := days(date(2026, 11, 16), date(2026, 11, 20), whole)
	every("PreviewAbsence", func() error {
		_, err := s.svc.PreviewAbsence(guardian, &absencesv1.PreviewAbsenceRequest{StudentId: s.mael, Days: span})
		return err
	})
	var saved *absencesv1.ReportAbsenceResponse
	every("ReportAbsence", func() (err error) {
		saved, err = s.svc.ReportAbsence(guardian, &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: s.mael, Days: span, CategoryId: category, SendRequest: true})
		return err
	})
	every("GetFamilyAbsences", func() error { _, err := s.svc.GetFamilyAbsences(guardian, nil); return err })
	every("ListAbsences", func() error { _, err := s.svc.ListAbsences(office, nil); return err })
	every("ChangeAbsence", func() error {
		_, err := s.svc.ChangeAbsence(office, &absencesv1.ChangeAbsenceRequest{IdempotencyKey: key(), AbsenceId: saved.Absence.Id, Version: 1, BackDay: date(2026, 11, 19), BackAfternoon: true})
		return err
	})
	every("CancelAbsence", func() error {
		_, err := s.svc.CancelAbsence(guardian, &absencesv1.CancelAbsenceRequest{IdempotencyKey: key(), AbsenceId: saved.Absence.Id, Version: 2})
		return err
	})
	waiting, err := s.report(reto, s.mael, days(date(2026, 11, 13), date(2026, 11, 13), whole), "", true)
	if err != nil {
		t.Fatal(err)
	}
	every("TakeBackReport", func() error {
		_, err := s.svc.TakeBackReport(guardian, &absencesv1.TakeBackReportRequest{IdempotencyKey: key(), RequestId: waiting.Request.RequestId})
		return err
	})
	// A hook of the settings, not an RPC: its error is the save's, which answers Internal.
	every("CalendarChanged", func() error {
		if err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
			return s.svc.CalendarChanged(context.Background(), tx, settings.CalendarChange{Closed: []time.Time{day(2026, 11, 18)}}, s.clock.Now())
		}); err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		return nil
	})
	every("the decision", func() error {
		_, err := s.requests.DecideOverrideRequest(office, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: saved.Request.RequestId, Approve: true, Reason: "x"})
		return err
	})
}

func TestWithoutASession(t *testing.T) {
	s := newSchool(t)
	nobody := context.Background()
	for name, call := range map[string]func() error{
		"GetFamilyAbsences": func() error { _, err := s.svc.GetFamilyAbsences(nobody, nil); return err },
		"PreviewAbsence":    func() error { _, err := s.svc.PreviewAbsence(nobody, nil); return err },
		"ReportAbsence":     func() error { _, err := s.svc.ReportAbsence(nobody, nil); return err },
		"ChangeAbsence":     func() error { _, err := s.svc.ChangeAbsence(nobody, nil); return err },
		"CancelAbsence":     func() error { _, err := s.svc.CancelAbsence(nobody, nil); return err },
		"TakeBackReport":    func() error { _, err := s.svc.TakeBackReport(nobody, nil); return err },
		"ListAbsences":      func() error { _, err := s.svc.ListAbsences(nobody, nil); return err },
	} {
		if status.Code(call()) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, call())
		}
	}
}

type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

// Enabled, the feature registers its service, its source and its requests; disabled, every RPC answers UNIMPLEMENTED and nobody is absent.
func TestFeature_enabledAndDisabled(t *testing.T) {
	s := newSchool(t)
	s.mustReport(mirjam, s.leo, days(date(2026, 11, 17), date(2026, 11, 17), whole))
	s.mustReport(sandra, s.mael, days(date(2026, 11, 17), date(2026, 11, 17), pm))
	name := absencesv1.AbsenceService_ServiceDesc.ServiceName
	for _, enabled := range [][]string{{absences.Name}, nil} {
		reg, err := feature.New([]feature.Feature{absences.Feature()}, enabled)
		if err != nil {
			t.Fatal(err)
		}
		got, hooks, on, onDuty := registrar{}, &presence.Hooks{}, len(enabled) > 0, &duty.Hooks{}
		if err := reg.Start(feature.Deps{Notices: notify.NewRegistry(), Topics: notify.NewTopics(), Overrides: override.NewRegistry(), Presence: hooks, Duty: onDuty}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
			t.Fatal(err)
		}
		if _, ok := got[name].(absencesv1.AbsenceServiceServer); ok != on || reg.Unimplemented("/"+name+"/ReportAbsence") == on {
			t.Errorf("enabled %v: %v", on, got)
		}
		if d, err := hooks.On(context.Background(), s.pool, time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), []string{s.leo}); err != nil || d[s.leo].Morning.Expected() == on {
			t.Errorf("enabled %v: Leo is %+v, %v", on, d, err)
		}
		// Who is at school today, for every emergency: without Leo, but with Mael, who is away for the afternoon only.
		here, err := onDuty.AtSchool(context.Background(), s.pool, time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC))
		if err != nil || slices.Contains(here, s.leo) == on || !slices.Contains(here, s.mael) {
			t.Errorf("enabled %v: at school are %v, %v", on, here, err)
		}
	}
}
