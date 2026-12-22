package health_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Step UJ-06.S1 (Go): the consent opens the profile, hint and note are stored sealed and bound to the child and the field, and every access is
// an entry without a content.
func TestProfile_consentSealedAndLogged(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mirjam, lukas := s.as("Mirjam Keller"), s.as("Lukas Meier")
	p := s.profile(mirjam, s.leo)
	if p.ConsentGiven || p.ConsentAt != nil || len(p.Allergies) != 0 || p.EmergencyHint.Text != "" || p.Student.FirstName != "Leo" ||
		p.Student.ClassName != "3./4. Klasse" || p.Student.Grade != 5 || strings.Join(p.DpoNames, ",") != "Marc Bühler" {
		t.Fatalf("before the consent: %+v", p)
	}
	_, err := s.save(mirjam, s.leo, 0, hint, note, peanuts())
	want(t, "saving without the consent", err, codes.FailedPrecondition, "no_consent")
	if n := s.text(`SELECT ((SELECT count(*) FROM student_health_profiles) + (SELECT count(*) FROM student_diet_tags WHERE student_id = $1::uuid))::text`, s.leo); n != "0" {
		t.Errorf("stored without the consent: %s", n)
	}
	same(t, "nothing was read or written", s.entries(), "")

	s.ok(s.give(mirjam, s.leo))
	want(t, "given twice", s.give(mirjam, s.leo), codes.FailedPrecondition, "given")
	version, err := s.save(mirjam, s.leo, 0, "  "+hint+"\n", note, peanuts(), &healthv1.Allergy{Allergen: healthv1.Allergen_ALLERGEN_MILK})
	if err != nil || version != 1 {
		t.Fatalf("saved: %d, %v", version, err)
	}
	p = s.profile(mirjam, s.leo)
	if !p.ConsentGiven || p.ConsentByName != "Mirjam Keller" || !p.ConsentAt.AsTime().Equal(s.clock.Now()) || p.EmergencyHint.Text != hint || p.ParentsNote.Text != note ||
		p.EmergencyHint.Unreadable || allergies(p.Allergies) != "PEANUTS! MILK" || p.RowVersion != 1 {
		t.Errorf("the profile: %+v", p)
	}
	// Sealed with the current key, bound to Leo and the field: neither the other field nor another child opens it.
	var sealedHint, sealedNote []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT emergency_hint_sealed, parents_note_sealed FROM student_health_profiles`).Scan(&sealedHint, &sealedNote); err != nil {
		t.Fatal(err)
	}
	if got, err := s.keys.Open(sealedNote, crypto.AAD(strings.ToUpper(s.leo), "parents_note")); err != nil || string(got) != note {
		t.Errorf("the note opens as %q, %v", got, err)
	}
	for name, aad := range map[string]crypto.Binding{"another field": crypto.AAD(s.leo, health.FieldHint), "another child": crypto.AAD(s.nora, health.FieldNote)} {
		if _, err := s.keys.Open(sealedNote, aad); err == nil {
			t.Errorf("the note opens as %s", name)
		}
	}
	if _, err := s.keys.Open(sealedHint, crypto.AAD(s.leo, health.FieldHint)); err != nil {
		t.Error(err)
	}
	if _, err := s.card(lukas, s.leo); err != nil {
		t.Fatal(err)
	}
	// A save that changes nothing is no access; one that changes a field names it, the allergies too.
	milk := &healthv1.Allergy{Allergen: healthv1.Allergen_ALLERGEN_MILK}
	if _, err := s.save(mirjam, s.leo, 1, hint, note, milk, peanuts()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(mirjam, s.leo, 2, hint+", rechts", "", milk, peanuts()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(mirjam, s.leo, 3, hint+", rechts", "", &healthv1.Allergy{Allergen: healthv1.Allergen_ALLERGEN_PEANUTS}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(mirjam, s.leo, 4, hint+", rechts", ""); err != nil {
		t.Fatal(err)
	}
	same(t, "the log", s.entries(), `CREATE Mirjam Keller/GUARDIAN Leo consent CONSENT
CREATE Mirjam Keller/GUARDIAN Leo allergies,emergency_hint,parents_note PROFILE
READ Mirjam Keller/GUARDIAN Leo emergency_hint,parents_note PROFILE
READ Lukas Meier/TEACHER Leo emergency_card,emergency_hint EMERGENCY_CARD
UPDATE Mirjam Keller/GUARDIAN Leo emergency_hint PROFILE
DELETE Mirjam Keller/GUARDIAN Leo parents_note PROFILE
UPDATE Mirjam Keller/GUARDIAN Leo allergies PROFILE
DELETE Mirjam Keller/GUARDIAN Leo allergies PROFILE`)
	s.valid()
}

// The live event names the child and nothing else, and goes to whom it concerns.
func TestProfile_theEventHoldsOnlyTheID(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	circle, err := people.CircleOf(context.Background(), s.pool, time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), s.leo)
	if err != nil || len(circle) != 2 {
		t.Fatalf("Leo's circle: %v, %v", circle, err)
	}
	got := s.text(`SELECT string_agg(DISTINCT array_to_string(ARRAY(SELECT unnest(scopes) ORDER BY 1), ' ') || ' ' || encode(payload, 'hex'), E'\n') FROM domain_events WHERE type = $1`, health.EventChanged)
	same(t, "the events", got, "office user:"+circle[0]+" user:"+circle[1]+" 0a24"+s.text(`SELECT encode(convert_to($1, 'UTF8'), 'hex')`, s.leo))
}

// The rules of the form: unknown and repeated groups, texts that are too long, two people at once, a repeated call.
func TestSaveHealthData_refusals(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	mirjam := s.as("Mirjam Keller")
	milk := &healthv1.Allergy{Allergen: healthv1.Allergen_ALLERGEN_MILK}
	for name, tc := range map[string]struct {
		hint, note string
		list       []*healthv1.Allergy
		field      string
	}{
		"no group":         {hint, note, []*healthv1.Allergy{{}}, "allergies"},
		"an unknown group": {hint, note, []*healthv1.Allergy{{Allergen: 15}}, "allergies"},
		"a group twice":    {hint, note, []*healthv1.Allergy{milk, milk}, "allergies"},
		"a hint too long":  {strings.Repeat("ä", 301), note, nil, "emergency_hint"},
		"a note too long":  {hint, strings.Repeat("ä", 1001), nil, "parents_note"},
	} {
		_, err := s.save(mirjam, s.leo, 1, tc.hint, tc.note, tc.list...)
		want(t, name, err, codes.InvalidArgument, tc.field)
	}
	_, err := s.save(mirjam, s.leo, 0, "alt", "")
	want(t, "an old version", err, codes.Aborted, "stale")
	req := &healthv1.SaveHealthDataRequest{IdempotencyKey: key(), StudentId: s.leo, RowVersion: 1, EmergencyHint: strings.Repeat("ä", 300)}
	for range 2 {
		out, err := s.svc.SaveHealthData(mirjam, req)
		if err != nil || out.RowVersion != 2 {
			t.Fatalf("saved, and repeated with the same key: %+v, %v", out, err)
		}
	}
	if got := s.profile(mirjam, s.leo); got.RowVersion != 2 || got.ParentsNote.Text != "" || len(got.Allergies) != 0 {
		t.Errorf("after the change: %+v", got)
	}
	_, err = s.svc.RevokeHealthConsent(mirjam, &healthv1.RevokeHealthConsentRequest{IdempotencyKey: req.IdempotencyKey, StudentId: s.leo})
	want(t, "the key of another command", err, codes.InvalidArgument, "idempotency_key")
	_, err = s.svc.GiveHealthConsent(mirjam, &healthv1.GiveHealthConsentRequest{IdempotencyKey: "x", StudentId: s.leo})
	want(t, "no key", err, codes.InvalidArgument, "idempotency_key")
	_, err = s.svc.GiveHealthConsent(mirjam, &healthv1.GiveHealthConsentRequest{IdempotencyKey: key(), StudentId: "leo"})
	want(t, "no student", err, codes.InvalidArgument, "student_id")
	s.ok(s.revoke(mirjam, s.leo))
	// Without a life-threatening allergy nothing stays and nobody is told (UJ-06.E4).
	if p := s.profile(mirjam, s.leo); p.SafetyFlagOpen || p.ConsentGiven || s.told(health.KindFlagOpened) != "" {
		t.Errorf("after the revocation: %+v", p)
	}
	want(t, "revoked twice", s.revoke(mirjam, s.leo), codes.FailedPrecondition, "not_given")
}

// Who keeps the data: a guardian with custody and the student herself. A guardian without custody, one for information only, another
// family's, one whose link ended and a member of staff are refused, and each refusal is an entry; an unknown child gets the same answer without one.
func TestProfile_refusals(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	sandra, reto := s.as("Sandra Wyss"), s.as("Reto Wyss")
	s.ok(s.give(sandra, mael))
	set := func(change string) {
		t.Helper()
		s.exec(`UPDATE student_guardians SET `+change+` WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`,
			mael, s.user("Reto Wyss"))
	}

	// Both parents with custody read and change the same page; one is enough to revoke, and the other may consent anew.
	if _, err := s.save(reto, mael, 0, "Inhalator", ""); err != nil {
		t.Fatal(err)
	}
	s.ok(s.revoke(reto, mael))
	if p := s.profile(sandra, mael); p.ConsentGiven || p.ConsentByName != "Reto Wyss" {
		t.Errorf("what Sandra sees after Reto revoked: %+v", p)
	}
	s.ok(s.give(sandra, mael))
	if p := s.profile(reto, mael); !p.ConsentGiven || p.EmergencyHint.Text != "" {
		t.Errorf("what Reto sees: %+v", p)
	}

	refused := func(who string, do func() error) {
		t.Helper()
		s.clock.Advance(time.Minute) // the same refusal within a minute is counted, not written
		got := s.since(func() { want(t, who, do(), codes.PermissionDenied, "student") })
		if !strings.HasPrefix(got, "DENIED "+strings.Split(who, ",")[0]+"/") || !strings.HasSuffix(got, "Mael health_profile NO_RIGHT") {
			t.Errorf("the entry of %s: %s", who, got)
		}
	}
	read := func(ctx context.Context) func() error {
		return func() error {
			_, err := s.svc.GetHealthProfile(ctx, &healthv1.GetHealthProfileRequest{StudentId: mael})
			return err
		}
	}
	refused("Mirjam Keller, another family", read(s.as("Mirjam Keller")))
	refused("Mirjam Keller, changing", func() error { _, err := s.save(s.as("Mirjam Keller"), mael, 0, "x", ""); return err })
	refused("Lukas Meier, his class teacher", read(s.as("Lukas Meier")))
	set("custody = false")
	refused("Reto Wyss, without custody", read(reto))
	refused("Reto Wyss, revoking without custody", func() error { return s.revoke(reto, mael) })
	set("custody = true, info_only = true")
	refused("Reto Wyss, for information only", read(reto))
	set("info_only = false, valid_period = daterange('2026-08-17', '2026-11-18')")
	refused("Reto Wyss, whose link ended yesterday", read(reto))
	got := s.since(func() {
		_, err := s.svc.GetHealthProfile(sandra, &healthv1.GetHealthProfileRequest{StudentId: key()})
		want(t, "an unknown child", err, codes.PermissionDenied, "student")
	})
	same(t, "the entry of an unknown child", got, "")
	_, err := s.svc.GetHealthProfile(sandra, &healthv1.GetHealthProfileRequest{})
	want(t, "no child", err, codes.InvalidArgument, "student_id")
	_, err = s.svc.GetHealthProfile(sandra, &healthv1.GetHealthProfileRequest{StudentId: "mael"})
	want(t, "no ID", err, codes.InvalidArgument, "student_id")
	_, err = s.svc.GetHealthProfile(context.Background(), &healthv1.GetHealthProfileRequest{})
	want(t, "nobody", err, codes.Unauthenticated, "")
	want(t, "nobody changing", s.give(context.Background(), mael), codes.Unauthenticated, "")
	s.valid()
}

// A student with a login keeps her own data: she consents alone (Art. 16 ZGB), and either she or her mother revokes.
func TestProfile_ofTheStudentHerself(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora, mirjam := s.as("Nora Keller"), s.as("Mirjam Keller")
	s.ok(s.give(nora, s.nora))
	if _, err := s.save(nora, s.nora, 0, "", "Heuschnupfen"); err != nil {
		t.Fatal(err)
	}
	if p := s.profile(nora, ""); p.Student.Id != s.nora || p.ParentsNote.Text != "Heuschnupfen" {
		t.Errorf("her own page: %+v", p)
	}
	_, err := s.svc.GetHealthProfile(nora, &healthv1.GetHealthProfileRequest{StudentId: s.leo})
	want(t, "her brother's", err, codes.PermissionDenied, "student")
	s.ok(s.revoke(mirjam, s.nora))
	if p := s.profile(nora, ""); p.ConsentGiven || p.ParentsNote.Text != "" || p.ConsentByName != "Mirjam Keller" {
		t.Errorf("after her mother revoked: %+v", p)
	}
}

// A student decides about her health data herself from the grade the school sets (REQ-CUST-GOV-004). Below it she reads her own data and changes
// nothing: giving, saving and revoking are refused and logged. Between two school years her last grade counts.
func TestProfile_theStudentDecidesFromTheGradeOfTheSchool(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as("Nora Keller")
	grade := s.text(`SELECT grade::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> '2026-11-18'::date`, s.nora)
	if p := s.profile(nora, s.nora); !p.CanChange || !p.DecidesAlone || p.DecidesFromGrade != 9 {
		t.Fatalf("grade %s with the default: %+v", grade, p)
	}
	s.ok(s.give(s.as("Mirjam Keller"), s.nora))
	if _, err := s.save(nora, s.nora, 0, "", "Heuschnupfen"); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE school_settings SET co_decide_grade = $1::integer + 1`, grade)
	p := s.profile(nora, s.nora)
	if p.CanChange || p.DecidesAlone || p.ParentsNote.Text != "Heuschnupfen" {
		t.Errorf("below the grade she only reads: %+v", p)
	}
	got := s.since(func() {
		_, err := s.save(nora, s.nora, p.RowVersion, "", "anders")
		want(t, "saving", err, codes.PermissionDenied, "student")
		want(t, "revoking", s.revoke(nora, s.nora), codes.PermissionDenied, "student")
		want(t, "giving", s.give(nora, s.nora), codes.PermissionDenied, "student")
	})
	entry := "DENIED Nora Keller/STUDENT_OS Norah health_profile NO_RIGHT"
	same(t, "the refusals of one minute", got, entry)
	// Her mother goes on, and the page tells her from when Nora decides herself.
	if p := s.profile(s.as("Mirjam Keller"), s.nora); !p.CanChange || p.DecidesAlone || !p.ConsentGiven || p.ParentsNote.Text != "Heuschnupfen" {
		t.Errorf("Mirjam's page: %+v", p)
	}
	// In the summer holidays she is enrolled nowhere; the grade is the last one.
	s.exec(`UPDATE school_settings SET co_decide_grade = $1::integer`, grade)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid AND active_period @> '2026-11-18'::date`, s.nora)
	if p := s.profile(nora, s.nora); !p.CanChange {
		t.Errorf("between two school years: %+v", p)
	}
}

// Who gives the consent again (REQ-CUST-GOV-004): what the student revoked from the co-deciding grade on, only she; what a guardian revoked, either of
// them. She is told of every change a guardian makes, a guardian may ask her once a day, and below the grade nothing of this holds.
func TestConsent_whoRevokedDecides(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora, mirjam := s.as("Nora Keller"), s.as("Mirjam Keller")
	ask := func(ctx context.Context) error {
		_, err := s.svc.AskForHealthConsent(ctx, &healthv1.AskForHealthConsentRequest{IdempotencyKey: key(), StudentId: s.nora})
		return err
	}
	notices := func() string {
		return s.text(`SELECT coalesce(string_agg(replace(kind, 'health.consent_', ''), ' ' ORDER BY created_at, notification_id), '') FROM notifications WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	}
	s.ok(s.give(mirjam, s.nora))
	want(t, "asking while the consent stands", ask(mirjam), codes.FailedPrecondition, "not_revoked_by_student")
	s.ok(s.revoke(mirjam, s.nora))
	same(t, "what Nora is told", notices(), "given revoked")
	want(t, "asking for what the mother revoked", ask(mirjam), codes.FailedPrecondition, "not_revoked_by_student")
	s.ok(s.give(nora, s.nora)) // a revocation by a guardian is undone by either
	s.ok(s.revoke(nora, s.nora))
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	if p := s.profile(mirjam, s.nora); !p.RevokedByStudent || p.StudentReachable {
		t.Errorf("while Nora cannot sign in the way is through the school: %+v", p)
	}
	want(t, "asking somebody who cannot sign in", ask(mirjam), codes.FailedPrecondition, "student_account")
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	if p := s.profile(mirjam, s.nora); !p.RevokedByStudent || !p.StudentReachable || p.ConsentByName != "Nora Keller" {
		t.Errorf("Mirjam's page: %+v", p)
	}
	want(t, "the mother gives what Nora revoked", s.give(mirjam, s.nora), codes.FailedPrecondition, "student_revoked")
	want(t, "Nora asks herself", ask(nora), codes.PermissionDenied, "student")
	for range 2 {
		s.ok(ask(mirjam))
	}
	same(t, "asked once a day, and her own changes tell her nothing", notices(), "given revoked asked")
	s.clock.Advance(25 * time.Hour)
	s.ok(ask(mirjam))
	same(t, "the next day", notices(), "given revoked asked asked")
	s.ok(s.give(nora, s.nora))
	s.ok(s.revoke(nora, s.nora))
	// The school raises the grade: what Nora decided herself stays hers, the withdrawal and the consent alike; what her mother decided last does not.
	s.exec(`UPDATE school_settings SET co_decide_grade = 12`)
	if p := s.profile(mirjam, s.nora); !p.RevokedByStudent || !p.DecidesAlone {
		t.Errorf("her withdrawal stays hers: %+v", p)
	}
	want(t, "the mother gives what Nora revoked", s.give(mirjam, s.nora), codes.FailedPrecondition, "student_revoked")
	s.ok(s.give(nora, s.nora))
	if p := s.profile(nora, s.nora); !p.CanChange || !p.DecidesAlone {
		t.Errorf("her consent stays hers: %+v", p)
	}
	s.ok(s.revoke(mirjam, s.nora))
	if p := s.profile(nora, s.nora); p.CanChange || p.DecidesAlone {
		t.Errorf("after her mother's withdrawal the grade counts: %+v", p)
	}
	want(t, "Nora below the grade", s.give(nora, s.nora), codes.PermissionDenied, "student")
	s.ok(s.give(mirjam, s.nora))
	// A child without a login has no list, and nothing fails.
	s.ok(s.give(mirjam, s.leo))
	s.ok(s.revoke(mirjam, s.leo))
}

// The school changes the grade: the students between the old and the new one and their guardians learn who decides from now on, whoever decided herself hears
// nothing, because nothing changes for her, and neither does anybody of another grade or a child without a login (PROFILES §3).
func TestGradeChanged_whoIsTold(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	karin := s.user("Karin Tobler")
	change := func(before, after int) string {
		t.Helper()
		s.exec(`DELETE FROM notifications`)
		now := s.clock.Now()
		if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			return health.GradeChanged(context.Background(), tx, settings.CoDecideGradeChanged{Actor: karin, At: now, Today: now, Before: before, After: after})
		}); err != nil {
			t.Fatal(err)
		}
		return s.text(`SELECT coalesce(string_agg(u.first_name || ' ' || replace(n.kind, 'health.', '') || ' ' || c.first_name, ', ' ORDER BY u.first_name, u.user_id), '')
			FROM notifications n JOIN users u USING (user_id) LEFT JOIN students c ON c.student_id = n.subject_id`)
	}
	// Only Nora and Leo are in the grades between: Leo has no login; Nora gets a second guardian with custody, and one who is only informed.
	s.exec(`UPDATE student_enrollments SET grade = 1 WHERE student_id NOT IN ($1::uuid, $2::uuid) AND grade BETWEEN 9 AND 11`, s.nora, s.leo)
	s.exec(`UPDATE student_enrollments SET grade = 10 WHERE student_id = $1::uuid`, s.leo)
	for name, custody := range map[string]bool{"Reto": true, "Sandra": false} {
		s.exec(`INSERT INTO student_guardians SELECT $1::uuid, g.guardian_id, $3, false, false, false, false, NOT $3, daterange('2026-08-01', NULL)
			FROM guardians g JOIN users u USING (user_id) WHERE u.first_name = $2`, s.nora, name, custody)
	}
	same(t, "raised above her grade", change(9, 11), "Mirjam parents_decide Norah, Nora parents_decide Norah, Reto parents_decide Norah")
	same(t, "lowered to it", change(11, 10), "Mirjam student_decides Norah, Nora student_decides Norah, Reto student_decides Norah")
	same(t, "raised, but still below her grade", change(9, 10), "")
	// Between two school years her last grade counts, for the notice as for the right itself.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid AND active_period @> '2026-11-18'::date`, s.nora)
	same(t, "between two school years", change(9, 11), "Mirjam parents_decide Norah, Nora parents_decide Norah, Reto parents_decide Norah")
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return health.GradeChanged(context.Background(), tx, otherFact{})
	}); err != nil {
		t.Errorf("another fact: %v", err)
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, s.user("Nora Keller"))
	s.ok(s.give(s.as("Mirjam Keller"), s.nora))
	s.ok(s.revoke(s.as("Nora Keller"), s.nora))
	same(t, "she decided herself", change(9, 11), "")
}

type otherFact struct{}

func (otherFact) FactName() string { return "Other" }

// The caller writes the ID of the child in capitals: what she saves opens again for everybody.
func TestSaveHealthData_anotherSpellingOfTheID(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mirjam := s.as("Mirjam Keller")
	s.ok(s.give(mirjam, strings.ToUpper(s.leo)))
	if _, err := s.save(mirjam, strings.ToUpper(s.leo), 0, "EpiPen", "Arzt"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{s.leo, strings.ToUpper(s.leo)} {
		if p := s.profile(mirjam, id); p.EmergencyHint.GetText() != "EpiPen" || p.ParentsNote.GetText() != "Arzt" || p.EmergencyHint.GetUnreadable() {
			t.Errorf("read under %s: %+v", id, p)
		}
	}
}
