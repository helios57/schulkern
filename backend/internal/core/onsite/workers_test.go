package onsite_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What the lunch of the staff asks (REQ-CUST-OPS-014): who works here on a day, who is away at midday, and to hear of a change in its transaction.
func TestWorkers_awayAtNoonAndFollowed(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	mia := s.text(`INSERT INTO staff_members (first_name, last_name, last_day, updated_at) VALUES ('Mia', 'Praktikum', '2027-01-29', '2027-01-11') RETURNING member_id::text`)
	works := func(day time.Time, id string) bool {
		t.Helper()
		list, err := onsite.WorkersOn(ctx, s.pool, day)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(list, func(p onsite.Person) bool { return p.ID == id })
	}
	lukas := s.text(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	mirjam := s.text(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)
	if !works(date(1, 29), mia) || works(date(1, 30), mia) || !works(date(1, 30), lukas) || works(date(1, 12), mirjam) {
		t.Error("who works at the school on a day")
	}
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, lukas)
	if works(date(1, 12), lukas) {
		t.Error("a locked account works here")
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, lukas)

	var heard []string
	refuse := false
	hooks := onsite.NewHooks(&presence.Hooks{})
	hooks.AddFollower(func(_ context.Context, _ pgx.Tx, _ time.Time, m onsite.Moved) error {
		if refuse {
			return errors.New("planted")
		}
		who := map[string]string{mia: "Mia", lukas: "Lukas", "": "a visit"}[m.PersonID]
		heard = append(heard, fmt.Sprintf("%s %s–%s", who, m.First.Format("02.01."), m.Last.Format("02.01.")))
		return nil
	})
	plan := s.svc.WithHooks(hooks)
	office := s.as("Andrea Brunner")
	away := func() map[string]map[time.Time]bool {
		t.Helper()
		out, err := onsite.AwayAtNoon(ctx, s.pool, date(1, 11), date(1, 31), "")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got, err := plan.SaveStaffAbsence(office, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), PersonId: lukas, FirstDay: on(1, 18), LastDay: on(1, 20), Parts: []corev1.DayPart{am, pm}})
	if err != nil {
		t.Fatal(err)
	}
	if len(away()) != 0 {
		t.Error("away in the morning and in the afternoon is not away at midday")
	}
	got, err = plan.SaveStaffAbsence(office, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: got.Id, ExpectedVersion: got.Version, FirstDay: on(1, 19), LastDay: on(1, 21), Parts: []corev1.DayPart{am, mid, pm}})
	if err != nil {
		t.Fatal(err)
	}
	if a := away()[lukas]; len(a) != 3 || !a[date(1, 19)] || a[date(1, 18)] {
		t.Errorf("away at midday: %v", a)
	}
	// A school without a midday: whoever is away in both halves is away at noon.
	s.exec(`UPDATE staff_absences SET parts = B'101'`)
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	if a := away()[lukas]; len(a) != 3 {
		t.Errorf("without a midday: %v", a)
	}
	refuse = true
	_, err = plan.RemoveStaffAbsence(office, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: got.Id, ExpectedVersion: got.Version})
	want(t, err, codes.Internal, "internal")
	if len(away()[lukas]) != 3 {
		t.Error("the absence is gone although a feature failed")
	}
	refuse = false
	if _, err := plan.RemoveStaffAbsence(office, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: got.Id, ExpectedVersion: got.Version}); err != nil {
		t.Fatal(err)
	}
	// A visitor who eats along, moved to another day, and one who does not.
	guests := onsite.NewVisits(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), nil).WithHooks(hooks)
	sara := &corev1.Visit{Day: on(1, 13), SiteId: s.lernwil, Parts: []corev1.DayPart{mid}, FirstName: "Sara", LastName: "Wenger", Eats: true}
	saved, err := guests.SaveVisit(office, &corev1.SaveVisitRequest{IdempotencyKey: key(), Visit: sara})
	if err != nil {
		t.Fatal(err)
	}
	sara.Id, sara.Version, sara.Day, sara.Eats = saved.Id, saved.Version, on(1, 14), false
	if saved, err = guests.SaveVisit(office, &corev1.SaveVisitRequest{IdempotencyKey: key(), Visit: sara}); err != nil {
		t.Fatal(err)
	}
	if _, err := guests.CancelVisit(office, &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: saved.Id, ExpectedVersion: saved.Version}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Lukas 18.01.–20.01.", "Lukas 18.01.–21.01.", "Lukas 19.01.–21.01.", "a visit 13.01.–13.01.", "a visit 13.01.–13.01."}; !slices.Equal(heard, want) {
		t.Errorf("heard: %v", heard)
	}
}
