package settingsrpc_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func languages(def string, offered ...string) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Languages{
		Languages: &corev1.LanguageSettings{Offered: offered, DefaultLanguage: def}}}
}

func (s *site) text(sql string, args ...any) string {
	s.t.Helper()
	var out string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) id(p seed.Person) string {
	return s.text(`SELECT user_id::text FROM users WHERE email = $1`, p.Email)
}

func (s *site) locale(p seed.Person) string {
	return s.text(`SELECT preferred_locale FROM users WHERE email = $1`, p.Email)
}

// UJ-17.S21, E22: a language that goes moves its people in the transaction of the save: students, accounts with a live event,
// the notice for the active ones; whoever keeps her language is not touched, and nobody moves back.
func TestLanguages_switchedOffMovesItsPeople(t *testing.T) {
	s := newSite(t, "")
	ctx, karin := context.Background(), s.as(seed.Karin.Persona)
	// The seed's own Italian-speaking family.
	family := s.count(`SELECT count(*) FROM users WHERE preferred_locale = 'it-CH' AND status = 'ACTIVE'`)
	s.exec(`UPDATE users SET preferred_locale = 'it-CH', status = 'ACTIVE' WHERE email = ANY($1)`, []string{seed.Mirjam.Email, seed.Karin.Email})
	s.exec(`UPDATE users SET preferred_locale = 'it-CH', status = 'INVITED' WHERE email = $1`, seed.Nora.Email)
	s.exec(`UPDATE users SET preferred_locale = 'en' WHERE email = $1`, seed.Lukas.Email)
	s.exec(`UPDATE students SET preferred_locale = 'it-CH' WHERE student_id = (SELECT min(student_id::text)::uuid FROM students)`)
	// The admin's own look stays with the new language.
	look, err := proto.Marshal(&corev1.Appearance{Scheme: corev1.Scheme_SCHEME_DARK, Contrast: corev1.Contrast_CONTRAST_HIGH, TextSize: 125})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE users SET appearance = $2 WHERE email = $1`, seed.Mirjam.Email, look)

	// Before saving the form knows how many people it reaches: the family, Mirjam and the admin, not Nora, who is only invited;
	// a guardian learns nothing of it.
	if r := s.get().GetReach(); r == nil || family == 0 || int(reach(r, "it-CH")) != family+2 || reach(r, "en") != 1 {
		t.Errorf("reach: %v", r)
	}
	seen, err := s.svc.GetSchoolSettings(s.as(seed.Mirjam.Persona), &corev1.GetSchoolSettingsRequest{})
	if err != nil || seen.GetSettings().GetReach() != nil || len(seen.GetSettings().GetLanguages().GetOffered()) != 4 {
		t.Errorf("a guardian's settings: %v, %v", seen.GetSettings().GetReach(), err)
	}

	out, err := s.save(karin, languages("fr-CH", "de-CH", "fr-CH", "en"))
	if err != nil {
		t.Fatal(err)
	}
	if l := out.GetSettings().GetLanguages(); l.GetDefaultLanguage() != "fr-CH" || strings.Join(l.GetOffered(), " ") != "de-CH fr-CH en" {
		t.Errorf("saved: %v", l)
	}
	if reach(out.GetSettings().GetReach(), "it-CH") != 0 {
		t.Errorf("reach afterwards: %v", out.GetSettings().GetReach())
	}
	for p, want := range map[seed.Person]string{seed.Mirjam: "fr-CH", seed.Karin: "fr-CH", seed.Nora: "fr-CH", seed.Lukas: "en", seed.Andrea: "de-CH"} {
		if got := s.locale(p); got != want {
			t.Errorf("%s has %s, want %s", p.FirstName, got, want)
		}
	}
	if n := s.count(`SELECT count(*) FROM students WHERE preferred_locale = 'it-CH'`); n != 0 {
		t.Errorf("%d students keep the language", n)
	}
	// Told: the family and Mirjam; not the admin herself, nor Nora, who never signed in.
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, notify.KindLanguageOff); n != family+1 {
		t.Errorf("%d notices", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindLanguageOff, s.id(seed.Mirjam)); n != 1 {
		t.Error("Mirjam was not told")
	}
	// Her open apps switch live, with her own look.
	var payload []byte
	var version int64
	if err := s.pool.QueryRow(ctx, `SELECT payload, row_version FROM domain_events WHERE type = $1 AND entity_id = $2::uuid`, account.EventType, s.id(seed.Mirjam)).
		Scan(&payload, &version); err != nil {
		t.Fatal(err)
	}
	change := &accountv1.AppearanceChanged{}
	if err := proto.Unmarshal(payload, change); err != nil || change.GetLocale() != "fr-CH" || change.GetAppearance().GetScheme() != corev1.Scheme_SCHEME_DARK ||
		change.GetAppearance().GetTextSize() != 125 || change.GetVersion() != version ||
		s.count(`SELECT appearance_version::int FROM users WHERE email = $1`, seed.Mirjam.Email) != int(version) {
		t.Errorf("the live change: %v (%d), %v", change, version, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'languages' AND after_value LIKE '%"default":"fr-CH"%'`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	// The event of the settings, which everyone gets, does not say how many people had it.
	if err := s.pool.QueryRow(ctx, `SELECT payload FROM domain_events WHERE type = 'schulkern.core.v1.SchoolSettingsChanged' ORDER BY event_id DESC LIMIT 1`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	settingsChanged := &corev1.SchoolSettingsChanged{}
	if err := proto.Unmarshal(payload, settingsChanged); err != nil || settingsChanged.GetSettings().GetReach() != nil ||
		settingsChanged.GetSettings().GetLanguages().GetDefaultLanguage() != "fr-CH" {
		t.Errorf("the settings' event: %v, %v", settingsChanged.GetSettings().GetReach(), err)
	}

	// Offered again: nobody moves back and nobody is told.
	if _, err := s.save(karin, languages("fr-CH", "de-CH", "fr-CH", "it-CH", "en")); err != nil {
		t.Fatal(err)
	}
	if got := s.locale(seed.Mirjam); got != "fr-CH" {
		t.Errorf("Mirjam was moved back to %s", got)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, notify.KindLanguageOff); n != family+1 {
		t.Errorf("%d notices", n)
	}
}

func reach(r *corev1.SettingsReach, language string) int32 {
	for _, l := range r.GetLanguages() {
		if l.GetLanguage() == language {
			return l.GetPeople()
		}
	}
	return 0
}

// UJ-17.E9 (Go): the server keeps a language and the default too.
func TestLanguages_refusals(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	for what, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"languages": languages("de-CH"), "default_language": languages("de-CH", "fr-CH"),
	} {
		if _, err := s.save(karin, req); code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), what) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if n := s.audits(); n != 0 {
		t.Errorf("%d audit rows", n)
	}
}

// Two people at once: a guardian picks Italian in the moment the school switches it off. Whoever is first, nobody has a
// language the school does not offer afterwards.
func TestLanguages_pickedWhileItGoes(t *testing.T) {
	s := newSite(t, "")
	ctx := context.Background()
	accounts := account.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mirjam := s.id(seed.Mirjam)
	sessionID := s.text(`
		INSERT INTO auth_sessions (user_id, session_hash, refresh_hash, generation, method, created_at, last_seen_at, session_expires_at, refresh_expires_at)
		VALUES ($1::uuid, '\x01', '\x02', 1, 'MAGIC_LINK', $2, $2, $2::timestamptz + interval '1 day', $2::timestamptz + interval '1 day') RETURNING session_id::text`, mirjam, s.clock.Now())
	hers := session.WithPrincipal(ctx, session.Principal{UserID: mirjam, SessionID: sessionID, Roles: seed.Mirjam.Roles})
	for round := range 5 {
		var wg sync.WaitGroup
		var picked, saved error
		wg.Go(func() {
			_, picked = accounts.SetAppearance(hers, &accountv1.SetAppearanceRequest{Appearance: account.Default(), Locale: "it-CH"})
		})
		off := s.fresh(languages("de-CH", "de-CH", "fr-CH", "en"))
		wg.Go(func() { _, saved = s.svc.SaveSchoolSettings(s.as(seed.Karin.Persona), off) })
		wg.Wait()
		if saved != nil || picked != nil && (code(picked) != codes.InvalidArgument || !strings.HasSuffix(picked.Error(), "locale")) {
			t.Fatalf("round %d: picking %v, saving %v", round, picked, saved)
		}
		if got := s.locale(seed.Mirjam); got != "de-CH" {
			t.Fatalf("round %d: Mirjam has %s, which the school does not offer", round, got)
		}
		if _, err := s.save(s.as(seed.Karin.Persona), languages("de-CH", "de-CH", "fr-CH", "it-CH", "en")); err != nil {
			t.Fatal(err)
		}
	}
}

// UJ-17.S21 (Go): a new person gets the wanted language while the school offers it, else its default one.
func TestLanguages_newPeopleStartWithTheDefault(t *testing.T) {
	s := newSite(t, "")
	ctx := context.Background()
	if _, err := s.save(s.as(seed.Karin.Persona), languages("fr-CH", "de-CH", "fr-CH")); err != nil {
		t.Fatal(err)
	}
	for email, wanted := range map[string]string{"neu1@example.ch": "", "neu2@example.ch": "it-CH", "neu3@example.ch": "de-CH"} {
		id, err := people.AddStaff(ctx, s.pool, s.clock.Now(), people.NewStaff{FirstName: "Neu", LastName: "Person", Email: email,
			Roles: seed.Lukas.Roles, Locale: i18n.Locale(wanted)})
		if err != nil {
			t.Fatal(err)
		}
		want := "fr-CH"
		if wanted == "de-CH" {
			want = "de-CH"
		}
		if got := s.text(`SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, id); got != want {
			t.Errorf("wanted %q: got %s, want %s", wanted, got, want)
		}
	}
}

// UJ-01.E11 (Go): switching Google off tells the active people who connected it, not the others and not the admin herself;
// switching it on, or changing something else, tells nobody.
func TestSignIn_switchedOffTellsWhoeverConnected(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	signIn := func(microsoft, google bool, grade int32) {
		t.Helper()
		if _, err := s.save(karin, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_SignIn{
			SignIn: &corev1.SignInSettings{Microsoft: microsoft, Google: google, LoginGrade: grade}}}); err != nil {
			t.Fatal(err)
		}
	}
	link := func(p seed.Person, provider string) {
		s.exec(`INSERT INTO auth_oauth_links (provider, subject, user_id, linked_at) VALUES ($1, $2, $3::uuid, $4)`, provider, p.Persona, s.id(p), s.clock.Now())
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = ANY($1)`, []string{seed.Mirjam.Email, seed.Karin.Email, seed.Lukas.Email})
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Andrea.Email)
	link(seed.Mirjam, "GOOGLE")
	link(seed.Karin, "GOOGLE")
	link(seed.Andrea, "GOOGLE")
	link(seed.Lukas, "MICROSOFT")
	signIn(true, true, 9)
	signIn(true, true, 8)
	told := func() int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, notify.KindProviderOff)
	}
	if n := told(); n != 0 {
		t.Fatalf("%d notices although nothing was switched off", n)
	}
	if r := s.get().GetReach(); r.GetGoogle() != 2 || r.GetMicrosoft() != 1 {
		t.Errorf("reach: %v", r)
	}
	signIn(true, false, 8)
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindProviderOff, s.id(seed.Mirjam)); n != 1 || told() != 1 {
		t.Errorf("Mirjam %d, all %d notices", n, told())
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'auth.provider_off'`); n != 1 {
		t.Errorf("%d emails", n)
	}
	// The email is its own: no neutral one next to it.
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); n != 0 {
		t.Errorf("%d neutral emails", n)
	}
	signIn(false, false, 8)
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindProviderOff, s.id(seed.Lukas)); n != 1 || told() != 2 {
		t.Errorf("Lukas %d, all %d notices", n, told())
	}
	// The connections stay, so the sign-in works again when the school switches it on.
	if n := s.count(`SELECT count(*) FROM auth_oauth_links`); n != 4 {
		t.Errorf("%d connections", n)
	}
}
