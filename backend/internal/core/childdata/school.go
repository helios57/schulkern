package childdata

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// BlockSchool holds what the school itself says about a child: her class, her level and so on. No form asks for it.
const BlockSchool = "SCHOOL"

// The keys of the fields that the class list shows too.
const (
	KeyClass = "core.class"
	KeyLevel = "core.level"
	KeySite  = "core.site"
	KeyCoach = "core.coach"
)

func team(_ context.Context, _ pgx.Tx, _ time.Time, p principal, _ string) (bool, error) {
	return p.Roles&(authz.Office|authz.RoleTeacher|authz.RoleCareStaff) != 0, nil
}

func listed(ctx context.Context, tx pgx.Tx, now time.Time, students []string) ([]people.ListedStudent, error) {
	if len(students) == 0 {
		return nil, nil
	}
	here, _, err := attending.At(ctx, tx, command.Today(now), students...)
	if err != nil {
		return nil, err
	}
	return people.ListedOn(ctx, tx, here)
}

// LevelsOf are the levels of the children who are at the school, by child; "" for one without.
func LevelsOf(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]string, error) {
	list, err := listed(ctx, tx, now, students)
	out := map[string]string{}
	for _, s := range list {
		out[s.ID] = s.LevelID
	}
	return out, err
}

func readGrades(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]Got, error) {
	out := map[string]Got{}
	if len(students) == 0 {
		return out, nil
	}
	here, _, err := attending.At(ctx, tx, command.Today(now), students...)
	if err != nil {
		return nil, err
	}
	ids, days := attending.Days(here)
	rows, err := tx.Query(ctx, `
		SELECT e.student_id::text, e.grade::text FROM unnest($1::uuid[], $2::date[]) AS d (id, day)
		JOIN student_enrollments e ON e.student_id = d.id AND e.active_period @> d.day WHERE e.grade IS NOT NULL`, ids, days)
	if err != nil {
		return nil, err
	}
	var id, grade string
	_, err = pgx.ForEachRow(rows, []any{&id, &grade}, func() error { out[id] = Got{Value: Text(grade)}; return nil })
	return out, err
}

func levelNames(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error) {
	list, err := settings.ReadLevels(ctx, tx)
	var out []*corev1.ChildFieldOption
	for _, l := range list {
		out = append(out, &corev1.ChildFieldOption{Id: l.ID, Name: l.Name})
	}
	return out, err
}

func siteNames(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error) {
	list, err := people.Sites(ctx, tx)
	var out []*corev1.ChildFieldOption
	for _, x := range list {
		out = append(out, &corev1.ChildFieldOption{Id: x.ID, Name: x.Name})
	}
	return out, err
}

// coachNames are all who are or were somebody's coach; a list offers those that its children have.
func coachNames(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name FROM users u
		WHERE u.user_id IN (SELECT coalesce(e.coach_user_id, c.class_teacher_user_id) FROM student_enrollments e JOIN classes c USING (class_id))
		ORDER BY u.first_name COLLATE "und-x-icu", u.last_name COLLATE "und-x-icu", u.user_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChildFieldOption, error) {
		o := &corev1.ChildFieldOption{}
		return o, r.Scan(&o.Id, &o.Name)
	})
}

// gradeNames are the grades by the names of the school; one without a name of its own has a code ("GRADE_5").
func gradeNames(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error) {
	own, err := settings.ReadGradeLabels(ctx, tx)
	if err != nil {
		return nil, err
	}
	var out []*corev1.ChildFieldOption
	for grade := range 13 {
		o := &corev1.ChildFieldOption{Id: strconv.Itoa(grade), Builtin: "GRADE_" + strconv.Itoa(grade)}
		for _, l := range own {
			if l.Grade == grade {
				o.Name = l.Label
			}
		}
		out = append(out, o)
	}
	return out, nil
}
