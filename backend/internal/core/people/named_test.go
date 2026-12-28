package people_test

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The one place that keeps a child from whoever a pickup restriction names (REQ-CUST-SAFE-012, UJ-10.E50): the guard before every RPC and the
// connection of her reads. The walk of cmd/schulkern-e2e asks every RPC there is; here are the rules themselves.

// kept is the site's database as the installation opens it, with the keeper in front, on so many connections.
func (s *site) kept(conns int32, hooks *people.Hooks) (*people.Keeper, *pgxpool.Pool) {
	s.t.Helper()
	keeper := people.NewKeeper(s.clock, slog.New(slog.DiscardHandler), hooks)
	cfg := s.pool.Config()
	cfg.PrepareConn, cfg.MaxConns = keeper.PrepareConn, conns
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(pool.Close)
	return keeper, pool
}

func TestNamedGuard(t *testing.T) {
	s := newSite(t)
	mael, elin := s.student("Mael", "Wyss"), s.student("Elin", "Bucher")
	reto, retoUser := s.guardian("reto@example.ch")
	sandra, sandraUser := s.guardian("sandra@example.ch")
	hooks := &people.Hooks{}
	s.exec(`CREATE TABLE groups (group_id uuid PRIMARY KEY, members uuid[] NOT NULL)`)
	s.exec(`INSERT INTO groups VALUES ($1::uuid, ARRAY[$2, $3]::uuid[]), ($4::uuid, ARRAY[$3]::uuid[])`, key(900), mael, elin, key(901))
	hooks.AddHidden(people.Hidden{Table: "groups", View: `{t}.members <@ {students}`, Record: `{t}.members && {students}`})
	keeper, pool := s.kept(2, hooks)
	guard := keeper.Guard(pool)
	const (
		person = "/schulkern.core.v1.MasterDataService/GetPerson"
		link   = "/schulkern.core.v1.MasterDataService/LinkGuardian"
		chores = "/schulkern.core.v1.ChoreService/GetClassChores"
	)
	ask := func(roles authz.Role, method string, req any) error {
		_, err := guard(s.asRoles(retoUser, roles), method, req)
		return err
	}
	for _, id := range []string{mael, sandra, sandraUser} {
		if err := ask(authz.RoleSchoolAdmin, person, &corev1.GetPersonRequest{Id: id}); err != nil {
			t.Fatalf("before the restriction: %v", err)
		}
	}
	restriction, err := s.restricts(1, mael, reto, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A guardian whose account no other table knows yet: her ID alone says who she is.
	newer := s.id(`WITH u AS (INSERT INTO users (email, first_name, last_name, preferred_locale, roles, status, created_at, updated_at) SELECT 'neu@example.ch', 'Ana', 'Wyss', 'de-CH', roles, 'INVITED', $3, $3 FROM users WHERE user_id = $1::uuid RETURNING user_id),
		g AS (INSERT INTO guardians (user_id, created_at, updated_at) SELECT user_id, $3, $3 FROM u RETURNING guardian_id),
		l AS (INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
			SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-17,)' FROM g)
		SELECT user_id::text FROM u`, sandraUser, mael, s.clock.Now())
	for _, c := range []struct {
		what   string
		roles  authz.Role
		method string
		req    any
		closed bool
	}{
		{"the child", authz.RoleSchoolAdmin, person, &corev1.GetPersonRequest{Id: mael}, true},
		{"the account of the other guardian in upper case", authz.RoleSchoolAdmin, person, &corev1.GetPersonRequest{Id: strings.ToUpper(newer)}, true},
		{"the child, as her guardian", authz.RoleGuardian, person, &corev1.GetPersonRequest{Id: mael}, true},
		{"the other guardian", authz.RoleSecretary, person, &corev1.GetPersonRequest{Id: sandra}, true},
		{"the account of the other guardian", authz.RoleSecretary, person, &corev1.GetPersonRequest{Id: sandraUser}, true},
		{"himself", authz.RoleSecretary, person, &corev1.GetPersonRequest{Id: reto}, false},
		{"another child", authz.RoleSecretary, person, &corev1.GetPersonRequest{Id: elin}, false},
		{"the restriction", authz.RoleSchoolAdmin, person, &corev1.EndPickupRestrictionRequest{RestrictionId: restriction}, true},
		{"a command about a group with her", authz.RoleSchoolAdmin, link, &corev1.GetPersonRequest{Id: key(900)}, true},
		{"a read of the group with her", authz.RoleSchoolAdmin, person, &corev1.GetPersonRequest{Id: key(900)}, false},
		{"another group", authz.RoleSchoolAdmin, link, &corev1.GetPersonRequest{Id: key(901)}, false},
		{"the child among others", authz.RoleSecretary, link, &corev1.InvitePeopleRequest{Ids: []string{elin, mael}}, true},
		{"the key alone", authz.RoleSecretary, link, &corev1.LinkGuardianRequest{IdempotencyKey: mael, StudentId: elin}, false},
		{"what a guardian still reads", authz.RoleGuardian, chores, &corev1.GetPersonRequest{Id: mael}, false},
		{"the same as staff", authz.RoleTeacher, chores, &corev1.GetPersonRequest{Id: mael}, true},
	} {
		err := ask(c.roles, c.method, c.req)
		if c.closed {
			s.want(c.what, err, codes.PermissionDenied, "student")
		} else if err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	// Sandra and somebody without a session are asked nothing.
	if _, err := guard(s.asRoles(sandraUser, authz.RoleSchoolAdmin), person, &corev1.GetPersonRequest{Id: mael}); err != nil {
		t.Errorf("Sandra: %v", err)
	}
	if _, err := guard(context.Background(), person, &corev1.GetPersonRequest{Id: mael}); err != nil {
		t.Errorf("without a session: %v", err)
	}
	if _, err := guard(session.WithPrincipal(context.Background(), session.Principal{UserID: retoUser, SessionID: "s", Device: "d", Roles: authz.RoleCareStaff}), person,
		&corev1.GetPersonRequest{Id: mael}); err != nil {
		t.Errorf("a shared tablet: %v", err)
	}
	// Whoever works at the school too does what is open to a guardian as a guardian alone; the notices judge for themselves.
	for method, want := range map[string]authz.Role{chores: authz.RoleGuardian, "/schulkern.account.v1.AccountService/ListNotifications": authz.RoleGuardian | authz.RoleTeacher} {
		ctx, err := guard(s.asRoles(retoUser, authz.RoleGuardian|authz.RoleTeacher), method, &corev1.GetPersonRequest{Id: mael})
		p, _ := session.PrincipalFrom(ctx)
		if err != nil || p.Roles != want {
			t.Errorf("%s runs with the roles %d, want %d: %v", method, p.Roles, want, err)
		}
	}
	// A question the database does not answer is a refusal, never an open door; so is a request that is none.
	if _, err := guard(s.asRoles(retoUser, authz.RoleSecretary), person, "x"); code(err) != codes.Internal {
		t.Errorf("no message: %v", err)
	}
	pool.Close()
	if err := ask(authz.RoleSecretary, person, &corev1.GetPersonRequest{Id: elin}); code(err) != codes.Internal {
		t.Errorf("without a database: %v", err)
	}
	if _, err := keeper.Reading(context.Background(), pool, session.Principal{UserID: retoUser, Roles: authz.RoleSecretary}); err == nil {
		t.Error("a file without a database")
	}
}

// A command that began before the restriction and waited for it: before it is kept the runner asks again and refuses it as the guard would have.
func TestAskAgain(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	keeper, pool := s.kept(4, nil)
	guard := keeper.Guard(pool)
	const link, person = "/schulkern.core.v1.MasterDataService/LinkGuardian", "/schulkern.core.v1.MasterDataService/GetPerson"
	req := &corev1.GetPersonRequest{Id: mael}
	command, err := guard(s.asRoles(retoUser, authz.RoleSecretary), link, req)
	if err != nil {
		t.Fatal(err)
	}
	read, err := guard(s.asRoles(retoUser, authz.RoleSecretary), person, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := people.AskAgain(command, pool); err != nil {
		t.Errorf("without a restriction: %v", err)
	}
	if _, err := s.restricts(1, mael, reto, func(r *corev1.SavePickupRestrictionRequest) { r.ValidFrom = ymd(2027, 3, 1) }); err != nil {
		t.Fatal(err)
	}
	s.want("the command", people.AskAgain(command, pool), codes.PermissionDenied, "student")
	if err := people.AskAgain(read, pool); err != nil {
		t.Errorf("a read: %v", err)
	}
	gone, cancel := context.WithCancel(command)
	cancel()
	if people.AskAgain(gone, pool) == nil {
		t.Error("without a database the command is kept")
	}
}

// A read of the named person runs in a school without the child, and the connection never serves anybody else.
func TestPrepareConn(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	sandra, sandraUser := s.guardian("sandra@example.ch")
	keeper, pool := s.kept(1, nil)
	guard := keeper.Guard(pool)
	read := func(user string, roles authz.Role, method string) context.Context {
		t.Helper()
		ctx, err := guard(s.asRoles(user, roles), method, &corev1.ListPeopleRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	counts := func(ctx context.Context) (n [6]int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM students WHERE student_id = $1::uuid), (SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid),
			       (SELECT count(*) FROM guardians WHERE guardian_id = $2::uuid), (SELECT count(*) FROM users WHERE user_id = $3::uuid AND first_name <> '' AND last_name <> '' AND email <> ''),
			       (SELECT count(*) FROM admin_audit_log WHERE $1::uuid IN (subject_id, related_id)), (SELECT count(*) FROM pickup_restrictions)`, mael, sandra, sandraUser).
			Scan(&n[0], &n[1], &n[2], &n[3], &n[4], &n[5]); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const list = "/schulkern.core.v1.MasterDataService/ListPeople"
	if n := counts(read(retoUser, authz.RoleSecretary, list)); n != [6]int{1, 1, 1, 1, 0, 0} {
		t.Fatalf("before: %v", n)
	}
	if _, err := s.restricts(1, mael, reto, nil); err != nil {
		t.Fatal(err)
	}
	named := read(retoUser, authz.RoleSecretary, list)
	// The statement was prepared on this very connection when the child was still there.
	if n := counts(named); n != [6]int{} {
		t.Errorf("the named person finds %v", n)
	}
	if n := counts(named); n != [6]int{} {
		t.Errorf("the second time: %v", n)
	}
	// The functions of the database read the same school.
	var level *string
	if err := pool.QueryRow(named, `SELECT student_level_id($1::uuid, $2::date, $2::date)::text`, mael, s.clock.Now().Format(time.DateOnly)).Scan(&level); err != nil {
		t.Error(err)
	}
	for _, c := range []struct {
		what   string
		user   string
		roles  authz.Role
		method string
	}{
		{"Sandra", sandraUser, authz.RoleSecretary, list},
		{"a command of his", retoUser, authz.RoleSecretary, "/schulkern.core.v1.MasterDataService/InvitePeople"},
		{"what he reads as a guardian", retoUser, authz.RoleGuardian, "/schulkern.core.v1.FamilyService/ListMyChildren"},
	} {
		if n := counts(read(c.user, c.roles, c.method)); n != [6]int{1, 1, 1, 1, 1, 1} {
			t.Errorf("%s: %v", c.what, n)
		}
	}
	if n := counts(context.Background()); n != [6]int{1, 1, 1, 1, 1, 1} {
		t.Errorf("a job: %v", n)
	}
	if n := counts(named); n != [6]int{} {
		t.Errorf("the named person after the others: %v", n)
	}
	// The views are built once: his next calls and those of everybody else share the connection, each with its own school.
	backend := func(ctx context.Context) (pid int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		return pid
	}
	if his, theirs, again := backend(named), backend(read(sandraUser, authz.RoleSecretary, list)), backend(named); his != theirs || his != again {
		t.Errorf("a connection for each call: %d, %d, %d", his, theirs, again)
	}
	// Every table with a student is left out, also one that names her by way of another table.
	rows, err := pool.Query(named, `
		SELECT DISTINCT f.relname::text FROM pg_constraint c JOIN pg_class f ON f.oid = c.conrelid JOIN pg_attribute a ON a.attrelid = f.oid AND a.attnum = ANY(c.conkey)
		WHERE c.contype = 'f' AND f.relnamespace = 'public'::regnamespace AND a.attname = 'student_id'
		  AND NOT EXISTS (SELECT 1 FROM pg_class v WHERE v.relname = f.relname AND v.relkind = 'v' AND v.relnamespace = pg_my_temp_schema()) ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	open, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(open) > 0 {
		t.Errorf("open tables: %v, %v", open, err)
	}
	// A cancelled call leaves no half-prepared connection behind.
	gone, cancel := context.WithCancel(named)
	cancel()
	if _, err := pool.Exec(gone, `SELECT 1`); err == nil {
		t.Error("a cancelled call ran")
	}
	if n := counts(named); n != [6]int{} {
		t.Errorf("after a cancelled call: %v", n)
	}
}

// A table that comes later is closed without a word in the code: one leak of each kind is planted, and none is found.
func TestKeeper_plantedLeaks(t *testing.T) {
	s := newSite(t)
	mael, elin := s.student("Mael", "Wyss"), s.student("Elin", "Bucher")
	reto, retoUser := s.guardian("reto@example.ch")
	sandra, sandraUser := s.guardian("sandra@example.ch")
	if _, err := s.restricts(1, mael, reto, nil); err != nil {
		t.Fatal(err)
	}
	s.exec(`CREATE TABLE late_rides (ride_id uuid PRIMARY KEY, student_id uuid REFERENCES students (student_id), stop text)`)
	s.exec(`CREATE TABLE late_stops (stop_id uuid PRIMARY KEY, ride_id uuid REFERENCES late_rides (ride_id) ON DELETE CASCADE)`)
	s.exec(`CREATE TABLE late_numbers (number_id uuid PRIMARY KEY, guardian_id uuid REFERENCES guardians (guardian_id))`)
	s.exec(`CREATE TABLE late_letters (letter_id uuid PRIMARY KEY, user_id uuid REFERENCES users (user_id) ON DELETE CASCADE)`)
	s.exec(`CREATE TABLE late_log (log_id uuid PRIMARY KEY, about_id uuid)`)
	s.exec(`CREATE TABLE late_lists (list_id uuid PRIMARY KEY, members uuid[])`)
	s.exec(`CREATE TABLE late_calls (call_id uuid PRIMARY KEY, student_id uuid REFERENCES students (student_id), guardian_id uuid REFERENCES guardians (guardian_id), called_by uuid REFERENCES users (user_id))`)
	s.exec(`INSERT INTO late_rides VALUES ($1::uuid, $2::uuid, 'Seestrasse')`, key(1), mael)
	s.exec(`INSERT INTO late_stops VALUES ($1::uuid, $2::uuid)`, key(2), key(1))
	s.exec(`INSERT INTO late_numbers VALUES ($1::uuid, $2::uuid)`, key(3), sandra)
	s.exec(`INSERT INTO late_letters VALUES ($1::uuid, $2::uuid)`, key(4), sandraUser)
	s.exec(`INSERT INTO late_log VALUES ($1::uuid, $2::uuid)`, key(5), mael)
	s.exec(`INSERT INTO late_lists VALUES ($1::uuid, ARRAY[$2, $3]::uuid[]), ($4::uuid, NULL)`, key(6), mael, elin, key(8))
	// A call to Sandra about another child: it stays that child's.
	s.exec(`INSERT INTO late_calls VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid)`, key(7), elin, sandra, sandraUser)
	keeper, pool := s.kept(1, nil)
	guard := keeper.Guard(pool)
	const person = "/schulkern.core.v1.MasterDataService/GetPerson"
	for n := 1; n <= 5; n++ {
		_, err := guard(s.asRoles(retoUser, authz.RoleSchoolAdmin), person, &corev1.GetPersonRequest{Id: key(n)})
		s.want("a request for "+key(n), err, codes.PermissionDenied, "student")
	}
	ctx, err := guard(s.asRoles(retoUser, authz.RoleSchoolAdmin), person, &corev1.GetPersonRequest{Id: key(7)})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"late_rides", "late_stops", "late_numbers", "late_letters", "late_log"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows, %v", table, n, err)
		}
	}
	var members []string
	var caller string
	if err := pool.QueryRow(ctx, `SELECT members::text[] FROM late_lists WHERE members IS NOT NULL`).Scan(&members); err != nil || !slices.Equal(members, []string{elin}) {
		t.Errorf("the list: %v, %v", members, err)
	}
	if err := pool.QueryRow(ctx, `SELECT u.first_name || u.last_name FROM late_calls JOIN users u ON u.user_id = called_by`).Scan(&caller); err != nil || caller != "" {
		t.Errorf("the call for the other child: %q, %v", caller, err)
	}
	// A command runs in the whole school, and what it answers with is read again without the child.
	ctx, err = guard(s.asRoles(retoUser, authz.RoleSchoolAdmin), "/schulkern.core.v1.MasterDataService/InvitePeople", &corev1.InvitePeopleRequest{})
	if err != nil {
		t.Fatal(err)
	}
	again, named := people.Again(ctx)
	for what, c := range map[string]struct {
		ctx  context.Context
		want int
	}{"the command": {ctx, 1}, "its answer": {again, 0}} {
		var n int
		if err := pool.QueryRow(c.ctx, `SELECT count(*) FROM late_rides`).Scan(&n); err != nil || n != c.want || !named {
			t.Errorf("%s: %d rows, %v", what, n, err)
		}
	}
	if _, named := people.Again(context.Background()); named {
		t.Error("nobody is named without a caller")
	}
}

// What the schema cannot say stands here: a column that may hold somebody's name or ID without a type for it, with the reason why it says nothing to
// a person whom a pickup restriction names. A new one fails until somebody has thought about it.
func TestKeeper_columnsWithoutAType(t *testing.T) {
	s := newSite(t)
	const (
		event = "the queue of the installation; events are kept back at delivery"
		row   = "its row is about the student and is left out"
		look  = "how a page looks"
	)
	reasons := map[string]string{
		"domain_events.payload": event, "background_jobs.payload": event,
		"processed_commands.response":   "the answer of a command to whoever gave it; one with a list is read again (Again)",
		"emergency_list_prints.content": "a digest; nobody named reads which list is out of date",
		"push_keys.public_key":          "the key of the installation", "push_subscriptions.p256dh": "a key of a device", "push_subscriptions.auth": "a key of a device",
		"year_report_versions.content": row, "year_report_versions.signature_sealed": row,
		"school_settings.theme": look, "school_settings.logo": look, "users.appearance": look, "auth_sessions.demo_appearance": look, "device_pairings.appearance": look,
		"sync_runs.files": "the runs are left out", "sync_runs.report": "the runs are left out",
		"notifications.payload":           "every notice is judged when it is read (notify)",
		"override_requests.payload":       row,
		"module_completions.goal_ratings": row, "module_completions.upgrades": row, "self_reflections.payload": row, "plan_reflections.payload": row,
		"reflection_catalogs.payload": "questions of the school", "survey_settings.payload": "questions of the school", "surveys.form": "questions of the school",
		"year_student_choices.seen":    row,
		"year_part_told.state":         "a date of the school as the team was told of it, or a child: " + row,
		"announcement_changes.payload": "what changed in an announcement; one for the child alone is left out", "comm_sendings.params": event,
	}
	rows, err := s.pool.Query(context.Background(), `
		SELECT c.relname || '.' || a.attname FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND a.atttypid IN ('bytea'::regtype, 'json'::regtype, 'jsonb'::regtype)
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	sealed := regexp.MustCompile(`^auth_|_hash$|_sealed$|^device_(codes|tickets)|^api_keys`)
	for _, c := range columns {
		if reasons[c] == "" && !sealed.MatchString(c) {
			t.Errorf("%s: may it name a child or a guardian? Say why not here, or leave its rows out (people.Hidden)", c)
		}
	}
	// A function that takes a row of a table fails on a view.
	if n := s.count(`SELECT count(*) FROM pg_proc p JOIN pg_class c ON c.reltype = ANY(p.proargtypes::oid[]) WHERE c.relnamespace = 'public'::regnamespace`); n != 0 {
		t.Errorf("%d functions take a row of a table", n)
	}
}

// The named person and everybody else at once, on a few connections: nobody gets the other's school.
func TestKeeper_atOnce(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	_, sandraUser := s.guardian("sandra@example.ch")
	if _, err := s.restricts(1, mael, reto, nil); err != nil {
		t.Fatal(err)
	}
	keeper, pool := s.kept(3, nil)
	guard := keeper.Guard(pool)
	var wg sync.WaitGroup
	for i := range 8 {
		user, want := retoUser, 0
		if i%2 == 0 {
			user, want = sandraUser, 1
		}
		wg.Go(func() {
			for range 15 {
				ctx, err := guard(s.asRoles(user, authz.RoleSecretary), "/schulkern.core.v1.MasterDataService/ListPeople", &corev1.ListPeopleRequest{})
				if err != nil {
					t.Error(err)
					return
				}
				var n int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM students WHERE student_id = $1::uuid`, mael).Scan(&n); err != nil || n != want {
					t.Errorf("%d rows, want %d: %v", n, want, err)
				}
			}
		})
	}
	wg.Wait()
}

// The views stand in front of the tables by their names alone: a query that names the schema, or a read that leaves the context of its call, would
// go around them.
func TestKeeper_nothingGoesAround(t *testing.T) {
	allowed := map[string]string{
		"internal/core/people/named.go": "the views themselves", "internal/domain/comm/hidden.go": "conditions of the views", "internal/domain/epochs/plans/hidden.go": "conditions of the views",
		"internal/core/accesslog/accesslog.go": "its reader asks LeftOut",
		"internal/core/onsite/reader.go":       "for which site of her class somebody reads no number, and who gives it; nothing of the child leaves it",
	}
	schema := regexp.MustCompile(`(?i)\b(from|join|update|into)\s+(public|audit)\.`)
	leaves := regexp.MustCompile(`context\.(Background|TODO)\(`)
	outside := map[string]string{
		"internal/domain/epochs/epochs.go": "the start of the feature is no call", "internal/domain/health/health.go": "the start of the feature is no call",
		"internal/domain/safety/safety.go": "the start of the feature is no call",
	}
	err := fs.WalkDir(os.DirFS("../../.."), "internal", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || !strings.HasPrefix(path, "internal/core/") && !strings.HasPrefix(path, "internal/domain/") {
			return err
		}
		src, err := os.ReadFile("../../../" + path)
		if err != nil {
			return err
		}
		if at := schema.Find(src); at != nil && allowed[path] == "" {
			t.Errorf("%s names a schema (%q): a pickup restriction would not hold there", path, at)
		}
		if at := leaves.Find(src); at != nil && outside[path] == "" {
			t.Errorf("%s leaves the context of its call (%q): a pickup restriction would not hold there", path, at)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type inView corev1.Role

func (v inView) GetView() corev1.Role { return corev1.Role(v) }

// What no family sees yet (Hidden.Unseen) is not there for the parents of a child and the child herself, in every read and command they make, and for
// whoever works at the school too in what she reads; for everybody else it is.
func TestPrepareConn_unseen(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	mirjamGuardian, mirjam := s.guardian("mirjam@example.ch")
	reto, retoUser := s.guardian("reto@example.ch")
	_, sandraUser := s.guardian("sandra@example.ch")
	s.exec(`CREATE TABLE drafts (draft_id int PRIMARY KEY, student_id uuid NOT NULL REFERENCES students (student_id), late boolean NOT NULL)`)
	s.exec(`INSERT INTO drafts VALUES (1, $1::uuid, true), (2, $1::uuid, false), (3, $2::uuid, true), (4, $2::uuid, false)`, leo, mael)
	hooks := &people.Hooks{}
	hooks.AddHidden(people.Hidden{Table: "drafts", Unseen: `{t}.late AND student_family({t}.student_id, {reader}, {day})`})
	keeper, pool := s.kept(1, hooks)
	guard := keeper.Guard(pool)
	const (
		list    = "/schulkern.core.v1.MasterDataService/ListPeople"
		invite  = "/schulkern.core.v1.MasterDataService/InvitePeople"
		mine    = "/schulkern.core.v1.FamilyService/ListMyChildren"
		teacher = authz.RoleTeacher
		mother  = authz.RoleGuardian
	)
	sees := func(ctx context.Context) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(draft_id::text, ' ' ORDER BY draft_id), '') FROM drafts`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	call := func(p session.Principal, view corev1.Role, method string) context.Context {
		t.Helper()
		ctx, err := session.WithView(session.WithPrincipal(context.Background(), p), inView(view))
		if err == nil {
			ctx, err = guard(ctx, method, &corev1.ListPeopleRequest{})
		}
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	const none, asTeacher = corev1.Role_ROLE_UNSPECIFIED, corev1.Role_ROLE_TEACHER
	who := func(user string, roles authz.Role) session.Principal {
		return session.Principal{UserID: user, SessionID: "s", Roles: roles}
	}
	key := who(mirjam, teacher)
	key.APIKeyID = "k"
	tablet := who(mirjam, mother)
	tablet.Device = "d"
	noID := who("nobody", mother)
	for _, c := range []struct {
		what   string
		p      session.Principal
		view   corev1.Role
		method string
		want   string
	}{
		{"the mother reads", who(mirjam, mother), none, mine, "2 3 4"},
		{"another father, on the same connection", who(retoUser, mother), none, mine, "1 2 4"},
		{"the mother does something", who(mirjam, mother), none, invite, "2 3 4"},
		{"a teacher", who(mirjam, teacher), none, list, "1 2 3 4"},
		{"the mother who teaches", who(mirjam, teacher|mother), none, list, "2 3 4"},
		{"the same as a teacher", who(mirjam, teacher|mother), asTeacher, list, "2 3 4"},
		{"her command as a teacher works on everything", who(mirjam, teacher|mother), asTeacher, invite, "1 2 3 4"},
		{"her key", key, none, list, "2 3 4"},
		{"a tablet", tablet, none, list, "1 2 3 4"},
		{"an account that is none", noID, none, mine, "2 4"},
		{"an account without a role", who(retoUser, 0), none, mine, "2 4"},
		{"the mother again", who(mirjam, mother), none, mine, "2 3 4"},
	} {
		if got := sees(call(c.p, c.view, c.method)); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	if got := sees(context.Background()); got != "1 2 3 4" {
		t.Errorf("a job: %s", got)
	}
	// What is read without an RPC: a file, the calendar link.
	if ctx, err := keeper.Reading(context.Background(), pool, session.Principal{}); err != nil || sees(ctx) != "2 4" {
		t.Errorf("an address without an account: %v, want what every family finds", err)
	}
	for roles, want := range map[authz.Role]string{mother: "2 3 4", mother | teacher: "2 3 4", teacher: "1 2 3 4", 0: "2 4"} {
		ctx, err := keeper.Reading(context.Background(), pool, who(mirjam, roles))
		if err != nil || sees(ctx) != want {
			t.Errorf("a file with the roles %d: %v, want %s", roles, err, want)
		}
	}
	// Whom a restriction names finds nothing of the child, and of her own children what every family finds.
	s.exec(`INSERT INTO student_guardians SELECT $1::uuid, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period
		FROM student_guardians WHERE student_id = $2::uuid AND guardian_id = $3::uuid`, leo, mael, reto)
	if _, err := s.restricts(1, mael, reto, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.restricts(2, leo, mirjamGuardian, nil); err != nil {
		t.Fatal(err)
	}
	// All of them share one connection, whatever views the one before needed: what each finds is her own school.
	var first int
	for i, c := range []struct {
		what   string
		p      session.Principal
		method string
		want   string
	}{
		{"a mother before anybody named", who(sandraUser, mother), mine, "1 2 4"},
		{"somebody named, about his own child too", who(retoUser, teacher|mother), list, "2"},
		{"a mother after him", who(sandraUser, mother), mine, "1 2 4"},
		{"he again", who(retoUser, teacher|mother), list, "2"},
		{"what he reads as a guardian", who(retoUser, mother), mine, "2 4"},
		{"a colleague", who(sandraUser, teacher), list, "1 2 3 4"},
		{"another person named", who(mirjam, teacher|mother), list, "3 4"},
		{"he after her", who(retoUser, teacher|mother), list, "2"},
		{"a teacher after them", who(sandraUser, teacher), list, "1 2 3 4"},
		{"a mother at the end", who(sandraUser, mother), mine, "1 2 4"},
	} {
		ctx := call(c.p, none, c.method)
		if got := sees(ctx); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
		var pid int
		if err := pool.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = pid
		} else if pid != first {
			t.Errorf("%s: a new connection", c.what)
		}
	}
	// A command of a family writes through its views, also a column that is masked for whom a restriction names; so it never gets his connection.
	ctx := call(who(sandraUser, mother), none, invite)
	if got := sees(ctx); got != "1 2 4" {
		t.Errorf("a command of a mother after somebody named: %s", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET first_name = first_name WHERE user_id = $1::uuid`, sandraUser); err != nil {
		t.Errorf("she writes: %v", err)
	}
	// A table that is not there any more is an error, never the open table.
	s.exec(`DROP TABLE drafts CASCADE`)
	if _, err := pool.Exec(call(who(mirjam, mother), none, mine), `SELECT * FROM drafts`); err == nil {
		t.Error("a missing table is read")
	}
}
