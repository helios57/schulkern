package adapters_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The export sink (slice 3A.6; REQ-TECH-SYS-011): the history of the downloads and the CSV writer.
func TestExportSink(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	for _, bad := range []adapters.ExportRun{
		{Label: "x"},
		{Kind: adapters.ExportMealLinesCSV},
		{Kind: adapters.ExportMealLinesCSV, Label: "2026-10", Override: true},
		{Kind: adapters.ExportMealLinesCSV, Label: "2026-10", Reason: "r"},
	} {
		if err := adapters.RecordExport(ctx, pool, now, bad); !errors.Is(err, adapters.ErrExportRun) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := adapters.RecordExport(ctx, pool, now, adapters.ExportRun{Kind: adapters.ExportMealLinesCSV, Label: "2026-10", Rows: 5}); err != nil {
		t.Fatal(err)
	}
	if err := adapters.RecordExport(ctx, pool, now.Add(time.Minute), adapters.ExportRun{Kind: adapters.ExportMealLinesCSV, Label: "2026-11", Rows: 3, Override: true, Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := adapters.RecordExport(ctx, pool, now, adapters.ExportRun{Kind: "X", Label: "x"}); err == nil {
		t.Fatal("an unknown kind is refused by the database")
	}
	list, err := adapters.ExportHistory(ctx, pool, 10)
	if err != nil || len(list) != 2 || list[0].Label != "2026-11" || !list[0].Override || list[0].Reason != "r" || list[1].Rows != 5 || list[1].ByName != "" {
		t.Fatalf("history: %v %v", list, err)
	}
	if list, _ = adapters.ExportHistory(ctx, pool, 1); len(list) != 1 {
		t.Fatal("the limit")
	}

	data, err := adapters.WriteCSV([]string{"a", "b"}, [][]string{{"x,y", "=1+1"}, {"", "\"q\""}})
	if err != nil || string(data) != utf8BOM+"a,b\n\"x,y\",'=1+1\n,\"\"\"q\"\"\"\n" {
		t.Fatalf("csv: %q %v", data, err)
	}
}

// A cell that a spreadsheet would run as a formula is written as text; the ID column round-trips; the file opens with a BOM.
func TestWriteCSV_formulaGuard(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"=SUM(A1)", "'=SUM(A1)"}, {"+1", "'+1"}, {"-1", "'-1"}, {"@x", "'@x"}, {"\tx", "'\tx"}, {"\rx", "'\rx"},
		{"  =1", "'  =1"}, {" +1", "' +1"}, {"Anna", "Anna"}, {"a=b", "a=b"}, {"", ""}, {"   ", "   "},
	} {
		data, err := adapters.WriteCSV([]string{"external_id", "name"}, [][]string{{c.in, c.in}})
		if err != nil || !bytes.HasPrefix(data, []byte("\xef\xbb\xbf")) {
			t.Fatalf("%q: %v", c.in, err)
		}
		rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))).ReadAll()
		if err != nil || len(rows) != 2 || rows[1][0] != c.in || rows[1][1] != c.want {
			t.Errorf("%q: id %q name %q, want the ID as it is and %q (%v)", c.in, rows[1][0], rows[1][1], c.want, err)
		}
	}
}

// utf8BOM opens every CSV.
const utf8BOM = "\xef\xbb\xbf"

// A column of numbers keeps a negative amount as it is; anything else in it is guarded like every cell.
func TestWriteCSV_numbers(t *testing.T) {
	got, err := adapters.WriteCSV([]string{"amount", "text"}, [][]string{{"-9.50", "-9.50"}, {"-1+1", "x"}}, "amount")
	if want := "\xef\xbb\xbfamount,text\n-9.50,'-9.50\n'-1+1,x\n"; err != nil || string(got) != want {
		t.Errorf("got %q, want %q (%v)", got, want, err)
	}
}
