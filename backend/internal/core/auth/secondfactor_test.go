package auth_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// fieldKeys are the keys of one test: generated, never from the repository.
func fieldKeys(t *testing.T) *crypto.Keys {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// staff is a staff member who has set up the second factor in this test.
type staff struct {
	id     auth.Identity
	tokens auth.Tokens
	secret string
	codes  []string
}

// code is the code the app shows at the fixture clock's instant.
func (f *fixture) code(t *testing.T, secret string) string {
	t.Helper()
	code, err := auth.TOTPCode(secret, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// fullStaff signs a staff member in and sets up the second factor, as UJ-01.S8 does: the session
// is full afterwards.
func (f *fixture) fullStaff(t *testing.T, p seed.Person) staff {
	t.Helper()
	ctx := context.Background()
	id, tokens := f.identity(t, p)
	setup, err := f.svc.BeginTOTP(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := f.svc.ActivateTOTP(ctx, id, f.code(t, setup.Secret), "")
	if err != nil {
		t.Fatal(err)
	}
	full, err := f.svc.Authenticate(ctx, tokens.Session)
	if err != nil || full.State != auth.StateFull {
		t.Fatalf("after the set-up: %s, %v", full.State, err)
	}
	return staff{id: full, tokens: tokens, secret: setup.Secret, codes: codes}
}

// Clause of UJ-01.S3: a staff session after the sign-in link is MFA_SETUP_REQUIRED and gets no
// ticket; a guardian's session is full at once.
func TestSecondFactor_staffSessionsStartInSetupAndGetNoTicket(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas, _ := f.identity(t, seed.Lukas)
	if lukas.State != auth.StateSetupRequired {
		t.Fatalf("Lukas after the link: %q, want MFA_SETUP_REQUIRED", lukas.State)
	}
	if _, err := f.svc.IssueTicket(ctx, lukas); !errors.Is(err, auth.ErrSecondFactorRequired) {
		t.Fatalf("a ticket in MFA_SETUP_REQUIRED: %v", err)
	}
	confirmed, _, err := f.svc.ConfirmLink(ctx, f.link(t, seed.Lukas))
	if err != nil || confirmed.State != auth.StateSetupRequired {
		t.Fatalf("ConfirmLink tells the state: %q, %v", confirmed.State, err)
	}
	mirjam, _ := f.identity(t, seed.Mirjam)
	if mirjam.State != auth.StateFull {
		t.Fatalf("a guardian's session: %q, want FULL", mirjam.State)
	}
	if _, err := f.svc.IssueTicket(ctx, mirjam); err != nil {
		t.Fatal(err)
	}
}

// Clauses of UJ-01.S8: the secret is stored sealed and bound to its account, the QR code is the
// otpauth address, the first right code activates the factor and hands out 10 recovery codes
// that are stored as Argon2id hashes only.
func TestSecondFactor_setUpSealsTheSecretAndHandsOutRecoveryCodesOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas, tokens := f.identity(t, seed.Lukas)

	setup, err := f.svc.BeginTOTP(ctx, lukas, "")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-Z2-7]{4}( [A-Z2-7]{4}){7}$`).MatchString(setup.Secret) {
		t.Fatalf("secret %q: want 32 Base32 characters in groups of four", setup.Secret)
	}
	plain := strings.ReplaceAll(setup.Secret, " ", "")
	wantURI := "otpauth://totp/Spiel-Schule:lukas.meier@example.ch?algorithm=SHA1&digits=6&issuer=Spiel-Schule&period=30&secret=" + plain
	if setup.URI != wantURI || setup.Issuer != seed.SchoolName || setup.Account != seed.Lukas.Email {
		t.Fatalf("setup = %+v,\nwant URI %s", setup, wantURI)
	}
	svg, err := setup.QRCode()
	if err != nil || !strings.HasPrefix(svg, "<svg ") {
		t.Fatalf("QRCode: %.60s, %v", svg, err)
	}
	// A reload shows the same secret; PendingSetup does not make a new one.
	again, _ := f.svc.BeginTOTP(ctx, lukas, "")
	pending, _ := f.svc.PendingSetup(ctx, lukas)
	if again.Secret != setup.Secret || pending.Secret != setup.Secret {
		t.Fatal("the pending secret changed before it was activated")
	}

	// Sealed: neither the Base32 nor the raw secret is in the row, and only Lukas's AAD opens it.
	var sealed []byte
	if err := f.pool.QueryRow(ctx, `SELECT secret FROM auth_totp WHERE user_id = $1::uuid`, lukas.UserID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(plain)) {
		t.Fatal("the secret is stored in clear")
	}
	if _, err := f.keys.Open(sealed, crypto.AAD(lukas.UserID, "totp_secret")); err != nil {
		t.Fatalf("the secret does not open with its AAD: %v", err)
	}
	if _, err := f.keys.Open(sealed, crypto.AAD(lukas.UserID, "totp")); err == nil {
		t.Fatal("the secret opens with another field's AAD")
	}

	// A wrong code changes nothing.
	if _, err := f.svc.ActivateTOTP(ctx, lukas, "000000", ""); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("a wrong first code: %v", err)
	}
	if id, _ := f.svc.Authenticate(ctx, tokens.Session); id.State != auth.StateSetupRequired {
		t.Fatalf("after a wrong code: %s", id.State)
	}

	codes, err := f.svc.ActivateTOTP(ctx, lukas, f.code(t, setup.Secret), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 10 {
		t.Fatalf("%d recovery codes, want 10", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if !regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`).MatchString(c) || seen[c] {
			t.Fatalf("recovery code %q is not XXXX-XXXX or not unique", c)
		}
		seen[c] = true
	}
	rows, _ := f.pool.Query(ctx, `SELECT code_hash FROM auth_recovery_codes WHERE user_id = $1::uuid AND used_at IS NULL`, lukas.UserID)
	n := 0
	for rows.Next() {
		var hash string
		_ = rows.Scan(&hash)
		n++
		if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
			t.Errorf("a recovery code is stored as %q", hash)
		}
		for _, c := range codes {
			if strings.Contains(hash, strings.ReplaceAll(c, "-", "")) {
				t.Error("a recovery code is stored in clear")
			}
		}
	}
	if n != 10 {
		t.Fatalf("%d stored recovery codes, want 10", n)
	}

	full, err := f.svc.Authenticate(ctx, tokens.Session)
	if err != nil || full.State != auth.StateFull {
		t.Fatalf("after the set-up: %s, %v", full.State, err)
	}
	if _, err := f.svc.IssueTicket(ctx, full); err != nil {
		t.Fatalf("a full session gets a ticket: %v", err)
	}
	// Once active, the set-up is over.
	if _, err := f.svc.BeginTOTP(ctx, full, ""); !errors.Is(err, auth.ErrWrongState) {
		t.Fatalf("BeginTOTP on a full session: %v", err)
	}
}

// Clauses of UJ-01.S9, E5 and E9: the next sign-in needs the code; a wrong code, the same code a
// second time within its step and a code older than one step are refused.
func TestSecondFactor_codeAtSignInWithReplayGuard(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)

	// A new sign-in in the same 30 s: the code that activated the factor is used up.
	f.clock.Advance(5 * time.Second)
	second, tokens := f.identity(t, seed.Lukas)
	if second.State != auth.StateRequired {
		t.Fatalf("the next sign-in: %q, want MFA_REQUIRED", second.State)
	}
	if _, err := f.svc.IssueTicket(ctx, second); !errors.Is(err, auth.ErrSecondFactorRequired) {
		t.Fatalf("a ticket without the code: %v", err)
	}
	if err := f.svc.VerifyTOTP(ctx, second, f.code(t, lukas.secret)); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("the activation code again in its step: %v", err)
	}
	if err := f.svc.VerifyTOTP(ctx, second, "123456"); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("a wrong code: %v", err)
	}
	for _, typed := range []string{"12345", "1234567", "abcdef"} {
		if err := f.svc.VerifyTOTP(ctx, second, typed); !errors.Is(err, auth.ErrCodeInvalid) {
			t.Fatalf("%q: %v", typed, err)
		}
	}

	// The next step's code works once; replayed within the same 30 s it is refused (UJ-01.E5).
	f.clock.Advance(30 * time.Second)
	code := f.code(t, lukas.secret)
	if err := f.svc.VerifyTOTP(ctx, second, " "+code+" "); err != nil {
		t.Fatal(err)
	}
	if full, _ := f.svc.Authenticate(ctx, tokens.Session); full.State != auth.StateFull {
		t.Fatalf("after the code: %s", full.State)
	}
	third, _ := f.identity(t, seed.Lukas)
	if err := f.svc.VerifyTOTP(ctx, third, code); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("the same code replayed in its step: %v", err)
	}

	// The app's clock may be one step behind: a code of the step before counts, two steps not.
	f.clock.Advance(60 * time.Second)
	old, _ := auth.TOTPCode(lukas.secret, f.clock.Now().Add(-60*time.Second))
	if err := f.svc.VerifyTOTP(ctx, third, old); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("a code two steps old: %v", err)
	}
	behind, _ := auth.TOTPCode(lukas.secret, f.clock.Now().Add(-30*time.Second))
	if err := f.svc.VerifyTOTP(ctx, third, behind); err != nil {
		t.Fatalf("a code one step behind: %v", err)
	}
}

// Clauses of UJ-01.S10: a recovery code replaces the TOTP code once.
func TestSecondFactor_recoveryCodeWorksOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)

	first, tokens := f.identity(t, seed.Lukas)
	if err := f.svc.UseRecoveryCode(ctx, first, "ZZZZ-ZZZZ"); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("a wrong recovery code: %v", err)
	}
	if err := f.svc.UseRecoveryCode(ctx, first, "ZZZ"); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("a short recovery code: %v", err)
	}
	// Typed in lower case without the dash: the same code.
	typed := strings.ToLower(strings.ReplaceAll(lukas.codes[3], "-", ""))
	if err := f.svc.UseRecoveryCode(ctx, first, typed); err != nil {
		t.Fatal(err)
	}
	if full, _ := f.svc.Authenticate(ctx, tokens.Session); full.State != auth.StateFull {
		t.Fatalf("after the recovery code: %s", full.State)
	}
	if got := f.count(t, `SELECT count(*) FROM auth_recovery_codes WHERE used_at IS NOT NULL`); got != 1 {
		t.Fatalf("%d used codes, want 1", got)
	}

	second, _ := f.identity(t, seed.Lukas)
	if err := f.svc.UseRecoveryCode(ctx, second, lukas.codes[3]); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Fatalf("a used recovery code again: %v", err)
	}
	if err := f.svc.UseRecoveryCode(ctx, second, lukas.codes[7]); err != nil {
		t.Fatalf("another of the remaining 9: %v", err)
	}
}

// A step that does not fit the session, and an installation without field keys, are refused.
func TestSecondFactor_refusesStepsThatDoNotFit(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mirjam, _ := f.identity(t, seed.Mirjam)
	lukas, _ := f.identity(t, seed.Lukas)
	for name, err := range map[string]error{
		"verify, no factor":        f.svc.VerifyTOTP(ctx, mirjam, "123456"),
		"pending, none begun":      func() error { _, err := f.svc.PendingSetup(ctx, lukas); return err }(),
		"activate, none begun":     func() error { _, err := f.svc.ActivateTOTP(ctx, lukas, "123456", ""); return err }(),
		"verify, in set-up":        f.svc.VerifyTOTP(ctx, lukas, "123456"),
		"recovery code, in set-up": f.svc.UseRecoveryCode(ctx, lukas, "ABCD-EFGH"),
	} {
		if !errors.Is(err, auth.ErrWrongState) {
			t.Errorf("%s: %v, want ErrWrongState", name, err)
		}
	}

	// Without SCHULKERN_FIELD_KEYS no second factor can be set up or checked.
	noKeys := auth.New(auth.Options{Pool: f.pool, Clock: f.clock, Log: quiet(), Mailer: f.box, BaseURL: baseURL})
	required := lukas
	required.State = auth.StateRequired
	for name, err := range map[string]error{
		"begin":    func() error { _, err := noKeys.BeginTOTP(ctx, lukas, ""); return err }(),
		"pending":  func() error { _, err := noKeys.PendingSetup(ctx, lukas); return err }(),
		"activate": func() error { _, err := noKeys.ActivateTOTP(ctx, lukas, "123456", ""); return err }(),
		"verify":   noKeys.VerifyTOTP(ctx, required, "123456"),
	} {
		if !errors.Is(err, auth.ErrNoFieldKeys) {
			t.Errorf("%s without keys: %v", name, err)
		}
	}
}

// A secret that does not open (another key, a row copied to another account) fails closed.
func TestSecondFactor_aSecretThatDoesNotOpenFailsClosed(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	lukas := f.fullStaff(t, seed.Lukas)
	second, _ := f.identity(t, seed.Lukas)
	f.keys = fieldKeys(t) // the installation lost its key
	f.use(f.box)
	if err := f.svc.VerifyTOTP(ctx, second, f.code(t, lukas.secret)); !errors.Is(err, crypto.ErrOpen) {
		t.Fatalf("a secret sealed with another key: %v", err)
	}
	// The operator and the data protection officer learn it, once a day; the same key number means that the value does not fit.
	_ = f.svc.VerifyTOTP(ctx, second, "000000")
	var alarms string
	if err := f.pool.QueryRow(ctx, `SELECT string_agg(split_part(convert_from(payload, 'UTF8'), E'
', 1), ' ') FROM background_jobs WHERE kind = 'ops.security_alert'`).Scan(&alarms); err != nil || alarms != "CiphertextAADFailure" {
		t.Errorf("the alarms: %q, %v", alarms, err)
	}
	newer, err := crypto.ParseKeys("v7:" + strings.Repeat("7a", 32))
	if err != nil {
		t.Fatal(err)
	}
	f.keys = newer
	f.use(f.box)
	if err := f.svc.VerifyTOTP(ctx, second, "000000"); !errors.Is(err, crypto.ErrKeyUnavailable) {
		t.Errorf("a secret whose key is missing: %v", err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*)::text FROM background_jobs WHERE kind = 'ops.security_alert' AND convert_from(payload, 'UTF8') LIKE 'CiphertextKeyUnavailable%auth_totp.secret'`).Scan(&alarms); err != nil || alarms != "1" {
		t.Errorf("the alarm about the missing key: %q, %v", alarms, err)
	}
	// The alarm waits for the end of the transaction: with a single connection it would else wait for itself.
	cfg := f.pool.Config().Copy()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	f.clock.Advance(24 * time.Hour)
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	one := auth.New(auth.Options{Pool: pool, Clock: f.clock, Log: quiet(), Mailer: f.box, BaseURL: baseURL + "/", FieldKeys: newer})
	if err := one.VerifyTOTP(short, second, "000000"); !errors.Is(err, crypto.ErrKeyUnavailable) || short.Err() != nil {
		t.Errorf("with one connection: %v", err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*)::text FROM background_jobs WHERE kind = 'ops.security_alert' AND convert_from(payload, 'UTF8') LIKE 'CiphertextKeyUnavailable%'`).Scan(&alarms); err != nil || alarms != "2" {
		t.Errorf("the alarm of the next day: %q, %v", alarms, err)
	}
	// The operator gave the secret up: it stays shut, and nobody is alarmed again.
	f.clock.Advance(24 * time.Hour)
	if _, err := f.pool.Exec(ctx, `UPDATE auth_totp SET secret = '\x0000'::bytea || secret`); err != nil {
		t.Fatal(err)
	}
	if err := one.VerifyTOTP(ctx, second, "000000"); !errors.Is(err, auth.ErrCodeInvalid) {
		t.Errorf("a secret given up: %v", err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*)::text FROM background_jobs WHERE kind = 'ops.security_alert' AND convert_from(payload, 'UTF8') LIKE 'CiphertextKeyUnavailable%'`).Scan(&alarms); err != nil || alarms != "2" {
		t.Errorf("no alarm about it: %q, %v", alarms, err)
	}
}

// A second factor that the operator gave up (`schulkern rotate-keys`) has an end for everybody, and never opens an account without one: the sign-in still asks, no code fits, a
// recovery code opens the session, and only behind it a new app takes the place of the old one. A set-up that was pending simply starts again.
func TestSecondFactor_givenUpIsSetUpAnew(t *testing.T) {
	ctx := context.Background()
	for _, who := range []seed.Person{seed.Lukas, seed.Mirjam} {
		t.Run(who.Persona, func(t *testing.T) {
			f := setup(t)
			giveUp := func() {
				t.Helper()
				if _, err := f.pool.Exec(ctx, `UPDATE auth_totp SET secret = '\x0000'::bytea || secret`); err != nil {
					t.Fatal(err)
				}
			}
			activate := func(id auth.Identity, before auth.Setup) (string, []string) {
				t.Helper()
				setup, err := f.svc.BeginTOTP(ctx, id, "")
				if err != nil || setup.Secret == before.Secret {
					t.Fatalf("a new secret: %v", err)
				}
				codes, err := f.svc.ActivateTOTP(ctx, id, f.code(t, setup.Secret), "")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.runner.RunDue(ctx); err != nil { // the mail about the new factor
					t.Fatal(err)
				}
				return setup.Secret, codes
			}
			// Pending.
			id, _ := f.identity(t, who)
			pending, err := f.svc.BeginTOTP(ctx, id, "")
			if err != nil {
				t.Fatal(err)
			}
			giveUp()
			secret, codes := activate(id, pending)
			// Active.
			giveUp()
			next, tokens := f.identity(t, who)
			if next.State != auth.StateRequired || next.HasTOTP {
				t.Fatalf("the next sign-in: %s, app %t", next.State, next.HasTOTP)
			}
			if err := f.svc.VerifyTOTP(ctx, next, f.code(t, secret)); !errors.Is(err, auth.ErrCodeInvalid) {
				t.Errorf("the code of the lost secret: %v", err)
			}
			if _, err := f.svc.BeginTOTP(ctx, next, ""); !errors.Is(err, auth.ErrWrongState) {
				t.Errorf("a new app without the recovery code: %v", err)
			}
			if err := f.svc.UseRecoveryCode(ctx, next, codes[0]); err != nil {
				t.Fatal(err)
			}
			full, err := f.svc.Authenticate(ctx, tokens.Session)
			if err != nil || full.State != auth.StateFull {
				t.Fatalf("after the recovery code: %s, %v", full.State, err)
			}
			if _, has, err := f.svc.Sessions(ctx, full.UserID, full.SessionID); err != nil || has {
				t.Errorf("the account page says that the app is there: %t, %v", has, err)
			}
			// She opens the set-up and goes away: the lost factor is owed as before, so whoever holds her mailbox gets no further and sets up no app of his own.
			begun, err := f.svc.BeginTOTP(ctx, full, "")
			if err != nil {
				t.Fatal(err)
			}
			if again, err := f.svc.BeginTOTP(ctx, full, ""); err != nil || again.Secret != begun.Secret {
				t.Errorf("the page loaded again shows another secret: %v", err)
			}
			other, _ := f.identity(t, who)
			if other.State != auth.StateRequired || !other.HasFactor || other.HasTOTP {
				t.Errorf("another sign-in after the set-up was left: %s, factor %t, app %t", other.State, other.HasFactor, other.HasTOTP)
			}
			if _, err := f.svc.BeginTOTP(ctx, other, ""); !errors.Is(err, auth.ErrWrongState) {
				t.Errorf("another session sets up an app: %v", err)
			}
			if _, err := f.svc.PendingSetup(ctx, other); !errors.Is(err, auth.ErrWrongState) {
				t.Errorf("another session sees the new secret: %v", err)
			}
			if err := f.svc.VerifyTOTP(ctx, other, f.code(t, begun.Secret)); !errors.Is(err, auth.ErrCodeInvalid) {
				t.Errorf("a code of the app that is not active yet: %v", err)
			}
			// The new secret beside it is lost too: the set-up shows a third one.
			if _, err := f.pool.Exec(ctx, `UPDATE auth_totp SET next_secret = '\x0000'::bytea || next_secret`); err != nil {
				t.Fatal(err)
			}
			secret, _ = activate(full, begun)
			f.clock.Advance(time.Minute)
			last, _ := f.identity(t, who)
			if err := f.svc.VerifyTOTP(ctx, last, f.code(t, secret)); err != nil {
				t.Errorf("the code of the new app: %v", err)
			}
		})
	}
}

// RFC 6238 appendix B, SHA-1, truncated to 6 digits.
func TestTOTPCode_rfc6238Vectors(t *testing.T) {
	// The ASCII key "12345678901234567890" of the RFC, in Base32 as an app takes it.
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got, err := auth.TOTPCode(secret, time.Unix(unix, 0)); err != nil || got != want {
			t.Errorf("T=%d: %s, %v; want %s", unix, got, err, want)
		}
	}
	if _, err := auth.TOTPCode("not base32!", time.Unix(59, 0)); err == nil {
		t.Error("a secret that is not Base32 must fail")
	}
}
