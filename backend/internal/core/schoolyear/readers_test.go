package schoolyear_test

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

// allowed are the files that read or write academic_years itself, with how many times and why a year in preparation is no danger there. Every
// other question ("which year is today's", "which comes next", "which ended last") reads the view released_years, where a year in preparation
// does not exist (REQ-CUST-GOV-062; docs/architecture/SCHOOL-YEAR.md §2). A new query fails here until it does, or stands here with its reason.
var allowed = map[string]struct {
	n   int
	why string
}{
	"internal/core/people/classes_admin.go":            {1, "whether the year of a class, by its ID, is over; the form is the school admin's"},
	"internal/core/people/level.go":                    {1, "the year of the class in which she is enrolled today"},
	"internal/core/people/people.go":                   {1, "AddYear writes a released year"},
	"internal/core/people/source.go":                   {1, "the year of a class the import read from a released year, by its ID"},
	"internal/core/dates/dates.go":                     {2, "the years a reader may know of (the one in preparation is the office's and theirs who have its dates early), and the days of a year by its ID"},
	"internal/core/letters/confirmations.go":           {1, "the name of the year of a confirmation the office has decided about"},
	"internal/core/settings/places.go":                 {1, "whether the year of a date is over"},
	"internal/core/settings/settings.go":               {7, "the days of a year by its ID, and the school admin's form of the current and the next year; the RPC leaves the next one out for others"},
	"internal/domain/epochs/catalog/epochs.go":         {5, "a year by its ID, its lock, the list for staff, and the next year with whether it is released (staffReads)"},
	"internal/domain/epochs/catalog/year.go":           {2, "the days of a year by its ID, once it is open"},
	"internal/domain/epochs/plans/bands.go":            {2, "the year of a plan's epoch by its ID, and the one before it"},
	"internal/domain/epochs/plans/coach.go":            {1, "the days of the year of a plan's epoch, by its ID"},
	"internal/domain/epochs/plans/removal.go":          {1, "the year of an enrolment, which exists only in a released one"},
	"internal/domain/epochs/plans/unlock.go":           {2, "the name of a year by its ID"},
	"internal/domain/epochs/plans/unlock_many.go":      {1, "the name of a year by its ID"},
	"internal/domain/epochs/surveys/surveys.go":        {1, "the name of the year of a survey's epoch"},
	"internal/domain/learning/yearreport/family.go":    {2, "the year of a report"},
	"internal/domain/learning/yearreport/prints.go":    {2, "the first day of a year by its ID; the name of the year of a print"},
	"internal/domain/learning/yearreport/reports.go":   {1, "the years of the reports of a child"},
	"internal/domain/learning/yearreport/report.go":    {1, "the year of the class of an enrolment"},
	"internal/domain/learning/yearreport/template.go":  {3, "a year by its ID, one in preparation for the office alone, or the last released one; the name of a template's year"},
	"internal/domain/learning/yearreport/templates.go": {1, "the names of the templates' years, for the school admin"},
	"internal/domain/meals/year.go":                    {1, "how far the days of a year can move: to the next one, whether it is released or not"},
	"internal/seed/demo_dates.go":                      {1, "the year of now, by its name"},
	"internal/seed/demo_onsite.go":                     {1, "the classes of the year that has begun"},
	"internal/seed/demo_reports.go":                    {2, "the first year, and the one it writes before it"},
	"internal/seed/demo.go":                            {1, "the reset deletes every year"},
	"internal/seed/demo_tworoles.go":                   {1, "the year of a class by its ID"},
	"internal/seed/epochs.go":                          {1, "the year the seed has written"},
	"internal/seed/year.go":                            {1, "the year the seed has written"},
	"cmd/schulkern-e2e/server/schoolyear.go":           {1, "the test build releases a year for a journey, until slice 11A.2d"},
	"cmd/schulkern-e2e/server/fresh.go":                {1, "the years of the fixture"},
	"cmd/schulkern-e2e/server/harness.go":              {1, "a test asks for the year it has planned"},
	"cmd/schulkern-e2e/server/quiet_leak.go":           {1, "a leak test asks with the years of the fixture"},
	"cmd/schulkern-e2e/server/kept_leak.go":            {2, "a leak test asks with the years of the fixture"},
	"cmd/schulkern-e2e/server/walk.go":                 {6, "a leak test asks with the years of the fixture"},
	"cmd/schulkern-e2e/server/walk_commands.go":        {1, "a leak test asks with the years of the fixture"},
	"cmd/schulkern-e2e/server/schoolyear_leak.go":      {1, "a leak test asks with the years of the fixture"},
}

var years = regexp.MustCompile(`\bacademic_years\b`)

func TestNobodyElseReadsSchoolYears(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	found := map[string]int{}
	for _, dir := range []string{"internal", "cmd", "tools"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "internal/core/schoolyear/") || strings.HasPrefix(rel, "internal/gen/") {
				return nil
			}
			src, err := os.ReadFile(path)
			for line := range strings.Lines(string(src)) {
				if code := strings.TrimSpace(line); !strings.HasPrefix(code, "//") {
					found[rel] += len(years.FindAllString(code, -1))
				}
			}
			if found[rel] == 0 {
				delete(found, rel)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(found)) {
		if want := allowed[file].n; found[file] != want {
			t.Errorf("%s names academic_years %d times, %d are listed: ask released_years, or list the query with its reason", file, found[file], want)
		}
	}
	for file := range allowed {
		if found[file] == 0 {
			t.Errorf("%s names academic_years no more: take it off the list", file)
		}
	}
}

// The same for the functions and views of the database.
func TestNobodyElseReadsSchoolYears_sql(t *testing.T) {
	why := map[string]string{
		"year_released":     "the question itself",
		"released_years":    "the answer for everybody else",
		"logins_gone_from":  "only the previous binary asks it (0472), and it looks for years with enrolments",
		"bus_rides":         "how long an agreement holds; its days are school_days, which knows released years only",
		"year_base_day":     "the year before the one that is prepared",
		"year_enrolments":   "a year by its ID, released or prepared",
		"staff_works":       "where the staff work for a released part, by the children of the year in preparation too",
		"prepare_year":      "writes the preparation",
		"year_groups_arise": "writes the preparation",
	}
	rows, err := testfx.NewPool(t).Query(context.Background(), `
		SELECT p.proname::text, p.prosrc FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public' AND p.prosrc ~ '\macademic_years\M'
		UNION ALL SELECT viewname::text, definition FROM pg_views WHERE schemaname = 'public' AND definition ~ '\macademic_years\M'`)
	if err != nil {
		t.Fatal(err)
	}
	var name, src string
	got := map[string]bool{}
	if _, err := pgx.ForEachRow(rows, []any{&name, &src}, func() error { got[name] = true; return nil }); err != nil {
		t.Fatal(err)
	}
	for name := range got {
		if why[name] == "" {
			t.Errorf("the function or view %s reads academic_years: ask released_years, or list it with its reason", name)
		}
	}
	for name := range why {
		if !got[name] {
			t.Errorf("%s reads academic_years no more: take it off the list", name)
		}
	}
}

// Every table that hangs on a school year is named here with what happens to it when a year in preparation is removed, so a new one is decided on
// and nothing somebody planned goes without a word.
func TestWhatHangsOnAYear(t *testing.T) {
	s := newSuite(t)
	keeps := "keeps the year (schoolyear.Keeps)"
	database := "keeps the year (the key of the database)"
	goes := "part of the preparation: goes with it"
	want := map[string]string{
		"year_student_choices": goes, "year_class_moves": goes, "classes": goes,
		"year_parts":      "what the team sees of the preparation: goes with it",
		"school_holidays": "goes with the year, and the question before the click names the number",
		"epochs":          keeps, "epoch_year_settings": keeps, "year_summaries": keeps, "year_general_texts": keeps,
		"school_dates": keeps, "date_letters": "the ticks of the previous binary", "date_letter_receipts": keeps,
		"school_date_years":     "a text of the letter keeps the year (dates.HasDates); that the dates are released goes with it",
		"school_date_imports":   "goes with the holidays it is about",
		"year_report_templates": keeps, "year_reports": keeps, "year_report_prints": keeps, "year_report_reminders": keeps,
		"chores": database, "commune_confirmations": database,
		"commune_preparations": "on which day its confirmations were prepared: says nothing without the year",
	}
	for _, name := range strings.Split(s.text(`SELECT string_agg(DISTINCT c.conrelid::regclass::text || ' ' || c.confdeltype::text, ',') FROM pg_constraint c WHERE c.confrelid = 'academic_years'::regclass AND c.contype = 'f'`), ",") {
		table, onDelete, _ := strings.Cut(name, " ")
		if want[table] == "" && onDelete == "c" {
			t.Errorf("%s goes with the school year: say what happens to it when the year is removed", table)
		}
		if want[table] == database && onDelete == "c" {
			t.Errorf("%s no longer keeps the year", table)
		}
		delete(want, table)
	}
	if len(want) != 0 {
		t.Errorf("no table of a school year any more: %v", want)
	}
}
