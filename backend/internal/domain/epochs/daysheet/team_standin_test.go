package daysheet_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// other is somebody of the staff with one role alone.
func (s *teamSite) other(first, last string, role authz.Role) string {
	return s.id(`INSERT INTO users (email, first_name, last_name, roles, status, created_at, updated_at, preferred_locale) VALUES (lower($1::text) || '@example.ch', $1, $2, $3, 'ACTIVE', $4, $4, 'de-CH') RETURNING user_id::text`,
		first, last, int32(role), s.clock.Now())
}

// UJ-17.E250: whoever stands in leaves the school, loses her role or has her account locked before the day: the lesson is open again, she counts nowhere, and
// the office hears of it, she does not.
// @UJ-17.E250
func TestTeamDay_substituteLeaves(t *testing.T) {
	for name, leave := range map[string]func(s *teamSite, tx pgx.Tx) error{
		"her access ends": func(s *teamSite, tx pgx.Tx) error {
			_, err := people.EndStaffAccess(context.Background(), tx, s.clock.Now(), s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 LIMIT 1`, int32(authz.RoleSchoolAdmin)), s.simon)
			return err
		},
		"her role ends": func(s *teamSite, tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.simon, int32(authz.RoleGuardian))
			return err
		},
		"her account is locked": func(s *teamSite, tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.simon)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTeam(t)
			s.exec(`DELETE FROM module_offering_teachers WHERE user_id = $1::uuid`, s.simon)
			if err := s.away(s.office, s.petra, "", "day"); err != nil {
				t.Fatal(err)
			}
			before := s.read(s.office, s.lernwil)
			if err := s.substitute(s.math, s.simon, ""); err != nil {
				t.Fatal(err)
			}
			s.exec(`DELETE FROM notifications`)
			if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
				if err := leave(s, tx); err != nil {
					return err
				}
				hooks := &people.Hooks{}
				hooks.AddContacts(special.NewService(command.Runner{Feature: "epochs", Pool: s.pool, Clock: s.clock, Log: s.quiet}))
				return hooks.PeopleChanged(context.Background(), tx, s.clock.Now(), s.simon)
			}); err != nil {
				t.Fatal(err)
			}
			got := s.read(s.office, s.lernwil)
			if len(got.Open) != len(before.Open) || got.Present != before.Present {
				t.Errorf("%d open and %d there, before %d and %d", len(got.Open), got.Present, len(before.Open), before.Present)
			}
			s.expect(got, s.petra, "xC(Noah)* | x | x | xM* | x")
			s.expect(got, s.simon, "not there")
			office := s.id(`SELECT string_agg(last_name, ', ' ORDER BY last_name) FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE'`, int32(authz.Office))
			if told := s.told(covers.KindSubstitute); told != office {
				t.Errorf("told %q, want %q", told, office)
			}
		})
	}
	t.Run("somebody without a login", func(t *testing.T) {
		t.Parallel()
		s := newTeam(t)
		member := s.id(`INSERT INTO staff_members (first_name, last_name, last_day, updated_at) VALUES ('Vera', 'Vogt', '2026-11-30', $1) RETURNING member_id::text`, s.clock.Now())
		if err := s.substitute(s.math, member, ""); err != nil {
			t.Fatal(err)
		}
		s.exec(`UPDATE staff_members SET last_day = '2026-10-31' WHERE member_id = $1::uuid`, member)
		if err := daysheet.Maintain(context.Background(), s.pool, s.clock.Now()); err != nil || s.count(`SELECT count(*) FROM day_substitutions`) != "0" {
			t.Errorf("the entry stays: %v", err)
		}
		s.deny("she has left", s.substitute(s.math, member, ""), codes.NotFound, "person")
	})
}

// UJ-17.E251: a personal offering is on the page of everybody with its time, but what it is only for teachers, the office, the circle of its child and whoever
// holds it; the PDF and the question about a time say the same.
// @UJ-17.E251
func TestTeamDay_personalOffering(t *testing.T) {
	s := newTeam(t)
	s.exec(`UPDATE module_offerings SET personal_for_student_id = $2::uuid, group_label = 'Noah allein' WHERE offering_id = $1::uuid`, s.math, s.noah)
	kitchen := s.other("Kim", "Koch", authz.RoleKitchenStaff)
	title := func(ctx context.Context) (string, bool) {
		for _, p := range s.read(ctx, s.lernwil).People {
			for _, c := range p.Cells {
				for _, d := range c.Duties {
					if p.PersonId == s.petra && !d.Coaching {
						return d.Title, d.Unnamed && d.StartsAt != ""
					}
				}
			}
		}
		t.Error("the offering is not on the page")
		return "", false
	}
	reads := func(ctx context.Context, want bool, who string) {
		t.Helper()
		name, unnamed := title(ctx)
		if (name != "") != want || unnamed == want {
			t.Errorf("%s reads %q, unnamed %v", who, name, unnamed)
		}
		pdf, err := s.team.GetTeamDayPdf(ctx, &epochsv1.GetTeamDayPdfRequest{Day: &epochsv1.GetTeamDayRequest{Date: s.monday, SiteId: s.lernwil, LevelId: s.level}})
		if err != nil {
			t.Fatal(err)
		}
		if all := strings.Join(text(pdf.File.Data), " "); strings.Contains(all, "Mathematik") != want || strings.Contains(all, "Angebot") == want {
			t.Errorf("%s in the PDF: %q", who, all)
		}
		asked, err := s.team.GetOfferingTimeWarnings(ctx, &epochsv1.GetOfferingTimeWarningsRequest{EpochId: s.id(`SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid`, s.math),
			Weekday: 1, StartsAt: "13:00", EndsAt: "18:00", TeacherIds: []string{s.petra}})
		if err != nil || len(asked.Warnings) == 0 || (asked.Warnings[0].Title != "") != want || asked.Warnings[0].Unnamed == want {
			t.Errorf("%s asks about a time: %v, %v", who, asked, err)
		}
	}
	reads(s.as(kitchen), false, "the kitchen")
	reads(s.as(s.lukas), true, "a teacher")
	reads(s.office, true, "the office")
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.noah, kitchen)
	reads(s.as(kitchen), true, "her coach")
}

// UJ-17.E252: whoever is no teacher and stands in sees the participants of this one lesson on the day itself and checks them in, and nothing else opens to her:
// not the day before or after, no other lesson, no mark, no sheet of the children, and nothing after the entry is taken back.
// @UJ-17.E252
func TestTeamDay_substituteWhoIsNoTeacher(t *testing.T) {
	s := newTeam(t)
	turnen := s.offering("Töpfern", 1, 5, 5)
	s.enrol(turnen, s.noah)
	id := s.other("Cora", "Care", authz.RoleCareStaff)
	care, monday := s.as(id), s.monday
	list := func(day *commonv1.LocalDate) (*epochsv1.ListModuleCheckInsResponse, error) {
		return s.svc.ListModuleCheckIns(care, &epochsv1.ListModuleCheckInsRequest{Date: day})
	}
	tick := func(offering string) error {
		_, err := s.svc.TickModule(care, &epochsv1.TickModuleRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: s.noah, Here: true})
		return err
	}
	denied := func(when string, day *commonv1.LocalDate) {
		t.Helper()
		if got, err := list(day); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v, %v", when, got, err)
		}
	}
	denied("before the entry", monday)
	if err := s.substitute(s.math, id, ""); err != nil {
		t.Fatal(err)
	}
	s.at(2026, 11, 1)
	denied("the day before", monday)
	s.deny("a tick the day before", tick(s.math), codes.PermissionDenied, "daysheet")
	s.at(2026, 11, 3)
	denied("the day after", monday)
	denied("the day after, for that day", date(2026, 11, 3))
	s.at(2026, 11, 2)
	got, err := list(monday)
	if err != nil || len(got.Modules) != 1 || got.Modules[0].OfferingId != s.math || !got.Modules[0].MayTick || !got.Modules[0].Mine ||
		len(got.Modules[0].Children) != 1 || got.Modules[0].Children[0].Name != "Noah Stucki" {
		t.Fatalf("her lesson: %v, %v", got, err)
	}
	denied("another day", date(2026, 11, 9))
	if err := tick(s.math); err != nil {
		t.Errorf("the check-in: %v", err)
	}
	s.deny("another lesson", tick(turnen), codes.PermissionDenied, "offering")
	if _, err := s.svc.FinishModule(care, &epochsv1.FinishModuleRequest{IdempotencyKey: key(), OfferingId: s.math}); err != nil {
		t.Errorf("finishing: %v", err)
	}
	if _, err := s.svc.GetDaySheet(care, &epochsv1.GetDaySheetRequest{Date: monday}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("the sheet of the children: %v", err)
	}
	if _, err := s.svc.SetNotThere(care, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: s.noah, Date: monday, WindowId: s.window(1, 4)}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("a mark: %v", err)
	}
	// She teaches nobody: allergies, diagnoses and logins ask duty.Teaching.
	if ok, err := (daysheet.Teaching{}).Teaches(context.Background(), s.pool, s.clock.Now(), id, s.noah); ok || err != nil {
		t.Errorf("she teaches the child: %v, %v", ok, err)
	}
	if err := s.substitute(s.math, "", id); err != nil {
		t.Fatal(err)
	}
	denied("after it was taken back", monday)
	s.deny("a tick after it was taken back", tick(s.math), codes.PermissionDenied, "daysheet")
}

// A single absence says nothing about where somebody works in the other weeks: the question about another site is still asked.
func TestTeamDay_offeringTimeWithAnAbsence(t *testing.T) {
	t.Parallel()
	s := newTeam(t)
	s.exec(`INSERT INTO staff_absences (member_id, first_day, last_day, parts, row_version, updated_at) SELECT member_id, '2026-11-09', '2026-11-09', B'111', 1, $2 FROM staff_members WHERE user_id = $1::uuid`, s.simon, s.clock.Now())
	grid := s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Lernwil', $1::uuid) RETURNING time_grid_id::text`, s.lernwil)
	got, err := s.team.GetOfferingTimeWarnings(s.office, &epochsv1.GetOfferingTimeWarningsRequest{EpochId: s.id(`SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid`, s.math),
		Weekday: 1, StartsAt: "10:15", EndsAt: "11:00", TeacherIds: []string{s.simon}, GridId: grid})
	if err != nil || len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0].Place, "Spielhausen") {
		t.Errorf("%v, %v", got, err)
	}
}
