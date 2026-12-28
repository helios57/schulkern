package health_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// UJ-10.E50: a child whom a pickup restriction keeps from somebody puts her in no team, whether she coaches the child or stands in for her: a command that asks who
// reads the diagnoses gets the answer of the page.
func TestDiagnoses_keptChildGivesNoTeam(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	other := d.text(`SELECT e.student_id::text FROM student_enrollments e JOIN student_enrollments l USING (class_id, grade) WHERE l.student_id = $1::uuid AND e.student_id <> $1::uuid
		AND e.active_period @> DATE '2026-11-18' AND l.active_period @> DATE '2026-11-18' ORDER BY 1 LIMIT 1`, d.leo)
	d.ok(second(d.write(d.as("Andrea Brunner"), d.leo, 0, finding, true)))
	d.exec(`INSERT INTO consents (student_id, purpose, given_by, given_at) VALUES ($1::uuid, 'DIAGNOSIS_TEAM', $2::uuid, $3)`, d.leo, d.user("Mirjam Keller"), d.clock.Now())
	d.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE coach_user_id = $1::uuid`, d.user("Ruth Ammann"))
	ruth := d.as("Ruth Ammann")
	want(t, "nobody there", second(d.get(ruth, d.leo)), codes.PermissionDenied, "student")
	// She stands in for a classmate, which puts her into the team, until a restriction keeps this classmate from her: then in no call any more.
	d.away.standsIn = []string{other}
	d.ok(second(d.get(ruth, d.leo)))
	_, guard := namedfx.Named(t, ruth, d.pool, d.clock, other)
	command := guard(ruth, "/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument", &healthv1.OpenDiagnosisDocumentRequest{StudentId: d.leo})
	want(t, "a substitution", second(d.get(ruth, d.leo)), codes.PermissionDenied, "student")
	want(t, "a substitution in a command", second(d.get(command, d.leo)), codes.PermissionDenied, "student")
	d.away.standsIn = nil
	d.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, d.user("Ruth Ammann"), other)
	d.ok(second(d.get(ruth, d.leo)))
	want(t, "a coachee", second(d.get(command, d.leo)), codes.PermissionDenied, "student")
}
