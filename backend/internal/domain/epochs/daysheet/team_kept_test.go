package daysheet_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// REQ-CUST-SAFE-012: what the view *Team* warns of in a command holds no personal offering of a child kept from the caller, as the page holds none, and
// whether somebody whom the restriction names may stand in at a coaching does not say that the child is in it.
func TestTeamDay_warnsOfNoKeptChild(t *testing.T) {
	t.Parallel()
	s := newTeam(t)
	hers := s.offering("Töpfern", 1, 4, 4)
	s.exec(`UPDATE module_offerings SET personal_for_student_id = $2::uuid WHERE offering_id = $1::uuid`, hers, s.noah)
	s.exec(`DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid`, hers)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, hers, s.simon)
	meeting := func(ctx context.Context) ([]*epochsv1.TeamWarning, error) {
		req := &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: key(), Date: s.monday, Title: "Sitzung", StartsAt: "13:00", EndsAt: "18:00", UserIds: []string{s.simon}}
		out, err := s.team.SaveTeamMeeting(ctx, req)
		return out.GetWarnings(), err
	}
	substitute := func(ctx context.Context) ([]*epochsv1.TeamWarning, error) {
		req := &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.math, ReplacedId: s.petra, PersonId: s.simon}
		out, err := s.team.SaveSubstitute(ctx, req)
		return out.GetWarnings(), err
	}
	names := func(list []*epochsv1.TeamWarning) (n int) {
		for _, w := range list {
			if strings.HasPrefix(w.Title, "Töpfern") {
				n++
			}
		}
		return n
	}
	calls := map[string]func(context.Context) ([]*epochsv1.TeamWarning, error){"SaveTeamMeeting": meeting, "SaveSubstitute": substitute}
	for name, call := range calls {
		if got, err := call(s.office); err != nil || names(got) != 1 {
			t.Fatalf("%s of the office: %v %v", name, got, err)
		}
	}
	me, _ := session.PrincipalFrom(s.office)
	_, guard := namedfx.Named(t, s.office, s.pool, s.clock, s.noah)
	for name, call := range calls {
		if got, err := call(guard(s.office, "/schulkern.epochs.v1.TeamDayService/"+name, &epochsv1.SaveTeamMeetingRequest{})); err != nil || names(got) != 0 {
			t.Errorf("%s of the named person: %v %v", name, got, err)
		}
	}
	s.exec(`INSERT INTO coaching_appointment_students SELECT $1::uuid, student_id FROM students WHERE student_id <> $2::uuid LIMIT 1`, s.coaching, s.noah)
	for _, where := range []string{"in", "not in"} {
		req := &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.coaching, ReplacedId: s.petra, PersonId: me.UserID, Anyway: true}
		_, err := s.team.SaveSubstitute(guard(s.office, "/schulkern.epochs.v1.TeamDayService/SaveSubstitute", &epochsv1.SaveSubstituteRequest{}), req)
		s.deny("she stands in, the child is "+where+" it", err, codes.FailedPrecondition, "kept")
		s.exec(`DELETE FROM coaching_appointment_students WHERE student_id = $1::uuid`, s.noah)
	}
}
