package adapters

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ExportSink is the way out of the data (ADR-24, adapters; REQ-TECH-SYS-011; UJ-13.S3, UJ-17.S42, E19): a file leaves
// as a download and every download is one row of the history (export_runs): who, when, what, how many rows and, when
// the office exported although a warning stood, the override with its reason. The rows of a file come from the
// feature that owns the data; the sink only writes them as CSV and keeps the history. A target that posts the file
// joins with its phase.

// The kinds of export the history knows.
const (
	ExportParticipantsCSV = "PARTICIPANTS_CSV"
	ExportParticipantsPDF = "PARTICIPANTS_PDF"
	ExportEnrolmentsCSV   = "ENROLMENTS_CSV"
	ExportTeacherYearCSV  = "TEACHER_YEAR_CSV"
	// ExportMealLinesCSV are the lunch lines of a month for the school's accounting (slice 3A.6); its label is the month, "2026-11".
	ExportMealLinesCSV   = "MEAL_LINES_CSV"
	ExportYearReportsPDF = "YEAR_REPORTS_PDF"
)

// ExportRun is one row of the history. Subject is the offering or epoch ID, Label its title as the history
// shows it (no names of people: for the list of a teacher Subject is her account and Label the period); By is the user who downloaded it.
type ExportRun struct {
	ID       string
	Kind     string
	Subject  string
	Label    string
	Rows     int
	By       string
	ByName   string
	At       time.Time
	Override bool
	Reason   string
}

// ExportDB is what the sink needs: a transaction or a pool.
type ExportDB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ErrExportRun is the error of a row without kind, label or reason of an override.
var ErrExportRun = errors.New("adapters: an export run needs a kind and a label, and an override a reason")

// RecordExport writes one row of the history in the caller's transaction. now is the instant of the injected clock.
func RecordExport(ctx context.Context, db ExportDB, now time.Time, r ExportRun) error {
	_, err := RecordExportID(ctx, db, now, r)
	return err
}

// RecordExportID is RecordExport for an export whose lines name it: it returns the ID of the run.
func RecordExportID(ctx context.Context, db ExportDB, now time.Time, r ExportRun) (string, error) {
	if r.Kind == "" || r.Label == "" || r.Override != (r.Reason != "") {
		return "", ErrExportRun
	}
	rows, err := db.Query(ctx, `
		INSERT INTO export_runs (kind, subject_id, subject_label, row_count, exported_by, exported_at, override, override_reason)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, NULLIF($5, '')::uuid, $6, $7, NULLIF($8, '')) RETURNING export_id::text`,
		r.Kind, r.Subject, r.Label, r.Rows, r.By, now, r.Override, r.Reason)
	if err != nil {
		return "", fmt.Errorf("adapters: recording an export: %w", err)
	}
	id, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("adapters: recording an export: %w", err)
	}
	return id, nil
}

// ExportHistory lists the newest downloads first, those of the given kinds or, without one, all.
func ExportHistory(ctx context.Context, db ExportDB, limit int, kinds ...string) ([]ExportRun, error) {
	if kinds == nil {
		kinds = []string{}
	}
	rows, err := db.Query(ctx, `
		SELECT x.export_id::text, x.kind, coalesce(x.subject_id::text, ''), x.subject_label, x.row_count,
		       coalesce(x.exported_by::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''), x.exported_at,
		       x.override, coalesce(x.override_reason, '')
		FROM export_runs x LEFT JOIN users u ON u.user_id = x.exported_by
		WHERE cardinality($2::text[]) = 0 OR x.kind = ANY($2::text[])
		ORDER BY x.exported_at DESC, x.export_id DESC LIMIT $1`, limit, kinds)
	if err != nil {
		return nil, fmt.Errorf("adapters: reading the export history: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExportRun, error) {
		var x ExportRun
		err := r.Scan(&x.ID, &x.Kind, &x.Subject, &x.Label, &x.Rows, &x.By, &x.ByName, &x.At, &x.Override, &x.Reason)
		return x, err
	})
}

// utf8BOM opens every CSV so that a spreadsheet reads the umlauts as UTF-8.
const utf8BOM = "\xef\xbb\xbf"

// IDColumn is the column that is written as it is: an external ID must round-trip into the other system, so it is
// never prefixed by the formula guard (an ID is not typed by a person but comes from that system).
const IDColumn = "external_id"

// WriteCSV writes a header and rows as UTF-8 CSV with a byte order mark, "," as the separator (a deliberate choice: the
// roster files and every tool read it, and a quoted cell survives a spreadsheet's own locale) and a line feed (RFC 4180
// quoting). A cell that a spreadsheet would read as a formula (after leading blanks it starts with =, + , - or @, or it
// starts with a tab or a carriage return) gets a leading apostrophe, so a name cannot run as one; the column external_id
// is left as it is, and so is a plain number in one of the columns that the caller names as numbers (a credit of "-9.50" is an amount).
func WriteCSV(header []string, rows [][]string, numbers ...string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(utf8BOM)
	w := csv.NewWriter(&b)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range rows {
		cells := make([]string, len(r))
		for i, c := range r {
			if i < len(header) && (header[i] == IDColumn || slices.Contains(numbers, header[i]) && plainNumber.MatchString(c)) {
				cells[i] = c
			} else {
				cells[i] = safeCell(c)
			}
		}
		if err := w.Write(cells); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

var plainNumber = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

func safeCell(s string) string {
	t := strings.TrimLeft(s, " ")
	if t != "" && strings.ContainsRune("=+-@\t\r", rune(t[0])) {
		return "'" + s
	}
	return s
}
