package daysheet_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

type away struct {
	student string
	err     error
}

func (a away) Away(_ context.Context, _ presence.Querier, day, _ time.Time, _ []string) ([]presence.Span, error) {
	if a.err != nil || day.Weekday() != time.Monday {
		return nil, a.err
	}
	return []presence.Span{{StudentID: a.student, Day: day, Halves: presence.Halves{Morning: true}, Why: presence.Absent}}, nil
}

// UJ-17.E35: who is reported absent on the date stands under the sheet with the half-day; it sets no mark. Without a date, on another day and
// while no feature keeps the absences nobody does.
func TestDaySheet_whoIsReportedAbsent(t *testing.T) {
	s := newSite(t)
	office, epoch := s.staff(authz.RoleSecretary), s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	leo := s.student("Leo", "Keller")
	get := func(req *epochsv1.GetDaySheetRequest) *epochsv1.GetDaySheetResponse {
		t.Helper()
		req.EpochId = epoch
		out, err := s.svc.GetDaySheet(office, req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	monday := &epochsv1.GetDaySheetRequest{Date: date(2026, 11, 2)}
	if out := get(monday); len(out.Absent) != 0 {
		t.Errorf("without a feature: %v", out.Absent)
	}
	hooks := &presence.Hooks{}
	hooks.AddSource(away{student: leo})
	s.svc.WithPresence(hooks)
	out := get(monday)
	if len(out.Absent) != 1 || out.Absent[0].StudentId != leo || out.Absent[0].Name != "Leo Keller" || out.Absent[0].ClassName == "" || !out.Absent[0].Morning || out.Absent[0].Afternoon {
		t.Errorf("Monday: %v", out.Absent)
	}
	if n := s.count(`SELECT count(*)::text FROM not_there_marks`); n != "0" {
		t.Errorf("an absence set %s marks", n)
	}
	if out = get(&epochsv1.GetDaySheetRequest{Date: date(2026, 11, 3)}); len(out.Absent) != 0 {
		t.Errorf("Tuesday: %v", out.Absent)
	}
	hooks.AddSource(away{err: errors.New("no answer")})
	if _, err := s.svc.GetDaySheet(office, monday); err == nil {
		t.Error("a feature that does not answer says that nobody is absent")
	}
}
