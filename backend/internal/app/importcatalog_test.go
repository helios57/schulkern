package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The two example files: five modules, two of them wrong; nine offerings, six of them wrong.
const (
	sampleModules   = "../domain/epochs/importer/testdata/modules.csv"
	sampleOfferings = "../domain/epochs/importer/testdata/offerings.csv"
)

type catalogImport struct {
	t   *testing.T
	dsn string
}

func (c catalogImport) with(env map[string]string, args ...string) (string, error) {
	var out bytes.Buffer
	err := ImportCatalogCommand(context.Background(), func(k string) string { return env[k] },
		clocktest.NewFakeClock(time.Date(2026, 10, 12, 8, 0, 0, 0, clock.Zurich)), args, &out)
	return out.String(), err
}

func (c catalogImport) run(args ...string) string {
	c.t.Helper()
	out, err := c.with(map[string]string{"SCHULKERN_DB_URL": c.dsn, "SCHULKERN_FEATURES": "epochs"}, args...)
	if err != nil {
		c.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

// The operator imports the existing modules and offerings of the school: the dry run writes nothing and names every problem with file, row,
// column and what to do; the import creates the modules and the drafts of Epoch 3 and tells each teacher once.
// @UJ-17.S48
func TestImportCatalogCommand(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	c := catalogImport{t, superDSN(pool)}
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const written = `SELECT (SELECT count(*) FROM modules WHERE external_source = 'catalog-csv') + (SELECT count(*) FROM module_offerings WHERE external_source = 'catalog-csv')`
	args := []string{"--by", seed.Karin.Email, "--modules", sampleModules, "--offerings", sampleOfferings}
	report := `modules.csv: 5 rows, new 3, already there 0, errors 2
offerings.csv: 9 rows, new 3, already there 0, errors 6
modules.csv:5 M-4 kind: The module format "WEEKLY" is not one of the six formats. Enter GUIDED, GUIDED_TASKS, TASKS, SELF, STUDY_TIME or OFFER.
modules.csv:6 M-5 subject: The subject "Astronomie" is not in the school's list. Add the subject in the settings of the school or correct the name.
offerings.csv:5 O-4 teacher_external_ids: Teacher P-99 unknown. Add the teacher in *Personen* first or correct the ID.
offerings.csv:6 O-5 room: The room "Zimmer 99" is unknown. Add the room in the settings of the school or correct the name.
offerings.csv:7 O-6 epoch: "Epoche 9" does not exist. Enter an epoch number of the current school year.
offerings.csv:8 O-7 first_window: The time window "Mo 6" does not exist. Enter a window of the grid; an offering takes one or two consecutive windows.
offerings.csv:9 O-8 module_external_id: The module M-4 of the offering was not imported. Fix the module in modules.csv or adjust the ID in the offering.
offerings.csv:10 O-9 first_window: Time windows or own time, not both. Enter either the windows or the own start and end time.
`
	if got, want := c.run(append(args, "--dry-run")...), report+"schulkern import-catalog: dry run, nothing was changed; the same command without --dry-run imports the new rows.\n"; got != want {
		t.Errorf("dry run:\n%s\nwant\n%s", got, want)
	}
	if n := count(written); n != 0 {
		t.Fatalf("the dry run wrote %d rows", n)
	}
	if got, want := c.run(args...), report+"schulkern import-catalog: the new rows are imported, the offerings as drafts of epoch 3; teachers told: 3.\n"; got != want {
		t.Errorf("import:\n%s\nwant\n%s", got, want)
	}
	if n := count(written); n != 6 {
		t.Errorf("%d modules and offerings, want 6", n)
	}
	if n := count(`SELECT count(*) FROM module_offerings WHERE external_source = 'catalog-csv' AND status <> 'DRAFT'`); n != 0 {
		t.Errorf("%d offerings are no draft", n)
	}
	if n := count(`SELECT count(DISTINCT user_id) FROM notifications WHERE kind = 'epochs.offerings_imported'`); n != 3 {
		t.Errorf("%d teachers told, want 3", n)
	}
	// The modules alone name no epoch.
	extra := filepath.Join(t.TempDir(), "modules.csv")
	if err := os.WriteFile(extra, []byte("external_id;title;subject;kind;weekly_hours;description;colour\nM-9;Neu;;GUIDED;1;Text;rot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.run("--by", seed.Karin.Email, "--modules", extra); got != "modules.csv: 1 rows, new 1, already there 0, errors 0\nunknown columns, skipped: modules.csv:colour\nschulkern import-catalog: the new rows are imported.\n" {
		t.Errorf("modules alone:\n%s", got)
	}
}

// The same files again create and update nothing; what cannot be read, nobody who may import and a wrong call are refused with nothing changed.
// @UJ-17.E23
func TestImportCatalogCommand_againAndRefused(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	c := catalogImport{t, superDSN(pool)}
	args := []string{"--by", seed.Karin.Email, "--modules", sampleModules, "--offerings", sampleOfferings}
	c.run(args...)
	if _, err := pool.Exec(context.Background(), `UPDATE modules SET description = 'Von Hand' WHERE external_id = 'M-1'`); err != nil {
		t.Fatal(err)
	}
	state := func() (s string) {
		t.Helper()
		if err := pool.QueryRow(context.Background(), `SELECT concat_ws(' ', (SELECT count(*) FROM modules), (SELECT count(*) FROM module_offerings), (SELECT count(*) FROM notifications),
			(SELECT description FROM modules WHERE external_id = 'M-1'))`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	again := c.run(args...)
	for _, want := range []string{"modules.csv: 5 rows, new 0, already there 3, errors 2\n", "offerings.csv: 9 rows, new 0, already there 3, errors 6\n",
		"modules.csv:2 M-1: Already there, skipped: what stands in Schulkern stays.\n"} {
		if !strings.Contains(again, want) {
			t.Errorf("again without %q:\n%s", want, again)
		}
	}
	dir := t.TempDir()
	file := func(name string, data []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	header := file("header.csv", []byte("external_id;epoch\nO-99;3\n"))
	on := map[string]string{"SCHULKERN_DB_URL": c.dsn, "SCHULKERN_FEATURES": "meals, epochs"}
	for name, tc := range map[string]struct {
		env  map[string]string
		args []string
		want string
		out  string
	}{
		"no file":       {on, []string{"--by", seed.Karin.Email}, ImportCatalogUsage, ""},
		"nobody":        {on, []string{"--modules", sampleModules}, ImportCatalogUsage, ""},
		"a rest":        {on, append(args[:len(args):len(args)], "now"), ImportCatalogUsage, ""},
		"feature off":   {map[string]string{"SCHULKERN_DB_URL": c.dsn, "SCHULKERN_FEATURES": "meals"}, args, "the feature epochs is off", ""},
		"a teacher":     {on, []string{"--by", seed.Lukas.Email, "--modules", sampleModules}, "no active school admin has the address", ""},
		"not there":     {on, []string{"--by", seed.Karin.Email, "--modules", filepath.Join(dir, "none.csv")}, "nothing was changed", ""},
		"empty":         {on, []string{"--by", seed.Karin.Email, "--modules", file("empty.csv", nil)}, "is empty", ""},
		"too large":     {on, []string{"--by", seed.Karin.Email, "--modules", file("large.csv", make([]byte, 5<<20))}, "larger than 4 MB", ""},
		"wrong header":  {on, []string{"--by", seed.Karin.Email, "--offerings", header}, "a file cannot be read", "offerings.csv:1 module_external_id: The column module_external_id is missing"},
		"no database":   {map[string]string{"SCHULKERN_FEATURES": "epochs"}, args, "SCHULKERN_DB_URL is required", ""},
		"wrong address": {map[string]string{"SCHULKERN_FEATURES": "epochs", "SCHULKERN_DB_URL": "postgres://nobody@127.0.0.1:1/none"}, args, "the database cannot be reached", ""},
	} {
		out, err := c.with(tc.env, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(out, tc.out) || tc.out == "" && out != "" {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
	if after := state(); after != before {
		t.Errorf("state %q, before %q", after, before)
	}
}
