package seed

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The plans of the demo's school year (REQ-TECH-QA-011, UJ-13.S8). A student with a login takes 12 to 14 offerings per epoch, a child
// without one a few modules of her grid, whose rest of the week is in the class. Nobody takes a module a second time (study time is
// none), and a module that requires another comes in an epoch after that one was completed.

// firstEnrolmentDays is how many days the window of the first epoch is open from the first day of school: its students are at the school
// only then.
const firstEnrolmentDays = 2

// maxStudy is the most study-time offerings of a plan, minPlan the fewest offerings of a student with a login, childPlan of a child
// without one; each takes up to two more.
const (
	maxStudy  = 3
	minPlan   = 12
	childPlan = 3
)

// agreementReason is what a teacher writes when she enrols in a module *Nur nach Absprache*.
const agreementReason = "Im Gespräch mit der Familie abgemacht."

// pupil is a student of the school; child has no login.
type pupil struct {
	studentID, userID, coach, grid string
	grade                          int
	first, name                    string
	nora, child                    bool
}

// record is what a student took in the epochs written so far, by the title of the module: whether it counts as completed (a module of
// an epoch that still runs does, as the rules of the planner have it).
type record map[string]bool

func (y *year) pastOf(student string) record {
	if y.past[student] == nil {
		y.past[student] = record{}
	}
	return y.past[student]
}

// remember adds the offerings of an epoch to what each student took, and notes the first one of each.
func (y *year) remember(chosen map[string][]*spec) {
	for student, list := range chosen {
		for _, s := range list {
			if !s.study {
				y.pastOf(student)[s.e.Title] = true
				if y.first[student] == nil {
					y.first[student] = s
				}
			}
		}
	}
}

// pupils reads the students of the demo on the day of the reset; in the summer break, when nobody is at the school any more, those of
// the last epoch.
func (y *year) pupils(eps []catalog.Epoch, noraUser string) ([]pupil, error) {
	day := catalog.Day(y.now)
	if last := eps[len(eps)-1].Last; day.After(last) {
		day = last
	}
	rows, err := y.tx.Query(y.ctx, `
		SELECT s.student_id::text, coalesce(s.user_id::text, ''), se.grade, coalesce(se.coach_user_id, c.class_teacher_user_id)::text, s.first_name,
		       s.last_name || ' ' || s.first_name, student_grid_id(s.student_id, $1::date)::text
		FROM students s JOIN student_enrollments se ON se.student_id = s.student_id AND se.active_period @> $1::date
		JOIN classes c ON c.class_id = se.class_id ORDER BY s.last_name, s.first_name`,
		day.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pupil, err error) {
		err = r.Scan(&p.studentID, &p.userID, &p.grade, &p.coach, &p.first, &p.name, &p.grid)
		p.nora, p.child = p.userID == noraUser, p.userID == ""
		return p, err
	})
}

// plans gives the students their plans: the epochs that have started full and confirmed (those that are over with their completions and
// feedbacks), the open epoch full and mostly submitted for those with a login, and the demo student's a draft with a few picks.
func (y *year) plans(eps []catalog.Epoch, all [][]*spec, noraUser string) error {
	pupils, err := y.pupils(eps, noraUser)
	if err != nil {
		return err
	}
	for i, e := range eps {
		state := e.StatusAt(y.now).State
		opens, _ := e.Window()
		switch {
		case (state == catalog.Running || state == catalog.Done) && !opens.Before(catalog.StartOf(eps[0].First, 0)): // not the first epoch in its first days (firstWindow)
			chosen, err := y.planEpoch(e, all[i], pupils, opens.Add(36*time.Hour), false)
			if err != nil {
				return fmt.Errorf("epoch %d: %w", e.Number, err)
			}
			if state == catalog.Done {
				if err := y.finish(e, all[i], groupsOf(pupils, chosen)); err != nil {
					return fmt.Errorf("epoch %d: %w", e.Number, err)
				}
			}
		case state == catalog.EnrolmentOpen:
			logins := slices.DeleteFunc(slices.Clone(pupils), func(p pupil) bool { return p.child })
			if _, err := y.planEpoch(e, all[i], logins, y.now, true); err != nil {
				return fmt.Errorf("epoch %d: %w", e.Number, err)
			}
		}
	}
	return y.summaries(eps, pupils)
}

// groupsOf turns the choices of the students into the participants of each offering.
func groupsOf(pupils []pupil, chosen map[string][]*spec) map[*spec][]pupil {
	out := map[*spec][]pupil{}
	for _, p := range pupils {
		for _, s := range chosen[p.studentID] {
			out[s] = append(out[s], p)
		}
	}
	return out
}

// eligible tells whether a pupil can take an offering without a warning, or, in an epoch that has started, with the agreement of its
// teacher: it is on her grid, she did not take the module before, and she meets its rules.
func (p pupil) eligible(s *spec, past record, open bool) bool {
	if s.grid != p.grid {
		return false
	}
	if s.study {
		return !p.child
	}
	e := s.e
	if _, again := past[e.Title]; again || (e.Agreement && open) || (e.Requires != "" && !past[e.Requires]) {
		return false
	}
	return e.Grades == [2]int{} || (p.grade >= e.Grades[0] && p.grade <= e.Grades[1])
}

// choose picks the offerings of each pupil in the epoch. An offering keeps to its maximum, and one that does not reach its minimum takes
// nobody: the pupils choose again without it.
func (y *year) choose(number int, specs []*spec, pupils []pupil, open bool) (map[string][]*spec, error) {
	for {
		chosen, err := y.chooseFrom(number, specs, pupils, open)
		if err != nil {
			return nil, err
		}
		groups := groupsOf(pupils, chosen)
		held := slices.DeleteFunc(slices.Clone(specs), func(s *spec) bool { return len(groups[s]) > 0 && len(groups[s]) < s.min })
		if len(held) == len(specs) {
			return chosen, nil
		}
		specs = held
	}
}

func (y *year) chooseFrom(number int, specs []*spec, pupils []pupil, open bool) (map[string][]*spec, error) {
	taken := map[*spec]int{}
	out := map[string][]*spec{}
	for _, p := range pupils {
		h := fnv.New64a()
		fmt.Fprintf(h, "%s/%d", p.name, number)
		rng := rand.New(rand.NewPCG(h.Sum64(), 9))
		can := slices.DeleteFunc(slices.Clone(specs), func(s *spec) bool {
			return (s.max > 0 && taken[s] >= s.max) || !p.eligible(s, y.pastOf(p.studentID), open)
		})
		can = y.besideCoaching(p.studentID, can)
		few := 0
		if p.nora && open {
			few = 4
		}
		chosen, err := pick(rng, can, p, taken, few)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.name, err)
		}
		for _, s := range chosen {
			taken[s]++
		}
		out[p.studentID] = chosen
	}
	return out, nil
}

// pick chooses minPlan to minPlan+2 offerings without a clash, childPlan to childPlan+2 for a child without a login, whose weekly hours
// lie in the lowest band of the level (a plan the coach confirms without an override); few > 0 picks only that many, each in one window,
// without regard to the band, so every other window still shows its offerings. An offering that has begun and still misses its minimum comes first.
func pick(rng *rand.Rand, can []*spec, p pupil, taken map[*spec]int, few int) ([]*spec, error) {
	band := settings.DefaultBands[0]
	if p.child {
		band = childBand
	}
	for range 4000 {
		target := minPlan + rng.IntN(3)
		switch {
		case few > 0:
			target = few
		case p.child:
			target = childPlan + rng.IntN(3)
		}
		order := slices.Clone(can)
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		waiting := func(s *spec) bool { return taken[s] > 0 && taken[s] < s.min }
		slices.SortStableFunc(order, func(a, b *spec) int {
			switch {
			case waiting(a) == waiting(b):
				return 0
			case waiting(a):
				return -1
			}
			return 1
		})
		var chosen []*spec
		total, study := 0, 0
		used := map[string]bool{}
		for _, c := range order {
			w := c.e.Workload
			switch {
			case len(chosen) == target:
			case c.study && (study >= maxStudy || few > 0):
			case few > 0 && c.first != c.last, few > 0 && c.at.day == 0:
			case few == 0 && total+w > band.To, !c.study && used[c.e.Title]:
			case slices.ContainsFunc(chosen, func(x *spec) bool { return x.at.clash(c.at) }):
			default:
				chosen = append(chosen, c)
				used[c.e.Title] = true
				total += w
				if c.study {
					study++
				}
			}
		}
		if len(chosen) == target && (few > 0 || total >= band.From) {
			return chosen, nil
		}
	}
	return nil, errors.New("no plan fits the offerings")
}

// planEpoch gives every pupil a plan of the epoch at the instant at (inside its window) and answers what each took. In the open epoch
// each pupil enrols herself, and three of four submit. In an epoch that has started the teacher of each offering enrolled its group in
// one step, which takes a fraction of the time and leaves nothing to draw; every plan is submitted (a child's by her coach) and
// confirmed.
func (y *year) planEpoch(e catalog.Epoch, specs []*spec, pupils []pupil, at time.Time, open bool) (map[string][]*spec, error) {
	chosen, err := y.choose(e.Number, specs, pupils, open)
	if err != nil {
		return nil, err
	}
	y.remember(chosen)
	svc := plans.NewServiceOn(y.tx, y.at(at), y.log)
	submitted := at.Add(time.Hour)
	if submitted.After(y.now) { // the open epoch: the students choose at the instant of the reset
		submitted = y.now
	}
	later := plans.NewServiceOn(y.tx, y.at(submitted), y.log)
	coachSvc := plans.NewCoachService(plans.NewServiceOn(y.tx, y.at(at.Add(2*time.Hour)), y.log))
	student := func(p pupil) context.Context {
		return y.as(session.Principal{UserID: p.userID, SessionID: "demo-seed", Roles: authz.RoleStudentOS})
	}
	if open {
		for _, p := range pupils {
			for _, c := range chosen[p.studentID] {
				res, err := svc.Enrol(student(p), &epochsv1.EnrolRequest{IdempotencyKey: y.key(), OfferingId: c.id})
				if err != nil {
					return nil, fmt.Errorf("%s enrols in %s: %w", p.name, c.e.Title, err)
				}
				if st := res.Enrolment.GetStatus(); st != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED && st != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
					return nil, fmt.Errorf("%s: the enrolment in %s is %v, with warnings %v", p.name, c.e.Title, st, res.Enrolment.GetWarnings())
				}
			}
		}
	} else if err := y.enrolGroups(plans.NewAdminService(svc), specs, groupsOf(pupils, chosen)); err != nil {
		return nil, err
	}
	for i, p := range pupils {
		if open && (p.nora || i%4 == 0) {
			continue // a draft
		}
		coach := y.teacher(p.coach)
		by, submit, confirm := student(p), &epochsv1.SubmitPlanRequest{IdempotencyKey: y.key(), EpochId: e.ID}, &epochsv1.ConfirmPlanRequest{StudentId: p.studentID, EpochId: e.ID}
		if p.child {
			by, submit.StudentId = coach, p.studentID
		}
		if _, err := later.SubmitPlan(by, submit); err != nil {
			return nil, fmt.Errorf("%s submits: %w", p.name, err)
		}
		if open {
			continue
		}
		confirm.IdempotencyKey = y.key()
		if _, err := coachSvc.ConfirmPlan(coach, confirm); err != nil {
			return nil, fmt.Errorf("%s: the coach confirms: %w", p.name, err)
		}
	}
	return chosen, nil
}

// teacher is the context of a teacher.
func (y *year) teacher(id string) context.Context {
	return y.as(session.Principal{UserID: id, SessionID: "demo-seed", Roles: authz.RoleTeacher})
}

// enrolGroups enrols the group of each offering as its teacher, who gives the reason of a module that needs her agreement.
func (y *year) enrolGroups(svc *plans.AdminService, specs []*spec, groups map[*spec][]pupil) error {
	for _, s := range specs {
		if len(groups[s]) == 0 {
			continue
		}
		var expected []string
		req := &epochsv1.EnrolStudentsRequest{IdempotencyKey: y.key(), OfferingId: s.id}
		if s.e.Agreement {
			req.OverrideReason, expected = agreementReason, []string{plans.WarnAgreement}
		}
		for _, p := range groups[s] {
			req.StudentIds = append(req.StudentIds, p.studentID)
		}
		res, err := svc.EnrolStudents(y.teacher(s.teacher), req)
		if err != nil {
			return fmt.Errorf("the group of %s: %w", s.e.Title, err)
		}
		for _, r := range res.Results {
			if !r.Saved || !slices.Equal(r.Warnings, expected) {
				return fmt.Errorf("%s in %s: saved %v, left out %q, warnings %v", r.Name, s.e.Title, r.Saved, r.Skipped, r.Warnings)
			}
		}
	}
	return nil
}
