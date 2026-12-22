package people_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// follower collects what a feature that writes about the children is told.
type follower struct {
	form, days []string
	err        error
}

func (f *follower) follow(_ context.Context, _ pgx.Tx, _ time.Time, form, days []string) error {
	f.form, f.days = append(f.form, form...), append(f.days, days...)
	return f.err
}

var yes, no = true, false

// The office opened the form before the coach ticked *Vorname statt sie/er*, and saves another field after it: the tick stays, and so does the
// day when only the tick is sent (REQ-CUST-GOV-046). A roster file fills the tick only while nobody ever decided about it.
func TestReportFacts_twoWriters(t *testing.T) {
	s := newSite(t)
	office, nora, ctx := s.as("UP-12"), s.nora(), context.Background()
	now := time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)
	tick := func(on bool) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			return people.SetFirstNameForm(ctx, tx, now, now, nil, people.Actor{}, nora, on)
		}); err != nil {
			t.Fatal(err)
		}
	}
	tick(true)
	req := norahUpdate(1, "Norah", nil)
	req.Id, req.ReportFacts = nora, &corev1.ReportFacts{EnteredOn: &commonv1.LocalDate{Year: 2024, Month: 8, Day: 19}}
	if _, err := s.svc.UpdateStudent(office, req); err != nil {
		t.Fatal(err)
	}
	if p := s.person(nora); !p.ReportFirstName || p.EnteredOn.GetYear() != 2024 {
		t.Errorf("after the office saved the day: tick %t, day %v", p.ReportFirstName, p.EnteredOn)
	}
	tick(false)
	if p := s.person(nora); p.ReportFirstName || p.EnteredOn.GetYear() != 2024 {
		t.Errorf("after the coach took the tick away: tick %t, day %v", p.ReportFirstName, p.EnteredOn)
	}
	if got, err := people.FillReportFacts(ctx, s.pool, nora, people.ReportFacts{FirstName: true}, true); err != nil || got != nil || s.person(nora).ReportFirstName {
		t.Errorf("the roster ticked again what somebody took away: %v, %v", got, err)
	}
}

// UJ-02.S83 (Go; REQ-CUST-GOV-046): the office sets the tick and the day of entry; the audit trail says of the tick only that it changed, a
// teacher reads the day but never the tick, nobody is told, and the features that write about the child follow.
func TestReportFacts(t *testing.T) {
	s := newSite(t)
	f, hooks := &follower{}, &people.Hooks{}
	hooks.AddReportFollower(f.follow)
	s.svc.WithHooks(hooks)
	office, nora := s.as("UP-12"), s.nora()
	update := func(n int, facts *corev1.ReportFacts) error {
		req := norahUpdate(n, "Norah", nil)
		req.Id, req.ReportFacts = nora, facts
		_, err := s.svc.UpdateStudent(office, req)
		return err
	}
	if p := s.person(nora); p.ReportFirstName || p.EnteredOn != nil {
		t.Fatalf("before: %v", p)
	}
	day := &commonv1.LocalDate{Year: 2024, Month: 8, Day: 19}
	if err := update(1, &corev1.ReportFacts{FirstName: &yes, EnteredOn: day}); err != nil {
		t.Fatal(err)
	}
	if p := s.person(nora); !p.ReportFirstName || p.EnteredOn.GetYear() != 2024 || p.EnteredOn.GetDay() != 19 {
		t.Errorf("%v", p)
	}
	if !slices.Equal(f.form, []string{nora}) || f.days != nil {
		t.Errorf("told of %v and %v", f.form, f.days)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND action = 'PERSON_UPDATED' AND field = 'report_first_name' AND before_value IS NULL AND after_value = 'CHANGED'`, nora); n != 1 {
		t.Errorf("%d audit rows of the tick", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND field = 'entered_on' AND after_value = '2024-08-19'`, nora); n != 1 {
		t.Errorf("%d audit rows of the day", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices", n)
	}
	// A teacher reads the page with the day and without the tick.
	got, err := s.svc.GetPerson(s.as("UP-04"), &corev1.GetPersonRequest{Id: nora})
	if err != nil || got.Person.ReportFirstName || got.Person.EnteredOn.GetYear() != 2024 {
		t.Errorf("a teacher reads %v, %v", got.GetPerson(), err)
	}
	// Without the message both stay; saved again nothing changes; the day alone tells of the day alone.
	*f = follower{}
	for n, facts := range []*corev1.ReportFacts{nil, {}, {FirstName: &yes, EnteredOn: day}} {
		if err := update(n+2, facts); err != nil {
			t.Fatal(err)
		}
	}
	if f.form != nil || f.days != nil {
		t.Errorf("nothing changed, but told of %v and %v", f.form, f.days)
	}
	if err := update(14, &corev1.ReportFacts{NoEnteredOn: true}); err != nil {
		t.Fatal(err)
	}
	if p := s.person(nora); p.EnteredOn != nil || f.form != nil || !slices.Equal(f.days, []string{nora}) {
		t.Errorf("%v, told of %v and %v", p.EnteredOn, f.form, f.days)
	}
	for _, d := range []*commonv1.LocalDate{{Year: 2024, Month: 2, Day: 30}, {Year: 1949, Month: 1, Day: 1}, {Year: 2199, Month: 1, Day: 1}} {
		if err := update(5, &corev1.ReportFacts{EnteredOn: d}); code(err) != codes.InvalidArgument {
			t.Errorf("%v: %v", d, err)
		}
	}
	// A feature that cannot follow keeps the change from being saved.
	f.err = errors.New("the feature is broken")
	if err := update(6, &corev1.ReportFacts{FirstName: &no}); code(err) != codes.Internal || !s.person(nora).ReportFirstName {
		t.Errorf("%v", err)
	}
	f.err = nil
	// A corrected name is another form of the texts; taking the correction back too.
	*f = follower{}
	req := norahUpdate(7, "Nora", map[string]string{"first_name": "Tippfehler im Verzeichnis"})
	req.Id = nora
	if _, err := s.svc.UpdateStudent(office, req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.RemoveCorrection(office, &corev1.RemoveCorrectionRequest{IdempotencyKey: key(8), Id: nora, Field: "first_name"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.form, []string{nora, nora}) {
		t.Errorf("told of %v", f.form)
	}
}

// What the roster may bring fills only what is empty, and the dry run writes nothing (DATA-MODEL, Roster files).
func TestFillReportFacts(t *testing.T) {
	s := newSite(t)
	leo, ctx := s.student("Leo", "Keller"), context.Background()
	file := people.ReportFacts{FirstName: true, EnteredOn: "2021-08-16"}
	for _, step := range []struct {
		write bool
		want  []string
	}{{false, []string{"report_first_name", "entered_on"}}, {true, []string{"report_first_name", "entered_on"}}, {true, nil}} {
		got, err := people.FillReportFacts(ctx, s.pool, leo, file, step.write)
		if err != nil || !slices.Equal(got, step.want) {
			t.Errorf("%+v: %v, %v", step, got, err)
		}
	}
	if got, err := people.FillReportFacts(ctx, s.pool, leo, people.ReportFacts{EnteredOn: "2020-08-16"}, true); err != nil || got != nil {
		t.Errorf("the file replaced the day of the school: %v, %v", got, err)
	}
	if _, err := people.FillReportFacts(ctx, s.pool, "00000000-0000-0000-0000-000000000001", file, true); !errors.Is(err, people.ErrNotFound) {
		t.Error(err)
	}
	now := time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)
	if _, err := people.SetReportFacts(ctx, s.pool, now, now, people.Actor{}, "x", people.ReportFactsChange{FirstName: &yes}); !errors.Is(err, people.ErrNotFound) {
		t.Error(err)
	}
}
