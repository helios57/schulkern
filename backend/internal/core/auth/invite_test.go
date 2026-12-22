package auth_test

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Invitations (slice 1A.6; UJ-01.S1, S5, E8). Nora is the seed's invited student (UP-03).

var inviteInMail = regexp.MustCompile(`https://schule\.example\.ch/invite#([A-Za-z0-9_-]{43})(\s|$)`)

// userID returns the account of an address.
func (f *fixture) userID(t *testing.T, email string) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// invite queues and sends an invitation by Karin and returns the token of the newest mail.
func (f *fixture) invite(t *testing.T, email string) string {
	t.Helper()
	ctx := context.Background()
	before := len(f.box.To(t, email))
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), f.userID(t, email), f.userID(t, seed.Karin.Email)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mails := f.box.To(t, email)
	if len(mails) != before+1 {
		t.Fatalf("%d mails to %s, want %d", len(mails), email, before+1)
	}
	m := inviteInMail.FindStringSubmatch(mails[0].Text)
	if m == nil {
		t.Fatalf("the mail holds no invitation link:\n%s", mails[0].Text)
	}
	return m[1]
}

// UJ-01.S1 (Go): the token of an invitation is stored hashed; looking at it uses nothing up.
func TestInvitation_isMailedStoredHashedAndShowsWhatItOffers(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.invite(t, seed.Nora.Email)

	mail := f.box.To(t, seed.Nora.Email)[0]
	if mail.Subject != "Einladung zu "+seed.SchoolName {
		t.Errorf("subject %q", mail.Subject)
	}
	// Sent Monday 11 January 2027 08:00: valid for 7 days, until Monday the 18th.
	for _, want := range []string{"Hallo " + seed.Nora.FirstName, "bis am 18.01.2027 gültig und funktioniert einmal"} {
		if !strings.Contains(mail.Text, want) {
			t.Errorf("the mail lacks %q:\n%s", want, mail.Text)
		}
	}
	// Only the hash is stored, valid for 7 days from sending.
	var hash []byte
	var created, expires time.Time
	if err := f.pool.QueryRow(ctx, `SELECT token_hash, created_at, expires_at FROM invitations`).Scan(&hash, &created, &expires); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, sha(token)) || bytes.Contains(hash, []byte(token)) {
		t.Error("the stored value is not the SHA-256 of the token")
	}
	if !created.Equal(testfx.FixtureStart()) || expires.Sub(created) != 7*24*time.Hour {
		t.Errorf("created %s, expires %s", created, expires)
	}

	// Looking at it twice uses nothing up; it names the person, who invited her, her class and coach.
	for range 2 {
		inv, err := f.svc.PeekInvitation(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		if inv.FirstName != seed.Nora.FirstName || inv.Email != seed.Nora.Email || inv.Roles != authz.RoleStudentOS ||
			inv.InviterName != seed.Karin.Name() || inv.InviterRoles != authz.RoleSchoolAdmin || !inv.ExpiresAt.Equal(expires) {
			t.Errorf("invitation %+v", inv)
		}
		if inv.ClassName != "OS 7/8" || inv.CoachName != seed.Lukas.Name() || len(inv.Children) != 0 {
			t.Errorf("class %q, coach %q, children %v", inv.ClassName, inv.CoachName, inv.Children)
		}
		if inv.Google || inv.Microsoft {
			t.Error("no provider is switched on in the seed")
		}
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 0 {
		t.Fatalf("%d sessions before the click", got)
	}
}

func TestInvitation_acceptWorksOnceAndSetsTheLanguage(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.invite(t, seed.Nora.Email)
	var hooked []string
	var mu sync.Mutex
	f.svc.OnInvitationAccepted(func(ctx context.Context, db jobs.DB, now time.Time, userID string) error {
		mu.Lock()
		defer mu.Unlock()
		hooked = append(hooked, userID)
		_, err := db.Exec(ctx, `SELECT 1`)
		return err
	})

	// Two clicks at once: one session.
	var wg sync.WaitGroup
	results := make([]error, 2)
	ids := make([]auth.Identity, 2)
	for i := range 2 {
		wg.Go(func() {
			ids[i], _, results[i] = f.svc.AcceptInvitation(ctx, token, i18n.FrCH)
		})
	}
	wg.Wait()
	ok := 0
	for i, err := range results {
		switch {
		case err == nil:
			ok++
			if ids[i].Email != seed.Nora.Email || ids[i].Locale != string(i18n.FrCH) || ids[i].State != auth.StateFull {
				t.Errorf("identity %+v", ids[i])
			}
		case !errors.Is(err, auth.ErrInvitationInvalid):
			t.Fatal(err)
		}
	}
	if ok != 1 || f.count(t, `SELECT count(*) FROM auth_sessions`) != 1 || len(hooked) != 1 || hooked[0] != f.userID(t, seed.Nora.Email) {
		t.Fatalf("%d accepted, %d sessions, hook %v", ok, f.count(t, `SELECT count(*) FROM auth_sessions`), hooked)
	}
	var status, locale string
	var version int
	if err := f.pool.QueryRow(ctx, `SELECT status, preferred_locale, appearance_version FROM users WHERE email = $1`, seed.Nora.Email).
		Scan(&status, &locale, &version); err != nil {
		t.Fatal(err)
	}
	if status != "ACTIVE" || locale != "fr-CH" || version != 1 {
		t.Errorf("account %s, %s, version %d", status, locale, version)
	}
	if got := f.count(t, `SELECT count(*) FROM invitations`); got != 0 {
		t.Errorf("%d invitations left", got)
	}
	// After the acceptance the link is dead, whatever is asked.
	if _, err := f.svc.PeekInvitation(ctx, token); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("peek after acceptance: %v", err)
	}
	// The next email is in the chosen language.
	f.request(t, seed.Nora.Email)
	if got := f.box.To(t, seed.Nora.Email)[0].Subject; got != "Ton lien de connexion pour "+seed.SchoolName {
		t.Errorf("next mail %q", got)
	}
}

func TestInvitation_isValidForSevenDaysAndASecondOneReplacesTheFirst(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	first := f.invite(t, seed.Nora.Email)
	f.clock.Advance(7*24*time.Hour - time.Second)
	if _, err := f.svc.PeekInvitation(ctx, first); err != nil {
		t.Fatalf("one second before the end: %v", err)
	}
	f.clock.Advance(24 * time.Hour)
	if _, err := f.svc.PeekInvitation(ctx, first); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Fatalf("8 days after sending: %v", err)
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, first, i18n.DeCH); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Fatalf("accept 8 days after sending: %v", err)
	}

	// Sent again: the new link works, the old one stays dead.
	second := f.invite(t, seed.Nora.Email)
	if got := f.count(t, `SELECT count(*) FROM invitations`); got != 1 {
		t.Fatalf("%d invitations, want the one replaced", got)
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, first, i18n.DeCH); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Fatalf("the old link: %v", err)
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, second, i18n.DeCH); err != nil {
		t.Fatalf("the new link: %v", err)
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, second, i18n.DeCH); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Fatalf("the new link a second time: %v", err)
	}
}

func TestInvitation_ofAnAccountNoLongerInvitedDoesNothing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	token := f.invite(t, seed.Nora.Email)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'LOCKED' WHERE email = $1`, seed.Nora.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PeekInvitation(ctx, token); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("peek of a locked account: %v", err)
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, token, i18n.DeCH); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("accept of a locked account: %v", err)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_sessions`); got != 0 {
		t.Errorf("%d sessions", got)
	}
	// A job for an account that is not invited (here: Mirjam, active) mails nothing.
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), f.userID(t, seed.Mirjam.Email), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(f.box.To(t, seed.Mirjam.Email)); got != 0 {
		t.Errorf("%d mails to an active account", got)
	}
	// Nor what is no token or no language.
	for _, bad := range []string{"", "short", strings.Repeat("A", 43)} {
		if _, err := f.svc.PeekInvitation(ctx, bad); !errors.Is(err, auth.ErrInvitationInvalid) {
			t.Errorf("peek %q: %v", bad, err)
		}
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, token, "xx"); !errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("accept with an unknown language: %v", err)
	}
}

func TestInvitation_ofAGuardianNamesHerChildren(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'INVITED', preferred_locale = 'it-CH' WHERE email = $1`, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE school_settings SET sign_in_google = true, sign_in_microsoft = true`); err != nil {
		t.Fatal(err)
	}
	// The school's own label of grade 10 reaches the invitation (slice 1D.16).
	if _, err := f.pool.Exec(ctx, `INSERT INTO grade_labels (grade, label) VALUES (10, '8. Klasse')`); err != nil {
		t.Fatal(err)
	}
	// Sent by nobody the system still knows.
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), f.userID(t, seed.Mirjam.Email), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	mail := f.box.To(t, seed.Mirjam.Email)[0]
	if mail.Subject != "Invito a "+seed.SchoolName {
		t.Errorf("subject %q", mail.Subject)
	}
	inv, err := f.svc.PeekInvitation(ctx, inviteInMail.FindStringSubmatch(mail.Text)[1])
	if err != nil {
		t.Fatal(err)
	}
	if inv.InviterName != "" || inv.InviterRoles != 0 || !inv.Google || !inv.Microsoft || inv.ClassName != "" {
		t.Errorf("invitation %+v", inv)
	}
	if len(inv.Children) != 2 || inv.Children[0].Name != "Leo Keller" || inv.Children[0].Grade != 5 || inv.Children[1].Grade != 10 {
		t.Errorf("children %+v", inv.Children)
	}
	if inv.Children[0].Label != "" || inv.Children[1].Label != "8. Klasse" {
		t.Errorf("own grade labels %+v", inv.Children)
	}
}

func TestInvitation_isRetriedWhenTheMailServerIsDownAndItsTokenDropped(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.use(&notify.SMTP{Addr: "127.0.0.1:1", From: testfx.Sender, Clock: f.clock, Log: quiet(), DeliverReserved: true})
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), f.userID(t, seed.Nora.Email), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM invitations`); got != 0 {
		t.Fatalf("%d invitations of a link never sent", got)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'QUEUED'`); got != 1 {
		t.Fatalf("%d queued jobs, want the retry", got)
	}
}

func TestInvitationJob_payloads(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	enqueue := func(payload []byte) {
		t.Helper()
		if err := jobs.Enqueue(ctx, f.pool, f.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: auth.JobInvitation, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	user := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), f.userID(t, seed.Nora.Email))
	later := protowire.AppendVarint(protowire.AppendTag(nil, 7, protowire.VarintType), 42)
	enqueue(append(bytes.Clone(later), user...))
	enqueue([]byte{0x80})
	enqueue(user[:len(user)-3])
	enqueue(protowire.AppendTag(nil, 7, protowire.Fixed64Type))
	enqueue(later)
	if ran, err := f.runner.RunDue(ctx); err != nil || ran != 5 {
		t.Fatalf("ran %d jobs, %v", ran, err)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'DONE'`); got != 5 {
		t.Fatalf("%d of 5 jobs are done", got)
	}
	if got := len(f.box.To(t, seed.Nora.Email)); got != 1 {
		t.Fatalf("%d mails, want the one of the readable job", got)
	}
}

func TestInvitation_databaseErrorsAreNotMistakenForRefusals(t *testing.T) {
	f := setup(t)
	token := f.invite(t, seed.Nora.Email)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.svc.PeekInvitation(ctx, token); err == nil || errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("PeekInvitation = %v", err)
	}
	if _, _, err := f.svc.AcceptInvitation(ctx, token, i18n.DeCH); err == nil || errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("AcceptInvitation = %v", err)
	}
	background := context.Background()
	rename := func(sql string) {
		t.Helper()
		if _, err := f.pool.Exec(background, sql); err != nil {
			t.Fatal(err)
		}
	}
	// The job: a failing database is a reason to try again.
	rename(`ALTER TABLE invitations RENAME TO invitations_gone`)
	if err := auth.EnqueueInvitation(background, f.pool, f.clock.Now(), f.userID(t, seed.Nora.Email), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(background); err != nil {
		t.Fatal(err)
	}
	rename(`ALTER TABLE invitations_gone RENAME TO invitations`)
	rename(`ALTER TABLE school_settings RENAME TO school_settings_gone`)
	f.clock.Advance(time.Minute)
	if _, err := f.runner.RunDue(background); err != nil {
		t.Fatal(err)
	}
	rename(`ALTER TABLE school_settings_gone RENAME TO school_settings`)
	rename(`ALTER TABLE users RENAME TO users_gone`)
	f.clock.Advance(5 * time.Minute)
	if _, err := f.runner.RunDue(background); err != nil {
		t.Fatal(err)
	}
	rename(`ALTER TABLE users_gone RENAME TO users`)
	if got := f.count(t, `SELECT attempts FROM background_jobs WHERE status = 'QUEUED'`); got != 3 {
		t.Fatalf("attempts %d, want 3", got)
	}
	// The peek's later queries fail too.
	rename(`ALTER TABLE student_guardians RENAME TO student_guardians_gone`)
	if _, err := f.svc.PeekInvitation(background, token); err == nil || errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("PeekInvitation without the links = %v", err)
	}
	rename(`ALTER TABLE student_guardians_gone RENAME TO student_guardians`)
	rename(`ALTER TABLE classes RENAME TO classes_gone`)
	if _, err := f.svc.PeekInvitation(background, token); err == nil || errors.Is(err, auth.ErrInvitationInvalid) {
		t.Errorf("PeekInvitation without the classes = %v", err)
	}
}

// UJ-17.S16 (Go): a hard bounce (550 to RCPT TO) is recorded, never tried again, and its link
// never works; the office's pages are told in the same transaction.
func TestInvitation_aRefusedAddressIsRecordedNotRetried(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.use(refusing(t, f.box, f.clock, seed.Nora.Email))
	var told []string
	f.svc.OnInvitationUndeliverable(func(ctx context.Context, db jobs.DB, now time.Time, userID string) error {
		told = append(told, userID)
		_, err := db.Exec(ctx, `SELECT 1`)
		return err
	})
	nora := f.userID(t, seed.Nora.Email)
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), nora, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM email_delivery_status WHERE user_id = $1::uuid AND status = 'REJECTED' AND updated_at = $2`, nora, f.clock.Now()); got != 1 {
		t.Errorf("%d rejections recorded", got)
	}
	if got := f.count(t, `SELECT count(*) FROM invitations`); got != 0 {
		t.Errorf("%d invitations of a refused address", got)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'DONE'`); got != 1 {
		t.Errorf("%d finished jobs, want the job done (no retry)", got)
	}
	if len(told) != 1 || told[0] != nora {
		t.Errorf("told %v", told)
	}
	if got := len(f.box.To(t, seed.Nora.Email)); got != 0 {
		t.Errorf("%d mails", got)
	}

	// The office's hook fails: nothing is recorded, and the job is tried again.
	f.svc.OnInvitationUndeliverable(func(context.Context, jobs.DB, time.Time, string) error { return errors.New("down") })
	if _, err := f.pool.Exec(ctx, `DELETE FROM email_delivery_status`); err != nil {
		t.Fatal(err)
	}
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), nora, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM email_delivery_status`); got != 0 {
		t.Errorf("%d rejections recorded after a failed hook", got)
	}
	if got := f.count(t, `SELECT count(*) FROM invitations`); got != 0 {
		t.Errorf("%d invitations of an unsent link after a failed hook", got)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'QUEUED' AND last_error = 'database'`); got != 1 {
		t.Errorf("%d queued jobs, want the retry", got)
	}
	// Without a hook the rejection is still recorded.
	f.svc.OnInvitationUndeliverable(nil)
	f.clock.Advance(time.Hour)
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM email_delivery_status WHERE status = 'REJECTED'`); got != 1 {
		t.Errorf("%d rejections recorded without a hook", got)
	}
}

// A delivered invitation is recorded as SENT (REQ-TECH-DB-007): no body, no token, no address.
func TestInvitation_aDeliveryIsRecorded(t *testing.T) {
	f := setup(t)
	f.invite(t, seed.Nora.Email)
	if got := f.count(t, `SELECT count(*) FROM email_delivery_status WHERE user_id = $1::uuid AND status = 'SENT'`, f.userID(t, seed.Nora.Email)); got != 1 {
		t.Errorf("%d deliveries recorded", got)
	}
}

// The preview of the invitations page is the email itself, in the person's language, with the
// link's secret left out (UJ-17.S14).
func TestInvitationPreview(t *testing.T) {
	f := setup(t)
	subject, text, err := f.svc.InvitationPreview(context.Background(), i18n.FrCH, "Hélène")
	if err != nil {
		t.Fatal(err)
	}
	if subject != "Invitation à Spiel-Schule" || !strings.HasPrefix(text, "Bonjour Hélène") || !strings.Contains(text, baseURL+"/invite#…") ||
		!strings.Contains(text, "18.01.2027") {
		t.Errorf("preview: %q\n%s", subject, text)
	}
	f.pool.Close()
	if _, _, err := f.svc.InvitationPreview(context.Background(), i18n.DeCH, "Petra"); err == nil {
		t.Error("a preview without a database")
	}
}

// A temporary refusal (4xx to RCPT TO) is no bounce: nothing is recorded, the unsent link goes, and
// the job is tried again later (UJ-17.S16).
func TestInvitation_aTemporaryRefusalIsRetried(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.use(busy(t, f.box, f.clock, seed.Nora.Email))
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), f.userID(t, seed.Nora.Email), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, `SELECT count(*) FROM email_delivery_status WHERE user_id = $1::uuid`, f.userID(t, seed.Nora.Email)); got != 0 {
		t.Errorf("%d deliveries recorded for a temporary refusal", got)
	}
	if got := f.count(t, `SELECT count(*) FROM invitations`); got != 0 {
		t.Errorf("%d invitations of an unsent link", got)
	}
	if got := f.count(t, `SELECT count(*) FROM background_jobs WHERE status = 'QUEUED' AND attempts = 1 AND last_error = $1`, notify.ClassRejected); got != 1 {
		t.Errorf("%d queued jobs, want the retry", got)
	}
}

// A lock that commits between the job's read of the invited account and its write of the token
// leaves no invitation behind (deterministic: the two steps of the job with the lock between them).
func TestInvitation_aLockBetweenReadAndWriteStoresNothing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	nora := f.userID(t, seed.Nora.Email)
	if found, err := f.svc.ReadInvitedStep(ctx, nora); err != nil || !found {
		t.Fatalf("read step: %t, %v", found, err)
	}
	var student string
	if err := f.pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, nora).Scan(&student); err != nil {
		t.Fatal(err)
	}
	karin := people.Actor{UserID: f.userID(t, seed.Karin.Email), Roles: seed.Karin.Roles}
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		_, _, err := people.Lock(ctx, tx, f.clock.Now(), karin, student)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := f.svc.StoreInvitationStep(ctx, nora, karin.UserID, []byte("hash"), f.clock.Now())
	if err != nil || stored {
		t.Fatalf("write step after the lock: stored %t, %v", stored, err)
	}
	if n := f.count(t, `SELECT count(*) FROM invitations WHERE user_id = $1::uuid`, nora); n != 0 {
		t.Fatalf("%d invitations of a locked account", n)
	}
	// The job itself, started after the lock, mails nothing either.
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), nora, karin.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(f.box.To(t, seed.Nora.Email)); got != 0 {
		t.Errorf("%d mails to a locked account", got)
	}
}

// The job itself honours a lock that commits between its read and its write: no invitation row and
// no mail (the hook runs people.Lock at that point, through the real job path).
func TestInvitation_theJobSendsNothingWhenLockedBetweenReadAndWrite(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sends := &countingMailer{Mailer: f.box}
	f.use(sends)
	nora := f.userID(t, seed.Nora.Email)
	var student string
	if err := f.pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, nora).Scan(&student); err != nil {
		t.Fatal(err)
	}
	karin := people.Actor{UserID: f.userID(t, seed.Karin.Email), Roles: seed.Karin.Roles}
	f.svc.AfterInvitedRead(func() {
		err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			_, _, err := people.Lock(ctx, tx, f.clock.Now(), karin, student)
			return err
		})
		if err != nil {
			t.Error(err)
		}
	})
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), nora, karin.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM invitations WHERE user_id = $1::uuid`, nora); n != 0 {
		t.Errorf("%d invitations of a locked account", n)
	}
	if sends.n != 0 {
		t.Errorf("%d mails sent for a locked account", sends.n)
	}
}

// countingMailer counts the messages handed to the mail server, to whatever address.
type countingMailer struct {
	notify.Mailer
	n int
}

func (c *countingMailer) Send(ctx context.Context, m notify.Message) error {
	c.n++
	return c.Mailer.Send(ctx, m)
}

// The mail goes to the address and the language the locked row holds at the write, not those of
// the earlier read.
func TestInvitation_theMailUsesTheRowOfTheWrite(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	nora := f.userID(t, seed.Nora.Email)
	const moved = "nora.neu@example.ch"
	f.svc.AfterInvitedRead(func() {
		if _, err := f.pool.Exec(ctx, `UPDATE users SET email = $2, first_name = 'Noemi', preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, nora, moved); err != nil {
			t.Error(err)
		}
	})
	if err := auth.EnqueueInvitation(ctx, f.pool, f.clock.Now(), nora, f.userID(t, seed.Karin.Email)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(f.box.To(t, seed.Nora.Email)); got != 0 {
		t.Errorf("%d mails to the address of the read", got)
	}
	mails := f.box.To(t, moved)
	if len(mails) != 1 || !strings.HasPrefix(mails[0].Text, "Bonjour Noemi") {
		t.Errorf("mails to the address of the write: %+v", mails)
	}
}

// UJ-11.S15 (Go): an account starts in the school's default scheme, whoever accepts before or after; one that had an
// appearance keeps it.
func TestInvitation_theAccountStartsInTheSchoolsScheme(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	appearance := func(email string) *corev1.Appearance {
		t.Helper()
		var stored []byte
		if err := f.pool.QueryRow(ctx, `SELECT appearance FROM users WHERE email = $1`, email).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored == nil {
			return nil
		}
		a := &corev1.Appearance{}
		if err := proto.Unmarshal(stored, a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	accept := func(email string) {
		t.Helper()
		if _, _, err := f.svc.AcceptInvitation(ctx, f.invite(t, email), i18n.DeCH); err != nil {
			t.Fatal(err)
		}
	}
	// Wie das Gerät, the default: nothing is stored, the account follows the device as every one without a choice.
	accept(seed.Nora.Email)
	if a := appearance(seed.Nora.Email); a != nil {
		t.Errorf("following the device stored %v", a)
	}
	theme := settings.DefaultTheme()
	theme.DefaultScheme = corev1.ThemeScheme_THEME_SCHEME_DARK
	if _, _, _, err := settings.SaveTheme(ctx, f.pool, f.clock.Now(), 0, theme, settings.LogoChange{}); err != nil {
		t.Fatal(err)
	}
	reinvite := func(email string, appearance []byte) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE users SET status = 'INVITED', appearance = $2 WHERE email = $1`, email, appearance); err != nil {
			t.Fatal(err)
		}
	}
	reinvite(seed.Mirjam.Email, nil)
	accept(seed.Mirjam.Email)
	if a := appearance(seed.Mirjam.Email); a.GetScheme() != corev1.Scheme_SCHEME_DARK || a.GetTextSize() != 100 || a.GetContrast() != corev1.Contrast_CONTRAST_NORMAL {
		t.Errorf("a new account: %v", a)
	}
	// Existing accounts keep their choice, and an account that was active before keeps it too.
	if a := appearance(seed.Nora.Email); a != nil {
		t.Errorf("an existing account: %v", a)
	}
	own, err := proto.Marshal(&corev1.Appearance{Scheme: corev1.Scheme_SCHEME_LIGHT, Contrast: corev1.Contrast_CONTRAST_HIGH, TextSize: 125})
	if err != nil {
		t.Fatal(err)
	}
	reinvite(seed.Mirjam.Email, own)
	accept(seed.Mirjam.Email)
	if a := appearance(seed.Mirjam.Email); a.GetScheme() != corev1.Scheme_SCHEME_LIGHT || a.GetTextSize() != 125 {
		t.Errorf("an account with an appearance of its own: %v", a)
	}
}
