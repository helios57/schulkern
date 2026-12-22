package main

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The operator changes the field key while the school works: a teacher signs in with her second factor before, during and after it, the values of a feature that is
// switched off are rotated too, a second run changes nothing, and the old key can go. An output names no person and no key.
//
// @UJ-12.S5
func TestRotateKeys_whileTheSchoolWorks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bin := build(t)
	pool := testfx.NewPool(t)
	mine := tag(t)
	retag(t, pool, mine)
	const ahv = "7561234567897"
	oldSpec, newSpec, other := fieldKeys, "v2:"+strings.Repeat("5e", 32), "v2:"+strings.Repeat("7a", 32)
	open := func(spec string) *crypto.Keys {
		t.Helper()
		k, err := crypto.ParseKeys(spec)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	one := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	// Nora's note and Leo's AHV number, sealed with v1; the feature health is off.
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return seed.WriteHealth(ctx, tx, open(oldSpec), nil, testfx.FixtureStart()) }); err != nil {
		t.Fatal(err)
	}
	leo := one(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	number, err := open(oldSpec).Seal([]byte(ahv), crypto.AAD(leo, "ahv_number"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE students SET ahv_number_sealed = $2 WHERE student_id = $1::uuid`, leo, number); err != nil {
		t.Fatal(err)
	}

	env := devEnv(t, dsn(t, pool), tagged("betrieb@demo.schulkern.test", mine))
	s := runServer(t, bin, env)
	lukas := tagged(seed.Lukas.Email, mine)
	if _, err := pool.Exec(ctx, `DELETE FROM auth_totp WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, lukas); err != nil {
		t.Fatal(err)
	}
	secret := s.client.SetUpSecondFactor(s.client.SignIn(lukas))
	full := func(s *server) {
		t.Helper()
		cookies := s.client.SignIn(lukas)
		// The three sign-ins of the test may fall into one half minute, whose code counts once.
		if _, err := pool.Exec(ctx, `UPDATE auth_totp SET last_used_totp_step = 0`); err != nil {
			t.Fatal(err)
		}
		code, err := auth.TOTPCode(secret, s.client.Clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		res := s.client.Post("/auth/totp/verify", `{"code":"`+code+`"}`, cookies)
		res.Body.Close()
		if state := s.client.SessionState(cookies); state != "FULL" {
			t.Fatalf("Lukas signs in to %q", state)
		}
	}
	versions := func() string {
		return one(`SELECT string_agg(DISTINCT encode(substr(v, 1, 2), 'hex'), ' ') FROM (SELECT secret FROM auth_totp UNION ALL SELECT ahv_number_sealed FROM students
			UNION ALL SELECT emergency_hint_sealed FROM student_health_profiles UNION ALL SELECT parents_note_sealed FROM student_health_profiles) AS x (v) WHERE v IS NOT NULL`)
	}
	if got := versions(); got != "0001" {
		t.Fatalf("the versions before: %s", got)
	}

	// A backup from before: its values need v1.
	old := schulkern(t, bin, env, "backup", "--tag", "old")
	if old.code != 0 {
		t.Fatalf("the backup before: %d\n%s", old.code, old.output())
	}

	// The likely mistakes change nothing and say what to do. The server still runs with v1 alone, so what it saved after the job would be lost with v1.
	job := map[string]string{"SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"]}
	var refused []result
	refuse := func(name, spec, want string) {
		t.Helper()
		before := versions()
		job["SCHULKERN_FIELD_KEYS"] = spec
		r := schulkern(t, bin, job, "rotate-keys")
		if refused = append(refused, r); r.code != 1 || !strings.Contains(r.stderr, want) || !strings.Contains(r.stderr, "nothing was changed") || versions() != before {
			t.Fatalf("%s: %d, versions %s\n%s", name, r.code, versions(), r.output())
		}
	}
	refuse("before the server knows v2", newSpec+","+oldSpec, "the running server does not know v2: it started with v1; start the server with exactly these keys first")
	refuse("the new key behind the old one", oldSpec+","+newSpec, "SCHULKERN_FIELD_KEYS starts with v1 and holds v2 behind it")

	// The new key first, a new start, then the job while the installation runs.
	s.stop()
	env["SCHULKERN_FIELD_KEYS"] = newSpec + "," + oldSpec
	s = runServer(t, bin, env)
	full(s)
	refuse("another v2 than the server's", other+","+oldSpec, "the running server has another key as v2")
	job["SCHULKERN_FIELD_KEYS"] = env["SCHULKERN_FIELD_KEYS"]
	first := schulkern(t, bin, job, "rotate-keys")
	for _, line := range []string{"students.ahv_number_sealed: 1 re-encrypted with v2, 0 were already.", "student_health_profiles.parents_note_sealed: 1 re-encrypted with v2, 0 were already.",
		"every value is sealed with v2; the older keys can be removed from SCHULKERN_FIELD_KEYS; keep them offline as long as a backup from before is kept."} {
		if first.code != 0 || !strings.Contains(first.stdout, "schulkern rotate-keys: "+line+"\n") {
			t.Fatalf("the run lacks %q: %d\n%s", line, first.code, first.output())
		}
	}
	if got := versions(); got != "0002" {
		t.Fatalf("the versions after: %s", got)
	}
	full(s)
	content := `SELECT md5(string_agg(x::text, ',' ORDER BY x::text)) FROM (SELECT secret FROM auth_totp UNION ALL SELECT ahv_number_sealed FROM students UNION ALL SELECT parents_note_sealed FROM student_health_profiles) x`
	before := one(content)
	again := schulkern(t, bin, job, "rotate-keys")
	if again.code != 0 || strings.Contains(again.stdout, ": 1 re-encrypted") || one(content) != before {
		t.Fatalf("the second run changed something: %d\n%s", again.code, again.output())
	}

	// The secret is generated again under the number that is in use, and the server starts with it: the values that look done do not open, so the job does not say that
	// v1 can go.
	s.stop()
	env["SCHULKERN_FIELD_KEYS"] = other + "," + oldSpec
	s = runServer(t, bin, env)
	refuse("v2 generated again", env["SCHULKERN_FIELD_KEYS"], "the key given as v2 is not the one that sealed")

	// v1 is gone: the second factor, the number and the note still open, each in its own row.
	s.stop()
	env["SCHULKERN_FIELD_KEYS"] = newSpec
	s = runServer(t, bin, env)
	full(s)
	for what, x := range map[string]struct{ sql, field, want string }{
		"the AHV number": {`SELECT student_id::text, ahv_number_sealed FROM students WHERE ahv_number_sealed IS NOT NULL`, "ahv_number", ahv},
		"Nora's note":    {`SELECT student_id::text, parents_note_sealed FROM student_health_profiles`, "parents_note", seed.Health.NoraNote},
	} {
		var id string
		var held []byte
		if err := pool.QueryRow(ctx, x.sql).Scan(&id, &held); err != nil {
			t.Fatal(err)
		}
		if plain, err := open(newSpec).Open(held, crypto.AAD(id, x.field)); err != nil || string(plain) != x.want {
			t.Errorf("%s with v2 alone: %q, %v", what, plain, err)
		}
	}
	for name, bad := range map[string]map[string]string{
		"no keys": {"SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"]}, "a wrong key": {"SCHULKERN_DB_URL": env["SCHULKERN_DB_URL"], "SCHULKERN_FIELD_KEYS": "v2:12"},
		"no database": {"SCHULKERN_FIELD_KEYS": newSpec},
	} {
		if r := schulkern(t, bin, bad, "rotate-keys"); r.code != 1 || !strings.Contains(r.stderr, "rotate-keys: SCHULKERN_") {
			t.Errorf("%s: %d\n%s", name, r.code, r.output())
		}
	}
	// The backup from before needs v1, which the server does not have any more: the operator learns it before she drops the database. One from now is fine.
	env["SCHULKERN_BOOTSTRAP_DB_URL"] = dsn(t, pool)
	name := strings.TrimSuffix(strings.Fields(strings.TrimPrefix(old.stdout, "schulkern backup: "))[0], ":")
	lacks := schulkern(t, bin, env, "restore", "--by", "Reto Keller", "--backup", name, "--check")
	if lacks.code != 1 || !strings.Contains(lacks.stderr, name+" needs the field key v1, which the running server does not have") {
		t.Fatalf("asking for a backup with v1: %d\n%s", lacks.code, lacks.output())
	}
	if r := schulkern(t, bin, env, "backup", "--tag", "today"); r.code != 0 {
		t.Fatalf("the backup after: %d\n%s", r.code, r.output())
	}
	has := schulkern(t, bin, env, "restore", "--by", "Reto Keller", "--check")
	if has.code != 0 || !strings.Contains(has.stdout, "can be restored; nothing was changed.") || !strings.Contains(has.stdout, "its values are sealed with v2:") {
		t.Fatalf("asking for the backup of today: %d\n%s", has.code, has.output())
	}
	stopped := s.stop()
	all := append([]result{old, first, again, lacks, has, stopped}, refused...)
	noPersonalData(t, all...)
	for _, r := range all {
		for _, key := range []string{strings.Repeat("3c", 32), strings.Repeat("5e", 32), strings.Repeat("7a", 32), ahv, seed.Health.NoraNote} {
			if strings.Contains(r.output(), key) {
				t.Fatal("an output shows a key or a value")
			}
		}
	}
}
