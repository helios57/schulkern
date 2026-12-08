// Package adapters is the core's import runner (REQ-TECH-SYS-011, ADR-24; DATA-MODEL, Roster files):
// an upload is read, compared with the school's data in a dry run that changes nothing, stored with
// its report (sync_runs, sync_issues) and committed in one transaction. The first import kind is the
// roster (RosterSource CSV: students.csv and staff.csv), the same code path for the day-1 import and
// every later sync (REQ-CUST-GOV-009). Students and staff are matched only on external_id, guardians
// by email; valid rows apply, invalid rows become problems of the report; local corrections survive
// (people.WriteFromSource); a record missing from the files is marked, never deleted; records added
// by hand have no external ID and are never touched. A sync tells nobody personally (PROFILES §3).
package adapters

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// A table is one uploaded CSV file as the runner read it: the rows with their line numbers, the
// problems of the file and of single rows, and the columns it skipped.
type table struct {
	file      string
	separator rune
	// rows are the data rows that have the header's number of fields (the header is line 1).
	rows    []record
	count   int // every data row, also those with the wrong number of fields
	issues  []issue
	ignored []string
	// fatal is set when the file cannot be read at all: nothing of it can be compared or committed.
	fatal bool
}

type record struct {
	line   int
	values map[string]string
}

func (r record) get(column string) string { return strings.TrimSpace(r.values[column]) }

// issue is a problem by file, line and column; code names it (SyncIssue in adapters.proto).
type issue struct {
	file, column, code, externalID string
	line                           int
}

var bom = []byte("\xef\xbb\xbf")

// readTable reads a CSV file with the fixed header of its kind: columns are required unless
// optional, unknown columns are skipped and listed. UTF-8 only (a BOM is tolerated); the separator
// is ";" or ",", whichever the header line holds more of.
func readTable(file string, data []byte, columns []string, optional map[string]bool) table {
	t := table{file: file, separator: ';'}
	data = bytes.TrimPrefix(data, bom)
	if !utf8.Valid(data) {
		t.fatal = true
		t.issues = append(t.issues, issue{file: file, code: "encoding"})
		return t
	}
	first, _, _ := bytes.Cut(data, []byte("\n"))
	if bytes.Count(first, []byte(",")) > bytes.Count(first, []byte(";")) {
		t.separator = ','
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = t.separator, -1, true, false
	header, err := r.Read()
	if err != nil {
		t.fatal = true
		t.issues = append(t.issues, issue{file: file, code: "missing_column", column: columns[0]})
		return t
	}
	known := map[string]bool{}
	for _, c := range columns {
		known[c] = true
	}
	present := map[string]bool{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(h))
		header[i] = h
		present[h] = true
		if !known[h] && h != "" {
			t.ignored = append(t.ignored, file+":"+h)
		}
	}
	for _, c := range columns {
		if !present[c] && !optional[c] {
			t.fatal = true
			t.issues = append(t.issues, issue{file: file, line: 1, column: c, code: "missing_column"})
		}
	}
	if t.fatal {
		return t
	}
	idCol := slices.Index(header, columns[0]) // external_id, present (checked above)
	for {
		fields, err := r.Read()
		if err != nil {
			// The end. With LazyQuotes and any number of fields the reader has no other error for UTF-8
			// text in memory; should it have one, the rest of the file is unread, so nothing of it may
			// be committed (its people would count as missing).
			if !errors.Is(err, io.EOF) {
				t.fatal = true
				t.issues = append(t.issues, issue{file: file, code: "columns"})
			}
			break
		}
		line, _ := r.FieldPos(0)
		t.count++
		if len(fields) != len(header) {
			// The row's ID, if its column is among the fields: the row is in the file, its person not missing.
			ext := ""
			if idCol < len(fields) {
				ext = strings.TrimSpace(fields[idCol])
			}
			t.issues = append(t.issues, issue{file: file, line: line, code: "columns", externalID: ext})
			continue
		}
		values := make(map[string]string, len(header))
		for i, h := range header {
			if known[h] {
				values[h] = fields[i]
			}
		}
		t.rows = append(t.rows, record{line: line, values: values})
	}
	return t
}
