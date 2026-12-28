package schedules_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// epochs are the days on which an epoch starts, as the feature that keeps them would say.
type epochs struct {
	starts []time.Time
	err    error
}

func (e epochs) NextEpochStart(_ context.Context, _ halfdays.Querier, d time.Time) (time.Time, bool, error) {
	for _, s := range e.starts {
		if !s.Before(d) {
			return s, true, nil
		}
	}
	return time.Time{}, false, e.err
}

func (epochs) Epochs(context.Context, halfdays.Querier, time.Time, time.Time) ([]halfdays.Epoch, error) {
	return nil, nil
}

// UJ-02.S36, S37, S38 (Go): the rules of REQ-CUST-GOV-040, the mandatory half-days of the student's level, the notice period with its
// boundary day and the start of an epoch. Each warns, and an approval over any of them needs a reason.
func TestRules(t *testing.T) {
	s := newSite(t)
	mirjam, karin := s.as("Mirjam Keller"), s.as("Karin Tobler")
	leo := s.student("Leo", "Keller")
	level := s.text(`SELECT level_id::text FROM school_levels WHERE 5 BETWEEN grade_from AND grade_to`)
	name := s.text(`SELECT name FROM school_levels WHERE level_id = $1::uuid`, level)
	s.save(func(r *schedulesv1.SaveScheduleSettingsRequest) {
		r.NoticeDays = 28
		r.EpochStartOnly = true
		for _, l := range r.Levels {
			if l.LevelId == level {
				l.Mandatory = "0000000010" // Thursday afternoon
			}
		}
	})
	noThursday := "1111101000" // Thursday afternoon away, Friday morning added: six half-days
	// 28 days from the 5th of October: the 2nd of November is in time, the day before is not. No epochs are known.
	p := s.preview(mirjam, leo, leoPlus, date(2026, 11, 1))
	if warned(p) != "NOTICE" || p.Warnings[0].NoticeDays != 28 || iso(p.Warnings[0].Earliest) != "2026-11-02" {
		t.Errorf("a day too early: %+v", p.Warnings)
	}
	if p := s.preview(mirjam, leo, leoPlus, date(2026, 11, 2)); warned(p) != "" {
		t.Errorf("the first day in time: %+v", p.Warnings)
	}
	p = s.preview(mirjam, leo, noThursday, date(2026, 11, 2))
	if warned(p) != "MANDATORY_MISSING" || p.Warnings[0].Missing != "0000000010" || p.Warnings[0].LevelName != name {
		t.Errorf("the mandatory half-day: %+v", p.Warnings)
	}
	s.hooks.SetTerms(epochs{starts: []time.Time{time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)}})
	p = s.preview(mirjam, leo, leoPlus, date(2026, 11, 2))
	if warned(p) != "NOT_EPOCH_START" || iso(p.Warnings[0].Earliest) != "2027-01-11" {
		t.Errorf("not the start of an epoch: %+v", p.Warnings)
	}
	if p := s.preview(mirjam, leo, leoPlus, date(2027, 1, 11)); warned(p) != "" {
		t.Errorf("the start of an epoch: %+v", p.Warnings)
	}
	if p := s.preview(mirjam, leo, leoPlus, date(2027, 1, 12)); warned(p) != "" {
		t.Errorf("no later epoch is known: %+v", p.Warnings)
	}

	// The notice period counts from the day of the request, not of the decision.
	req := s.mustAsk(mirjam, leo, noThursday, date(2027, 1, 11))
	s.clock.Set(time.Date(2027, 1, 10, 9, 0, 0, 0, clock.Zurich))
	if got := warned(s.open(req.Id).Preview); got != "MANDATORY_MISSING" {
		t.Errorf("decided later: %s", got)
	}
	_, err := s.approve(karin, req.Id, s.open(req.Id).Preview.ScheduleVersion, "")
	want(t, err, codes.FailedPrecondition, "reason_required")
	s.mustApprove(req.Id, "Musikschule am Donnerstag")
	if got := s.text(`SELECT mandatory_mask::text || ' ' || override_reason FROM student_weekly_schedules WHERE student_id = $1::uuid AND lower(valid_period) = '2027-01-11'`, leo); got != "0000000010 Musikschule am Donnerstag" {
		t.Errorf("the row: %s", got)
	}
	// The exception stands: a later request that changes something else warns again and can still be sent.
	if p := s.preview(mirjam, leo, "1101101000", date(2027, 3, 1)); !strings.Contains(warned(p), "MANDATORY_MISSING") {
		t.Errorf("a later change: %+v", p.Warnings)
	}
	// A level that is removed takes its mandatory half-days along.
	s.exec(`DELETE FROM school_levels WHERE level_id = $1::uuid`, level)
	if got := s.text(`SELECT count(*)::text FROM schedule_level_halfdays`); got != "0" {
		t.Errorf("the rows of the removed level: %s", got)
	}
	s.hooks.SetTerms(epochs{err: context.Canceled})
	if _, err := s.svc.PreviewScheduleChange(mirjam, &schedulesv1.PreviewScheduleChangeRequest{StudentId: leo, HalfDays: leoPlus, EffectiveFrom: date(2027, 3, 1)}); status.Code(err) != codes.Internal {
		t.Errorf("the epochs cannot be read: %v", err)
	}
}

type effects struct {
	got *halfdays.Change
	err error
}

func (e effects) HalfDayEffects(_ context.Context, _ halfdays.Querier, _ time.Time, c halfdays.Change) ([]halfdays.Effect, error) {
	*e.got = c
	return []halfdays.Effect{{Kind: "tuition", Title: "Schulgeld", Text: "+CHF 175.00"}}, e.err
}

// What another feature says is part of the preview of the guardian and of the school admin, in the reader's language.
func TestEffects(t *testing.T) {
	s := newSite(t)
	var got halfdays.Change
	s.hooks.AddEffects(effects{got: &got})
	mirjam, leo := s.as("Mirjam Keller"), s.student("Leo", "Keller")
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user("Mirjam Keller"))
	p := s.preview(mirjam, leo, leoPlus, date(2026, 10, 19))
	if len(p.Effects) != 1 || p.Effects[0].Text != "+CHF 175.00" || got.Locale != i18n.FrCH || len(got.Weeks) != 1 ||
		got.Weeks[0].Before.String() != leoWeek || got.Weeks[0].After.String() != leoPlus ||
		got.From().Format(time.DateOnly) != "2026-10-19" || got.To().Format(time.DateOnly) != "2027-07-03" {
		t.Errorf("the effects: %+v of %+v", p.Effects, got)
	}
	req := s.mustAsk(mirjam, leo, leoPlus, date(2026, 10, 19))
	if o := s.open(req.Id); len(o.Preview.Effects) != 1 || got.Locale != i18n.DeCH {
		t.Errorf("the school admin's preview: %+v (%s)", o.Preview, got.Locale)
	}
	// A timetable that is approved for later days is a week of its own: the other features see both.
	s.mustApprove(req.Id, "")
	s.preview(mirjam, leo, "1111001000", date(2026, 10, 12))
	var weeks []string
	for _, w := range got.Weeks {
		weeks = append(weeks, w.From.Format(time.DateOnly)+" "+w.Before.String()+" "+w.After.String())
	}
	if strings.Join(weeks, ", ") != "2026-10-12 1111001010 1111001000, 2026-10-19 1111101010 1111101000" {
		t.Errorf("the weeks of the change: %v", weeks)
	}
	s.mustAsk(mirjam, leo, "1111001000", date(2026, 10, 12))
	// A pickup restriction that names her: no feature tells her where Leo is when, and the office reads it all the same.
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'Entscheid', '[2027-01-11,)', '2026-10-05' FROM guardians WHERE user_id = $2::uuid`, leo, s.user("Mirjam Keller"))
	_, err := s.svc.PreviewScheduleChange(mirjam, &schedulesv1.PreviewScheduleChangeRequest{StudentId: leo, HalfDays: leoPlus, EffectiveFrom: date(2026, 10, 19)})
	want(t, err, codes.PermissionDenied, "student")
	if list, err := s.svc.ListScheduleRequests(s.as("Karin Tobler"), nil); err != nil || len(list.Open) != 1 || len(list.Open[0].Preview.Effects) != 1 {
		t.Errorf("the office reads %+v, %v", list, err)
	}
	s.hooks.AddEffects(effects{got: &got, err: context.Canceled})
	if _, err := s.svc.ListScheduleRequests(s.as("Karin Tobler"), nil); status.Code(err) != codes.Internal {
		t.Errorf("another feature cannot say: %v", err)
	}
}

// UJ-02.S30, E31, E36 (Go): the rules are saved with one audit row and nobody is told; a wrong value saves nothing.
func TestSettings(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	req := s.settingsRequest()
	if req.MinHalfDays != 5 || req.NoticeDays != 0 || req.EpochStartOnly || len(req.Levels) != 4 || req.Levels[0].Mandatory != "0000000000" {
		t.Fatalf("the defaults: %+v", req)
	}
	audits := func() string {
		return s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'half_days'`)
	}
	for _, c := range []struct {
		field  string
		change func(r *schedulesv1.SaveScheduleSettingsRequest)
	}{
		{"min_half_days", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.MinHalfDays = 0 }},
		{"min_half_days", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.MinHalfDays = 11 }},
		{"notice_days", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.NoticeDays = -1 }},
		{"notice_days", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.NoticeDays = 366 }},
		{"mandatory", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.Levels[0].Mandatory = "1" }},
		{"levels", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.Levels[0].LevelId = r.Levels[1].LevelId }},
		{"levels", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.Levels[0].LevelId = key() }},
		{"levels", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.Levels[0].LevelId = "x" }},
		{"idempotency_key", func(r *schedulesv1.SaveScheduleSettingsRequest) { r.IdempotencyKey = "" }},
	} {
		r := s.settingsRequest()
		c.change(r)
		_, err := s.svc.SaveScheduleSettings(karin, r)
		want(t, err, codes.InvalidArgument, c.field)
	}
	if audits() != "0" {
		t.Error("a refused save is audited")
	}
	req.MinHalfDays = 4
	saved, err := s.svc.SaveScheduleSettings(karin, req)
	if err != nil || saved.Settings.MinHalfDays != 4 || saved.Settings.Version != req.ExpectedVersion+1 || !saved.SavedAt.AsTime().Equal(s.clock.Now()) {
		t.Fatalf("the save: %+v, %v", saved, err)
	}
	req.IdempotencyKey = key()
	_, err = s.svc.SaveScheduleSettings(karin, req)
	want(t, err, codes.Aborted, "version")
	s.save(func(*schedulesv1.SaveScheduleSettingsRequest) {}) // nothing changes: no audit row
	if got := audits(); got != "1" {
		t.Errorf("%s audit rows", got)
	}
	if got := s.text(`SELECT before_value || ' > ' || after_value FROM admin_audit_log WHERE field = 'half_days'`); !strings.Contains(got, `"minimum":5`) || !strings.Contains(got, `> {"minimum":4`) {
		t.Errorf("the audit row: %s", got)
	}
	if got := s.text(`SELECT count(*)::text FROM notifications WHERE created_at >= $1`, s.clock.Now()); got != "0" {
		t.Errorf("%s people were told", got)
	}
	mirjam, leo := s.as("Mirjam Keller"), s.student("Leo", "Keller")
	if p := s.preview(mirjam, leo, leoLow, date(2026, 10, 19)); warned(p) != "" {
		t.Errorf("four half-days with a minimum of four: %+v", p.Warnings)
	}
	if p := s.preview(mirjam, leo, "1110000000", date(2026, 10, 19)); warned(p) != "BELOW_MINIMUM" || p.Warnings[0].Minimum != 4 {
		t.Errorf("three half-days: %+v", p.Warnings)
	}
}

// Every read and write fails closed: INTERNAL without a detail, and nothing half stored.
func TestFailures(t *testing.T) {
	for _, table := range []string{"student_weekly_schedules", "schedule_settings", "schedule_level_halfdays", "schedule_change_requests", "student_guardians", "school_levels", "admin_audit_log", "notifications", "domain_events"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			mirjam, karin, leo := s.as("Mirjam Keller"), s.as("Karin Tobler"), s.student("Leo", "Keller")
			from := date(2026, 10, 19)
			req := s.mustAsk(mirjam, leo, leoPlus, from)
			save := s.settingsRequest()
			save.MinHalfDays = 4
			sandra, mael := s.as("Sandra Wyss"), s.student("Mael", "Wyss")
			s.exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
			failed := 0
			for _, call := range []func() error{
				func() error {
					_, err := s.svc.GetSchedule(mirjam, &schedulesv1.GetScheduleRequest{StudentId: leo})
					return err
				},
				func() error {
					_, err := s.svc.PreviewScheduleChange(mirjam, &schedulesv1.PreviewScheduleChangeRequest{StudentId: leo, HalfDays: leoPlus, EffectiveFrom: from})
					return err
				},
				func() error { _, err := s.ask(sandra, mael, "1111101110", from); return err },
				func() error {
					_, err := s.svc.ListScheduleRequests(karin, &schedulesv1.ListScheduleRequestsRequest{})
					return err
				},
				func() error { _, err := s.approve(karin, req.Id, 1, ""); return err },
				func() error {
					_, err := s.svc.GetScheduleSettings(karin, &schedulesv1.GetScheduleSettingsRequest{})
					return err
				},
				func() error { _, err := s.svc.SaveScheduleSettings(karin, save); return err },
			} {
				if err := call(); err != nil {
					failed++
					want(t, err, codes.Internal, "internal")
				}
			}
			if failed == 0 {
				t.Error("no call reads the table")
			}
			s.exec(`ALTER TABLE gone RENAME TO ` + table)
			if failed == 7 && s.open(req.Id) == nil {
				t.Error("the request changed")
			}
		})
	}
}

// The texts of the notices: the family reads the first name, the staff the full one, and each opens the page of its reader.
func TestRenderers(t *testing.T) {
	leo := notify.Student{ID: "11111111-1111-4111-8111-111111111111", FirstName: "Leo", LastName: "Keller"}
	family := leo
	family.Sight = authz.StudentSight{Guardian: true}
	plus := notify.Params{Before: leoWeek, After: leoPlus, Subject: "2026-10-19"}
	both := notify.Params{Before: leoWeek, After: "1111001100", Subject: "2026-10-19"}
	own := "/half-days?student=" + leo.ID
	for _, c := range []struct {
		kind   string
		l      i18n.Locale
		s      *notify.Student
		role   authz.Role
		params notify.Params
		topic  string
		text   string
		link   string
	}{
		{schedules.KindRequested, i18n.DeCH, &leo, authz.RoleSchoolAdmin, plus, "Gesuch zur Belegung", "Neu: Leo Keller, 6 → 7 Halbtage ab 19.10.2026", "/half-days/requests"},
		{schedules.KindApproved, i18n.DeCH, &family, authz.RoleGuardian, plus, "Belegung", "Leo, ab 19.10.2026: 6 → 7 Halbtage, dazu Fr Vormittag. Gesuch bewilligt", own},
		{schedules.KindApproved, i18n.DeCH, &leo, authz.RoleTeacher, plus, "Belegung", "Leo Keller, ab 19.10.2026: 6 → 7 Halbtage, dazu Fr Vormittag. Gesuch bewilligt", "/student/" + leo.ID},
		{schedules.KindRejected, i18n.DeCH, &family, authz.RoleGuardian, both, "Belegung", "Leo, ab 19.10.2026: Gesuch abgelehnt (weg Do Nachmittag; dazu Mi Nachmittag). Die Belegung bleibt", own},
		{schedules.KindApproved, i18n.FrCH, &family, authz.RoleGuardian, plus, "Demi-journées réservées", "Leo, dès le 19.10.2026 : 6 → 7 demi-journées, en plus Ve matin. Demande acceptée", own},
		{schedules.KindApproved, i18n.ItCH, &family, authz.RoleGuardian, plus, "Mezze giornate prenotate", "Leo, dal 19.10.2026: 6 → 7 mezze giornate, in più Ve mattina. Richiesta approvata", own},
		{schedules.KindApproved, i18n.En, &family, authz.RoleGuardian, plus, "Booked half-days", "Leo, from 19.10.2026: 6 → 7 half-days, added Fri morning. Request approved", own},
		{schedules.KindApproved, i18n.DeCH, nil, authz.RoleGuardian, plus, "Belegung", "", "/"},
	} {
		got := schedules.Renderers()[c.kind].Render(c.l, notify.View{Params: c.params, Student: c.s, Reader: authz.Subject{UserID: "x", Roles: c.role}})
		if got.Topic != c.topic || got.What != c.text || got.Link != c.link {
			t.Errorf("%s %s:\n%+v\nwant %s | %s | %s", c.kind, c.l, got, c.topic, c.text, c.link)
		}
	}
}
