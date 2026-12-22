package accesslog_test

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	lukas = "00000000-0000-7000-8000-000000000004"
	marc  = "00000000-0000-7000-8000-000000000010"
	leo   = "00000000-0000-7000-8000-0000000000a1"
	nora  = "00000000-0000-7000-8000-0000000000a2"
)

func card(at time.Time, student string) accesslog.Entry {
	return accesslog.Entry{At: at, Actor: lukas, Role: "TEACHER", Action: accesslog.Read, Student: student, Fields: []string{"emergency_hint"}, Purpose: "EMERGENCY_CARD"}
}

func add(t *testing.T, pool *pgxpool.Pool, e accesslog.Entry) int64 {
	t.Helper()
	no, err := accesslog.Append(context.Background(), pool, e)
	if err != nil {
		t.Fatal(err)
	}
	return no
}

func verify(t *testing.T, db accesslog.Execer) accesslog.Check {
	t.Helper()
	c, err := accesslog.Verify(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func read(t *testing.T, pool *pgxpool.Pool, now time.Time, q accesslog.Query) []accesslog.Logged {
	t.Helper()
	var out []accesslog.Logged
	if err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) (err error) {
		out, err = accesslog.ReadForDPO(context.Background(), tx, now, marc, q)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func numbers(list []accesslog.Logged) string {
	var out []string
	for _, l := range list {
		out = append(out, fmt.Sprint(l.No))
	}
	return strings.Join(out, " ")
}

// An entry says who, when, what, whom and why; a look of the DPO is an entry too; the filters narrow the list.
func TestAppendAndRead(t *testing.T) {
	t.Parallel()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	if c := verify(t, pool); !c.Valid() || c.Entries != 0 {
		t.Fatalf("the fresh chain: %+v", c)
	}
	if ok, err := accesslog.Installed(context.Background(), pool); err != nil || !ok {
		t.Fatalf("installed: %t, %v", ok, err)
	}
	add(t, pool, accesslog.Entry{At: now, Actor: lukas, Role: "GUARDIAN", Action: accesslog.Create, Student: leo, Fields: []string{"emergency_hint", "parents_note"}, Purpose: "PROFILE"})
	add(t, pool, card(now.Add(time.Minute), leo))
	single := accesslog.Entry{At: now.Add(2 * time.Minute), Actor: lukas, Role: "SCHOOL_ADMIN", Action: accesslog.Read, Student: nora, Fields: []string{"parents_note"},
		Purpose: "SINGLE_CASE", Reason: "Gespräch mit dem Rettungsdienst"}
	add(t, pool, single)
	device := accesslog.Entry{At: now.Add(3 * time.Minute), Device: marc, Role: "CARE_STAFF", Action: accesslog.Read, Student: leo, Purpose: "EMERGENCY", RefersTo: 2}
	add(t, pool, device)

	all := read(t, pool, now.Add(time.Hour), accesslog.Query{})
	if numbers(all) != "4 3 2 1" {
		t.Fatalf("the list: %s", numbers(all))
	}
	got := all[1]
	if !got.At.Equal(single.At) || got.Actor != lukas || got.Role != "SCHOOL_ADMIN" || got.Student != nora || got.Reason != single.Reason || strings.Join(got.Fields, " ") != "parents_note" {
		t.Errorf("the single case: %+v", got)
	}
	if d := all[0]; d.Device != marc || d.Actor != "" || d.RefersTo != 2 || len(d.Fields) != 0 {
		t.Errorf("the entry of a device: %+v", d)
	}
	// The look before is entry 5.
	for _, tc := range []struct {
		name string
		q    accesslog.Query
		want string
	}{
		{"a student", accesslog.Query{Students: []string{leo}}, "4 2 1"},
		{"no student", accesslog.Query{Students: []string{}}, ""},
		{"an action", accesslog.Query{Actions: []accesslog.Action{accesslog.Create, accesslog.Update}}, "1"},
		{"from and to", accesslog.Query{From: now.Add(time.Minute), To: now.Add(2 * time.Minute)}, "2"},
		{"older ones", accesslog.Query{Below: 4, Limit: 2}, "3 2"},
	} {
		if got := numbers(read(t, pool, now.Add(time.Hour), tc.q)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	looks := read(t, pool, now.Add(2*time.Hour), accesslog.Query{Actions: []accesslog.Action{accesslog.Read}, From: now.Add(time.Hour)})
	if len(looks) != 6 || looks[0].Actor != marc || looks[0].Purpose != "ACCESS_LOG" || looks[0].Student != "" {
		t.Errorf("the looks of the DPO: %+v", looks)
	}
	if c := verify(t, pool); !c.Valid() || c.Entries != 11 {
		t.Errorf("the chain: %+v", c)
	}
}

// A transaction that rolls back leaves no entry and no gap; a field that is no name and an entry without its purpose are refused.
func TestAppend_refusedOrRolledBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accesslog.Append(ctx, tx, card(now, leo)); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)
	if c := verify(t, pool); c.Entries != 0 || !c.Valid() {
		t.Fatalf("after a rollback: %+v", c)
	}
	for name, change := range map[string]func(*accesslog.Entry){
		"a content as a field":    func(e *accesslog.Entry) { e.Fields = []string{"EpiPen im Rucksack"} },
		"a purpose in words":      func(e *accesslog.Entry) { e.Purpose = "für den Notfall" },
		"no role":                 func(e *accesslog.Entry) { e.Role = "" },
		"an action of its own":    func(e *accesslog.Entry) { e.Action = "LOOK" },
		"a reason without end":    func(e *accesslog.Entry) { e.Reason = strings.Repeat("x", 501) },
		"a student that is no ID": func(e *accesslog.Entry) { e.Student = "leo" },
	} {
		e := card(now, leo)
		change(&e)
		if _, err := accesslog.Append(ctx, pool, e); err == nil {
			t.Errorf("%s is stored", name)
		}
	}
	if no := add(t, pool, card(now, leo)); no != 1 {
		t.Errorf("the first entry has the number %d", no)
	}
}

// Every change of the stored log is found at its place: a byte of the first, a middle and the last entry, a removed entry, a cut end, an entry
// at the end that nobody appended, and the end rewritten with it (Step UJ-06.E2).
func TestVerify_findsTheBrokenLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	for i := range 7 {
		add(t, pool, card(now.Add(time.Duration(i)*time.Minute), leo))
	}
	for _, tc := range []struct {
		name, sql string
		at        int64
		missing   bool
	}{
		{"the first", `UPDATE audit.entries SET actor_id = NULL WHERE entry_no = 1`, 1, false},
		{"a middle one", `UPDATE audit.entries SET at = at + interval '1 microsecond' WHERE entry_no = 4`, 4, false},
		{"the last", `UPDATE audit.entries SET fields = '{parents_note}' WHERE entry_no = 7`, 7, false},
		{"one byte of a hash", `UPDATE audit.entries SET entry_hash = set_byte(entry_hash, 0, get_byte(entry_hash, 0) # 1) WHERE entry_no = 7`, 7, false},
		{"one byte of an earlier hash", `UPDATE audit.entries SET entry_hash = set_byte(entry_hash, 0, get_byte(entry_hash, 0) # 1) WHERE entry_no = 3`, 3, false},
		{"a removed one", `DELETE FROM audit.entries WHERE entry_no = 5`, 5, true},
		{"the first removed", `DELETE FROM audit.entries WHERE entry_no = 1`, 1, true},
		{"a cut end", `DELETE FROM audit.entries WHERE entry_no > 5`, 6, true},
		{"everything gone", `DELETE FROM audit.entries`, 1, true},
		{"one nobody appended", `INSERT INTO audit.entries SELECT 8, at, actor_id, actor_role, device_id, action, student_id, fields, purpose, reason, refers_to, entry_hash FROM audit.entries WHERE entry_no = 7`, 8, false},
		{"the end moved back", `UPDATE audit.head SET last_no = 6`, 7, false},
	} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, tc.sql); err != nil {
			t.Fatal(err)
		}
		c := verify(t, tx)
		if no, missing := c.First(); no != tc.at || missing != tc.missing || len(c.Broken()) != 1 {
			t.Errorf("%s: %+v, want broken at %d alone, missing %t", tc.name, c, tc.at, tc.missing)
		}
		_ = tx.Rollback(ctx)
	}
	if c := verify(t, pool); !c.Valid() || c.Entries != 7 {
		t.Errorf("the untouched chain: %+v", c)
	}
}

// broken gives the breaks of a check as text.
func broken(c accesslog.Check) string {
	return fmt.Sprintf("changed %v missing %v", c.Changed, c.Missing)
}

func change(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// The check goes on after a break and lists them all.
func TestVerify_listsEveryBreak(t *testing.T) {
	t.Parallel()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	change(t, pool, `SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL) FROM generate_series(1, 5010)`, now)
	if c := verify(t, pool); !c.Valid() || c.Entries != 5010 || c.LastNo != 5010 {
		t.Fatalf("the whole chain: %d entries up to %d, %s", c.Entries, c.LastNo, broken(c))
	}
	change(t, pool, `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no IN (2, 9, 5005)`)
	change(t, pool, `DELETE FROM audit.entries WHERE entry_no IN (5, 6)`)
	c := verify(t, pool)
	if got := broken(c); got != "changed [2 9 5005] missing [5]" {
		t.Errorf("the breaks: %s", got)
	}
	if got := fmt.Sprint(c.Broken()); got != "[2 5 9 5005]" {
		t.Errorf("all of them: %s", got)
	}
}

// The operator closes an incident: what does not fit is remembered as it is, an entry says who settled it and why, the check is whole again, finds the next
// change, also of a settled entry, and the retention removes the old part. The settled breaks go with a backup.
func TestSettle_closesAnIncident(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	settle := func(at time.Time) string {
		t.Helper()
		var out []int64
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
			_, out, err = accesslog.Settle(ctx, tx, at, "Reto Keller", "Fremder Zugriff, Passwort gewechselt")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if c := verify(t, pool); !c.Valid() {
			t.Fatalf("after settling %v: %s", out, broken(c))
		}
		return fmt.Sprint(out)
	}
	for i := range 9 {
		add(t, pool, card(now.Add(time.Duration(i)*time.Minute), leo))
	}
	if _, _, err := accesslog.Settle(ctx, pool, now, "Reto Keller", "Nichts"); err == nil || !strings.Contains(err.Error(), "the chain is whole") {
		t.Errorf("settling a whole chain: %v", err)
	}
	change(t, pool, `UPDATE audit.entries SET purpose = 'PROFILE' WHERE entry_no = 2`)
	change(t, pool, `DELETE FROM audit.entries WHERE entry_no IN (4, 5, 9)`)
	if got := settle(now.Add(time.Hour)); got != "[2 4 9]" {
		t.Errorf("settled: %s", got)
	}
	last := read(t, pool, now.Add(2*time.Hour), accesslog.Query{Limit: 1})[0]
	if last.No != 10 || last.Role != "OPERATOR" || last.Purpose != "CHAIN_SETTLED" || last.Reason != "2, 4, 9: Reto Keller: Fremder Zugriff, Passwort gewechselt" || last.Actor != "" {
		t.Errorf("the entry about it: %+v", last)
	}

	// The next changes: a settled entry again, the one behind a settled gap, and one put into the gap.
	for _, tc := range []struct{ name, sql, want string }{
		{"a settled one", `UPDATE audit.entries SET purpose = 'EMERGENCY' WHERE entry_no = 2`, "changed [2] missing []"},
		{"the one behind the gap", `UPDATE audit.entries SET purpose = 'EMERGENCY' WHERE entry_no = 6`, "changed [6] missing []"},
		{"one in the gap", `INSERT INTO audit.entries SELECT 4, at, actor_id, actor_role, device_id, action, student_id, fields, purpose, reason, refers_to, entry_hash FROM audit.entries WHERE entry_no = 3`,
			"changed [4] missing [5]"},
	} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, tc.sql); err != nil {
			t.Fatal(err)
		}
		if got := broken(verify(t, tx)); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
		_ = tx.Rollback(ctx)
	}

	var out bytes.Buffer
	if _, _, err := accesslog.WriteExport(ctx, pool, &out); err != nil {
		t.Fatal(err)
	}
	fresh := testfx.NewPool(t)
	if err := pgx.BeginFunc(ctx, fresh, func(tx pgx.Tx) error {
		_, err := accesslog.Import(ctx, tx, &out)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if c := verify(t, fresh); !c.Valid() || c.Incidents != 1 || c.Entries != verify(t, pool).Entries {
		t.Errorf("the restored chain: %+v", c)
	}

	// The retention ends in front of the settled gap: entries 1 to 3 go, 6 is the first that is left.
	change(t, pool, `UPDATE audit.entries SET at = at - interval '3 years' WHERE entry_no <= 3`)
	if got := settle(now.Add(3 * time.Hour)); got != "[1 2 3]" {
		t.Errorf("settled: %s", got)
	}
	if n, err := accesslog.Prune(ctx, pool, now.Add(4*time.Hour)); err != nil || n != 3 {
		t.Errorf("pruned %d, %v", n, err)
	}
	if c := verify(t, pool); !c.Valid() {
		t.Errorf("after the retention: %s", broken(c))
	}
	// An end that was moved back is set forward again, and the next entry has a number of its own.
	change(t, pool, `UPDATE audit.head SET last_no = 3`)
	settle(now.Add(5 * time.Hour))
	if c := verify(t, pool); c.Incidents != 3 {
		t.Errorf("%d incidents, want all three for good", c.Incidents)
	}
	change(t, pool, `DELETE FROM audit.head`)
	settle(now.Add(6 * time.Hour))
	if got := alarms(t, pool); strings.Count(got, "AuditChainSettled ") != 4 {
		t.Errorf("each time everybody is told: %s", got)
	}
}

// An export with thousands of settled breaks goes back too: its first line is longer than a megabyte.
func TestImport_aLongHead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, fresh, now := testfx.NewPool(t), testfx.NewPool(t), testfx.FixtureStart()
	add(t, pool, card(now, leo))
	change(t, pool, `INSERT INTO audit.settled (entry_no, found) SELECT n, sha256('x'::bytea) FROM generate_series(100, 16000) AS n`)
	var out bytes.Buffer
	if _, _, err := accesslog.WriteExport(ctx, pool, &out); err != nil {
		t.Fatal(err)
	}
	if head, _, _ := strings.Cut(out.String(), "\n"); len(head) <= 1<<20 {
		t.Fatalf("the head has only %d bytes", len(head))
	}
	if err := pgx.BeginFunc(ctx, fresh, func(tx pgx.Tx) error {
		_, err := accesslog.Import(ctx, tx, &out)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if c := verify(t, fresh); !c.Valid() || c.Entries != 1 {
		t.Errorf("the chain: %+v", c)
	}
}

// People open cards at the same moment: the chain has every entry once, in one order, without a gap, and a check meanwhile is never wrong.
func TestAppend_atTheSameMoment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	const people, each = 6, 15
	var wg sync.WaitGroup
	errs := make(chan error, people*each*2)
	for range people {
		wg.Go(func() {
			for range each {
				if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
					_, err := accesslog.Append(ctx, tx, card(now, leo))
					return err
				}); err != nil {
					errs <- err
				}
				if c, err := accesslog.Verify(ctx, pool); err != nil || !c.Valid() {
					errs <- fmt.Errorf("a check meanwhile: %+v, %w", c, err)
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if c := verify(t, pool); !c.Valid() || c.Entries != people*each {
		t.Errorf("the chain: %+v", c)
	}
}

// The retention removes the oldest entries, never one of the last year, and the rest stays checkable from the checkpoint on.
func TestPrune_leavesACheckpoint(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	prune := func(at time.Time, want int64) {
		t.Helper()
		if n, err := accesslog.Prune(ctx, pool, at); err != nil || n != want {
			t.Errorf("pruning at %s: %d, %v, want %d", at.Format(time.DateOnly), n, err, want)
		}
	}
	prune(now, 0) // an empty log
	for _, at := range []time.Time{now, now.Add(time.Hour), now.AddDate(0, 6, 0), now.AddDate(1, 11, 0), now.AddDate(2, 0, 0)} {
		add(t, pool, card(at, leo))
	}
	prune(now.AddDate(2, 0, 0), 0) // the first is two years old to the instant
	prune(now.AddDate(2, 0, 0).Add(30*time.Minute), 1)
	if c := verify(t, pool); !c.Valid() || c.Entries != 5 {
		t.Errorf("after the first retention: %+v", c)
	}
	// An instant far ahead cannot empty the log: the last year stays (entries 4, 5 and the one of the retention).
	prune(now.AddDate(50, 0, 0), 2)
	if c := verify(t, pool); !c.Valid() || c.Entries != 4 {
		t.Errorf("after an instant far ahead: %+v", c)
	}
	if got := numbers(read(t, pool, now.AddDate(3, 0, 0), accesslog.Query{})); got != "7 6 5 4" {
		t.Errorf("what is left: %s", got)
	}
	// The checkpoint is part of the chain.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM audit.entries WHERE entry_no = 4`); err != nil {
		t.Fatal(err)
	}
	if no, missing := verify(t, tx).First(); no != 4 || !missing {
		t.Errorf("the entry after the checkpoint removed: %d %t", no, missing)
	}
}

// An export put into a new database is the same chain, also after a retention, and goes on; it is put only into an empty log.
func TestExportAndImport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	add(t, pool, card(now, leo))
	add(t, pool, accesslog.Entry{At: now.Add(123456 * time.Microsecond), Actor: lukas, Role: "SCHOOL_ADMIN", Action: accesslog.Read, Student: nora,
		Fields: []string{"diet_tags", "parents_note"}, Purpose: "SINGLE_CASE", Reason: "«Gespräch», 10:30\nmit \"Ärztin\""})
	if _, err := accesslog.Prune(ctx, pool, now.AddDate(2, 0, 1)); err != nil {
		t.Fatal(err)
	}
	add(t, pool, card(now.AddDate(1, 2, 0), leo))
	add(t, pool, accesslog.Entry{At: now.AddDate(2, 2, 0), Role: "SYSTEM", Action: accesslog.Update, Purpose: "KEY_ROTATION", RefersTo: 1})
	if n, err := accesslog.Prune(ctx, pool, now.AddDate(2, 2, 0)); err != nil || n != 2 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	want := verify(t, pool)
	var out bytes.Buffer
	n, head, err := accesslog.WriteExport(ctx, pool, &out)
	if err != nil || n != want.Entries || head.No != want.LastNo || head.Hash != fmt.Sprintf("%x", want.LastHash) {
		t.Fatalf("exported %d of %d, %v", n, want.Entries, err)
	}

	fresh := testfx.NewPool(t)
	put := func(db *pgxpool.Pool, text string) error {
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			_, err := accesslog.Import(ctx, tx, strings.NewReader(text))
			return err
		})
	}
	first, rest, _ := strings.Cut(out.String(), "\n")
	for name, text := range map[string]string{"nothing": "", "no head": "{", "a head without its hash": `{"head_no":3}` + "\n" + rest, "a broken line": first + "\n{\n"} {
		if err := put(fresh, text); err == nil {
			t.Errorf("%s is imported", name)
		}
	}
	if err := put(fresh, out.String()); err != nil {
		t.Fatal(err)
	}
	if got := verify(t, fresh); !reflect.DeepEqual(got, want) {
		t.Errorf("the restored chain: %+v, want %+v", got, want)
	}
	var again bytes.Buffer
	if _, _, err := accesslog.WriteExport(ctx, fresh, &again); err != nil || again.String() != out.String() {
		t.Errorf("exported again (%v):\n%s\nwant\n%s", err, again.String(), out.String())
	}
	add(t, fresh, card(now.AddDate(3, 0, 0), nora))
	if c := verify(t, fresh); !c.Valid() || c.Entries != want.Entries+1 {
		t.Errorf("the restored chain goes on: %+v", c)
	}
	if err := put(fresh, out.String()); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("an import over a log: %v", err)
	}
	// An export with a changed entry is put back as it is, and the check finds it.
	third := testfx.NewPool(t)
	if err := put(third, strings.Replace(out.String(), "KEY_ROTATION", "KEY_ROTATIOM", 1)); err != nil {
		t.Fatal(err)
	}
	if c := verify(t, third); c.Valid() {
		t.Error("a changed export is a whole chain")
	}
}

// Without the database every function says so.
func TestErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool, now := testfx.NewPool(t), testfx.FixtureStart()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)
	if _, err := accesslog.ReadForDPO(ctx, tx, now, marc, accesslog.Query{}); err == nil {
		t.Error("ReadForDPO hides an error")
	}
	if _, err := accesslog.Import(ctx, tx, strings.NewReader("")); err == nil {
		t.Error("Import hides an error")
	}
	pool.Close()
	if _, err := accesslog.Verify(ctx, pool); err == nil {
		t.Error("Verify hides an error")
	}
	if _, err := accesslog.Prune(ctx, pool, now); err == nil {
		t.Error("Prune hides an error")
	}
	if _, _, err := accesslog.Settle(ctx, pool, now, "Reto Keller", "Test"); err == nil {
		t.Error("Settle hides an error")
	}
	if _, err := accesslog.Installed(ctx, pool); err == nil {
		t.Error("Installed hides an error")
	}
	if _, _, err := accesslog.WriteExport(ctx, pool, &bytes.Buffer{}); err == nil {
		t.Error("WriteExport hides an error")
	}
	if err := accesslog.Install(ctx, pool); err == nil {
		t.Error("Install hides an error")
	}
}

// released gives a database the schema as an installation has it: a test database compares nothing with the clock of the database (testfx).
func released(t *testing.T, pool *pgxpool.Pool) time.Time {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP SCHEMA audit CASCADE`); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return accesslog.Install(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	var now time.Time
	if err := pool.QueryRow(ctx, `SELECT audit.database_time()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

// Whoever controls the app cannot make the retention eat the last year: an entry far ahead is refused, and the floor is the clock of the database,
// whatever instants the caller passes.
func TestPrune_theCallerCannotMoveTheFloor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	now := released(t, pool)
	add(t, pool, card(now.AddDate(-3, 0, 0), leo))
	add(t, pool, card(now.AddDate(-1, 0, -2), leo))
	add(t, pool, card(now.AddDate(0, -11, 0), leo))
	add(t, pool, card(now.Add(23*time.Hour), leo))
	for _, ahead := range []time.Duration{25 * time.Hour, 2 * 365 * 24 * time.Hour, 50 * 365 * 24 * time.Hour} {
		if _, err := accesslog.Append(ctx, pool, card(now.Add(ahead), leo)); err == nil || !strings.Contains(err.Error(), "ahead of the clock") {
			t.Errorf("an entry %s ahead: %v", ahead, err)
		}
	}
	var removed int64
	if err := pool.QueryRow(ctx, `SELECT audit.prune($1, 'infinity')`, now).Scan(&removed); err != nil || removed != 2 {
		t.Fatalf("a caller who asks for everything removes %d entries, %v; want the two older than a year", removed, err)
	}
	if got := numbers(read(t, pool, now, accesslog.Query{})); got != "5 4 3" {
		t.Errorf("left: %s", got)
	}
	if c := verify(t, pool); !c.Valid() {
		t.Errorf("the chain: %+v", c)
	}
	if _, err := pool.Exec(ctx, `SELECT audit.prune($1, $1)`, now.AddDate(5, 0, 0)); err != nil {
		t.Errorf("an instant of the retention itself that lies ahead removes nothing, so it writes nothing: %v", err)
	}
}

// Every function that runs with the rights of its owner has a fixed search path that looks for temporary objects last, so nobody who may create
// some puts a type or a table of her own in front of the real one.
func TestSecurityDefiner_theSearchPathIsFixed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewPool(t)
	now := released(t, pool)
	rows, err := pool.Query(ctx, `
		SELECT p.oid::regprocedure::text, p.prosecdef, coalesce('search_path=pg_catalog, pg_temp' = ANY (p.proconfig), false)
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE (p.prosecdef OR n.nspname = 'audit') AND n.nspname NOT IN ('pg_catalog', 'information_schema') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	definers := 0
	var name string
	var definer, fixed bool
	if _, err := pgx.ForEachRow(rows, []any{&name, &definer, &fixed}, func() error {
		if definer {
			definers++
		}
		if !fixed {
			t.Errorf("%s has no fixed search path", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if definers != 6 {
		t.Errorf("%d functions run with the rights of their owner, want the six of the log", definers)
	}

	// The attack itself, as the role of the app: a type and a table of the same name in the temporary schema change nothing.
	add(t, pool, card(now.AddDate(-2, 0, 0), leo))
	add(t, pool, card(now, leo))
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, sql := range []string{
		`SET ROLE schulkern_app`, `CREATE DOMAIN pg_temp.timestamptz AS pg_catalog.timestamptz CHECK (VALUE IS NULL)`, `CREATE DOMAIN pg_temp.uuid AS pg_catalog.uuid CHECK (VALUE IS NULL)`,
		`CREATE TEMP TABLE entries (entry_no bigint)`, `CREATE TEMP TABLE head (last_no bigint)`,
	} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var removed, checked int64
	if err := conn.QueryRow(ctx, `SELECT audit.prune($1::pg_catalog.timestamptz, $1::pg_catalog.timestamptz)`, now).Scan(&removed); err != nil || removed != 1 {
		t.Errorf("prune beside a type of the caller: %d, %v", removed, err)
	}
	if err := conn.QueryRow(ctx, `SELECT checked FROM audit.verify_chain(NULL, NULL, NULL)`).Scan(&checked); err != nil || checked != 2 {
		t.Errorf("the check beside a table of the caller: %d, %v", checked, err)
	}
	if _, err := conn.Exec(ctx, `RESET ROLE; DISCARD TEMP`); err != nil {
		t.Error(err)
	}
}
