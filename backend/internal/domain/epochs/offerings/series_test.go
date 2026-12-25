package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/series"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The series of offerings (slice 2D.22; REQ-CUST-ACAD-046; UJ-14.S28, E26): linking, changing and dissolving, the rules, who may,
// the audit row, the live events and that nobody is notified.

// seriesSite is a site with the offerings of one module in the epochs of the year.
type seriesSite struct {
	*site
	lukas, simon, karin, student, guardian context.Context
	module                                 string
	epoch                                  map[int]string
}

func newSeriesSite(t *testing.T) *seriesSite {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	r := &seriesSite{site: s, lukas: s.as(lukasID), module: s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`), epoch: map[int]string{}}
	r.simon = s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	r.karin = s.as(s.only(authz.RoleSchoolAdmin, 0))
	r.student = s.as(s.only(authz.RoleStudentOS, 0))
	r.guardian = s.as(s.only(authz.RoleGuardian, authz.StaffRoles))
	for n := 1; n <= 5; n++ {
		r.epoch[n] = s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, n)
	}
	return r
}

// offer makes an offering of a module in an epoch as the school admin, for the lead teacher of the module; released when it is.
func (s *seriesSite) offer(module string, epoch, weekday int, group string, release bool) string {
	s.t.Helper()
	made, err := s.svc.CreateOffering(s.karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: s.epoch[epoch], Weekday: int32(weekday), FirstWindow: 4, LastWindow: 4, GroupLabel: group}})
	if err != nil {
		s.t.Fatalf("offering %s in epoch %d: %v", module, epoch, err)
	}
	if release {
		if _, err := s.svc.ReleaseOffering(s.karin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
			s.t.Fatalf("release: %v", err)
		}
	}
	return made.Offering.Id
}

func (s *seriesSite) link(ctx context.Context, anchor string, others ...string) (*epochsv1.SaveOfferingSeriesResponse, error) {
	return s.svc.SaveOfferingSeries(ctx, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: anchor, LinkedOfferingIds: others})
}

func (s *seriesSite) series(offering string) string {
	return s.id(`SELECT coalesce(series_id::text, '') FROM module_offerings WHERE offering_id = $1::uuid`, offering)
}

func TestOfferingSeries(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3, e4, e5 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true), s.offer("Holzwerkstatt I", 5, 4, "", true)
	second := s.offer("Holzwerkstatt I", 4, 2, "G2", false)
	other := s.offer("Holzwerkstatt III", 3, 1, "", true)
	notices := s.count(`SELECT count(*) FROM notifications`)
	audits := s.count(`SELECT count(*) FROM admin_audit_log`)

	// The form offers one offering per other epoch, never the second of an epoch, another module's, or one of another teacher.
	got, err := s.svc.GetOffering(s.lukas, &epochsv1.GetOfferingRequest{OfferingId: e2})
	if err != nil {
		t.Fatal(err)
	}
	var offered []string
	for _, c := range got.SeriesChoices {
		offered = append(offered, c.OfferingId)
		if c.Linked {
			t.Errorf("linked before: %v", c)
		}
	}
	if !slices.Equal(offered, []string{e3, e4, e5}) || got.Offering.Series != nil {
		t.Fatalf("the choices: %v %v", got.SeriesChoices, got.Offering.Series)
	}
	if again, err := s.svc.GetOffering(s.simon, &epochsv1.GetOfferingRequest{OfferingId: e2}); err != nil || len(again.SeriesChoices) != 0 {
		t.Errorf("another teacher's choices: %v %v", again, err)
	}

	// UJ-14.E26: the rules; nothing is written by a refusal.
	invalid := map[string][]string{"another module": {other}, "a second offering of an epoch": {e3, e4, second}, "none": nil, "itself": {e2}, "twice": {e3, e3}}
	for name, linked := range invalid {
		if _, err := s.link(s.lukas, e2, linked...); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.link(s.lukas, e2, key()); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("an offering that does not exist: %v", err)
	}
	if _, err := s.link(s.lukas, e2, "no-uuid"); code(err) != codes.InvalidArgument || message(err) != "linked_offering_ids" {
		t.Errorf("no UUID: %v", err)
	}
	if _, err := s.link(s.lukas, "no-uuid", e3); code(err) != codes.InvalidArgument || message(err) != "offering_id" {
		t.Errorf("no UUID: %v", err)
	}
	if _, err := s.svc.SaveOfferingSeries(s.lukas, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: "x", OfferingId: e2, LinkedOfferingIds: []string{e3}}); code(err) != codes.InvalidArgument || message(err) != "idempotency_key" {
		t.Errorf("no key: %v", err)
	}
	if _, err := s.link(s.lukas, key(), e3); code(err) != codes.NotFound {
		t.Errorf("an offering that does not exist: %v", err)
	}
	// Who may: another teacher may not change it, nor link what she does not teach; a student and a guardian are no teachers.
	if _, err := s.link(s.simon, e2, e3); code(err) != codes.PermissionDenied || message(err) != "not_teacher" {
		t.Errorf("Simon on Lukas's offering: %v", err)
	}
	foreign := s.offer("Naturlehre: Wasser", 3, 2, "", true)
	if _, err := s.link(s.lukas, e2, foreign); code(err) != codes.PermissionDenied || message(err) != "not_teacher" {
		t.Errorf("Lukas links Simon's offering: %v", err)
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE series_id IS NOT NULL`) != 0 || s.count(`SELECT count(*) FROM offering_series`) != 0 {
		t.Fatal("a refusal wrote a series")
	}

	// UJ-14.S28: Lukas links Epochs 3, 4 and 5 to Epoch 2.
	notices, audits = s.count(`SELECT count(*) FROM notifications`), s.count(`SELECT count(*) FROM admin_audit_log`)
	key1 := key()
	saved, err := s.svc.SaveOfferingSeries(s.lukas, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key1, OfferingId: e2, LinkedOfferingIds: []string{e3, e4, e5}})
	if err != nil {
		t.Fatal(err)
	}
	ser := saved.Offering.Series
	if ser == nil || ser.FirstEpoch != 2 || ser.LastEpoch != 5 || ser.WholeYear || !slices.Equal(ser.Epochs, []int32{2, 3, 4, 5}) || !slices.Equal(ser.OfferingIds, []string{e2, e3, e4, e5}) {
		t.Fatalf("the series: %v", ser)
	}
	for _, id := range []string{e2, e3, e4, e5} {
		if s.series(id) != ser.Id {
			t.Errorf("%s is not in the series", id)
		}
	}
	if s.series(second) != "" || s.series(other) != "" {
		t.Error("an offering outside the series is in it")
	}
	// A retry with the same key writes nothing again; one audit row, one live event per offering, nobody is notified.
	if again, err := s.svc.SaveOfferingSeries(s.lukas, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key1, OfferingId: e2, LinkedOfferingIds: []string{e3, e4, e5}}); err != nil || again.Offering.Series.Id != ser.Id {
		t.Errorf("a retry: %v %v", again, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = $1 AND related_id = $2::uuid AND coalesce(before_value, '') = '' AND after_value = '2–5'`, series.AuditField, ser.Id); n != 1 ||
		s.count(`SELECT count(*) FROM admin_audit_log`) != audits+1 {
		t.Errorf("audit rows: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = ANY($2::uuid[]) AND row_version = 2`, "schulkern.epochs.v1.OfferingChanged", []string{e2, e3, e4, e5}); n != 4 {
		t.Errorf("live events: %d", n)
	}
	if s.count(`SELECT count(*) FROM notifications`) != notices {
		t.Error("someone was notified")
	}
	// A family sees the series of a released offering; the form of the teacher marks the linked ones.
	if read, err := s.svc.GetOffering(s.student, &epochsv1.GetOfferingRequest{OfferingId: e3}); err != nil || read.Offering.Series.GetFirstEpoch() != 2 || len(read.SeriesChoices) != 0 {
		t.Errorf("the student reads it: %v %v", read, err)
	}
	form, err := s.svc.GetOffering(s.lukas, &epochsv1.GetOfferingRequest{OfferingId: e4})
	if err != nil || len(form.SeriesChoices) != 3 || form.SeriesChoices[0].OfferingId != e2 || !form.SeriesChoices[0].Linked || form.SeriesChoices[1].EpochNumber != 3 {
		t.Fatalf("the form of Epoch 4: %v %v", form, err)
	}
	// The second offering of Epoch 4 is not offered to the series that holds Epoch 4's first.
	if slices.ContainsFunc(form.SeriesChoices, func(c *epochsv1.SeriesChoice) bool { return c.OfferingId == second }) {
		t.Error("the second offering of an epoch is offered")
	}
	// The second offering of Epoch 4 cannot join the series, and an offering of another series cannot be linked.
	if _, err := s.link(s.lukas, e2, e3, e4, second, e5); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a second offering of Epoch 4: %v", err)
	}
	later := s.offer("Holzwerkstatt I", 1, 4, "", false)
	if _, err := s.link(s.lukas, later, e3); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("an offering of another series: %v", err)
	}

	notices = s.count(`SELECT count(*) FROM notifications`)
	// Changing: Epoch 3 goes, Epoch 1 (a draft) comes; the school admin does the same for Lukas's offerings. Saving the same series again is a no-op.
	audits = s.count(`SELECT count(*) FROM admin_audit_log`)
	if _, err := s.link(s.karin, e2, e3, e4, e5); err != nil || s.count(`SELECT count(*) FROM admin_audit_log`) != audits {
		t.Errorf("the same series again: %v", err)
	}
	changed, err := s.link(s.karin, e2, later, e4, e5)
	if err != nil || changed.Offering.Series.Id != ser.Id || s.series(e3) != "" || s.series(later) != ser.Id {
		t.Fatalf("changing: %v %v", changed, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = $1 AND before_value = '2–5' AND after_value = '1–5'`, series.AuditField); n != 1 {
		t.Errorf("the change's audit row: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2::uuid AND row_version = 3`, "schulkern.epochs.v1.OfferingChanged", e3); n != 1 {
		t.Errorf("the unlinked offering's event: %d", n)
	}
	// The members that stay read another span (2–4 → 2–5): they follow live as well (e4 was linked at version 2).
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = ANY($2::uuid[]) AND row_version = 3`, "schulkern.epochs.v1.OfferingChanged", []string{e2, e4, e5}); n != 3 {
		t.Errorf("the events of the members that stay: %d", n)
	}

	// Dissolving: Petra-like outsiders may not, the one who is not in a series gets series_invalid.
	if _, err := s.svc.DissolveOfferingSeries(s.simon, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); code(err) != codes.PermissionDenied {
		t.Errorf("Simon dissolves: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e3}); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("dissolving no series: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: "no-uuid"}); code(err) != codes.InvalidArgument || message(err) != "offering_id" {
		t.Errorf("no UUID: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: key()}); code(err) != codes.NotFound {
		t.Errorf("an offering that does not exist: %v", err)
	}
	gone, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e5})
	if err != nil || gone.Offering.Series != nil || s.count(`SELECT count(*) FROM offering_series`) != 0 || s.count(`SELECT count(*) FROM module_offerings WHERE series_id IS NOT NULL`) != 0 {
		t.Fatalf("dissolving: %v %v", gone, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = $1 AND before_value = '1–5' AND coalesce(after_value, '') = ''`, series.AuditField); n != 1 {
		t.Errorf("the dissolve's audit row: %d", n)
	}
	if s.count(`SELECT count(*) FROM notifications`) != notices {
		t.Error("someone was notified")
	}
}

// UJ-14.E26 (Go side): offerings of two school years, a cancelled offering and a personal one are never linked.
func TestOfferingSeries_otherYearCancelledPersonal(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)

	var next string
	if err := s.pool.QueryRow(t.Context(), `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	saved, err := catalog.NewServiceOn(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil))).SaveEpoch(s.karin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYear()})
	if err != nil {
		t.Fatal(err)
	}
	s.epoch[6] = saved.Epoch.Id
	nextYearOffering := s.offer("Holzwerkstatt I", 6, 4, "", false)
	if _, err := s.link(s.lukas, e2, e3, nextYearOffering); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("an offering of the next school year: %v", err)
	}

	cancelled := s.offer("Holzwerkstatt I", 4, 4, "", true)
	if _, err := s.svc.CancelOffering(s.lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: cancelled}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.link(s.lukas, e2, cancelled); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a cancelled offering: %v", err)
	}
	if _, err := s.link(s.lukas, cancelled, e2); code(err) != codes.FailedPrecondition || message(err) != "cancelled" {
		t.Errorf("a cancelled anchor: %v", err)
	}
	if got, err := s.svc.GetOffering(s.lukas, &epochsv1.GetOfferingRequest{OfferingId: cancelled}); err != nil || len(got.SeriesChoices) != 0 {
		t.Errorf("the form of a cancelled offering: %v %v", got, err)
	}

	personal := s.offer("Holzwerkstatt I", 5, 4, "", false)
	if _, err := s.pool.Exec(t.Context(), `UPDATE module_offerings SET personal_for_student_id = (SELECT student_id FROM students WHERE user_id IS NOT NULL LIMIT 1) WHERE offering_id = $1::uuid`, personal); err != nil {
		t.Fatal(err)
	}
	if _, err := s.link(s.lukas, e2, personal); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a personal offering: %v", err)
	}
	if _, err := s.link(s.karin, personal, e2); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
		t.Errorf("a personal anchor: %v", err)
	}
}

// nextYear are the dates of Epoch 1 of 2027/28.
func nextYear() *epochsv1.EpochDates {
	day := func(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }
	return &epochsv1.EpochDates{
		FirstDay: day(2027, 8, 16), LastDay: day(2027, 10, 1),
		EnrolmentFirstDay: day(2027, 7, 5), EnrolmentLastDay: day(2027, 7, 9), EnrolmentClosesAt: "12:00",
		ClosingFirstDay: day(2027, 9, 27), ClosingLastDay: day(2027, 10, 1),
	}
}

// UJ-14.E26 (Go side): a teacher unlinks or dissolves only offerings she can change, the school admin all; an upper-case ID is
// the same offering.
func TestOfferingSeries_unlinkOnlyWhatIsHers(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	// Simon teaches Epoch 4 of the same module (the school admin offers it for him).
	made, err := s.svc.CreateOffering(s.karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId: s.module, TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.epoch[4], Weekday: 4, FirstWindow: 4, LastWindow: 4}})
	if err != nil {
		t.Fatal(err)
	}
	simons := made.Offering.Id
	if _, err := s.link(s.karin, e2, strings.ToUpper(e3), simons); err != nil {
		t.Fatalf("the school admin links with an upper-case ID: %v", err)
	}
	if s.series(e3) == "" || s.series(simons) == "" {
		t.Fatal("not linked")
	}
	// Lukas may not take Simon's offering out of the series, nor dissolve a series that holds it.
	if _, err := s.link(s.lukas, e2, e3); code(err) != codes.PermissionDenied || message(err) != "not_teacher" {
		t.Errorf("unlinking Simon's offering: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); code(err) != codes.PermissionDenied {
		t.Errorf("dissolving: %v", err)
	}
	if s.series(simons) == "" || s.series(e3) == "" {
		t.Fatal("a refusal changed the series")
	}
	// Lukas's own offering and an upper-case ID of the same set: no change, no error.
	if _, err := s.link(s.lukas, e2, strings.ToUpper(e3), simons); code(err) != codes.PermissionDenied {
		t.Errorf("Lukas links Simon's offering: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.karin, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); err != nil {
		t.Fatalf("the school admin dissolves: %v", err)
	}
	if s.count(`SELECT count(*) FROM offering_series`) != 0 {
		t.Error("the series is still there")
	}
}

// UJ-14.E26 (Go side): an offering of a series keeps its epoch and its audience; the way forward is leaving the series.
func TestOfferingSeries_memberStaysPut(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", false)
	if _, err := s.link(s.lukas, e2, e3); err != nil {
		t.Fatal(err)
	}
	var nextYearEpoch string
	{
		var next string
		if err := s.pool.QueryRow(t.Context(), `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&next); err != nil {
			t.Fatal(err)
		}
		saved, err := catalog.NewServiceOn(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil))).SaveEpoch(s.karin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYear()})
		if err != nil {
			t.Fatal(err)
		}
		nextYearEpoch = saved.Epoch.Id
	}
	move := func(id, epoch, personal string) error {
		got, err := s.svc.GetOffering(s.lukas, &epochsv1.GetOfferingRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		f := got.Offering.Fields
		f.EpochId, f.PersonalForStudentId = epoch, personal
		_, err = s.svc.UpdateOffering(s.lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: f})
		return err
	}
	student := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL LIMIT 1`)
	for name, err := range map[string]error{
		"into an epoch of the series": move(e2, s.epoch[3], ""),
		"into another school year":    move(e3, nextYearEpoch, ""),
		"to a personal offering":      move(e2, s.epoch[2], student),
	} {
		if code(err) != codes.FailedPrecondition || message(err) != "in_series" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An offering outside a series moves freely and may be personal; after leaving the series the member does too.
	if err := move(e4, s.epoch[5], ""); err != nil {
		t.Errorf("an offering in no series: %v", err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); err != nil {
		t.Fatal(err)
	}
	if err := move(e3, s.epoch[4], ""); message(err) != "epoch_fixed" {
		t.Errorf("after leaving the series the released offering keeps its epoch as any: %v", err)
	}
}

// REQ-CUST-ACAD-047 (Go side, locks): somebody who may not change an offering is refused without waiting for its locks, and a
// series that gains a member while a change waits for the offering is locked with it: the check of the right comes before the
// lock, and the series is read again under it.
func TestLockFor_theRightComesBeforeTheLock(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	if _, err := s.link(s.lukas, e2, e3); err != nil {
		t.Fatal(err)
	}
	bg := context.Background()
	holder, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(bg) }()
	if _, err := holder.Exec(bg, `SELECT 1 FROM module_offerings WHERE series_id = $1::uuid ORDER BY offering_id FOR UPDATE`, s.series(e2)); err != nil {
		t.Fatal(err)
	}
	// The time limit is for the case the refusal waits: it then ends with a deadline, not with the refusal.
	ctx, cancel := context.WithTimeout(s.simon, 20*time.Second)
	defer cancel()
	if _, err := s.svc.UpdateOffering(ctx, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: e2}); code(err) != codes.PermissionDenied {
		t.Fatalf("Simon on Lukas's offering while its series is locked: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`); n != 0 {
		t.Fatalf("%d transactions wait for a lock after the refusal", n)
	}
}

// A change of an offering that waits for its lock while the offering joins a series reads the series again under the lock and
// locks its members too: the change then runs with the whole series held.
func TestLockFor_aSeriesThatFormedWhileWaitingIsLockedWithItsMembers(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	bg := context.Background()
	got, err := s.svc.GetOffering(s.lukas, &epochsv1.GetOfferingRequest{OfferingId: e2})
	if err != nil {
		t.Fatal(err)
	}
	holder, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(bg) }()
	if _, err := holder.Exec(bg, `SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid FOR UPDATE`, e2); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.svc.UpdateOffering(s.lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: e2, Fields: got.Offering.Fields})
		done <- err
	}()
	testfx.Eventually(t, "the change waits for the offering", func() bool {
		return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
	})
	// A second transaction holds the other member (a key share, which the series update below does not wait for but the change's update lock does): the change, once the series has formed, must wait for it too.
	member, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = member.Rollback(bg) }()
	var memberPID int
	if err := member.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&memberPID); err != nil {
		t.Fatal(err)
	}
	if _, err := member.Exec(bg, `SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid FOR KEY SHARE`, e3); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(bg, `
		WITH made AS (INSERT INTO offering_series (module_id, academic_year_id, created_at, updated_at)
		              SELECT module_id, (SELECT academic_year_id FROM epochs WHERE epoch_id = o.epoch_id), now(), now()
		              FROM module_offerings o WHERE o.offering_id = $1::uuid RETURNING series_id)
		UPDATE module_offerings SET series_id = (SELECT series_id FROM made) WHERE offering_id IN ($1::uuid, $2::uuid)`, e2, e3); err != nil {
		t.Fatal(err)
	}
	if err := holder.Commit(bg); err != nil {
		t.Fatal(err)
	}
	testfx.Eventually(t, "the change waits for the other member of the series", func() bool {
		return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND $1 = ANY (pg_blocking_pids(pid))`, memberPID) == 1
	})
	if err := member.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the change after the series formed: %v", err)
	}
}

// A cancel and a decision on a cancel request name an offering by a UUID: anything else is INVALID_ARGUMENT before a lock is taken.
func TestCancelOffering_noUUIDLocksNothing(t *testing.T) {
	s := newSeriesSite(t)
	for _, preview := range []bool{false, true} {
		if _, err := s.svc.CancelOffering(s.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: "no-uuid", Preview: preview}); code(err) != codes.InvalidArgument {
			t.Errorf("no UUID (preview %v): %v", preview, err)
		}
	}
}

// An offering that does not exist locks nothing and is no error here: the caller answers NOT_FOUND (the lock of a cancel request on
// a target that is gone, the series lock of an unknown anchor).
func TestLockSeriesOf_unknownOfferingLocksNothing(t *testing.T) {
	s := newSeriesSite(t)
	bg := context.Background()
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(bg) }()
	const unknown = "00000000-0000-4000-8000-000000000009"
	if err := offerings.LockSeriesOf(bg, tx, unknown); err != nil {
		t.Errorf("LockSeriesOf: %v", err)
	}
	if err := offerings.LockSeriesCommand(bg, tx, unknown); err != nil {
		t.Errorf("LockSeriesCommand: %v", err)
	}
}
