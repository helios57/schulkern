package seed

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"time"
)

// The second roster export of UJ-17 (preconditions 3; slice 1A.4): the two files the office uploads
// in UJ-17.S11–S13, E2–E4, written from the roster above so that they match the database except
// for the differences the journey names. The journey tests upload them from e2e/fixtures/roster/
// (seedexport writes them; a test fails while the committed files differ) and read the
// differences from seed.json (roster.sync).
//
//   - Nora Keller moved to OS 8/9; the file still spells her first name "Norah" (the office
//     corrects it locally, UJ-17.S5);
//   - Tim Aebi has a new birth date;
//   - Finn Gerber has a second guardian, Petra Gerber, unknown to the school;
//   - line 38 is a new pupil without a grade (an error: the row is not imported);
//   - Levin Kaufmann is no longer in the file.

// The roster files' columns (DATA-MODEL, Roster files), in their order.
var (
	StudentColumns = []string{
		"external_id", "first_name", "last_name", "birth_date", "grade", "class", "student_email",
		"guardian1_first_name", "guardian1_last_name", "guardian1_email",
		"guardian2_first_name", "guardian2_last_name", "guardian2_email",
	}
	StaffColumns = []string{"external_id", "first_name", "last_name", "email", "roles", "class"}
)

// The differences of the second export.
const (
	syncMoved   = "S-1042" // Nora: a new class
	syncBirth   = "S-1036" // Tim: a new birth date
	syncParent  = "S-1033" // Finn: a second guardian
	syncMissing = "S-1019" // Levin: not in the file
	// syncErrorLine is the file line (the header is line 1) of the row without a grade.
	syncErrorLine = 38
)

// The class Nora moves to, Finn's new guardian and the pupil without a grade.
var (
	syncNewClass  = "OS 8/9"
	syncNewParent = Parent{FirstName: "Petra", Status: notInvited}
	syncNoGrade   = Pupil{FirstName: "Lina", LastName: "Hostettler", Class: "5./6. Klasse", ExternalID: "S-1056",
		Parents: []Parent{p("Barbara", notInvited)}}
)

type exportedChange struct {
	Name       string `json:"name"`
	ExternalID string `json:"externalId"`
	Before     string `json:"before"`
	After      string `json:"after"`
}

// exportedSync is what the journey tests read about the second export.
type exportedSync struct {
	StudentRows int `json:"studentRows"`
	StaffRows   int `json:"staffRows"`
	// The changes: Nora's class, Tim's birth date (YYYY-MM-DD), Finn's new guardian (after: name,
	// email).
	Class     exportedChange `json:"class"`
	BirthDate exportedChange `json:"birthDate"`
	Guardian  exportedChange `json:"guardian"`
	// The guardian's name and address.
	NewGuardian exportedAddition `json:"newGuardian"`
	// The row with the error and the student missing from the file.
	ErrorLine   int             `json:"errorLine"`
	ErrorColumn string          `json:"errorColumn"`
	Missing     exportedStudent `json:"missing"`
	// MissingRow is Levin's row as the next upload has it again (UJ-17.E3).
	MissingRow string `json:"missingRow"`
}

// rosterRow is a pupil's row of students.csv.
func rosterRow(pupil Pupil, birth time.Time, grade string) []string {
	row := []string{pupil.ExternalID, pupil.FirstName, pupil.LastName, birth.Format(time.DateOnly), grade, pupil.Class, pupil.Email()}
	n := 0
	for _, g := range pupil.Parents {
		if g.Manual || n == 2 {
			continue
		}
		first, last := g.name(pupil)
		address := g.Address(pupil)
		if g.Persona != "" {
			person, _ := ByPersona(g.Persona)
			first, last, address = person.FirstName, person.LastName, person.Email
		}
		row = append(row, first, last, address)
		n++
	}
	for ; n < 2; n++ {
		row = append(row, "", "", "")
	}
	return row
}

func csvLines(rows [][]string) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Comma = ';'
	_ = w.WriteAll(rows) // a bytes.Buffer does not fail
	return b.Bytes()
}

// RosterFiles returns students.csv and staff.csv of the second export.
func RosterFiles() (students, staff []byte) {
	from, _, _ := SchoolYear(FixtureStart())
	rows := [][]string{StudentColumns}
	for i, pupil := range Pupils {
		birth := pupil.BirthDate(from, i)
		switch pupil.ExternalID {
		case syncMissing:
			continue
		case syncMoved:
			pupil.Class = syncNewClass
		case syncBirth:
			birth = birth.AddDate(0, 1, 0)
		case syncParent:
			pupil.Parents = append(append([]Parent{}, pupil.Parents...), syncNewParent)
		}
		if len(rows) == syncErrorLine-1 {
			rows = append(rows, rosterRow(syncNoGrade, from.AddDate(-12, 1, 0), ""))
		}
		rows = append(rows, rosterRow(pupil, birth, strconv.Itoa(pupil.Grade)))
	}
	return csvLines(rows), staffFile()
}

// FirstRosterFiles returns students.csv and staff.csv of the first export (UJ-13.S1, a school
// before its first sync): every pupil of the roster as the seed holds her, and on line 38 the new
// pupil without a grade (56 rows, 55 of them valid); staff.csv is the one of the second export.
func FirstRosterFiles() (students, staff []byte) {
	from, _, _ := SchoolYear(FixtureStart())
	rows := [][]string{StudentColumns}
	for i, pupil := range Pupils {
		if len(rows) == syncErrorLine-1 {
			rows = append(rows, rosterRow(syncNoGrade, from.AddDate(-12, 1, 0), ""))
		}
		rows = append(rows, rosterRow(pupil, pupil.BirthDate(from, i), strconv.Itoa(pupil.Grade)))
	}
	return csvLines(rows), staffFile()
}

// staffFile is staff.csv: the roster's teachers, each with the class she teaches.
func staffFile() []byte {
	classOf := map[string]string{}
	for _, c := range Classes {
		classOf[c.ClassTeacher] = c.Name
	}
	staffRows := [][]string{StaffColumns}
	for _, t := range Teachers {
		email := address(t.FirstName, t.LastName)
		if t.Persona != "" {
			email = personaEmail(t.Persona)
		}
		staffRows = append(staffRows, []string{t.ExternalID, t.FirstName, t.LastName, email, "teacher", classOf[t.LastName]})
	}
	return csvLines(staffRows)
}

func exportSync() exportedSync {
	from, _, _ := SchoolYear(FixtureStart())
	students, staff := RosterFiles()
	out := exportedSync{
		StudentRows: bytes.Count(students, []byte("\n")) - 1, StaffRows: bytes.Count(staff, []byte("\n")) - 1,
		ErrorLine: syncErrorLine, ErrorColumn: "grade",
	}
	for i, pupil := range Pupils {
		name := pupil.FirstName + " " + pupil.LastName
		birth := pupil.BirthDate(from, i)
		switch pupil.ExternalID {
		case syncMoved:
			out.Class = exportedChange{Name: name, ExternalID: pupil.ExternalID, Before: pupil.Class, After: syncNewClass}
		case syncBirth:
			out.BirthDate = exportedChange{Name: name, ExternalID: pupil.ExternalID, Before: birth.Format(time.DateOnly),
				After: birth.AddDate(0, 1, 0).Format(time.DateOnly)}
		case syncParent:
			first, last := syncNewParent.name(pupil)
			email := syncNewParent.Address(pupil)
			out.Guardian = exportedChange{Name: name, ExternalID: pupil.ExternalID, After: first + " " + last + ", " + email}
			out.NewGuardian = exportedAddition{FirstName: first, LastName: last, Name: first + " " + last, Email: email}
		case syncMissing:
			out.Missing = exportedStudent{FirstName: pupil.FirstName, LastName: pupil.LastName, Name: name, Grade: pupil.Grade,
				Class: pupil.Class, ExternalID: pupil.ExternalID, BirthDate: birth.Format(time.DateOnly)}
			out.MissingRow = strings.TrimSuffix(string(csvLines([][]string{rosterRow(pupil, birth, strconv.Itoa(pupil.Grade))})), "\n")
		}
	}
	return out
}
