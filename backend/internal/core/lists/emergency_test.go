package lists_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

func (s *school) toCall(v lists.Viewer) []lists.EmergencyRow {
	s.t.Helper()
	list, _, err := lists.Reader{Now: s.clock.Now(), Duty: s.hooks}.ToCall(context.Background(), s.pool, v, authz.ActionEmergencyList)
	if err != nil {
		s.t.Fatal(err)
	}
	rows := make([]lists.EmergencyRow, len(list))
	for i, c := range list {
		rows[i].Child = c
	}
	return rows
}

func (s *school) sheet(user string, sheet lists.EmergencySheet) (string, []byte) {
	s.t.Helper()
	var name string
	var data []byte
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) (err error) {
		name, data, err = lists.EmergencyPDF(context.Background(), tx, s.clock.Now(), s.user(user), sheet)
		return err
	}); err != nil {
		s.t.Fatal(err)
	}
	return name, data
}

// The emergency list takes from the telephone list whom to call and nothing else (UJ-06.S82): no birth date, no address, nobody without a number.
func TestToCall(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	s.exec(`UPDATE students SET mobile = '+41790004346', email = 'mael@example.ch', birth_date = '2015-05-04' WHERE student_id = $1::uuid`, s.mael)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, 'MOBILE', '+41790004344'), ($1::uuid, 'PRIVATE', '+41330004345')`, s.guardian("Sandra Wyss"))
	s.exec(`DELETE FROM guardian_phones WHERE guardian_id = $1::uuid`, s.guardian("Reto Wyss"))
	rows := s.toCall(lists.Everybody)
	mael := rows[slices.IndexFunc(rows, func(r lists.EmergencyRow) bool { return r.ID == s.mael })]
	if mael.Mobile == "" || mael.BirthDate != nil || len(mael.Emails) != 0 || len(mael.Homes) != 1 || !mael.Homes[0].Address.Empty() {
		t.Errorf("Mael: %+v", mael)
	}
	for _, p := range mael.Persons {
		if len(p.Phones) == 0 || p.Email != "" || p.FirstName == "Reto" {
			t.Errorf("whom to call: %+v", p)
		}
	}
	// A teacher sees every child, or those of her own sites; whoever has no right sees nobody.
	if n := len(s.toCall(lists.Viewer{UserID: s.user("Claudia Schmid"), Roles: authz.RoleCareStaff})); n != len(rows) {
		t.Errorf("the care staff finds %d of %d children", n, len(rows))
	}
	if n := len(s.toCall(lists.Viewer{UserID: s.user("Elena Rossi"), Roles: authz.RoleKitchenStaff})); n != 0 {
		t.Errorf("the kitchen finds %d children", n)
	}
	s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	if n := len(s.toCall(lists.Viewer{UserID: s.user("Lukas Meier"), Roles: authz.RoleTeacher})); n == 0 {
		t.Error("a teacher finds nobody at her sites")
	}
}

// What a print is compared by (UJ-06.S84): the numbers, the names, the text and whether it is shown, in any order of the children.
func TestDigest(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, 'PRIVATE', '+41330004345')`, s.guardian("Sandra Wyss"))
	digest := func(rows []lists.EmergencyRow) string {
		t.Helper()
		b, err := lists.Digest(lists.EmergencySheet{Rows: rows})
		if err != nil || len(b) != 32 {
			t.Fatalf("%x, %v", b, err)
		}
		return string(b)
	}
	rows := s.toCall(lists.Everybody)
	was := digest(rows)
	slices.Reverse(rows)
	if digest(rows) != was {
		t.Error("the order counts")
	}
	at := slices.IndexFunc(rows, func(r lists.EmergencyRow) bool { return r.ID == s.mael })
	rows[at].Important, rows[at].Version = true, 1
	asked := digest(rows)
	rows[at].Version = 2
	if digest(rows) != asked {
		t.Error("a change of a text the list does not print makes the print out of date")
	}
	rows[at].Text = "Diabetes"
	if shown := digest(rows); asked == was || shown == asked {
		t.Error("the text, or the consent to it, does not count")
	}
	shown := digest(rows)
	if rows[at].Version = 3; digest(rows) == shown {
		t.Error("a new wording of a printed text does not count")
	}
	s.exec(`UPDATE guardian_phones SET number = '+41330004399' WHERE number = '+41330004345'`)
	if digest(s.toCall(lists.Everybody)) == was {
		t.Error("another number does not count")
	}
	// Everything else that is printed counts too.
	a := lists.EmergencyRow{Child: lists.Child{ListedStudent: people.ListedStudent{ID: "a", LastName: "Wyss", ClassName: "3a"}, Persons: []lists.Person{{Role: "Tante", FirstName: "Eva"}}}}
	class, role := a, a
	class.ClassName, role.Persons = "3b", []lists.Person{{Role: "Nachbarin", FirstName: "Eva"}}
	seen := map[string]string{}
	for what, x := range map[string]lists.EmergencySheet{
		"nothing": {Rows: []lists.EmergencyRow{a}}, "the class": {Rows: []lists.EmergencyRow{class}}, "the role": {Rows: []lists.EmergencyRow{role}},
		"the place": {Rows: []lists.EmergencyRow{a}, Places: []string{"Lernwil"}}, "the phone": {Rows: []lists.EmergencyRow{a}, SchoolPhone: "+41440003300"},
		"the numbers": {Rows: []lists.EmergencyRow{a}, Numbers: "144"}, "the sentence": {Rows: []lists.EmergencyRow{a}, Sentence: "144"},
	} {
		b, err := lists.Digest(x)
		if err != nil {
			t.Fatal(err)
		}
		if was, ok := seen[string(b)]; ok {
			t.Errorf("%s does not count: the same as %s", what, was)
		}
		seen[string(b)] = what
	}
}

// The longest foot that the settings take stands whole on every page, and no child below its line (UJ-06.S83).
func TestEmergencyPDF_longFoot(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	rows := s.toCall(lists.Everybody)
	rows = slices.Concat(rows, rows, rows, rows, rows) // enough for many pages
	numbers, sentence := strings.Repeat("MMMM ", 58)+"ENDENUMMER", strings.Repeat("MMMM ", 58)+"ENDESATZZZ"
	_, file := s.sheet("Karin Tobler", lists.EmergencySheet{Rows: rows, SchoolPhone: "+41440003300", Numbers: numbers, Sentence: sentence})
	if dir := os.Getenv("SCHULKERN_SHEET_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "long.pdf"), file, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := string(pdftest.Plain(file))
	_, short := s.sheet("Karin Tobler", lists.EmergencySheet{Rows: rows, Numbers: "144", Sentence: "x"})
	pages := func(f []byte) int {
		return bytes.Count(f, []byte("/Type /Page ")) + bytes.Count(f, []byte("/Type /Page\n"))
	}
	if n := pages(file); strings.Count(text, "ENDENUMMER") != n || strings.Count(text, "ENDESATZZZ") != n || strings.Contains(text, "…") {
		t.Errorf("the foot is cut on some of %d pages", n)
	}
	if pages(file) <= pages(short) {
		t.Errorf("%d and %d pages: the children do not make room for the foot", pages(file), pages(short))
	}
}

// The page (UJ-06.S83): legible, the important information in a box, the foot on every page, a child never torn over two pages. SCHULKERN_SHEET_DIR keeps
// the files to look at.
func TestEmergencyPDF(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT guardian_id, k, n FROM guardians, (VALUES ('MOBILE', '+41790004344'), ('PRIVATE', '+41330004345'), ('WORK', '+41440004342')) x (k, n) ON CONFLICT DO NOTHING`)
	s.exec(`UPDATE students SET mobile = '+41790004346' WHERE student_id = $1::uuid`, s.mael)
	s.exec(`UPDATE students SET last_name = 'Jovanović-Dvořák von Beispielhausen' WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	rows := s.toCall(lists.Everybody)
	for i := range rows {
		switch {
		case rows[i].ID == s.mael:
			rows[i].Important, rows[i].Version = true, 1
			rows[i].NotTo = []string{"Reto Wyss"}
		case i%7 == 0:
			rows[i].Important, rows[i].Version = true, 1
			rows[i].Text = strings.Repeat("Epilepsie: bei einem Anfall die Zeit stoppen, nach drei Minuten 144 anrufen. ", 1+i%5)
		case i == 1:
			rows[i].Child = lists.Child{ListedStudent: people.ListedStudent{ID: rows[i].ID, FirstName: "Nina", LastName: "Ohne"}}
		}
	}
	name, file := s.sheet("Karin Tobler", lists.EmergencySheet{Rows: rows, Places: []string{"Spielhausen", "Mittelstufe"}, SchoolPhone: "+41440003300"})
	if dir := os.Getenv("SCHULKERN_SHEET_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name), file, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := string(pdftest.Plain(file))
	pages := bytes.Count(file, []byte("/Type /Page ")) + bytes.Count(file, []byte("/Type /Page\n"))
	foot := strings.Count(text, "Vertraulich: nur")
	if pages < 2 || foot != pages || strings.Count(text, "145 Tox Info Suisse") != pages || strings.Count(text, "Schule +41 44 000 33 00") != pages {
		t.Errorf("%d pages, %d feet", pages, foot)
	}
	for _, w := range []string{"Notfallliste vom " + s.clock.Now().Format("02.01.2006"), "Spielhausen", "Mittelstufe", "im Sekretariat nachfragen", "Nicht an Reto Wyss", "Es ist keine Telefonnummer erfasst.",
		"+41 33 000 43 45", "+41 79 000 43 46"} {
		if !strings.Contains(text, w) {
			t.Errorf("no %q on the page", w)
		}
	}
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user("Karin Tobler"))
	if name, file = s.sheet("Karin Tobler", lists.EmergencySheet{Rows: rows[:1], Only: true, Numbers: "144", Sentence: "Salle des maîtres"}); name != "liste-urgence-"+s.clock.Now().Format(time.DateOnly)+".pdf" ||
		!strings.Contains(string(pdftest.Plain(file)), "Salle des ma") {
		t.Errorf("in French: %s", name)
	}
	if n, x := lists.EmergencyFoot(i18n.En, "", "own"); !strings.HasPrefix(n, "144 Ambulance") || x != "own" {
		t.Errorf("the foot: %q, %q", n, x)
	}
}
