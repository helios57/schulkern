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
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Series (*Reihe*) and the whole-year series (*Nur für alle Epochen*; slices 2D.22 and 2D.23; REQ-CUST-ACAD-046, -047; UJ-15.S41, S42,
// E30, UJ-16.S38, E31; ADR-27): an enrolment in a series is one enrolment per epoch, each under the rules of its epoch. In a whole-year
// series it covers every offering whose epoch has not ended, and only the student's coach, the offering's teachers and the school
// admin end it, from an epoch on and with a reason (RemoveFromSeries): the family's Withdraw is a hard stop, like the confirmed plan.

// KindSeriesRemoved tells that staff removed a student from a whole-year series from an epoch on (slice 2D.23): subject the student,
// related the first offering that ended, Params.Before the number of the first epoch, After the title, Subject the reason, Message
// the name of the person who did it.
const KindSeriesRemoved = "epochs.series_removed"

// ReasonSeriesWholeYear is the answer of a change of one epoch of a whole-year series: the way forward is RemoveFromSeries.
const ReasonSeriesWholeYear = "series_whole_year"

// errWholeYear tells Enrol that its offering is in a whole-year series: the pick covers the whole series.
var errWholeYear = errors.New("plans: offering of a whole-year series")

func seriesWholeYear() error { return status.Error(codes.FailedPrecondition, ReasonSeriesWholeYear) }

// seriesFlag is the series of an offering and whether it is *Nur für alle Epochen*; "" and false for an offering in none.
func seriesFlag(ctx context.Context, db querier, offeringID string) (seriesID string, whole bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce(o.series_id::text, ''), coalesce(s.whole_year, false)
		FROM module_offerings o LEFT JOIN offering_series s ON s.series_id = o.series_id WHERE o.offering_id = $1::uuid`, offeringID).Scan(&seriesID, &whole)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return seriesID, whole, err
}

// refuseWholeYear answers series_whole_year when any of the offerings is in a whole-year series (a change of one epoch only).
func refuseWholeYear(ctx context.Context, db querier, offeringIDs ...string) error {
	var whole bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM module_offerings o JOIN offering_series s ON s.series_id = o.series_id
		               WHERE o.offering_id = ANY($1::uuid[]) AND s.whole_year)`, offeringIDs).Scan(&whole); err != nil {
		return err
	}
	if whole {
		return seriesWholeYear()
	}
	return nil
}

// enrolIn is the body of Enrol in the transaction of its command: an offering of a whole-year series enrols in the whole series.
func (s *Service) enrolIn(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *epochsv1.EnrolRequest, out *epochsv1.EnrolResponse) error {
	err := s.enrolOne(ctx, tx, now, p, req, out, nil, nil)
	if !errors.Is(err, errWholeYear) {
		return err
	}
	// What a series enrolment cannot carry: a trial, a replaced pick and an alternative are choices of one epoch.
	if req.GetTrial() || req.GetReplaceEnrolmentId() != "" || req.GetAlternativeOfferingId() != "" {
		return status.Error(codes.InvalidArgument, ReasonSeriesWholeYear)
	}
	seriesID, _, err := seriesFlag(ctx, tx, req.GetOfferingId())
	if err != nil {
		return err
	}
	picks, err := s.enrolPicks(ctx, tx, now, p, req.GetStudentId(), seriesID, 1, true)
	if err != nil {
		return err
	}
	var first *epochsv1.EnrolResponse
	for _, m := range picks {
		one := &epochsv1.EnrolResponse{}
		if err := s.enrolOne(ctx, tx, now, p, &epochsv1.EnrolRequest{StudentId: req.GetStudentId(), OfferingId: m.offering, StudentNote: req.GetStudentNote()}, one, ptr(true), nil); err != nil {
			return err
		}
		if first == nil || m.offering == req.GetOfferingId() {
			first = one
		}
	}
	out.Plan, out.Enrolment = first.GetPlan(), first.GetEnrolment()
	return nil
}

func ptr[T any](v T) *T { return &v }

// seriesPick is an offering of a series action.
type seriesPick struct {
	offering, epoch string
	number          int32
}

// enrolPicks lists the offerings of the series the student enrols in: those she sees from the epoch on; of a whole-year series every
// one whose epoch has not ended, whatever the epoch it starts from. A plan the coach confirmed refuses the whole action for the
// student and her guardians before any other answer, whichever epoch it is (the plans are locked in the order of the epochs).
func (s *Service) enrolPicks(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, studentID, seriesID string, from int32, whole bool) ([]seriesPick, error) {
	student, staff, err := actorOf(ctx, tx, now, p, studentID)
	if err != nil {
		return nil, err
	}
	day := catalog.Day(now).Format(time.DateOnly)
	rows, err := tx.Query(ctx, `
		SELECT o.offering_id::text, o.epoch_id::text, e.number::integer
		FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.series_id = $1::uuid AND o.status = 'RELEASED' AND ($5 OR e.number >= $4)
		  AND (NOT $5 OR upper(e.active_period) > $3::date)
		  AND (o.personal_for_student_id IS NULL OR o.personal_for_student_id = $2::uuid)
		  AND student_sees_offering($2::uuid, o.offering_id, $3::date)
		ORDER BY e.number`, seriesID, student, day, from, whole)
	if err != nil {
		return nil, err
	}
	picks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m seriesPick, err error) {
		err = r.Scan(&m.offering, &m.epoch, &m.number)
		return m, err
	})
	if err != nil {
		return nil, err
	}
	if len(picks) == 0 {
		return nil, status.Error(codes.InvalidArgument, "from_epoch_number")
	}
	if !staff {
		for _, m := range picks {
			if err := notBound(ctx, tx, `SELECT state FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid FOR UPDATE`, student, m.epoch); err != nil {
				return nil, err
			}
		}
	}
	return picks, nil
}

// EnrolSeries enrols the student in the offerings of the series of an offering from an epoch on (slice 2D.22; REQ-CUST-ACAD-046;
// UJ-15.S41; ADR-27): one Enrol per epoch in the order of the epochs, each under the rules of its own epoch, in one
// transaction, so one refusal ends the whole action. A plan the coach confirmed refuses it for the student and her guardians
// before anything else, whichever of the epochs it is. In a whole-year series (slice 2D.23) it enrols in every offering whose epoch
// has not ended, whatever the epoch it starts from.
func (s *Service) EnrolSeries(ctx context.Context, req *epochsv1.EnrolSeriesRequest) (*epochsv1.EnrolSeriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	if req.GetFromEpochNumber() < 1 {
		return nil, status.Error(codes.InvalidArgument, "from_epoch_number")
	}
	out := &epochsv1.EnrolSeriesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "EnrolSeries", out, func(tx pgx.Tx, now time.Time) error {
		student, _, err := actorOf(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		day := catalog.Day(now).Format(time.DateOnly)
		var seriesID string
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(series_id::text, '') FROM module_offerings WHERE offering_id = $1::uuid AND status = 'RELEASED'
			  AND (personal_for_student_id IS NULL OR personal_for_student_id = $2::uuid)
			  AND student_sees_offering($2::uuid, offering_id, $3::date)`, req.GetOfferingId(), student, day).Scan(&seriesID); errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "offering")
		} else if err != nil {
			return err
		}
		if seriesID == "" {
			return status.Error(codes.InvalidArgument, "series")
		}
		_, whole, err := seriesFlag(ctx, tx, req.GetOfferingId())
		if err != nil {
			return err
		}
		picks, err := s.enrolPicks(ctx, tx, now, p, req.GetStudentId(), seriesID, req.GetFromEpochNumber(), whole)
		if err != nil {
			return err
		}
		for _, m := range picks {
			one := &epochsv1.EnrolResponse{}
			if err := s.enrolOne(ctx, tx, now, p, &epochsv1.EnrolRequest{StudentId: req.GetStudentId(), OfferingId: m.offering}, one, &whole, nil); err != nil {
				return err
			}
			out.Enrolments = append(out.Enrolments, one.Enrolment)
			out.EpochNumbers = append(out.EpochNumbers, m.number)
		}
		return nil
	})
	if err != nil {
		return nil, s.done("enrolling in a series", err)
	}
	return out, nil
}

// removable tells whether the caller may end the student's enrolments in the offerings: the school admin, the student's coach of the
// day (also her deputy) and a teacher of every one of the offerings (of at least one when any is set: who may read the series).
func removable(ctx context.Context, db querier, now time.Time, p session.Principal, student string, offerings []string, any bool) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	if !p.Roles.Has(authz.RoleTeacher) {
		return false, nil
	}
	if ok, err := asCoach(ctx, db, now, student, p.UserID); err != nil || ok {
		return ok, err
	}
	if len(offerings) == 0 {
		return false, nil
	}
	var ok bool
	err := db.QueryRow(ctx, `
		SELECT CASE WHEN $3 THEN EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = ANY($1::uuid[]) AND t.user_id = $2::uuid)
		       ELSE NOT EXISTS (SELECT 1 FROM unnest($1::uuid[]) o(id) WHERE NOT EXISTS (
		       SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.id AND t.user_id = $2::uuid)) END`, offerings, p.UserID, any).Scan(&ok)
	return ok, err
}

// held is an active enrolment of the student in an offering of a series.
type heldInSeries struct {
	enrolment, offering, state string
	number                     int32
	started, ended             bool
}

// seriesHeld reads the active enrolments of the student in the offerings of the series, by epoch, and the first epoch of the series
// that has not ended (0 for none). lock takes the enrolment rows.
func seriesHeld(ctx context.Context, tx querier, now time.Time, student, seriesID string, lock bool) (held []heldInSeries, firstOpen int32, err error) {
	day := catalog.Day(now).Format(time.DateOnly)
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(min(e.number) FILTER (WHERE upper(e.active_period) > $2::date), 0)::integer
		FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id WHERE o.series_id = $1::uuid`, seriesID, day).Scan(&firstOpen); err != nil {
		return nil, 0, err
	}
	sql := `
		SELECT en.enrolment_id::text, en.offering_id::text, en.status, e.number::integer, lower(e.active_period) <= $3::date, upper(e.active_period) <= $3::date
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN epochs e ON e.epoch_id = o.epoch_id
		WHERE o.series_id = $1::uuid AND pl.student_id = $2::uuid AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
		ORDER BY e.number`
	if lock {
		sql += ` FOR UPDATE OF en`
	}
	rows, err := tx.Query(ctx, sql, seriesID, student, day)
	if err != nil {
		return nil, 0, err
	}
	held, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (h heldInSeries, err error) {
		err = r.Scan(&h.enrolment, &h.offering, &h.state, &h.number, &h.started, &h.ended)
		return h, err
	})
	return held, firstOpen, err
}

// seriesOwner reads the whole-year series of an offering for RemoveFromSeries and GetSeriesEnrolments, with the student's enrolments in
// it, and checks the caller: NOT_FOUND "offering", INVALID_ARGUMENT "series", PERMISSION_DENIED "not_owner".
func (s *Service) seriesOwner(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student, offeringID string, lock bool) (seriesID string, held []heldInSeries, firstOpen int32, err error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid)`, offeringID).Scan(&exists); err != nil {
		return "", nil, 0, err
	}
	if !exists {
		return "", nil, 0, status.Error(codes.NotFound, "offering")
	}
	var whole bool
	if seriesID, whole, err = seriesFlag(ctx, tx, offeringID); err != nil {
		return "", nil, 0, err
	}
	if !whole {
		return "", nil, 0, status.Error(codes.InvalidArgument, "series")
	}
	if lock {
		if err := lockSeries(ctx, tx, student, seriesID); err != nil {
			return "", nil, 0, err
		}
	}
	if held, firstOpen, err = seriesHeld(ctx, tx, now, student, seriesID, lock); err != nil {
		return "", nil, 0, err
	}
	ids := make([]string, len(held))
	for i, h := range held {
		ids[i] = h.offering
	}
	if ok, err := removable(ctx, tx, now, p, student, ids, true); err != nil {
		return "", nil, 0, err
	} else if !ok {
		return "", nil, 0, status.Error(codes.PermissionDenied, "not_owner")
	}
	return seriesID, held, firstOpen, nil
}

// lockSeries takes the locks of a series command in the order of lock.go: the plans of the student in the order of the epochs, then
// the offerings of the series.
func lockSeries(ctx context.Context, tx pgx.Tx, student, seriesID string) error {
	if _, err := tx.Exec(ctx, `
		SELECT 1 FROM epoch_plans pl JOIN epochs e ON e.epoch_id = pl.epoch_id
		WHERE pl.student_id = $2::uuid AND pl.epoch_id IN (SELECT epoch_id FROM module_offerings WHERE series_id = $1::uuid)
		ORDER BY e.number FOR UPDATE OF pl`, seriesID, student); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT offering_id::text FROM module_offerings WHERE series_id = $1::uuid`, seriesID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	return lockOfferings(ctx, tx, ids...)
}

// endSeries ends the held enrolments from an epoch on (REMOVED before the epoch started, WITHDRAWN in the running one: removalCause), one audit row
// each with the reason, and tells the circle and the teachers once each.
func (s *Service) endSeries(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, ending []heldInSeries, reason string, only bool) error {
	offerings := make([]string, len(ending))
	for i, h := range ending {
		offerings[i] = h.offering
	}
	for _, h := range ending {
		title, err := titleOf(ctx, tx, h.offering)
		if err != nil {
			return err
		}
		cause, err := removalCause(ctx, tx, h.enrolment, h.state == Confirmed, h.started)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE enrolments SET status = 'CANCELLED', cancelled_at = $2, cancel_reason = $3, draw_position = NULL, alternative_offering_id = NULL,
			       updated_at = $2, row_version = row_version + 1 WHERE enrolment_id = $1::uuid`, h.enrolment, now, cause); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.RemovedOnBehalf,
			SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: h.offering, Field: "offering", Before: title, Reason: reason}); err != nil {
			return err
		}
	}
	if err := s.touched(ctx, tx, now, student, offerings...); err != nil {
		return err
	}
	if err := s.tellSeriesRemoved(ctx, tx, p, now, student, ending, reason, only); err != nil {
		return err
	}
	// A removal of the last open module completes the completions of its epoch (slice 2F.10).
	for _, h := range ending {
		var plan string
		if err := tx.QueryRow(ctx, `SELECT plan_id::text FROM enrolments WHERE enrolment_id = $1::uuid`, h.enrolment).Scan(&plan); err != nil {
			return err
		}
		if err := evaluation.SettleAlone(ctx, tx, p.UserID, now, plan); err != nil {
			return err
		}
	}
	// The places it freed move the series' waitlist up when every offering whose epoch has not ended has a free place (slice 2D.24).
	return s.promoteBy(ctx, tx, now, p.UserID, offerings[0])
}

// RemoveFromSeries ends the student's enrolments in a whole-year series from an epoch on (slice 2D.23; REQ-CUST-ACAD-047;
// UJ-16.S38, E31; ADR-27, a hard stop only for the family): the enrolment of an epoch that has not started is REMOVED, the one of
// the running epoch WITHDRAWN when she held the place, else REMOVED too (removalCause), the earlier epochs stay and the plan keeps its state. With only_this_epoch (*Für diese Epoche abmelden*,
// slice 2D.24) the epoch alone ends and the later epochs stay too.
func (s *Service) RemoveFromSeries(ctx context.Context, req *epochsv1.RemoveFromSeriesRequest) (*epochsv1.RemoveFromSeriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetReason())
	switch {
	case !isUUID(req.GetOfferingId()):
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	case !isUUID(req.GetStudentId()):
		return nil, status.Error(codes.InvalidArgument, "student_id")
	case req.GetFromEpochNumber() < 1:
		return nil, status.Error(codes.InvalidArgument, "from_epoch_number")
	case reason == "" || utf8.RuneCountInString(reason) > MaxReason:
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	out := &epochsv1.RemoveFromSeriesResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "RemoveFromSeries", out, func(tx pgx.Tx, now time.Time) error {
		student := req.GetStudentId()
		_, held, firstOpen, err := s.seriesOwner(ctx, tx, now, p, student, req.GetOfferingId(), true)
		if err != nil {
			return err
		}
		if req.GetFromEpochNumber() < firstOpen || firstOpen == 0 {
			return status.Error(codes.InvalidArgument, "period")
		}
		var ending []heldInSeries
		for _, h := range held {
			if h.number == req.GetFromEpochNumber() || (h.number > req.GetFromEpochNumber() && !req.GetOnlyThisEpoch()) {
				ending = append(ending, h)
			}
		}
		if len(ending) == 0 {
			return status.Error(codes.NotFound, "enrolment")
		}
		// A teacher ends only what she teaches (the coach and the school admin the whole series).
		offerings := make([]string, len(ending))
		for i, h := range ending {
			offerings[i] = h.offering
			out.EpochNumbers = append(out.EpochNumbers, h.number)
		}
		if ok, err := removable(ctx, tx, now, p, student, offerings, false); err != nil {
			return err
		} else if !ok {
			return status.Error(codes.PermissionDenied, "not_owner")
		}
		// A teacher of the offerings who is not the student's coach ends only epochs whose plan the coach has not confirmed
		// (slice 2F.8; PROFILES §3): the plans are locked by seriesOwner.
		if owner, err := ownsRemoval(ctx, tx, now, p, student); err != nil {
			return err
		} else if !owner {
			ids := make([]string, len(ending))
			for i, h := range ending {
				ids[i] = h.enrolment
			}
			var confirmed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
				WHERE en.enrolment_id = ANY($1::uuid[]) AND pl.state = 'CONFIRMED')`, ids).Scan(&confirmed); err != nil {
				return err
			}
			if confirmed {
				return status.Error(codes.PermissionDenied, ReasonPlanConfirmed)
			}
		}
		return s.endSeries(ctx, tx, now, p, student, ending, reason, req.GetOnlyThisEpoch())
	})
	if err != nil {
		return nil, s.done("removing from a series", err)
	}
	return out, nil
}

// tellSeriesRemoved tells the student's circle (herself, her guardians with custody or academic view and not information only, her
// coach) and the teachers of the offerings that ended once each, never the person who did it, and sends the live event of the
// plan to them and the office (PROFILES §3).
func (s *Service) tellSeriesRemoved(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student string, ending []heldInSeries, reason string, only bool) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	everyone := slices.Clone(circle)
	for _, h := range ending {
		teachers, err := teachersOf(ctx, tx, h.offering)
		if err != nil {
			return err
		}
		for _, t := range teachers {
			if !slices.Contains(everyone, t) {
				everyone = append(everyone, t)
			}
		}
	}
	title, err := titleOf(ctx, tx, ending[0].offering)
	if err != nil {
		return err
	}
	var actor string
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&actor); err != nil {
		return err
	}
	kind := KindSeriesRemoved
	if only {
		kind = KindSeriesEpochRemoved
	}
	to, err := s.hearing(ctx, tx, now, student, ending[0].offering, everyone)
	if err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: ending[0].offering,
		Params: notify.Params{Before: fmt.Sprint(ending[0].number), After: title, Subject: reason, Message: actor}}, to...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	// The caller's own open pages follow too (a deputy is not in the circle).
	scopes := []string{events.ScopeOffice, events.UserScope(p.UserID)}
	for _, u := range everyone {
		if sc := events.UserScope(u); !contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return planChanged(ctx, tx, now, scopes, student)
}

// GetSeriesEnrolments lists what the student holds in the whole-year series of an offering, for the panel of RemoveFromSeries.
func (s *Service) GetSeriesEnrolments(ctx context.Context, req *epochsv1.GetSeriesEnrolmentsRequest) (*epochsv1.GetSeriesEnrolmentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetOfferingId()) {
		return nil, status.Error(codes.InvalidArgument, "offering_id")
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	out := &epochsv1.GetSeriesEnrolmentsResponse{}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		now := s.clock.Now()
		_, held, _, err := s.seriesOwner(ctx, tx, now, p, req.GetStudentId(), req.GetOfferingId(), false)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT m.title FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`,
			req.GetOfferingId()).Scan(&out.Title); err != nil {
			return err
		}
		for _, h := range held {
			out.Enrolments = append(out.Enrolments, &epochsv1.SeriesEnrolment{EpochNumber: h.number, OfferingId: h.offering,
				Status: enrolmentStatuses[h.state], Started: h.started, Ended: h.ended})
		}
		return nil
	})
	if err != nil {
		return nil, s.done("reading a series", err)
	}
	return out, nil
}

// wholeYearFirst answers series_whole_year for an enrolment of a whole-year series to everyone who may read the student's plan, also a
// guardian of a student with her own login, who may not change it: the answer shows the way forward and reveals nothing she cannot read.
func wholeYearFirst(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, requested, enrolment string) error {
	if !isUUID(requested) {
		return nil
	}
	student, _, _, err := studentFor(ctx, tx, now, p, requested)
	if err != nil {
		return nil // the usual answers come from the call itself
	}
	var whole bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		               JOIN module_offerings o ON o.offering_id = en.offering_id JOIN offering_series s ON s.series_id = o.series_id
		               WHERE en.enrolment_id = $1::uuid AND pl.student_id = $2::uuid AND en.status <> 'CANCELLED' AND s.whole_year)`,
		enrolment, student).Scan(&whole); err != nil {
		return err
	}
	if whole {
		return seriesWholeYear()
	}
	return nil
}
