package people

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/outbox"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// PlanFacts is what a feature that plans a student's epoch tells the people pages (slice 2C.5; ADR-24,
// UJ-17.S26, S52, S53): core declares the need and the owning feature implements it; without such a feature
// the dashboard and the person page show nothing of it. The reads run in the caller's transaction or pool.
type PlanFacts interface {
	// Enrolment is the card of the epoch the dashboard shows and the count of the plans that are missing;
	// nil when the school year has no epoch.
	Enrolment(ctx context.Context, db Querier, now time.Time) (*corev1.EnrolmentStanding, error)
	// Plan is a student's plan of the current epoch with its target band; nil when there is no epoch.
	Plan(ctx context.Context, db Querier, now time.Time, studentID string) (*corev1.PlanStanding, error)
	// CoachChanged runs in the transaction of every change of a student's coach in effect (a move, another class teacher, the
	// roster sync): the plans of the moved students follow their new coach, so the lists of the old and the new coach reload
	// (cross-feature effect, AGENTS.md §5). actor made the change (what follows is audited as hers). The caller holds the students' rows (LockStudents) before their enrolments.
	// What the feature keeps of a student and those of the coaches who are not hers any more ends.
	CoachChanged(ctx context.Context, tx Querier, now time.Time, actor Actor, students, coaches []string) error
	// CoachShown runs instead while the change can still be undone (REQ-CUST-GOV-065): the lists reload, and nothing ends. CoachChanged follows when it
	// cannot be undone any more.
	CoachShown(ctx context.Context, tx Querier, now time.Time, students, coaches []string) error
	// LevelChanged runs in the transaction of a level set by hand or reset (slice 2D.15): the student's plan views, and
	// those of her family (the accounts in circle), draw her new grid.
	LevelChanged(ctx context.Context, tx Querier, now time.Time, studentID string, circle []string) error
	// OwnGridEnrolments lists the student's enrolments in epochs that are not over whose offering lies in her own time grid
	// of that epoch: a level change compares them before and after (issue 361).
	OwnGridEnrolments(ctx context.Context, tx Querier, now time.Time, studentID string) ([]string, error)
}

// Hooks are the PlanFacts, the TaughtGroups and the ReportFollowers of the enabled features, registered once at start (feature.Registrar) and
// read-only afterwards. The zero value and nil know nothing.
type Hooks struct {
	plans      []PlanFacts
	lifecycles []Lifecycle
	taught     []TaughtGroups
	contacts   []ContactObserver
	families   []FamilyObserver
	reports    []ReportFollower
	duties     []Duties
	texts      OfferingTexts
	fields     YearReportFields
	weekPlans  WeekPlans
	goals      Goals
	studyTime  StudyTimeName
	hidden     []Hidden
}

// ContactObserver hears, in the transaction of the change, what a feature that shows the numbers of guardians to each other has to follow
// (REQ-CUST-COMM-017).
type ContactObserver interface {
	// PhonesChanged: the phone numbers of a guardian changed, and one she agreed to is forgotten.
	PhonesChanged(ctx context.Context, tx pgx.Tx, now time.Time, guardianID string) error
	// PeopleChanged: something about these students or guardians changed that decides who stands where: a link or its rights, an account, a
	// class. The IDs are those of students, guardians or accounts.
	PeopleChanged(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) error
}

// AddContacts registers a feature's ContactObserver.
func (h *Hooks) AddContacts(x ContactObserver) { h.contacts = append(h.contacts, x) }

func (h *Hooks) phonesChanged(ctx context.Context, tx pgx.Tx, now time.Time, guardianID string) error {
	if h == nil {
		return nil
	}
	for _, x := range h.contacts {
		if err := x.PhonesChanged(ctx, tx, now, guardianID); err != nil {
			return err
		}
	}
	return nil
}

// PeopleChanged tells every registered feature about the people (ContactObserver).
func (h *Hooks) PeopleChanged(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) error {
	if h == nil || len(ids) == 0 {
		return nil
	}
	for _, x := range h.contacts {
		if err := x.PeopleChanged(ctx, tx, now, ids...); err != nil {
			return err
		}
	}
	return nil
}

// FamilyObserver hears, in the transaction of the change, what a feature that keeps something for a guardian has to follow (slice 9B.2).
type FamilyObserver interface {
	// RightsChanged: a guardian's rights for a child change from c.From on; a link that ends has no rights after it.
	RightsChanged(ctx context.Context, tx pgx.Tx, now time.Time, c RightsChange) error
	// PickupRestricted: a pickup restriction that names the guardian was recorded, or holds on other days now (REQ-CUST-SAFE-012). What she
	// reported or set for a day still to come waits for the school from now on; the feature that keeps it turns it into a request.
	// days are the days on which the restriction holds, from today on.
	PickupRestricted(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, studentID, userID string, days Days) error
}

// AddFamilies registers a feature's FamilyObserver.
func (h *Hooks) AddFamilies(x FamilyObserver) { h.families = append(h.families, x) }

func (h *Hooks) rightsChanged(ctx context.Context, tx pgx.Tx, now time.Time, c RightsChange) error {
	if h == nil {
		return nil
	}
	for _, x := range h.families {
		if err := x.RightsChanged(ctx, tx, now, c); err != nil {
			return err
		}
	}
	return nil
}

func (h *Hooks) pickupRestricted(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, studentID, userID string, days Days) error {
	if h == nil {
		return nil
	}
	for _, x := range h.families {
		if err := x.PickupRestricted(ctx, tx, now, actor, studentID, userID, days); err != nil {
			return err
		}
	}
	return nil
}

// TaughtGroups is what a feature with lessons tells about whom a teacher teaches beyond her class and her coachees (REQ-CUST-COMM-006;
// ADR-24): a subject teacher without a class can offer conferences to these families. Without such a feature nobody has any.
type TaughtGroups interface {
	// TaughtGroups are the groups of the teacher on the day, by name; "" for those of all teachers.
	TaughtGroups(ctx context.Context, db Querier, day time.Time, teacher string) ([]TaughtGroup, error)
	// Teaching is who teaches whom in the school year of the day, whether a lesson is still to come or over: a family writes to a teacher
	// about what was, too (REQ-CUST-COMM-003). teacher and student narrow it ("" for all).
	Teaching(ctx context.Context, db Querier, day time.Time, teacher, student string) ([]Teaches, error)
}

// TeachingEventType is the type of the live event of a change to who teaches whom.
var TeachingEventType = string((&corev1.TeachingChanged{}).ProtoReflect().Descriptor().FullName())

// TeachingChanged tells the open pages in the scopes and those of every teacher that who teaches a student may be another one now. A feature
// with lessons calls it in the transaction of the change.
func TeachingChanged(ctx context.Context, tx outbox.DB, now time.Time, scopes []string) error {
	if !slices.Contains(scopes, outbox.ScopeTeachers) {
		scopes = append(slices.Clone(scopes), outbox.ScopeTeachers)
	}
	return outbox.Append(ctx, tx, now, outbox.New{Scopes: scopes, Type: TeachingEventType, EntityID: uuid.New().String(), RowVersion: 1, Payload: []byte{}})
}

// Teaches says that a teacher teaches a student.
type Teaches struct{ Teacher, Student string }

// Duty is a duty that is running: whoever is on it is reached at once, whatever her quiet hours are (REQ-CUST-COMM-004).
type Duty struct {
	// Key names the duty for its feature and stays the same from day to day; Name is what the families read ("Hort").
	Key, Name string
	Until     time.Time
	// People are the accounts on duty now.
	People []string
}

// Duties is what a feature with duties (the care, a camp) tells: ADR-24, core declares the need. Without such a feature nobody is on duty.
type Duties interface {
	// Duties are the duties running at now that have the student in their care; "" for every running duty.
	Duties(ctx context.Context, db Querier, now time.Time, student string) ([]Duty, error)
}

// TaughtGroup is one group a teacher teaches, for example the participants of an offering.
type TaughtGroup struct {
	ID, Name string
	Students []string
}

// AddTaught registers a feature's TaughtGroups.
func (h *Hooks) AddTaught(x TaughtGroups) { h.taught = append(h.taught, x) }

// AddDuties registers a feature's Duties.
func (h *Hooks) AddDuties(x Duties) { h.duties = append(h.duties, x) }

// Duties are the running duties of all enabled features.
func (h *Hooks) Duties(ctx context.Context, db Querier, now time.Time, student string) ([]Duty, error) {
	if h == nil {
		return nil, nil
	}
	var out []Duty
	for _, x := range h.duties {
		got, err := x.Duties(ctx, db, now, student)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// Teaching is who teaches whom in the school year of the day, of all enabled features.
func (h *Hooks) Teaching(ctx context.Context, db Querier, day time.Time, teacher, student string) ([]Teaches, error) {
	if h == nil {
		return nil, nil
	}
	var out []Teaches
	for _, x := range h.taught {
		got, err := x.Teaching(ctx, db, day, teacher, student)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// Taught are the groups of all enabled features.
func (h *Hooks) Taught(ctx context.Context, db Querier, day time.Time, teacher string) ([]TaughtGroup, error) {
	if h == nil {
		return nil, nil
	}
	var out []TaughtGroup
	for _, x := range h.taught {
		got, err := x.TaughtGroups(ctx, db, day, teacher)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// AddPlans registers a feature's PlanFacts.
func (h *Hooks) AddPlans(x PlanFacts) { h.plans = append(h.plans, x) }

// enrolment is the first card a registered feature gives.
func (h *Hooks) enrolment(ctx context.Context, db Querier, now time.Time) (*corev1.EnrolmentStanding, error) {
	if h == nil {
		return nil, nil
	}
	for _, x := range h.plans {
		if got, err := x.Enrolment(ctx, db, now); err != nil || got != nil {
			return got, err
		}
	}
	return nil, nil
}

// plan is the first plan a registered feature gives for a student.
func (h *Hooks) plan(ctx context.Context, db Querier, now time.Time, studentID string) (*corev1.PlanStanding, error) {
	if h == nil {
		return nil, nil
	}
	for _, x := range h.plans {
		if got, err := x.Plan(ctx, db, now, studentID); err != nil || got != nil {
			return got, err
		}
	}
	return nil, nil
}

// Plans reports whether a feature that plans a student's epoch is on (the coach has her coachees' plans only then).
func (h *Hooks) Plans() bool { return h != nil && len(h.plans) > 0 }

// levelChanged lets every registered feature follow a level set by hand.
func (h *Hooks) levelChanged(ctx context.Context, tx Querier, now time.Time, studentID string, circle []string) error {
	if h == nil {
		return nil
	}
	for _, x := range h.plans {
		if err := x.LevelChanged(ctx, tx, now, studentID, circle); err != nil {
			return err
		}
	}
	return nil
}

// ownGridEnrolments are those of every registered feature.
func (h *Hooks) ownGridEnrolments(ctx context.Context, tx Querier, now time.Time, studentID string) ([]string, error) {
	if h == nil {
		return nil, nil
	}
	var out []string
	for _, x := range h.plans {
		got, err := x.OwnGridEnrolments(ctx, tx, now, studentID)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// coachChanged lets every registered feature follow a coach move.
func (h *Hooks) coachChanged(ctx context.Context, tx Querier, now time.Time, actor Actor, students, coaches []string) error {
	if h == nil {
		return nil
	}
	for _, x := range h.plans {
		if err := x.CoachChanged(ctx, tx, now, actor, students, coaches); err != nil {
			return err
		}
	}
	return nil
}

// CoachesOf is the coach in effect of every student on the day ("" without one): what the roster sync compares before and after
// its writes.
func CoachesOf(ctx context.Context, db Querier, day time.Time) (map[string]string, error) {
	rows, err := db.Query(ctx, `
		SELECT s.student_id::text, coalesce((SELECT coalesce(e.coach_user_id, c.class_teacher_user_id) FROM student_enrollments e
		       JOIN classes c ON c.class_id = e.class_id WHERE e.student_id = s.student_id AND e.active_period @> $1::date)::text, '')
		FROM students s`, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading the coaches: %w", err)
	}
	out := map[string]string{}
	var student, coach string
	if _, err := pgx.ForEachRow(rows, []any{&student, &coach}, func() error { out[student] = coach; return nil }); err != nil {
		return nil, fmt.Errorf("people: reading the coaches: %w", err)
	}
	return out, nil
}

// MovedSince are the students whose coach in effect is another one than before (CoachesOf, read before the writes of the same transaction).
func MovedSince(ctx context.Context, db Querier, day time.Time, before map[string]string) ([]string, error) {
	after, err := CoachesOf(ctx, db, day)
	if err != nil {
		return nil, err
	}
	var out []string
	for student, coach := range before {
		if after[student] != coach {
			out = append(out, student)
		}
	}
	slices.Sort(out)
	return out, nil
}

// AuditCoaches writes the audit row of every student whose coach in effect an import changed (before: CoachesOf, read before its writes), as every other
// change of a coach has one: her page shows who was her coach from when. Whoever joins the school today or left has no change.
func AuditCoaches(ctx context.Context, db TxDB, now, today time.Time, actor Actor, before map[string]string) error {
	moved, err := MovedSince(ctx, db, today, before)
	if err != nil {
		return err
	}
	old := make([]string, len(moved))
	for i, id := range moved {
		old[i] = before[id]
	}
	rows, err := db.Query(ctx, `
		SELECT x.student::text, coalesce(o.first_name || ' ' || o.last_name, ''), coalesce(n.first_name || ' ' || n.last_name, '')
		FROM unnest($1::uuid[], $2::text[]) AS x (student, old)
		JOIN student_enrollments e ON e.student_id = x.student AND e.active_period @> $3::date JOIN classes c USING (class_id)
		LEFT JOIN users o ON o.user_id = NULLIF(x.old, '')::uuid LEFT JOIN users n ON n.user_id = coalesce(e.coach_user_id, c.class_teacher_user_id)
		WHERE x.old <> '' OR EXISTS (SELECT 1 FROM student_enrollments p WHERE p.student_id = x.student AND lower(p.active_period) < $3::date)
		ORDER BY x.student`, moved, old, today.Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("people: reading the changed coaches: %w", err)
	}
	type change struct{ Student, Before, After string }
	changes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
	if err != nil {
		return fmt.Errorf("people: reading the changed coaches: %w", err)
	}
	for _, x := range changes {
		if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachChanged,
			SubjectKind: audit.KindStudent, SubjectID: x.Student, Field: "coach", Before: x.Before, After: x.After}); err != nil {
			return err
		}
	}
	return nil
}

// CoachesChanged lets every registered feature follow the students whose coach in effect is another one than before (CoachesOf, read
// before the writes of the same transaction). Students that are new since then have no coach they leave.
func (h *Hooks) CoachesChanged(ctx context.Context, tx Querier, now, today time.Time, actor Actor, before map[string]string) error {
	if !h.Plans() {
		return nil
	}
	after, err := CoachesOf(ctx, tx, today)
	if err != nil {
		return err
	}
	return h.coachesMoved(ctx, tx, now, actor, before, after)
}

// coachesMoved is coachesLeft for students with different old or new coaches (by student; "" for none).
func (h *Hooks) coachesMoved(ctx context.Context, tx Querier, now time.Time, actor Actor, before, after map[string]string) error {
	coaches := map[string][]string{}
	for student, old := range before {
		if coach := after[student]; coach != old {
			coaches[student] = nonEmpty(old, coach)
		}
	}
	return h.coachesLeft(ctx, tx, now, actor, coaches)
}

// coachesLeft is coachChanged for each student with the coaches of her change, the one she has now among them.
func (h *Hooks) coachesLeft(ctx context.Context, tx Querier, now time.Time, actor Actor, coaches map[string][]string) error {
	return eachCoaches(coaches, func(students, coaches []string) error { return h.coachChanged(ctx, tx, now, actor, students, coaches) })
}

// coachesShown is coachesLeft while the change can still be undone.
func (h *Hooks) coachesShown(ctx context.Context, tx Querier, now time.Time, coaches map[string][]string) error {
	if h == nil {
		return nil
	}
	return eachCoaches(coaches, func(students, coaches []string) error {
		for _, x := range h.plans {
			if err := x.CoachShown(ctx, tx, now, students, coaches); err != nil {
				return err
			}
		}
		return nil
	})
}

// eachCoaches calls once for the students with the same coaches, in one order, so a student is never taken from a coach she did not leave.
func eachCoaches(coaches map[string][]string, call func(students, coaches []string) error) error {
	students := map[string][]string{}
	for student, list := range coaches {
		key := strings.Join(list, " ")
		students[key] = append(students[key], student)
	}
	for _, key := range slices.Sorted(maps.Keys(students)) {
		slices.Sort(students[key])
		if err := call(students[key], strings.Fields(key)); err != nil {
			return err
		}
	}
	return nil
}

// LockStudents locks the students' rows in the order of their IDs, before their enrolments and anything a feature keeps of them:
// the lock order of every change of a student's coach. It is the lock a coaching appointment is saved under, so the coach a save
// checked stays the coach until it commits. FOR NO KEY UPDATE, like every lock of a student: a row that only refers to the student
// (a level, an unlocked grid) is written without waiting.
func LockStudents(ctx context.Context, db Querier, ids []string) error {
	if err := lockRows(ctx, db, `SELECT 1 FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY student_id FOR NO KEY UPDATE`, ids); err != nil {
		return fmt.Errorf("people: locking the students: %w", err)
	}
	return nil
}
