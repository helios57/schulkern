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
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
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
	lukas  = "Lukas Meier"    // a coach
	petra  = "Petra Lang"     // a coach too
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
	dir              *childdata.Directory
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
	s.dir = dir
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

	// What the letterhead shows is part of the preview.
	red := settings.DefaultTheme()
	red.Hue = 10
	theme, err := proto.Marshal(red)
	s.ok("a theme", err)
	plain := &corev1.GetLetterDraftRequest{StudentId: s.mael, Text: &corev1.LetterText{Title: "x", Body: "y"}}
	for column, value := range map[string]any{"name": "Andere Schule", "short_name": "Andere", "theme": theme, "logo": drawn()} {
		seen := s.draft(andrea, plain).Fingerprint
		s.exec(`CREATE TABLE before AS SELECT ` + column + ` AS v FROM school_settings`)
		s.exec(`UPDATE school_settings SET `+column+` = $1`, value)
		_, err = s.svc.WriteLetter(s.as(andrea), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: plain, Fingerprint: seen})
		s.refused("another "+column+" of the school", err, codes.Aborted, "stale")
		s.exec(`UPDATE school_settings SET ` + column + ` = (SELECT v FROM before)`)
		s.exec(`DROP TABLE before`)
	}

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
	_, err = s.svc.RemoveLetterTemplate(s.as(karin), &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: s.bill, Version: 9})
	s.refused("another version of the template", err, codes.Aborted, "stale")
	_, err = s.svc.RemoveLetterTemplate(s.as(karin), &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: s.bill, Version: 1})
	s.ok("removing the template", err)
	_, err = s.svc.SaveOwnSignature(s.as(karin), &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), RemovePicture: true})
	s.ok("removing the signature", err)
	s.clock.Advance(24 * time.Hour)
	if after := s.page(id); !bytes.Equal(after.data, before.data) {
		t.Error("the letter changed")
	}
	_, err = s.svc.GetLetterDraft(s.as(andrea), bill)
	s.refused("the template is gone", err, codes.NotFound, "template")

	// The first day is never taken from the enrolment, which begins with the year of the class.
	s.eq("no first day", s.draft(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, TemplateId: s.template("Anmeldebestätigung")}).Missing, "[Eintrittsdatum]")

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
		_, err = s.svc.SaveLetterRules(s.as(karin), &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), Signers: signers, TrialMonths: 6, LetterYears: 1, Version: x.Version})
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
	s.exec(`UPDATE students SET entered_on = '2025-08-01' WHERE student_id = $1::uuid`, s.mael)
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
		return s.svc.SaveLetterRules(s.as(karin), &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), TrialMonths: months, LetterYears: 1, ConfirmedDeletions: confirmed, Version: version, Signers: signers})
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

	// The letters of a child who has left, and the window: the same question before a shorter period, and the address moves.
	old := s.write(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, Text: &corev1.LetterText{Title: "x", Body: "y"}, Address: new("Familie Keller")})
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-05-01') WHERE student_id = $1::uuid`, s.leo)
	more := func(years, confirmed int32, left bool) (*corev1.SaveLetterRulesResponse, error) {
		got, err := s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
		s.ok("the settings", err)
		return s.svc.SaveLetterRules(s.as(karin), &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), TrialMonths: 1, LetterYears: years, WindowLeft: left, ConfirmedLetters: confirmed, Version: got.Version})
	}
	s.clock.Set(time.Date(2027, 6, 10, 9, 0, 0, 0, clock.Zurich)) // more than 30 days after the letter
	_, err = more(51, 0, false)
	s.refused("too many years", err, codes.InvalidArgument, "letter_years")
	out, err = more(0, 0, true)
	s.ok("no year at all", err)
	s.eq("asks first", out.DeletesLetters, 1)
	s.eq("saved nothing", s.text(`SELECT concat_ws(' ', letter_years, window_left) FROM letter_settings`), "1 f")
	again := &corev1.GetLetterDraftRequest{StudentId: s.nora, Text: &corev1.LetterText{Title: "x", Body: "y"}, Address: new("Familie Keller")}
	before := s.draft(andrea, again)
	_, err = more(0, 1, true)
	s.ok("confirmed", err)
	_, err = s.svc.WriteLetter(s.as(andrea), &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: again, Fingerprint: before.Fingerprint})
	s.refused("the window moved", err, codes.Aborted, "stale")
	s.eq("the preview", s.draft(andrea, again).WindowLeft, true)
	x := func(id string) string {
		for _, l := range strings.Split(string(pdftest.Plain(s.page(id).data)), "\n") {
			if strings.Contains(l, string(pdf.Literal("Familie Keller"))) {
				return l
			}
		}
		return ""
	}
	if on, off := x(s.write(andrea, again)), x(old); on == off || on == "" {
		t.Errorf("the address stands at %q with the window on the left, at %q on the right", on, off)
	}
	s.eq("the log", s.text(`SELECT string_agg(concat_ws(' ', field, before_value, after_value), ', ' ORDER BY field) FROM admin_audit_log WHERE field IN ('letter_years', 'letter_window')`), "letter_window right left, letter_years 1 0")
	s.ok("the night", letters.Maintain(context.Background(), s.pool, s.clock.Now()))
	_, err = s.open(andrea, old)
	s.refused("the letter of who left", err, codes.NotFound, "letter")
	s.eq("only hers", s.text(`SELECT string_agg(DISTINCT student_id::text, ' ') FROM letters`), s.nora)
	s.eq("the log of the night", s.text(`SELECT string_agg(subject_id::text, ' ') FROM admin_audit_log WHERE field = 'letter_over'`), s.leo)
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

	// UJ-11.S71, E66: a coach stores the picture alone, a teacher who coaches nobody none; each reads only her own.
	s.exec(`UPDATE classes SET class_teacher_user_id = $1::uuid WHERE class_teacher_user_id = $2::uuid`, s.user(lukas), s.user(petra))
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id = $2::uuid`, s.user(lukas), s.user(petra))
	if m := mine(petra); m.Signs || m.Leads {
		t.Errorf("a teacher without a child: %v", m)
	}
	s.refused("a teacher without a child", save(petra, &corev1.SaveOwnSignatureRequest{Picture: drawn()}), codes.PermissionDenied, "own_signature")
	s.refused("the function of a coach", save(lukas, &corev1.SaveOwnSignatureRequest{Function: "Schulleiter", Picture: drawn()}), codes.InvalidArgument, "function")
	s.ok("a coach", save(lukas, &corev1.SaveOwnSignatureRequest{Picture: drawn()}))
	if m := mine(lukas); !m.Signs || m.Leads || len(m.Picture) == 0 || m.Function != "" {
		t.Errorf("the coach: %v", m)
	}
	s.eq("that of the leadership is hers", mine(karin).Function, "Co-Leitung")
	s.ok("the night", letters.Maintain(context.Background(), s.pool, s.clock.Now()))
	s.eq("a teacher keeps hers", len(mine(lukas).Picture) > 0, true)
	// UJ-11.E66: his children have another coach by now. What he stored he still sees and takes away; he stores nothing new.
	moves := func(from, to string) {
		s.exec(`UPDATE classes SET class_teacher_user_id = $2::uuid WHERE class_teacher_user_id = $1::uuid`, s.user(from), s.user(to))
		s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid`, s.user(from), s.user(to))
	}
	moves(lukas, petra)
	if m := mine(lukas); m.Signs || m.Leads || len(m.Picture) == 0 {
		t.Errorf("who coaches nobody any more: signs %t, leads %t, a picture of %d bytes", m.Signs, m.Leads, len(m.Picture))
	}
	s.refused("a new one", save(lukas, &corev1.SaveOwnSignatureRequest{Picture: drawn()}), codes.PermissionDenied, "own_signature")
	s.refused("a new one for the old", save(lukas, &corev1.SaveOwnSignatureRequest{Picture: drawn(), RemovePicture: true}), codes.PermissionDenied, "own_signature")
	s.refused("nothing", save(lukas, &corev1.SaveOwnSignatureRequest{}), codes.PermissionDenied, "own_signature")
	s.ok("removing", save(lukas, &corev1.SaveOwnSignatureRequest{RemovePicture: true}))
	s.eq("removed", len(mine(lukas).Picture), 0)
	s.refused("removed already", save(lukas, &corev1.SaveOwnSignatureRequest{RemovePicture: true}), codes.PermissionDenied, "own_signature")
	moves(petra, lukas)
	// The same for who has left the leadership, and her function is no longer hers.
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(karin), int32(authz.RoleTeacher))
	if m := mine(karin); m.Signs || m.Leads || m.Function != "" || len(m.Picture) != len(picture) {
		t.Errorf("who left the leadership: signs %t, leads %t, %q, a picture of %d bytes", m.Signs, m.Leads, m.Function, len(m.Picture))
	}
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(karin), int32(authz.RoleSchoolAdmin))
	s.exec(`DELETE FROM letter_signatures WHERE user_id = $1::uuid`, s.user(lukas))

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

	// The night after the period deletes her with her letters; TestTrialChild_states has the children who are admitted.
	night := func(y, m, d int) {
		s.ok("the night", letters.Maintain(ctx, s.pool, time.Date(y, time.Month(m), d, 3, 30, 0, 0, clock.Zurich)))
	}
	night(2027, 9, 4)
	s.eq("still here", s.text(`SELECT count(*)::text FROM trial_children`), 1)
	night(2027, 9, 5)
	s.eq("gone", s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM trial_children), (SELECT count(*) FROM letters), (SELECT count(*) FROM letter_signatures))`), "0 0 1")
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(karin), int32(authz.RoleTeacher))
	night(2027, 9, 6)
	s.eq("a teacher may coach a child, so hers stays", s.text(`SELECT count(*)::text FROM letter_signatures`), 1)
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(karin), int32(authz.RoleSecretary))
	night(2027, 9, 7)
	s.eq("her signature goes with her function", s.text(`SELECT count(*)::text FROM letter_signatures`), 0)
	s.eq("the log names nobody", s.text(`SELECT string_agg(field, ' ' ORDER BY field) FROM admin_audit_log WHERE action = 'TRIAL_CHILD_CHANGED' AND coalesce(before_value, '') || coalesce(after_value, '') = ''`), "trial_added trial_over")
}

// UJ-19.E52: the years of a letter begin with its own day when the child had left before, and a sent letter can be opened for 30 days in any case.
func TestLetter_longAfterSheLeft(t *testing.T) {
	for _, x := range []struct {
		name                string
		years               int
		left, written, sent time.Time
		kept, gone          time.Time // the last night it is there and the first one it is not
	}{
		{"a year, left long ago", 1, date(2027, 2, 1), date(2028, 3, 1), date(2028, 3, 1), date(2029, 2, 28), date(2029, 3, 1)},
		{"a year, written before she left", 1, date(2027, 4, 1), date(2027, 2, 9), date(2027, 2, 9), date(2028, 3, 31), date(2028, 4, 1)},
		{"none, written after her last day", 0, date(2027, 2, 1), date(2027, 2, 9), time.Time{}, date(2027, 3, 10), date(2027, 3, 11)},
		{"none, sent later", 0, date(2027, 2, 1), date(2027, 2, 9), date(2027, 3, 1), date(2027, 3, 30), date(2027, 3, 31)},
		{"none, all of it before she left", 0, date(2027, 6, 1), date(2027, 2, 9), date(2027, 2, 9), date(2027, 5, 31), date(2027, 6, 1)},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := newSite(t)
			at := func(day time.Time, hour int) time.Time {
				return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, clock.Zurich)
			}
			s.exec(`UPDATE letter_settings SET letter_years = $1`, x.years)
			// left is the first day on which she is not at the school any more.
			s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, s.leo, command.ISO(x.left))
			s.clock.Set(at(x.written, 9))
			id := s.write(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, Text: &corev1.LetterText{Title: "x", Body: "y"}, Address: new("Familie Keller")})
			if !x.sent.IsZero() {
				s.clock.Set(at(x.sent, 9))
				_, err := s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: id})
				s.ok("sending", err)
			}
			count := func() string { return s.text(`SELECT count(*)::text FROM letters`) }
			s.ok("the night", letters.Maintain(context.Background(), s.pool, at(x.kept, 3)))
			s.eq("still there", count(), "1")
			if !x.sent.IsZero() {
				s.clock.Set(at(x.kept, 9))
				_, err := s.open(mirjam, id)
				s.ok("the family opens it", err)
			}
			// The question of the settings counts what the next night deletes.
			s.clock.Set(at(x.gone.AddDate(0, 0, -1), 9))
			s.exec(`UPDATE letter_settings SET letter_years = 50`)
			got, err := s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
			s.ok("the settings", err)
			out, err := s.svc.SaveLetterRules(s.as(karin), &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), TrialMonths: 6, LetterYears: int32(x.years), Version: got.Version})
			s.ok("a shorter period", err)
			s.eq("asks first", out.DeletesLetters, 1)
			s.exec(`UPDATE letter_settings SET letter_years = $1`, x.years)
			s.ok("the night", letters.Maintain(context.Background(), s.pool, at(x.gone, 3)))
			s.eq("gone", count(), "0")
		})
	}
}

// A letter that somebody sends while the night deletes the old ones stays its 30 days.
func TestMaintain_whileALetterIsSent(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	s.exec(`UPDATE letter_settings SET letter_years = 0`)
	id := s.write(andrea, &corev1.GetLetterDraftRequest{StudentId: s.leo, Text: &corev1.LetterText{Title: "x", Body: "y"}, Address: new("Familie Keller")})
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-02-10') WHERE student_id = $1::uuid`, s.leo)
	s.clock.Set(time.Date(2027, 5, 1, 3, 30, 0, 0, clock.Zurich))
	tx, err := s.pool.Begin(ctx)
	s.ok("a transaction", err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM letters WHERE letter_id = $1::uuid FOR UPDATE`, id)
	s.ok("holding the letter", err)
	night := make(chan error, 1)
	go func() { night <- letters.Maintain(ctx, s.pool, s.clock.Now()) }()
	testfx.Eventually(t, "the night waits for the letter", func() bool {
		return s.text(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == "1"
	})
	_, err = tx.Exec(ctx, `UPDATE letter_recipients SET sent_at = $2 WHERE letter_id = $1::uuid`, id, s.clock.Now())
	s.ok("sending", err)
	s.ok("sent", tx.Commit(ctx))
	s.ok("the night", <-night)
	s.eq("the letter is still there", s.text(`SELECT count(*)::text FROM letters`), 1)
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
	remove := func(id string, version int64) error {
		_, err := s.svc.RemoveTrialChild(s.as(andrea), &corev1.RemoveTrialChildRequest{IdempotencyKey: key(), Id: id, Version: version})
		return err
	}
	s.refused("removing what somebody changed", remove(s.trial, 1), codes.Aborted, "stale")
	s.ok("removing", remove(s.trial, 2))
	s.refused("removing twice", remove(s.trial, 2), codes.NotFound, "trial_child")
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
			_, err := s.svc.RemoveLetterTemplate(k, &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: s.bill, Version: 2})
			return err
		}},
		{"SaveLetterRules", func() error {
			_, err := s.svc.SaveLetterRules(k, &corev1.SaveLetterRulesRequest{IdempotencyKey: key(), TrialMonths: 3, WindowLeft: true, Version: 1, Signers: []*corev1.LetterSiteSigner{{UserId: s.user(karin)}}})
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
			_, err := s.svc.RemoveTrialChild(a, &corev1.RemoveTrialChildRequest{IdempotencyKey: key(), Id: added.Id, Version: 1})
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

// UJ-19.S52: every state of a trial child: which address stands in the letter, who opens it, and what the night after the period deletes.
func TestTrialChild_states(t *testing.T) {
	type parent struct {
		first string
		here  bool // the office said that the address of the trial is hers
	}
	const kept, deleted = "1 1", "0 1" // the record and the letter of the trial
	const street = "\nAhornweg 7\n9999 Spielwil"
	eva, jan := parent{"Eva", false}, parent{"Jan", false}
	evaHere, janHere := parent{"Eva", true}, parent{"Jan", true}
	for _, x := range []struct {
		name    string
		first   time.Time // the day she comes; zero while she is not admitted
		waiting *schoolyear.Guardian
		release bool
		parents []parent // linked later, as the office or the import does
		more    func(s *site, student string)
		homes   string            // the households of the letters
		address map[string]string // the address in the letter to each of them; "" is a letter to nobody of the family
		offered string            // the address of the trial that is offered beside
		night   string
	}{
		{name: "open", address: map[string]string{"": "Eva und Jan Baumann" + street}, night: "0 0"},
		{name: "admitted, no guardian", first: date(2027, 3, 8), address: map[string]string{"": "Eva und Jan Baumann" + street}, night: kept},
		{name: "one, nothing said", first: date(2027, 3, 8), parents: []parent{eva}, homes: "Eva Baumann", address: map[string]string{"Eva Baumann": "Eva Baumann" + street}, offered: street, night: kept},
		{name: "one, it is hers", first: date(2027, 3, 8), parents: []parent{evaHere}, homes: "Eva Baumann", address: map[string]string{"Eva Baumann": "Eva Baumann" + street}, night: deleted},
		{name: "separated, nothing said", first: date(2027, 3, 8), parents: []parent{eva, jan}, homes: "Eva Baumann, Jan Baumann",
			address: map[string]string{"Eva Baumann": "Eva Baumann", "Jan Baumann": "Jan Baumann"}, offered: street, night: kept},
		{name: "one of two is only informed", first: date(2027, 3, 8), parents: []parent{eva, jan}, more: func(s *site, student string) {
			s.exec(`UPDATE student_guardians SET custody = false, academic_view = false, billing = false, pickup = false, consent_authority = false, info_only = true
				WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians JOIN users USING (user_id) WHERE first_name = 'Jan' AND last_name = 'Baumann')`, student)
		}, homes: "Eva Baumann", address: map[string]string{"Eva Baumann": "Eva Baumann"}, offered: street, night: kept},
		{name: "separated, it is hers", first: date(2027, 3, 8), parents: []parent{evaHere, jan}, homes: "Eva Baumann, Jan Baumann",
			address: map[string]string{"Eva Baumann": "Eva Baumann" + street, "Jan Baumann": "Jan Baumann"}, night: deleted},
		{name: "together", first: date(2027, 3, 8), parents: []parent{evaHere, janHere}, homes: "Eva und Jan Baumann", address: map[string]string{"Eva und Jan Baumann": "Eva und Jan Baumann" + street}, night: deleted},
		{name: "waits for the year", first: date(2027, 8, 16), waiting: &schoolyear.Guardian{FirstName: "Eva", LastName: "Baumann", Email: "eva@example.ch", TrialAddress: true},
			address: map[string]string{"": "Eva und Jan Baumann" + street}, night: kept},
		{name: "released, it is hers", first: date(2027, 8, 16), waiting: &schoolyear.Guardian{FirstName: "Eva", LastName: "Baumann", Email: "eva@example.ch", TrialAddress: true}, release: true,
			homes: "Eva Baumann", address: map[string]string{"Eva Baumann": "Eva Baumann" + street}, night: deleted},
		{name: "released, nothing said", first: date(2027, 8, 16), waiting: &schoolyear.Guardian{FirstName: "Eva", LastName: "Baumann", Email: "eva@example.ch"}, release: true,
			homes: "Eva Baumann", address: map[string]string{"Eva Baumann": "Eva Baumann" + street}, offered: street, night: kept},
		{name: "her entry was taken back", first: date(2027, 8, 16), more: func(s *site, student string) {
			s.exec(`DELETE FROM student_entries WHERE student_id = $1::uuid`, student)
		}, address: map[string]string{"": "Eva und Jan Baumann" + street}, night: deleted},
		{name: "left long ago", first: date(2027, 3, 8), more: func(s *site, student string) {
			s.exec(`UPDATE letter_settings SET letter_years = 0`)
			s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-04-01') WHERE student_id = $1::uuid`, student)
		}, address: map[string]string{"": "Eva und Jan Baumann" + street}, night: "0 0"},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := newSite(t)
			ctx, now := context.Background(), s.clock.Now()
			admin := people.Actor{UserID: s.user(karin), Roles: authz.RoleSchoolAdmin}
			first := s.write(andrea, &corev1.GetLetterDraftRequest{TrialChildId: s.trial, TemplateId: s.schnuppern})
			about := func() *corev1.GetLetterDraftRequest { return &corev1.GetLetterDraftRequest{TrialChildId: s.trial} }
			var student string
			if !x.first.IsZero() {
				student = s.text(`INSERT INTO students (preferred_locale, first_name, last_name, created_at, updated_at) VALUES ('de-CH', 'Lina', 'Baumann', $1, $1) RETURNING student_id::text`, now)
				about = func() *corev1.GetLetterDraftRequest { return &corev1.GetLetterDraftRequest{StudentId: student} }
				year := s.text(`INSERT INTO academic_years (name, period) VALUES ('2027/28', daterange('2027-08-16', '2028-07-08')) RETURNING academic_year_id::text`)
				class := s.text(`INSERT INTO classes (academic_year_id, name) VALUES ((SELECT academic_year_id FROM academic_years WHERE period @> $1::date), 'Neue') RETURNING class_id::text`, command.ISO(x.first))
				entry := schoolyear.Entry{StudentID: student, FirstDay: x.first, Grade: 1, ClassID: class, Source: schoolyear.Office, Guardian: x.waiting}
				enter := func() {
					s.ok("admitting", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
						_, err := schoolyear.Enter(ctx, tx, now, schoolyear.Actor{UserID: admin.UserID, Roles: admin.Roles}, entry)
						return err
					}))
				}
				s.ok("taking over", people.AdoptTrial(ctx, s.pool, now, admin, s.trial, student))
				enter()
				if x.release {
					s.exec(`UPDATE academic_years SET released_at = $2 WHERE academic_year_id = $1::uuid`, year, now)
					entry.Guardian = nil // as the release does: whoever was named with the entry comes from there
					enter()
					s.eq("her first day stays", s.text(`SELECT entered_on::text FROM students WHERE student_id = $1::uuid`, student), command.ISO(x.first))
				}
			}
			for _, p := range x.parents {
				s.ok("linking "+p.first, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
					_, _, _, err := people.LinkGuardian(ctx, tx, now, date(2027, 2, 9), student, people.NewGuardian{FirstName: p.first, LastName: "Baumann", Email: strings.ToLower(p.first) + "@example.ch",
						Locale: "de-CH", Flags: people.DefaultFlags, TrialAddress: p.here})
					return err
				}))
			}
			s.exec(`UPDATE users SET status = 'ACTIVE' WHERE status <> 'ACTIVE'`)
			if x.more != nil {
				x.more(s, student)
			}
			if x.waiting != nil || len(x.parents) > 0 {
				s.clock.Set(time.Date(2027, 8, 20, 9, 0, 0, 0, clock.Zurich))
			}

			var names []string
			homes := map[string]*corev1.LetterHousehold{"": {}}
			for _, h := range s.draft(andrea, about()).Households {
				names, homes[h.Names] = append(names, h.Names), h
			}
			s.eq("households", strings.Join(names, ", "), x.homes)
			for to, want := range x.address {
				r := about()
				r.GuardianIds, r.Text = homes[to].GuardianIds, &corev1.LetterText{Title: "Brief", Body: "Text"}
				d := s.draft(andrea, r)
				s.eq("the address for "+to, d.Address, want)
				offered := ""
				if x.offered != "" {
					offered = to + x.offered
				}
				s.eq("the address that is offered for "+to, d.TrialAddress, offered)
				if to == "" {
					continue
				}
				if d.Address == to {
					r.Address = new(to + "\nSeeweg 1\n9999 Spielwil")
				}
				id := s.write(andrea, r)
				_, err := s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: id})
				s.ok("sending", err)
				for _, who := range []string{"Eva", "Jan"} {
					if s.text(`SELECT count(*)::text FROM users WHERE last_name = 'Baumann' AND first_name = $1`, who) == "0" {
						continue
					}
					if _, err := s.open(who+" Baumann", id); (err == nil) != strings.Contains(to, who) {
						t.Errorf("%s opens the letter to %s: %v", who, to, err)
					}
				}
			}
			s.ok("the night", letters.Maintain(ctx, s.pool, time.Date(2027, 9, 6, 3, 30, 0, 0, clock.Zurich)))
			s.eq("after the night", s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM trial_children), (SELECT count(*) FROM letters WHERE letter_id = $1::uuid))`, first), x.night)
		})
	}
}

func date(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// Whoever is quicker, a trial child is admitted with every letter that was written, or deleted with it, and no letter is left without her.
func TestTrialChild_atTheSameTime(t *testing.T) {
	s := newSite(t)
	ctx, now := context.Background(), s.clock.Now()
	admin := people.Actor{UserID: s.user(karin), Roles: authz.RoleSchoolAdmin}
	who := s.as(andrea)
	for range 12 {
		added, err := s.svc.SaveTrialChild(who, &corev1.SaveTrialChildRequest{IdempotencyKey: key(), Child: s.lina()})
		s.ok("adding", err)
		letter := &corev1.GetLetterDraftRequest{TrialChildId: added.Id, TemplateId: s.schnuppern}
		seen := s.draft(andrea, letter).Fingerprint
		var student string
		var wrote, removed, adopted error
		var all sync.WaitGroup
		start := make(chan struct{})
		for _, do := range []func(){
			func() {
				_, wrote = s.svc.WriteLetter(who, &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: letter, Fingerprint: seen})
			},
			func() {
				_, removed = s.svc.RemoveTrialChild(who, &corev1.RemoveTrialChildRequest{IdempotencyKey: key(), Id: added.Id, Version: 1})
			},
			func() {
				adopted = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
					if err := tx.QueryRow(ctx, `INSERT INTO students (preferred_locale, first_name, last_name, created_at, updated_at) VALUES ('de-CH', 'Lina', 'Baumann', $1, $1) RETURNING student_id::text`, now).Scan(&student); err != nil {
						return err
					}
					return people.AdoptTrial(ctx, tx, now, admin, added.Id, student)
				})
			},
		} {
			all.Go(func() { <-start; do() })
		}
		close(start)
		all.Wait()
		if (removed == nil) == (adopted == nil) {
			t.Fatalf("deleted: %v, admitted: %v", removed, adopted)
		}
		for what, err := range map[string]error{"writing": wrote, "deleting": removed, "admitting": adopted} {
			if err != nil && status.Code(err) != codes.NotFound {
				t.Errorf("%s: %v", what, err)
			}
		}
		want := "0"
		if adopted == nil && wrote == nil {
			want = "1"
		}
		s.eq("her letters", s.text(`SELECT count(*)::text FROM letters WHERE trial_child_id = $1::uuid OR student_id = nullif($2, '')::uuid`, added.Id, student), want)
	}
}

// REQ-CUST-COMM-032: the PDF says what the preview shows, in every part, however long it is; and the page names what the font does not have.
func TestLetter_nothingIsCut(t *testing.T) {
	s := newSite(t)
	const long = "Sandra Zimmermann-Hugentobler und Marco Baumgartner-Oberholzer"
	place := "Spielhausen an der langen Strasse beim grossen See hinter den Hügeln"
	s.exec(`UPDATE users SET last_name = 'Tobler von und zu Oberhugentobler-Baumgartner am See' WHERE user_id = $1::uuid`, s.user(karin))
	leader := "Karin Tobler von und zu Oberhugentobler-Baumgartner am See"
	function := strings.TrimSpace(strings.Repeat("Schulleiterin Zyklus ", 2) + "und Stellvertretung")
	_, err := s.svc.SaveOwnSignature(s.as(leader), &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Function: function})
	s.ok("her function", err)
	address := long + "\nc/o Familie Wyss-Zimmerli\nObere Bahnhofstrasse 123a\n1. Stock links\n9999 Spielwil\nLiechtenstein"
	title := strings.TrimSpace(strings.Repeat("Bestätigung über den Besuch der Schule ", 4))
	body := "Guten Tag\n\n" + strings.Repeat("Ein  langer Satz mit vielen Worten. ", 12) + strings.Repeat("x", 180) + "\n\nFreundliche Grüsse Łukasz Ђ 🙂 🙂"
	r := &corev1.GetLetterDraftRequest{StudentId: s.leo, Address: &address, Place: &place, Text: &corev1.LetterText{Title: title, Body: body}}
	d := s.draft(andrea, r)
	s.eq("what the font does not have", d.Unprintable, "[Ђ 🙂]")
	doc := string(pdftest.Plain(s.page(s.write(andrea, r)).data))
	if strings.Contains(doc, string(pdf.Literal("…"))[1:2]) {
		t.Error("a line is cut")
	}
	var printed strings.Builder
	for _, m := range regexp.MustCompile(`(?s)\(((?:[^()\\]|\\.)*)\) Tj`).FindAllStringSubmatch(doc, -1) {
		printed.WriteString(m[1])
	}
	solid := func(x string) string {
		lit := string(pdf.Literal(strings.ReplaceAll(strings.ReplaceAll(x, " ", ""), "\n", "")))
		return lit[1 : len(lit)-1]
	}
	all := strings.ReplaceAll(printed.String(), " ", "")
	for what, part := range map[string]string{"address": d.Address, "dateline": d.Dateline, "title": d.Title, "body": strings.Split(d.Body, "Łukasz")[0], "name": leader, "function": function} {
		if !strings.Contains(all, solid(part)) {
			t.Errorf("the %s of the PDF is not that of the preview: %q", what, part)
		}
	}
}
