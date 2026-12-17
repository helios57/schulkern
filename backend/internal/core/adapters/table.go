package adapters

import "bytes"

// The CSV reader of the runner for the import kinds of the features (ADR-24): a feature brings its own columns and
// checks, the runner reads the file the same way for every kind (UTF-8, ";" or ",", fixed header, unknown columns
// skipped, wrong field counts reported).

// MaxRows is the most data rows a file of an import kind may have; a file with more is refused as a whole
// (problem "too_many_rows") so that one upload cannot hold the transaction of a commit for long.
const MaxRows = 2000

// Table is one uploaded file as the runner read it.
type Table struct {
	// File is the file's name as the problems name it.
	File string
	// Rows are the data rows that have the header's number of fields, in file order.
	Rows []Row
	// Count is every data row, also those with the wrong number of fields.
	Count int
	// Problems are the problems of the file and of rows that could not be split into the header's fields.
	Problems []Problem
	// Ignored are the unknown columns, as "file:column".
	Ignored []string
	// Fatal is set when the file cannot be read at all (encoding, a missing required column, too many rows): nothing
	// of it can be compared or committed.
	Fatal bool
}

// Row is a data row with its line number (the header is line 1).
type Row struct {
	Line   int
	values map[string]string
}

// Get is a column's trimmed value.
func (r Row) Get(column string) string { return record{values: r.values}.get(column) }

// Problem is a problem by file, line and column; Code names it.
type Problem struct {
	File, Column, Code, ExternalID string
	Line                           int
}

// ReadTable reads a CSV file whose first column is the row's external_id. Required columns are those of columns
// that optional does not list.
func ReadTable(file string, data []byte, columns []string, optional map[string]bool) Table {
	// A NUL byte is valid UTF-8 but no text PostgreSQL stores: the file is refused as one that is not UTF-8 text.
	if bytes.IndexByte(data, 0) >= 0 {
		return Table{File: file, Fatal: true, Problems: []Problem{{File: file, Code: "encoding"}}}
	}
	t := readTable(file, data, columns, optional)
	out := Table{File: file, Count: t.count, Ignored: t.ignored, Fatal: t.fatal}
	for _, p := range t.issues {
		out.Problems = append(out.Problems, Problem{File: p.file, Column: p.column, Code: p.code, ExternalID: p.externalID, Line: p.line})
	}
	for _, r := range t.rows {
		out.Rows = append(out.Rows, Row{Line: r.line, values: r.values})
	}
	if out.Count > MaxRows && !out.Fatal {
		out.Fatal, out.Rows = true, nil
		out.Problems = append(out.Problems, Problem{File: file, Code: "too_many_rows"})
	}
	return out
}
