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
	"github.com/helios57/schulkern/backend/internal/core/authz"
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
//
// Teachers (slice 2D.20; UJ-16.S36, S37, E30): a teacher of the offering enrols any students in her own offering and owns every
// warning, like the school admin. A class teacher enrols students of her own class in any offering and owns the warnings of her
// own coachees only: their entries are CONFIRMED with her reason, any other entry with a warning waits as PENDING with her
// optional note for the offering's teacher or the coach (ADR-23). A student outside her class, or a teacher who is neither,
// refuses the whole run (PERMISSION_DENIED).

const (
	// KindStaffEnrolments tells a teacher of the offering once per run: Params.Before the names enrolled or waiting (", "),
	// After the title, Params.Subject "<names of the entries that wait><runSeparator><names of those asked a place for>" (either
	// part may be empty), Message the actor; the entries asked for are in Subject only, never in Before.
	KindStaffEnrolments = "epochs.staff_enrolments"
	// outcomeBehalfClash is KindStaffEnrolment for a student whose new window overlaps one she holds (Params.Subject its title).
	outcomeBehalfClash = "behalf_clash"
	// outcomeBehalfRequestedClash is the same for a place asked for before the draw.
	outcomeBehalfRequestedClash = "behalf_requested_clash"
	// runSeparator splits the names of the entries that wait from those that asked for a place in Params.Subject of KindStaffEnrolments.
	runSeparator = "\x1f"
	// MaxRun is the most students one run takes.
	MaxRun = 300
	// The reasons a student is left out (StudentEnrolResult.skipped).
	SkipEnrolled    = "enrolled"
	SkipOtherGrid   = "other_grid"
	SkipLockedGrid  = "locked_grid"
	SkipOtherYear   = "other_year"
	SkipNotEnrolled = "not_enrolled"
	SkipClosed      = "enrolment_closed"
)

// errPreview ends the transaction of a preview: the answer is complete and nothing stays written.
var errPreview = errors.New("plans: preview")

// EnrolStudents enrols several students in one offering: the school admin, a teacher of the offering and, for her own class, a class teacher.
func (a *AdminService) EnrolStudents(ctx context.Context, req *epochsv1.EnrolStudentsRequest) (*epochsv1.EnrolStudentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) && !p.Roles.Has(authz.RoleTeacher) {
		return nil, status.Error(codes.PermissionDenied, "teacher")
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
		return a.enrolRun(ctx, tx, p, now, req.GetOfferingId(), ids, reason, runMode{preview: req.GetPreview()}, out)
	})
	if err != nil && !errors.Is(err, errPreview) {
		return nil, a.s.done("enrolling several students", err)
	}
	if out.Offering, err = a.again(ctx, p, req.GetOfferingId(), out.Offering); err != nil {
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
	// requested: a class teacher's entry in an offering with a maximum before its draw: a request, like a family's (ADR-27).
	requested bool
	// pending: the entry waits for the offering's teacher or the coach (a warning the class teacher does not own).
	pending bool
	// owns: the class teacher coaches the student, so the warnings are hers.
	owns bool
	// quiet: the family does not see it before the coach confirms the plan (REQ-CUST-ACAD-104).
	quiet bool
	// over: the place is over the maximum, as the (at+1)th.
	over bool
	at   int
}

// runMode is how a run of enrolments goes: a preview writes nothing; a quiet run enrols the children of a copy at its release and tells nobody.
type runMode struct{ preview, quiet bool }

func (a *AdminService) enrolRun(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, offeringID string, ids []string,
	reason string, mode runMode, out *epochsv1.EnrolStudentsResponse) error {
	preview := mode.preview
	today := catalog.Day(now).Format(time.DateOnly)
	var epochID string
	if err := tx.QueryRow(ctx, `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'`, offeringID).Scan(&epochID); errors.Is(err, pgx.ErrNoRows) {
		return status.Error(codes.NotFound, "offering")
	} else if err != nil {
		return err
	}
	rt, err := a.rightsOf(ctx, tx, p, now, offeringID, ids)
	if err != nil {
		return err
	}
	// Who the students are (also one who left the school, for her name in the answer), and whether her time grid shows the
	// offering (one row per student, in the order asked).
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (st.student_id) st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), se.student_id IS NOT NULL,
		       student_sees_offering(st.student_id, $2::uuid, $3::date)
		       AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = st.student_id),
		       -- Whether SetGridUnlock could show her the grid: the way forward of the panel (UJ-17.E101).
		       NOT g.is_default AND student_site_id(st.student_id, $3::date) IS NOT NULL
		       AND (g.site_id IS NULL OR g.site_id = student_site_id(st.student_id, $3::date))
		FROM students st LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $3::date
		LEFT JOIN classes c ON c.class_id = se.class_id, module_offerings o JOIN time_grids g ON g.time_grid_id = o.grid_id
		WHERE st.student_id = ANY($1::uuid[]) AND o.offering_id = $2::uuid
		ORDER BY st.student_id`, ids, offeringID, today)
	if err != nil {
		return err
	}
	type info struct {
		name, class                string
		enrolled, sees, unlockable bool
	}
	known := map[string]info{}
	for rows.Next() {
		var id string
		var i info
		if err := rows.Scan(&id, &i.name, &i.class, &i.enrolled, &i.sees, &i.unlockable); err != nil {
			rows.Close()
			return err
		}
		known[id] = i
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Staff enrol in the current school year only: the preview says so for each student instead of failing as a whole.
	in, err := catalog.Find(ctx, tx, epochID)
	if err != nil {
		return err
	}
	current, err := inCurrentYear(ctx, tx, now, in)
	if err != nil {
		return err
	}
	pupils := make([]*pupil, len(ids))
	var eligible []string
	for n, id := range ids {
		i := known[id]
		r := &epochsv1.StudentEnrolResult{StudentId: id, Name: i.name, ClassName: i.class}
		switch {
		case !i.enrolled:
			r.Skipped = SkipNotEnrolled
		case !current:
			r.Skipped = SkipOtherYear
		case !i.sees && i.unlockable:
			r.Skipped = SkipOtherGrid
		case !i.sees:
			r.Skipped = SkipLockedGrid
		default:
			eligible = append(eligible, id)
		}
		pupils[n] = &pupil{res: r, quiet: mode.quiet}
		out.Results = append(out.Results, r)
	}
	if !current {
		if preview {
			return errPreview
		}
		return status.Error(codes.NotFound, "epoch")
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
	// Before the draw of an offering with a maximum only the school admin and the offering's teachers place a student at once
	// (ADR-27); a class teacher's entry is a request that the draw decides, like the family's.
	// settled: the draw has run, or the window closed with nothing left to draw (as DecideEnrolment judges it); after the window
	// and before the draw the places are still the draw's.
	settled, err := decided(ctx, tx, l.id, now)
	if err != nil {
		return err
	}
	asRequest := !rt.owns && l.max > 0 && !settled
	taken, err := confirmed(ctx, tx, l.id)
	if err != nil {
		return err
	}
	me, err := choiceOf(ctx, tx, l.id)
	if err != nil {
		return err
	}
	saved, placed := 0, 0
	needReason := false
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
		if l.max > 0 && !asRequest && taken+placed >= l.max {
			warnings = append(warnings, WarnCapacity)
			pu.over, pu.at = true, taken+placed
		}
		// A warning she does not own is the owner's decision: the entry waits (ADR-23), and holds no place. A class teacher
		// owns the warnings of her coachees, but not a place over the maximum: that is the offering's teachers' (as in
		// EnrolOverMaximum, where a coach asks them).
		if len(warnings) > 0 && !rt.owns {
			coach, err := asCoach(ctx, tx, now, id, p.UserID)
			if err != nil {
				return err
			}
			pu.owns = coach && !slices.Contains(warnings, WarnCapacity)
			if !pu.owns {
				if pu.enrolment != "" && slices.Contains([]string{Pending, Requested, Waitlisted, Confirmed}, pu.state) {
					pu.res.Skipped = SkipEnrolled
					continue
				}
				// After the window a class teacher enrols her coachees alone, like everybody who does not decide (Enrol).
				if closed && !coach {
					pu.res.Skipped = SkipClosed
					continue
				}
				pu.pending, pu.over = true, false
			}
		}
		// A request waits for the draw: an entry that is asked, drawn or on the waitlist already stays as it is.
		if asRequest && !pu.pending {
			if pu.enrolment != "" && slices.Contains([]string{Requested, Waitlisted}, pu.state) {
				pu.res.Skipped = SkipEnrolled
				continue
			}
			pu.requested = true
		}
		pu.res.Warnings, pu.res.Overlap, pu.res.Pending, pu.res.Requested = warnings, overlap, pu.pending, pu.requested
		for _, r := range rules {
			if !r.GetMet() {
				pu.res.Rules = append(pu.res.Rules, r)
			}
		}
		pu.warned, pu.revive = len(warnings) > 0 && !pu.pending, pu.state == Rejected
		needReason = needReason || pu.warned
		if !pu.pending && !pu.requested {
			placed++
		}
		saved++
	}
	out.Enrolled = int32(saved)
	if preview {
		return errPreview
	}
	if needReason && reason == "" {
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
	if mode.quiet {
		return nil // the release tells whom it concerns
	}
	if len(told) > 0 {
		if err := a.tellRun(ctx, tx, p, now, l, told); err != nil {
			return err
		}
	}
	// The roster (draw seed, waitlist, coach names) is the office's: a teacher's page reads her own offering page.
	if p.Roles&authz.Office != 0 {
		out.Offering, err = a.roster(ctx, tx, p, now, l.id)
	}
	return err
}

// saveOne confirms one student's enrolment; a warning is kept as the exception with the reason of the run (override_*). An entry
// that waits (a class teacher's, with a warning she does not own) is saved PENDING with the reason of the run as her note.
func (a *AdminService) saveOne(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, l offeringLock, pu *pupil, reason string) error {
	why, state, note := "", "CONFIRMED", ""
	if pu.warned {
		why = reason
	}
	switch {
	case pu.pending:
		state, note = Pending, reason
	case pu.requested:
		state = Requested
	}
	warnings := append([]string{}, pu.res.Warnings...)
	var err error
	if pu.enrolment == "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO enrolments (plan_id, offering_id, status, warnings, entered_by, override_reason, override_by, override_at, student_note,
			                        created_at, updated_at, quiet)
			VALUES ($1::uuid, $2::uuid, $7, $3, $4::uuid, NULLIF($5, ''), CASE WHEN $5 <> '' THEN $4::uuid END,
			        CASE WHEN $5 <> '' THEN $6::timestamptz END, NULLIF($8, ''), $6, $6, $9)`, pu.plan, l.id, warnings, p.UserID, why, now, state, note, pu.quiet)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE enrolments SET status = $6, warnings = $2, trial = false, quiet = $8, student_note = NULLIF($7, ''), alternative_offering_id = NULL,
			       draw_position = NULL, draw_run_id = NULL, cancelled_at = NULL, cancel_reason = NULL, decided_by = NULL, decided_at = NULL,
			       decision_comment = NULL, entered_by = $3::uuid, override_reason = NULLIF($4, ''),
			       override_by = CASE WHEN $4 <> '' THEN $3::uuid END, override_at = CASE WHEN $4 <> '' THEN $5::timestamptz END,
			       updated_at = $5, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, pu.enrolment, warnings, p.UserID, why, now, state, note, pu.quiet)
	}
	if err != nil {
		return err
	}
	// Before: REJECTED for a revived entry, then the rules set aside (slice 2D.20): "REJECTED CLASH,WINDOW_CLOSED".
	before := ""
	if pu.revive {
		before = Rejected
	}
	if pu.warned {
		before = strings.TrimSpace(before + " " + strings.Join(warnings, ","))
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

// runRights is what the caller may do in a run: the school admin and a teacher of the offering own every warning and enrol any
// students; a class teacher enrols only students of her own class and a coach only her coachees of the day (also as a deputy,
// REQ-CUST-GOV-030), and each owns the warnings of her coachees only; PERMISSION_DENIED for the whole run when one student
// is neither (also a student who is not enrolled today), and for any other teacher.
type runRights struct{ owns bool }

func (a *AdminService) rightsOf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, offering string, ids []string) (runRights, error) {
	if err := teachesOffering(ctx, tx, p, offering); err == nil {
		return runRights{owns: true}, nil
	} else if status.Code(err) != codes.PermissionDenied {
		return runRights{}, err
	}
	if !p.Roles.Has(authz.RoleTeacher) {
		return runRights{}, status.Error(codes.PermissionDenied, "class")
	}
	mine, err := coacheeIDs(ctx, tx, now, p.UserID)
	if err != nil {
		return runRights{}, err
	}
	var outside int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::integer FROM unnest($1::uuid[]) AS ask(student_id)
		WHERE ask.student_id <> ALL($4::uuid[])
		  AND NOT EXISTS (SELECT 1 FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
		                  WHERE se.student_id = ask.student_id AND se.active_period @> $2::date AND c.class_teacher_user_id = $3::uuid)`,
		ids, catalog.Day(now).Format(time.DateOnly), p.UserID, mine).Scan(&outside); err != nil {
		return runRights{}, err
	}
	if outside > 0 {
		return runRights{}, status.Error(codes.PermissionDenied, "class")
	}
	return runRights{}, nil
}

// tellRun tells everyone concerned in the transaction of the run: each student's circle (herself, her guardians, her coach) a
// notice of her own, the offering's teachers one notice for the run that names everyone, never the actor; for an entry that waits
// also the teachers (who decide it with the coach), once for that student; and the live events.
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
	// The teachers' one notice of the run: who is enrolled, which entries wait for her decision, who asked for a place.
	var names, waiting, requested []string
	for _, pu := range told {
		if pu.requested {
			requested = append(requested, pu.res.Name)
		} else {
			names = append(names, pu.res.Name)
		}
		if pu.pending {
			waiting = append(waiting, pu.res.Name)
		}
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), pu.res.StudentId)
		if err != nil {
			return err
		}
		prm := notify.Params{Before: outcomeBehalf, After: l.title, Message: actor}
		switch {
		case pu.requested && pu.res.Overlap != nil:
			prm.Before, prm.Subject = outcomeBehalfRequestedClash, pu.res.Overlap.Title
		case pu.requested:
			prm.Before = outcomeBehalfRequested
		case pu.pending:
			prm.Before = outcomeBehalfPending
			// The deciders: the coach's deputy of the day too (slice 2D.19).
			coach, err := coachOf(ctx, tx, pu.res.StudentId, now)
			if err != nil {
				return err
			}
			deputy, err := deputyOf(ctx, tx, now, coach, pu.res.StudentId)
			if err != nil {
				return err
			}
			if deputy != "" && !slices.Contains(circle, deputy) {
				circle = append(circle, deputy)
			}
		case pu.res.Overlap != nil:
			prm.Before, prm.Subject = outcomeBehalfClash, pu.res.Overlap.Title
		}
		// A teacher of the offering has the one notice of the run, whatever else she is to the student.
		family, err := a.s.hearing(ctx, tx, now, pu.res.StudentId, l.id, without(circle, teachers))
		if err != nil {
			return err
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindStaffEnrolment, SubjectKind: notify.SubjectStudent, SubjectID: pu.res.StudentId, RelatedID: l.id, Params: prm}, family...); err != nil {
			return err
		}
		scopes := []string{events.ScopeOffice}
		if pu.pending {
			// The teachers' *Zu erledigen* grows live; they hear of the waiting entry in their one notice of the run.
			circle = append(slices.Clone(circle), teachers...)
		}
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
			Params: notify.Params{Before: strings.Join(names, ", "), After: l.title, Message: actor, Subject: strings.Join(waiting, ", ") + runSeparator + strings.Join(requested, ", ")}}, t); err != nil {
			return err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	return offeringChanged(ctx, tx, now, l.id, l.module, l.epoch, l.personal, l.version)
}

// overlapOf names the choice of the plan that holds a window of the offering in real time, or nil: an active enrolment, or a
// self module (with its own title).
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
		return &epochsv1.OverlapInfo{Title: busy[i].title, Weekday: int32(busy[i].weekday), StartsAt: busy[i].starts, EndsAt: busy[i].ends}, nil
	}
	return nil, nil
}
