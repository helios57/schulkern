package importer_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/importer"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The catalog import against a clone of the fixtures (REQ-CUST-ACAD-022; UJ-17.E68 to E70): synthetic rows only.

const (
	modulesHeader   = "external_id;title;subject;kind;weekly_hours;description;completion_criteria;learning_goals;additional_info;owner_external_id\n"
	offeringsHeader = "external_id;module_external_id;epoch;group;topic;weekday;first_window;last_window;own_start;own_end;time_grid;room;teacher_external_ids;workload_ws;pass_mark;min;max\n"
)

// karin is the school admin of the fixtures.
const karin = "karin.tobler@example.ch"

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	adID string
	clk  *clocktest.FakeClock
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{t: t, pool: testfx.NewPool(t), clk: clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))}
	s.adID = s.str(`SELECT user_id::text FROM users WHERE email = $1`, karin)
	return s
}

func (s *site) str(sql string, args ...any) string {
	s.t.Helper()
	var v string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (s *site) run(m, o string, dryRun bool) (*importer.Report, error) {
	return importer.Run(context.Background(), s.pool, s.clk.Now(), karin, importer.Files{Modules: []byte(m), Offerings: []byte(o)}, dryRun)
}

func (s *site) dry(m, o string) *importer.Report {
	s.t.Helper()
	got, err := s.run(m, o, true)
	if err != nil && !errors.Is(err, importer.ErrUnusable) {
		s.t.Fatal(err)
	}
	return got
}

// unusable is whether a modules.csv is refused as a whole.
func (s *site) unusable(m string) bool {
	_, err := s.run(m, "", false)
	return errors.Is(err, importer.ErrUnusable)
}

func (s *site) apply(m, o string) *importer.Report {
	s.t.Helper()
	got, err := s.run(m, o, false)
	if err != nil {
		s.t.Fatal(err)
	}
	return got
}

// problems are the issues of a run as "file:line:column:code".
func problems(r *importer.Report) []string {
	var out []string
	for _, i := range r.Issues {
		out = append(out, fmt.Sprintf("%s:%d:%s:%s", i.File, i.Line, i.Column, i.Code))
	}
	return out
}

// The example files of OPERATIONS-AND-DEPLOYMENT §5: a realistic mix with two bad module rows and six bad offerings.
//
//go:embed testdata/modules.csv
var sampleModules string

//go:embed testdata/offerings.csv
var sampleOfferings string

func files() (string, string) { return sampleModules, sampleOfferings }

func TestImport_dryRunChangesNothing(t *testing.T) {
	s := newSite(t)
	m, o := files()
	before := s.count(`SELECT (SELECT count(*) FROM modules) + (SELECT count(*) FROM module_offerings)`)
	run := s.dry(m, o)
	if s.count(`SELECT (SELECT count(*) FROM modules) + (SELECT count(*) FROM module_offerings)`) != before {
		t.Fatal("a dry run changed the catalog")
	}
	if c := run.Modules; c.Rows != 5 || c.Created != 3 || c.Existing != 0 || c.Errors != 2 {
		t.Errorf("modules = %v", c)
	}
	if c := run.Offerings; c.Rows != 9 || c.Created != 3 || c.Errors != 6 {
		t.Errorf("offerings = %v", c)
	}
	want := []string{
		"modules.csv:5:kind:kind_invalid", "modules.csv:6:subject:subject_unknown",
		"offerings.csv:5:teacher_external_ids:teacher_unknown", "offerings.csv:6:room:room_unknown", "offerings.csv:7:epoch:epoch_unknown",
		"offerings.csv:8:first_window:window_unknown", "offerings.csv:9:module_external_id:module_unknown", "offerings.csv:10:first_window:time_both",
	}
	if got := problems(run); !slices.Equal(got, want) {
		t.Errorf("problems = %v\nwant %v", got, want)
	}
	for _, i := range run.Issues {
		if i.Code == "subject_unknown" && i.Detail != "Astronomie" || i.Code == "teacher_unknown" && i.Detail != "P-99" || i.Code == "room_unknown" && i.Detail != "Zimmer 99" {
			t.Errorf("detail of %s = %q", i.Code, i.Detail)
		}
	}
}

func TestImport_commitOnceAndNotices(t *testing.T) {
	s := newSite(t)
	m, o := files()
	lukas := s.str(`SELECT user_id::text FROM users WHERE external_id = 'P-104'`)
	done := s.apply(m, o)
	if done.Epoch != 3 || done.Told != 3 {
		t.Fatalf("done = %+v", done)
	}
	// Three modules with the codes of their subject prefixes, the owner from the file, else the school admin.
	var codes []string
	rows, err := s.pool.Query(context.Background(), `SELECT code FROM modules WHERE external_source = 'catalog-csv' ORDER BY external_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		codes = append(codes, c)
	}
	rows.Close()
	if len(codes) != 3 || !strings.HasPrefix(codes[0], "MAT-") || !strings.HasPrefix(codes[1], "WER-") || !strings.HasPrefix(codes[2], "MOD-") {
		t.Fatalf("codes = %v", codes)
	}
	if s.str(`SELECT owner_user_id::text FROM modules WHERE external_id = 'M-1'`) != lukas || s.str(`SELECT owner_user_id::text FROM modules WHERE external_id = 'M-2'`) != s.adID {
		t.Error("owners")
	}
	if got := s.str(`SELECT array_to_string(learning_goals, ',') FROM modules WHERE external_id = 'M-1'`); got != "Ziel a,Ziel b" {
		t.Errorf("goals = %q", got)
	}
	// Three drafts: O-1 with two teachers, a room, a topic and places; O-2 with its own time; O-3 without a time.
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE external_source = 'catalog-csv' AND status = 'DRAFT' AND row_version = 1`); n != 3 {
		t.Fatalf("drafts = %d", n)
	}
	if s.count(`SELECT count(*) FROM module_offerings o JOIN module_offering_teachers t USING (offering_id) WHERE o.external_id = 'O-1' AND ((t.lead AND t.user_id::text = $1) OR NOT t.lead)`, lukas) != 2 {
		t.Error("teachers of O-1")
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE external_id = 'O-2' AND starts_at = '13:45' AND ends_at = '15:15' AND weekday = 2 AND first_window IS NULL`) != 1 ||
		s.count(`SELECT count(*) FROM module_offerings WHERE external_id = 'O-3' AND weekday IS NULL`) != 1 ||
		s.count(`SELECT count(*) FROM module_offerings WHERE external_id = 'O-1' AND topic = 'Planeten' AND max_participants = 12 AND min_participants = 4 AND pass_percent = 60 AND workload_ws = 1.5 AND group_label = 'G1' AND room_id IS NOT NULL`) != 1 {
		t.Error("offering fields")
	}
	// One notice per named teacher: Lukas 1 (O-1), P-105 1 (second teacher of O-1), P-101 1 (O-2); O-3 names nobody.
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.offerings_imported'`); n != 3 {
		t.Errorf("notices = %d", n)
	}
	if got := s.told(); !slices.Equal(got, []string{"Lukas Meier", "Miriam Hofer", "Petra Lang"}) {
		t.Errorf("told = %v", got)
	}
}

// told are the names of the teachers who got a notice, in order.
func (s *site) told() []string {
	s.t.Helper()
	return strings.Split(s.str(`SELECT coalesce(string_agg(u.first_name || ' ' || u.last_name, ',' ORDER BY u.first_name), '')
		FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'epochs.offerings_imported'`), ",")
}

// UJ-17.E23: the same files again create nothing, update nothing and list each present row as skipped.
func TestImport_secondRunSkips(t *testing.T) {
	s := newSite(t)
	m, o := files()
	s.apply(m, o)
	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET description = 'Von Hand', row_version = row_version + 1 WHERE external_id = 'M-1'`); err != nil {
		t.Fatal(err)
	}
	run := s.dry(m, o)
	if c := run.Modules; c.Created != 0 || c.Existing != 3 || c.Errors != 2 {
		t.Errorf("modules = %v", c)
	}
	if c := run.Offerings; c.Created != 0 || c.Existing != 3 || c.Errors != 6 {
		t.Errorf("offerings = %v", c)
	}
	skipped := 0
	for _, i := range run.Issues {
		if i.Code == "exists" {
			skipped++
		}
	}
	if skipped != 6 {
		t.Errorf("skipped = %d", skipped)
	}
	before := s.count(`SELECT (SELECT count(*) FROM modules) + (SELECT count(*) FROM module_offerings) + (SELECT count(*) FROM notifications)`)
	if done := s.apply(m, o); done.Told != 0 {
		t.Fatalf("second: %+v", done)
	}
	if s.count(`SELECT (SELECT count(*) FROM modules) + (SELECT count(*) FROM module_offerings) + (SELECT count(*) FROM notifications)`) != before {
		t.Error("the second run wrote")
	}
	if s.str(`SELECT description FROM modules WHERE external_id = 'M-1'`) != "Von Hand" {
		t.Error("an existing module was updated")
	}
}

// A file without a required column, no file, one that is too large and nobody who may import are refused, and nothing is written.
func TestImport_refusals(t *testing.T) {
	s := newSite(t)
	m, o := files()
	run, err := s.run(m, strings.Replace(o, "module_external_id;", "", 1), false)
	if !errors.Is(err, importer.ErrUnusable) || !slices.Contains(problems(run), "offerings.csv:1:module_external_id:missing_column") {
		t.Fatalf("a missing column: %+v, %v", run, err)
	}
	for name, f := range map[string]importer.Files{"none": {}, "modules": {Modules: make([]byte, importer.MaxFileBytes+1)}, "offerings": {Offerings: make([]byte, importer.MaxFileBytes+1)}} {
		if _, err := importer.Run(context.Background(), s.pool, s.clk.Now(), karin, f, false); !errors.Is(err, importer.ErrFiles) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, by := range []string{"", "niemand@example.ch", "lukas.meier@example.ch", "andrea.brunner@example.ch"} {
		if _, err := importer.Run(context.Background(), s.pool, s.clk.Now(), by, importer.Files{Modules: []byte(m)}, false); !errors.Is(err, importer.ErrNoAdmin) {
			t.Errorf("%q: %v", by, err)
		}
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.adID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.run(m, o, false); !errors.Is(err, importer.ErrNoAdmin) {
		t.Errorf("a locked school admin: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM modules WHERE external_source = 'catalog-csv'`); n != 0 {
		t.Errorf("%d modules", n)
	}
}

// The rows of a file are untrusted: bad encoding, NUL bytes, too many rows, a missing, a repeated and a short row.
func TestImport_untrustedFiles(t *testing.T) {
	s := newSite(t)
	for name, data := range map[string]string{"encoding": modulesHeader + "M-1;T\xff;;GUIDED;1;D;;;;\n", "nul": modulesHeader + "M-1;T\x00;;GUIDED;1;D;;;;\n"} {
		run := s.dry(data, "")
		if !s.unusable(data) || run.Issues[0].Code != "encoding" || run.Issues[0].Line != 0 {
			t.Errorf("%s: %v", name, run)
		}
	}
	var many strings.Builder
	many.WriteString(modulesHeader)
	for i := 0; i < 2001; i++ {
		fmt.Fprintf(&many, "R-%d;T;;GUIDED;1;D;;;;\n", i)
	}
	if run := s.dry(many.String(), ""); !s.unusable(many.String()) || run.Issues[0].Code != "too_many_rows" {
		t.Errorf("rows: %v", run)
	}
	rows := modulesHeader + ";Ohne ID;;GUIDED;1;D;;;;\nM-1;Eins;;GUIDED;1;D;;;;\nM-1;Nochmal;;GUIDED;1;D;;;;\nM-2;Kurz\nM-3;" + strings.Repeat("t", 121) + ";;STUDY_TIME;3;D;;;;x\n"
	run := s.dry(rows, "")
	want := []string{"modules.csv:2:external_id:id_missing", "modules.csv:4:external_id:id_duplicate", "modules.csv:5::columns", "modules.csv:6:title:value_too_long", "modules.csv:6:weekly_hours:hours_invalid", "modules.csv:6:owner_external_id:owner_unknown"}
	got := problems(run)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) || run.Modules.Created != 1 || run.Modules.Errors != 4 || run.Offerings != nil {
		t.Errorf("problems = %v\nwant %v\n%v", got, want, run.Modules)
	}
	// A formula in a text is stored as text (the exports guard their cells); nothing runs.
	m := modulesHeader + "M-1;=1+1;;GUIDED;1;@x;;;;\n"
	if done := s.apply(m, ""); done.Modules.Created != 1 {
		t.Fatalf("formula: %+v", done)
	}
}

// Optional columns, a time grid, goals, a fall-back lead teacher and offerings of modules of an earlier import.
func TestImport_gridsAndEarlierModules(t *testing.T) {
	s := newSite(t)
	for _, q := range []string{
		`INSERT INTO time_grids (name, level_id) SELECT 'Raster Zwei', level_id FROM school_levels ORDER BY level_id LIMIT 1`,
		`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) SELECT time_grid_id, 1, 1, '08:10', '09:40', 'MODULE' FROM time_grids WHERE name = 'Raster Zwei'`,
	} {
		if _, err := s.pool.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	m := modulesHeader + "M-1;Eins;Werken;SELF;2;Text;;;;P-104\n"
	s.apply(m, "")
	o := offeringsHeader + "O-1;M-1;2;;;;;;;;;;;;;;\n" + "O-2;M-1;2;;;Mo;1;;;;Raster Zwei;;;;;;\n" + "O-3;M-1;2;;;;;;;;Unbekannt;;;;;;\n" + "O-4;M-1;2;;;Mo;1;;;;;;P-101|P-101|P-102;;;;\n" + "O-5;M-1;2;;;;;;;;;;;;;5;3\n" + "O-6;M-1;2;;;Di;;;;;;;;0.7;101;;\n"
	run := s.dry("", o)
	if run.Modules != nil || run.Offerings.Created != 2 || run.Offerings.Errors != 4 {
		t.Fatalf("run = %v", run)
	}
	got := problems(run)
	want := []string{"offerings.csv:4:time_grid:grid_unknown", "offerings.csv:5:teacher_external_ids:teacher_count", "offerings.csv:6:min:number_invalid",
		"offerings.csv:7:weekday:time_invalid", "offerings.csv:7:workload_ws:hours_invalid", "offerings.csv:7:pass_mark:number_invalid"}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("problems = %v\nwant %v", got, want)
	}
	s.apply("", o)
	if got := s.told(); !slices.Equal(got, []string{"Lukas Meier"}) {
		t.Errorf("no teacher is named, so the owner of the module is told: %v", got)
	}
	// Without a named teacher the module's owner teaches the draft; the second grid is kept.
	lukas := s.str(`SELECT user_id::text FROM users WHERE external_id = 'P-104'`)
	if s.count(`SELECT count(*) FROM module_offerings o JOIN module_offering_teachers t USING (offering_id) WHERE o.external_id = 'O-1' AND t.user_id::text = $1 AND t.lead`, lukas) != 1 {
		t.Error("fall-back teacher")
	}
	if s.count(`SELECT count(*) FROM module_offerings o JOIN time_grids g ON g.time_grid_id = o.grid_id WHERE o.external_id = 'O-2' AND g.name = 'Raster Zwei'`) != 1 {
		t.Error("grid")
	}
}

// A failure while writing rolls everything back: no module, no offering, no notice.
func TestImport_commitIsOneTransaction(t *testing.T) {
	s := newSite(t)
	m, o := files()
	for _, q := range []string{
		`CREATE FUNCTION boom() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.external_id = 'O-3' THEN RAISE EXCEPTION 'boom'; END IF; RETURN NEW; END $$`,
		`CREATE TRIGGER boom BEFORE UPDATE ON module_offerings FOR EACH ROW EXECUTE FUNCTION boom()`,
	} {
		if _, err := s.pool.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	before := s.count(`SELECT (SELECT count(*) FROM modules) + (SELECT count(*) FROM module_offerings) + (SELECT count(*) FROM notifications)`)
	if _, err := s.run(m, o, false); err == nil {
		t.Fatal("the commit went through")
	}
	if s.count(`SELECT (SELECT count(*) FROM modules) + (SELECT count(*) FROM module_offerings) + (SELECT count(*) FROM notifications)`) != before {
		t.Error("a failed commit left rows")
	}
}

// Whichever statement of an import fails, nothing of it is left.
func TestImport_everyFailedStatement(t *testing.T) {
	s := newSite(t)
	pool, cut := testfx.Faulty(t, s.pool)
	const state = `SELECT concat_ws('/', (SELECT count(*) FROM modules), (SELECT count(*) FROM module_offerings), (SELECT count(*) FROM notifications), (SELECT count(*) FROM domain_events))`
	m, o := files()
	run := command.Runner{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cut.EveryStatement(t, s.pool, "an import", state, func() error {
		_, err := importer.Run(context.Background(), pool, s.clk.Now(), karin, importer.Files{Modules: []byte(m), Offerings: []byte(o)}, false)
		return run.Done("import", err)
	})
}

// What the operator reads: the counts, a column nobody knows, and each problem with its place and value.
func TestReport_write(t *testing.T) {
	s := newSite(t)
	m, o := files()
	var b strings.Builder
	if err := s.dry(m, o).Write(&b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"modules.csv: 5 rows, new 3, already there 0, errors 2\n", "offerings.csv: 9 rows, new 3, already there 0, errors 6\n", "Astronomie", "Zimmer 99"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q is not in\n%s", want, b.String())
		}
	}
}

// Two imports of the same files at the same time write once.
func TestImport_concurrentCommit(t *testing.T) {
	s := newSite(t)
	m, o := files()
	errs := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.run(m, o, false); errs <- err }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if n := s.count(`SELECT count(*) FROM modules WHERE external_source = 'catalog-csv'`); n != 3 {
		t.Errorf("modules = %d", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.offerings_imported'`); n != 3 {
		t.Errorf("notices = %d", n)
	}
}

// The module codes follow from the subject prefix like a module made in the form.
func TestImport_codeFromPrefix(t *testing.T) {
	s := newSite(t)
	last := s.count(`SELECT last_number FROM module_code_numbers WHERE prefix = 'WER'`)
	m := modulesHeader + "M-1;Eins;Werken;GUIDED;1;Text;;;;\n"
	s.apply(m, "")
	if got, want := s.str(`SELECT code FROM modules WHERE external_id = 'M-1'`), fmt.Sprintf("WER-%03d", last+1); got != want {
		t.Errorf("code = %s, want %s", got, want)
	}
}

// Every kind of problem of a single row is named with its column and code.
func TestImport_rowProblems(t *testing.T) {
	s := newSite(t)
	if _, err := s.pool.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE external_id = 'P-106'`); err != nil {
		t.Fatal(err)
	}
	long := func(n int) string { return strings.Repeat("a", n) }
	mods := map[string]string{
		"M-1;;;GUIDED;1;D;;;;":                    "title:value_missing",
		"M-1;T;;GUIDED;1;;;;;":                    "description:value_missing",
		"M-1;T;;GUIDED;1;" + long(4001) + ";;;;":  "description:value_too_long",
		"M-1;T;;GUIDED;1;D;" + long(2001) + ";;;": "completion_criteria:value_too_long",
		"M-1;T;;GUIDED;1;D;;;" + long(2001) + ";": "additional_info:value_too_long",
		"M-1;T;;GUIDED;1;D;;" + long(201) + ";;":  "learning_goals:value_too_long",
		"M-1;T;;GUIDED;1;D;;;;P-106":              "owner_external_id:owner_locked",
		"M-1;T;;GUIDED;0.3;D;;;;":                 "weekly_hours:hours_invalid",
		"M-1;T;;GUIDED;;D;;;;":                    "weekly_hours:hours_invalid",
		"M-1;T;;STUDY_TIME;1;D;;;;":               "weekly_hours:hours_invalid",
		"M-1;T;;OFFER;1;D;;;;":                    "weekly_hours:hours_invalid",
	}
	for row, want := range mods {
		run := s.dry(modulesHeader+row+"\n", "")
		if got := problems(run); len(got) != 1 || got[0] != "modules.csv:2:"+want {
			t.Errorf("%q: %v, want %s", row, got, want)
		}
	}
	m := modulesHeader + "M-1;T;;GUIDED;1;D;;;;\nM-2;S;;STUDY_TIME;;D;;" + strings.Repeat("g|", 16) + ";;\n"
	if got := problems(s.dry(m, "")); !slices.Equal(got, []string{"modules.csv:3:learning_goals:value_too_long"}) {
		t.Errorf("goals: %v", got)
	}
	s.apply(modulesHeader+"M-1;T;;GUIDED;1;D;;;;\nM-2;S;;STUDY_TIME;;D;;;;\n", "")
	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET archived_at = $1 WHERE external_id = 'M-1'`, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	offs := map[string]string{
		";M-2;3;;;;;;;;;;;;;;":                     "external_id:id_missing",
		"O-1;M-1;3;;;;;;;;;;;;;;":                  "module_external_id:module_archived",
		"O-1;;3;;;;;;;;;;;;;;":                     "module_external_id:module_unknown",
		"O-1;M-2;;;;;;;;;;;;;;;":                   "epoch:value_missing",
		"O-1;M-2;x;;;;;;;;;;;;;;":                  "epoch:epoch_unknown",
		"O-1;M-2;3;" + long(21) + ";;;;;;;;;;;;;":  "group:value_too_long",
		"O-1;M-2;3;;" + long(121) + ";;;;;;;;;;;;": "topic:value_too_long",
		"O-1;M-2;3;;;;;;;;;;P-106;;;;":             "teacher_external_ids:teacher_locked",
		"O-1;M-2;3;;;;;;;;;;;1;;;":                 "workload_ws:hours_invalid",
		"O-1;M-2;3;;;Mo;1;;09:00;10:00;;;;;;;":     "first_window:time_both",
		"O-1;M-2;3;;;;;;09:00;10:00;;;;;;;":        "weekday:weekday_invalid",
		"O-1;M-2;3;;;Mo;;;10:00;09:00;;;;;;;":      "own_start:time_invalid",
		"O-1;M-2;3;;;Mo;;;9:00;10:00;;;;;;;":       "own_start:time_invalid",
		"O-1;M-2;3;;;;1;;;;;;;;;;":                 "weekday:weekday_invalid",
		"O-1;M-2;3;;;Mo;;;;;;;;;;;":                "weekday:time_invalid",
		"O-1;M-2;3;;;Mo;;2;;;;;;;;;":               "first_window:window_unknown",
		"O-1;M-2;3;;;Mo;2;1;;;;;;;;;":              "first_window:window_unknown",
		"O-1;M-2;3;;;Mo;1;3;;;;;;;;;":              "first_window:window_unknown",
		"O-1;M-2;3;;;Mo;1;x;;;;;;;;;":              "first_window:window_unknown",
		"O-1;M-2;3;;;Fr;3;9;;;;;;;;;":              "first_window:window_unknown",
		"O-1;M-2;3;;;Xx;1;;;;;;;;;;":               "weekday:weekday_invalid",
		"O-1;M-2;3;;;;;;;;;;;;100.5;;":             "pass_mark:number_invalid",
		"O-1;M-2;3;;;;;;;;;;;;;0;":                 "min:number_invalid",
		"O-1;M-2;3;;;;;;;;;;;;;;1000":              "max:number_invalid",
	}
	for row, want := range offs {
		if got := problems(s.dry("", offeringsHeader+row+"\n")); len(got) == 0 || got[0] != "offerings.csv:2:"+want {
			t.Errorf("%q: %v, want %s", row, got, want)
		}
	}
	// A STUDY_TIME module takes no workload; a repeated ID of the offerings file is named.
	st := offeringsHeader + "O-1;M-2;3;;;;;;;;;;;;;;\nO-1;M-2;3;;;;;;;;;;;;;;\nO-2;M-2;3;;;;;;;;;;;2;;;\n"
	if got := problems(s.dry("", st)); !slices.Equal(got, []string{"offerings.csv:3:external_id:id_duplicate", "offerings.csv:4:workload_ws:hours_invalid"}) {
		t.Errorf("study time: %v", got)
	}
	// A module of the *Modulform Angebot* takes no workload and always has a fixed time (REQ-CUST-ACAD-007).
	angebot := modulesHeader + "M-9;Tanzen;;OFFER;;D;;;;\n"
	st = offeringsHeader + "O-1;M-9;3;;;;;;;;;;;;;;\nO-2;M-9;3;;;Mo;;;09:00;10:00;;;;2;;;\nO-3;M-9;3;;;Mo;;;09:00;10:00;;;;;;;\n"
	if got := problems(s.dry(angebot, st)); !slices.Equal(got, []string{"offerings.csv:2:weekday:offer_needs_time", "offerings.csv:3:workload_ws:hours_invalid"}) {
		t.Errorf("Angebot: %v", got)
	}
}

// With no school year, every epoch is unknown; a closed database is an error.
func TestImport_noYearAndDatabaseDown(t *testing.T) {
	s := newSite(t)
	_, o := files()
	if _, err := s.pool.Exec(context.Background(), `UPDATE academic_years SET period = daterange('2000-08-01', '2001-07-31')`); err != nil {
		t.Fatal(err)
	}
	if run := s.dry("", o); run.Offerings.Created != 0 {
		t.Errorf("created without a year: %v", run.Offerings)
	}
	s.pool.Close()
	if run, err := s.run("", o, true); err == nil || run != nil {
		t.Errorf("a closed database: %+v, %v", run, err)
	}
}

// A teacher named only as the owner of a module is told too (REQ-CUST-ACAD-022): she holds the drafts of her module,
// also those the file gives to another teacher; the importing admin is not told.
func TestImport_ownerIsTold(t *testing.T) {
	s := newSite(t)
	m := modulesHeader + "M-1;Eins;;GUIDED;1;D;;;;P-105\nM-2;Zwei;;GUIDED;1;D;;;;\n"
	o := offeringsHeader + "O-1;M-1;3;;;;;;;;;;;;;;\nO-2;M-1;3;;;;;;;;;;P-101;;;;\nO-3;M-2;3;;;;;;;;;;;;;;\n"
	s.apply(m, o)
	if got := s.told(); !slices.Equal(got, []string{"Miriam Hofer", "Petra Lang"}) {
		t.Errorf("told = %v", got)
	}
	owner := s.str(`SELECT user_id::text FROM users WHERE external_id = 'P-105'`)
	if s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.offerings_imported' AND user_id = $1::uuid`, owner) != 1 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.offerings_imported' AND user_id = $1::uuid`, s.adID) != 0 {
		t.Error("one notice for the owner, none for the admin")
	}
	if s.count(`SELECT count(*) FROM module_offerings o JOIN module_offering_teachers t USING (offering_id) WHERE o.external_id = 'O-1' AND t.lead AND t.user_id = $1::uuid`, owner) != 1 {
		t.Error("the owner leads the offering without a teacher")
	}
}

// The roster account owns an external ID: a non-roster account of the same ID never replaces it.
// @UJ-17.E70
func TestImport_rosterAccountWins(t *testing.T) {
	s := newSite(t)
	lukas := s.str(`SELECT user_id::text FROM users WHERE external_id = 'P-104'`)
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at, external_source, external_id)
		VALUES ('zweit@example.ch', 'Zweit', 'Konto', $1, 'ACTIVE', 'de-CH', $2, $2, 'other', 'P-104')`, int32(authz.RoleTeacher), s.clk.Now()); err != nil {
		t.Fatal(err)
	}
	m, o := files()
	s.apply(m, o)
	if s.str(`SELECT owner_user_id::text FROM modules WHERE external_id = 'M-1'`) != lukas {
		t.Error("the module went to the other account")
	}
}

// One import is one epoch: a row of another epoch than the first accepted one is a row problem.
// @UJ-17.E68
func TestImport_oneEpoch(t *testing.T) {
	s := newSite(t)
	m := modulesHeader + "M-1;Eins;;GUIDED;1;D;;;;\n"
	o := offeringsHeader + "O-1;M-1;3;;;;;;;;;;;;;;\nO-2;M-1;2;;;;;;;;;;;;;;\nO-3;M-1;3;;;;;;;;;;;;;;\n"
	run := s.dry(m, o)
	if got := problems(run); !slices.Equal(got, []string{"offerings.csv:3:epoch:epoch_mixed"}) || run.Offerings.Created != 2 || run.Offerings.Errors != 1 || run.Issues[0].Detail != "Epoche 2" {
		t.Errorf("run = %v %v", problems(run), run.Offerings)
	}
}

// A locked owner is a row problem in the module file, and so is the stored owner of an earlier module that teaches an
// offering with no teacher named; a named, active teacher leads it instead.
// @UJ-17.E69
func TestImport_ownerLocked(t *testing.T) {
	s := newSite(t)
	m := modulesHeader + "M-1;Eins;;GUIDED;1;D;;;;P-105\n"
	s.apply(m, "")
	if _, err := s.pool.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE external_id IN ('P-105', 'P-106')`); err != nil {
		t.Fatal(err)
	}
	if got := problems(s.dry(modulesHeader+"M-2;Zwei;;GUIDED;1;D;;;;P-106\n", "")); !slices.Equal(got, []string{"modules.csv:2:owner_external_id:owner_locked"}) {
		t.Errorf("module row: %v", got)
	}
	o := offeringsHeader + "O-1;M-1;3;;;;;;;;;;;;;;\nO-2;M-1;3;;;;;;;;;;P-101;;;;\n"
	run := s.dry("", o)
	if got := problems(run); !slices.Equal(got, []string{"offerings.csv:2:module_external_id:owner_locked"}) || run.Offerings.Created != 1 || run.Offerings.Errors != 1 {
		t.Errorf("offerings: %v %v", problems(run), run.Offerings)
	}
}

// Every code of a problem has a text, and a text leaves no placeholder behind.
func TestReport_everyCodeHasAText(t *testing.T) {
	src, err := os.ReadFile("files.go")
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"encoding", "missing_column", "columns", "too_many_rows"}
	for _, m := range regexp.MustCompile(`\bcode\w+\s+= "(\w+)"`).FindAllStringSubmatch(string(src), -1) {
		codes = append(codes, m[1])
	}
	if len(codes) < 25 {
		t.Fatalf("codes = %v", codes)
	}
	for _, c := range codes {
		text := importer.Issue{File: "modules.csv", Line: 7, Column: "title", Code: c, ExternalID: "M-1", Detail: "Wert"}.String()
		if rest, ok := strings.CutPrefix(text, "modules.csv:7 M-1 title: "); !ok || len(rest) < 15 || strings.Contains(rest, "{") {
			t.Errorf("%s: %q", c, text)
		}
	}
}
