package plans_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A coach changed in the row of the coach list (REQ-CUST-GOV-065): the coaching appointments follow only when the change cannot be undone any more, and
// then also those of a coach she had for a moment.
func TestCoaching_undoneCoachMoveKeepsTheAppointments(t *testing.T) {
	t.Parallel()
	c := newCoachSite(t)
	c.at(2026, 11, 10)
	petraID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
	simonID := c.id(`SELECT user_id::text FROM users WHERE last_name = 'Hunziker' AND first_name = 'Simon'`)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := people.NewService(c.pool, c.clock, log, "").WithHooks(hooks())
	runner := jobs.NewRunner(c.pool, c.clock, log)
	svc.Attach(nil, runner, nil)
	move := func(coach string, undoable bool) string {
		t.Helper()
		got, err := svc.MoveCoachees(c.admin, &corev1.MoveCoacheesRequest{IdempotencyKey: key(), StudentIds: []string{c.nora}, CoachUserId: coach, Undoable: undoable})
		if err != nil {
			t.Fatal(err)
		}
		return got.GetMoveId()
	}
	later := func() {
		t.Helper()
		c.clock.Advance(2 * time.Minute)
		if _, err := runner.RunDue(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	held := func(what string, lukas, petra int) {
		t.Helper()
		if l, p := c.has(c.lukasID, c.nora), c.has(petraID, c.nora); l != lukas || p != petra {
			t.Fatalf("%s: %d with Lukas, %d with Petra", what, l, p)
		}
	}
	group, err := c.save(c.lukas, weekly("", "13:30", "14:00", c.nora, c.mael), "")
	if err != nil {
		t.Fatal(err)
	}

	id := move(petraID, true)
	held("within the minute", 1, 0)
	if _, err := svc.UndoCoachMove(c.admin, &corev1.UndoCoachMoveRequest{IdempotencyKey: key(), StudentId: c.nora, MoveId: id, CoachUserId: petraID}); err != nil {
		t.Fatal(err)
	}
	later()
	held("undone", 1, 0)
	if _, _, n := c.period(group.Appointment.Id); n != 2 {
		t.Errorf("%d students in the appointment", n)
	}

	move(petraID, true)
	later()
	held("after the minute", 0, 0)
	if n := c.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = 'COACHING_CHANGED' AND subject_id = $1 AND actor_user_id IS NOT NULL AND after_value IS NULL`, c.nora); n != 1 {
		t.Errorf("%d audit rows of the one who changed the coach", n)
	}

	// Petra's appointment, then Lukas in the row, and Simon on the person page within the minute: she leaves Petra too.
	if _, err := c.save(c.petra, weekly("", "15:00", "15:30", c.nora), ""); err != nil {
		t.Fatal(err)
	}
	move(c.lukasID, true)
	held("with Lukas for a moment", 0, 1)
	move(simonID, false)
	held("with Simon", 0, 0)

	// Two changes in the row: when the minute is over she leaves the coach she had before the first one.
	if _, err := c.save(c.simon, weekly("", "15:00", "15:30", c.nora), "so abgemacht"); err != nil {
		t.Fatal(err)
	}
	move(petraID, true)
	move(c.lukasID, true)
	if n := c.has(simonID, c.nora); n != 1 {
		t.Fatalf("within the minute: %d with Simon", n)
	}
	later()
	if n := c.has(simonID, c.nora); n != 0 {
		t.Errorf("after two changes: %d with Simon", n)
	}
}
