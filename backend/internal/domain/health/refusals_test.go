package health_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Somebody hammers at a closed door: the first refusal is an entry at once, the same ones of that minute are one entry with their number when anybody
// looks after it, another child or field is an entry of its own, and an unknown child leaves none.
func TestRefusals_countedWithinAMinute(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	simon := s.as("Simon Hunziker")
	const entry = "DENIED Simon Hunziker/TEACHER Leo emergency_card NO_RIGHT"
	got := s.since(func() {
		for i := range 5 {
			id := s.leo
			if i%2 == 1 {
				id = strings.ToUpper(id) // another spelling is the same child
			}
			_, err := s.card(simon, id)
			want(t, "the card", err, codes.PermissionDenied, "student")
			s.clock.Advance(10 * time.Second)
		}
		_, err := s.note(simon, s.leo)
		want(t, "the note", err, codes.PermissionDenied, "student")
		_, err = s.card(simon, s.nora)
		want(t, "another child", err, codes.PermissionDenied, "student")
		for range 2 {
			_, err = s.card(simon, key())
			want(t, "an unknown child", err, codes.PermissionDenied, "student")
		}
	})
	same(t, "within the minute", got, entry+"\nDENIED Simon Hunziker/TEACHER Leo parents_note NO_RIGHT\nDENIED Simon Hunziker/TEACHER Norah emergency_card NO_RIGHT")
	s.clock.Advance(10 * time.Second)
	page := s.list(&healthv1.ListHealthAccessRequest{StudentName: "Leo", Action: healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_DENIED})
	if e := page.Entries[0]; len(page.Entries) != 3 || e.Purpose != "NO_RIGHT_AGAIN" || e.Reason != "4" || e.ActorName != "Simon Hunziker" {
		t.Errorf("what the data protection officer reads:\n%s", rows(page))
	}
	got = s.since(func() {
		_, err := s.card(simon, s.leo)
		want(t, "a minute later", err, codes.PermissionDenied, "student")
	})
	same(t, "the next minute starts anew", got, entry)
	s.valid()
}

// Many refusals at the same moment, of one child and of many, while a teacher opens a card in an emergency: one entry for the same ones, one each for the
// others, no count is lost, the card opens, and the chain is whole.
func TestRefusals_atTheSameMoment(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	simon, petra := s.as("Simon Hunziker"), s.as("Petra Lang")
	children := strings.Split(s.text(`SELECT string_agg(e.student_id::text, ' ') FROM (SELECT e.student_id FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.active_period @> '2026-11-18'::date AND $1::uuid NOT IN (c.class_teacher_user_id, coalesce(e.coach_user_id, c.class_teacher_user_id)) AND e.student_id <> $2::uuid
		ORDER BY 1 LIMIT 20) e`, s.user("Simon Hunziker"), s.leo), " ")
	start := make(chan struct{})
	var wg sync.WaitGroup
	try := func(student string) {
		wg.Go(func() {
			<-start
			if _, err := s.card(simon, student); err == nil {
				t.Error("a card opened")
			}
		})
	}
	for _, child := range children {
		try(child)
		try(s.leo)
	}
	for range 5 {
		wg.Go(func() {
			<-start
			if _, err := s.emergency(petra, key(), s.leo); err != nil {
				t.Errorf("Notfall beside the refusals: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	s.clock.Advance(time.Minute)
	s.list(&healthv1.ListHealthAccessRequest{})
	got := s.text(`SELECT concat_ws(' ', count(*) FILTER (WHERE purpose = 'NO_RIGHT' AND student_id = $1::uuid), count(*) FILTER (WHERE purpose = 'NO_RIGHT' AND student_id <> $1::uuid),
		string_agg(reason, ',') FILTER (WHERE purpose = 'NO_RIGHT_AGAIN')) FROM audit.entries`, s.leo)
	same(t, "the entries", got, "1 20 19")
	s.valid()
}

// The counts that cannot be written wait for the next look, and a refusal that cannot be written is written the next time.
func TestRefusals_withoutADatabase(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	simon := s.as("Simon Hunziker")
	for range 3 {
		_, _ = s.card(simon, s.leo)
	}
	s.clock.Advance(time.Minute)
	gone, cancel := context.WithCancel(s.as("Marc Bühler"))
	cancel()
	_, err := s.dpo.ListHealthAccess(gone, &healthv1.ListHealthAccessRequest{})
	want(t, "a look without a database", err, codes.Internal, "internal")
	if page := s.list(&healthv1.ListHealthAccessRequest{}); page.Entries[0].Reason != "2" {
		t.Errorf("the count is lost:\n%s", rows(page))
	}
}
