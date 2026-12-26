package familyform_test

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func day(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

// at sets the clock to a time of November or December 2026 and runs what is due, as the server does when it starts again.
func (s *site) at(month time.Month, d, hour int) {
	s.t.Helper()
	s.clock.Set(time.Date(2026, month, d, hour, 0, 0, 0, clock.Zurich))
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	if err := s.svc.Start(context.Background(), r); err != nil {
		s.t.Fatal(err)
	}
	if _, err := r.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) save(who string, c *corev1.FamilyFormCheck, end bool) (*corev1.SaveFamilyFormCheckResponse, error) {
	return s.svc.SaveFamilyFormCheck(s.as(who), &corev1.SaveFamilyFormCheckRequest{IdempotencyKey: key(), Check: c, End: end})
}

func (s *site) check(who string) *corev1.GetFamilyFormCheckResponse {
	s.t.Helper()
	out, err := s.svc.GetFamilyFormCheck(s.as(who), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func openOf(c *corev1.GetFamilyFormCheckResponse, id string) *corev1.FamilyFormOpen {
	for _, o := range c.Open {
		if o.StudentId == id {
			return o
		}
	}
	return nil
}

// got counts the notices of a kind that a person has about a child.
func (s *site) got(kind, name, student string) string {
	return s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid`, kind, s.user(name), student)
}

// UJ-17.S190, S191: the school admin starts the check, every family with custody hears of it, the program reminds a week before and on the day, each exactly
// once, also when the server was down on the day itself, and whoever has confirmed hears nothing more.
func TestCheck_reminds(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.at(time.November, 18, 9)
	s.eq("nothing before the first check", s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1`, familyform.JobDaily), "0")
	s.eq("no notice", s.told(familyform.KindEntry), "")
	if c := s.check(karin); c.Check != nil || !c.MayChange || len(c.Open) != 0 {
		t.Errorf("before the first check: %v", c)
	}
	out, err := s.save(karin, &corev1.FamilyFormCheck{Deadline: day(2026, 12, 11), RemindDays: []int32{0, 7, 7}, EntryDays: 14}, false)
	if err != nil || out.Children == 0 || out.Guardians == 0 {
		t.Fatalf("starting: %v, %v", out, err)
	}
	s.eq("Sandra", s.got(familyform.KindDue, sandra, s.mael), "1")
	s.eq("Reto", s.got(familyform.KindDue, reto, s.mael), "1")
	c := s.check(andrea)
	if c.MayChange || c.Asked != out.Children || c.Confirmed != 0 || int32(len(c.Open)) != out.Children || !slices.Equal(c.Check.RemindDays, []int32{7, 0}) || c.Check.StartedByName != karin {
		t.Errorf("the office: %v", c.Check)
	}
	if o := openOf(c, s.mael); o == nil || len(o.Guardians) != 2 || o.Entered || o.ClassName == "" || len(c.Levels) == 0 {
		t.Errorf("Mael: %v", o)
	}
	if d := s.form(sandra, s.mael).State.Deadline; d.GetDay() != 11 {
		t.Errorf("she reads the deadline: %v", d)
	}

	s.at(time.December, 3, 9)
	s.eq("eight days before", s.told(familyform.KindReminder), "")
	// The server is down from the fourth to the sixth: the reminder of the fourth comes when it runs again, once.
	s.at(time.December, 6, 9)
	s.eq("a week before", s.got(familyform.KindReminder, sandra, s.mael), "1")
	s.at(time.December, 6, 10)
	s.at(time.December, 7, 9)
	s.at(time.December, 10, 9)
	s.eq("once", s.got(familyform.KindReminder, sandra, s.mael), "1")
	s.mustConfirm(sandra, 0)
	if c := s.check(andrea); openOf(c, s.mael) != nil || c.Confirmed != 1 {
		t.Errorf("one parent is enough: %d", c.Confirmed)
	}
	s.at(time.December, 11, 9)
	s.eq("on the day, not the one who has confirmed", s.got(familyform.KindReminder, reto, s.mael), "1")
	s.eq("on the day", s.got(familyform.KindReminder, mirjam, leo), "2")
	s.at(time.December, 12, 9)
	s.at(time.December, 20, 9)
	s.eq("after it by hand alone", s.got(familyform.KindReminder, mirjam, leo), "2")

	// By hand, from the list.
	by, err := s.svc.RemindFamilyForms(s.as(andrea), &corev1.RemindFamilyFormsRequest{IdempotencyKey: key(), StudentIds: []string{leo, s.mael}})
	if err != nil || by.Children+by.Unreached != 1 {
		t.Fatalf("by hand: %v, %v", by, err)
	}
	s.eq("Leo's mother", s.got(familyform.KindReminder, mirjam, leo), "3")
	s.eq("not Mael's, who is done", s.got(familyform.KindReminder, reto, s.mael), "1")
	if o := openOf(s.check(andrea), leo); o.RemindedAt == nil {
		t.Error("the list says when")
	}
	_, err = s.svc.RemindFamilyForms(s.as(andrea), &corev1.RemindFamilyFormsRequest{IdempotencyKey: key()})
	want(t, "nobody", err, codes.InvalidArgument, "student_ids")
	_, err = s.svc.RemindFamilyForms(s.as(andrea), &corev1.RemindFamilyFormsRequest{IdempotencyKey: key(), StudentIds: []string{"x"}})
	want(t, "no child", err, codes.InvalidArgument, "student_ids")
}

// Two servers that run the job at the same moment send one reminder.
func TestCheck_twoRunnersRemindOnce(t *testing.T) {
	s := newSite(t)
	if _, err := s.save(karin, &corev1.FamilyFormCheck{Deadline: day(2026, 11, 25), RemindDays: []int32{3}, EntryDays: 14}, false); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 11, 22, 9, 0, 0, 0, clock.Zurich))
	s.exec(`INSERT INTO background_jobs (feature, kind, payload, status, run_at, created_at) SELECT 'core', $1, '', 'QUEUED', $2, $2 FROM generate_series(1, 3)`, familyform.JobDaily, s.clock.Now())
	done := make(chan error, 2)
	for range 2 {
		r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
		if err := s.svc.Start(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		go func() { _, err := r.RunDue(context.Background()); done <- err }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	s.eq("once", s.got(familyform.KindReminder, sandra, s.mael), "1")
}

// UJ-17.S190, E190: another deadline is told to those who still owe their answer; the end asks nobody any more; one runs at a time, and the rights.
// @UJ-17.E190
func TestCheck_changesAndEnds(t *testing.T) {
	s := newSite(t)
	good := func() *corev1.FamilyFormCheck {
		return &corev1.FamilyFormCheck{Deadline: day(2026, 12, 11), RemindDays: []int32{7, 0}, EntryDays: 14}
	}
	for what, x := range map[string]struct {
		field  string
		change func(c *corev1.FamilyFormCheck)
	}{
		"today":              {"deadline", func(c *corev1.FamilyFormCheck) { c.Deadline = day(2026, 11, 18) }},
		"no day":             {"deadline", func(c *corev1.FamilyFormCheck) { c.Deadline = nil }},
		"in two years":       {"deadline", func(c *corev1.FamilyFormCheck) { c.Deadline = day(2028, 11, 18) }},
		"after the deadline": {"remind_days", func(c *corev1.FamilyFormCheck) { c.RemindDays = []int32{-1} }},
		"too many":           {"remind_days", func(c *corev1.FamilyFormCheck) { c.RemindDays = []int32{1, 2, 3, 4, 5, 6} }},
		"no time at entry":   {"entry_days", func(c *corev1.FamilyFormCheck) { c.EntryDays = 0 }},
		"no such check":      {"check_id", func(c *corev1.FamilyFormCheck) { c.Id = "x" }},
	} {
		c := good()
		x.change(c)
		_, err := s.save(karin, c, false)
		want(t, what, err, codes.InvalidArgument, x.field)
	}
	c := good()
	c.Id = key()
	_, err := s.save(karin, c, false)
	want(t, "unknown", err, codes.NotFound, "check")
	if _, err := s.save(karin, good(), false); err != nil {
		t.Fatal(err)
	}
	_, err = s.save(karin, good(), false)
	want(t, "a second one", err, codes.FailedPrecondition, "open")

	s.clock.Set(s.clock.Now().Add(time.Minute))
	s.mustConfirm(sandra, 0)
	now := s.check(karin).Check
	now.Deadline, now.RemindDays = day(2026, 12, 18), nil
	out, err := s.save(karin, now, false)
	if err != nil || out.Children != s.check(karin).Asked-1 {
		t.Fatalf("another deadline: %v, %v", out, err)
	}
	s.eq("Leo's mother hears of it", s.got(familyform.KindDue, mirjam, s.student("Leo", "Keller")), "2")
	s.eq("Mael's is confirmed", s.got(familyform.KindDue, sandra, s.mael), "1")
	_, err = s.save(karin, now, false)
	want(t, "an old page", err, codes.Aborted, "stale")
	s.at(time.December, 18, 9)
	s.eq("no reminders chosen", s.told(familyform.KindReminder), "")

	last := s.check(karin).Check
	if _, err := s.save(karin, last, true); err != nil {
		t.Fatal(err)
	}
	if c := s.check(karin); c.Check.EndedAt == nil || len(c.Open) != 0 || c.Asked != 0 {
		t.Errorf("after the end: %v", c)
	}
	if s.form(sandra, s.mael).State.Deadline != nil {
		t.Error("nobody owes anything")
	}
	_, err = s.save(karin, last, true)
	want(t, "ended already", err, codes.NotFound, "check")
	s.eq("the trail", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'FAMILY_FORM_CHANGED'`), "3")
	if _, err := s.save(karin, &corev1.FamilyFormCheck{Deadline: day(2027, 6, 30), EntryDays: 10}, false); err != nil {
		t.Errorf("the next one: %v", err)
	}
}

// UJ-17.S191, E190: a child who comes during a check, one who left, one whose mother is on the staff, and one whom a pickup restriction keeps from her father.
func TestCheck_comingAndLeaving(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	period := s.text(`SELECT active_period::text FROM student_enrollments WHERE student_id = $1::uuid`, leo)
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-08-20', '2026-10-01') WHERE student_id = $1::uuid`, leo)
	if _, err := s.save(karin, &corev1.FamilyFormCheck{Deadline: day(2026, 11, 27), RemindDays: []int32{0}, EntryDays: 14}, false); err != nil {
		t.Fatal(err)
	}
	s.eq("she has left", s.got(familyform.KindDue, mirjam, leo), "0")
	// She comes back: a new family gets the form on the next morning, with the days for new ones.
	s.exec(`UPDATE student_enrollments SET active_period = $2::daterange WHERE student_id = $1::uuid`, leo, period)
	s.at(time.November, 19, 9)
	s.at(time.November, 20, 9)
	s.eq("the form at entry, once", s.got(familyform.KindEntry, mirjam, leo), "1")
	o := openOf(s.check(andrea), leo)
	if o == nil || !o.Entered || o.Deadline.GetDay() != 3 || o.Deadline.GetMonth() != 12 {
		t.Fatalf("Leo: %v", o)
	}
	// The end of the check leaves what the new family owes.
	if _, err := s.save(karin, s.check(karin).Check, true); err != nil {
		t.Fatal(err)
	}
	if c := s.check(andrea); len(c.Open) != 1 || c.Open[0].StudentId != leo {
		t.Errorf("after the end: %v", c.Open)
	}
	s.at(time.December, 3, 9)
	s.eq("reminded on her day", s.got(familyform.KindReminder, mirjam, leo), "1")

	// The secretary is Leo's mother: she neither sees nor reminds her own family.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user(mirjam), int32(authz.RoleSecretary))
	if c := s.check(mirjam); len(c.Open) != 0 {
		t.Errorf("her own child: %v", c.Open)
	}
	if by, err := s.svc.RemindFamilyForms(s.as(mirjam), &corev1.RemindFamilyFormsRequest{IdempotencyKey: key(), StudentIds: []string{leo}}); err != nil || by.Children != 0 {
		t.Errorf("reminding herself: %v, %v", by, err)
	}
	// A child who leaves owes nothing, and nobody is reminded of her.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-04') WHERE student_id = $1::uuid`, leo)
	s.at(time.December, 5, 9)
	if c := s.check(andrea); len(c.Open) != 0 {
		t.Errorf("she left: %v", c.Open)
	}
	// She comes back within the year: she is new again, although she was asked before.
	s.clock.Set(time.Date(2026, 12, 6, 3, 30, 0, 0, clock.Zurich))
	if err := familyform.Maintain(context.Background(), s.pool, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2026-12-14,2027-07-03)', grade, class_id FROM student_enrollments WHERE student_id = $1::uuid`, leo)
	s.at(time.December, 14, 9)
	s.eq("asked again", s.got(familyform.KindEntry, mirjam, leo), "2")
	if o := openOf(s.check(andrea), leo); o == nil || o.Deadline.GetDay() != 28 {
		t.Errorf("she is back: %v", o)
	}
}

// printed is a piece of a line as the sheet holds it.
func printed(s string) string { return strings.Trim(string(pdf.Literal(s)), "()") }

// paper collects the pieces of the sheet.
type paper struct {
	grpc.ServerStream
	ctx  context.Context
	name string
	data []byte
}

func (p *paper) Context() context.Context { return p.ctx }
func (p *paper) Send(r *corev1.PrintFamilyFormResponse) error {
	p.name, p.data = p.name+r.FileName, append(p.data, r.Data...)
	return nil
}

func (s *site) print(who, student, guardian string) (string, string, error) {
	p := &paper{ctx: s.as(who)}
	err := s.svc.PrintFamilyForm(&corev1.PrintFamilyFormRequest{StudentId: student, ForUserId: guardian}, p)
	if err != nil {
		return "", "", err
	}
	return p.name, string(pdftest.Plain(p.data)), nil
}

// UJ-17.S192, E191: the sheet with what the school has, and the office that enters what came back on it, in the name of the guardian who signed it.
// @UJ-17.E191
func TestPaper(t *testing.T) {
	s := newSite(t)
	s.sick.text = "Asthma"
	s.exec(`UPDATE students SET last_name = 'Dvořák-Jovanović', first_language = 'it', nationality = 'CH' WHERE student_id = $1::uuid`, s.mael)
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user(reto))
	if _, err := s.save(karin, &corev1.FamilyFormCheck{Deadline: day(2026, 12, 11), EntryDays: 14}, false); err != nil {
		t.Fatal(err)
	}
	name, sheet, err := s.print(sandra, s.mael, "")
	if err != nil || !strings.HasPrefix(name, "formular-") || !strings.HasSuffix(name, "-2026-11-18.pdf") {
		t.Fatalf("her sheet: %q, %v", name, err)
	}
	for _, w := range []string{"Mael Dvořák-Jovanović", "Für Sandra Wyss", "11.12.2026", "Italienisch", "Schweiz", "Asthma", "Datum und Unterschrift", "Halbtax"} {
		if !strings.Contains(sheet, printed(w)) {
			t.Errorf("the sheet lacks %q", w)
		}
	}
	_, french, err := s.print(andrea, s.mael, s.user(reto))
	if err != nil || !strings.Contains(french, printed("Pour Reto Wyss")) || !strings.Contains(french, "Italien") {
		t.Errorf("for the other parent in his language: %v", err)
	}
	s.eq("each look at the health data", s.sick.seen, "++")
	for who, code := range map[string]codes.Code{mirjam: codes.PermissionDenied, lukas: codes.PermissionDenied} {
		_, _, err := s.print(who, s.mael, s.user(sandra))
		want(t, who+" prints", err, code, "student")
	}
	_, _, err = s.print(andrea, s.mael, "x")
	want(t, "for nobody", err, codes.InvalidArgument, "for_user_id")
	_, _, err = s.print(andrea, "x", "")
	want(t, "of nobody", err, codes.InvalidArgument, "student_id")
	_, _, err = s.print(andrea, s.mael, s.user(mirjam))
	want(t, "for somebody without custody", err, codes.PermissionDenied, "student")

	// The secretary enters what Reto wrote; Sandra's own unconfirmed answer stays hers.
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	read := func(who, guardian string) (*corev1.GetFamilyFormResponse, error) {
		return s.svc.GetFamilyForm(s.as(who), &corev1.GetFamilyFormRequest{StudentId: s.mael, ForUserId: s.user(guardian)})
	}
	f, err := read(andrea, sandra)
	if err != nil || f.ForName != sandra || item(f, "form.skills").Answer != nil {
		t.Fatalf("the office reads no answer she has not confirmed: %v", err)
	}
	if f, err = read(andrea, reto); err != nil {
		t.Fatal(err)
	}
	enter := func(field, v string) {
		t.Helper()
		if _, err := s.svc.SaveFamilyFormAnswer(s.as(andrea), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, ForUserId: s.user(reto), FieldKey: field, Value: text(v),
			Seen: item(f, field).Seen}); err != nil {
			t.Fatal(err)
		}
	}
	enter("form.skills", "Klettern")
	enter("test.sick", "Asthma und Pollen")
	if item(s.form(reto, s.mael), "form.skills").Answer != nil {
		t.Error("Reto finds something he has not typed")
	}
	if f, err = read(andrea, reto); err != nil || f.State.Answers != 2 {
		t.Fatalf("later: %v, %v", f.GetState(), err)
	}
	s.clock.Set(s.clock.Now().Add(time.Minute))
	out, err := s.svc.ConfirmFamilyForm(s.as(andrea), &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael, ForUserId: s.user(reto), Seen: f.Seen})
	if err != nil || out.Changes != 2 {
		t.Fatalf("confirming: %v, %v", out, err)
	}
	s.eq("both parents hear of it", s.told(familyform.KindEntered), "Reto,Sandra")
	s.eq("the log says so", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'FAMILY_FORM_ENTERED' AND actor_user_id = $1::uuid AND related_id = $2::uuid AND subject_id = $3::uuid`,
		s.user(andrea), s.user(reto), s.mael), "1")
	if c := s.change("form.skills"); c.ByName != reto || c.EnteredByName != andrea {
		t.Errorf("the change: %v", c)
	}
	if st := s.form(sandra, s.mael).State; st.ConfirmedByName != reto || st.EnteredByName != andrea || st.Deadline != nil {
		t.Errorf("the state: %v", st)
	}
	s.eq("her own answer is still there", item(s.form(sandra, s.mael), "form.skills").Answer.GetValue().GetText(), "Backen")

	// What the office may not read of the child is not on its page.
	s.sick.kept = true
	if f, err := read(andrea, reto); err != nil || item(f, "test.sick") != nil || item(f, "form.skills") == nil {
		t.Errorf("without the health data: %v", err)
	}
	s.sick.kept, s.sick.shut = false, true
	if _, sheet, err := s.print(sandra, s.mael, ""); err != nil || !strings.Contains(sheet, printed("lässt sich im Moment nicht öffnen")) {
		t.Errorf("an unreadable value: %v", err)
	}
	s.sick.shut = false
	s.clock.Set(s.clock.Now().Add(11 * time.Minute))
	_, err = read(andrea, reto)
	want(t, "without a fresh second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, _, err = s.print(andrea, s.mael, s.user(reto))
	want(t, "printing without one", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	// The mother is the secretary: she fills in her form as a guardian, never as the office.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user(sandra), int32(authz.RoleSecretary))
	_, err = read(sandra, reto)
	want(t, "her own child", err, codes.PermissionDenied, "student")
}

// UJ-17.S192: what the features register stands on the sheet too, filled in, and what nobody can open says so.
func TestPaper_everyKind(t *testing.T) {
	s := newSite(t)
	held := func(key, block string, kind corev1.ChildFieldKind, v *corev1.ChildValue, options ...*corev1.ChildFieldOption) childdata.Field {
		return childdata.Field{Key: key, Block: block, Kind: kind, Options: options, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN, ReadBy: childdata.ByOffice,
			Read: func(context.Context, pgx.Tx, time.Time, string, string) (*corev1.ChildValue, error) { return v, nil },
			Take: func(context.Context, pgx.Tx, childdata.Taking) error { return nil }}
	}
	_, plain, err := s.print(sandra, s.mael, "")
	if err != nil {
		t.Fatal(err)
	}
	s.dir.Add(
		held("test.week", "HALF_DAYS", corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: &corev1.ChildWeek{HalfDays: "1111111000", Middays: "00100"}}}),
		held("test.lunch", "LUNCH", corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH, &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: []int32{1, 4}, Menu: "VEGETARIAN"}}}),
		held("test.phones", "PHONES", corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES, &corev1.ChildValue{Value: &corev1.ChildValue_Phones{Phones: &corev1.ChildPhones{Phones: []*corev1.ChildPhone{{Label: "Mama", Number: "+41790001122"}}}}},
			&corev1.ChildFieldOption{Builtin: "CLASS"}))
	s.sick.shut = true
	_, sheet, err := s.print(sandra, s.mael, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"Vormittag", "Mittag", "Nachmittag", "Vegetarisch", "Mama: +41 79 000 11 22", "Mit der Unterschrift bist du einverstanden", "Klasse und wer im Team"} {
		if !strings.Contains(sheet, printed(w)) {
			t.Errorf("the sheet lacks %q", w)
		}
	}
	// The title of the week stands on the page of its table.
	if at := strings.Index(sheet, printed("Belegung")); at < 0 || strings.Contains(sheet[at:strings.Index(sheet, printed("Vormittag"))], "endstream") {
		t.Error("the title of the week stands alone at the foot of a page")
	}
	// A cross has two strokes: seven half-days, the midday she chose and the two of the full days, two lunches and a menu.
	if n := strings.Count(sheet, "\n1 w ") - strings.Count(plain, "\n1 w "); n != 2*(7+3+3) {
		t.Errorf("%d strokes of the crosses", n)
	}
	s.sick.shut = false
	_, open, err := s.print(sandra, s.mael, "")
	if err != nil || len(open) == len(sheet) {
		t.Errorf("what does not open says so on the sheet: %v", err)
	}
}

// The database goes away at any statement of the check and of the paper: the call says so, and nothing is half stored.
func TestCheck_everyFailedStatement(t *testing.T) {
	s := newSite(t)
	admin, desk := s.as(karin), s.as(andrea)
	pool, cut := testfx.Faulty(t, s.pool)
	svc := s.on(pool, s.keys)
	run := func(what string, do func() error) {
		cut.EveryStatement(t, s.pool, what, `SELECT (`+waited+`) || (SELECT count(*) || coalesce(string_agg(deadline::text || row_version, ''), '') FROM family_form_checks)
			|| (SELECT count(*) || count(reminded_at)::text || count(last_reminder) FROM family_form_asks)`, do)
	}
	save := func(c *corev1.FamilyFormCheck, end bool) func() error {
		return func() error {
			_, err := svc.SaveFamilyFormCheck(admin, &corev1.SaveFamilyFormCheckRequest{IdempotencyKey: key(), Check: c, End: end})
			return err
		}
	}
	c := &corev1.FamilyFormCheck{Deadline: day(2026, 12, 11), RemindDays: []int32{7}, EntryDays: 14}
	run("starting", save(c, false))
	c = s.check(karin).Check
	c.Deadline = day(2026, 12, 18)
	run("another deadline", save(c, false))
	run("reading", func() error { _, err := svc.GetFamilyFormCheck(desk, nil); return err })
	run("reminding", func() error {
		_, err := svc.RemindFamilyForms(desk, &corev1.RemindFamilyFormsRequest{IdempotencyKey: key(), StudentIds: []string{s.mael}})
		return err
	})
	run("printing", func() error {
		return svc.PrintFamilyForm(&corev1.PrintFamilyFormRequest{StudentId: s.mael, ForUserId: s.user(sandra)}, &paper{ctx: desk})
	})
	run("ending", save(s.check(karin).Check, true))
}

// UJ-17.S193: what says the same for a sister is entered once, and what says something else at her stays.
func TestSiblings(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, guardian_id, true, true, false, false, true, false, daterange('2026-08-01', NULL) FROM guardians WHERE user_id = $2::uuid`, leo, s.user(sandra))
	s.exec(`UPDATE students SET first_language = 'de', more_languages = '{}', nationality = CASE WHEN student_id = $1::uuid THEN 'CH' ELSE 'IT' END, more_nationalities = '{}' WHERE student_id IN ($1::uuid, $2::uuid)`, s.mael, leo)
	f := s.form(sandra, s.mael)
	if len(f.Siblings) != 1 || f.Siblings[0].FirstName != "Leo" || !slices.Equal(item(f, "core.languages").SameFor, []string{leo}) || len(item(f, "core.nationalities").SameFor) != 0 {
		t.Fatalf("her two children: %v", f.Siblings)
	}
	if len(item(f, "form.skills").SameFor) != 0 || len(item(f, "core.birth_date").SameFor) != 0 {
		t.Error("what each child has for herself")
	}
	both := func(field string, x *corev1.FamilyFormItem, v *corev1.ChildValue, drop bool) {
		t.Helper()
		if _, err := s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: field, Value: v, Drop: drop, Seen: x.Seen,
			RowVersion: x.Answer.GetRowVersion(), AlsoStudentIds: []string{leo, s.mael}}); err != nil {
			t.Fatal(err)
		}
	}
	both("core.languages", item(f, "core.languages"), list("de", "it"), false)
	both("core.nationalities", item(f, "core.nationalities"), list("FR"), false)
	other := s.form(sandra, leo)
	s.eq("at both", strings.Join(item(other, "core.languages").Answer.GetValue().GetCodes().GetCodes(), ","), "de,it")
	if item(other, "core.nationalities").Answer != nil {
		t.Error("what said something else at him stays")
	}
	both("core.languages", item(s.form(sandra, s.mael), "core.languages"), nil, true)
	if item(s.form(sandra, leo), "core.languages").Answer != nil {
		t.Error("dropped for both")
	}
	_, err := s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "core.languages", AlsoStudentIds: []string{"x"}})
	want(t, "no child", err, codes.InvalidArgument, "also_student_ids")
	// A child who is not hers is left alone.
	nora := s.text(`SELECT student_id::text FROM students WHERE student_id NOT IN ($1::uuid, $2::uuid) LIMIT 1`, s.mael, leo)
	x := item(s.form(sandra, s.mael), "core.languages")
	if _, err := s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "core.languages", Value: list("fr"), Seen: x.Seen, AlsoStudentIds: []string{nora}}); err != nil {
		t.Fatal(err)
	}
	s.eq("a stranger's child", s.text(`SELECT count(*)::text FROM family_form_answers WHERE student_id = $1::uuid`, nora), "0")
	// The secretary is the father's friend and Leo's guardian: from Sandra's paper she enters Mael's alone.
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, g.guardian_id, true, true, false, false, true, false, daterange('2026-08-01', NULL) FROM guardians g WHERE g.user_id = $2::uuid AND NOT EXISTS
		(SELECT 1 FROM student_guardians sg WHERE sg.student_id = $1::uuid AND sg.guardian_id = g.guardian_id)`, leo, s.user(mirjam))
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user(mirjam), int32(authz.RoleSecretary))
	if f, err := s.svc.GetFamilyForm(s.as(mirjam), &corev1.GetFamilyFormRequest{StudentId: s.mael, ForUserId: s.user(sandra)}); err != nil || len(f.Siblings) != 0 {
		t.Errorf("the office without its own child: %v, %v", f.GetSiblings(), err)
	}
}
