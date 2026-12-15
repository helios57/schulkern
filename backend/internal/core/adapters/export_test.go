package adapters_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The export sink (slice 2E.1; REQ-TECH-SYS-011): the history of the downloads and the CSV writer.
func TestExportSink(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	for _, bad := range []adapters.ExportRun{
		{Label: "x"},
		{Kind: adapters.ExportEnrolmentsCSV},
		{Kind: adapters.ExportEnrolmentsCSV, Label: "2", Override: true},
		{Kind: adapters.ExportEnrolmentsCSV, Label: "2", Reason: "r"},
	} {
		if err := adapters.RecordExport(ctx, pool, now, bad); !errors.Is(err, adapters.ErrExportRun) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := adapters.RecordExport(ctx, pool, now, adapters.ExportRun{Kind: adapters.ExportEnrolmentsCSV, Label: "2", Rows: 5}); err != nil {
		t.Fatal(err)
	}
	if err := adapters.RecordExport(ctx, pool, now.Add(time.Minute), adapters.ExportRun{Kind: adapters.ExportParticipantsCSV, Label: "Töpfern", Rows: 3, Override: true, Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := adapters.RecordExport(ctx, pool, now, adapters.ExportRun{Kind: "X", Label: "x"}); err == nil {
		t.Fatal("an unknown kind is refused by the database")
	}
	list, err := adapters.ExportHistory(ctx, pool, 10)
	if err != nil || len(list) != 2 || list[0].Label != "Töpfern" || !list[0].Override || list[0].Reason != "r" || list[1].Rows != 5 || list[1].ByName != "" {
		t.Fatalf("history: %v %v", list, err)
	}
	if list, _ = adapters.ExportHistory(ctx, pool, 1); len(list) != 1 {
		t.Fatal("the limit")
	}

	data, err := adapters.WriteCSV([]string{"a", "b"}, [][]string{{"x,y", "=1+1"}, {"", "\"q\""}})
	if err != nil || string(data) != "a,b\n\"x,y\",'=1+1\n,\"\"\"q\"\"\"\n" {
		t.Fatalf("csv: %q %v", data, err)
	}
}
