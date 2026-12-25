package familyform_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// circle is a field that is read by whom a setting of the school says, like the phone list of the parents.
type circle struct {
	text, terms, refuses string
	off                  bool
}

func (x *circle) source(context.Context, pgx.Tx) ([]childdata.Field, error) {
	if x.off {
		return nil, nil
	}
	return []childdata.Field{{Key: "test.circle", Block: "PHONES", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
		Terms: x.terms, ReadBy: childdata.ByOffice,
		Read: func(context.Context, pgx.Tx, time.Time, string, string) (*corev1.ChildValue, error) {
			return childdata.Text(x.text), nil
		},
		Take: func(_ context.Context, _ pgx.Tx, t childdata.Taking) error {
			if x.refuses != "" && !t.Actor.Roles.Has(authz.RoleSchoolAdmin) {
				return command.Refused(x.refuses)
			}
			x.text = t.After.GetText()
			return nil
		}}}, nil
}

// Whom a value is for is part of what the family agrees to (REQ-CUST-GOV-075): when it changes before she confirms or before the office takes it over, also where
// nothing stood before, nothing reaches the new readers until she has said so again.
func TestForm_otherReaders(t *testing.T) {
	s := newSite(t)
	x := &circle{terms: "LEVEL"}
	s.dir.AddSource(x.source)
	s.mustAnswer(sandra, "test.circle", text("079 000 11 22"))
	before := s.form(sandra, s.mael).Seen
	x.terms = "CLASS"
	if a := item(s.form(sandra, s.mael), "test.circle").Answer; !a.Outdated || !a.Lapsed {
		t.Errorf("her answer: %v", a)
	}
	_, err := s.confirm(sandra)
	want(t, "confirming for other readers", err, codes.Aborted, "stale")
	_, err = s.svc.ConfirmFamilyForm(s.as(sandra), &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael, Seen: before})
	want(t, "with the old page", err, codes.Aborted, "stale")
	s.mustAnswer(sandra, "test.circle", text("079 000 11 22"))
	s.mustConfirm(sandra, 1)

	x.terms = "LEVEL"
	c := s.change("test.circle")
	if !c.Lapsed {
		t.Errorf("the office: %v", c)
	}
	_, err = s.decide(andrea, c, true, "")
	want(t, "taking it over for other readers", err, codes.Aborted, "stale")
	s.eq("nobody reads it", x.text, "")
	// She finds that it waits for nothing, and agrees anew: the same number for the readers of now.
	if w := item(s.form(sandra, s.mael), "test.circle").Waiting; !w.GetLapsed() {
		t.Errorf("what waits: %v", w)
	}
	s.mustAnswer(sandra, "test.circle", text("079 000 11 22"))
	s.mustConfirm(sandra, 1)
	s.mustTake("test.circle")
	s.eq("taken over", x.text, "079 000 11 22")
	s.mustAnswer(sandra, "test.circle", text("079 000 33 44"))
	s.mustConfirm(sandra, 1)
	x.terms = "CLASS"
	if _, err := s.decide(andrea, s.change("test.circle"), false, "Die Liste gilt jetzt für die Klasse."); err != nil {
		t.Errorf("declining goes on: %v", err)
	}
}

// What a rule of the school keeps for its admins the secretary gives to them, once, and the change waits on (REQ-CUST-GOV-076).
func TestForm_passOn(t *testing.T) {
	s := newSite(t)
	x := &circle{refuses: "admin_only"}
	s.dir.AddSource(x.source)
	s.mustAnswer(sandra, "test.circle", text("Mittwoch"))
	s.mustConfirm(sandra, 1)
	c := s.change("test.circle")
	_, err := s.decide(andrea, c, true, "Ist so besprochen")
	want(t, "the secretary takes it over", err, codes.FailedPrecondition, "admin_only")
	pass := func(who string) error {
		out, err := s.svc.DecideFamilyFormChange(s.as(who), &corev1.DecideFamilyFormChangeRequest{IdempotencyKey: key(), StudentId: s.mael, ChangeId: c.Id, PassOn: true})
		if err == nil && out.Waiting != 1 {
			t.Errorf("it waits on: %v", out)
		}
		return err
	}
	want(t, "a teacher", pass(lukas), codes.PermissionDenied, "student")
	want(t, "the mother", pass(sandra), codes.PermissionDenied, "student")
	for range 2 {
		if err := pass(andrea); err != nil {
			t.Fatal(err)
		}
	}
	s.eq("the school admins, once", s.told(familyform.KindPassedOn), s.text(`SELECT string_agg(first_name, ',' ORDER BY first_name) FROM users WHERE roles & $1::int <> 0 AND status = 'ACTIVE'`, int32(authz.RoleSchoolAdmin)))
	if c = s.change("test.circle"); !c.PassedOn {
		t.Errorf("the page: %v", c)
	}
	s.eq("the family hears nothing", s.told(familyform.KindDeclined)+s.told(familyform.KindTaken), "")
	reg := notify.NewRegistry()
	familyform.Register(reg, notify.NewTopics())
	out, _, err := notify.NewReader(reg).List(context.Background(), s.pool, authz.Subject{UserID: s.user(karin), Roles: authz.RoleSchoolAdmin}, s.clock.Now(), i18n.DeCH, 50)
	if err != nil || len(out) != 1 || out[0].Link != "/family-form/changes/"+s.mael {
		t.Errorf("she reads: %v, %v", out, err)
	}
	if _, err := s.decide(karin, c, true, ""); err != nil {
		t.Fatal(err)
	}
	s.eq("taken over", x.text, "Mittwoch")
	want(t, "decided meanwhile", pass(andrea), codes.FailedPrecondition, "decided")
	// Somebody has to be there who can.
	s.mustAnswer(sandra, "test.circle", text("Freitag"))
	s.mustConfirm(sandra, 1)
	c = s.change("test.circle")
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE roles & $1::int <> 0`, int32(authz.RoleSchoolAdmin))
	want(t, "nobody to give it to", pass(andrea), codes.FailedPrecondition, "nobody")
}

// What waits is counted as the office finds it: not for a feature that is off (REQ-CUST-GOV-074).
func TestForm_countsWithoutFeaturesThatAreOff(t *testing.T) {
	s := newSite(t)
	x := &circle{}
	s.dir.AddSource(x.source)
	s.mustAnswer(sandra, "test.circle", text("a"))
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustConfirm(sandra, 2)
	s.mustAnswer(sandra, "test.circle", text("b"))
	x.off = true
	if st := s.form(sandra, s.mael).State; st.Waiting != 1 || st.Answers != 0 {
		t.Errorf("the state: %v", st)
	}
	forms, err := s.svc.ListFamilyForms(s.as(sandra), nil)
	if err != nil || forms.Forms[0].Waiting != 1 || forms.Forms[0].Answers != 0 {
		t.Errorf("her children: %v, %v", forms, err)
	}
}

// Who reads the answers to a block of the school is what the families were told: nobody is added once one has answered. The reason of a refusal stands in the
// notice only for a harmless field of the program.
func TestBlock_readersAndReasons(t *testing.T) {
	s := newSite(t)
	const office, teachers = corev1.FamilyFormReaders_FAMILY_FORM_READERS_OFFICE, corev1.FamilyFormReaders_FAMILY_FORM_READERS_TEACHERS
	save := func(b *corev1.FamilyFormBlock) error {
		_, err := s.svc.SaveFamilyFormBlock(s.as(karin), &corev1.SaveFamilyFormBlockRequest{IdempotencyKey: key(), Block: b})
		return err
	}
	block := func() *corev1.FamilyFormBlock {
		out, err := s.svc.GetFamilyFormSettings(s.as(karin), nil)
		if err != nil {
			t.Fatal(err)
		}
		return out.Blocks[slices.IndexFunc(out.Blocks, func(b *corev1.FamilyFormBlock) bool { return b.Title == "Zuhause" })]
	}
	if err := save(&corev1.FamilyFormBlock{Title: "Zuhause", Readers: office, Fields: []*corev1.ChildField{{Name: "Was wir wissen sollten", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT}}}); err != nil {
		t.Fatal(err)
	}
	b := block()
	b.Readers = teachers
	if err := save(b); err != nil {
		t.Errorf("before anybody answered: %v", err)
	}
	b = block()
	b.Readers = office
	if err := save(b); err != nil {
		t.Fatal(err)
	}
	own := b.Fields[0].Key
	s.mustAnswer(sandra, own, text("Wir ziehen auseinander"))
	b = block()
	b.Readers = teachers
	want(t, "typed", save(b), codes.FailedPrecondition, "in_use")
	s.mustAnswer(sandra, "core.languages", list("it"))
	s.mustAnswer(sandra, "core.nationalities", list("IT"))
	s.mustConfirm(sandra, 3)
	want(t, "waiting", save(b), codes.FailedPrecondition, "in_use")
	reasons := func(field string) string {
		t.Helper()
		s.exec(`DELETE FROM notifications`)
		if _, err := s.decide(andrea, s.change(field), false, "Zu privat"); err != nil {
			t.Fatal(err)
		}
		reg := notify.NewRegistry()
		familyform.Register(reg, notify.NewTopics())
		out, _, err := notify.NewReader(reg).List(context.Background(), s.pool, authz.Subject{UserID: s.user(sandra), Roles: authz.RoleGuardian}, s.clock.Now(), i18n.DeCH, 50)
		if err != nil || len(out) != 1 {
			t.Fatalf("the notices: %v, %v", out, err)
		}
		_, reason, _ := strings.Cut(out[0].What, "Begründung: ")
		return reason
	}
	s.eq("a field of the school", reasons(own), "")
	s.eq("the nationality", reasons("core.nationalities"), "")
	s.eq("the first language", reasons("core.languages"), "Zu privat")
	s.mustAnswer(sandra, own, text("Wir ziehen auseinander"))
	s.mustConfirm(sandra, 1)
	s.mustTake(own)
	want(t, "taken over", save(b), codes.FailedPrecondition, "in_use")
	b = block()
	b.Title, b.Readers = "Zuhause", office
	b.Note = "Nur für das Sekretariat"
	if err := save(b); err != nil {
		t.Errorf("the same readers: %v", err)
	}
}

// An answer that does not open now is neither a wish to take the value away nor confirmed as one.
func TestForm_unreadableAnswer(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.exec(`UPDATE family_form_answers SET payload_sealed = set_byte(payload_sealed, octet_length(payload_sealed) - 1, 255 - get_byte(payload_sealed, octet_length(payload_sealed) - 1))`)
	x := item(s.form(sandra, s.mael), "form.skills")
	if x.Unreadable || !x.Answer.GetUnreadable() || !x.Answer.Outdated {
		t.Errorf("the form: %v", x)
	}
	_, err := s.confirm(sandra)
	want(t, "confirming it", err, codes.Aborted, "stale")
	if _, err := s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "form.skills", Drop: true, RowVersion: x.Answer.RowVersion}); err != nil {
		t.Errorf("forgetting it: %v", err)
	}
	s.mustConfirm(sandra, 0)
}

// The page of the child is open at the coach, too: what is taken over reaches it, and a refusal nobody but the family and the office.
func TestForm_liveForTheTeam(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(sandra, "core.languages", list("it"))
	s.mustConfirm(sandra, 2)
	count := func() string {
		return s.text(`SELECT count(*)::text FROM domain_events WHERE type = 'schulkern.core.v1.ContactListsChanged' AND 'teachers' = ANY(scopes)`)
	}
	was := count()
	if _, err := s.decide(andrea, s.change("core.languages"), false, "Nein"); err != nil {
		t.Fatal(err)
	}
	s.eq("a refusal", count(), was)
	s.mustTake("form.skills")
	if count() == was {
		t.Error("the coach's page does not follow")
	}
}

// REQ-CUST-GOV-076 (UJ-17.E164): the office finds the first day of the next school year once the year is released, and before that that it is in preparation.
func TestForm_theNextSchoolYear(t *testing.T) {
	s := newSite(t)
	says := func(what, day string, preparation bool) {
		t.Helper()
		out, got := s.changes(andrea), ""
		if d := out.NextYear; d != nil {
			got = fmt.Sprintf("%d-%02d-%02d", d.Year, d.Month, d.Day)
		}
		if got != day || out.NextYearInPreparation != preparation {
			t.Errorf("%s: %q, in preparation %t", what, got, out.NextYearInPreparation)
		}
	}
	says("without a next year", "", false)
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	says("in preparation", "", true)
	s.exec(`UPDATE academic_years SET released_at = '2027-01-11' WHERE name = '2027/28'`)
	says("released", "2027-08-16", false)
}

// Who reads a value is asked of its field at every call (REQ-CUST-GOV-076, AUTH-AND-SECURITY *The form of the families*): the secretary neither finds nor counts
// nor decides a change of a field that she does not read of the child, and the family hears that everything is checked only when it is.
func TestForm_theFieldSaysWhoReads(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "test.sick", text("Heuschnupfen"))
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustConfirm(sandra, 2)
	s.sick.kept, s.sick.seen = true, ""
	sees := func(who string) string {
		t.Helper()
		list, err := s.svc.ListFamilyFormChanges(s.as(who), &corev1.ListFamilyFormChangesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, c := range list.Children {
			out += fmt.Sprint(c.Changes, " waiting:")
		}
		for _, c := range s.changes(who).Changes {
			out += " " + c.Field.Key
		}
		return out
	}
	s.eq("the secretary", sees(andrea), "1 waiting: form.skills")
	s.eq("nobody has seen the other one", s.sick.seen, "")
	s.eq("the school admin", sees(karin), "2 waiting: test.sick form.skills")
	var hidden *corev1.FamilyFormChange
	for _, c := range s.changes(karin).Changes {
		if c.Field.Key == "test.sick" {
			hidden = c
		}
	}
	for _, accept := range []bool{true, false} {
		_, err := s.decide(andrea, hidden, accept, "So besprochen")
		want(t, "the secretary decides about it", err, codes.NotFound, "change")
	}
	s.mustTake("form.skills")
	s.eq("she has nothing left", sees(andrea), "")
	s.eq("not everything is checked", s.told(familyform.KindTaken), "")
	if _, err := s.decide(karin, hidden, true, ""); err != nil {
		t.Fatal(err)
	}
	s.eq("everything is", s.told(familyform.KindTaken), "Reto,Sandra")
}

// Whoever answered a question for the office alone has not said yes to the teachers (REQ-CUST-GOV-075): the answer is marked, and the office cannot take it over.
func TestForm_anOwnBlockGetsOtherReaders(t *testing.T) {
	s := newSite(t)
	s.exec(`UPDATE family_form_blocks SET readers = 'OFFICE' WHERE builtin = 'SKILLS'`)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.exec(`UPDATE family_form_blocks SET readers = 'TEACHERS' WHERE builtin = 'SKILLS'`)
	if a := item(s.form(sandra, s.mael), "form.skills").Answer; !a.Outdated || !a.Lapsed {
		t.Errorf("her answer: %v", a)
	}
	_, err := s.confirm(sandra)
	want(t, "confirming it", err, codes.Aborted, "stale")
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustConfirm(sandra, 1)
	s.exec(`UPDATE family_form_blocks SET readers = 'OFFICE' WHERE builtin = 'SKILLS'`)
	c := s.change("form.skills")
	if !c.Lapsed {
		t.Errorf("what waits: %v", c)
	}
	_, err = s.decide(andrea, c, true, "")
	want(t, "taking it over", err, codes.Aborted, "stale")
}

// After the last day of a child her family cannot open the form any more (REQ-CUST-GOV-076): what the office still decides is told without the way there, and the
// night closes the rest and says so.
func TestForm_afterTheChildHasLeft(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(sandra, "form.travelcard", text(s.text(`SELECT option_id::text FROM family_form_options WHERE builtin = 'GA'`)))
	s.mustConfirm(sandra, 2)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid`, s.mael)
	if _, err := s.decide(andrea, s.change("form.skills"), false, "Mael ist nicht mehr hier."); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := familyform.Maintain(context.Background(), s.pool, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	s.eq("nothing waits, and no value is left", s.text(`SELECT string_agg(state || ' ' || (payload_sealed IS NULL), ',' ORDER BY state) FROM family_form_changes`), "CLOSED true,DECLINED true")
	s.eq("told once", s.told(familyform.KindClosed), "Reto,Sandra")
	list, err := s.svc.ListFamilyFormChanges(s.as(andrea), &corev1.ListFamilyFormChangesRequest{})
	if err != nil || len(list.Children) != 0 {
		t.Errorf("the office: %v, %v", list, err)
	}
	reg := notify.NewRegistry()
	familyform.Register(reg, notify.NewTopics())
	out, _, err := notify.NewReader(reg).List(context.Background(), s.pool, authz.Subject{UserID: s.user(sandra), Roles: authz.RoleGuardian}, s.clock.Now(), i18n.DeCH, 50)
	if err != nil || len(out) != 2 {
		t.Fatalf("Sandra reads %v, %v", out, err)
	}
	for _, n := range out {
		if n.Link != "/" {
			t.Errorf("%q leads to %s, which she cannot open", n.What, n.Link)
		}
	}
	// A year later nothing is left of it.
	if err := familyform.Maintain(context.Background(), s.pool, s.clock.Now().AddDate(1, 0, 1)); err != nil {
		t.Fatal(err)
	}
	s.eq("a year later", s.text(`SELECT count(*)::text FROM family_form_changes`), "0")
}
