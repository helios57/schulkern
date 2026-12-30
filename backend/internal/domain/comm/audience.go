package comm

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The kinds of audience under their short names.
const (
	toSchool   = commv1.AudienceKind_AUDIENCE_KIND_SCHOOL
	toLevels   = commv1.AudienceKind_AUDIENCE_KIND_LEVELS
	toClasses  = commv1.AudienceKind_AUDIENCE_KIND_CLASSES
	toCoachees = commv1.AudienceKind_AUDIENCE_KIND_COACHEES
	toGroup    = commv1.AudienceKind_AUDIENCE_KIND_GROUP
	toOffering = commv1.AudienceKind_AUDIENCE_KIND_OFFERING
)

// audienceNames are the stored names of the kinds.
var audienceNames = map[commv1.AudienceKind]string{
	toSchool: "SCHOOL", toLevels: "LEVELS", toClasses: "CLASSES", toCoachees: "COACHEES", toGroup: "GROUP", toOffering: "OFFERING",
}

func audienceOf(name string) commv1.AudienceKind {
	for k, n := range audienceNames {
		if n == name {
			return k
		}
	}
	return commv1.AudienceKind_AUDIENCE_KIND_UNSPECIFIED
}

// maxNames is how long the names of the offerings of an announcement are at most.
const maxNames = 600

// maxNamed is how many levels, classes or children an audience names at most; a whole school is SCHOOL.
const maxNamed = 200

// audience is whom an author writes to.
type audience struct {
	kind  commv1.AudienceKind
	ids   []string
	group string
}

func parseAudience(in *commv1.Audience) (audience, error) {
	a := audience{kind: in.GetKind()}
	seen := map[string]bool{}
	for _, id := range in.GetIds() {
		if !isUUID(id) {
			return a, invalid("audience")
		}
		if !seen[id] {
			seen[id] = true
			a.ids = append(a.ids, id)
		}
	}
	named := a.kind == toLevels || a.kind == toClasses || a.kind == toGroup || a.kind == toOffering
	if audienceNames[a.kind] == "" || named != (len(a.ids) > 0) || len(a.ids) > maxNamed {
		return a, invalid("audience")
	}
	if a.kind == toGroup {
		if a.group = line(in.GetGroupName()); a.group == "" || tooLong(a.group, 60) {
			return a, invalid("group_name")
		}
	}
	return a, nil
}

// mayWriteTo checks that the caller may write to the audience (PROFILES §3, row "Announcements"): the office to everyone, a teacher to
// the classes she is the class teacher of, her coachees, the participants of her offerings (Service.chosen), or a group of these children.
func (s *Service) mayWriteTo(ctx context.Context, db querier, p session.Principal, day time.Time, a audience) error {
	switch {
	case isOffice(p) && a.kind != toCoachees && a.kind != toOffering:
		return nil
	case (a.kind == toCoachees || a.kind == toOffering) && (p.Roles.Has(authz.RoleTeacher) || isAdmin(p)):
		return nil
	case a.kind == toClasses:
		var foreign bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM classes WHERE class_id = ANY($1::uuid[]) AND class_teacher_user_id IS DISTINCT FROM $2::uuid)`,
			a.ids, p.UserID).Scan(&foreign); err != nil {
			return err
		}
		if !foreign {
			return nil
		}
	case a.kind == toGroup:
		mine, err := s.ownStudents(ctx, db, day, p.UserID)
		if err != nil {
			return err
		}
		all := true
		for _, id := range a.ids {
			all = all && slices.Contains(mine, id)
		}
		if all {
			return nil
		}
	}
	return denied("audience")
}

// ownStudents are the children a teacher writes to one by one: her own coachees, those of a coach she stands in for today, those of the
// classes she is the class teacher of and the participants of her offerings. *Meine Coachees* are her own alone.
func (s *Service) ownStudents(ctx context.Context, db querier, day time.Time, userID string) ([]string, error) {
	own, err := people.OwnCoachees(ctx, db, day, userID)
	if err != nil {
		return nil, err
	}
	class, err := column(ctx, db, `
		SELECT e.student_id::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.active_period @> $2::date AND c.class_teacher_user_id = $1::uuid`, userID, iso(day))
	if err != nil {
		return nil, err
	}
	groups, err := s.People.Taught(ctx, db, day, userID)
	for _, g := range groups {
		class = append(class, g.Students...)
	}
	if err != nil {
		return nil, err
	}
	rel, err := people.CoachRelationsAt(ctx, db, day, dayOf(s.Clock.Now()), userID)
	for id := range rel.Coachees {
		if !slices.Contains(own, id) {
			own = append(own, id)
		}
	}
	return append(own, class...), err
}

// known checks that every ID of the audience exists.
func (a audience) known(ctx context.Context, db querier) error {
	tables := map[commv1.AudienceKind]string{
		toLevels:  `SELECT count(*) FROM school_levels WHERE level_id = ANY($1::uuid[])`,
		toClasses: `SELECT count(*) FROM classes WHERE class_id = ANY($1::uuid[]) AND year_released(academic_year_id)`,
		toGroup:   `SELECT count(*) FROM students WHERE student_id = ANY($1::uuid[])`,
	}
	sql, named := tables[a.kind]
	if !named {
		return nil
	}
	var n int
	if err := db.QueryRow(ctx, sql, a.ids).Scan(&n); err != nil {
		return err
	}
	if n != len(a.ids) {
		return invalid("audience")
	}
	return nil
}

// students resolves the audience on a school day: the enrolled children it names. The coachees are those of the author.
func (a audience) students(ctx context.Context, db querier, day time.Time, author string) ([]string, error) {
	const enrolled = `SELECT e.student_id::text FROM student_enrollments e WHERE e.active_period @> $1::date`
	switch a.kind {
	case toSchool:
		return column(ctx, db, enrolled+` ORDER BY 1`, iso(day))
	case toLevels:
		return column(ctx, db, enrolled+` AND student_level_id(e.student_id, $1::date, $1::date) = ANY($2::uuid[]) ORDER BY 1`, iso(day), a.ids)
	case toClasses:
		return column(ctx, db, enrolled+` AND e.class_id = ANY($2::uuid[]) ORDER BY 1`, iso(day), a.ids)
	case toGroup:
		return column(ctx, db, enrolled+` AND e.student_id = ANY($2::uuid[]) ORDER BY 1`, iso(day), a.ids)
	}
	if author == "" {
		return nil, nil
	}
	return people.OwnCoachees(ctx, db, day, author)
}

// reach checks an audience for the caller and resolves it; one without a child is INVALID_ARGUMENT. Offerings are those of the author, and give
// the audience their names.
func (s *Service) reach(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, a *audience, author string) ([]string, error) {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	if err := a.known(ctx, tx); err != nil {
		return nil, err
	}
	if err := s.mayWriteTo(ctx, tx, p, day, *a); err != nil {
		return nil, err
	}
	var list []string
	if a.kind == toOffering {
		var ok bool
		if a.group, list, _, ok, err = s.chosen(ctx, tx, now, author, a.ids); err == nil && !ok {
			err = denied("audience")
		}
		if long := []rune(a.group); len(long) > maxNames {
			a.group = string(long[:maxNames-1]) + "…"
		}
	} else {
		list, err = a.students(ctx, tx, day, author)
	}
	if err == nil && len(list) == 0 {
		err = invalid("audience")
	}
	return list, err
}

func offeringOptions(groups []people.TaughtGroup) []*commv1.AudienceOption {
	var out []*commv1.AudienceOption
	for _, g := range groups {
		out = append(out, &commv1.AudienceOption{Id: g.ID, Name: g.Name})
	}
	return out
}

// taught are the groups a feature with lessons knows of the teacher on the school day.
func (s *Service) taught(ctx context.Context, tx pgx.Tx, now time.Time, teacher string) ([]people.TaughtGroup, error) {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	return s.People.Taught(ctx, tx, day, teacher)
}

// chosen are the groups of the teacher ("" for any teacher) that an audience names, with the name of the audience and the students; ok is false when one of
// them is not hers. told are the students but for those whose families hear nothing of any of them yet: what the program sends by itself goes to them.
func (s *Service) chosen(ctx context.Context, tx pgx.Tx, now time.Time, teacher string, ids []string) (name string, students, told []string, ok bool, err error) {
	groups, err := s.taught(ctx, tx, now, teacher)
	if err != nil {
		return "", nil, nil, false, err
	}
	var names []string
	for _, g := range groups {
		if slices.Contains(ids, g.ID) {
			names, students, told = append(names, g.Name), append(students, g.Students...), append(told, toldOf(g)...)
		}
	}
	slices.Sort(students)
	return strings.Join(names, ", "), slices.Compact(students), told, len(names) == len(ids), nil
}

// toldOf are the students of a group whose families hear that they take part.
func toldOf(g people.TaughtGroup) []string {
	return slices.DeleteFunc(slices.Clone(g.Students), func(id string) bool { return slices.Contains(g.Quiet, id) })
}

// guardian is a guardian of a child concerned who is told: with custody or academic view, never information-only.
type guardian struct {
	student, id, user, name, household string
	// access: she was invited; without it she reads nothing and gets no notice.
	access bool
}

// told reads the guardians who are told about the students today (PROFILES §3, *Family*), once per child.
func told(ctx context.Context, db querier, today time.Time, students []string) ([]guardian, error) {
	return guardiansOf(ctx, db, today, students, `guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)`)
}

// conferring reads the guardians a teacher may talk to about the students in a conference (may_confer).
func conferring(ctx context.Context, db querier, today time.Time, students []string) ([]guardian, error) {
	return guardiansOf(ctx, db, today, students, `(sg.custody OR sg.academic_view) AND NOT sg.info_only`)
}

func guardiansOf(ctx context.Context, db querier, today time.Time, students []string, which string) ([]guardian, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, g.user_id::text, u.first_name || ' ' || u.last_name, coalesce(g.household_id::text, ''),
		       u.status <> 'NOT_INVITED'
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id JOIN students s ON s.student_id = sg.student_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND `+which+`
		ORDER BY s.first_name, s.student_id, u.last_name, u.first_name, g.guardian_id`, students, iso(today))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g guardian, err error) {
		err = r.Scan(&g.student, &g.id, &g.user, &g.name, &g.household, &g.access)
		return g, err
	})
}

// homes groups the guardians into households and returns the household of each row of the list. Guardians with the same household
// record are one. Without records the guardians of a child who have none are one (REQ-CUST-COMM-018), and siblings with the same ones
// are in it; half-siblings have two, so their two fathers are never one household, and the mother they share belongs to both.
func homes(list []guardian) []string {
	sets := map[string][]string{} // the guardians without a record, by child
	for _, g := range list {
		if g.household == "" && !slices.Contains(sets[g.student], g.id) {
			sets[g.student] = append(sets[g.student], g.id)
		}
	}
	for _, set := range sets {
		slices.Sort(set)
	}
	out := make([]string, len(list))
	for i, g := range list {
		if g.household != "" {
			out[i] = "h:" + g.household
			continue
		}
		// A child whose guardians are among those of another child lives with them: the largest set names the household.
		best := sets[g.student]
		for _, other := range sets {
			if len(other) > len(best) || (len(other) == len(best) && slices.Compare(other, best) < 0) {
				if !slices.ContainsFunc(sets[g.student], func(id string) bool { return !slices.Contains(other, id) }) {
					best = other
				}
			}
		}
		out[i] = "g:" + strings.Join(best, "+")
	}
	return out
}

// countHomes is how many households homes found.
func countHomes(list []string) int { return len(slices.Compact(slices.Sorted(slices.Values(list)))) }

// logins are the accounts of the students who have one that was invited, by student.
func logins(ctx context.Context, db querier, students []string) (map[string]string, error) {
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, s.user_id::text FROM students s JOIN users u USING (user_id)
		WHERE s.student_id = ANY($1::uuid[]) AND u.status <> 'NOT_INVITED'`, students)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var student, user string
	_, err = pgx.ForEachRow(rows, []any{&student, &user}, func() error { out[student] = user; return nil })
	return out, err
}

// readers are all accounts that may read what is addressed to the students: every linked guardian, information-only ones included, and
// the students with a login. Live events go to them.
func readers(ctx context.Context, db querier, today time.Time, students []string) ([]string, error) {
	return column(ctx, db, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date
		UNION SELECT user_id::text FROM students WHERE student_id = ANY($1::uuid[]) AND user_id IS NOT NULL`, students, iso(today))
}

// GetAnnouncementForm is what the caller may write to.
func (s AnnouncementService) GetAnnouncementForm(ctx context.Context, req *commv1.GetAnnouncementFormRequest) (*commv1.GetAnnouncementFormResponse, error) {
	out := &commv1.GetAnnouncementFormResponse{}
	return out, s.read(ctx, "reading the form", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		out.AttachmentTypes, out.AttachmentMaxMb = r.types, int32(r.maxMB)
		p = p.InView(req.GetView())
		if err := s.choices(ctx, tx, p, now, out); err != nil || !p.Roles.Has(authz.RoleTeacher) {
			return err
		}
		groups, err := s.taught(ctx, tx, now, p.UserID)
		if len(groups) > 0 {
			// Before the group of her own, which is the last choice.
			at := max(0, len(out.Kinds)-1)
			out.Kinds, out.Offerings = slices.Insert(out.Kinds, at, toOffering), offeringOptions(groups)
		}
		return err
	})
}

// choices fills the audiences the caller may choose.
func (s *Service) choices(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, out *commv1.GetAnnouncementFormResponse) error {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return err
	}
	if isOffice(p) {
		out.Kinds = append(out.Kinds, toSchool)
		if out.Levels, err = options(ctx, tx, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`); err != nil {
			return err
		}
		if len(out.Levels) > 0 {
			out.Kinds = append(out.Kinds, toLevels)
		}
	}
	if out.Classes, err = options(ctx, tx, `
		SELECT c.class_id::text, c.name FROM classes c
		WHERE ($2 OR c.class_teacher_user_id = $3::uuid)
		  AND EXISTS (SELECT 1 FROM student_enrollments e WHERE e.class_id = c.class_id AND e.active_period @> $1::date)
		ORDER BY c.name, c.class_id`, iso(day), isOffice(p), p.UserID); err != nil {
		return err
	}
	if len(out.Classes) > 0 {
		out.Kinds = append(out.Kinds, toClasses)
	}
	mine := []string{}
	if p.Roles.Has(authz.RoleTeacher) {
		own, err := people.OwnCoachees(ctx, tx, day, p.UserID)
		if err != nil {
			return err
		}
		if len(own) > 0 {
			out.Kinds = append(out.Kinds, toCoachees)
		}
		if mine, err = s.ownStudents(ctx, tx, day, p.UserID); err != nil {
			return err
		}
	}
	if out.Students, err = named(ctx, tx, day, isOffice(p), mine); err != nil {
		return err
	}
	if len(out.Students) > 0 {
		out.Kinds = append(out.Kinds, toGroup)
	}
	return nil
}

// named are the enrolled children with these IDs, or all of them, by name.
func named(ctx context.Context, tx pgx.Tx, day time.Time, all bool, ids []string) ([]*commv1.AudienceStudent, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, c.name
		FROM student_enrollments e JOIN students s USING (student_id) JOIN classes c USING (class_id)
		WHERE e.active_period @> $1::date AND ($2 OR s.student_id = ANY($3::uuid[]))
		ORDER BY s.last_name, s.first_name, s.student_id`, iso(day), all, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.AudienceStudent, error) {
		x := &commv1.AudienceStudent{}
		return x, r.Scan(&x.Id, &x.Name, &x.ClassName)
	})
}

func options(ctx context.Context, db querier, sql string, args ...any) ([]*commv1.AudienceOption, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.AudienceOption, error) {
		x := &commv1.AudienceOption{}
		return x, r.Scan(&x.Id, &x.Name)
	})
}

// CountAudience counts the children and households an audience reaches.
func (s AnnouncementService) CountAudience(ctx context.Context, req *commv1.CountAudienceRequest) (*commv1.CountAudienceResponse, error) {
	out := &commv1.CountAudienceResponse{}
	return out, s.read(ctx, "counting an audience", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		a, err := parseAudience(req.GetAudience())
		if err != nil {
			return err
		}
		// The coachees of a draft are those of its author, also for the school admin who opens it.
		author := p.UserID
		if id := req.GetAnnouncementId(); id != "" {
			d, err := load(ctx, tx, id, "")
			if err != nil {
				return err
			}
			if !d.managedBy(p) {
				return denied("announcement")
			}
			author = d.author
		}
		list, err := s.reach(ctx, tx, p, now, &a, author)
		if err != nil {
			return err
		}
		guardians, err := told(ctx, tx, dayOf(now), list)
		out.Students, out.Households = int32(len(list)), int32(countHomes(homes(guardians)))
		return err
	})
}
