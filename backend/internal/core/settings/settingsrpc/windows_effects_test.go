package settingsrpc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// A feature as the epochs feature is: Monday's fifth window is in use by two offerings with seven students.
type monFifth struct{ told []string }

func (monFifth) ListUses(ctx context.Context, db settings.Querier, _ time.Time) (settings.Uses, error) {
	var id string
	if err := db.QueryRow(ctx, `SELECT time_window_id::text FROM time_windows WHERE weekday = 1 AND position = 5`).Scan(&id); err != nil {
		return settings.Uses{}, err
	}
	return settings.Uses{Windows: map[string]int{id: 2}, WindowOpen: map[string]int{id: 2}, WindowEnrolments: map[string]int{id: 7}}, nil
}

func (monFifth) Impact(_ context.Context, _ settings.Querier, changes []settings.WindowChange, _ time.Time) ([]settings.WindowImpact, error) {
	out := make([]settings.WindowImpact, len(changes))
	for i, c := range changes {
		out[i] = settings.WindowImpact{WindowChange: c, Offerings: 2, Enrolments: 7}
	}
	return out, nil
}

func (m *monFifth) Changed(_ context.Context, _ settings.Querier, _ []settings.WindowChange, _, reason string, _ time.Time) error {
	m.told = append(m.told, reason)
	return nil
}

// UJ-17.S27: a new time of a window in use is a warning without a reason (nothing written, nobody told)
// and saved with one: audited as an override with the reason, the feature told in the same transaction.
func TestSaveTimeWindows_aWindowInUseWarnsAndTakesAReason(t *testing.T) {
	s := newSite(t, "")
	feature := &monFifth{}
	usages := &settings.Usages{}
	usages.Add(feature)
	usages.AddEffects(feature)
	s.svc.WithUsages(usages)
	ctx := s.as(seed.Karin.Persona)
	var list []*corev1.TimeWindow
	for _, w := range s.get().GetTimeWindows() {
		if w.GetWeekday() == 1 && w.GetPosition() == 5 {
			w = &corev1.TimeWindow{Id: w.GetId(), Weekday: 1, StartsAt: "15:00", EndsAt: "16:00", Kind: w.GetKind()}
		}
		list = append(list, w)
	}
	if n := s.get().GetTimeWindows()[4]; n.GetUses() != 2 || n.GetEnrolments() != 7 {
		t.Errorf("the grid names what uses the window: %v", n)
	}
	audits := s.audits()
	warned, err := s.saveGrid(ctx, grid(list...))
	if err != nil || len(warned.GetWarnings()) != 1 || warned.GetWarnings()[0] != settingsrpc.WarningTimeWindowInUse ||
		len(warned.GetInUse()) != 1 || warned.GetInUse()[0].GetEnrolments() != 7 || warned.GetInUse()[0].GetOldStartsAt() != "14:45" ||
		warned.GetInUse()[0].GetStartsAt() != "15:00" || warned.GetSettings() != nil {
		t.Fatalf("without a reason: %v %v", warned, err)
	}
	if s.audits() != audits || len(feature.told) != 0 {
		t.Error("the warning wrote or told")
	}
	req := grid(list...)
	req.OverrideReason = "Längere Mittagspause"
	saved, err := s.saveGrid(ctx, req)
	if err != nil || len(saved.GetWarnings()) != 0 || saved.GetSettings() == nil {
		t.Fatalf("with a reason: %v %v", saved, err)
	}
	if len(feature.told) != 1 || feature.told[0] != "Längere Mittagspause" {
		t.Errorf("told: %v", feature.told)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'time_windows' AND reason = 'Längere Mittagspause' AND override`); n != 1 {
		t.Errorf("%d audit rows with the reason", n)
	}
	// A reason that is too long is refused before anything is written.
	long := grid(list...)
	long.OverrideReason = strings.Repeat("x", 501)
	if _, err := s.saveGrid(ctx, long); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a reason of 501 characters: %v", err)
	}
}
