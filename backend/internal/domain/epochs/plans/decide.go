package plans

import (
	"context"
	"errors"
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
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Deciding a pending enrolment (slice 2C.2; REQ-CUST-ACAD-008; UJ-16.S1, S7, S8, E1, E2, E3; DATA-MODEL §4,
// "Pending and decision"; PROFILES §3, "Decide a pending enrolment"): the teachers of the offering, the
// student's coach and the school admin accept or reject an enrolment that waits with a warning. The
// decision never blocks anyone else's rule: it only settles the enrolment (ADR-23).

// Rejected is the stored state of a rejected enrolment.
const Rejected = "REJECTED"

// The notices of a decision (subject the student; Params.Before the offering's title, Params.Message the
// comment, Params.After the place on the waitlist for KindEnrolmentWaitlisted).
const (
	KindEnrolmentAccepted   = "epochs.enrolment_accepted"
	KindEnrolmentWaitlisted = "epochs.enrolment_waitlisted"
	KindEnrolmentRejected   = "epochs.enrolment_rejected"
)

// yearEpochs lists the epochs of the school year of today.
func yearEpochs(ctx context.Context, db catalog.DB, now time.Time) ([]catalog.Epoch, error) {
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, status.Error(codes.NotFound, "epoch")
	}
	list, err := catalog.List(ctx, db, year.ID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, status.Error(codes.NotFound, "epoch")
	}
	return list, nil
}

// currentEpoch is the epoch of a teacher's week: the one named, else the first that has not ended, except
// that an epoch in its closing week yields to the next one while the next one's enrolment window is open
// (the teacher decides about its enrolments then), else the last of the school year.
func currentEpoch(ctx context.Context, db catalog.DB, now time.Time, id string) (catalog.Epoch, error) {
	if id != "" {
		return epochOf(ctx, db, now, id)
	}
	list, err := yearEpochs(ctx, db, now)
	if err != nil {
		return catalog.Epoch{}, err
	}
	today := catalog.Day(now)
	for i, e := range list {
		if e.Last.Before(today) {
			continue
		}
		if i+1 < len(list) && !today.Before(e.ClosingFirst) {
			if opens, closes := list[i+1].Window(); !now.Before(opens) && now.Before(closes) {
				return list[i+1], nil
			}
		}
		return e, nil
	}
	return list[len(list)-1], nil
}

// pendingEpochs are the epochs whose enrolments a decider sees: the one named, else every epoch that has
// not ended (an enrolment waits for its decision across the end of the previous epoch).
func pendingEpochs(ctx context.Context, db catalog.DB, now time.Time, id string) ([]catalog.Epoch, error) {
	if id != "" {
		e, err := epochOf(ctx, db, now, id)
		return []catalog.Epoch{e}, err
	}
	list, err := yearEpochs(ctx, db, now)
	if err != nil {
		return nil, err
	}
	var open []catalog.Epoch
	for _, e := range list {
		if !e.Last.Before(catalog.Day(now)) {
			open = append(open, e)
		}
	}
	if len(open) == 0 {
		open = list[len(list)-1:]
	}
	return open, nil
}

// pendingSQL reads enrolments of an epoch with what a decider needs. $1 the epochs, $2 the offering ("" for
// every), $3 the student ("" for every), $4 the enrolment ("" for every), $5 whether pending ones only,
// $6 the rows are not narrowed to the caller's (the school admin, or a read of every enrolment of an offering, slice
// 2D.12), $7 the caller's user, $8 today, $9 the school admin's role bit, $10 the caller is the school admin (she
// decides every enrolment: the can_decide of the item), $11 the students the caller acts as coach for today (coacheeIDs).
var pendingSQL = `
	SELECT en.enrolment_id::text, st.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''),
	       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = coalesce(se.coach_user_id, c.class_teacher_user_id)), ''),
	       o.offering_id::text, m.title || coalesce(' · ' || o.group_label, ''), m.code, o.module_id::text, o.epoch_id::text,
	       coalesce(o.weekday, 0), coalesce(to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), ''), coalesce(to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'), ''),
	       en.warnings, coalesce(en.student_note, ''), en.trial, en.status, coalesce(en.decision_comment, ''),
	       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = en.decided_by), ''),
	       CASE WHEN en.status = 'WAITLISTED' THEN (SELECT count(*) FROM enrolments w WHERE w.offering_id = en.offering_id
	            AND w.status = 'WAITLISTED' AND w.draw_position <= en.draw_position)::integer ELSE 0 END,
	       en.created_at, coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = en.entered_by), ''),
	       en.decided_at, coalesce((SELECT CASE WHEN u.roles & $9::integer <> 0 THEN 'admin'
	            WHEN ` + actsAsCoachSQL("coalesce(se.coach_user_id, c.class_teacher_user_id)", "u.user_id", "(en.decided_at AT TIME ZONE 'Europe/Zurich')::date") + ` THEN 'coach' ELSE 'teacher' END
	            FROM users u WHERE u.user_id = en.decided_by), ''),
	       ($10::boolean OR st.student_id = ANY($11::uuid[])
	        OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $7::uuid)),
	       ` + deputyForSQL("coalesce(se.coach_user_id, c.class_teacher_user_id)", "$7::uuid", "$8::date") + `
	FROM enrolments en
	JOIN epoch_plans pl ON pl.plan_id = en.plan_id
	JOIN students st ON st.student_id = pl.student_id
	JOIN module_offerings o ON o.offering_id = en.offering_id
	JOIN modules m ON m.module_id = o.module_id
	LEFT JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $8::date
	LEFT JOIN classes c ON c.class_id = se.class_id
	LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
	LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
	WHERE o.epoch_id = ANY($1::uuid[]) AND o.status = 'RELEASED'
	  AND ($2 = '' OR o.offering_id = $2::uuid) AND ($3 = '' OR st.student_id = $3::uuid) AND ($4 = '' OR en.enrolment_id = $4::uuid)
	  AND ($5 AND en.status = 'PENDING' OR NOT $5)
	  AND ($6 OR st.student_id = ANY($11::uuid[])
	       OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $7::uuid))
	ORDER BY en.created_at, en.enrolment_id`

// pendingItems lists the enrolments the caller may decide (or see decided) of an epoch.
func pendingItems(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, epochs []catalog.Epoch,
	offering, student, enrolment string, pendingOnly, readAll bool) ([]*epochsv1.PendingEnrolment, error) {
	today := catalog.Day(now)
	ids := make([]string, len(epochs))
	epochOfID := map[string]catalog.Epoch{}
	for i, e := range epochs {
		ids[i], epochOfID[e.ID] = e.ID, e
	}
	coachees, err := coacheeIDs(ctx, db, now, p.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, pendingSQL, ids, offering, student, enrolment, pendingOnly, readAll || p.Roles.Has(authz.RoleSchoolAdmin), p.UserID,
		today.Format(time.DateOnly), int32(authz.RoleSchoolAdmin), p.Roles.Has(authz.RoleSchoolAdmin), coachees)
	if err != nil {
		return nil, err
	}
	type ref struct{ module, epoch string }
	refs := map[string]ref{}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.PendingEnrolment, error) {
		var it epochsv1.PendingEnrolment
		var module, epoch, st string
		var created time.Time
		var decidedAt *time.Time
		if err := r.Scan(&it.EnrolmentId, &it.StudentId, &it.StudentName, &it.ClassName, &it.CoachName, &it.OfferingId, &it.OfferingTitle,
			&it.ModuleCode, &module, &epoch, &it.Weekday, &it.StartsAt, &it.EndsAt, &it.Warnings, &it.StudentNote, &it.Trial, &st,
			&it.DecisionComment, &it.DecidedByName, &it.WaitlistPosition, &created, &it.EnteredByName, &decidedAt, &it.DecidedByRole, &it.CanDecide, &it.DeputyFor); err != nil {
			return nil, err
		}
		day := catalog.Day(created)
		it.WaitingSince = &commonv1.LocalDate{Year: int32(day.Year()), Month: int32(day.Month()), Day: int32(day.Day())}
		if decidedAt != nil {
			on := catalog.Day(*decidedAt)
			it.DecidedOn = &commonv1.LocalDate{Year: int32(on.Year()), Month: int32(on.Month()), Day: int32(on.Day())}
		}
		it.Status = enrolmentStatuses[st]
		refs[it.EnrolmentId] = ref{module, epoch}
		return &it, nil
	})
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Rules, err = rulesFor(ctx, db, it.StudentId, refs[it.EnrolmentId].module, epochOfID[refs[it.EnrolmentId].epoch], today); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// ListPendingEnrolments lists the enrolments waiting for the caller's decision.
func (s *Service) ListPendingEnrolments(ctx context.Context, req *epochsv1.ListPendingEnrolmentsRequest) (*epochsv1.ListPendingEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range []string{req.GetOfferingId(), req.GetStudentId()} {
		if id != "" && !isUUID(id) {
			return nil, status.Error(codes.InvalidArgument, "id")
		}
	}
	now := s.clock.Now()
	epochs, err := pendingEpochs(ctx, s.pool, now, req.GetEpochId())
	if err != nil {
		return nil, s.done("finding the epochs", err)
	}
	if req.GetOfferingId() != "" {
		if err := teachesOffering(ctx, s.pool, p, req.GetOfferingId()); err != nil {
			return nil, s.done("checking the offering", err)
		}
	}
	if req.GetStudentId() != "" {
		if err := seesStudent(ctx, s.pool, p, now, req.GetStudentId()); err != nil {
			return nil, s.done("checking the student", err)
		}
	}
	items, err := pendingItems(ctx, s.pool, p, now, epochs, req.GetOfferingId(), req.GetStudentId(), "", true, false)
	if err != nil {
		return nil, s.done("listing the pending enrolments", err)
	}
	return &epochsv1.ListPendingEnrolmentsResponse{Items: items}, nil
}

// teachesOffering is nil when the caller teaches the offering or is the school admin, PERMISSION_DENIED
// otherwise (an offering that does not exist too).
func teachesOffering(ctx context.Context, db catalog.DB, p session.Principal, offering string) error {
	var ok bool
	err := db.QueryRow(ctx, `SELECT $2 OR EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $3::uuid)`,
		offering, p.Roles.Has(authz.RoleSchoolAdmin), p.UserID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return status.Error(codes.PermissionDenied, "offering")
	}
	return nil
}

// coachesStudent is nil when the caller is the student's coach or the school admin.
func coachesStudent(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, student string) error {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil
	}
	ok, err := asCoach(ctx, db, now, student, p.UserID)
	if err != nil {
		return err
	}
	if !ok {
		return status.Error(codes.PermissionDenied, "student")
	}
	return nil
}

// seesStudent is nil when the caller coaches the student, is the school admin or teaches an offering the student
// has an enrolment in: the rows the unfiltered list shows her.
func seesStudent(ctx context.Context, db catalog.DB, p session.Principal, now time.Time, student string) error {
	err := coachesStudent(ctx, db, p, now, student)
	if status.Code(err) != codes.PermissionDenied {
		return err
	}
	var ok bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offering_teachers t ON t.offering_id = en.offering_id
		WHERE pl.student_id = $1::uuid AND t.user_id = $2::uuid)`, student, p.UserID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return err
	}
	return nil
}

// DecideEnrolment accepts or rejects a PENDING enrolment.
func (s *Service) DecideEnrolment(ctx context.Context, req *epochsv1.DecideEnrolmentRequest) (*epochsv1.DecideEnrolmentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetEnrolmentId()) {
		return nil, status.Error(codes.InvalidArgument, "enrolment_id")
	}
	comment := strings.TrimSpace(req.GetComment())
	if utf8.RuneCountInString(comment) > MaxReason || (!req.GetAccept() && comment == "") {
		return nil, status.Error(codes.InvalidArgument, "comment")
	}
	out := &epochsv1.DecideEnrolmentResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "DecideEnrolment", out, func(tx pgx.Tx, now time.Time) error {
		var planID, student, offeringID, moduleID, epochID, state string
		var trial bool
		var max int
		// The decider is checked on an unlocked read (the plan, offering and student of an enrolment never
		// change), so nobody without the right can hold the student's locks by knowing an enrolment ID.
		err := tx.QueryRow(ctx, `
			SELECT pl.plan_id::text, pl.student_id::text, o.offering_id::text, o.module_id::text, o.epoch_id::text, en.status, en.trial,
			       coalesce(o.max_participants, 0)
			FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id
			WHERE en.enrolment_id = $1::uuid`, req.GetEnrolmentId()).
			Scan(&planID, &student, &offeringID, &moduleID, &epochID, &state, &trial, &max)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "enrolment")
		}
		if err != nil {
			return err
		}
		allowed := p.Roles.Has(authz.RoleSchoolAdmin)
		if !allowed {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)`,
				offeringID, p.UserID).Scan(&allowed); err != nil {
				return err
			}
		}
		if !allowed {
			if allowed, err = asCoach(ctx, tx, now, student, p.UserID); err != nil {
				return err
			}
		}
		if !allowed {
			// Every teacher reads a personal offering (question 11, slice 2D.9), so a teacher who is neither its
			// teacher nor the student's coach is refused like for any offering.
			return status.Error(codes.PermissionDenied, "enrolment")
		}
		// Earlier years are read-only (REQ-CUST-ACAD-040).
		if e, err := epochByID(ctx, tx, now, epochID); err != nil {
			return err
		} else if err := currentYearOnly(ctx, tx, now, e); err != nil {
			return err
		}
		// A rejection inside a whole-year series ends this epoch and every later one (below), so the series' locks come first (lock.go).
		seriesID, whole, err := seriesFlag(ctx, tx, offeringID)
		if err != nil {
			return err
		}
		// An accepted enrolment of a series with a maximum takes the series' places and moves its other waiting enrolments up with it
		// (slice 2D.24), so its locks come first as well.
		limited := whole && req.GetAccept() && max > 0
		whole = whole && !req.GetAccept()
		if whole || limited {
			if err := lockSeries(ctx, tx, student, seriesID); err != nil {
				return err
			}
		}
		// Then the locks (lock.go) and the state under them.
		if err := lockForEnrolment(ctx, tx, req.GetEnrolmentId(), student); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT en.status, en.trial, coalesce(o.max_participants, 0)
			FROM enrolments en JOIN module_offerings o ON o.offering_id = en.offering_id
			WHERE en.enrolment_id = $1::uuid FOR UPDATE OF en`, req.GetEnrolmentId()).Scan(&state, &trial, &max)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "enrolment")
		}
		if err != nil {
			return err
		}
		if state != Pending {
			return status.Error(codes.FailedPrecondition, "not_pending")
		}
		if whole {
			if err := s.endLaterInSeries(ctx, tx, now, p, student, seriesID, req.GetEnrolmentId(), comment); err != nil {
				return err
			}
		}
		next, position := Rejected, 0
		if req.GetAccept() {
			switch {
			case trial || max == 0:
				next = Confirmed
			default:
				if next, position, err = afterDraw(ctx, tx, offeringID, student, max, now); err != nil {
					return err
				}
			}
		}
		// The acceptance covers what stands against the enrolment now, and nothing that comes later (causes.go).
		var covers []string
		if req.GetAccept() {
			if covers, err = acceptedNow(ctx, tx, now, student, planID, req.GetEnrolmentId()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET status = $2, draw_position = NULLIF($3, 0), decided_by = $4::uuid, decided_at = $5, accepted_causes = $7,
			       decision_comment = NULLIF($6, ''), updated_at = $5, row_version = row_version + 1
			WHERE enrolment_id = $1::uuid`, req.GetEnrolmentId(), next, position, p.UserID, now, comment, covers); err != nil {
			return err
		}
		if err := touch(ctx, tx, now, offeringID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE epoch_plans SET updated_at = $2, row_version = row_version + 1 WHERE plan_id = $1::uuid`, planID, now); err != nil {
			return err
		}
		var title string
		if err := tx.QueryRow(ctx, `SELECT m.title || coalesce(' · ' || o.group_label, '') FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
			WHERE o.offering_id = $1::uuid`, offeringID).Scan(&title); err != nil {
			return err
		}
		action := audit.EnrolmentAccepted
		if next == Rejected {
			action = audit.EnrolmentRejected
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: action,
			SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offeringID, Field: "offering", After: title, Reason: comment}); err != nil {
			return err
		}
		if err := s.tellDecision(ctx, tx, p, now, student, offeringID, next, title, comment); err != nil {
			return err
		}
		if limited {
			if err := s.promoteSeries(ctx, tx, now, p.UserID, seriesID); err != nil {
				return err
			}
		}
		e, err := epochOf(ctx, tx, now, epochID)
		if err != nil {
			return err
		}
		items, err := pendingItems(ctx, tx, p, now, []catalog.Epoch{e}, "", "", req.GetEnrolmentId(), false, false)
		if err != nil {
			return err
		}
		if len(items) != 1 {
			return errors.New("plans: the decided enrolment is not listed")
		}
		out.Decided = items[0]
		return nil
	})
	if err != nil {
		return nil, s.done("deciding an enrolment", err)
	}
	return out, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// tellDecision tells the student, her guardians and, when someone else decided, her coach (the circle, never
// the actor) of the decision, and sends the live event to them, the offering's teachers and the office.
func (s *Service) tellDecision(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offeringID, state, title, comment string) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	kind := KindEnrolmentAccepted
	switch state {
	case Rejected:
		kind = KindEnrolmentRejected
	case Waitlisted:
		kind = KindEnrolmentWaitlisted
	}
	to, err := s.hearing(ctx, tx, now, student, offeringID, circle)
	if err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offeringID,
		Params: notify.Params{Before: title, Message: comment}}, to...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, offeringID)
	if err != nil {
		return err
	}
	teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range append(circle, teachers...) {
		if sc := events.UserScope(u); !contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return planChanged(ctx, tx, now, scopes, student)
}

// DecisionRenderers are the texts of the three notices of a decision in the notification list: about a
// student, listed only while the reader may see her. The student and her guardians read the first name.
func DecisionRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicEnrolmentDecision, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			// The coach (or the office) reads it on the coach screen, the family on the plan.
			if !v.Student.Sight.Own && !v.Student.Sight.Guardian {
				t.Link = "/coachees?student=" + v.Student.ID
			}
			name := v.Student.Name()
			if v.Student.Sight.Own || v.Student.Sight.Guardian {
				name = v.Student.FirstName
			}
			note := ""
			if v.Params.Message != "" {
				note = " «" + v.Params.Message + "»"
			}
			t.What = i18n.T(l, key, map[string]string{"student": name, "module": v.Params.Before, "note": note})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindEnrolmentAccepted:   text(i18n.NoticeEnrolmentAccepted),
		KindEnrolmentWaitlisted: text(i18n.NoticeEnrolmentWaitlisted),
		KindEnrolmentRejected:   text(i18n.NoticeEnrolmentRejected),
	}
}

// endLaterInSeries ends the later held epochs of a whole-year series when the PENDING enrolment of one epoch is rejected, as
// RemoveFromSeries does (the rejection comment is the reason, the same audit rows and notices), so the year is never split. The rejected
// enrolment itself stays REJECTED, so a new enrolment is refused, and the earlier epochs stay (REQ-CUST-ACAD-047; ADR-27).
func (s *Service) endLaterInSeries(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, seriesID, enrolment, comment string) error {
	held, _, err := seriesHeld(ctx, tx, now, student, seriesID, true)
	if err != nil {
		return err
	}
	from := int32(0)
	for _, h := range held {
		if h.enrolment == enrolment {
			from = h.number
		}
	}
	var ending []heldInSeries
	for _, h := range held {
		if h.enrolment != enrolment && h.number > from && !h.ended {
			ending = append(ending, h)
		}
	}
	if len(ending) == 0 {
		return nil
	}
	return s.endSeries(ctx, tx, now, p, student, ending, comment, false)
}
