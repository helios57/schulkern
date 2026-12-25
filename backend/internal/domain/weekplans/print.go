package weekplans

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// maxPrinted is how many children one file holds.
const maxPrinted = 100

// printed is a file while it is put together: what is printed, read in one transaction and drawn after it.
type printed struct {
	look     lists.Look
	name     string
	sheets   []sheet
	pictures map[string]*pdf.Picture // by id
}

// sheet is what one child gets.
type sheet struct {
	name  string
	weeks []week
}

// week is a plan on paper; without a plan it is a form to fill in by hand with these areas.
type week struct {
	plan         *weekplansv1.WeekPlan
	class, coach string
	areas        []string
}

// ids checks a list of ids: at most maxPrinted, each once.
func ids(field string, list []string) error {
	seen := map[string]bool{}
	for _, id := range list {
		if low := strings.ToLower(id); !command.IsUUID(id) || seen[low] {
			return command.Invalid(field)
		} else {
			seen[low] = true
		}
	}
	if len(list) > maxPrinted {
		return command.Invalid(field)
	}
	return nil
}

// PrintWeekPlans prints plans or empty forms. See the contract in weekplans.proto.
func (s *Service) PrintWeekPlans(req *weekplansv1.PrintWeekPlansRequest, stream grpc.ServerStreamingServer[weekplansv1.PrintWeekPlansResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	if err := ids("plan_ids", req.GetPlanIds()); err != nil {
		return err
	}
	if err := ids("student_ids", req.GetStudentIds()); err != nil {
		return err
	}
	if (len(req.GetPlanIds()) == 0) == (len(req.GetStudentIds()) == 0) {
		return command.Invalid("plan_ids")
	}
	compact := req.GetPaper() == weekplansv1.WeekPlanPaper_WEEK_PLAN_PAPER_COMPACT
	if !compact && req.GetPaper() != weekplansv1.WeekPlanPaper_WEEK_PLAN_PAPER_LARGE {
		return command.Invalid("paper")
	}
	read := func(tx pgx.Tx, now time.Time, f *printed) error {
		if len(req.GetPlanIds()) > 0 {
			return s.filled(ctx, tx, now, p, req.GetPlanIds(), compact, f)
		}
		return s.forms(ctx, tx, now, p, req.GetStudentIds(), compact, f)
	}
	return s.make(ctx, p, "printing week plans", read, func(f *printed) []byte {
		if compact {
			return f.compact(req.GetReflection())
		}
		return f.large(req.GetReflection())
	}, func(file *weekplansv1.WeekPlanFile) error {
		return stream.Send(&weekplansv1.PrintWeekPlansResponse{File: file})
	})
}

// ExportWeekPlans hands out all released plans of a child. See the contract in weekplans.proto.
func (s *Service) ExportWeekPlans(req *weekplansv1.ExportWeekPlansRequest, stream grpc.ServerStreamingServer[weekplansv1.ExportWeekPlansResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	if !command.IsUUID(req.GetStudentId()) {
		return command.Invalid("student_id")
	}
	return s.make(ctx, p, "exporting the week plans of a child", func(tx pgx.Tx, now time.Time, f *printed) error {
		x, err := s.one(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		plans, err := headers(ctx, tx, `p.student_id = $1::uuid AND p.released_at IS NOT NULL`, x.ID)
		if err != nil {
			return err
		}
		if len(plans) == 0 {
			return command.Missing("plan")
		}
		slices.Reverse(plans)
		one := sheet{name: nameOf(x)}
		for _, h := range plans {
			w, err := s.week(ctx, tx, x, h)
			if err != nil {
				return err
			}
			one.weeks = append(one.weeks, w)
		}
		f.sheets = []sheet{one}
		f.name = f.file(i18n.WeekPlanFileAll)
		return s.load(ctx, tx, f)
	}, (*printed).all, func(file *weekplansv1.WeekPlanFile) error {
		return stream.Send(&weekplansv1.ExportWeekPlansResponse{File: file})
	})
}

// make reads what a file needs, draws it and sends it in pieces.
func (s *Service) make(ctx context.Context, p session.Principal, what string, read func(tx pgx.Tx, now time.Time, f *printed) error, draw func(*printed) []byte, send func(*weekplansv1.WeekPlanFile) error) error {
	select {
	case s.printing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	var data []byte
	f := &printed{pictures: map[string]*pdf.Picture{}}
	err := func() error {
		defer func() { <-s.printing }()
		if err := s.run.Read(ctx, what, func(tx pgx.Tx, now time.Time) (err error) {
			if f.look, err = lists.ReadLook(ctx, tx, now, p.UserID); err != nil {
				return err
			}
			return read(tx, now, f)
		}); err != nil {
			return err
		}
		data = draw(f)
		return nil
	}()
	if err != nil {
		return err
	}
	return lists.Pieces(data, func(b []byte) error { return send(&weekplansv1.WeekPlanFile{FileName: f.name, Data: b}) })
}

func nameOf(x sight) string {
	return people.ShortNames([]people.ListedStudent{x.ListedStudent})[x.ID]
}

func (f *printed) file(key i18n.Key) string {
	return i18n.T(f.look.Locale, key, nil) + "-" + f.look.Now.Format(time.DateOnly) + ".pdf"
}

// week is a plan as paper may show it to the caller. A hidden look back is printed for nobody, also not for whoever knows of it: the paper goes to others.
func (s *Service) week(ctx context.Context, tx pgx.Tx, x sight, h header) (week, error) {
	plan, err := s.plan(ctx, tx, x, h)
	if err != nil {
		return week{}, err
	}
	if h.hidden {
		plan.Reflection = nil
	}
	return week{plan: plan, class: plan.ClassName, coach: plan.CoachName}, nil
}

// filled puts together the plans, the children by last name; compact gives each the next released plan of the child, or a form for the next week.
func (s *Service) filled(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, planIDs []string, compact bool, f *printed) error {
	wanted, err := headers(ctx, tx, `p.plan_id = ANY($1::uuid[])`, planIDs)
	if err != nil {
		return err
	}
	if len(wanted) != len(planIDs) {
		return command.Missing("plan")
	}
	var students []string
	for _, h := range wanted {
		students = append(students, h.student)
	}
	children, err := s.sights(ctx, tx, now, p, students...)
	if err != nil {
		return err
	}
	n := 0
	for _, x := range children {
		var own []header
		for _, h := range wanted {
			if h.student != x.ID {
				continue
			}
			if n++; !h.released && !x.makes {
				return command.Missing("plan")
			}
			own = append(own, h)
		}
		slices.Reverse(own) // the newest stood first
		var released []header
		if compact {
			if released, err = headers(ctx, tx, `p.student_id = $1::uuid AND p.released_at IS NOT NULL`, x.ID); err != nil {
				return err
			}
		}
		for _, h := range own {
			first, err := s.week(ctx, tx, x, h)
			if err != nil {
				return err
			}
			one := sheet{name: nameOf(x), weeks: []week{first}}
			if compact {
				next := week{class: first.class, coach: first.coach, areas: areaNames(first.plan)}
				for _, r := range released { // the newest first: the last one that is later is the next
					if r.first.After(h.first) {
						if next, err = s.week(ctx, tx, x, r); err != nil {
							return err
						}
					}
				}
				one.weeks = append(one.weeks, next)
			}
			f.sheets = append(f.sheets, one)
		}
	}
	if n != len(planIDs) {
		return errDenied
	}
	f.name = f.file(i18n.WeekPlanFile)
	if compact {
		return nil // without pictures
	}
	return s.load(ctx, tx, f)
}

func areaNames(plan *weekplansv1.WeekPlan) []string {
	var out []string
	for _, a := range plan.Areas {
		out = append(out, a.Name)
	}
	return out
}

// forms puts together empty forms for children whose plans the caller makes: with the areas of the latest plan, else those of the level.
func (s *Service) forms(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, studentIDs []string, compact bool, f *printed) error {
	children, err := s.sights(ctx, tx, now, p, studentIDs...)
	if err != nil {
		return err
	}
	if len(children) != len(studentIDs) || slices.ContainsFunc(children, func(x sight) bool { return !x.makes || !x.levelOn }) {
		return errDenied
	}
	for _, x := range children {
		w := week{class: x.ClassName, coach: x.CoachName}
		if err := tx.QueryRow(ctx, `
			SELECT coalesce((SELECT array_agg(a.name ORDER BY a.place, a.area_id) FROM week_plan_areas a WHERE a.plan_id =
			           (SELECT plan_id FROM week_plans WHERE student_id = $1::uuid ORDER BY first_day DESC LIMIT 1)),
			       (SELECT areas FROM week_plan_levels WHERE level_id = $2::uuid))`, x.ID, x.LevelID).Scan(&w.areas); err != nil {
			return err
		}
		one := sheet{name: nameOf(x), weeks: []week{w}}
		if compact {
			one.weeks = append(one.weeks, w)
		}
		f.sheets = append(f.sheets, one)
	}
	f.name = f.file(i18n.WeekPlanFileEmpty)
	return nil
}

// load reads the pictures of the plans, each once.
func (s *Service) load(ctx context.Context, tx pgx.Tx, f *printed) error {
	var wanted []string
	for _, x := range f.sheets {
		for _, w := range x.weeks {
			for _, a := range w.plan.Areas {
				for _, t := range a.Tasks {
					if t.PictureId != "" {
						wanted = append(wanted, t.PictureId)
					}
				}
			}
			for _, t := range w.plan.Loose {
				if t.PictureId != "" {
					wanted = append(wanted, t.PictureId)
				}
			}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT picture_id::text, file_sha256, width, height FROM week_plan_pictures WHERE picture_id = ANY($1::uuid[])`, wanted)
	if err != nil {
		return err
	}
	type stored struct {
		ID, File      string
		Width, Height int
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stored])
	if err != nil {
		return err
	}
	files := map[string]*pdf.Picture{} // two rows may name one file
	for _, x := range list {
		if files[x.File] == nil {
			data, err := s.blobs.Get(x.File)
			if err != nil {
				return err
			}
			files[x.File] = &pdf.Picture{JPEG: data, Width: x.Width, Height: x.Height}
		}
		f.pictures[x.ID] = files[x.File]
	}
	return nil
}
