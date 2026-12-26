package absences_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The week at a glance (UJ-09.S101): her own site and level at the beginning, each day with who is absent when and with the visits, no reason; the choice is kept.
func TestAbsenceWeek(t *testing.T) {
	s := newSchool(t)
	s.mustReport(mirjam, s.leo, days(date(2026, 11, 17), date(2026, 11, 18), whole))
	s.mustReport(mirjam, s.leo, days(date(2026, 11, 20), date(2026, 11, 20), pm))
	site := s.one(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	other := s.one(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.exec(`UPDATE classes SET site_id = CASE WHEN name = '3./4. Klasse' THEN $1::uuid ELSE $2::uuid END`, site, other)
	level := s.one(`SELECT student_level_id($1::uuid, '2026-11-17', '2026-11-17')::text`, s.leo)
	for _, v := range []struct{ name, day, site, level string }{{"Sara", "2026-11-19", site, ""}, {"Hans", "2026-11-19", other, ""}, {"Ida", "2026-11-20", site, level}, {"Vorbei", "2026-11-16", site, ""}} {
		s.exec(`INSERT INTO visits (day, site_id, level_id, parts, first_name, last_name, eats, updated_at) VALUES ($2::date, $3::uuid, NULLIF($4, '')::uuid, B'100', $1, 'Wenger', false, '2026-11-01')`, v.name, v.day, v.site, v.level)
	}
	week := func(who string, req *absencesv1.GetAbsenceWeekRequest) (*absencesv1.GetAbsenceWeekResponse, string) {
		t.Helper()
		out, err := s.svc.GetAbsenceWeek(s.as(who), req)
		if err != nil {
			t.Fatal(err)
		}
		var text []string
		for _, d := range out.Days {
			var names []string
			for _, a := range d.Absent {
				names = append(names, a.Name+map[[2]bool]string{{true, true}: " ganz", {true, false}: " am", {false, true}: " pm"}[[2]bool{a.Morning, a.Afternoon}])
			}
			for _, v := range d.Visits {
				names = append(names, v.Name+" "+v.From)
			}
			if d.NoSchool {
				names = append(names, "-")
			}
			text = append(text, strings.Join(names, ","))
		}
		return out, strings.Join(text, ";")
	}
	out, text := week(lukas, &absencesv1.GetAbsenceWeekRequest{})
	if text != ";Leo Keller ganz;Leo Keller ganz;Sara Wenger 07:30;Leo Keller pm,Ida Wenger 07:30" || out.Head.Scope.SiteId != site || out.Monday.Day != 16 || len(out.Head.Sites) != 2 {
		t.Errorf("the week of Lukas: %s, %v", text, out.Head)
	}
	if _, text := week(lukas, &absencesv1.GetAbsenceWeekRequest{Place: &corev1.ListScope{SiteId: other}}); strings.Contains(text, "Leo") || !strings.Contains(text, "Hans") {
		t.Errorf("another site: %s", text)
	}
	if _, text := week(karin, &absencesv1.GetAbsenceWeekRequest{Place: &corev1.ListScope{}}); !strings.Contains(text, "Leo") || !strings.Contains(text, "Hans") || !strings.Contains(text, "Sara") {
		t.Errorf("the whole school: %s", text)
	}
	s.exec(`INSERT INTO contact_list_scopes (user_id, list, site_id, updated_at) SELECT user_id, 'ABSENCES', $1::uuid, '2026-11-17' FROM users WHERE email = $2`, other, lukas)
	if out, _ := week(lukas, &absencesv1.GetAbsenceWeekRequest{}); out.Head.Scope.SiteId != other || !out.Head.Scope.Chosen {
		t.Errorf("the choice is not kept: %v", out.Head.Scope)
	}
	if _, text := week(karin, &absencesv1.GetAbsenceWeekRequest{Monday: date(2026, 12, 28)}); text != "-;-;-;-;-" {
		t.Errorf("in the holidays: %s", text)
	}
	s.clock.Set(at(2026, 11, 21, 10, 0))
	if out, _ := week(karin, &absencesv1.GetAbsenceWeekRequest{}); out.Monday.Day != 23 {
		t.Errorf("on a Saturday the week of %v", out.Monday)
	}
	s.clock.Set(at(2026, 11, 22, 10, 0))
	if out, _ := week(karin, &absencesv1.GetAbsenceWeekRequest{}); out.Monday.Day != 23 {
		t.Errorf("on a Sunday the week of %v", out.Monday)
	}
	for _, c := range []struct {
		field string
		req   *absencesv1.GetAbsenceWeekRequest
	}{{"monday", &absencesv1.GetAbsenceWeekRequest{Monday: date(2026, 11, 17)}}, {"site_id", &absencesv1.GetAbsenceWeekRequest{Place: &corev1.ListScope{SiteId: "x"}}},
		{"level_id", &absencesv1.GetAbsenceWeekRequest{Place: &corev1.ListScope{LevelId: "x"}}}} {
		_, err := s.svc.GetAbsenceWeek(s.as(karin), c.req)
		if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != c.field {
			t.Errorf("%s: %v", c.field, err)
		}
	}
	pool, cut := testfx.Faulty(t, s.pool)
	good, admin := s.pool, s.as(karin)
	s.wire(pool)
	cut.EveryStatement(t, good, "the week", `SELECT 'x'`, func() error {
		_, err := s.svc.GetAbsenceWeek(admin, &absencesv1.GetAbsenceWeekRequest{Monday: date(2026, 11, 16)})
		return err
	})
}
