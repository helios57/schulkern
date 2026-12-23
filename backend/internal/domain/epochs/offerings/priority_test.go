package offerings_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func byGrades(grades ...int32) *epochsv1.PlacePriority {
	return &epochsv1.PlacePriority{Rule: epochsv1.PriorityRule_PRIORITY_RULE_GRADES, Grades: grades}
}

// UJ-02.S116, E108; REQ-CUST-ACAD-090: an offering is made with a rule of its own, a change is told with the names of the grades and
// audited, and a copy, the school's default and nobody are told apart.
func TestPriority_ofAnOffering(t *testing.T) {
	s := newFormSite(t)
	s.exec(`INSERT INTO grade_labels (grade, label) VALUES (11, '11H')`)
	nobody := &epochsv1.PlacePriority{Rule: epochsv1.PriorityRule_PRIORITY_RULE_NONE}
	if _, err := s.create(&epochsv1.OfferingFields{MaxParticipants: 2, Priority: byGrades()}); code(err) != codes.InvalidArgument || message(err) != "priority" {
		t.Errorf("no grade: %v", err)
	}
	o, err := s.create(&epochsv1.OfferingFields{MaxParticipants: 2, Priority: byGrades(11, 10, 11)})
	if err != nil || !slices.Equal(o.PriorityGrades, []int32{10, 11}) || !slices.Equal(o.Fields.Priority.Grades, []int32{10, 11}) || o.PriorityFixed {
		t.Fatalf("a rule from the start: %v %v", o, err)
	}
	copied, err := s.svc.CopyOffering(s.as(s.teacher), &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)})
	if err != nil || !slices.Equal(copied.Offering.PriorityGrades, []int32{10, 11}) {
		t.Errorf("the copy: %v %v", copied, err)
	}
	if _, err := s.svc.ReleaseOffering(s.as(s.teacher), &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); err != nil {
		t.Fatal(err)
	}
	student := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY student_id LIMIT 1`)
	s.enrol(student, s.epoch, o.Id, "REQUESTED")
	set := func(p *epochsv1.PlacePriority) (*epochsv1.Offering, error) {
		got, err := s.change(o, func(f *epochsv1.OfferingFields) { f.Priority = p }, &epochsv1.UpdateOfferingRequest{})
		return got.GetOffering(), err
	}
	got, err := set(nobody)
	if err != nil || len(got.PriorityGrades) != 0 || got.Fields.Priority.Rule != nobody.Rule {
		t.Fatalf("nobody: %v %v", got, err)
	}
	account := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, student)
	params, n := s.params(offerings.KindOfferingChanged, account)
	if n != 1 {
		t.Fatalf("%d notices to the student", n)
	}
	render := offerings.Renderers()[offerings.KindOfferingChanged].Render
	if text := render(i18n.DeCH, notify.View{Params: params}).What; !strings.Contains(text, "Vortritt für Klassenstufen: OS 8, 11H → niemand") {
		t.Errorf("the notice: %q", text)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE related_id = $1::uuid AND before_value = 'priority=10,11' AND after_value = 'priority='`, o.Id); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// A priority that goes with the maximum is no news of its own; without a maximum there is none.
	if _, err := set(byGrades(9)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.change(o, func(f *epochsv1.OfferingFields) { f.Priority, f.MaxParticipants = byGrades(9), 0 }, &epochsv1.UpdateOfferingRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, n := s.params(offerings.KindOfferingChanged, account); n != 2 {
		t.Errorf("%d notices after the maximum went", n)
	}
	// A failed write keeps the rule.
	undo := s.plant("module_offerings", "UPDATE", "NEW.priority_grades IS DISTINCT FROM OLD.priority_grades")
	if _, err := set(nobody); code(err) != codes.Internal {
		t.Errorf("a failed write: %v", err)
	}
	undo()
}

// The built-in names of the grades in a notice, by the reader's language.
func TestPriority_gradeNames(t *testing.T) {
	for l, want := range map[i18n.Locale]string{
		i18n.DeCH: "Spielgruppe, Kindergarten, 3. Klasse, OS 9, 10. Schuljahr, 11H",
		i18n.FrCH: "Groupe de jeu, École enfantine, 3e classe, CO 9, 10e année, 11H",
	} {
		if got := offerings.GradeNames(l, "0,2,5,11,12,11:11H"); got != want {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// UJ-02.S117: a save on one offering of a whole-year series writes the rule on all of them.
func TestPriority_ofASeries(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	s.exec(`UPDATE module_offerings SET max_participants = 5 WHERE offering_id = ANY($1::uuid[])`, []string{e2, e3})
	if _, err := s.svc.SaveOfferingSeries(s.lukas, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true}); err != nil {
		t.Fatal(err)
	}
	read := func(id string) *epochsv1.Offering {
		t.Helper()
		got, err := s.svc.GetOffering(s.lukas, &epochsv1.GetOfferingRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		return got.Offering
	}
	f := read(e3).Fields
	f.Priority = byGrades(11)
	if _, err := s.svc.UpdateOffering(s.lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: e3, Fields: f}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{e2, e3} {
		if got := read(id).PriorityGrades; !slices.Equal(got, []int32{11}) {
			t.Errorf("an offering of the series: %v", got)
		}
	}
	s.exec(`UPDATE offering_series SET settled_at = '2026-10-09' WHERE series_id = (SELECT series_id FROM module_offerings WHERE offering_id = $1::uuid)`, e2)
	f.Priority = byGrades(9)
	if _, err := s.svc.UpdateOffering(s.lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: e3, Fields: f}); code(err) != codes.FailedPrecondition || message(err) != "drawn" {
		t.Errorf("after the draw of the series: %v", err)
	}
	// An offering that joins later has what the series was settled with, and each keeps it when the series is dissolved.
	e4 := s.offer("Holzwerkstatt I", 4, 4, "", true)

	f.Priority = nil
	if _, err := s.svc.UpdateOffering(s.lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: e3, Fields: f}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SaveOfferingSeries(s.lukas, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3, e4}, WholeYear: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.DissolveOfferingSeries(s.lukas, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{e2, e3, e4} {
		if got := read(id); !got.PriorityFixed || !slices.Equal(got.PriorityGrades, []int32{11}) {
			t.Errorf("after the series: fixed %v, %v", got.PriorityFixed, got.PriorityGrades)
		}
	}
}
