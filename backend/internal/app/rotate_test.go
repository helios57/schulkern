package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func fieldKeys(t *testing.T, spec string) *crypto.Keys {
	t.Helper()
	k, err := crypto.ParseKeys(spec)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The end of a damaged value and of a key that is gone for good, as the operator reads it (OPERATIONS-AND-DEPLOYMENT §5.5): the run says what was given up and where, claims nothing about
// it that is not true, and the next runs go on, without the old key too.
func TestRotateKeysCommand_givesUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(testfx.FixtureStart())
	v1, v2, v3 := "v1:"+strings.Repeat("3c", 32), "v2:"+strings.Repeat("5e", 32), "v3:"+strings.Repeat("7a", 32)
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return seed.WriteHealth(ctx, tx, fieldKeys(t, v1), fieldKeys(t, v1), fake.Now())
	}); err != nil {
		t.Fatal(err)
	}
	// Nora's note stands in Leo's row.
	if _, err := pool.Exec(ctx, `UPDATE student_health_profiles SET parents_note_sealed = (SELECT parents_note_sealed FROM student_health_profiles WHERE emergency_hint_sealed IS NULL) WHERE emergency_hint_sealed IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	// A second factor that was given up earlier, and the new one beside it that waits for its first code.
	lukas := ""
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, seed.Lukas.Email).Scan(&lukas); err != nil {
		t.Fatal(err)
	}
	next, err := fieldKeys(t, v1).Seal([]byte("a new secret"), crypto.AAD(lukas, "totp_secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO auth_totp (user_id, secret, next_secret, created_at, confirmed_at) VALUES ($1::uuid, $2, $3, $4, $4)`, lukas, crypto.GiveUp(next), next, fake.Now()); err != nil {
		t.Fatal(err)
	}
	run := func(spec string, args ...string) (string, error) {
		t.Helper()
		if err := recordKeys(ctx, pool, fake.Now(), fieldKeys(t, spec)); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := RotateKeysCommand(ctx, func(k string) string {
			return map[string]string{"SCHULKERN_DB_URL": superDSN(pool), "SCHULKERN_FIELD_KEYS": spec}[k]
		}, fake, args, &out)
		return out.String(), err
	}
	const note = "student_health_profiles.parents_note_sealed"
	if out, err := run(v2 + "," + v1); err == nil || out != "" || !strings.Contains(err.Error(), "1 of "+note) {
		t.Fatalf("a damaged value: %q, %v", out, err)
	}
	for _, tc := range []struct {
		name, spec string
		args       []string
		up, last   string
	}{
		{"given up", v2 + "," + v1, []string{"--leave-damaged"}, "1 of auth_totp.secret, 1 of " + note, "auth_totp.next_secret: 1 re-encrypted with v2"},
		{"again", v2 + "," + v1, nil, "1 of auth_totp.secret, 1 of " + note, "every other value is sealed with v2"},
		{"without v1", v2, nil, "1 of auth_totp.secret, 1 of " + note, "every other value is sealed with v2"},
		{"v2 is lost", v3, []string{"--lost", "v2"}, "1 of auth_totp.next_secret, 1 of auth_totp.secret, 1 of student_health_profiles.emergency_hint_sealed, 2 of " + note, "every other value is sealed with v3"},
	} {
		out, err := run(tc.spec, tc.args...)
		if err != nil || !strings.Contains(out, "given up, to be entered anew: "+tc.up+" (which ones: ") || !strings.Contains(out, tc.last) || strings.Contains(out, ": every value") {
			t.Errorf("%s: %v\n%s", tc.name, err, out)
		}
	}
	for _, args := range [][]string{{"--lost"}, {"--lost", "2"}, {"--lost", "v0"}, {"--lost", "vx"}, {"--damaged"}} {
		if _, err := run(v3, args...); err == nil || err.Error() != RotateKeysUsage {
			t.Errorf("%v: %v", args, err)
		}
	}
	// The query of the operator's page finds the rows.
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM student_health_profiles WHERE substr(parents_note_sealed, 1, 2) = '\x0000'`).Scan(&rows); err != nil || rows != 2 {
		t.Errorf("%d rows, %v", rows, err)
	}
}

// The signing key of the pushes is sealed too: after a rotation, with the old key gone, it still opens, and it is the pair the browsers subscribed
// with.
func TestRotateKeys_thePushesGoOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	before, after := "v1:"+strings.Repeat("3c", 32), "v2:"+strings.Repeat("5e", 32)
	service := func(spec string) *push.Service {
		return push.New(push.Options{Pool: pool, Clock: clk, Log: slog.New(slog.DiscardHandler), Keys: fieldKeys(t, spec), BaseURL: "https://schule.example.ch"})
	}
	var device push.Device
	if err := pool.QueryRow(ctx, `INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
		SELECT user_id, 'a', $1, 'b', $1, 1, 'MAGIC_LINK', $1, $1 FROM users WHERE email = 'mirjam@example.ch' RETURNING user_id::text, session_id::text`, clk.Now()).Scan(&device.UserID, &device.SessionID); err != nil {
		t.Fatal(err)
	}
	pair, err := service(before).State(ctx, device)
	if err != nil || len(pair.Public) != 65 {
		t.Fatal(pair, err)
	}
	both := after + "," + before
	if err := recordKeys(ctx, pool, clk.Now(), fieldKeys(t, both)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RotateKeysCommand(ctx, func(k string) string {
		return map[string]string{"SCHULKERN_DB_URL": superDSN(pool), "SCHULKERN_FIELD_KEYS": both}[k]
	}, clk, nil, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	// State opens the key before it answers, as every push does.
	if same, err := service(after).State(ctx, device); err != nil || !bytes.Equal(same.Public, pair.Public) {
		t.Errorf("with the new key alone: %v\n%s", err, out.String())
	}

	// Every field key is lost: the operator gives the signing key up, and the pushes have a new one.
	third := "v3:" + strings.Repeat("7a", 32)
	if err := recordKeys(ctx, pool, clk.Now(), fieldKeys(t, third)); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := RotateKeysCommand(ctx, func(k string) string {
		return map[string]string{"SCHULKERN_DB_URL": superDSN(pool), "SCHULKERN_FIELD_KEYS": third}[k]
	}, clk, []string{"--lost", "v2"}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if anew, err := service(third).State(ctx, device); err != nil || len(anew.Public) != 65 || bytes.Equal(anew.Public, pair.Public) {
		t.Errorf("after the key was given up: %v\n%s", err, out.String())
	}
}

// Two servers that start at the same moment: the record is one of theirs, whole.
func TestRecordKeys_atTheSameMoment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	keys := fieldKeys(t, "v2:"+strings.Repeat("5e", 32)+",v1:"+strings.Repeat("3c", 32))
	errs := make([]error, 8)
	var all sync.WaitGroup
	for i := range errs {
		all.Go(func() { errs[i] = recordKeys(ctx, pool, testfx.FixtureStart(), keys) })
	}
	all.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if got, err := runningKeys(ctx, pool); err != nil || sameKeys(keys.IDs(), got) != "" || len(got) != 2 {
		t.Errorf("%v, %v", got, err)
	}
}

// A backup from before the manifest named its keys says that they are unknown; one without a sealed value needs none.
func TestKeyNote(t *testing.T) {
	t.Parallel()
	for want, m := range map[string]*Manifest{
		"its keys are unknown": {}, "": {FieldKeys: []crypto.KeyID{}}, "are sealed with v1:": {FieldKeys: []crypto.KeyID{{Version: 1}}},
	} {
		if got := m.keyNote(); !strings.Contains(got, want) || (want == "") != (got == "") {
			t.Errorf("%+v: %q", m.FieldKeys, got)
		}
	}
}

// The withdrawal of a health consent while the feature is off: by the ID of the school's list, and no output names anybody.
func TestWithdrawConsentCommand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	run := func(features string, args ...string) (string, error) {
		var out bytes.Buffer
		err := WithdrawConsentCommand(ctx, func(k string) string {
			return map[string]string{"SCHULKERN_DB_URL": superDSN(pool), "SCHULKERN_FEATURES": features}[k]
		}, clocktest.NewFakeClock(testfx.FixtureStart()), args, &out)
		return out.String(), err
	}
	leo, ben := seed.PupilNamed("Leo", "Keller").ExternalID, seed.PupilNamed("Ben", "Kaufmann").ExternalID
	for _, tc := range []struct {
		features string
		args     []string
		want     string
	}{
		{"meals", nil, WithdrawConsentUsage},
		{"meals", []string{"--student", leo}, WithdrawConsentUsage},
		{"meals, health", []string{"--student", leo, "--by", "Reto Keller"}, "the family withdraws the consent on its page"},
		{"meals", []string{"--student", "S-0", "--by", "Reto Keller"}, "not exactly one student has this ID"},
		{"meals", []string{"--student", seed.PupilNamed("Norah", "Keller").ExternalID, "--by", "Reto Keller"}, "no consent stands for this student"},
	} {
		if out, err := run(tc.features, tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) || out != "" {
			t.Errorf("%v: %q, %v", tc.args, out, err)
		}
	}
	// Ben was entered by hand: he has no ID in the school's list.
	var byHand string
	if err := pool.QueryRow(ctx, `UPDATE students SET external_id = NULL, external_source = NULL, external_synced_at = NULL WHERE external_id = $1 RETURNING student_id::text`, ben).Scan(&byHand); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		student, way string
		flag         bool
	}{{leo, "found by the ID in the school's list;", true}, {strings.ToUpper(byHand), "found by the ID in the address of her page;", false}} {
		student, flag := tc.student, tc.flag
		out, err := run("meals", "--student", student, "--by", "Reto Keller")
		if err != nil || !strings.Contains(out, tc.way) || strings.Contains(out, "life-threatening") != flag || strings.Contains(out, "Keller") || strings.Contains(out, student) {
			t.Errorf("%s: %q, %v", student, out, err)
		}
	}
	var left string
	if err := pool.QueryRow(ctx, `SELECT concat_ws(' ', (SELECT count(*) FROM student_diet_tags), (SELECT count(*) FROM consents WHERE revoked_at IS NULL), (SELECT count(*) FROM vital_interest_flags),
		(SELECT string_agg(DISTINCT reason, ',') FROM audit.entries WHERE purpose = 'CONSENT_REVOKED_FOR'))`).Scan(&left); err != nil || left != "0 0 1 Reto Keller" {
		t.Errorf("what is left: %q, %v", left, err)
	}
	for _, url := range []string{"", "postgres://%zz", "postgres://nobody@127.0.0.1:1/none"} {
		err := WithdrawConsentCommand(ctx, func(k string) string { return map[string]string{"SCHULKERN_DB_URL": url}[k] }, clocktest.NewFakeClock(testfx.FixtureStart()), []string{"--student", leo, "--by", "x"}, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "SCHULKERN_DB_URL") {
			t.Errorf("%q: %v", url, err)
		}
	}
}

// Every bytea column of the database is either declared as sealed, so `schulkern rotate-keys` finds it, or named here with what it holds. A new
// sealed column that nobody declares would stay under the old key and be lost with it.
func TestSealedColumns_noneIsForgotten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	sealed := map[string]bool{}
	for _, c := range SealedColumns() {
		sealed[c.Name()] = true
		// The ID stands in the AAD: it is the one uuid that names the row, with the field where the row holds its name.
		var unique bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = $1::regclass AND i.indisunique AND i.indpred IS NULL
			AND (SELECT array_agg(a.attname::text ORDER BY a.attname) FROM pg_attribute a WHERE a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey)) =
			    (SELECT array_agg(x ORDER BY x) FROM unnest(ARRAY[$2, NULLIF($3, '')]) AS x WHERE x IS NOT NULL))`, c.Table, c.ID, c.FieldColumn).Scan(&unique); err != nil || !unique {
			t.Errorf("%s: %s names no row alone (%v)", c.Name(), c.ID, err)
		}
	}
	// Each one by table and column: a sealed column of a usual name in another table must not pass.
	plain := map[string]bool{}
	for _, names := range []string{
		// Protobuf messages
		`announcement_changes.payload auth_sessions.demo_appearance background_jobs.payload comm_sendings.params device_pairings.appearance domain_events.payload module_completions.goal_ratings module_completions.upgrades notifications.payload
		 override_requests.payload plan_reflections.payload processed_commands.response reflection_catalogs.payload school_settings.theme self_reflections.payload
		 survey_settings.payload surveys.form sync_runs.report users.appearance year_part_told.state year_report_versions.content`,
		// hashes
		`access_log_checks.last_hash api_keys.key_hash auth_email_tokens.token_hash auth_oauth_states.browser_hash auth_oauth_states.state_hash auth_passkey_ceremonies.token_hash auth_sessions.refresh_hash
		 auth_sessions.session_hash auth_ws_tickets.ticket_hash backup_runs.log_hash device_codes.code_hash device_codes.refresh_hash
		 device_pairings.refresh_hash device_pairings.session_hash device_tickets.ticket_hash emergency_list_prints.content ical_feeds.token_hash invitations.token_hash year_student_choices.seen`,
		// passkeys: the public half, which opens nothing, and the challenge of a ceremony, which lives for minutes
		`auth_passkey_ceremonies.session_data auth_passkeys.credential_id auth_passkeys.public_key`,
		// pushes: the public half of the signing key, and what the browser of a device hands out, which only encrypts to it
		`push_keys.public_key push_subscriptions.auth push_subscriptions.p256dh`,
		// images
		`school_settings.logo`,
	} {
		for _, name := range strings.Fields(names) {
			plain[name] = true
		}
	}
	rows, err := pool.Query(ctx, `SELECT table_name || '.' || column_name FROM information_schema.columns WHERE table_schema = 'public' AND data_type = 'bytea' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if sealed[name] {
			found++
		} else if !plain[name] {
			t.Errorf("%s is a new bytea column: declare it as sealed where it is written (feature.Feature.Sealed) or name here what it holds", name)
		}
	}
	if found != len(sealed) {
		t.Errorf("%d of %d declared columns exist", found, len(sealed))
	}
}
