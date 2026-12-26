// Package yearrpc serves schulkern.core.v1.SchoolYearService, the next school year while the school prepares it (slices 11A.2a, 11A.2b;
// REQ-CUST-ACAD-080, REQ-CUST-ACAD-081; UJ-07.S3, S6, S20 to S22, S28, E27).
package yearrpc

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Service implements SchoolYearService.
type Service struct {
	corev1.UnimplementedSchoolYearServiceServer
	run     command.Runner
	keeps   []schoolyear.Keeps
	leaving schoolyear.Leaving
	changed func(ctx context.Context, tx pgx.Tx, now time.Time, yearID string) error
}

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{run: command.Runner{Feature: "schoolyear", Pool: pool, Clock: c, Log: log}}
}

// KeptBy names what keeps a year from being removed: a feature that has planned something in it.
func (s *Service) KeptBy(keeps ...schoolyear.Keeps) *Service {
	s.keeps = keeps
	return s
}

// BeforeRemoval names what happens in the transaction that removes a year, while the year is still there; wake is the job runner's Wake, for the
// emails of its notices.
func (s *Service) BeforeRemoval(leaving schoolyear.Leaving, wake func()) *Service {
	s.leaving, s.run.Wake = leaving, wake
	return s
}

// Tells names who else learns, in the transaction of every change, that the preparation is another one: the pages of the team that has a part of it.
func (s *Service) Tells(changed func(ctx context.Context, tx pgx.Tx, now time.Time, yearID string) error) *Service {
	s.changed = changed
	return s
}

// GetYearPreparation reads the school year in preparation in one snapshot: the numbers, the groups and the classes belong together.
func (s *Service) GetYearPreparation(ctx context.Context, _ *corev1.GetYearPreparationRequest) (*corev1.GetYearPreparationResponse, error) {
	out := &corev1.GetYearPreparationResponse{}
	err := s.run.Read(ctx, "reading the preparation", func(tx pgx.Tx, _ time.Time) (err error) {
		out.Preparation, err = read(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// read reads the preparation. Whoever a pickup restriction names reads it in a school without the child (people.Keeper, REQ-CUST-SAFE-012), so the
// child is in no row and in no number.
func read(ctx context.Context, db schoolyear.Querier) (*corev1.YearPreparation, error) {
	y, ok, err := schoolyear.InPreparation(ctx, db)
	if err != nil || !ok {
		return nil, err
	}
	students, err := schoolyear.Students(ctx, db, y.ID, "")
	if err != nil {
		return nil, err
	}
	children := make([]schoolyear.Child, len(students))
	for i, c := range students {
		children[i] = c.Child
	}
	groups, err := schoolyear.Groups(ctx, db, y.ID, children)
	if err != nil {
		return nil, err
	}
	classes, err := schoolyear.Classes(ctx, db, y.ID)
	if err != nil {
		return nil, err
	}
	out := &corev1.YearPreparation{YearId: y.ID, Name: y.Name, FirstDay: command.WireDay(y.First), LastDay: command.WireDay(y.Last)}
	inClass := map[string]int32{}
	type group struct {
		class string
		grade int
	}
	inGroup := map[group]int32{}
	for _, c := range children {
		if !c.Present() {
			if c.State == schoolyear.Finishes {
				out.Finish++
			} else {
				out.Go++
			}
			continue
		}
		out.Children++
		if c.ClassID == "" {
			out.WithoutClass++
		} else {
			inClass[c.ClassID]++
		}
		if c.State == schoolyear.Enters {
			out.Enter++
			continue
		}
		if c.InGroup() {
			inGroup[group{c.FromClassID, c.Grade}]++
		} else if c.Grade == c.FromGrade {
			out.Repeat++
		}
		if c.Grade > c.FromGrade {
			out.GoUp++
		}
		if c.LevelID != c.FromLevelID {
			out.ChangeLevel++
		}
	}
	for _, g := range groups {
		out.Groups = append(out.Groups, &corev1.YearGroup{FromClassId: g.FromClassID, FromClassName: g.FromClassName, Grade: int32(g.Grade),
			Children: inGroup[group{g.FromClassID, g.Grade}], ToClassId: g.ToClassID, ToClassName: g.ToClassName, NewGroup: g.New,
			RuleDiffers: g.RuleDiffers, RuleClassName: g.RuleClassName, Version: g.Version})
	}
	for _, c := range classes {
		out.Classes = append(out.Classes, classProto(c, inClass[c.ID]))
	}
	points, err := schoolyear.Open(ctx, db, y, students, groups, classes)
	if err != nil {
		return nil, err
	}
	for _, p := range points {
		out.Open = append(out.Open, &corev1.YearOpenPoint{Id: p.ID(), Kind: corev1.YearOpenKind(corev1.YearOpenKind_value["YEAR_OPEN_KIND_"+p.Kind]), StudentIds: p.Students,
			Names: p.Names, ClassNames: p.Classes, Places: int32(p.Places), PersonName: p.Person, Grade: int32(p.Grade), RuleClassName: p.RuleClass})
	}
	if out.Teachers, err = persons(ctx, db, `roles & 4 <> 0 AND status <> 'LOCKED'`); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT site_id::text, name FROM sites ORDER BY name COLLATE "und-x-icu", site_id`)
	if err != nil {
		return nil, err
	}
	out.Sites, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.YearSite, error) {
		x := &corev1.YearSite{}
		return x, r.Scan(&x.Id, &x.Name)
	})
	return out, err
}

func classProto(c schoolyear.Class, children int32) *corev1.YearClass {
	return &corev1.YearClass{Id: c.ID, Name: c.Name, SiteId: c.SiteID, ClassTeacherUserId: c.TeacherID, ClassTeacherName: c.TeacherName, Children: children, Places: int32(c.Places)}
}

// persons are the members of the staff of a condition on users, by name.
func persons(ctx context.Context, db schoolyear.Querier, who string) ([]*corev1.YearPerson, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE `+who+`
		ORDER BY last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", user_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.YearPerson, error) {
		x := &corev1.YearPerson{}
		return x, r.Scan(&x.Id, &x.Name)
	})
}
