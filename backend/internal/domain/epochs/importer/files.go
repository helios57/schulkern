// Package importer is the catalog import of the epochs feature (slice 2E.4; REQ-CUST-ACAD-022, REQ-TECH-SYS-011; UJ-17.S48,
// E23, E24): a kind ("catalog") of the core's import runner. The existing modules and offerings come from two CSV files,
// modules.csv and offerings.csv, once: a dry run compares them with the catalog and the school's settings and names every
// problem by file, line and column; the commit creates the modules with generated codes and the offerings as drafts in one
// transaction, tells every teacher named in the files once and stores the report. A row whose external_id exists is
// skipped and never updated. The files are untrusted input: size, rows and encoding are capped, every value is checked,
// nothing is read for anyone but the school admin, and the dry run changes nothing.
package importer

import (
	"crypto/sha256"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The kind of the run in sync_runs and the source of the external IDs of what the import creates.
const (
	Kind   = "catalog"
	Source = "catalog-csv"
)

// The two files.
const (
	FileModules   = "modules.csv"
	FileOfferings = "offerings.csv"
)

// MaxFileBytes is the largest file; both travel in one message, which wsgrpc caps at 256 KiB (AGENTS.md §5).
const MaxFileBytes = 120 << 10

// ModuleColumns and OfferingColumns are the fixed headers; the optional ones may be left out of the file.
var (
	ModuleColumns = []string{"external_id", "title", "subject", "kind", "weekly_hours", "description", "completion_criteria", "learning_goals",
		"additional_info", "owner_external_id"}
	moduleOptional = map[string]bool{"completion_criteria": true, "learning_goals": true, "additional_info": true, "owner_external_id": true}

	OfferingColumns = []string{"external_id", "module_external_id", "epoch", "group", "topic", "weekday", "first_window", "last_window", "own_start",
		"own_end", "time_grid", "room", "teacher_external_ids", "workload_ws", "pass_mark", "min", "max"}
	offeringOptional = map[string]bool{"group": true, "topic": true, "weekday": true, "first_window": true, "last_window": true, "own_start": true,
		"own_end": true, "time_grid": true, "room": true, "teacher_external_ids": true, "workload_ws": true, "pass_mark": true, "min": true, "max": true}
)

// The codes of the problems (CatalogImportIssue.code); "exists" is no problem but a row that was skipped.
const (
	codeExists         = "exists"
	codeIDMissing      = "id_missing"
	codeIDDuplicate    = "id_duplicate"
	codeValueMissing   = "value_missing"
	codeValueTooLong   = "value_too_long"
	codeKindInvalid    = "kind_invalid"
	codeHoursInvalid   = "hours_invalid"
	codeSubjectUnknown = "subject_unknown"
	codeOwnerUnknown   = "owner_unknown"
	codeModuleUnknown  = "module_unknown"
	codeModuleArchived = "module_archived"
	codeEpochUnknown   = "epoch_unknown"
	codeEpochMixed     = "epoch_mixed"
	codeOwnerLocked    = "owner_locked"
	codeWeekdayInvalid = "weekday_invalid"
	codeWindowUnknown  = "window_unknown"
	codeTimeBoth       = "time_both"
	codeTimeInvalid    = "time_invalid"
	codeOfferNeedsTime = "offer_needs_time"
	codeGridUnknown    = "grid_unknown"
	codeRoomUnknown    = "room_unknown"
	codeTeacherUnknown = "teacher_unknown"
	codeTeacherLocked  = "teacher_locked"
	codeTeacherCount   = "teacher_count"
	codeNumberInvalid  = "number_invalid"
)

// The longest detail a problem keeps (sync_issues.detail).
const maxDetail = 200

// detail shortens a value for a problem, by characters.
func detail(v string) string {
	if utf8.RuneCountInString(v) <= maxDetail {
		return v
	}
	return string([]rune(v)[:maxDetail])
}

// fingerprint identifies the two files of a dry run: the commit must get the same bytes.
func fingerprint(modules, offerings []byte) []byte {
	h := sha256.New()
	for _, f := range [][]byte{modules, offerings} {
		h.Write([]byte(strconv.Itoa(len(f)) + ":"))
		h.Write(f)
	}
	return h.Sum(nil)
}

var decimal = regexp.MustCompile(`^[0-9]{1,2}([.,][0-9])?$`)

// tenths reads a number of WS ("1.5", "1,5", "2") in tenths; it must be a multiple of half a WS from 0.5 to 99.5 (the form's rule).
func tenths(v string) (int, bool) {
	if !decimal.MatchString(v) {
		return 0, false
	}
	whole, frac, _ := strings.Cut(strings.Replace(v, ",", ".", 1), ".")
	w, _ := strconv.Atoi(whole)
	f := 0
	if frac != "" {
		f, _ = strconv.Atoi(frac)
	}
	n := w*10 + f
	return n, n >= 5 && n <= 995 && n%5 == 0
}

// number reads a whole number from lo to hi.
func number(v string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= lo && n <= hi && strconv.Itoa(n) == v
}

// weekdays are the names of the days a file may use (Monday is 1); the first two letters are the school's own.
var weekdays = map[string]int{
	"mo": 1, "di": 2, "mi": 3, "do": 4, "fr": 5, "1": 1, "2": 2, "3": 3, "4": 4, "5": 5,
	"mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5,
}

// weekdayName is a day as the problems name it ("Mo").
var weekdayName = [...]string{"", "Mo", "Di", "Mi", "Do", "Fr"}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// goals splits the learning goals of a cell: one goal per "|".
func goals(v string) []string {
	var out []string
	for _, g := range strings.Split(v, "|") {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}
