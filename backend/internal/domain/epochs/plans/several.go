package plans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Several students in one offering (slice 2D.5; REQ-CUST-ACAD-027; UJ-17.S57, S66, E37, E29; PROFILES §3, "Changes and who is
// informed", the row *Enrolment added ... by staff*): the school admin enrols them in one transaction, after the window and over
// the maximum, with one reason for the run. Each is enrolled on her behalf and accepted in the same step (CONFIRMED); a warning
// is kept as the badge *Ausnahme* with the reason of the run, and a confirmed plan stays confirmed. A student who holds a place
// already, whose time grid does not show the offering (REQ-CUST-ACAD-042) or who is not enrolled in the school today is left out.

const (
	// KindStaffEnrolments tells a teacher of the offering once per run: Params.Before the names (", "), After the title,
	// Message the actor.
	KindStaffEnrolments = "epochs.staff_enrolments"
	// outcomeBehalfClash is KindStaffEnrolment for a student whose new window overlaps one she holds (Params.Subject its title).
	outcomeBehalfClash = "behalf_clash"
	// MaxRun is the most students one run takes.
	MaxRun = 300
	// The reasons a student is left out (StudentEnrolResult.skipped).
	SkipEnrolled    = "enrolled"
	SkipOtherGrid   = "other_grid"
	SkipNotEnrolled = "not_enrolled"
)

// errPreview ends the transaction of a preview: the answer is complete and nothing stays written.
var errPreview = errors.New("plans: preview")

// EnrolStudents enrols several students in one offering (the school admin's alone).
func (a *AdminService) EnrolStudents(ctx context.Context, req *epochsv1.EnrolStudentsRequest) (*epochsv1.EnrolStudentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := forAdmin(p); err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	var ids []string
	for _, id := range req.GetStudentIds() {
		if !isUUID(id) {
			return nil, status.Error(codes.InvalidArgument, "student_ids")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > MaxRun {
		return nil, status.Error(codes.InvalidArgument, "student_ids")
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > MaxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	out := &epochsv1.EnrolStudentsResponse{}
	err = a.s.command(ctx, p, req.GetIdempotencyKey(), "EnrolStudents", out, func(tx pgx.Tx, now time.Time) error {
		return a.enrolRun(ctx, tx, p, now, req.GetOfferingId(), ids, reason, req.GetPreview(), out)
	})
	if err != nil && !errors.Is(err, errPreview) {
		return nil, a.s.done("enrolling several students", err)
	}
	return out, nil
}

// pupil is a student of a run with what the answer and the writes need.
type pupil struct {
	res            *epochsv1.StudentEnrolResult
	plan           string
	enrolment      string
	state          string
	warned, revive bool
	// over: the place is over the maximum, as the (at+1)th.
	over bool
	at   int
}

func (a *AdminService) enrolRun(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, offeringID string, ids []string,
	reason string, preview bool, out *epochsv1.EnrolStudentsResponse) error {
	today := catalog.Day(now).Format(time.DateOnly)
	var epochID string
	if err := tx.QueryRow(ctx, `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, offeringID).Scan(&epochID); errors.Is(err, pgx.ErrNoRows) {
		return status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return err
	}
	// Who the students are, and whether her time grid shows the offering (one row per student, in the order asked).
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (st.student_id) st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''),
		       student_sees_offering(st.student_id, $2::uuid, $3::date)
		       AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = st.student_id)
		FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $3::date
		LEFT JOIN classes c ON c.class_id = se.class_id, module_offerings o
		WHERE st.student_id = ANY($1::uuid[]) AND o.offering_id = $2::uuid
		ORDER BY st.student_id`, ids, offeringID, today)
	if err != nil {
		return err
	}
	type info struct {
		name, class string
		sees        bool
	}
	known := map[string]info{}
	for rows.Next() {
		var id string
		var i info
		if err := rows.Scan(&id, &i.name, &i.class, &i.sees); err != nil {
			rows.Close()
			return err
		}
		known[id] = i
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	pupils := make([]*pupil, len(ids))
	var eligible []string
	for n, id := range ids {
		i, ok := known[id]
		r := &epochsv1.StudentEnrolResult{StudentId: id, Name: i.name, ClassName: i.class}
		switch {
		case !ok:
			r.Skipped = SkipNotEnrolled
		case !i.sees:
			r.Skipped = SkipOtherGrid
		default:
			eligible = append(eligible, id)
		}
		pupils[n] = &pupil{res: r}
		out.Results = append(out.Results, r)
	}
	// The lock order of lock.go: the plans of every student first (made or found, in student order, so two runs never wait for
	// each other in a cycle), then the offering, then the enrolments.
	order := slices.Clone(eligible)
	slices.Sort(order)
	// A preview only reads: it makes no plan and takes no lock (a student without a plan has no enrolments and no overlap).
	plansOf := map[string]string{}
	for _, id := range order {
		if preview {
			var plan string
			err = tx.QueryRow(ctx, `SELECT coalesce((SELECT plan_id::text FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid), '')`,
				id, epochID).Scan(&plan)
			plansOf[id] = plan
		} else {
			plansOf[id], err = planFor(ctx, tx, now, id, epochID)
		}
		if err != nil {
			return err
		}
	}
	var l offeringLock
	l.id = offeringID
	if !preview {
		if err := lockOfferings(ctx, tx, offeringID); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(ctx, `
		SELECT o.epoch_id::text, o.module_id::text, m.title || coalesce(' · ' || o.group_label, ''), coalesce(o.personal_for_student_id::text, ''),
		       coalesce(o.max_participants, 0), o.row_version
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid AND o.status = 'RELEASED'`, offeringID).
		Scan(&l.epoch, &l.module, &l.title, &l.personal, &l.max, &l.version); errors.Is(err, pgx.ErrNoRows) {
		return status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return err
	}
	e, err := epochOf(ctx, tx, now, l.epoch)
	if err != nil {
		return err
	}
	closed, err := openWindow(e, now)
	if err != nil {
		// Before the window opens nothing is closed: staff may enrol earlier than the families.
		closed = false
	}
	taken, err := confirmed(ctx, tx, l.id)
	if err != nil {
		return err
	}
	me, err := choiceOf(ctx, tx, l.id)
	if err != nil {
		return err
	}
	saved := 0
	anyWarning := false
	for _, pu := range pupils {
		if pu.res.Skipped != "" {
			continue
		}
		id := pu.res.StudentId
		pu.plan = plansOf[id]
		if pu.plan != "" {
			if pu.enrolment, pu.state, err = heldBy(ctx, tx, pu.plan, l.id, !preview); err != nil {
				return err
			}
		}
		// A confirmed trial enrolment holds no place: the run turns it into a real one.
		trial := false
		if pu.enrolment != "" {
			if err := tx.QueryRow(ctx, `SELECT trial FROM enrolments WHERE enrolment_id = $1::uuid`, pu.enrolment).Scan(&trial); err != nil {
				return err
			}
		}
		if pu.state == Confirmed && !trial {
			pu.res.Skipped = SkipEnrolled
			continue
		}
		rules, err := rulesFor(ctx, tx, id, l.module, e, catalog.Day(now))
		if err != nil {
			return err
		}
		overlap, err := overlapOf(ctx, tx, pu.plan, l.id, me, !preview)
		if err != nil {
			return err
		}
		warnings := warningsOf(rules, overlap != nil, closed)
		if l.max > 0 && taken+saved >= l.max {
			warnings = append(warnings, WarnCapacity)
			pu.over, pu.at = true, taken+saved
		}
		pu.res.Warnings, pu.res.Overlap = warnings, overlap
		for _, r := range rules {
			if !r.GetMet() {
				pu.res.Rules = append(pu.res.Rules, r)
			}
		}
		pu.warned, pu.revive = len(warnings) > 0, pu.state == Rejected
		anyWarning = anyWarning || pu.warned
		saved++
	}
	out.Enrolled = int32(saved)
	if preview {
		return errPreview
	}
	if anyWarning && reason == "" {
		return status.Error(codes.InvalidArgument, "override_reason")
	}
	var told []*pupil
	for _, pu := range pupils {
		if pu.res.Skipped != "" {
			continue
		}
		if err := a.saveOne(ctx, tx, p, now, l, pu, reason); err != nil {
			return err
		}
		pu.res.Saved = true
		told = append(told, pu)
	}
	if len(told) > 0 {
		if err := a.tellRun(ctx, tx, p, now, l, told); err != nil {
			return err
		}
	}
	out.Offering, err = a.roster(ctx, tx, p, now, l.id)
	return err
}

// saveOne confirms one student's enrolment; a warning is kept as the exception with the reason of the run (override_*).
func (a *AdminService) saveOne(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, l offeringLock, pu *pupil, reason string) error {
	why := ""
	if pu.warned {
		why = reason
	}
	warnings := append([]string{}, pu.res.Warnings...)
	var err error
	if pu.enrolment == "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO enrolments (plan_id, offering_id, status, warnings, entered_by, override_reason, override_by, override_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'CONFIRMED', $3, $4::uuid, NULLIF($5, ''), CASE WHEN $5 <> '' THEN $4::uuid END,
			        CASE WHEN $5 <> '' THEN $6::timestamptz END, $6, $6)`, pu.plan, l.id, warnings, p.UserID, why, now)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CONFIRMED', warnings = $2, trial = false, student_note = NULL, alternative_offering_id = NULL,
			       draw_position = NULL, draw_run_id = NULL, cancelled_at = NULL, cancel_reason = NULL, decided_by = NULL, decided_at = NULL,
			       decision_comment = NULL, entered_by = $3::uuid, override_reason = NULLIF($4, ''),
			       override_by = CASE WHEN $4 <> '' THEN $3::uuid END, override_at = CASE WHEN $4 <> '' THEN $5::timestamptz END,
			       updated_at = $5, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, pu.enrolment, warnings, p.UserID, why, now)
	}
	if err != nil {
		return err
	}
	before := ""
	if pu.revive {
		before = Rejected
	}
	entry := audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EnrolledOnBehalf,
		SubjectKind: audit.KindStudent, SubjectID: pu.res.StudentId, RelatedID: l.id, Field: "offering", Before: before, After: l.title,
		Reason: why, Override: pu.warned}
	if pu.over {
		// A place over the maximum is audited as EnrolOverMaximum does.
		entry.Action, entry.Before = audit.EnrolledOverMaximum, fmt.Sprintf("%d / %d", pu.at, l.max)
		entry.After = fmt.Sprintf("%s (%d / %d)", l.title, pu.at+1, l.max)
	}
	return audit.Append(ctx, tx, now, entry)
}

// tellRun tells everyone concerned in the transaction of the run: each student's circle (herself, her guardians, her coach) a
// notice of her own, the offering's teachers one notice for the run that names everyone, never the actor; and the live events.
func (a *AdminService) tellRun(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, l offeringLock, told []*pupil) error {
	teachers, err := teachersOf(ctx, tx, l.id)
	if err != nil {
		return err
	}
	var actor string
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&actor); err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	names := make([]string, 0, len(told))
	for _, pu := range told {
		names = append(names, pu.res.Name)
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), pu.res.StudentId)
		if err != nil {
			return err
		}
		prm := notify.Params{Before: outcomeBehalf, After: l.title, Message: actor}
		if pu.res.Overlap != nil {
			prm.Before, prm.Subject = outcomeBehalfClash, pu.res.Overlap.Title
		}
		// A teacher of the offering has the one notice of the run, whatever else she is to the student.
		family := slices.DeleteFunc(slices.Clone(circle), func(u string) bool { return slices.Contains(teachers, u) })
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindStaffEnrolment, SubjectKind: notify.SubjectStudent, SubjectID: pu.res.StudentId, RelatedID: l.id, Params: prm}, family...); err != nil {
			return err
		}
		scopes := []string{events.ScopeOffice}
		for _, u := range circle {
			if sc := events.UserScope(u); !slices.Contains(scopes, sc) {
				scopes = append(scopes, sc)
			}
		}
		if err := planChanged(ctx, tx, now, scopes, pu.res.StudentId); err != nil {
			return err
		}
	}
	for _, t := range teachers {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindStaffEnrolments, SubjectKind: notify.SubjectAccount, SubjectID: t, RelatedID: l.id,
			Params: notify.Params{Before: strings.Join(names, ", "), After: l.title, Message: actor}}, t); err != nil {
			return err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	return offeringChanged(ctx, tx, now, l.id, l.module, l.epoch, l.personal, l.version)
}

// overlapOf names the choice of the plan that holds a window of the offering in real time, or nil: an active enrolment, or a
// self module (which has no title here).
func overlapOf(ctx context.Context, tx pgx.Tx, planID, offeringID string, me choice, lock bool) (*epochsv1.OverlapInfo, error) {
	if planID == "" {
		// A student who has no plan yet (a preview) has nothing that overlaps.
		return nil, nil
	}
	active, err := readChoices(ctx, tx, planID, lock)
	if err != nil {
		return nil, err
	}
	for _, m := range active {
		if m.offeringID == offeringID || !m.takes(me) || (m.status != Pending && m.status != Requested && m.status != Confirmed) {
			continue
		}
		title, err := titleOf(ctx, tx, m.offeringID)
		if err != nil {
			return nil, err
		}
		return &epochsv1.OverlapInfo{Title: title, Weekday: int32(m.weekday), StartsAt: m.starts, EndsAt: m.ends}, nil
	}
	busy, err := selfBusy(ctx, tx, planID)
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(busy, me.takes); i >= 0 {
		return &epochsv1.OverlapInfo{Weekday: int32(busy[i].weekday), StartsAt: busy[i].starts, EndsAt: busy[i].ends}, nil
	}
	return nil, nil
}
