package offerings_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The week programme (slice 2A.10; UJ-14.S24, E16, E19, E20; DATA-MODEL §4).

func TestWeekProgramme(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simon := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	student := s.as(s.only(authz.RoleStudentOS, 0))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)

	created, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: 4, LastWindow: 5}})
	if err != nil {
		t.Fatal(err)
	}
	o := created.Offering

	// One entry per school week of Epoch 2 (8, 26.10. to 18.12.2026); the last is the closing week;
	// on 2026-10-06 none is current.
	got, err := s.svc.GetWeekProgramme(lukas, &epochsv1.GetWeekProgrammeRequest{OfferingId: o.Id})
	if err != nil || len(got.Weeks) != 8 {
		t.Fatalf("weeks: %v %v", got, err)
	}
	if w := got.Weeks[0]; w.WeekStart != "2026-10-26" || w.WeekEnd != "2026-10-30" || w.Position != 1 || w.Closing || w.Current {
		t.Errorf("week 1: %v", w)
	}
	if w := got.Weeks[7]; w.WeekStart != "2026-12-14" || !w.Closing || w.Position != 8 {
		t.Errorf("week 8: %v", w)
	}

	notices := s.count(`SELECT count(*) FROM notifications`)
	save := func(ctx context.Context, weeks ...*epochsv1.SavedWeek) (*epochsv1.SaveWeekProgrammeResponse, error) {
		return s.svc.SaveWeekProgramme(ctx, &epochsv1.SaveWeekProgrammeRequest{IdempotencyKey: key(), OfferingId: o.Id, Weeks: weeks})
	}
	week := func(start string, t *epochsv1.WeekTexts) *epochsv1.SavedWeek {
		return &epochsv1.SavedWeek{WeekStart: start, Texts: t}
	}

	// UJ-14.S24: weeks 1 and 8, saved in the draft; the school admin adds a topic to week 2 (she sends
	// the whole programme, as the form does).
	one := &epochsv1.WeekTexts{Topic: " Messen und Anreissen ", Input: "Werkzeuge kennenlernen", Tasks: "Brett nach Plan anreissen", HandIn: "Anriss zeigen", TimeNeeded: "1 h"}
	eight := &epochsv1.WeekTexts{Topic: "Lernkontrolle", HandIn: "Werkstück abgeben"}
	if _, err := save(lukas, week("2026-10-26", one), week("2026-12-14", eight), week("2026-11-02", &epochsv1.WeekTexts{Topic: "  "})); err != nil {
		t.Fatal(err)
	}
	two := &epochsv1.WeekTexts{Topic: "Werkzeugpflege"}
	saved, err := save(karin, week("2026-10-26", one), week("2026-11-02", two), week("2026-12-14", eight))
	if err != nil || saved.Weeks[0].Texts.Topic != "Messen und Anreissen" || saved.Weeks[1].Texts.Topic != "Werkzeugpflege" || saved.Weeks[7].Texts.HandIn != "Werkstück abgeben" {
		t.Fatalf("saved: %v %v", saved, err)
	}
	if n := s.count(`SELECT count(*) FROM offering_weeks WHERE offering_id = $1::uuid`, o.Id); n != 3 {
		t.Errorf("%d rows stored (a week without text is not stored)", n)
	}
	// Nobody is told, and the module's texts and the topic are unchanged.
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Errorf("%d notices", n-notices)
	}
	if got, _ := s.svc.GetOffering(lukas, &epochsv1.GetOfferingRequest{OfferingId: o.Id}); got.Offering.Fields.Topic != "" {
		t.Errorf("the topic changed")
	}

	// UJ-14.E19: 201 characters in week 3 save nothing; 200 save both weeks. Also released, with enrolments allowed.
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); err != nil {
		t.Fatal(err)
	}
	third := func(n int) *epochsv1.SavedWeek {
		return week("2026-11-09", &epochsv1.WeekTexts{Tasks: strings.Repeat("a", n)})
	}
	fourth := week("2026-11-16", &epochsv1.WeekTexts{Topic: "Hobeln"})
	if _, err := save(lukas, one0(one), third(201), fourth); code(err) != codes.InvalidArgument || message(err) != "week:3:tasks" {
		t.Errorf("201 characters: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM offering_weeks WHERE offering_id = $1::uuid`, o.Id); n != 3 {
		t.Errorf("a refused save stored %d rows", n)
	}
	saved, err = save(lukas, one0(one), third(200), fourth)
	if err != nil || len(saved.Weeks[2].Texts.Tasks) != 200 || saved.Weeks[3].Texts.Topic != "Hobeln" {
		t.Fatalf("200 characters: %v %v", saved, err)
	}

	// A week that is no week of the epoch, or listed twice: INVALID_ARGUMENT "week".
	for name, w := range map[string][]*epochsv1.SavedWeek{
		"not a monday": {week("2026-10-27", one)},
		"outside":      {week("2026-12-21", one)},
		"not a date":   {week("x", one)},
		"listed twice": {week("2026-10-26", one), week("2026-10-26", one)},
	} {
		if _, err := save(lukas, w...); code(err) != codes.InvalidArgument || message(err) != "week" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// UJ-14.E20: Simon does not teach it; the programme is unchanged. Students and an unknown
	// offering; a student reads it, today marks the current week (2026-10-27).
	before := s.count(`SELECT count(*) FROM offering_weeks WHERE offering_id = $1::uuid`, o.Id)
	if _, err := save(simon, week("2026-10-26", &epochsv1.WeekTexts{Topic: "x"})); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	if s.count(`SELECT count(*) FROM offering_weeks WHERE offering_id = $1::uuid`, o.Id) != before {
		t.Errorf("the programme changed")
	}
	if _, err := s.svc.SaveWeekProgramme(lukas, &epochsv1.SaveWeekProgrammeRequest{IdempotencyKey: key(), OfferingId: uuid.New().String()}); code(err) != codes.NotFound {
		t.Errorf("unknown offering: %v", err)
	}
	if _, err := s.svc.SaveWeekProgramme(lukas, &epochsv1.SaveWeekProgrammeRequest{IdempotencyKey: key(), OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("bad ID: %v", err)
	}
	if got, err := s.svc.GetWeekProgramme(student, &epochsv1.GetWeekProgrammeRequest{OfferingId: o.Id}); err != nil || got.Weeks[0].Texts.Topic != "Messen und Anreissen" {
		t.Errorf("a student reads it: %v %v", got, err)
	}
	if _, err := s.svc.GetWeekProgramme(student, &epochsv1.GetWeekProgrammeRequest{OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("bad ID read: %v", err)
	}
	// A draft is NOT_FOUND to a student.
	draft, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 2, FirstWindow: 4, LastWindow: 5}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.GetWeekProgramme(student, &epochsv1.GetWeekProgrammeRequest{OfferingId: draft.Offering.Id}); code(err) != codes.NotFound {
		t.Errorf("a draft for a student: %v", err)
	}

	// UJ-14.E16: copied into Epoch 3, which has 7 weeks: weeks 1 to 4 by position, week 8 dropped and
	// named; the source is unchanged and nobody is told.
	if _, err := save(lukas, week("2026-10-26", one), week("2026-11-02", two), week("2026-12-14", eight)); err != nil {
		t.Fatal(err)
	}
	copied, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: epoch3})
	if err != nil {
		t.Fatal(err)
	}
	if copied.TargetWeeks != 7 || len(copied.DroppedWeeks) != 1 || copied.DroppedWeeks[0].Position != 8 || copied.DroppedWeeks[0].Topic != "Lernkontrolle" {
		t.Fatalf("dropped: %v", copied)
	}
	cp, err := s.svc.GetWeekProgramme(lukas, &epochsv1.GetWeekProgrammeRequest{OfferingId: copied.Offering.Id})
	if err != nil || len(cp.Weeks) != 7 || cp.Weeks[0].WeekStart != "2027-01-04" || cp.Weeks[0].Texts.Topic != "Messen und Anreissen" ||
		cp.Weeks[1].Texts.Topic != "Werkzeugpflege" || cp.Weeks[2].Texts.Topic != "" || cp.Weeks[6].Texts.Topic != "" {
		t.Fatalf("copy: %v %v", cp, err)
	}
	if n := s.count(`SELECT count(*) FROM offering_weeks WHERE offering_id = $1::uuid`, o.Id); n != 3 {
		t.Errorf("the source has %d rows", n)
	}
	// Cancelled offerings are not edited.
	if _, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := save(lukas); code(err) != codes.FailedPrecondition {
		t.Errorf("cancelled: %v", err)
	}

	// Without a session, and with the database down.
	if _, err := s.svc.GetWeekProgramme(context.Background(), &epochsv1.GetWeekProgrammeRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session read: %v", err)
	}
	if _, err := s.svc.SaveWeekProgramme(context.Background(), &epochsv1.SaveWeekProgrammeRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session save: %v", err)
	}
	s.pool.Close()
	if _, err := s.svc.GetWeekProgramme(lukas, &epochsv1.GetWeekProgrammeRequest{OfferingId: o.Id}); code(err) != codes.Internal {
		t.Errorf("read, database down: %v", err)
	}
	if _, err := save(lukas); code(err) != codes.Internal {
		t.Errorf("save, database down: %v", err)
	}
}

func one0(t *epochsv1.WeekTexts) *epochsv1.SavedWeek {
	return &epochsv1.SavedWeek{WeekStart: "2026-10-26", Texts: t}
}

// SchoolWeeks is the Mondays of an epoch's school weeks (slice 2E.5: the columns of the control sheet).
func TestSchoolWeeks(t *testing.T) {
	s := newSite(t)
	weeks, err := offerings.SchoolWeeks(context.Background(), s.pool, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`))
	if err != nil || len(weeks) != 8 || weeks[0].Format("2006-01-02") != "2026-10-26" || weeks[7].Format("2006-01-02") != "2026-12-14" {
		t.Fatalf("Epoch 2: %v %v", weeks, err)
	}
	if weeks, err = offerings.SchoolWeeks(context.Background(), s.pool, uuid.New().String()); err != nil || len(weeks) != 0 {
		t.Fatalf("unknown epoch: %v %v", weeks, err)
	}
	s.pool.Close()
	if _, err = offerings.SchoolWeeks(context.Background(), s.pool, uuid.New().String()); err == nil {
		t.Fatal("a closed database answers an error")
	}
}
