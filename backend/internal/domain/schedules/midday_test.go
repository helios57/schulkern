package schedules_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The midday in the week of a child (slice 7B.1; REQ-CUST-ACAD-003, -004, REQ-CUST-GOV-054). Leo has Monday and Wednesday morning alone, Tuesday
// and Thursday whole, Friday free.

// askMidday asks with added middays.
func (s *site) askMidday(ctx context.Context, student, week, middays string, from *commonv1.LocalDate) (*schedulesv1.ScheduleRequest, error) {
	out, err := s.svc.RequestScheduleChange(ctx, &schedulesv1.RequestScheduleChangeRequest{IdempotencyKey: key(), StudentId: student, HalfDays: week,
		AddedMiddays: &middays, EffectiveFrom: from, Reason: "Leo bleibt am Montag neu über Mittag."})
	return out.GetRequest(), err
}

// weekWithMiddays is the week of today: "1111001010 10000".
func (s *site) weekWithMiddays(student string) string {
	s.t.Helper()
	now := s.get(s.as("Karin Tobler"), student).Current
	return now.HalfDays + " " + now.AddedMiddays
}

// @UJ-03.E86
func TestMidday(t *testing.T) {
	s := newSite(t)
	ctx, mirjam, leo := context.Background(), s.as("Mirjam Keller"), s.student("Leo", "Keller")
	monday := date(2026, 10, 12)

	// A midday on a day without a half-day, or beside both, is none; nor is a text that is no set of middays.
	for _, wrong := range []string{"00001", "01000", "10001", "1000", "1000x"} {
		_, err := s.askMidday(mirjam, leo, leoWeek, wrong, monday)
		want(t, err, codes.InvalidArgument, "midday")
		_, err = s.svc.PreviewScheduleChange(mirjam, &schedulesv1.PreviewScheduleChangeRequest{StudentId: leo, HalfDays: leoWeek, AddedMiddays: &wrong, EffectiveFrom: monday})
		want(t, err, codes.InvalidArgument, "midday")
	}
	_, err := s.askMidday(mirjam, leo, leoWeek, "00000", monday)
	want(t, err, codes.InvalidArgument, "half_days") // nothing is asked for

	// The midday alone is a request. It touches no rule: the week stays at its six half-days, the minimum.
	s.save(func(r *schedulesv1.SaveScheduleSettingsRequest) { r.MinHalfDays = 6 })
	r, err := s.askMidday(mirjam, leo, leoWeek, "10000", monday)
	if err != nil {
		t.Fatal(err)
	}
	if r.Before != leoWeek || r.After != leoWeek || r.BeforeMiddays != "00000" || r.AfterMiddays != "10000" {
		t.Errorf("the request: %v", r)
	}
	if p := s.open(r.Id).Preview; warned(p) != "" || p.BeforeMiddays != "00000" || p.AfterMiddays != "10000" {
		t.Errorf("the preview: %v", p)
	}
	s.mustApprove(r.Id, "")
	s.clock.Set(time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC))
	if got := s.weekWithMiddays(leo); got != leoWeek+" 10000" {
		t.Errorf("approved: %s", got)
	}
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SCHEDULE_CHANGED' AND before_value = $1 AND after_value = $2`, leoWeek, leoWeek+"+10000 2026-10-12"); n != "1" {
		t.Errorf("%s audit rows with the midday", n)
	}

	// A client that knows no midday sends a week without one: the midday of Monday stays, and goes with its half-day.
	r = s.mustAsk(mirjam, leo, leoPlus, date(2026, 11, 2))
	if r.AfterMiddays != "10000" {
		t.Errorf("an old client takes the midday away: %v", r)
	}
	s.mustApprove(r.Id, "")
	r = s.mustAsk(mirjam, leo, "0111101011", date(2026, 11, 9)) // without the Monday morning, with the Friday afternoon
	if r.BeforeMiddays != "10000" || r.AfterMiddays != "00000" {
		t.Errorf("the half-day goes and its midday stays: %v", r)
	}
	s.mustApprove(r.Id, "")
	if rows := s.text(`SELECT string_agg(lower(valid_period) || ' ' || halfdays_mask || ' ' || middays, E'\n' ORDER BY valid_period) FROM student_weekly_schedules WHERE student_id = $1::uuid`, leo); rows !=
		"2026-08-17 1111001010 00000\n2026-10-12 1111001010 10000\n2026-11-02 1111101010 10000\n2026-11-09 0111101011 00000" {
		t.Errorf("the stored weeks:\n%s", rows)
	}
	// The database keeps the rule against every writer.
	for _, wrong := range []string{"01000", "00001"} {
		if _, err := s.pool.Exec(ctx, `UPDATE student_weekly_schedules SET middays = $2::text::bit(5) WHERE student_id = $1::uuid AND lower(valid_period) = '2026-08-17'`, leo, wrong); err == nil {
			t.Errorf("the table takes the midday %s", wrong)
		}
	}
}

// Two guardians ask for different middays of the same week: the second approval keeps the first one's (UJ-03.E86, REQ-CUST-ACAD-004).
func TestMidday_twoGuardians(t *testing.T) {
	s := newSite(t)
	mael, monday := s.student("Mael", "Wyss"), date(2026, 10, 12) // every morning, Tuesday and Thursday whole
	week := "1111101010"
	reto, err := s.askMidday(s.as("Reto Wyss"), mael, week, "10000", monday)
	if err != nil {
		t.Fatal(err)
	}
	sandra, err := s.askMidday(s.as("Sandra Wyss"), mael, week, "00001", monday)
	if err != nil {
		t.Fatal(err)
	}
	s.mustApprove(reto.Id, "")
	got := s.mustApprove(sandra.Id, "")
	if got.BeforeMiddays != "10000" || got.AfterMiddays != "10001" {
		t.Errorf("the second approval: %v", got)
	}
}

// A school that switches its midday off keeps every added one, offers none, and has them again afterwards (REQ-CUST-GOV-054, UJ-03.E86).
func TestMidday_ofASchoolWithoutOne(t *testing.T) {
	s := newSite(t)
	ctx, mirjam, leo, monday := context.Background(), s.as("Mirjam Keller"), s.student("Leo", "Keller"), date(2026, 10, 12)
	r, err := s.askMidday(mirjam, leo, leoWeek, "10000", monday)
	if err != nil {
		t.Fatal(err)
	}
	s.mustApprove(r.Id, "")
	hooks := &presence.Hooks{}
	on, _ := s.start(true)
	hooks.SetAttends(presence.ByWeek(on))
	hooks.SetMiddays(presence.MiddaysByWeek(on))
	there := func(d int) bool {
		t.Helper()
		day, err := settings.ReadDay(ctx, s.pool)
		if err != nil {
			t.Fatal(err)
		}
		stays, err := hooks.Stays(ctx, s.pool, time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC), day, []string{leo})
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(stays[leo], func(x presence.Stay) bool {
			return x.Why == presence.Expected && x.From <= "12:30" && x.Until > "12:30"
		})
	}
	// 2 November 2026 is a Monday: added; Tuesday: both half-days; Wednesday: the morning alone; Friday: free.
	if !there(2) || !there(3) || there(4) || there(6) {
		t.Errorf("at midday: %v %v %v %v", there(2), there(3), there(4), there(6))
	}
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	if there(2) {
		t.Error("the added midday counts in a school that has none")
	}
	if s.get(mirjam, leo).HasMidday {
		t.Error("the page offers a midday")
	}
	_, err = s.askMidday(mirjam, leo, leoWeek, "10100", monday)
	want(t, err, codes.InvalidArgument, "midday")
	// A request for a midday alone that is still open cannot be approved any more; it can be rejected, and the notice says why.
	s.exec(`UPDATE school_settings SET midday_from = '11:45', midday_until = '13:30'`)
	r, err = s.askMidday(mirjam, leo, leoWeek, "10100", date(2026, 10, 19))
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	_, err = s.approve(s.as("Karin Tobler"), r.Id, s.open(r.Id).Preview.ScheduleVersion, "")
	want(t, err, codes.FailedPrecondition, "no_midday")
	if _, err := s.svc.RejectScheduleChange(s.as("Karin Tobler"), &schedulesv1.RejectScheduleChangeRequest{IdempotencyKey: key(), RequestId: r.Id, Reason: "Keine Mittagszeit mehr"}); err != nil {
		t.Fatal(err)
	}
	// Another wish keeps it, although nobody sees it, and no notice speaks of it.
	r = s.mustAsk(mirjam, leo, leoPlus, date(2026, 11, 2))
	s.exec(`DELETE FROM notifications`)
	s.mustApprove(r.Id, "")
	if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND position('+'::bytea IN payload) = 0`, schedules.KindApproved); n == "0" || n != s.text(`SELECT count(*)::text FROM notifications`) {
		t.Errorf("%s notices without a midday", n)
	}
	// The audit row holds it, marked as one that nobody saw.
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SCHEDULE_CHANGED' AND before_value = $1 AND after_value = $2`, leoWeek+"-10000", leoPlus+"-10000 2026-11-02"); n != "1" {
		t.Errorf("%s audit rows with the hidden midday", n)
	}
	s.exec(`UPDATE school_settings SET midday_from = '11:45', midday_until = '13:30'`)
	if !s.get(mirjam, leo).HasMidday || !there(2) || there(4) {
		t.Error("the added midday is gone after the school has one again")
	}
}

// The notices name a midday that is added or goes, and none that comes with the second half-day of its day.
func TestMidday_inTheNotices(t *testing.T) {
	render := schedules.Renderers()[schedules.KindApproved].Render
	for _, c := range []struct{ before, after, want string }{
		{leoWeek + "+00000", leoWeek + "+10000", "dazu Mo Mittag."},
		{leoWeek + "+10000", "0111001010+00000", "weg Mo Vormittag, Mo Mittag."},
		{leoWeek + "+10000", "1111011010+00000", "dazu Mo Nachmittag."},
		{leoWeek + "+00000", "1111011010+00000", "dazu Mo Nachmittag."},
		// Tuesday loses its afternoon, and the midday that was included with it.
		{leoWeek + "+00000", "1111000010+00000", "weg Di Mittag, Di Nachmittag."},
		// A school without a midday, a notice written before there was one, and a half-day that another request had already brought.
		{leoWeek, "1111000010", "weg Di Nachmittag."},
		{leoWeek, leoWeek, "keine Änderung."},
		{leoWeek + "+00000", leoWeek + "+00000", "keine Änderung."},
		// A request for middays alone, decided after the school gave up its midday.
		{leoWeek, leoWeek + " no midday", "die Schule hat keine Mittagszeit mehr."},
	} {
		text := render(i18n.DeCH, notify.View{Params: notify.Params{Before: c.before, After: c.after, Subject: "2026-10-12"}, Reader: authz.Subject{UserID: "x", Roles: authz.RoleGuardian},
			Student: &notify.Student{ID: "x", FirstName: "Leo", LastName: "Keller", Sight: authz.StudentSight{Guardian: true}}}).What
		if !strings.Contains(text, ", "+c.want) && !strings.Contains(text, " "+c.want) || strings.Count(text, "Mittag") != strings.Count(c.want, "Mittag") {
			t.Errorf("%s to %s: %q, want %q", c.before, c.after, text, c.want)
		}
	}
}

// The other features hear of the middays of a change, also when nothing else changes: the lunch asks for them.
func TestMidday_tellsTheOtherFeatures(t *testing.T) {
	s := newSite(t)
	f := &follower{}
	s.hooks.AddFollower(f)
	leo := s.student("Leo", "Keller")
	r, err := s.askMidday(s.as("Mirjam Keller"), leo, leoWeek, "10000", date(2026, 10, 12))
	if err != nil {
		t.Fatal(err)
	}
	s.mustApprove(r.Id, "")
	if len(f.got) != 1 || f.got[0].Weeks[0].BeforeMiddays.String() != "01010" || f.got[0].Weeks[0].AfterMiddays.String() != "11010" {
		t.Errorf("told %+v", f.got)
	}
}

// In a school without a midday a wish for a half-day stays one: the second of two equal requests is approved and changes nothing, and one that is
// left with a change in a later week alone changes that week. Only a wish for middays alone has nothing left to approve.
func TestApprove_halfDaysWithoutAMidday(t *testing.T) {
	s := newSite(t)
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	const was, plus = "1111101010", "1111101110" // and Wednesday afternoon
	mael, reto, sandra, first := s.student("Mael", "Wyss"), s.as("Reto Wyss"), s.as("Sandra Wyss"), date(2026, 10, 12)
	one, two := s.mustAsk(reto, mael, plus, first), s.mustAsk(sandra, mael, plus, first)
	s.mustApprove(one.Id, "")
	s.exec(`DELETE FROM notifications`)
	s.mustApprove(two.Id, "")
	text := schedules.Renderers()[schedules.KindApproved].Render(i18n.DeCH, notify.View{Reader: authz.Subject{UserID: "x", Roles: authz.RoleGuardian},
		Student: &notify.Student{ID: "x", FirstName: "Mael", Sight: authz.StudentSight{Guardian: true}}, Params: s.params(schedules.KindApproved)}).What
	if text != "Mael, ab 12.10.2026: 8 → 8 Halbtage, keine Änderung. Gesuch bewilligt" {
		t.Errorf("the notice of the second: %q", text)
	}
	// Again two alike; then the first of them is taken back from November on, and the second holds from there.
	one, two = s.mustAsk(reto, mael, "1111101111", date(2026, 10, 19)), s.mustAsk(sandra, mael, "1111101111", date(2026, 10, 19))
	s.mustApprove(one.Id, "")
	s.mustApprove(s.mustAsk(reto, mael, plus, date(2026, 11, 2)).Id, "")
	// The preview, the notice and the audit row name the week that changes, with its day.
	if p := s.open(two.Id).Preview; p.Before != plus || p.After != "1111101111" || iso(p.ChangesFrom) != "2026-11-02" {
		t.Fatalf("the preview of the second request: %v", p)
	}
	s.exec(`DELETE FROM notifications`)
	s.mustApprove(two.Id, "")
	if p := s.params(schedules.KindApproved); p.Subject != "2026-11-02" || p.Before != plus || p.After != "1111101111" {
		t.Errorf("the notice: %+v", p)
	}
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log WHERE before_value = $1 AND after_value = '1111101111 2026-11-02'`, plus); n != "1" {
		t.Errorf("%s audit rows of the later week", n)
	}
	if got := s.rows(mael); !strings.HasSuffix(got, "2026-11-02..2027-07-03 1111101111") {
		t.Errorf("the later week:\n%s\nfrom %s", got, was)
	}
}

// params are those of the one notice of a kind to a guardian.
func (s *site) params(kind string) notify.Params {
	s.t.Helper()
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 LIMIT 1`, kind).Scan(&payload); err != nil {
		s.t.Fatal(err)
	}
	p, err := notify.ParseParams(payload)
	if err != nil {
		s.t.Fatal(err)
	}
	return p
}
