package lists_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-GOV-072 (UJ-06.S87): a list with a longer text per child: every line of it is on the paper, below the name of the child also after a turn of the
// page, and the foot stands on every page.
func TestTextsPDF(t *testing.T) {
	t.Parallel()
	ctx, pool := context.Background(), testfx.NewPool(t)
	print := func(user string, s lists.TextSheet) (name, paper string, err error) {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var data []byte
			if name, data, err = lists.TextsPDF(ctx, tx, testfx.FixtureStart(), user, s); err == nil {
				paper = string(pdftest.Plain(data))
			}
			return err
		})
		return name, paper, err
	}
	var karin string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE first_name = 'Karin'`).Scan(&karin); err != nil {
		t.Fatal(err)
	}
	sheet := lists.TextSheet{Title: "Titel", File: "liste", Heads: [3]string{"Name", "Text", "Dokumente abgegeben"}, Of: 5, Note: "Ohne jemanden", Foot: "Vertraulich",
		Rows: []lists.TextRow{{Name: "Keller Leo", Text: strings.Repeat("Zeile\n\n", 80), Remark: "Ja"}, {Name: "Von und zu Unterwalden-Obersaxen Maximiliane Alexandra", Text: "kurz", Remark: "Nein"}, {Name: "Wyss Mael", Text: "Ende"}}}
	name, paper, err := print(karin, sheet)
	if err != nil || name != "liste-2027-01-11.pdf" {
		t.Fatalf("%q, %v", name, err)
	}
	pages := strings.Count(paper, "/Type /Page ")
	if pages < 2 || strings.Count(paper, "(Vertraulich)") != pages || strings.Count(paper, "(Dokumente abgegeben)") != pages || strings.Count(paper, "(Zeile)") != 80 ||
		strings.Count(paper, "(Keller Leo)") < 2 || strings.Count(paper, "(Ohne jemanden)") != 1 || !strings.Contains(paper, "Auswahl: 3 von 5") || !strings.Contains(paper, "(Ende)") {
		t.Errorf("%d pages:\n%s", pages, paper)
	}
	if _, _, err := print("00000000-0000-0000-0000-000000000000", sheet); err == nil {
		t.Error("printed for nobody")
	}
}
