package health_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Step UJ-06.E5 (Go): a revoked consent deletes everything at once; of a life-threatening allergy only that there is one stays, until the school
// admin talked to the parents or they consent anew.
func TestSafetyFlag(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	mirjam, lukas, karin := s.as("Mirjam Keller"), s.as("Lukas Meier"), s.as("Karin Tobler")
	list := func() []*healthv1.SafetyFlag {
		t.Helper()
		out, err := s.svc.ListSafetyFlags(karin, &healthv1.ListSafetyFlagsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.Flags
	}
	closeFlag := func(idempotencyKey, id string, talked bool) error {
		_, err := s.svc.CloseSafetyFlag(karin, &healthv1.CloseSafetyFlagRequest{IdempotencyKey: idempotencyKey, FlagId: id, Talked: talked})
		return err
	}
	if len(list()) != 0 {
		t.Fatal("a to-do before any revocation")
	}

	got := s.since(func() { s.ok(s.revoke(mirjam, s.leo)) })
	same(t, "the entries of the revocation", got, `DELETE Mirjam Keller/GUARDIAN Leo consent,allergies,emergency_hint,parents_note CONSENT_REVOKED
CREATE Mirjam Keller/GUARDIAN Leo safety_flag VITAL_INTEREST`)
	if n := s.text(`SELECT ((SELECT count(*) FROM student_health_profiles WHERE emergency_hint_sealed IS NOT NULL OR parents_note_sealed IS NOT NULL)
		+ (SELECT count(*) FROM student_diet_tags WHERE student_id = $1::uuid))::text`, s.leo); n != "0" {
		t.Errorf("%s values are left", n)
	}
	// The staff who supervise her without the health tier (the kitchen, the care) read core: no allergy any more, but that one must be asked about.
	supervisors := func(what string, tags int, flag bool) {
		t.Helper()
		of := []string{s.leo, s.nora}
		got, err := diet.Consented(context.Background(), s.pool, of)
		if err != nil {
			t.Fatal(err)
		}
		flagged, err := diet.Flagged(context.Background(), s.pool, of)
		if err != nil || len(got[s.leo]) != tags || flagged[s.leo] != flag || flagged[s.nora] {
			t.Errorf("%s: tags %v, flags %v, %v", what, got, flagged, err)
		}
	}
	supervisors("after the withdrawal", 0, true)
	same(t, "told", s.told(health.KindFlagOpened), "Karin Tobler")
	if p := s.profile(mirjam, s.leo); p.ConsentGiven || !p.SafetyFlagOpen || p.ConsentByName != "Mirjam Keller" || p.EmergencyHint.Text != "" || len(p.Allergies) != 0 {
		t.Errorf("Mirjam's page: %+v", p)
	}
	got = s.since(func() {
		out, err := s.card(lukas, s.leo)
		if err != nil || !out.Card.SafetyFlag || out.Card.EmergencyHint.Text != "" || len(out.Card.Allergies) != 0 || len(out.Card.Contacts) != 1 {
			t.Errorf("the card: %+v, %v", out, err)
		}
	})
	same(t, "the entry of the card", got, "READ Lukas Meier/TEACHER Leo emergency_card,safety_flag VITAL_INTEREST")
	if n, err := s.note(lukas, s.leo); err != nil || n.ParentsNote.Text != "" || n.ParentsNote.Unreadable {
		t.Errorf("the note: %+v, %v", n, err)
	}
	if sum, err := s.svc.GetHealthSummary(lukas, &healthv1.GetHealthSummaryRequest{StudentId: s.leo}); err != nil || !sum.SafetyFlag || len(sum.Allergies) != 0 {
		t.Errorf("the student's page: %+v, %v", sum, err)
	}

	flags := list()
	if len(flags) != 1 || flags[0].Student.FirstName != "Leo" || flags[0].RevokedByName != "Mirjam Keller" || len(flags[0].Guardians) != 1 || flags[0].Guardians[0].Name != "Mirjam Keller" {
		t.Fatalf("the to-dos: %+v", flags)
	}
	k := key()
	want(t, "without the talk", closeFlag(k, flags[0].Id, false), codes.FailedPrecondition, "talk_required")
	want(t, "an unknown to-do", closeFlag(key(), key(), true), codes.NotFound, "flag")
	want(t, "no to-do", closeFlag(key(), "x", true), codes.InvalidArgument, "flag_id")
	s.clock.Advance(48 * time.Hour)
	got = s.since(func() {
		// The key of the refused call works with the confirmation, and a repeated call answers the same.
		s.ok(closeFlag(k, flags[0].Id, true))
		s.ok(closeFlag(k, flags[0].Id, true))
	})
	same(t, "the entry of the talk", got, "DELETE Karin Tobler/SCHOOL_ADMIN Leo safety_flag TALK_WITH_PARENTS")
	want(t, "closed twice", closeFlag(key(), flags[0].Id, true), codes.FailedPrecondition, "closed")
	same(t, "told", s.told(health.KindFlagClosed), "Mirjam Keller")
	if p := s.profile(mirjam, s.leo); p.SafetyFlagOpen || !p.SafetyFlagClosedAt.AsTime().Equal(s.clock.Now()) || len(list()) != 0 {
		t.Errorf("after the talk: %+v", p)
	}

	// A new consent closes the to-do too, and nobody has to talk.
	s.ok(s.give(mirjam, s.leo))
	supervisors("after the talk and a new consent", 0, false)
	// A form that was opened before the withdrawal is stale, also after the new consent: the version goes on.
	_, err := s.save(mirjam, s.leo, 1, hint, "", peanuts())
	want(t, "the form from before", err, codes.Aborted, "stale")
	if p := s.profile(mirjam, s.leo); p.RowVersion != 2 || p.EmergencyHint.Text != "" {
		t.Errorf("after the new consent: %+v", p)
	}
	if v, err := s.save(mirjam, s.leo, 2, "", "", peanuts()); err != nil || v != 3 {
		t.Fatalf("saved: %d, %v", v, err)
	}
	supervisors("with the new consent", 1, false)
	s.ok(s.revoke(mirjam, s.leo))
	got = s.since(func() { s.ok(s.give(mirjam, s.leo)) })
	same(t, "the entries of the new consent", got, `CREATE Mirjam Keller/GUARDIAN Leo consent CONSENT
DELETE Mirjam Keller/GUARDIAN Leo safety_flag NEW_CONSENT`)
	if len(list()) != 0 {
		t.Error("the to-do is still open")
	}
	s.valid()
}

// The nightly maintenance deletes the health data one year after a student left, whether the feature is on or off, and nothing of anybody else.
func TestRetention(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t)
	s.filled()
	mirjam := s.as("Mirjam Keller")
	s.ok(s.give(mirjam, s.nora))
	if _, err := s.save(mirjam, s.nora, 0, "", "Heuschnupfen", peanuts()); err != nil {
		t.Fatal(err)
	}
	rows := func(id string) string {
		return s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM student_health_profiles WHERE student_id = $1::uuid), (SELECT count(*) FROM student_diet_tags WHERE student_id = $1::uuid),
			(SELECT count(*) FROM vital_interest_flags WHERE student_id = $1::uuid), (SELECT count(*) FROM consents WHERE student_id = $1::uuid))`, id)
	}
	// Leo leaves with the end of 2026-12-31. Nora left once and is back without an end: that enrolment counts, not the one that ended.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-01') WHERE student_id = $1::uuid`, s.leo)
	s.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid AND NOT active_period @> DATE '2027-01-11'`, s.nora)
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2025-08-01', '2026-07-01') WHERE student_id = $1::uuid`, s.nora)
	s.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT student_id, class_id, grade, daterange('2026-08-01', NULL) FROM student_enrollments WHERE student_id = $1::uuid`, s.nora)
	run := func(at time.Time) {
		t.Helper()
		if err := health.Feature().Maintain(ctx, s.pool, at); err != nil {
			t.Fatal(err)
		}
	}
	zurich := s.clock.Now().Location()
	run(time.Date(2027, 12, 31, 3, 30, 0, 0, zurich))
	same(t, "a year after, less a day", rows(s.leo), "1 1 0 1")
	got := s.since(func() {
		run(time.Date(2028, 1, 1, 3, 30, 0, 0, zurich))
		run(time.Date(2028, 1, 2, 3, 30, 0, 0, zurich))
	})
	same(t, "a year after", rows(s.leo), "0 0 0 0")
	same(t, "Nora's data", rows(s.nora), "1 1 0 1")
	same(t, "the entry", got, "DELETE -/SYSTEM Leo health_profile RETENTION")
	s.valid()
	s.pool.Close()
	if err := health.Retention(ctx, s.pool, s.clock.Now()); err == nil || strings.Contains(err.Error(), "Leo") {
		t.Errorf("without a database: %v", err)
	}
}
