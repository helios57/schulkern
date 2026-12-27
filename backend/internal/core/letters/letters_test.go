package letters_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	andrea = "Andrea Brunner" // the secretary
	karin  = "Karin Tobler"   // the school admin
	mirjam = "Mirjam Keller"
	sandra = "Sandra Wyss"
	reto   = "Reto Wyss"
)

type site struct {
	t                *testing.T
	pool             *pgxpool.Pool
	clock            *clocktest.FakeClock
	spec             string
	svc              *letters.Service
	leo, nora, mael  string
	here             string // the site Spielhausen
	trial            string // Lina Baumann
	schnuppern, bill string
}

// newSite is the school on Tuesday 2027-02-09 with the site Spielhausen, Karin as the one who signs, and Lina who comes from 3 to 5 March.
func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(time.Date(2027, 2, 9, 9, 0, 0, 0, clock.Zurich)), spec: crypto.NewKeySpec()}
	s.on(s.keys(s.spec))
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE status <> 'ACTIVE'`)
	s.exec(`INSERT INTO sites (name) VALUES ('Spielhausen')`)
	s.here = s.text(`SELECT site_id::text FROM sites WHERE name = 'Spielhausen'`)
	s.leo, s.nora, s.mael = s.student("Leo", "Keller"), s.student("Norah", "Keller"), s.student("Mael", "Wyss")
	s.schnuppern, s.bill = s.template("Schnupperbestätigung"), s.template("Schulbestätigung")
	added, err := s.svc.SaveTrialChild(s.as(andrea), &corev1.SaveTrialChildRequest{IdempotencyKey: key(), Child: s.lina()})
	s.ok("adding Lina", err)
	s.trial = added.Id
	return s
}

func (s *site) keys(spec string) *crypto.Keys {
	keys, err := crypto.ParseKeys(spec)
	s.ok("the keys", err)
	return keys
}

func (s *site) on(keys *crypto.Keys) { s.with(s.pool, keys) }

func (s *site) with(pool *pgxpool.Pool, keys *crypto.Keys) {
	hooks := &people.Hooks{}
	dir := &childdata.Directory{}
	dir.Add(childdata.Core(keys, hooks, func(context.Context, pgx.Tx, time.Time, string, ...string) error { return nil })...)
	dir.Add(childdata.School(hooks)...)
	s.svc = letters.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), keys, dir, func() {})
}

func (s *site) lina() *corev1.TrialChild {
	return &corev1.TrialChild{FirstName: "Lina", LastName: "Baumann", SiteId: s.here, FirstDay: on(2027, 3, 3), LastDay: on(2027, 3, 5), Parents: "Eva und Jan Baumann",
		Address: &corev1.Address{Street: "Ahornweg", BuildingNumber: "7", PostalCode: "9999", Town: "Spielwil", CountryCode: "CH"}}
}

func on(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

func key() string { return uuid.New().String() }

func (s *site) ok(what string, err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatalf("%s: %v", what, err)
	}
}

func (s *site) eq(what string, got, want any) {
	s.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		s.t.Errorf("%s: %q, want %q", what, fmt.Sprint(got), fmt.Sprint(want))
	}
}

func (s *site) refused(what string, err error, code codes.Code, message string) {
	s.t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		s.t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	s.ok(sql, s.pool.QueryRow(context.Background(), sql, args...).Scan(&v))
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	_, err := s.pool.Exec(context.Background(), sql, args...)
	s.ok(sql, err)
}

func (s *site) student(first, last string) string {
	return s.text(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) template(name string) string {
	return s.text(`SELECT template_id::text FROM letter_templates WHERE name = $1`, name)
}

func (s *site) user(name string) string {
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) as(name string) context.Context {
	s.t.Helper()
	var roles int32
	id := s.user(name)
	s.ok(name, s.pool.QueryRow(context.Background(), `SELECT roles_at(user_id, roles, $2) FROM users WHERE user_id = $1::uuid`, id, s.clock.Now()).Scan(&roles))
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: uuid.New().String(), Roles: authz.Role(roles)})
}

// guardian makes somebody a guardian of a child.
func (s *site) guardian(name, student string) {
	s.t.Helper()
	id := s.user(name)
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, id, int32(authz.RoleGuardian))
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) SELECT $1::uuid, $2, $2 WHERE NOT EXISTS (SELECT 1 FROM guardians WHERE user_id = $1::uuid)`, id, s.clock.Now())
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, true, false, daterange('2026-08-01', NULL) FROM guardians WHERE user_id = $2::uuid`, student, id)
}

// home gives somebody a household of her own with an address.
func (s *site) home(name, street string) {
	s.t.Helper()
	s.exec(`WITH h AS (INSERT INTO households (street, building_number, postal_code, town, country_code) VALUES ($2, '1', '9999', 'Spielwil', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE user_id = $1::uuid`, s.user(name), street)
}

func (s *site) draft(who string, req *corev1.GetLetterDraftRequest) *corev1.GetLetterDraftResponse {
	s.t.Helper()
	out, err := s.svc.GetLetterDraft(s.as(who), req)
	s.ok("drafting", err)
	return out
}

// write drafts and writes a letter.
func (s *site) write(who string, req *corev1.GetLetterDraftRequest) string {
	s.t.Helper()
	out, err := s.svc.WriteLetter(s.as(who), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: req, Fingerprint: s.draft(who, req).Fingerprint})
	s.ok("writing", err)
	return out.Id
}

type pieces struct {
	grpc.ServerStream
	ctx  context.Context
	name string
	data []byte
}

func (p *pieces) Context() context.Context { return p.ctx }
func (p *pieces) Send(r *corev1.OpenLetterResponse) error {
	p.name, p.data = r.GetFile().GetFileName(), append(p.data, r.GetFile().GetData()...)
	return nil
}

func (s *site) open(who, id string) (*pieces, error) {
	s.t.Helper()
	p := &pieces{ctx: s.as(who)}
	err := s.svc.OpenLetter(&corev1.OpenLetterRequest{Id: id}, p)
	return p, err
}

// has asserts that the letter shows texts, and hasNot that it does not.
func (s *site) page(id string) *pieces {
	s.t.Helper()
	p, err := s.open(andrea, id)
	s.ok("opening", err)
	return p
}

func shows(p *pieces, text string) bool {
	return bytes.Contains(pdftest.Plain(p.data), pdf.Literal(text))
}

func (s *site) shows(p *pieces, texts ...string) {
	s.t.Helper()
	for _, text := range texts {
		if !shows(p, text) {
			s.t.Errorf("the letter does not show %q", text)
		}
	}
}

// drawn is a signature as a phone draws it.
func drawn() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for x := range 300 {
		img.Set(x, 50, color.Black)
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// UJ-19.S52: the letter of a trial child, and what happens to it when she is enrolled.
func TestTrialChild_letterAndEnrolment(t *testing.T) {
	s := newSite(t)
	d := s.draft(andrea, &corev1.GetLetterDraftRequest{TrialChildId: s.trial, TemplateId: s.schnuppern})
	s.eq("title", d.Title, "Bestätigung Schnuppern für Lina Baumann")
	s.eq("body", d.Body, "Wir bestätigen hiermit, dass Lina Baumann vom 3. bis 5. März 2027 an der Spiel-Schule schnuppern wird.")
	s.eq("address", d.Address, "Eva und Jan Baumann\nAhornweg 7\n9999 Spielwil")
	s.eq("place", d.Place, "Spielhausen")
	s.eq("open", d.Open, "[]")
	s.eq("signer", d.SignerUserId, s.user(karin))

	id := s.write(andrea, &corev1.GetLetterDraftRequest{TrialChildId: s.trial, TemplateId: s.schnuppern, DatedOn: on(2027, 2, 8)})
	p := s.page(id)
	s.eq("file", p.name, "Schnupperbestätigung-2027-02-08.pdf")
	s.shows(p, "Eva und Jan Baumann", "Ahornweg 7", "Spielhausen, 8. Februar 2027", karin, "Schulleitung")
	list, err := s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{TrialChildId: s.trial})
	s.ok("listing", err)
	s.eq("letters of Lina", fmt.Sprint(list.ChildName, len(list.Letters), list.Letters[0].AddressedTo, list.Letters[0].MaySend, list.Letters[0].WrittenBy), "Lina Baumann1Eva und Jan Baumannfalse"+andrea)
	_, err = s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: id})
	s.refused("a trial child's letter goes by post", err, codes.FailedPrecondition, "by_post")
	s.eq("she is no student", s.text(`SELECT count(*)::text FROM students WHERE last_name = 'Baumann'`), 0)

	// She is enrolled: her record, her letter and the address of her parents go over in one transaction.
	ctx := context.Background()
	admin := people.Actor{UserID: s.user(karin), Roles: authz.RoleSchoolAdmin}
	student := s.text(`INSERT INTO students (preferred_locale, first_name, last_name, created_at, updated_at) VALUES ('de-CH', 'Lina', 'Baumann', $1, $1) RETURNING student_id::text`, s.clock.Now())
	s.ok("taking over", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return people.AdoptTrial(ctx, tx, s.clock.Now(), admin, s.trial, student)
	}))
	list, err = s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{StudentId: student})
	s.ok("listing", err)
	s.eq("letters of the student", len(list.Letters), 1)
	s.shows(s.page(id), "Eva und Jan Baumann")
	for what, err := range map[string]error{
		"twice": people.AdoptTrial(ctx, s.pool, s.clock.Now(), admin, s.trial, student), "no ID": people.AdoptTrial(ctx, s.pool, s.clock.Now(), admin, "x", student),
	} {
		s.refused(what, err, codes.NotFound, "trial_child")
	}
	_, err = s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{TrialChildId: s.trial})
	s.refused("she is no trial child any more", err, codes.NotFound, "trial_child")
	d = s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: student, TemplateId: s.schnuppern})
	s.eq("the parents of the trial, until she has guardians", d.Address, "Eva und Jan Baumann\nAhornweg 7\n9999 Spielwil")

	// Both guardians get the address of the trial, in one household; an address the school had already stays.
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) SELECT user_id, $1, $1 FROM users WHERE last_name IN ('Tobler', 'Lang') ON CONFLICT DO NOTHING`, s.clock.Now())
	s.guardian(karin, student)
	s.guardian("Petra Lang", student)
	for _, name := range []string{karin, "Petra Lang", karin} {
		s.ok("the address", people.FillTrialAddress(ctx, s.pool, student, s.text(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, s.user(name))))
	}
	s.eq("one household", s.text(`SELECT count(DISTINCT household_id)::text || ' ' || min(h.street) FROM guardians g JOIN households h USING (household_id) JOIN users u USING (user_id) WHERE u.last_name IN ('Tobler', 'Lang')`), "1 Ahornweg")
	s.eq("audit", s.text(`SELECT string_agg(field, ' ' ORDER BY at, field) FROM admin_audit_log WHERE action = 'TRIAL_CHILD_CHANGED'`), "trial_added trial_enrolled")
}

// UJ-19.E51: whom a letter goes to, what is missing, and that nothing changes a written letter.
//
// @UJ-19.E51
func TestLetter_aboutAChild(t *testing.T) {
	s := newSite(t)
	s.home(sandra, "Seeweg")
	s.home(reto, "Bergweg")
	req := func(more func(*corev1.GetLetterDraftRequest)) *corev1.GetLetterDraftRequest {
		r := &corev1.GetLetterDraftRequest{StudentId: s.mael, TemplateId: s.template("Anmeldebestätigung")}
		if more != nil {
			more(r)
		}
		return r
	}
	d := s.draft(andrea, req(nil))
	s.eq("two households", len(d.Households), 2)
	by := map[string]*corev1.LetterHousehold{}
	for _, h := range d.Households {
		by[h.Names] = h
	}
	for name, other := range map[string]string{sandra: reto, reto: sandra} {
		d := s.draft(andrea, req(func(r *corev1.GetLetterDraftRequest) { r.GuardianIds = by[name].GuardianIds }))
		if strings.Contains(d.Address+d.Body, other) || !strings.HasPrefix(d.Address, name) || !strings.HasPrefix(d.Body, "Guten Tag "+name) {
			t.Errorf("the letter for %s: %q %q", name, d.Address, d.Body)
		}
	}
	_, err := s.svc.GetLetterDraft(s.as(andrea), req(func(r *corev1.GetLetterDraftRequest) {
		r.GuardianIds = append(slices.Clone(by[sandra].GuardianIds), by[reto].GuardianIds...)
	}))
	s.refused("both in one letter", err, codes.NotFound, "household")

	// What is missing is typed; the rest of the values stands.
	s.exec(`UPDATE students SET birth_date = NULL WHERE student_id = $1::uuid`, s.mael)
	bill := &corev1.GetLetterDraftRequest{StudentId: s.mael, TemplateId: s.bill}
	d = s.draft(andrea, bill)
	s.eq("missing", fmt.Sprint(d.Missing, d.Open), "[Geburtsdatum] [values]")
	if !strings.Contains(d.Body, "{Geburtsdatum}") || !strings.Contains(d.Body, "Schuljahr 2026/27") {
		t.Errorf("the body: %q", d.Body)
	}
	_, err = s.svc.WriteLetter(s.as(andrea), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: bill, Fingerprint: d.Fingerprint})
	s.refused("something is missing", err, codes.FailedPrecondition, "missing")
	bill.Values = []*corev1.LetterValue{{Placeholder: "Geburtsdatum", Value: "2. Mai 2018"}, {Placeholder: "Vorname", Value: "Niemand"}}
	if d = s.draft(andrea, bill); !strings.Contains(d.Body, "Mael Wyss, geboren am 2. Mai 2018") {
		t.Errorf("typed: %q", d.Body)
	}
	s.eq("still named as missing", d.Missing, "[Geburtsdatum]")

	// A letter that was written stays, whatever happens to the template, the name of the signer and her signature.
	_, err = s.svc.SaveOwnSignature(s.as(karin), &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Function: "Co-Schulleiterin", Picture: drawn()})
	s.ok("a signature", err)
	_, err = s.svc.WriteLetter(s.as(andrea), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: bill, Fingerprint: d.Fingerprint})
	s.refused("the signature is another one", err, codes.Aborted, "stale")
	bill.Text = &corev1.LetterText{Title: "Bestätigung", Body: "Nur dieses Mal: {Vorname}.\n\n" + strings.Repeat("Ein langer Absatz mit vielen Worten. ", 100) + "\n\nMit Grüssen"}
	id := s.write(andrea, bill)
	before := s.page(id)
	s.shows(before, "Bestätigung", "Nur dieses Mal: Mael.", "Co-Schulleiterin", "Seite 1 von 2")
	if !bytes.Contains(before.data, []byte("/DCTDecode")) {
		t.Error("the signature is not in the letter")
	}
	s.eq("the template", s.text(`SELECT title FROM letter_template_texts WHERE template_id = $1::uuid`, s.bill), "Schulbestätigung für {Vorname} {Name}")
	_, err = s.svc.RemoveLetterTemplate(s.as(karin), &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: s.bill})
	s.ok("removing the template", err)
	_, err = s.svc.SaveOwnSignature(s.as(karin), &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), RemovePicture: true})
	s.ok("removing the signature", err)
	s.clock.Advance(24 * time.Hour)
	if after := s.page(id); !bytes.Equal(after.data, before.data) {
		t.Error("the letter changed")
	}
	_, err = s.svc.GetLetterDraft(s.as(andrea), bill)
	s.refused("the template is gone", err, codes.NotFound, "template")

	// Values that the database keeps about the child.
	all := &corev1.LetterText{Title: "x", Body: "{Klasse}|{Standort}|{Eintrittsdatum}|{Datum}|{Funktion}|{Name Schulleitung}|{Letzter Schultag}|{Schnupperdaten}"}
	s.exec(`UPDATE students SET entered_on = '2025-08-01' WHERE student_id = $1::uuid`, s.leo)
	class := s.text(`SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid AND e.active_period @> '2027-02-10'::date`, s.leo)
	d = s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, TemplateId: s.schnuppern, Text: all})
	s.eq("values", d.Body, class+"|Spielhausen|1. August 2025|10. Februar 2027|Schulleitung|"+karin+"|{Letzter Schultag}|{Schnupperdaten}")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-02-06') WHERE student_id = $1::uuid`, s.leo)
	d = s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, TemplateId: s.template("Austrittsbestätigung")})
	if !strings.Contains(d.Body, "bis zum 5. Februar 2027") {
		t.Errorf("the last day: %q", d.Body)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-04-01') WHERE student_id = $1::uuid`, s.nora)
	d = s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: s.nora, TemplateId: s.template("Austrittsbestätigung")})
	if !strings.Contains(d.Body, "bis zum 31. März 2027") {
		t.Errorf("the last day that comes: %q", d.Body)
	}
}

// UJ-19.E51: the language of the letter, the address that is typed, the year and who signs.
func TestDraft_choices(t *testing.T) {
	s := newSite(t)
	s.home(mirjam, "Seeweg")
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user(mirjam))
	leo := func(more func(*corev1.GetLetterDraftRequest)) (*corev1.GetLetterDraftResponse, error) {
		r := &corev1.GetLetterDraftRequest{StudentId: s.leo, TemplateId: s.bill}
		more(r)
		return s.svc.GetLetterDraft(s.as(andrea), r)
	}
	none := func(*corev1.GetLetterDraftRequest) {}
	d, err := leo(none)
	s.ok("German", err)
	s.eq("no French text yet", d.Text.Locale, "de-CH")
	settings, err := s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
	s.ok("the settings", err)
	bill := settings.Templates[slices.IndexFunc(settings.Templates, func(x *corev1.LetterTemplate) bool { return x.Id == s.bill })]
	bill.Texts = append(bill.Texts, &corev1.LetterText{Locale: "fr-CH", Title: "Attestation pour {Vorname}", Body: "{Briefanrede}\n{Vorname}, année {Schuljahr}. {Datum}"})
	_, err = s.svc.SaveLetterTemplate(s.as(karin), &corev1.SaveLetterTemplateRequest{IdempotencyKey: key(), Template: bill})
	s.ok("a French text", err)
	d, err = leo(func(r *corev1.GetLetterDraftRequest) { r.DatedOn = on(2027, 4, 1) })
	s.ok("French", err)
	s.eq("French", d.Body, "Bonjour Mirjam Keller\nLeo, année 2026/27. 1er avril 2027")
	id := s.write(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, TemplateId: s.bill, DatedOn: on(2027, 4, 1)})
	s.shows(s.page(id), "Spielhausen, le 1er avril 2027", "Direction de l'école")
	d, err = leo(func(r *corev1.GetLetterDraftRequest) { r.Locale = "de-CH" })
	s.ok("German by hand", err)
	s.eq("German by hand", d.Text.Locale, "de-CH")

	text := func(v string) *string { return &v }
	for what, x := range map[string]struct {
		more func(*corev1.GetLetterDraftRequest)
		code codes.Code
		want string
	}{
		"nobody":       {func(r *corev1.GetLetterDraftRequest) { r.StudentId = "" }, codes.InvalidArgument, "person"},
		"two":          {func(r *corev1.GetLetterDraftRequest) { r.TrialChildId = s.trial }, codes.InvalidArgument, "person"},
		"no ID":        {func(r *corev1.GetLetterDraftRequest) { r.StudentId = "x" }, codes.InvalidArgument, "person"},
		"no student":   {func(r *corev1.GetLetterDraftRequest) { r.StudentId = key() }, codes.NotFound, "student"},
		"language":     {func(r *corev1.GetLetterDraftRequest) { r.Locale = "en" }, codes.InvalidArgument, "locale"},
		"template":     {func(r *corev1.GetLetterDraftRequest) { r.TemplateId = key() }, codes.NotFound, "template"},
		"placeholder":  {func(r *corev1.GetLetterDraftRequest) { r.Text = &corev1.LetterText{Title: "x", Body: "{Schuhgrösse}"} }, codes.InvalidArgument, "placeholder:Schuhgrösse"},
		"title":        {func(r *corev1.GetLetterDraftRequest) { r.Text = &corev1.LetterText{Body: "x"} }, codes.InvalidArgument, "title"},
		"body":         {func(r *corev1.GetLetterDraftRequest) { r.Text = &corev1.LetterText{Title: "x"} }, codes.InvalidArgument, "body"},
		"long address": {func(r *corev1.GetLetterDraftRequest) { r.Address = text(strings.Repeat("x", 71)) }, codes.InvalidArgument, "address"},
		"many lines":   {func(r *corev1.GetLetterDraftRequest) { r.Address = text("1\n2\n3\n4\n5\n6\n7") }, codes.InvalidArgument, "address"},
		"place":        {func(r *corev1.GetLetterDraftRequest) { r.Place = text("a\nb") }, codes.InvalidArgument, "place"},
		"date":         {func(r *corev1.GetLetterDraftRequest) { r.DatedOn = on(2027, 2, 30) }, codes.InvalidArgument, "dated_on"},
		"value": {func(r *corev1.GetLetterDraftRequest) {
			r.Values = []*corev1.LetterValue{{Placeholder: "Klasse", Value: strings.Repeat("x", 201)}}
		}, codes.InvalidArgument, "values"},
		"signer":           {func(r *corev1.GetLetterDraftRequest) { r.SignerUserId = s.user(andrea) }, codes.InvalidArgument, "signer_user_id"},
		"year":             {func(r *corev1.GetLetterDraftRequest) { r.YearId = key() }, codes.NotFound, "year"},
		"foreign guardian": {func(r *corev1.GetLetterDraftRequest) { r.GuardianIds = []string{key()} }, codes.NotFound, "household"},
	} {
		_, err := leo(x.more)
		s.refused(what, err, x.code, x.want)
	}

	d, err = leo(func(r *corev1.GetLetterDraftRequest) {
		r.Address, r.Place = text(" \r\n Familie Keller \r\n9999 Spielwil"), text("")
	})
	s.ok("typed", err)
	s.eq("typed", fmt.Sprintf("%q %v", d.Address, d.Open), `"Familie Keller\n9999 Spielwil" [place]`)
	d, err = leo(func(r *corev1.GetLetterDraftRequest) { r.Address = text("") })
	s.ok("no address", err)
	s.eq("no address", d.Open, "[address]")

	// A year in preparation can be chosen; without a choice it is the current one, and for a child who comes later that of her first day.
	next := s.text(`INSERT INTO academic_years (name, period) VALUES ('2027/28', daterange('2027-08-01', '2028-08-01')) RETURNING academic_year_id::text`)
	d, err = leo(func(r *corev1.GetLetterDraftRequest) { r.YearId = next })
	s.ok("the next year", err)
	s.eq("the next year", d.Years[0].Name+" "+d.YearId, "2027/28 "+next)
	coming := s.text(`INSERT INTO students (preferred_locale, first_name, last_name, created_at, updated_at) VALUES ('de-CH', 'Noa', 'Frei', $1, $1) RETURNING student_id::text`, s.clock.Now())
	s.exec(`INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) VALUES ($1::uuid, '2027-08-16', 1, 'OFFICE', $2)`, coming, s.clock.Now())
	d = s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: coming, TemplateId: s.template("Anmeldebestätigung")})
	s.eq("her year, and nobody to write to", d.YearId+fmt.Sprint(d.Missing, d.Open), next+"[Briefanrede] [values address postal]")
	if !strings.Contains(d.Body, "ab dem 16. August 2027") {
		t.Errorf("her first day: %q", d.Body)
	}

	// Who signs: the person of the site, then the one for all sites, then the only one there is.
	s.exec(`UPDATE users SET roles = roles | $1 WHERE first_name || ' ' || last_name = 'Petra Lang'`, int32(authz.RoleSchoolAdmin))
	d, err = leo(none)
	s.ok("two leaders", err)
	s.eq("nobody is responsible", fmt.Sprintf("%q %v %d", d.SignerUserId, d.Open, len(d.Leaders)), `"" [signer] 2`)
	petra := s.user("Petra Lang")
	rules := func(signers ...*corev1.LetterSiteSigner) {
		t.Helper()
		x, err := s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
		s.ok("reading", err)
		_, err = s.svc.SaveLetterRules(s.as(karin), &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), Signers: signers, TrialMonths: 6, Version: x.Version})
		s.ok("saving", err)
	}
	rules(&corev1.LetterSiteSigner{UserId: s.user(karin)}, &corev1.LetterSiteSigner{SiteId: s.here, UserId: petra})
	d, _ = leo(none)
	s.eq("of the site", d.SignerUserId, petra)
	rules(&corev1.LetterSiteSigner{UserId: s.user(karin)})
	d, _ = leo(none)
	s.eq("of all sites", d.SignerUserId, s.user(karin))
	d, _ = leo(func(r *corev1.GetLetterDraftRequest) { r.SignerUserId = petra })
	s.eq("somebody else for this letter", d.SignerUserId, petra)
}

// UJ-19.S53 and E50: the parents get a letter, and who reads, sends and deletes it.
func TestLetter_forTheParents(t *testing.T) {
	s := newSite(t)
	s.home(sandra, "Seeweg")
	households := s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: s.mael}).Households
	of := func(name string) []string {
		return households[slices.IndexFunc(households, func(h *corev1.LetterHousehold) bool { return h.Names == name })].GuardianIds
	}
	address := "Sandra Wyss\nSeeweg 1"
	id := s.write(andrea, &corev1.GetLetterDraftRequest{StudentId: s.mael, TemplateId: s.template("Anmeldebestätigung"), GuardianIds: of(sandra), Address: &address})
	_, err := s.open(sandra, id)
	s.refused("before it is sent", err, codes.NotFound, "letter")
	sent, err := s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: id})
	s.ok("sending", err)
	s.eq("sent", sent.Sent, 1)
	_, err = s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: id})
	s.refused("twice", err, codes.FailedPrecondition, "by_post")
	mine := func(who string) string {
		out, err := s.svc.ListMyLetters(s.as(who), &corev1.ListMyLettersRequest{})
		s.ok("her letters", err)
		var x []string
		for _, l := range out.Letters {
			x = append(x, l.ChildName+": "+l.Name+l.WrittenBy)
			if l.MaySend || len(l.Recipients) > 0 {
				t.Error("a family reads what only the office does")
			}
		}
		return strings.Join(x, ", ")
	}
	s.eq("Sandra has it", mine(sandra), "Mael: Anmeldebestätigung")
	s.eq("Reto does not", mine(reto), "")
	s.eq("the notice", s.text(`SELECT string_agg(u.first_name || ' ' || n.kind, ',') FROM notifications n JOIN users u USING (user_id)`), "Sandra "+letters.KindSent)
	p, err := s.open(sandra, id)
	s.ok("opening", err)
	s.shows(p, "Sandra Wyss")
	for _, who := range []string{reto, mirjam, "Lukas Meier"} {
		_, err := s.open(who, id)
		s.refused(who, err, codes.NotFound, "letter")
	}
	_, err = s.open(sandra, "x")
	s.refused("no ID", err, codes.NotFound, "letter")
	kept := func(who string) int {
		var k childdata.Kept
		principal, _ := session.PrincipalFrom(s.as(who))
		s.ok("counting", pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) (err error) {
			k, err = s.svc.Kept(context.Background(), tx, s.clock.Now(), principal, s.mael)
			return err
		}))
		return k.Count
	}
	s.eq("counts", fmt.Sprint(kept(andrea), kept(sandra), kept(reto), kept("Lukas Meier")), "1 1 0 0")

	// Whoever may not read about the child any more has none of her letters, and stands as somebody to write to by post.
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = false FROM guardians g WHERE g.guardian_id = student_guardians.guardian_id AND g.user_id = $1::uuid`, s.user(sandra))
	s.eq("without the right", mine(sandra), "")
	_, err = s.open(sandra, id)
	s.refused("without the right", err, codes.NotFound, "letter")
	s.exec(`UPDATE student_guardians SET custody = true FROM guardians g WHERE g.guardian_id = student_guardians.guardian_id AND g.user_id = $1::uuid`, s.user(sandra))

	// Somebody without an access gets it by post.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(reto))
	address = "Reto Wyss\nBergweg 2"
	post := s.write(andrea, &corev1.GetLetterDraftRequest{StudentId: s.mael, GuardianIds: of(reto), Address: &address, Values: []*corev1.LetterValue{{Placeholder: "Schnupperdaten", Value: "heute"}}})
	list, err := s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{StudentId: s.mael})
	s.ok("listing", err)
	s.eq("by post", fmt.Sprint(list.Letters[0].Id == post, list.Letters[0].MaySend, list.Letters[0].Recipients[0].ByPost, list.Letters[1].Recipients[0].ByPost, list.Letters[1].Recipients[0].SentAt != nil), "true false true false true")

	// The secretary is the mother of Norah: about her own child she neither writes nor reads as staff, but opens what was sent to her.
	own := s.write(karin, &corev1.GetLetterDraftRequest{StudentId: s.nora, TemplateId: s.bill, Values: []*corev1.LetterValue{{Placeholder: "Geburtsdatum", Value: "1. Mai 2016"}}, Address: &address})
	s.guardian(andrea, s.nora)
	_, err = s.svc.GetLetterDraft(s.as(andrea), &corev1.GetLetterDraftRequest{StudentId: s.nora})
	s.refused("writing about her own child", err, codes.PermissionDenied, "student")
	_, err = s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{StudentId: s.nora})
	s.refused("listing", err, codes.PermissionDenied, "student")
	_, err = s.open(andrea, own)
	s.refused("opening", err, codes.PermissionDenied, "student")
	_, err = s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: own})
	s.refused("sending", err, codes.PermissionDenied, "student")
	_, err = s.svc.RemoveLetter(s.as(andrea), &corev1.RemoveLetterRequest{IdempotencyKey: key(), Id: own})
	s.refused("removing", err, codes.PermissionDenied, "student")

	// Deleting takes it from the parents too, and tells nobody.
	_, err = s.svc.RemoveLetter(s.as(andrea), &corev1.RemoveLetterRequest{IdempotencyKey: key(), Id: id})
	s.ok("removing", err)
	s.eq("gone", mine(sandra), "")
	_, err = s.svc.RemoveLetter(s.as(andrea), &corev1.RemoveLetterRequest{IdempotencyKey: key(), Id: id})
	s.refused("removing twice", err, codes.NotFound, "letter")
	s.eq("notices", s.text(`SELECT count(*)::text FROM notifications`), 1)
	s.eq("the log", s.text(`SELECT string_agg(concat_ws(' ', field, after_value), ', ' ORDER BY at, entry_id) FROM admin_audit_log WHERE action = 'LETTER_CHANGED' AND subject_id = $1::uuid`, s.mael),
		"letter_written Anmeldebestätigung, letter_sent Anmeldebestätigung, letter_written Anmeldebestätigung, letter_removed Anmeldebestätigung")
}

// UJ-19.E50 and S50: what a template and the rules refuse.
func TestSettings(t *testing.T) {
	s := newSite(t)
	german := &corev1.LetterText{Locale: "de-CH", Title: "Titel", Body: "Text"}
	save := func(x *corev1.LetterTemplate) (*corev1.SaveLetterTemplateResponse, error) {
		return s.svc.SaveLetterTemplate(s.as(karin), &corev1.SaveLetterTemplateRequest{IdempotencyKey: key(), Template: x})
	}
	for what, x := range map[string]struct {
		t    *corev1.LetterTemplate
		code codes.Code
		want string
	}{
		"no name":     {&corev1.LetterTemplate{Texts: []*corev1.LetterText{german}}, codes.InvalidArgument, "name"},
		"no German":   {&corev1.LetterTemplate{Name: "x", Texts: []*corev1.LetterText{{Locale: "en", Title: "a", Body: "b"}}}, codes.InvalidArgument, "locale"},
		"twice":       {&corev1.LetterTemplate{Name: "x", Texts: []*corev1.LetterText{german, german}}, codes.InvalidArgument, "locale"},
		"placeholder": {&corev1.LetterTemplate{Name: "x", Texts: []*corev1.LetterText{{Locale: "de-CH", Title: "a", Body: "{Vorname} {Haustier}"}}}, codes.InvalidArgument, "placeholder:Haustier"},
		"title":       {&corev1.LetterTemplate{Name: "x", Texts: []*corev1.LetterText{{Locale: "de-CH", Title: "a\nb", Body: "b"}}}, codes.InvalidArgument, "title"},
		"same name":   {&corev1.LetterTemplate{Name: "schulbestätigung", Texts: []*corev1.LetterText{german}}, codes.AlreadyExists, "name"},
		"gone":        {&corev1.LetterTemplate{Id: key(), Name: "x", Texts: []*corev1.LetterText{german}}, codes.NotFound, "template"},
		"stale":       {&corev1.LetterTemplate{Id: s.bill, Name: "x", Version: 9, Texts: []*corev1.LetterText{german}}, codes.Aborted, "stale"},
	} {
		_, err := save(x.t)
		s.refused(what, err, x.code, x.want)
	}
	added, err := save(&corev1.LetterTemplate{Name: "Aufenthalt", Texts: []*corev1.LetterText{german}})
	s.ok("adding", err)
	s.eq("added", s.template("Aufenthalt"), added.Id)
	_, err = s.svc.RemoveLetterTemplate(s.as(karin), &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: "x"})
	s.refused("removing nothing", err, codes.NotFound, "template")

	got, err := s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
	s.ok("the settings", err)
	s.eq("the settings", fmt.Sprint(len(got.Templates), len(got.Placeholders), got.TrialMonths, got.Leaders[0].Name, got.Leaders[0].HasSignature), "5 14 6"+karin+"false")
	rules := func(months, confirmed int32, version int64, signers ...*corev1.LetterSiteSigner) (*corev1.SaveLetterRulesResponse, error) {
		return s.svc.SaveLetterRules(s.as(karin), &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), TrialMonths: months, ConfirmedDeletions: confirmed, Version: version, Signers: signers})
	}
	lead := &corev1.LetterSiteSigner{SiteId: s.here, UserId: s.user(karin)}
	for what, x := range map[string]struct {
		months  int32
		version int64
		signers []*corev1.LetterSiteSigner
		code    codes.Code
		want    string
	}{
		"months":  {0, got.Version, nil, codes.InvalidArgument, "trial_months"},
		"stale":   {6, got.Version + 1, nil, codes.Aborted, "stale"},
		"twice":   {6, got.Version, []*corev1.LetterSiteSigner{lead, lead}, codes.InvalidArgument, "site_id"},
		"no site": {6, got.Version, []*corev1.LetterSiteSigner{{SiteId: key(), UserId: lead.UserId}}, codes.InvalidArgument, "site_id"},
		"not her": {6, got.Version, []*corev1.LetterSiteSigner{{SiteId: s.here, UserId: s.user(andrea)}}, codes.InvalidArgument, "user_id"},
	} {
		_, err := rules(x.months, 0, x.version, x.signers...)
		s.refused(what, err, x.code, x.want)
	}
	// A shorter period says first how many it would delete.
	s.clock.Set(time.Date(2027, 5, 10, 9, 0, 0, 0, clock.Zurich))
	out, err := rules(1, 0, got.Version, lead)
	s.ok("a shorter period", err)
	s.eq("asks first", out.Deletes, 1)
	out, err = rules(1, 1, got.Version, lead)
	s.ok("confirmed", err)
	s.eq("confirmed", out.Deletes, 0)
	got, err = s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
	s.ok("the settings", err)
	s.eq("saved", fmt.Sprint(got.TrialMonths, len(got.Signers), got.Signers[0].SiteId == s.here), "1 1 true")
}

// UJ-19.E52: the signature is sealed, read by nobody else, and moves with the keys; the nightly job deletes what is over.
//
// @UJ-19.E52
func TestSignatureAndRetention(t *testing.T) {
	s := newSite(t)
	save := func(who string, r *corev1.SaveOwnSignatureRequest) error {
		r.IdempotencyKey = key()
		_, err := s.svc.SaveOwnSignature(s.as(who), r)
		return err
	}
	s.refused("no picture", save(karin, &corev1.SaveOwnSignatureRequest{Picture: []byte("%PDF")}), codes.InvalidArgument, "picture")
	s.refused("too large", save(karin, &corev1.SaveOwnSignatureRequest{Picture: make([]byte, 201<<10)}), codes.InvalidArgument, "picture")
	s.refused("function", save(karin, &corev1.SaveOwnSignatureRequest{Function: strings.Repeat("x", 81)}), codes.InvalidArgument, "function")
	mine := func(who string) *corev1.GetOwnSignatureResponse {
		out, err := s.svc.GetOwnSignature(s.as(who), &corev1.GetOwnSignatureRequest{})
		s.ok("her signature", err)
		return out
	}
	s.eq("none yet", len(mine(karin).Picture), 0)
	s.ok("saving", save(karin, &corev1.SaveOwnSignatureRequest{Function: "Schulleiterin", Picture: drawn()}))
	picture := mine(karin).Picture
	if !bytes.HasPrefix(picture, []byte{0xFF, 0xD8}) {
		t.Fatal("no JPEG")
	}
	s.eq("nobody else has it", len(mine(andrea).Picture), 0)
	s.eq("sealed", s.text(`SELECT (position($1::bytea IN signature_sealed) = 0)::text FROM letter_signatures`, picture[:32]), "true")
	s.ok("only the function", save(karin, &corev1.SaveOwnSignatureRequest{Function: "Co-Leitung"}))
	s.eq("the picture stays", len(mine(karin).Picture), len(picture))
	id := s.write(andrea, &corev1.GetLetterDraftRequest{TrialChildId: s.trial, TemplateId: s.schnuppern})

	// Rotation seals the signature and the letters under the newest key; without it nothing opens, and nothing is overwritten.
	ctx := context.Background()
	newer := s.keys(crypto.NewKeySpec())
	s.on(newer)
	s.eq("unreadable", mine(karin).Unreadable, true)
	_, err := s.open(andrea, id)
	s.refused("a letter that does not open", err, codes.FailedPrecondition, "unreadable")
	req := &corev1.GetLetterDraftRequest{TrialChildId: s.trial, TemplateId: s.schnuppern}
	_, err = s.svc.WriteLetter(s.as(andrea), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: req, Fingerprint: s.draft(andrea, req).Fingerprint})
	s.refused("a signature that does not open", err, codes.FailedPrecondition, "unreadable")
	s.on(nil)
	s.refused("without keys", save(karin, &corev1.SaveOwnSignatureRequest{Picture: drawn()}), codes.FailedPrecondition, "no_field_keys")
	_, err = s.svc.WriteLetter(s.as(andrea), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: req})
	s.refused("without keys", err, codes.FailedPrecondition, "no_field_keys")
	both := s.keys(strings.Replace(crypto.NewKeySpec(), "v1:", "v2:", 1) + "," + s.spec)
	results, err := sealed.Rotate(ctx, s.pool, both, s.clock.Now(), letters.Sealed, sealed.GiveUp{})
	s.ok("rotating", err)
	s.eq("rotated", fmt.Sprint(results[0].Rotated, results[1].Rotated), "1 1")
	s.on(both)
	s.eq("reads again", len(mine(karin).Picture), len(picture))
	s.shows(s.page(id), "Bestätigung Schnuppern für Lina Baumann")

	// The night after the period deletes her with her letters; an enrolled child keeps hers.
	night := func(y, m, d int) {
		s.ok("the night", letters.Maintain(ctx, s.pool, time.Date(y, time.Month(m), d, 3, 30, 0, 0, clock.Zurich)))
	}
	night(2027, 9, 4)
	s.eq("still here", s.text(`SELECT count(*)::text FROM trial_children`), 1)
	night(2027, 9, 5)
	s.eq("gone", s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM trial_children), (SELECT count(*) FROM letters), (SELECT count(*) FROM letter_signatures))`), "0 0 1")
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(karin), int32(authz.RoleTeacher))
	night(2027, 9, 6)
	s.eq("her signature goes with her function", s.text(`SELECT count(*)::text FROM letter_signatures`), 0)
	s.eq("the log names nobody", s.text(`SELECT string_agg(field, ' ' ORDER BY field) FROM admin_audit_log WHERE action = 'TRIAL_CHILD_CHANGED' AND coalesce(before_value, '') || coalesce(after_value, '') = ''`), "trial_added trial_over")
}

func TestTrialChildren_changes(t *testing.T) {
	s := newSite(t)
	save := func(more func(*corev1.TrialChild)) error {
		c := s.lina()
		more(c)
		_, err := s.svc.SaveTrialChild(s.as(andrea), &corev1.SaveTrialChildRequest{IdempotencyKey: key(), Child: c})
		return err
	}
	for what, x := range map[string]struct {
		more func(*corev1.TrialChild)
		code codes.Code
		want string
	}{
		"first name": {func(c *corev1.TrialChild) { c.FirstName = " " }, codes.InvalidArgument, "first_name"},
		"last name":  {func(c *corev1.TrialChild) { c.LastName = "" }, codes.InvalidArgument, "last_name"},
		"parents":    {func(c *corev1.TrialChild) { c.Parents = "a\nb" }, codes.InvalidArgument, "parents"},
		"first day":  {func(c *corev1.TrialChild) { c.FirstDay = nil }, codes.InvalidArgument, "first_day"},
		"last day":   {func(c *corev1.TrialChild) { c.LastDay = on(2027, 3, 1) }, codes.InvalidArgument, "last_day"},
		"long ago":   {func(c *corev1.TrialChild) { c.FirstDay, c.LastDay = on(2026, 3, 1), on(2026, 3, 1) }, codes.InvalidArgument, "last_day"},
		"site":       {func(c *corev1.TrialChild) { c.SiteId = key() }, codes.InvalidArgument, "site_id"},
		"address":    {func(c *corev1.TrialChild) { c.Address.Town = "" }, codes.InvalidArgument, "address"},
		"gone":       {func(c *corev1.TrialChild) { c.Id = key() }, codes.NotFound, "trial_child"},
		"stale":      {func(c *corev1.TrialChild) { c.Id = s.trial }, codes.Aborted, "stale"},
	} {
		s.refused(what, save(x.more), x.code, x.want)
	}
	s.ok("changing", save(func(c *corev1.TrialChild) { c.Id, c.Version, c.LastDay, c.SiteId = s.trial, 1, on(2027, 3, 3), "" }))
	out, err := s.svc.ListTrialChildren(s.as(andrea), &corev1.ListTrialChildrenRequest{})
	s.ok("listing", err)
	s.eq("changed", fmt.Sprint(len(out.Children), out.Children[0].Version, out.Children[0].SiteId, command.ISO(day(out.Children[0].DeletedOn))), "1 22027-09-03")
	d := s.draft(andrea, &corev1.GetLetterDraftRequest{TrialChildId: s.trial, TemplateId: s.schnuppern})
	if !strings.Contains(d.Body, "Lina Baumann am 3. März 2027") {
		t.Errorf("one day: %q", d.Body)
	}
	remove := func(id string) error {
		_, err := s.svc.RemoveTrialChild(s.as(andrea), &corev1.RemoveTrialChildRequest{IdempotencyKey: key(), Id: id})
		return err
	}
	s.ok("removing", remove(s.trial))
	s.refused("removing twice", remove(s.trial), codes.NotFound, "trial_child")
	_, err = s.svc.GetLetterDraft(s.as(andrea), &corev1.GetLetterDraftRequest{TrialChildId: s.trial})
	s.refused("a letter about nobody", err, codes.NotFound, "trial_child")
}

func day(d *commonv1.LocalDate) time.Time {
	t, _ := command.Day(d)
	return t
}

// A database that goes away at any statement answers INTERNAL and leaves nothing half stored.
func TestFailures_storeNothing(t *testing.T) {
	s := newSite(t)
	s.home(mirjam, "Seeweg")
	s.ok("a signature", func() error {
		_, err := s.svc.SaveOwnSignature(s.as(karin), &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Picture: drawn()})
		return err
	}())
	req := &corev1.GetLetterDraftRequest{StudentId: s.leo, TemplateId: s.template("Anmeldebestätigung"), Values: []*corev1.LetterValue{{Placeholder: "Eintrittsdatum", Value: "1. August"}}}
	seen := s.draft(andrea, req).Fingerprint
	sending, removing := s.write(andrea, req), s.write(andrea, req)
	other := s.lina()
	other.FirstName = "Ida"
	added, err := s.svc.SaveTrialChild(s.as(andrea), &corev1.SaveTrialChildRequest{IdempotencyKey: key(), Child: other})
	s.ok("another trial child", err)
	lina := s.lina()
	lina.Id, lina.Version = s.trial, 1
	text := []*corev1.LetterText{{Locale: "de-CH", Title: "x", Body: "y"}}

	pool, cut := testfx.Faulty(t, s.pool)
	s.with(pool, s.keys(s.spec))
	a, k, m := s.as(andrea), s.as(karin), s.as(mirjam)
	const state = `SELECT concat_ws(' ', (SELECT count(*) FROM letters), (SELECT count(*) FROM letter_recipients WHERE sent_at IS NOT NULL), (SELECT sum(row_version) FROM trial_children),
		(SELECT sum(row_version) FROM letter_templates), (SELECT count(*) FROM letter_signers), (SELECT row_version FROM letter_settings), (SELECT max(function) FROM letter_signatures),
		(SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM notifications), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM processed_commands))`
	for _, x := range []struct {
		what string
		do   func() error
	}{
		{"GetLetterSettings", func() error { _, err := s.svc.GetLetterSettings(k, &corev1.GetLetterSettingsRequest{}); return err }},
		{"GetOwnSignature", func() error { _, err := s.svc.GetOwnSignature(k, &corev1.GetOwnSignatureRequest{}); return err }},
		{"ListTrialChildren", func() error { _, err := s.svc.ListTrialChildren(a, &corev1.ListTrialChildrenRequest{}); return err }},
		{"ListLetters", func() error { _, err := s.svc.ListLetters(a, &corev1.ListLettersRequest{StudentId: s.leo}); return err }},
		{"GetLetterDraft", func() error { _, err := s.svc.GetLetterDraft(a, req); return err }},
		{"OpenLetter", func() error { return s.svc.OpenLetter(&corev1.OpenLetterRequest{Id: sending}, &pieces{ctx: a}) }},
		{"WriteLetter", func() error {
			_, err := s.svc.WriteLetter(a, &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: req, Fingerprint: seen})
			return err
		}},
		{"SaveLetterTemplate", func() error {
			_, err := s.svc.SaveLetterTemplate(k, &corev1.SaveLetterTemplateRequest{IdempotencyKey: key(), Template: &corev1.LetterTemplate{Id: s.bill, Name: "Neu", Version: 1, Texts: text}})
			return err
		}},
		{"RemoveLetterTemplate", func() error {
			_, err := s.svc.RemoveLetterTemplate(k, &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: s.bill})
			return err
		}},
		{"SaveLetterRules", func() error {
			_, err := s.svc.SaveLetterRules(k, &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), TrialMonths: 3, Version: 1, Signers: []*corev1.LetterSiteSigner{{UserId: s.user(karin)}}})
			return err
		}},
		{"SaveOwnSignature", func() error {
			_, err := s.svc.SaveOwnSignature(k, &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Function: "Neu"})
			return err
		}},
		{"SaveTrialChild", func() error {
			_, err := s.svc.SaveTrialChild(a, &corev1.SaveTrialChildRequest{IdempotencyKey: key(), Child: lina})
			return err
		}},
		{"RemoveTrialChild", func() error {
			_, err := s.svc.RemoveTrialChild(a, &corev1.RemoveTrialChildRequest{IdempotencyKey: key(), Id: added.Id})
			return err
		}},
		{"SendLetter", func() error {
			_, err := s.svc.SendLetter(a, &corev1.SendLetterRequest{IdempotencyKey: key(), Id: sending})
			return err
		}},
		{"ListMyLetters", func() error { _, err := s.svc.ListMyLetters(m, &corev1.ListMyLettersRequest{}); return err }},
		{"RemoveLetter", func() error {
			_, err := s.svc.RemoveLetter(a, &corev1.RemoveLetterRequest{IdempotencyKey: key(), Id: removing})
			return err
		}},
	} {
		cut.EveryStatement(t, s.pool, x.what, state, x.do)
	}
}
