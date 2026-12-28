package app

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// rawRoleReads are the SQL statements that read the bits of users.roles as they stand, by file, with the reason. Every other one asks roles_at, so a role
// whose last day is over neither opens anything nor is told anything before the job of the day has run (REQ-CUST-GOV-066, AGENTS.md §5).
//
// What stays raw decides nothing about somebody who acts or is told: the stricter side of the second factor (a former role still owes it), the statements
// that change the bits, and lists of the staff, where a name of yesterday goes with the job.
var rawRoleReads = map[string]struct {
	lines int
	why   string
}{
	"internal/core/auth/passkey.go":                    {1, "whether a passkey is a second factor: a former role still owes one"},
	"internal/core/auth/recover.go":                    {2, "whether a recovery waits for the factor; whom the operator recovers: the last school admin stays one"},
	"internal/core/auth/tickets.go":                    {1, "whether the session owes a second factor: a former role still does"},
	"internal/core/people/admins.go":                   {2, "AdminSpans: the bits with their days, which it reads itself"},
	"internal/core/people/guardians.go":                {1, "takes the bit of a guardian"},
	"internal/core/people/handover.go":                 {3, "takes the bits of the staff"},
	"internal/core/adapters/roster.go":                 {1, "who of the file can lead a class: chosen, as in the lists"},
	"internal/core/ical/office.go":                     {1, "the list of the teachers' calendars; the link itself asks roles_at"},
	"internal/core/people/classes_admin.go":            {1, "whether a class still has its teacher"},
	"internal/core/people/coaches.go":                  {2, "the list of the teachers"},
	"internal/core/people/coachrole.go":                {2, "who gets the role coach, which grants nothing"},
	"internal/core/people/deputies.go":                 {1, "who is chosen as a deputy; what she reads is asked at the door"},
	"internal/core/people/invite.go":                   {1, "who can be invited"},
	"internal/core/people/locks.go":                    {1, "who is chosen as a teacher; what she reads is asked at the door"},
	"internal/core/people/people.go":                   {1, "whether an address is a student's account: she is no guardian"},
	"internal/core/people/read.go":                     {6, "the list and its search, and the page of the staff (both show the roles of today)"},
	"internal/core/people/recoveries.go":               {1, "recoveries that end with the bits of the people they stand on"},
	"internal/core/people/similar.go":                  {1, "the roles shown beside an account with a similar name"},
	"internal/core/people/teamat.go":                   {1, "whether the end of a last function is still to be carried out: until then nobody counts as having left, so nothing of hers is deleted"},
	"internal/core/people/waves.go":                    {3, "the groups of an invitation wave"},
	"internal/core/schoolyear/change.go":               {1, "who can lead a class of the new year: chosen, as in the lists"},
	"internal/core/schoolyear/yearrpc/service.go":      {1, "the choice of a class teacher for the new year"},
	"internal/core/staff/exit.go":                      {1, "the past exit of somebody who works here no more"},
	"internal/core/staff/service.go":                   {1, "whether a page of the staff exists"},
	"internal/core/staff/service_exit.go":              {1, "whether a page of the staff exists"},
	"internal/domain/absences/requests.go":             {2, "leaves out who never had the role before roles_at decides: a day only takes a bit away"},
	"internal/domain/comm/away.go":                     {1, "the choice of a stand-in"},
	"internal/domain/comm/conferences.go":              {2, "whether the teacher of a booked conference still works here"},
	"internal/domain/comm/conferences_teacher.go":      {2, "the choice of a teacher"},
	"internal/domain/epochs/importer/evaluate.go":      {1, "the teachers of the file"},
	"internal/domain/epochs/offerings/service.go":      {6, "the choice of the teachers of an offering, and who is taken over into a copy"},
	"internal/domain/epochs/plans/decide.go":           {1, "in which capacity somebody decided, shown beside the decision"},
	"internal/domain/learning/yearreport/templates.go": {1, "the choice of the people of a field"},
	"internal/domain/meals/service.go":                 {2, "the address of the office on a page"},
}

func TestRoleReads_theRawOnesAreNamed(t *testing.T) {
	bits := regexp.MustCompile(`\broles &[^&^]`)
	got := map[string]int{}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() && (d.Name() == "gen" || d.Name() == "seed") {
			if err == nil {
				err = fs.SkipDir
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for line := range strings.Lines(string(text)) {
			if bits.MatchString(line) {
				got[filepath.ToSlash(rel)]++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for file := range maps.Keys(rawRoleReads) {
		if got[file] != rawRoleReads[file].lines {
			t.Errorf("%s: %d raw reads of users.roles, %d are named (%s)", file, got[file], rawRoleReads[file].lines, rawRoleReads[file].why)
		}
	}
	for file, n := range got {
		if _, named := rawRoleReads[file]; !named {
			t.Errorf("%s: %d raw reads of users.roles; ask roles_at, or name the reason here", file, n)
		}
	}
}
