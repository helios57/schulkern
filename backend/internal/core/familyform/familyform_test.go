package familyform_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	sandra = "Sandra Wyss"
	reto   = "Reto Wyss"
	mirjam = "Mirjam Keller"
	andrea = "Andrea Brunner"
	karin  = "Karin Tobler"
	lukas  = "Lukas Meier"
	petra  = "Petra Lang"

	waited = `SELECT count(*)::text || (SELECT count(*) FROM family_form_answers) || (SELECT count(*) FROM family_form_confirmations) || (SELECT count(*) FROM notifications)
		|| (SELECT count(*) FROM domain_events) || (SELECT count(*) FROM audit.entries) || (SELECT count(*) FROM child_field_values) FROM family_form_changes WHERE state = 'WAITING'`
)

// sick is a field of the health tier as a feature registers it: one text, whose looks are counted. shut makes it unreadable.
type sick struct {
	text, seen string
	shut       bool
	// kept: the school admin alone reads it, as the health tier says once the child has left.
	kept bool
}

func (x *sick) field() childdata.Field {
	return childdata.Field{Key: "test.sick", Block: "IMPORTANT", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH,
		ReadBy: func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, _ string) (bool, error) {
			return p.Roles.Has(authz.RoleSchoolAdmin) || !x.kept && p.Roles&authz.Office != 0, nil
		},
		Read: func(context.Context, pgx.Tx, time.Time, string, string) (*corev1.ChildValue, error) {
			if x.shut {
				return nil, childdata.ErrUnreadable
			}
			return childdata.Text(x.text), nil
		},
		Seen: func(_ context.Context, _ pgx.Tx, _ time.Time, _ session.Principal, _ string, opened map[string]bool) error {
			for _, ok := range opened {
				x.seen += map[bool]string{true: "+", false: "-"}[ok]
			}
			return nil
		},
		Take: func(_ context.Context, _ pgx.Tx, t childdata.Taking) error { x.text = t.After.GetText(); return nil }}
}

type site struct {
	t        *testing.T
	pool     *pgxpool.Pool
	clock    *clocktest.FakeClock
	keys     *crypto.Keys
	svc      *familyform.Service
	dir      *childdata.Directory
	sick     *sick
	sessions map[string]string
	mael     string
}

// newSite is the school on Wednesday 2026-11-18, 08:05, with the fields of core and one of the health tier.
func newSite(t *testing.T) *site {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(time.Date(2026, 11, 18, 8, 5, 0, 0, clock.Zurich)), keys: keys, sick: &sick{}, sessions: map[string]string{}}
	s.svc = s.on(s.pool, keys)
	s.mael = s.student("Mael", "Wyss")
	return s
}

func (s *site) on(pool *pgxpool.Pool, keys *crypto.Keys) *familyform.Service {
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	hooks := &people.Hooks{}
	who := people.NewService(pool, s.clock, log, "").WithHooks(hooks).WithFieldKeys(keys)
	s.dir = &childdata.Directory{}
	s.dir.Add(childdata.Core(keys, hooks, who.DataChanged)...)
	s.dir.Add(s.sick.field())
	return familyform.NewService(pool, s.clock, log, keys, s.dir, hooks, nil)
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) student(first, last string) string {
	return s.text(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) user(name string) string {
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a person with a session, whose second factor she gave when she first came.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	ctx, id := context.Background(), s.user(name)
	var roles int32
	if err := s.pool.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	if s.sessions[name] == "" {
		hash := make([]byte, 64)
		_, _ = rand.Read(hash)
		s.sessions[name] = s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
			VALUES ($1::uuid, $2, $4::timestamptz + interval '15 minutes', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $4) RETURNING session_id::text`,
			id, hash[:32], hash[32:], s.clock.Now())
		s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, id)
		if authz.Role(roles).Staff() {
			s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, s.clock.Now())
		}
	}
	return session.WithPrincipal(ctx, session.Principal{UserID: id, SessionID: s.sessions[name], Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) eq(what, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func (s *site) form(who, student string) *corev1.GetFamilyFormResponse {
	s.t.Helper()
	out, err := s.svc.GetFamilyForm(s.as(who), &corev1.GetFamilyFormRequest{StudentId: student})
	if err != nil {
		s.t.Fatalf("the form of %s: %v", who, err)
	}
	return out
}

func item(f *corev1.GetFamilyFormResponse, key string) *corev1.FamilyFormItem {
	for _, sec := range f.Sections {
		for _, x := range sec.Items {
			if x.Field.Key == key {
				return x
			}
		}
	}
	return nil
}

// answer types an answer into the form as it is now.
func (s *site) answer(who, student, field string, v *corev1.ChildValue) (*corev1.SaveFamilyFormAnswerResponse, error) {
	s.t.Helper()
	x := item(s.form(who, student), field)
	if x == nil {
		s.t.Fatalf("the form has no field %s", field)
	}
	return s.svc.SaveFamilyFormAnswer(s.as(who), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: student, FieldKey: field, Value: v, Seen: x.Seen,
		RowVersion: x.Answer.GetRowVersion()})
}

func (s *site) mustAnswer(who, field string, v *corev1.ChildValue) {
	s.t.Helper()
	if out, err := s.answer(who, s.mael, field, v); err != nil || out.Outdated {
		s.t.Fatalf("answering %s: %v, %v", field, out, err)
	}
}

func (s *site) confirm(who string) (*corev1.ConfirmFamilyFormResponse, error) {
	s.clock.Set(s.clock.Now().Add(time.Second))
	return s.svc.ConfirmFamilyForm(s.as(who), &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael, Seen: s.form(who, s.mael).Seen})
}

func (s *site) mustConfirm(who string, changes int32) *corev1.ConfirmFamilyFormResponse {
	s.t.Helper()
	out, err := s.confirm(who)
	if err != nil || out.Changes != changes {
		s.t.Fatalf("confirming: %v, %v, want %d changes", out, err, changes)
	}
	return out
}

func (s *site) changes(who string) *corev1.GetFamilyFormChangesResponse {
	s.t.Helper()
	out, err := s.svc.GetFamilyFormChanges(s.as(who), &corev1.GetFamilyFormChangesRequest{StudentId: s.mael})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) change(field string) *corev1.FamilyFormChange {
	s.t.Helper()
	for _, c := range s.changes(andrea).Changes {
		if c.Field.Key == field {
			return c
		}
	}
	s.t.Fatalf("no change of %s waits", field)
	return nil
}

func (s *site) decide(who string, c *corev1.FamilyFormChange, accept bool, reason string) (*corev1.DecideFamilyFormChangeResponse, error) {
	s.clock.Set(s.clock.Now().Add(time.Second))
	return s.svc.DecideFamilyFormChange(s.as(who), &corev1.DecideFamilyFormChangeRequest{IdempotencyKey: key(), StudentId: s.mael, ChangeId: c.Id, Accept: accept, Reason: reason, Seen: c.Seen})
}

func (s *site) mustTake(field string) {
	s.t.Helper()
	if _, err := s.decide(andrea, s.change(field), true, ""); err != nil {
		s.t.Fatalf("taking over %s: %v", field, err)
	}
}

// told are the first names of the people with a notice of the kind.
func (s *site) told(kind string) string {
	return s.text(`SELECT coalesce(string_agg(u.first_name, ',' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func text(v string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Text{Text: v}}
}

func list(v ...string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: v}}}
}

func birth(y, m, d int32) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: &commonv1.LocalDate{Year: y, Month: m, Day: d}}}
}

// UJ-17.S161, S162, S163: Sandra corrects a few answers, goes on later and confirms; Reto reads what she asked for; the office takes over and declines, field
// by field, and until then what stood before holds. Every value lands where it always stood.
func TestForm_fromTheFamilyToTheOffice(t *testing.T) {
	s := newSite(t)
	s.sick.text = "Asthma"
	s.exec(`UPDATE students SET nationality = 'CH', external_source = 'roster' WHERE student_id = $1::uuid`, s.mael)
	f := s.form(sandra, s.mael)
	var blocks []string
	for _, sec := range f.Sections {
		blocks = append(blocks, sec.Block.Builtin)
	}
	s.eq("the blocks, without those of features that are off", strings.Join(blocks, " "), "PERSONAL OWN_CONTACT CONTACTS TRAVELCARD IMPORTANT SKILLS")
	s.eq("filled in", item(f, "core.nationalities").Value.GetCodes().GetCodes()[0], "CH")
	s.eq("a look at the health data is kept", s.sick.seen, "+")

	ga := item(f, "form.travelcard").Field.Options[0]
	s.mustAnswer(sandra, "core.nationalities", list("ch", "it", "CH"))
	s.mustAnswer(sandra, "core.languages", list("de", "it"))
	s.mustAnswer(sandra, "form.travelcard", text(ga.Id))
	s.mustAnswer(sandra, "form.skills", text(" Backen \r\n und Holz "))
	s.mustAnswer(sandra, "test.sick", text("Asthma und Heuschnupfen"))
	s.mustAnswer(sandra, "core.birth_date", birth(2016, 3, 2))
	s.mustAnswer(sandra, "core.own_contact", &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: &corev1.ChildOwnContact{
		Address: &corev1.Address{Street: "Dorfweg", BuildingNumber: "3", PostalCode: "1700", Town: "Spielhausen", CountryCode: "CH"},
		Phones:  []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: "079 000 11 22"}}}}})
	if _, err := s.answer(sandra, s.mael, "core.ahv_number", text("756.1234.5678.97")); err != nil {
		t.Fatal(err)
	}
	// Half filled in: nobody but her sees it, and she finds it again.
	if c, err := s.svc.ListFamilyFormChanges(s.as(andrea), &corev1.ListFamilyFormChangesRequest{}); err != nil || len(c.Children) != 0 {
		t.Errorf("the office before she confirms: %v, %v", c, err)
	}
	if item(s.form(reto, s.mael), "form.skills").Answer != nil {
		t.Error("Reto reads what she has not confirmed")
	}
	s.eq("later", item(s.form(sandra, s.mael), "form.skills").Answer.Value.GetText(), "Backen \n und Holz")
	forms, err := s.svc.ListFamilyForms(s.as(sandra), &corev1.ListFamilyFormsRequest{})
	if err != nil || len(forms.Forms) != 1 || forms.Forms[0].Answers != 8 || forms.Forms[0].ConfirmedAt != nil {
		t.Fatalf("her children: %v, %v", forms, err)
	}
	for _, secret := range []string{"Heuschnupfen", "Backen", "1234"} {
		s.eq("in clear", s.text(`SELECT count(*)::text FROM family_form_answers a WHERE position(encode(convert_to($1, 'UTF8'), 'hex') IN a::text) > 0`, secret), "0")
	}

	out := s.mustConfirm(sandra, 8)
	s.eq("she reads who is told", strings.Join(out.ToldNames, ","), "Reto Wyss")
	s.eq("the office", s.told(familyform.KindAsked), "Andrea")
	s.eq("the other parent", s.told(familyform.KindOther), "Reto")
	r := s.form(reto, s.mael)
	if w := item(r, "form.skills").Waiting; w.GetByName() != sandra || w.GetValue().GetText() != "Backen \n und Holz" {
		t.Errorf("Reto reads what changes: %v", w)
	}
	if x := item(r, "core.own_contact"); x.Waiting != nil || x.Value.GetOwnContact().GetAddress().GetStreet() == "Dorfweg" {
		t.Errorf("her own contact is hers alone: %v", x)
	}
	if r.State.ConfirmedByName != sandra || r.State.Waiting != 7 {
		t.Errorf("the state: %v", r.State)
	}
	s.eq("nothing holds yet", s.sick.text+s.text(`SELECT count(*)::text FROM child_field_values`), "Asthma0")

	all, err := s.svc.ListFamilyFormChanges(s.as(andrea), &corev1.ListFamilyFormChangesRequest{})
	if err != nil || len(all.Children) != 1 || all.Children[0].Changes != 8 || all.Children[0].Name != "Mael Wyss" {
		t.Fatalf("the office: %v, %v", all, err)
	}
	c := s.change("test.sick")
	s.eq("old and new", c.Before.GetText()+" > "+c.After.GetText(), "Asthma > Asthma und Heuschnupfen")
	for _, f := range []string{"core.nationalities", "core.languages", "form.travelcard", "test.sick", "core.birth_date", "core.own_contact", "core.ahv_number"} {
		s.mustTake(f)
	}
	s.eq("not every change is decided", s.told(familyform.KindTaken), "")
	last, err := s.decide(andrea, s.change("form.skills"), false, "Bitte mit der Klasse absprechen")
	if err != nil || last.Waiting != 0 {
		t.Fatalf("declining: %v, %v", last, err)
	}
	s.eq("both parents hear of the declined one", s.told(familyform.KindDeclined), "Reto,Sandra")
	s.eq("where it stands", s.text(`SELECT nationality || more_nationalities::text || first_language || more_languages::text || birth_date::text FROM students WHERE student_id = $1::uuid`, s.mael),
		"CH{IT}de{it}2016-03-02")
	s.eq("the health data", s.sick.text, "Asthma und Heuschnupfen")
	s.eq("her address", s.text(`SELECT h.street || (SELECT string_agg(number, ',') FROM guardian_phones p WHERE p.guardian_id = g.guardian_id) FROM guardians g JOIN households h USING (household_id)
		WHERE g.user_id = $1::uuid`, s.user(sandra)), "Dorfweg+41790001122")
	s.eq("the payload goes with the decision", s.text(`SELECT count(payload_sealed)::text FROM family_form_changes`), "0")
	f = s.form(reto, s.mael)
	if x := item(f, "form.skills"); x.Value != nil || x.Waiting != nil || x.Declined.GetReason() != "Bitte mit der Klasse absprechen" {
		t.Errorf("the declined one: %v", x)
	}
	s.eq("the travel card", item(f, "form.travelcard").Value.GetText(), ga.Id)
	s.eq("the AHV number", item(f, "core.ahv_number").Value.GetText(), "756.1234.5678.97")
	if s.mustConfirm(reto, 0); item(s.form(reto, s.mael), "form.skills").Declined != nil {
		t.Error("it is over with the next confirmation")
	}
	s.eq("nobody hears of a form without a change", s.told(familyform.KindOther), "Reto")
}

// UJ-17.E161: what somebody else changed meanwhile is never replaced unseen, neither by the other parent, nor on another device, nor in the office.
//
// @UJ-17.E161
func TestForm_somebodyElseChangedIt(t *testing.T) {
	s := newSite(t)
	// Both parents answer the same question; the second one finds the answer of the first.
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(reto, "form.skills", text("Klettern"))
	s.mustConfirm(sandra, 1)
	x := item(s.form(reto, s.mael), "form.skills")
	if !x.Answer.Outdated || x.Waiting.GetValue().GetText() != "Backen" || x.Answer.Value.GetText() != "Klettern" {
		t.Fatalf("Reto finds both: %v", x)
	}
	_, err := s.confirm(reto)
	want(t, "confirming over it", err, codes.Aborted, "stale")
	s.mustAnswer(reto, "form.skills", text("Klettern und Backen"))
	s.mustConfirm(reto, 1)
	s.eq("one change waits", s.change("form.skills").After.GetText(), "Klettern und Backen")
	// She wants what holds: nothing waits any more, and the office has nothing to do.
	s.mustAnswer(sandra, "form.skills", nil)
	s.mustConfirm(sandra, 0)
	if c := s.changes(andrea); len(c.Changes) != 0 || c.Child.Name != "Mael Wyss" {
		t.Errorf("the office: %v", c)
	}

	// The value changed between her look and her answer.
	seen := item(s.form(sandra, s.mael), "test.sick").Seen
	s.sick.text = "Nussallergie"
	late := func(version int64) (*corev1.SaveFamilyFormAnswerResponse, error) {
		return s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "test.sick", Value: text("Heuschnupfen"), Seen: seen, RowVersion: version})
	}
	if out, err := late(0); err != nil || !out.Outdated {
		t.Fatalf("a late answer: %v, %v", out, err)
	}
	if x := item(s.form(sandra, s.mael), "test.sick"); !x.Answer.Outdated || x.Value.GetText() != "Nussallergie" {
		t.Errorf("both stand there: %v", x)
	}
	_, err = late(0)
	want(t, "from another device", err, codes.Aborted, "stale")
	_, err = s.confirm(sandra)
	want(t, "confirming it unseen", err, codes.Aborted, "stale")
	s.mustAnswer(sandra, "test.sick", text("Nussallergie, Heuschnupfen"))
	_, err = s.svc.ConfirmFamilyForm(s.as(sandra), &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael, Seen: "x"})
	want(t, "a form she has not seen", err, codes.Aborted, "stale")
	s.mustConfirm(sandra, 1)

	c := s.change("test.sick")
	s.sick.text = "Nussallergie, EpiPen"
	_, err = s.decide(andrea, c, true, "")
	want(t, "the office saw something else", err, codes.Aborted, "stale")
	if c = s.change("test.sick"); !c.Outdated || c.Before.GetText() != "Nussallergie, EpiPen" {
		t.Errorf("the office reads what holds now: %v", c)
	}
	s.mustTake("test.sick")
	_, err = s.decide(karin, c, true, "")
	want(t, "decided already", err, codes.FailedPrecondition, "decided")
	_, err = s.decide(karin, &corev1.FamilyFormChange{Id: key()}, true, "")
	want(t, "no such change", err, codes.NotFound, "change")
	// Dropped and typed back: there is nothing to keep.
	if out, err := s.answer(sandra, s.mael, "test.sick", text("x")); err != nil || out.RowVersion != 1 {
		t.Fatal(out, err)
	}
	if out, err := s.answer(sandra, s.mael, "test.sick", text(s.sick.text)); err != nil || out.RowVersion != 0 {
		t.Errorf("what holds already: %v, %v", out, err)
	}
	if _, err := s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "form.skills", Drop: true}); err != nil {
		t.Error(err)
	}
}

// Two parents confirm at the same moment, and two members of the office decide: one after the other, and nothing is lost or done twice.
func TestForm_atTheSameMoment(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(reto, "form.skills", text("Klettern"))
	confirm := func(who string) func() error {
		ctx, seen := s.as(who), s.form(who, s.mael).Seen
		return func() error {
			_, err := s.svc.ConfirmFamilyForm(ctx, &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael, Seen: seen})
			return err
		}
	}
	first := testfx.OneSaves(t, [2]func() error{confirm(sandra), confirm(reto)})
	s.eq("the first one's", s.change("form.skills").After.GetText(), []string{"Backen", "Klettern"}[first])
	c := s.change("form.skills")
	ctxs := []context.Context{s.as(andrea), s.as(karin)}
	errs := make(chan error, 2)
	for _, ctx := range ctxs {
		go func() {
			_, err := s.svc.DecideFamilyFormChange(ctx, &corev1.DecideFamilyFormChangeRequest{IdempotencyKey: key(), StudentId: s.mael, ChangeId: c.Id, Accept: true, Seen: c.Seen})
			errs <- err
		}()
	}
	a, b := <-errs, <-errs
	if (a == nil) == (b == nil) || status.Convert(cmpErr(a, b)).Message() != "decided" {
		t.Errorf("one decides: %v, %v", a, b)
	}
	s.eq("taken over once", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'FAMILY_FORM_ANSWER_TAKEN'`), "1")
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// UJ-17.E160: who sees and does what.
//
// @UJ-17.E160
func TestForm_rights(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(sandra, "core.languages", list("it"))
	s.mustConfirm(sandra, 2)
	c := s.change("form.skills")
	reads := func(who string) error {
		_, err := s.svc.GetFamilyForm(s.as(who), &corev1.GetFamilyFormRequest{StudentId: s.mael})
		return err
	}
	for _, who := range []string{mirjam, lukas, andrea} {
		want(t, who, reads(who), codes.PermissionDenied, "student")
		_, err := s.svc.SaveFamilyFormAnswer(s.as(who), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "form.skills"})
		want(t, who+" answers", err, codes.PermissionDenied, "student")
		_, err = s.svc.ConfirmFamilyForm(s.as(who), &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael})
		want(t, who+" confirms", err, codes.PermissionDenied, "student")
	}
	for _, who := range []string{sandra, lukas} {
		_, err := s.svc.GetFamilyFormChanges(s.as(who), &corev1.GetFamilyFormChangesRequest{StudentId: s.mael})
		want(t, who+" as the office", err, codes.PermissionDenied, "student")
		_, err = s.decide(who, c, true, "")
		want(t, who+" decides", err, codes.PermissionDenied, "student")
	}
	// A guardian without custody has no form; one who loses it reads nothing any more, and what she asked for is not taken over.
	custody := func(name string, on bool) {
		s.exec(`UPDATE student_guardians SET custody = $3 WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, s.mael, s.user(name), on)
	}
	custody(reto, false)
	want(t, "without custody", reads(reto), codes.PermissionDenied, "student")
	if f, err := s.svc.ListFamilyForms(s.as(reto), nil); err != nil || len(f.Forms) != 0 {
		t.Errorf("the list without custody: %v, %v", f, err)
	}
	custody(reto, true)
	custody(sandra, false)
	_, err := s.decide(andrea, c, true, "")
	want(t, "she lost custody", err, codes.FailedPrecondition, "gone")
	custody(sandra, true)
	// A secretary who is the child's mother is a guardian and nothing else.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user(sandra), int32(authz.RoleSecretary))
	_, err = s.svc.GetFamilyFormChanges(s.as(sandra), &corev1.GetFamilyFormChangesRequest{StudentId: s.mael})
	want(t, "her own child", err, codes.PermissionDenied, "student")
	if all, err := s.svc.ListFamilyFormChanges(s.as(sandra), nil); err != nil || len(all.Children) != 0 {
		t.Errorf("her own child in the list: %v, %v", all, err)
	}
	_, err = s.svc.GetChildData(s.as(sandra), &corev1.GetChildDataRequest{StudentId: s.mael})
	want(t, "the data of her own child", err, codes.PermissionDenied, "student")

	for _, f := range []string{"form.skills", "core.languages"} {
		s.mustTake(f)
	}
	s.exec(`UPDATE students SET nationality = 'IT' WHERE student_id = $1::uuid`, s.mael)
	keys := func(who string) string {
		out, err := s.svc.GetChildData(s.as(who), &corev1.GetChildDataRequest{StudentId: s.mael})
		if err != nil {
			return status.Convert(err).Message()
		}
		var list []string
		for _, d := range out.Data {
			list = append(list, d.Field.Key)
		}
		return strings.Join(list, " ")
	}
	s.eq("the office", keys(andrea), "core.birth_date core.ahv_number core.nationalities core.languages core.contacts form.travelcard form.skills")
	s.eq("the coach, without the AHV number and the nationality", keys(lukas), "core.birth_date core.languages core.contacts form.travelcard form.skills")
	s.eq("a teacher who has nothing to do with the child", keys(petra), "student")
	s.eq("a guardian", keys(mirjam), "student")

	// Later than ten minutes the office gives its second factor again.
	s.clock.Set(s.clock.Now().Add(11 * time.Minute))
	_, err = s.svc.GetFamilyFormChanges(s.as(andrea), &corev1.GetFamilyFormChangesRequest{StudentId: s.mael})
	want(t, "without a fresh second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, err = s.decide(andrea, c, false, "x")
	want(t, "deciding without one", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	// After her last day nobody fills in a form.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-01') WHERE student_id = $1::uuid`, s.mael)
	want(t, "after his last day", reads(reto), codes.PermissionDenied, "student")
}

// The school puts the form together: per level, in its order, with blocks and fields of its own (UJ-17.S160, E162).
//
// @UJ-17.E162
func TestSettings(t *testing.T) {
	s := newSite(t)
	ctx := s.as(karin)
	read := func() *corev1.GetFamilyFormSettingsResponse {
		t.Helper()
		out, err := s.svc.GetFamilyFormSettings(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	save := func(b *corev1.FamilyFormBlock) (string, error) {
		out, err := s.svc.SaveFamilyFormBlock(ctx, &corev1.SaveFamilyFormBlockRequest{IdempotencyKey: key(), Block: b})
		return out.GetBlockId(), err
	}
	const (
		yes    = corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO
		number = corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER
		choice = corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE
		line   = corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT
		office = corev1.FamilyFormReaders_FAMILY_FORM_READERS_OFFICE
	)
	wood := func() *corev1.FamilyFormBlock {
		return &corev1.FamilyFormBlock{Title: "Waldtag", Note: "Für die Ausflüge", Readers: office, Fields: []*corev1.ChildField{{Name: "Zeckenimpfung", Kind: yes}, {Name: "Schuhgrösse", Kind: number},
			{Name: "Hose", Kind: choice, Options: []*corev1.ChildFieldOption{{Name: "kurz"}, {Name: "lang"}}}}}
	}
	id, err := save(wood())
	if err != nil {
		t.Fatal(err)
	}
	all := read()
	own := all.Blocks[len(all.Blocks)-1]
	if own.Id != id || own.Title != "Waldtag" || len(own.Fields) != 3 || own.Fields[2].Options[1].Name != "lang" || !all.Levels[0].Everything {
		t.Fatalf("the new block: %v", own)
	}
	// Mael's level shows two blocks alone, the own one first.
	level := s.text(`SELECT student_level_id($1::uuid, '2026-11-18', '2026-11-18')::text`, s.mael)
	i := slices.IndexFunc(all.Levels, func(l *corev1.FamilyFormLevel) bool { return l.LevelId == level })
	skills := all.Blocks[slices.IndexFunc(all.Blocks, func(b *corev1.FamilyFormBlock) bool { return b.Builtin == "SKILLS" })].Id
	set := func(version int64, blocks ...string) (*corev1.SaveFamilyFormLevelResponse, error) {
		return s.svc.SaveFamilyFormLevel(ctx, &corev1.SaveFamilyFormLevelRequest{IdempotencyKey: key(), LevelId: level, RowVersion: version, BlockIds: blocks})
	}
	if out, err := set(0, id, skills); err != nil || out.RowVersion != 1 {
		t.Fatalf("a level: %v, %v", out, err)
	}
	if l := read().Levels[i]; l.Everything || strings.Join(l.BlockIds, " ") != id+" "+skills {
		t.Errorf("the level: %v", l)
	}
	s.eq("the block of a feature that is off keeps its place", s.text(`SELECT (count(*) > 2)::text FROM family_form_level_blocks WHERE level_id = $1::uuid`, level), "true")
	f := s.form(sandra, s.mael)
	if len(f.Sections) != 2 || f.Sections[0].Block.Title != "Waldtag" || f.Sections[1].Block.Builtin != "SKILLS" {
		t.Fatalf("the form: %v", f.Sections)
	}
	if f := s.form(mirjam, s.student("Leo", "Keller")); len(f.Sections) != 7 && s.text(`SELECT student_level_id($1::uuid, '2026-11-18', '2026-11-18')::text`, s.student("Leo", "Keller")) != level {
		t.Errorf("another level shows everything: %d", len(f.Sections))
	}
	_, err = set(0, id)
	want(t, "an old page", err, codes.Aborted, "stale")
	_, err = set(1, id, id)
	want(t, "a block twice", err, codes.InvalidArgument, "block_ids")
	_, err = set(1, key())
	want(t, "an unknown block", err, codes.InvalidArgument, "block_ids")
	_, err = s.svc.SaveFamilyFormLevel(ctx, &corev1.SaveFamilyFormLevelRequest{IdempotencyKey: key(), LevelId: key()})
	want(t, "an unknown level", err, codes.NotFound, "level")
	_, err = s.svc.SaveFamilyFormLevel(ctx, &corev1.SaveFamilyFormLevelRequest{IdempotencyKey: key(), LevelId: "x"})
	want(t, "no level", err, codes.InvalidArgument, "level_id")

	// The family answers; the values are checked by the kind of the field.
	tick, size, trousers := own.Fields[0], own.Fields[1], own.Fields[2]
	for _, c := range []struct {
		what, field string
		v           *corev1.ChildValue
		message     string
	}{
		{"a text for a number", size.Key, text("gross"), "number"},
		{"a yes for a text", size.Key, &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: true}}, "value"},
		{"an unknown option", trousers.Key, text(key()), "option"},
		{"a long text", "form.skills", text(strings.Repeat("x", 1001)), "text"},
	} {
		_, err := s.answer(sandra, s.mael, c.field, c.v)
		want(t, c.what, err, codes.InvalidArgument, c.message)
	}
	s.mustAnswer(sandra, tick.Key, &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: false}})
	s.mustAnswer(sandra, size.Key, text("35,50"))
	s.mustAnswer(sandra, trousers.Key, text(trousers.Options[1].Id))
	s.mustConfirm(sandra, 3)
	s.eq("a number", s.change(size.Key).After.GetText(), "35.5")
	s.mustTake(tick.Key)
	if v := item(s.form(reto, s.mael), tick.Key).Value; v == nil || v.GetYesNo() {
		t.Errorf("no is an answer: %v", v)
	}

	// What a child has answered stays.
	b := read().Blocks[len(all.Blocks)-1]
	b.Title, b.Fields[0].Name = "Waldtage", "Zecken"
	if _, err := save(b); err != nil {
		t.Fatalf("other names: %v", err)
	}
	_, err = save(b)
	want(t, "the old version", err, codes.Aborted, "stale")
	b = read().Blocks[len(all.Blocks)-1]
	less := func(change func(b *corev1.FamilyFormBlock)) error {
		b := read().Blocks[len(all.Blocks)-1]
		change(b)
		_, err := save(b)
		return err
	}
	want(t, "a field with an answer goes", less(func(b *corev1.FamilyFormBlock) { b.Fields = b.Fields[1:] }), codes.FailedPrecondition, "in_use")
	want(t, "it gets another kind", less(func(b *corev1.FamilyFormBlock) { b.Fields[1].Kind = line }), codes.FailedPrecondition, "in_use")
	want(t, "an option goes", less(func(b *corev1.FamilyFormBlock) {
		b.Fields[2].Options = append(b.Fields[2].Options[:1], &corev1.ChildFieldOption{Name: "Rock"})
	}), codes.FailedPrecondition, "in_use")
	_, err = s.svc.RemoveFamilyFormBlock(ctx, &corev1.RemoveFamilyFormBlockRequest{IdempotencyKey: key(), BlockId: id})
	want(t, "the block goes", err, codes.FailedPrecondition, "in_use")

	for what, c := range map[string]struct {
		change  func(b *corev1.FamilyFormBlock)
		message string
	}{
		"no title":         {func(b *corev1.FamilyFormBlock) { b.Title = " " }, "title"},
		"a long note":      {func(b *corev1.FamilyFormBlock) { b.Note = strings.Repeat("x", 501) }, "note"},
		"no readers":       {func(b *corev1.FamilyFormBlock) { b.Readers = 0 }, "readers"},
		"no fields":        {func(b *corev1.FamilyFormBlock) { b.Fields = nil }, "fields"},
		"a nameless field": {func(b *corev1.FamilyFormBlock) { b.Fields[0].Name = "" }, "field_name"},
		"another kind":     {func(b *corev1.FamilyFormBlock) { b.Fields[0].Kind = corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK }, "field_kind"},
		"one option":       {func(b *corev1.FamilyFormBlock) { b.Fields[2].Options = b.Fields[2].Options[:1] }, "options"},
		"the same option":  {func(b *corev1.FamilyFormBlock) { b.Fields[2].Options[1].Name = "KURZ" }, "options"},
		"an empty option":  {func(b *corev1.FamilyFormBlock) { b.Fields[2].Options[1].Name = "" }, "options"},
		"a bad option":     {func(b *corev1.FamilyFormBlock) { b.Fields[2].Options[1].Id = "x" }, "options"},
		"a bad key":        {func(b *corev1.FamilyFormBlock) { b.Fields[0].Key = "x" }, "fields"},
		"a bad ID":         {func(b *corev1.FamilyFormBlock) { b.Id = "x" }, "block_id"},
		"a field twice":    {func(b *corev1.FamilyFormBlock) { b.Fields[0].Key, b.Fields[1].Key = tick.Key, tick.Key }, "fields"},
	} {
		b := wood()
		c.change(b)
		_, err := save(b)
		want(t, what, err, codes.InvalidArgument, c.message)
	}
	twin := wood()
	twin.Title = "WALDTAGE"
	_, err = save(twin)
	want(t, "the same title", err, codes.AlreadyExists, "title")
	twin.Title, twin.Fields[0].Key = "Neu", "form."+key()
	_, err = save(twin)
	want(t, "a field of another block", err, codes.Aborted, "stale")
	twin.Fields[0].Key, twin.Fields[2].Options[0].Id = "", key()
	_, err = save(twin)
	want(t, "an unknown option", err, codes.Aborted, "stale")
	twin.Fields[2].Options[0].Id = ""
	spare, err := save(twin)
	if err != nil {
		t.Fatal(err)
	}
	// Nobody has answered: fields, options and the whole block go.
	rest := read().Blocks[len(all.Blocks)]
	rest.Fields = []*corev1.ChildField{rest.Fields[2]}
	rest.Fields[0].Options = append(rest.Fields[0].Options[1:], &corev1.ChildFieldOption{Name: "Rock"})
	if _, err := save(rest); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.RemoveFamilyFormBlock(ctx, &corev1.RemoveFamilyFormBlockRequest{IdempotencyKey: key(), BlockId: spare}); err != nil {
		t.Error(err)
	}
	_, err = s.svc.RemoveFamilyFormBlock(ctx, &corev1.RemoveFamilyFormBlockRequest{IdempotencyKey: key(), BlockId: skills})
	want(t, "a block of the program", err, codes.NotFound, "block")
	_, err = s.svc.RemoveFamilyFormBlock(ctx, &corev1.RemoveFamilyFormBlockRequest{IdempotencyKey: key(), BlockId: "x"})
	want(t, "no block", err, codes.InvalidArgument, "block_id")
	wood2 := wood()
	wood2.Id, wood2.Title = skills, "x"
	_, err = save(wood2)
	want(t, "changing a block of the program", err, codes.NotFound, "block")
}

// The contacts: the family puts them in its order, adds and removes, and a guardian with custody always stays.
func TestForm_contacts(t *testing.T) {
	s := newSite(t)
	f := item(s.form(sandra, s.mael), "core.contacts").Value.GetContacts()
	if len(f.Contacts) < 2 || !f.Contacts[0].Guardian || len(f.Contacts[0].Phones) != 0 {
		t.Fatalf("the list: %v", f)
	}
	grandma := &corev1.EmergencyContact{Name: "Rosa Wyss", Relationship: "Grossmutter", Phones: []string{"026 000 11 22"}, PhoneKinds: []corev1.PhoneKind{corev1.PhoneKind_PHONE_KIND_PRIVATE}, Email: "rosa@example.ch", Pickup: true}
	next := func(list ...*corev1.EmergencyContact) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Contacts{Contacts: &corev1.EmergencyContacts{Contacts: list}}}
	}
	_, err := s.answer(sandra, s.mael, "core.contacts", next(&corev1.EmergencyContact{Name: "Rosa"}))
	want(t, "without a number", err, codes.InvalidArgument, "phones")
	many := []*corev1.EmergencyContact{}
	for range 12 {
		many = append(many, grandma)
	}
	_, err = s.answer(sandra, s.mael, "core.contacts", next(many...))
	want(t, "too many", err, codes.FailedPrecondition, "full")
	bad := &corev1.EmergencyContact{Name: "Rosa", RoleId: key(), Phones: grandma.Phones}
	_, err = s.answer(sandra, s.mael, "core.contacts", next(bad))
	want(t, "an unknown role", err, codes.InvalidArgument, "role_id")

	s.mustAnswer(sandra, "core.contacts", next(f.Contacts[1], grandma))
	s.mustConfirm(sandra, 1)
	s.mustTake("core.contacts")
	got := item(s.form(reto, s.mael), "core.contacts").Value.GetContacts().Contacts
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	s.eq("the order", strings.Join(names, ","), f.Contacts[1].Name+",Rosa Wyss,"+f.Contacts[0].Name)
	if got[1].Phones[0] != "+41260001122" || !got[1].Pickup {
		t.Errorf("Rosa: %v", got[1])
	}
	// The same list again is no change; without Rosa she goes.
	if out, err := s.answer(reto, s.mael, "core.contacts", next(got...)); err != nil || out.RowVersion != 0 {
		t.Errorf("the same list: %v, %v", out, err)
	}
	s.mustAnswer(reto, "core.contacts", next(got[0], got[2]))
	s.mustConfirm(reto, 1)
	s.mustTake("core.contacts")
	s.eq("Rosa has gone", s.text(`SELECT count(*)::text FROM emergency_contacts WHERE student_id = $1::uuid AND name = 'Rosa Wyss'`, s.mael), "0")
}

// What cannot be saved as a value of core.
func TestForm_wrongValues(t *testing.T) {
	s := newSite(t)
	for what, c := range map[string]struct {
		field, message string
		v              *corev1.ChildValue
	}{
		"a birth date to come":      {"core.birth_date", "birth_date", birth(2027, 1, 1)},
		"an AHV number with a typo": {"core.ahv_number", "ahv_number", text("756.1234.5678.98")},
		"a country":                 {"core.nationalities", "codes", list("CHE")},
		"a language":                {"core.languages", "codes", list("deu")},
		"too many":                  {"core.languages", "codes", list("de", "fr", "it", "en", "es", "pt")},
		"no code":                   {"core.nationalities", "codes", list("")},
		"half an address":           {"core.own_contact", "postal_code", &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: &corev1.ChildOwnContact{Address: &corev1.Address{Street: "x", CountryCode: "CH"}}}}},
		"no number":                 {"core.own_contact", "phone:MOBILE", &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: &corev1.ChildOwnContact{Phones: []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: "1"}}}}}},
		"no kind":                   {"core.own_contact", "phone_kind", &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: &corev1.ChildOwnContact{Phones: []*corev1.Phone{{Number: "1"}}}}}},
	} {
		_, err := s.answer(sandra, s.mael, c.field, c.v)
		want(t, what, err, codes.InvalidArgument, c.message)
	}
	_, err := s.svc.SaveFamilyFormAnswer(s.as(sandra), &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "x"})
	want(t, "no such field", err, codes.NotFound, "field")
	for what, call := range map[string]func(ctx context.Context) error{
		"GetFamilyForm": func(ctx context.Context) error {
			_, err := s.svc.GetFamilyForm(ctx, &corev1.GetFamilyFormRequest{StudentId: "x"})
			return err
		},
		"SaveFamilyFormAnswer": func(ctx context.Context) error {
			_, err := s.svc.SaveFamilyFormAnswer(ctx, &corev1.SaveFamilyFormAnswerRequest{StudentId: "x"})
			return err
		},
		"ConfirmFamilyForm": func(ctx context.Context) error {
			_, err := s.svc.ConfirmFamilyForm(ctx, &corev1.ConfirmFamilyFormRequest{StudentId: "x"})
			return err
		},
		"GetFamilyFormChanges": func(ctx context.Context) error {
			_, err := s.svc.GetFamilyFormChanges(ctx, &corev1.GetFamilyFormChangesRequest{StudentId: "x"})
			return err
		},
		"DecideFamilyFormChange": func(ctx context.Context) error {
			_, err := s.svc.DecideFamilyFormChange(ctx, &corev1.DecideFamilyFormChangeRequest{StudentId: "x"})
			return err
		},
		"GetChildData": func(ctx context.Context) error {
			_, err := s.svc.GetChildData(ctx, &corev1.GetChildDataRequest{StudentId: "x"})
			return err
		},
	} {
		want(t, what, call(s.as(sandra)), codes.InvalidArgument, "student_id")
		want(t, what+" without a session", call(context.Background()), codes.Unauthenticated, "no session")
	}
	for what, call := range map[string]func() error{
		"ListFamilyForms":       func() error { _, err := s.svc.ListFamilyForms(context.Background(), nil); return err },
		"ListFamilyFormChanges": func() error { _, err := s.svc.ListFamilyFormChanges(context.Background(), nil); return err },
		"SaveFamilyFormLevel":   func() error { _, err := s.svc.SaveFamilyFormLevel(context.Background(), nil); return err },
		"SaveFamilyFormBlock":   func() error { _, err := s.svc.SaveFamilyFormBlock(context.Background(), nil); return err },
		"RemoveFamilyFormBlock": func() error { _, err := s.svc.RemoveFamilyFormBlock(context.Background(), nil); return err },
	} {
		want(t, what, call(), codes.Unauthenticated, "no session")
	}
	_, err = s.svc.DecideFamilyFormChange(s.as(andrea), &corev1.DecideFamilyFormChangeRequest{StudentId: s.mael, ChangeId: "x"})
	want(t, "no change", err, codes.InvalidArgument, "change_id")
	_, err = s.svc.DecideFamilyFormChange(s.as(andrea), &corev1.DecideFamilyFormChangeRequest{StudentId: s.mael, ChangeId: key()})
	want(t, "declined without a reason", err, codes.InvalidArgument, "reason")
}

// A sealed value that does not open is neither empty nor replaced (WORKFLOW §3.3), and without a key nothing is kept.
func TestForm_unreadable(t *testing.T) {
	s := newSite(t)
	s.sick.text = "Asthma"
	s.mustAnswer(sandra, "test.sick", text("Heuschnupfen"))
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustConfirm(sandra, 2)
	s.mustAnswer(reto, "form.skills", text("Klettern"))
	s.sick.shut = true
	if x := item(s.form(reto, s.mael), "test.sick"); !x.Unreadable || x.Value != nil {
		t.Errorf("the form: %v", x)
	}
	_, err := s.answer(reto, s.mael, "test.sick", text("x"))
	want(t, "answering", err, codes.FailedPrecondition, "unreadable")
	c := s.change("test.sick")
	if !c.Unreadable || c.Outdated {
		t.Errorf("the office: %v", c)
	}
	_, err = s.decide(andrea, c, true, "")
	want(t, "taking it over", err, codes.FailedPrecondition, "unreadable")
	if !strings.Contains(s.sick.seen, "-") {
		t.Error("a look that failed is no entry of the log")
	}
	// With another key nothing opens, neither what waits nor what was typed.
	other, _ := crypto.ParseKeys(crypto.NewKeySpec())
	s.sick.shut = false
	s.svc = s.on(s.pool, other)
	if x := item(s.form(reto, s.mael), "form.skills"); !x.Unreadable || !x.Answer.Outdated {
		t.Errorf("with another key: %v", x)
	}
	if c := s.change("form.skills"); !c.Unreadable {
		t.Errorf("with another key: %v", c)
	}
	s.svc = s.on(s.pool, nil)
	_, err = s.answer(sandra, s.mael, "form.travelcard", text(item(s.form(sandra, s.mael), "form.travelcard").Field.Options[0].Id))
	want(t, "without a key", err, codes.Internal, "internal")
}

// What is over goes: an answer after a year, a decision after a year, everything about a child a year after she left; nothing before.
func TestMaintain(t *testing.T) {
	s := newSite(t)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustConfirm(sandra, 1)
	s.mustTake("form.skills")
	s.mustAnswer(sandra, "form.skills", text("Malen"))
	s.mustConfirm(sandra, 1)
	s.mustAnswer(reto, "form.skills", text("Klettern"))
	count := func() string {
		return s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM family_form_answers), (SELECT count(*) FROM family_form_changes), (SELECT count(*) FROM child_field_values), (SELECT count(*) FROM family_form_confirmations))`)
	}
	at := func(y, m, d int) {
		t.Helper()
		if err := familyform.Maintain(context.Background(), s.pool, time.Date(y, time.Month(m), d, 3, 30, 0, 0, clock.Zurich)); err != nil {
			t.Fatal(err)
		}
	}
	at(2027, 11, 18)
	s.eq("within the year", count(), "1 2 1 2")
	at(2027, 11, 19)
	s.eq("after a year", count(), "0 1 1 2")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-01') WHERE student_id = $1::uuid`, s.mael)
	at(2027, 12, 31)
	s.eq("a day less than a year after he left", count(), "0 1 1 2")
	at(2028, 1, 1)
	s.eq("a year after he left", count(), "0 0 0 0")
}

// The notices name the child, never a field; the reason only when it says nothing about health.
func TestNotices(t *testing.T) {
	s := newSite(t)
	reg := notify.NewRegistry()
	familyform.Register(reg, notify.NewTopics())
	s.mustAnswer(sandra, "test.sick", text("Heuschnupfen"))
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(sandra, "core.own_contact", &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: &corev1.ChildOwnContact{
		Phones: []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_WORK, Number: "079 000 11 22"}}}}})
	s.mustConfirm(sandra, 3)
	for _, f := range []string{"test.sick", "form.skills"} {
		if _, err := s.decide(andrea, s.change(f), false, "Kein Platz"); err != nil {
			t.Fatal(err)
		}
	}
	s.mustTake("core.own_contact")
	s.eq("her own contact concerns her alone", s.told(familyform.KindTaken), "Sandra")
	out, _, err := notify.NewReader(reg).List(context.Background(), s.pool, authz.Subject{UserID: s.user(sandra), Roles: authz.RoleGuardian}, s.clock.Now(), i18n.DeCH, 50)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, n := range out {
		texts = append(texts, n.What+" "+n.Link)
	}
	slices.Sort(texts)
	link := " /family-form/" + s.mael
	s.eq("Sandra reads", strings.Join(texts, "\n"), strings.Join([]string{
		"Das Sekretariat hat die Änderungen im Formular von Mael Wyss geprüft." + link,
		"Das Sekretariat hat eine Änderung im Formular von Mael Wyss nicht übernommen. Die bisherige Angabe gilt weiter." + link,
		"Das Sekretariat hat eine Änderung im Formular von Mael Wyss nicht übernommen. Die bisherige Angabe gilt weiter. Begründung: Kein Platz" + link}, "\n"))
	// Without a secretary the school admins decide.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE roles & $1::int <> 0`, int32(authz.RoleSecretary))
	s.exec(`DELETE FROM notifications`)
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustConfirm(sandra, 1)
	s.eq("the school admin", s.told(familyform.KindAsked), s.text(`SELECT string_agg(first_name, ',' ORDER BY first_name) FROM users WHERE roles & $1::int <> 0 AND status = 'ACTIVE'`, int32(authz.RoleSchoolAdmin)))
}

// The database goes away at any statement: the call says so, and nothing is half stored.
func TestEveryFailedStatementStopsTheCall(t *testing.T) {
	s := newSite(t)
	s.sick.text = "Asthma"
	s.mustAnswer(sandra, "form.skills", text("Backen"))
	s.mustAnswer(sandra, "core.languages", list("it", "de"))
	s.mustConfirm(sandra, 2)
	s.mustAnswer(sandra, "core.birth_date", birth(2016, 3, 2))
	s.mustAnswer(sandra, "form.skills", text("Malen"))
	parent, desk, admin := s.as(sandra), s.as(andrea), s.as(karin)
	form, waits := s.form(sandra, s.mael), s.changes(andrea)
	healthy := s.svc
	pool, cut := testfx.Faulty(t, s.pool)
	svc := s.on(pool, s.keys)
	run := func(what string, do func() error) { cut.EveryStatement(t, s.pool, what, waited, do) }
	run("ListFamilyForms", func() error { _, err := svc.ListFamilyForms(parent, nil); return err })
	run("GetFamilyForm", func() error {
		_, err := svc.GetFamilyForm(parent, &corev1.GetFamilyFormRequest{StudentId: s.mael})
		return err
	})
	run("GetFamilyFormSettings", func() error { _, err := svc.GetFamilyFormSettings(admin, nil); return err })
	run("ListFamilyFormChanges", func() error { _, err := svc.ListFamilyFormChanges(desk, nil); return err })
	run("GetFamilyFormChanges", func() error {
		_, err := svc.GetFamilyFormChanges(desk, &corev1.GetFamilyFormChangesRequest{StudentId: s.mael})
		return err
	})
	run("GetChildData", func() error {
		_, err := svc.GetChildData(s.as(lukas), &corev1.GetChildDataRequest{StudentId: s.mael})
		return err
	})
	run("SaveFamilyFormAnswer", func() error {
		_, err := svc.SaveFamilyFormAnswer(parent, &corev1.SaveFamilyFormAnswerRequest{IdempotencyKey: key(), StudentId: s.mael, FieldKey: "test.sick", Value: text("x"), Seen: item(form, "test.sick").Seen})
		return err
	})
	s.svc = healthy
	for _, c := range waits.Changes {
		run("DecideFamilyFormChange", func() error {
			_, err := svc.DecideFamilyFormChange(desk, &corev1.DecideFamilyFormChangeRequest{IdempotencyKey: key(), StudentId: s.mael, ChangeId: c.Id, Accept: true, Seen: c.Seen})
			return err
		})
	}
	for _, f := range []string{"core.birth_date", "form.skills"} { // what the office took over meanwhile
		x := item(s.form(sandra, s.mael), f)
		if x.Answer.GetOutdated() {
			s.mustAnswer(sandra, f, x.Answer.Value)
		}
	}
	seen := s.form(sandra, s.mael).Seen
	run("ConfirmFamilyForm", func() error {
		_, err := svc.ConfirmFamilyForm(parent, &corev1.ConfirmFamilyFormRequest{IdempotencyKey: key(), StudentId: s.mael, Seen: seen})
		return err
	})
	level := s.text(`SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1`)
	run("SaveFamilyFormLevel", func() error {
		_, err := svc.SaveFamilyFormLevel(admin, &corev1.SaveFamilyFormLevelRequest{IdempotencyKey: key(), LevelId: level})
		return err
	})
	var id string
	block := &corev1.FamilyFormBlock{Title: "Wald", Readers: corev1.FamilyFormReaders_FAMILY_FORM_READERS_TEACHERS, Fields: []*corev1.ChildField{{Name: "Hose", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE,
		Options: []*corev1.ChildFieldOption{{Name: "kurz"}, {Name: "lang"}}}}}
	run("SaveFamilyFormBlock", func() error {
		out, err := svc.SaveFamilyFormBlock(admin, &corev1.SaveFamilyFormBlockRequest{IdempotencyKey: key(), Block: block})
		id = out.GetBlockId()
		return err
	})
	all, err := s.svc.GetFamilyFormSettings(admin, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed := all.Blocks[len(all.Blocks)-1]
	changed.Fields[0].Options[0] = &corev1.ChildFieldOption{Name: "Rock"}
	run("changing a block", func() error {
		_, err := svc.SaveFamilyFormBlock(admin, &corev1.SaveFamilyFormBlockRequest{IdempotencyKey: key(), Block: changed})
		return err
	})
	run("RemoveFamilyFormBlock", func() error {
		_, err := svc.RemoveFamilyFormBlock(admin, &corev1.RemoveFamilyFormBlockRequest{IdempotencyKey: key(), BlockId: id})
		return err
	})
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if err := familyform.Maintain(gone, s.pool, s.clock.Now()); !errors.Is(err, context.Canceled) {
		t.Errorf("the maintenance without a database: %v", err)
	}
}
