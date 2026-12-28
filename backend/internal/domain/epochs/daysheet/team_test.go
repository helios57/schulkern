package daysheet_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// The view *Team* of the day sheet (#565; REQ-CUST-GOV-100 to -103) on Monday 2 November 2026: windows from 08:30, 09:15, 10:15 and two in the afternoon.
// Petra Lang teaches Mathematik in window 4 and coaches Noah in window 1, Lukas Meier works at the same place in the morning, Simon Hunziker at the other site.
type teamSite struct {
	*site
	team                 *daysheet.TeamService
	staffPlan            *onsite.Service
	petra, lukas, simon  string
	lernwil, spielhausen string
	level                string
	math, coaching       string
	monday               *commonv1.LocalDate
	office               context.Context
	noah                 string
	quiet                *slog.Logger
}

func newTeam(t *testing.T) *teamSite {
	t.Helper()
	s := &teamSite{site: newSite(t), monday: date(2026, 11, 2), quiet: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.at(2026, 10, 6)
	s.lernwil = s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	s.spielhausen = s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.level = s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	id := func(last string) string {
		return s.id(`SELECT user_id::text FROM users WHERE last_name = $1 AND roles & $2 <> 0`, last, int32(authz.RoleTeacher))
	}
	s.petra, s.lukas, s.simon = id("Lang"), id("Meier"), id("Hunziker")
	s.noah = s.student("Noah", "Stucki")
	s.math = s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	s.enrol(s.math, s.noah)
	s.exec(`DELETE FROM module_offering_teachers WHERE offering_id = $1::uuid`, s.math)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, s.math, s.petra)
	s.coaching = s.id(`INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, window_id, repeat, first_day, updated_at, row_version)
		VALUES ($1::uuid, default_time_grid_id(), 1, $2::uuid, 'WEEKLY', '2026-10-05', $3, 1) RETURNING appointment_id::text`, s.petra, s.window(1, 1), s.clock.Now())
	s.exec(`INSERT INTO coaching_appointment_students VALUES ($1::uuid, $2::uuid)`, s.coaching, s.noah)
	s.at(2026, 11, 2)
	s.office = s.staff(authz.RoleSecretary)
	s.staffPlan = onsite.NewService(s.pool, s.clock, s.quiet, nil)
	s.team = daysheet.NewTeamService(s.svc, command.Runner{Pool: s.pool, Clock: s.clock, Log: s.quiet})
	s.svc.WithDuty(&duty.Hooks{Lessons: daysheet.Lessons{}})
	s.plan(s.petra, s.lernwil, s.level, 1, 2, 3)
	s.plan(s.lukas, s.lernwil, s.level, 1, 2)
	s.plan(s.simon, s.spielhausen, s.level, 1, 2, 3)
	return s
}

// plan gives somebody her Monday.
func (s *teamSite) plan(id, site, level string, parts ...corev1.DayPart) {
	s.t.Helper()
	var slots []*corev1.StaffSlot
	for _, part := range parts {
		slots = append(slots, &corev1.StaffSlot{Weekday: 1, Part: part, SiteId: site, LevelId: level})
	}
	if _, err := s.staffPlan.SaveStaffPlan(s.office, &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: id, From: s.monday, Slots: slots,
		ExpectedVersion: s.version(id)}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *teamSite) version(id string) (v int64) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), `SELECT coalesce(max(row_version), 0) FROM staff_members WHERE user_id = $1::uuid`, id).Scan(&v); err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *teamSite) read(ctx context.Context, site string) *epochsv1.GetTeamDayResponse {
	s.t.Helper()
	got, err := s.team.GetTeamDay(ctx, &epochsv1.GetTeamDayRequest{Date: s.monday, SiteId: site, LevelId: s.level})
	if err != nil {
		s.t.Fatal(err)
	}
	return got
}

// row writes the blocks of somebody: "-" off, "." here and free, "x" away, "@" elsewhere, "?" without a plan, and what she does in a block, with ! for
// something else at that time, ~ outside her plan, > as a substitute, < replaced, * open; then her reminders.
func row(got *epochsv1.GetTeamDayResponse, id string) string {
	var out []string
	for _, p := range got.People {
		if p.PersonId != id {
			continue
		}
		for _, c := range p.Cells {
			text := []string{map[epochsv1.TeamBlockState]string{0: "?", 1: "-", 2: ".", 3: "@", 4: "x"}[c.State]}
			for i, d := range c.Duties {
				if i == 0 && text[0] == "." {
					text[0] = ""
				}
				text = append(text, lessonText(d))
			}
			out = append(out, strings.Join(text, ""))
		}
		for _, r := range p.Reminders {
			text := r.StartsAt + " " + r.Title
			if r.Duty != nil {
				text += lessonText(r.Duty)
			}
			if len(r.With) > 0 {
				text += " mit " + strings.Join(r.With, ", ")
			}
			text += signs(r.Warnings)
			out = append(out, text)
		}
		if p.Note != "" {
			out = append(out, "note "+p.Note)
		}
		return strings.Join(out, " | ")
	}
	return "not there"
}

func signs(list []*epochsv1.TeamWarning) (text string) {
	for _, w := range list {
		if w.Outside {
			text += "~"
		} else {
			text += "!"
		}
	}
	return text
}

func lessonText(d *epochsv1.TeamDuty) string {
	text := "M"
	if d.Coaching {
		text = "C(" + strings.Join(d.Children, ",") + ")"
	}
	text += signs(d.Warnings)
	for _, x := range []struct {
		on   bool
		sign string
	}{{d.Substitute, ">"}, {d.SubstitutedBy != "", "<" + d.SubstitutedBy}, {d.Open, "*"}, {d.Elsewhere, "#"}} {
		if x.on {
			text += x.sign
		}
	}
	return text
}

func (s *teamSite) expect(got *epochsv1.GetTeamDayResponse, id, want string) {
	s.t.Helper()
	if text := row(got, id); text != want {
		s.t.Errorf("row %q, want %q", text, want)
	}
}

func (s *teamSite) deny(what string, err error, want codes.Code, message string) {
	s.t.Helper()
	if status.Code(err) != want || status.Convert(err).Message() != message {
		s.t.Errorf("%s: %v, want %s %q", what, err, want, message)
	}
}

func (s *teamSite) told(kind string) string {
	s.t.Helper()
	return s.id(`SELECT coalesce(string_agg(u.last_name, ', ' ORDER BY u.last_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func (s *teamSite) substitute(duty, person, seen string) error {
	_, err := s.team.SaveSubstitute(s.office, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: duty, ReplacedId: s.petra, PersonId: person, Seen: seen, Anyway: true})
	return err
}

func (s *teamSite) away(ctx context.Context, person, seen string, times ...string) error {
	req := &epochsv1.SetTeamAwayRequest{IdempotencyKey: key(), PersonId: person, Date: s.monday, Seen: seen}
	for _, x := range times {
		if x == "day" {
			req.WholeDay = true
			continue
		}
		from, until, _ := strings.Cut(x, "-")
		req.Times = append(req.Times, &epochsv1.TeamTime{StartsAt: from, EndsAt: until})
	}
	_, err := s.team.SetTeamAway(ctx, req)
	return err
}

func (s *teamSite) seen(id string) string {
	s.t.Helper()
	for _, p := range s.read(s.office, s.lernwil).People {
		if p.PersonId == id {
			return p.AwaySeen
		}
	}
	return ""
}

// UJ-17.S245: who works at the place, with an offering, a coaching or nothing, and who works elsewhere; the PDF says the same.
func TestTeamDay(t *testing.T) {
	s := newTeam(t)
	got := s.read(s.office, s.lernwil)
	s.expect(got, s.petra, "C(Noah) | . | . | M | .")
	s.expect(got, s.lukas, ". | . | . | - | -")
	s.expect(got, s.simon, "not there")
	if got.Present != 2 || !got.MayEnter || len(got.Open) != 0 {
		t.Errorf("present %d, may enter %t, open %v", got.Present, got.MayEnter, got.Open)
	}
	if got.People[0].Name != "Lukas M." || got.People[1].Name != "Petra L." {
		t.Errorf("names %q, %q", got.People[0].Name, got.People[1].Name)
	}
	other := s.read(s.office, s.spielhausen)
	s.expect(other, s.simon, ". | . | . | . | .")
	s.expect(other, s.petra, "not there")
	// Whoever is planned for a morning here and an afternoon there is on both pages, and grey says where.
	s.exec(`DELETE FROM staff_plans`)
	s.plan(s.lukas, s.lernwil, s.level, 1)
	s.exec(`INSERT INTO staff_plan_parts SELECT member_id, valid_from, weekday, 3::smallint, $1::uuid, level_id FROM staff_plan_parts`, s.spielhausen)
	got = s.read(s.as(s.lukas), s.lernwil)
	s.expect(got, s.lukas, ". | . | . | @ | @")
	if c := got.People[0].Cells[4]; c.Place != "Spielhausen · Primarschule" {
		t.Errorf("elsewhere %q", c.Place)
	}
	// Without a plan nobody knows when she works; she stands with her lessons, and nothing warns.
	s.expect(got, s.petra, "?C(Noah) | ? | ? | ?M | ?")
	if got.MayEnter || got.Present != 2 || len(got.Substitutes) != 0 {
		t.Errorf("a teacher reads: %t, %d, %v", got.MayEnter, got.Present, got.Substitutes)
	}
	// A new page opens on the place and the day of the reader.
	mine, err := s.team.GetTeamDay(s.as(s.lukas), &epochsv1.GetTeamDayRequest{})
	if err != nil || mine.SiteId != s.lernwil || mine.LevelId != s.level || mine.Date.Day != 2 {
		t.Errorf("opened on %v, %v", mine, err)
	}
	pdf, err := s.team.GetTeamDayPdf(s.as(s.lukas), &epochsv1.GetTeamDayPdfRequest{Day: &epochsv1.GetTeamDayRequest{Date: s.monday, SiteId: s.lernwil, LevelId: s.level}})
	if err != nil {
		t.Fatal(err)
	}
	lines := text(pdf.File.Data)
	for _, want := range []string{"Heute da: 2", "Lukas M.", "Petra L.", "Coaching", "Noah", "Notizen für diesen Tag"} {
		if !has(lines, want) {
			t.Errorf("the PDF misses %q in %q", want, lines)
		}
	}
	for name, req := range map[string]*epochsv1.GetTeamDayRequest{"site_id": {SiteId: "x"}, "level_id": {LevelId: "x"}} {
		_, err := s.team.GetTeamDay(s.office, req)
		s.deny(name, err, codes.InvalidArgument, name)
	}
	_, err = s.team.GetTeamDay(s.office, &epochsv1.GetTeamDayRequest{SiteId: s.math})
	s.deny("no site", err, codes.NotFound, "site")
	// Families and the data protection read nothing.
	for _, role := range []authz.Role{authz.RoleGuardian} {
		_, err := s.team.GetTeamDay(s.staff(role), &epochsv1.GetTeamDayRequest{})
		s.deny("a family", err, codes.PermissionDenied, "team_day")
	}
}

// UJ-17.S246 UJ-17.E245: an absence for a block or the day opens the lessons, names who is there and free, and says no reason; a stale page is refused.
// @UJ-17.E245
func TestTeamDay_away(t *testing.T) {
	s := newTeam(t)
	block := s.id(`SELECT to_char(starts_at, 'HH24:MI') || '-' || to_char(ends_at, 'HH24:MI') FROM time_windows WHERE time_window_id = $1::uuid`, s.window(1, 1))
	if err := s.away(s.office, s.petra, "", block); err != nil {
		t.Fatal(err)
	}
	got := s.read(s.as(s.lukas), s.lernwil)
	s.expect(got, s.petra, "xC(Noah)* | . | . | M | .")
	if len(got.Open) != 1 || len(got.Open[0].Free) != 1 || got.Open[0].Free[0].Id != s.lukas || got.Open[0].Away[0] != "Petra L." || got.Present != 2 {
		t.Errorf("open %v, present %d", got.Open, got.Present)
	}
	if got.People[1].AwaySeen != "" {
		t.Errorf("a colleague reads %v", got.People[1])
	}
	if free, err := onsite.WorkersOn(context.Background(), s.pool, s.clock.Now()); err != nil || len(free) == 0 || s.count(`SELECT count(*) FROM staff_absences`) != "0" {
		t.Errorf("the mark is an absence of the staff plan: %v, %v", free, err)
	}
	s.deny("a stale page", s.away(s.office, s.petra, "", "day"), codes.Aborted, "stale")
	if err := s.away(s.office, s.petra, s.seen(s.petra), "day"); err != nil {
		t.Fatal(err)
	}
	got = s.read(s.office, s.lernwil)
	s.expect(got, s.petra, "xC(Noah)* | x | x | xM* | x")
	if len(got.Open) != 2 || len(got.Open[1].Free) != 0 || got.Present != 1 {
		t.Errorf("the whole day: %v, present %d", got.Open, got.Present)
	}
	if err := s.away(s.office, s.petra, s.seen(s.petra)); err != nil {
		t.Fatal(err)
	}
	s.expect(s.read(s.office, s.lernwil), s.petra, "C(Noah) | . | . | M | .")
	// Everybody enters her own absence, nobody that of somebody else.
	if err := s.away(s.as(s.lukas), "", "", "09:15-10:00"); err != nil {
		t.Error(err)
	}
	if err := s.away(s.as(s.lukas), s.petra, "", "day"); status.Code(err) != codes.PermissionDenied {
		t.Errorf("a colleague's absence: %v", err)
	}
	s.deny("times over each other", s.away(s.office, s.simon, "", "09:15-10:00", "09:30-11:00"), codes.InvalidArgument, "times")
}

// UJ-17.S246: *nicht da* counts also at a time at which the staff plan says that she does not work, and a lesson is open when nobody who holds it is there.
func TestTeamDay_awayOutsideThePlan(t *testing.T) {
	open := func(s *teamSite, what, want string) {
		s.t.Helper()
		var out []string
		for _, x := range s.read(s.office, s.lernwil).Open {
			out = append(out, x.Duty.Title+strings.Join(x.Duty.Children, ","))
		}
		if got := strings.Join(out, "; "); got != want {
			s.t.Errorf("%s: open %q, want %q", what, got, want)
		}
	}
	const math = "Mathematik: Prozentrechnen"
	t.Run("a substitute", func(t *testing.T) {
		t.Parallel()
		s := newTeam(t)
		if err := s.away(s.office, s.petra, "", "day"); err != nil {
			t.Fatal(err)
		}
		if err := s.substitute(s.math, s.lukas, ""); err != nil { // he is planned in the morning only
			t.Fatal(err)
		}
		open(s, "he comes", "Noah")
		if err := s.away(s.office, s.lukas, "", "day"); err != nil {
			t.Fatal(err)
		}
		open(s, "he is not there either", "Noah; "+math)
		s.expect(s.read(s.office, s.lernwil), s.lukas, "x | x | x | xM>* | x")
	})
	t.Run("a teacher", func(t *testing.T) {
		t.Parallel()
		s := newTeam(t)
		s.exec(`DELETE FROM staff_plans`)
		s.plan(s.petra, s.lernwil, s.level, 1)
		open(s, "she does not work then", math)
		if err := s.away(s.office, s.petra, "", "day"); err != nil {
			t.Fatal(err)
		}
		open(s, "marked", "Noah; "+math)
	})
	t.Run("a day off", func(t *testing.T) {
		t.Parallel()
		s := newTeam(t)
		s.exec(`INSERT INTO staff_days (member_id, day, part, there) SELECT member_id, '2026-11-02', part, false FROM staff_members, generate_series(1, 3) part WHERE user_id = $1::uuid`, s.petra)
		open(s, "she does not work on that day", "Noah; "+math)
		if err := s.away(s.office, s.petra, "", "day"); err != nil {
			t.Fatal(err)
		}
		open(s, "marked", "Noah; "+math)
		s.expect(s.read(s.office, s.lernwil), s.petra, "xC(Noah)* | x | x | xM* | x")
	})
}

// UJ-17.S247 UJ-17.E246: the office enters a substitute for the day; she checks the module in on this day alone, she alone hears of it, and nothing blocks.
// @UJ-17.E246
func TestTeamDay_substitute(t *testing.T) {
	s := newTeam(t)
	s.exec(`DELETE FROM notifications`)
	simon := s.as(s.simon)
	mark := func() error {
		_, err := s.svc.SetNotThere(simon, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: s.noah, Date: s.monday, WindowId: s.window(1, 4)})
		return err
	}
	s.exec(`DELETE FROM module_offering_teachers WHERE user_id = $1::uuid`, s.simon)
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, s.simon)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid`, s.simon, s.lukas)
	if err := mark(); status.Code(err) != codes.PermissionDenied {
		t.Errorf("before: %v", err)
	}
	if err := s.away(s.office, s.petra, "", "day"); err != nil {
		t.Fatal(err)
	}
	if err := s.substitute(s.math, s.simon, ""); err != nil {
		t.Fatal(err)
	}
	got := s.read(s.office, s.lernwil)
	s.expect(got, s.petra, "xC(Noah)* | x | x | xM<Simon H. | x")
	s.expect(got, s.simon, "@ | @ | @ | @M~> | @")
	if len(got.Open) != 1 {
		t.Errorf("open %v", got.Open)
	}
	if told := s.told(covers.KindSubstitute); told != "Hunziker" {
		t.Errorf("told %q", told)
	}
	if err := mark(); err != nil {
		t.Errorf("the substitute marks: %v", err)
	}
	if _, err := s.svc.SetNotThere(simon, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: s.noah, Date: date(2026, 11, 9), WindowId: s.window(1, 4)}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("another day: %v", err)
	}
	s.deny("a stale page", s.substitute(s.math, s.lukas, ""), codes.Aborted, "stale")
	s.deny("herself", s.substitute(s.coaching, s.petra, ""), codes.FailedPrecondition, "own")
	s.deny("no such lesson", s.substitute(s.petra, s.simon, ""), codes.NotFound, "duty")
	s.deny("nobody", s.substitute(s.coaching, s.math, ""), codes.NotFound, "person")
	// Lukas is there in the morning only: the answer says so and nothing is stored, until the office saves it anyway.
	asked := &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.math, ReplacedId: s.petra, PersonId: s.lukas, Seen: s.simon}
	if out, err := s.team.SaveSubstitute(s.office, asked); err != nil || len(out.Warnings) != 1 || !out.Warnings[0].Outside || out.Warnings[0].Name != "Lukas Meier" ||
		out.Warnings[0].Part != corev1.DayPart_DAY_PART_AFTERNOON || out.Warnings[0].Weekday != 1 {
		t.Errorf("warnings %v, %v", out, err)
	}
	s.expect(s.read(s.office, s.lernwil), s.simon, "@ | @ | @ | @M~> | @")
	if err := s.substitute(s.math, s.lukas, s.simon); err != nil {
		t.Fatal(err)
	}
	s.expect(s.read(s.office, s.lernwil), s.lukas, ". | . | . | -M~> | -")
	s.exec(`UPDATE module_offerings SET first_window = 1, last_window = 1 WHERE offering_id = $1::uuid`, s.math)
	if err := s.substitute(s.coaching, s.lukas, ""); err != nil {
		t.Fatal(err)
	}
	s.expect(s.read(s.office, s.lernwil), s.lukas, "M!>C(Noah)!> | . | . | - | -")
	if err := s.substitute(s.math, "", s.lukas); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM day_substitutions`); n != "1" {
		t.Errorf("%s substitutions", n)
	}
	// Lukas teaches it with her and both are away: each has a substitute of her own, and what one entry says leaves the other as it is.
	s.exec(`UPDATE module_offerings SET first_window = 4, last_window = 4 WHERE offering_id = $1::uuid`, s.math)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id, lead) VALUES ($1::uuid, $2::uuid, false)`, s.math, s.lukas)
	ruth := s.id(`SELECT user_id::text FROM users WHERE last_name = 'Ammann' AND roles & $1 <> 0`, int32(authz.RoleTeacher))
	s.exec(`DELETE FROM notifications`)
	for replaced, person := range map[string]string{s.petra: s.simon, s.lukas: ruth} {
		if _, err := s.team.SaveSubstitute(s.office, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.math, ReplacedId: replaced, PersonId: person, Anyway: true}); err != nil {
			t.Fatal(err)
		}
	}
	got = s.read(s.office, s.lernwil)
	s.expect(got, s.petra, "xC(Noah)<Lukas M. | x | x | xM<Simon H. | x")
	s.expect(got, s.lukas, "C(Noah)> | . | . | -M<Ruth A. | -")
	if told := s.told(covers.KindSubstitute); told != "Ammann, Hunziker" {
		t.Errorf("two substitutes, told %q", told)
	}
	if err := s.substitute(s.math, "", s.simon); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM day_substitutions WHERE offering_id IS NOT NULL`); n != "1" {
		t.Errorf("%s substitutes left at the offering", n)
	}
	_, err := s.team.SaveSubstitute(s.office, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.coaching, ReplacedId: s.simon, PersonId: ruth})
	s.deny("for somebody who does not hold it", err, codes.NotFound, "replaced")
	_, err = s.team.SaveSubstitute(s.as(s.lukas), &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.math, ReplacedId: s.petra, PersonId: s.lukas})
	s.deny("a teacher", err, codes.PermissionDenied, "team_day")
	_, err = s.team.SaveSubstitute(s.office, &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: date(2026, 10, 26), DutyId: s.math, ReplacedId: s.petra, PersonId: s.lukas})
	s.deny("a day that is over", err, codes.InvalidArgument, "date")
}

// UJ-10.E50: a coaching of a child kept from the reader is not on her page and not in her PDF, she cannot stand in there, and standing in for a child kept
// from her gives her no right, in a call that judges everybody too, which knows nothing of who is kept back.
func TestTeamDay_keptChild(t *testing.T) {
	s := newTeam(t)
	if err := s.substitute(s.math, s.simon, ""); err != nil {
		t.Fatal(err)
	}
	ctx := s.as(s.simon)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, s.noah)
	sheet := daysheet.NewService(pool, s.clock, s.quiet)
	team := daysheet.NewTeamService(sheet, command.Runner{Pool: pool, Clock: s.clock, Log: s.quiet})
	req := &epochsv1.GetTeamDayRequest{Date: s.monday, SiteId: s.lernwil, LevelId: s.level}
	got, err := team.GetTeamDay(guard(ctx, "/schulkern.epochs.v1.TeamDayService/GetTeamDay", req), req)
	if err != nil {
		t.Fatal(err)
	}
	s.expect(got, s.petra, ". | . | . | M<Simon H. | .")
	print := &epochsv1.GetTeamDayPdfRequest{Day: req}
	pdf, err := team.GetTeamDayPdf(guard(ctx, "/schulkern.epochs.v1.TeamDayService/GetTeamDayPdf", print), print)
	if err != nil || has(text(pdf.File.Data), "Noah") {
		t.Errorf("the PDF: %v", err)
	}
	s.deny("a coaching of the child", s.substitute(s.coaching, s.simon, ""), codes.FailedPrecondition, "kept")
	hooks := &duty.Hooks{Lessons: daysheet.Lessons{}, Substitutions: stands{s.simon: {s.noah}}}
	day := s.clock.Now()
	for name, list := range map[string]func() ([]string, error){
		"a lesson": func() ([]string, error) { return hooks.StandsInLesson(context.Background(), s.pool, day, s.simon) },
		"a class":  func() ([]string, error) { return hooks.StandsInFor(context.Background(), s.pool, day, s.simon) },
	} {
		if whom, err := list(); err != nil || len(whom) != 0 {
			t.Errorf("standing in for %s: %v, %v", name, whom, err)
		}
	}
}

// UJ-17.S248 UJ-17.E247: a meeting stands at everybody who takes part; a teacher enters her own ones, and nobody changes one of others.
// @UJ-17.E247
func TestTeamDay_meetings(t *testing.T) {
	s := newTeam(t)
	s.exec(`DELETE FROM notifications`)
	lukas := s.as(s.lukas)
	save := func(ctx context.Context, id string, version int64, title, from, until string, people ...string) (*epochsv1.SaveTeamMeetingResponse, error) {
		return s.team.SaveTeamMeeting(ctx, &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: key(), MeetingId: id, ExpectedVersion: version, Date: s.monday, Title: title, StartsAt: from, EndsAt: until, UserIds: people, Anyway: true})
	}
	made, err := save(lukas, "", 0, "Besprechung", "16:00", "", s.lukas, s.petra)
	if err != nil {
		t.Fatal(err)
	}
	got := s.read(lukas, s.lernwil)
	s.expect(got, s.petra, "C(Noah) | . | . | M | . | 16:00 Besprechung mit Lukas M.")
	if told := s.told(dates.KindEntered); told != "Lang" || len(got.Meetings) != 1 {
		t.Errorf("told %q, meetings %v", told, got.Meetings)
	}
	if seen := s.read(s.as(s.simon), s.lernwil); len(seen.Meetings) != 0 {
		t.Errorf("a colleague changes %v", seen.Meetings)
	}
	_, err = save(lukas, "", 0, "Fremd", "16:00", "", s.petra)
	s.deny("without herself", err, codes.PermissionDenied, "others")
	_, err = save(s.as(s.simon), made.Id, made.Version, "Fremd", "16:00", "", s.simon)
	s.deny("a meeting of others", err, codes.PermissionDenied, "others")
	_, err = save(lukas, made.Id, 9, "Besprechung", "16:00", "", s.lukas)
	s.deny("a stale page", err, codes.Aborted, "stale")
	_, err = save(lukas, "", 0, "Besprechung", "16:00", "15:00", s.lukas)
	s.deny("ends before it starts", err, codes.InvalidArgument, "ends_at")
	parent := s.id(`SELECT user_id::text FROM users WHERE roles = $1 LIMIT 1`, int32(authz.RoleGuardian))
	_, err = save(lukas, "", 0, "Besprechung", "16:00", "", s.lukas, parent)
	s.deny("a parent", err, codes.InvalidArgument, "user_ids")
	// Into the lesson of Petra, without Lukas and with Simon: she is told the change, he comes in, and her row says that she is planned twice.
	s.exec(`DELETE FROM notifications`)
	moved, err := save(s.office, made.Id, made.Version, "Besprechung", "08:40", "08:50", s.petra, s.simon)
	if err != nil {
		t.Fatal(err)
	}
	if told := s.told(dates.KindEntered) + "; " + s.told(dates.KindMoved) + "; " + s.told(dates.KindTakenOff); told != "Hunziker; Lang; Meier" {
		t.Errorf("told %q", told)
	}
	s.expect(s.read(s.office, s.lernwil), s.petra, "C(Noah)! | . | . | M | . | 08:40 Besprechung mit Simon H.!")
	// Without "anyway" the answer says what she has at that time, and nothing is stored.
	out, err := s.team.SaveTeamMeeting(s.office, &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: key(), Date: s.monday, Title: "Zweite", StartsAt: "08:45", UserIds: []string{s.petra}})
	if err != nil || out.Id != "" || len(out.Warnings) != 2 || out.Warnings[0].Children[0] != "Noah" || out.Warnings[0].StartsAt != "08:30" || out.Warnings[1].Title != "Besprechung" {
		t.Errorf("warnings %v, %v", out, err)
	}
	// It is a date of the school: those who take part have it in their calendars, a colleague and the office do not.
	for who, want := range map[string]int{s.simon: 1, s.lukas: 0} {
		if got, err := (dates.CalendarSource{Clock: s.clock}).TeacherEvents(context.Background(), s.pool, ical.Asked{From: s.clock.Now()}, who); err != nil || len(got) != want {
			t.Errorf("calendar of %s: %v, %v", who, got, err)
		}
	}
	if _, err := s.team.RemoveTeamMeeting(lukas, &epochsv1.RemoveTeamMeetingRequest{IdempotencyKey: key(), MeetingId: made.Id, ExpectedVersion: moved.Version}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("he does not take part any more: %v", err)
	}
	if _, err := s.team.RemoveTeamMeeting(s.as(s.petra), &epochsv1.RemoveTeamMeetingRequest{IdempotencyKey: key(), MeetingId: made.Id, ExpectedVersion: moved.Version}); err != nil {
		t.Error(err)
	}
	s.expect(s.read(s.office, s.lernwil), s.petra, "C(Noah) | . | . | M | .")
	// A date for the team alone with a time stands at everybody who is entered on it; a draft and a date for the parents do not.
	year := s.id(`SELECT academic_year_id::text FROM academic_years WHERE period @> DATE '2026-11-02'`)
	for title, x := range map[string][3]string{"Teamabend": {"19:00", "false", "true"}, "Entwurf": {"18:00", "true", "true"}, "Elternabend": {"20:00", "false", "false"}} {
		s.exec(`WITH d AS (INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, starts_at, draft, team_only)
			SELECT $1::uuid, (SELECT kind_id FROM date_kinds WHERE NOT day_off LIMIT 1), $2, '2026-11-02', '2026-11-02', $3::text::time, $4::text::boolean, $6::text::boolean RETURNING date_id)
			INSERT INTO school_date_team (date_id, user_id) SELECT date_id, $5::uuid FROM d`, year, title, x[0], x[1], s.petra, x[2])
	}
	s.expect(s.read(s.office, s.lernwil), s.petra, "C(Noah) | . | . | M | . | 19:00 Teamabend")
}

// UJ-17.S249 UJ-17.E248: everybody writes the note in her own row, the office every one and that of the day; what was entered goes when the school year is over.
func TestTeamDay_notes(t *testing.T) {
	s := newTeam(t)
	note := func(ctx context.Context, user, text string, version int64) (*epochsv1.SaveTeamNoteResponse, error) {
		req := &epochsv1.SaveTeamNoteRequest{IdempotencyKey: key(), Date: s.monday, UserId: user, Text: text, ExpectedVersion: version}
		if user == "" {
			req.SiteId, req.LevelId = s.lernwil, s.level
		}
		return s.team.SaveTeamNote(ctx, req)
	}
	lukas := s.as(s.lukas)
	made, err := note(lukas, s.lukas, "Schlüssel mitnehmen", 0)
	if err != nil || made.Version != 1 {
		t.Fatalf("%v, %v", made, err)
	}
	_, err = note(lukas, s.lukas, "Anders", 0)
	s.deny("a stale page", err, codes.Aborted, "stale")
	_, err = note(lukas, s.petra, "Fremd", 0)
	s.deny("the note of somebody else", err, codes.PermissionDenied, "others")
	_, err = note(lukas, "", "Fremd", 0)
	s.deny("the note of the day", err, codes.PermissionDenied, "others")
	_, err = note(s.office, s.noah, "Fremd", 0)
	s.deny("no colleague", err, codes.NotFound, "person")
	if _, err := note(s.office, "", "Feueralarm um 10 Uhr", 0); err != nil {
		t.Fatal(err)
	}
	got := s.read(lukas, s.lernwil)
	s.expect(got, s.lukas, ". | . | . | - | - | note Schlüssel mitnehmen")
	if got.Note != "Feueralarm um 10 Uhr" || got.NoteVersion != 1 || s.read(lukas, s.spielhausen).Note != "" {
		t.Errorf("the note of the day %q", got.Note)
	}
	// Two who write the first note at the same time: one of them is told that the page is old.
	var wait sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wait.Go(func() { _, results[i] = note(s.office, s.petra, "gleichzeitig", 0) })
	}
	wait.Wait()
	if (results[0] == nil) == (results[1] == nil) {
		t.Errorf("both at once: %v", results)
	}
	var last time.Time
	if err := s.pool.QueryRow(context.Background(), `SELECT upper(period) - 1 FROM academic_years WHERE period @> DATE '2026-11-02'`).Scan(&last); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		day  time.Time
		want string
	}{{last, "2"}, {last.AddDate(0, 0, 1), "0"}} {
		if err := daysheet.Maintain(context.Background(), s.pool, x.day.Add(12*time.Hour)); err != nil || s.count(`SELECT count(*) FROM team_person_notes`) != x.want {
			t.Errorf("on %s: %v", x.day, err)
		}
	}
}

func TestTeamRenderer(t *testing.T) {
	for want, v := range map[string]notify.View{
		"Du übernimmst eine Stellvertretung: Turnen (02.11.2026, 10:15–11:00).":                                             {Kind: covers.KindSubstitute, Params: notify.Params{Subject: "Turnen", Before: "2026-11-02|10:15–11:00", After: "in"}},
		"Deine Stellvertretung ist aufgehoben: Coaching (02.11.2026, 08:30–09:15).":                                         {Kind: covers.KindSubstitute, Params: notify.Params{Before: "2026-11-02|08:30–09:15", After: "out"}},
		"Simon Hunziker arbeitet dann nicht mehr hier und fällt als Stellvertretung weg: Turnen (02.11.2026, 10:15–11:00).": {Kind: covers.KindSubstitute, Params: notify.Params{Subject: "Turnen", Message: "Simon Hunziker", Before: "2026-11-02|10:15–11:00", After: "gone"}},
	} {
		if got := daysheet.TeamRenderer().Render(i18n.DeCH, v); got.What != want {
			t.Errorf("%q, want %q", got.What, want)
		}
	}
}

// UJ-17.S245: a fixed block has no number, and the module windows after it are counted without it, on the page, in the PDF and in the week.
func TestTeamDay_numbers(t *testing.T) {
	s := newTeam(t)
	s.exec(`UPDATE time_windows SET kind = 'FIXED', label = 'Mittag' WHERE time_window_id = $1::uuid`, s.window(1, 3))
	got := s.read(s.office, s.lernwil)
	var numbers []int32
	for _, w := range got.Windows {
		numbers = append(numbers, w.Number)
	}
	if !slices.Equal(numbers, []int32{1, 2, 0, 3, 4}) {
		t.Errorf("numbers %v", numbers)
	}
	pdf, err := s.team.GetTeamDayPdf(s.office, &epochsv1.GetTeamDayPdfRequest{Day: &epochsv1.GetTeamDayRequest{Date: s.monday, SiteId: s.lernwil, LevelId: s.level}})
	if err != nil {
		t.Fatal(err)
	}
	if lines := text(pdf.File.Data); !has(lines, "W4") || has(lines, "W5") || !has(lines, "Mittag") {
		t.Errorf("the PDF %q", lines)
	}
}

// stands tells for whom somebody stands in, as the feature of the absences does.
type stands map[string][]string

func (x stands) StandsInFor(_ context.Context, _ duty.Querier, _ time.Time, userID string) ([]string, error) {
	return x[userID], nil
}

// Before an offering is saved: what its teachers have at that time in any week of the epoch, and that they do not work then in every week.
// @UJ-17.E249
func TestTeamDay_offeringTime(t *testing.T) {
	t.Parallel()
	s := newTeam(t)
	var epoch string
	if err := s.pool.QueryRow(context.Background(), `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid`, s.math).Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	var starts, ends string
	if err := s.pool.QueryRow(context.Background(), `SELECT to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI') FROM time_windows WHERE time_window_id = $1::uuid`, s.window(1, 1)).Scan(&starts, &ends); err != nil {
		t.Fatal(err)
	}
	ask := func(ctx context.Context, change func(*epochsv1.GetOfferingTimeWarningsRequest)) (string, error) {
		req := &epochsv1.GetOfferingTimeWarningsRequest{EpochId: epoch, Weekday: 1, StartsAt: starts, EndsAt: ends, TeacherIds: []string{s.petra}}
		change(req)
		got, err := s.team.GetOfferingTimeWarnings(ctx, req)
		var out []string
		for _, w := range got.GetWarnings() {
			what := w.StartsAt + " " + w.Title + strings.Join(w.Children, ",")
			if w.Outside {
				what = fmt.Sprintf("outside %d %s", w.Part, w.Place)
			}
			out = append(out, w.Name+": "+what)
		}
		return strings.Join(out, "; "), err
	}
	// Marked for one Monday: that says nothing about the weekly time.
	s.exec(`INSERT INTO team_away_marks (day, member_id, marked_by, marked_at) SELECT '2026-11-02', member_id, $1::uuid, $2 FROM staff_members WHERE user_id = $1::uuid`, s.petra, s.clock.Now())
	for name, c := range map[string]struct {
		change func(*epochsv1.GetOfferingTimeWarningsRequest)
		want   string
	}{
		"a coaching":             {func(*epochsv1.GetOfferingTimeWarningsRequest) {}, "Petra Lang: " + starts + " Noah"},
		"a Tuesday without work": {func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.Weekday = 2 }, "Petra Lang: outside 1 "},
		"every teacher": {func(r *epochsv1.GetOfferingTimeWarningsRequest) {
			r.Weekday, r.TeacherIds = 2, append(r.TeacherIds, s.lukas)
		}, "Petra Lang: outside 1 ; Lukas Meier: outside 1 "},
		"the lead of the offering": {func(r *epochsv1.GetOfferingTimeWarningsRequest) {
			r.TeacherIds, r.KeepsLead, r.OfferingId = nil, true, s.math
		}, "Petra Lang: " + starts + " Noah"},
	} {
		if got, err := ask(s.office, c.change); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
	if got, err := ask(s.as(s.lukas), func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.TeacherIds, r.KeepsLead = nil, true }); err != nil || got != "" {
		t.Errorf("the caller's own new offering: %q %v", got, err)
	}
	for field, change := range map[string]func(*epochsv1.GetOfferingTimeWarningsRequest){
		"epoch_id":  func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.EpochId = "x" },
		"weekday":   func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.Weekday = 6 },
		"starts_at": func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.StartsAt = "" },
		"ends_at":   func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.EndsAt = r.StartsAt },
		"room_id":   func(r *epochsv1.GetOfferingTimeWarningsRequest) { r.RoomId = "x" },
	} {
		if _, err := ask(s.office, change); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	if _, err := ask(s.staff(authz.RoleStudentOS), func(*epochsv1.GetOfferingTimeWarningsRequest) {}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("a student: %v", err)
	}
}

// The PDF of a full day: a meeting with its people, a note, what is open and who stands in.
func TestTeamDay_pdfOfAFullDay(t *testing.T) {
	t.Parallel()
	s := newTeam(t)
	if err := s.away(s.office, s.petra, "", "day"); err != nil {
		t.Fatal(err)
	}
	if err := s.substitute(s.math, s.simon, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.team.SaveTeamMeeting(s.office, &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: key(), Date: s.monday, Title: "Besprechung", StartsAt: "16:00", UserIds: []string{s.lukas, s.petra, s.simon}, Anyway: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.team.SaveTeamNote(s.as(s.lukas), &epochsv1.SaveTeamNoteRequest{IdempotencyKey: key(), Date: s.monday, UserId: s.lukas, Text: "Beamer holen"}); err != nil {
		t.Fatal(err)
	}
	pdf, err := s.team.GetTeamDayPdf(s.as(s.lukas), &epochsv1.GetTeamDayPdfRequest{Day: &epochsv1.GetTeamDayRequest{Date: s.monday, SiteId: s.lernwil, LevelId: s.level}})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(text(pdf.File.Data), " ")
	if n := slices.Index(text(pdf.File.Data), "3"); n < 0 { // Lukas is there in the third block and not assigned: its number in grey
		t.Errorf("no number of a free block in %q", all)
	}
	for _, want := range []string{"nicht da", "offen", "(Stv.)", "16:00", "Besprechung", "Beamer holen"} {
		if !strings.Contains(all, want) {
			t.Errorf("the PDF misses %q in %q", want, all)
		}
	}
}

// What a command refuses before it stores anything.
func TestTeamDay_refusals(t *testing.T) {
	t.Parallel()
	s := newTeam(t)
	family := s.staff(authz.RoleGuardian)
	type call = func(ctx context.Context) error
	away := func(change func(*epochsv1.SetTeamAwayRequest)) call {
		return func(ctx context.Context) error {
			req := &epochsv1.SetTeamAwayRequest{IdempotencyKey: key(), Date: s.monday, PersonId: s.petra, Times: []*epochsv1.TeamTime{{StartsAt: "08:30", EndsAt: "09:15"}}}
			change(req)
			_, err := s.team.SetTeamAway(ctx, req)
			return err
		}
	}
	substitute := func(change func(*epochsv1.SaveSubstituteRequest)) call {
		return func(ctx context.Context) error {
			req := &epochsv1.SaveSubstituteRequest{IdempotencyKey: key(), Date: s.monday, DutyId: s.math, ReplacedId: s.petra, PersonId: s.simon, Anyway: true}
			change(req)
			_, err := s.team.SaveSubstitute(ctx, req)
			return err
		}
	}
	meeting := func(change func(*epochsv1.SaveTeamMeetingRequest)) call {
		return func(ctx context.Context) error {
			req := &epochsv1.SaveTeamMeetingRequest{IdempotencyKey: key(), Date: s.monday, Title: "Besprechung", StartsAt: "16:00", UserIds: []string{s.petra}, Anyway: true}
			change(req)
			_, err := s.team.SaveTeamMeeting(ctx, req)
			return err
		}
	}
	note := func(change func(*epochsv1.SaveTeamNoteRequest)) call {
		return func(ctx context.Context) error {
			req := &epochsv1.SaveTeamNoteRequest{IdempotencyKey: key(), Date: s.monday, SiteId: s.lernwil, LevelId: s.level, Text: "Notiz"}
			change(req)
			_, err := s.team.SaveTeamNote(ctx, req)
			return err
		}
	}
	past, unknown := date(2026, 10, 26), s.math
	for name, c := range map[string]struct {
		call call
		code codes.Code
		text string
	}{
		"away, no person":          {away(func(r *epochsv1.SetTeamAwayRequest) { r.PersonId = "x" }), codes.NotFound, "person"},
		"away, an unknown person":  {away(func(r *epochsv1.SetTeamAwayRequest) { r.PersonId = unknown }), codes.NotFound, "person"},
		"away, a start":            {away(func(r *epochsv1.SetTeamAwayRequest) { r.Times[0].StartsAt = "8 Uhr" }), codes.InvalidArgument, "times"},
		"away, an end":             {away(func(r *epochsv1.SetTeamAwayRequest) { r.Times[0].EndsAt = "9 Uhr" }), codes.InvalidArgument, "times"},
		"away, a day that is over": {away(func(r *epochsv1.SetTeamAwayRequest) { r.Date = past }), codes.InvalidArgument, "date"},
		"substitute, no lesson":    {substitute(func(r *epochsv1.SaveSubstituteRequest) { r.DutyId = "x" }), codes.InvalidArgument, "duty_id"},
		"substitute, another one":  {substitute(func(r *epochsv1.SaveSubstituteRequest) { r.DutyId = s.petra }), codes.NotFound, "duty"},
		"substitute, no person":    {substitute(func(r *epochsv1.SaveSubstituteRequest) { r.PersonId = "x" }), codes.InvalidArgument, "person_id"},
		"substitute, a stranger":   {substitute(func(r *epochsv1.SaveSubstituteRequest) { r.PersonId = unknown }), codes.NotFound, "person"},
		"meeting, no title":        {meeting(func(r *epochsv1.SaveTeamMeetingRequest) { r.Title = " " }), codes.InvalidArgument, "title"},
		"meeting, no start":        {meeting(func(r *epochsv1.SaveTeamMeetingRequest) { r.StartsAt = "" }), codes.InvalidArgument, "starts_at"},
		"meeting, its end":         {meeting(func(r *epochsv1.SaveTeamMeetingRequest) { r.EndsAt = "15:00" }), codes.InvalidArgument, "ends_at"},
		"meeting, nobody":          {meeting(func(r *epochsv1.SaveTeamMeetingRequest) { r.UserIds = nil }), codes.InvalidArgument, "user_ids"},
		"meeting, no ID":           {meeting(func(r *epochsv1.SaveTeamMeetingRequest) { r.UserIds = []string{"x"} }), codes.InvalidArgument, "user_ids"},
		"meeting, an unknown one":  {meeting(func(r *epochsv1.SaveTeamMeetingRequest) { r.MeetingId, r.ExpectedVersion = unknown, 1 }), codes.NotFound, "meeting"},
		"note, too long":           {note(func(r *epochsv1.SaveTeamNoteRequest) { r.Text = strings.Repeat("a", 501) }), codes.InvalidArgument, "text"},
		"note, a day that is over": {note(func(r *epochsv1.SaveTeamNoteRequest) { r.Date = past }), codes.InvalidArgument, "date"},
		"note, no site":            {note(func(r *epochsv1.SaveTeamNoteRequest) { r.SiteId = "" }), codes.NotFound, "site"},
		"note, no level":           {note(func(r *epochsv1.SaveTeamNoteRequest) { r.LevelId = unknown }), codes.NotFound, "level"},
		"note, a stranger":         {note(func(r *epochsv1.SaveTeamNoteRequest) { r.UserId = unknown }), codes.NotFound, "person"},
	} {
		s.deny(name, c.call(s.office), c.code, c.text)
		s.deny(name+", a family", c.call(family), codes.PermissionDenied, "team_day")
	}
}
