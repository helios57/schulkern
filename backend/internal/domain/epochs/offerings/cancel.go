package offerings

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Cancelling an offering (slice 2A.6; with enrolments slice 2D.3, UJ-17.S40, E18; DATA-MODEL §4, "Cancelling an
// offering"; PROFILES §3, "Offering cancelled"): its enrolments end (OFFERING_CANCELLED) and the window is free
// again in those plans; the families of the enrolled students, their coaches and its teachers are told once each.
// Cancelling an offering that holds enrolments is the school admin's; after its epoch started that is the soft rule
// EPOCH_STARTED (ADR-23).

// WarningEpochStarted is the soft rule of a cancel of an offering with enrolments once its epoch has started.
const WarningEpochStarted = "EPOCH_STARTED"

// CancelOffering cancels a released offering.
func (s *Service) CancelOffering(ctx context.Context, req *epochsv1.CancelOfferingRequest) (*epochsv1.CancelOfferingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	message := strings.TrimSpace(req.GetMessage())
	switch {
	case utf8.RuneCountInString(reason) > MaxReason:
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	case utf8.RuneCountInString(message) > MaxMessage:
		return nil, status.Error(codes.InvalidArgument, "message")
	}
	out := &epochsv1.CancelOfferingResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CancelOffering", out, func(tx pgx.Tx, now time.Time) error {
		// The enrolments of many plans end with it: their plan rows come before the offering (DATA-MODEL §4,
		// "Locks"). Only the school admin cancels an offering with enrolments, so only she takes them; a preview writes
		// nothing and holds no lock, so it never blocks a plan command.
		// The order of series.go (changeSeries): the series of the module first, then the plans, then the offerings.
		var err error
		if !req.GetPreview() {
			err = lockSeriesIfMay(ctx, tx, p, req.GetOfferingId())
		}
		if err == nil && s.Places != nil && !req.GetPreview() && p.Roles.Has(authz.RoleSchoolAdmin) && isUUID(req.GetOfferingId()) {
			err = s.Places.LockPlans(ctx, tx, req.GetOfferingId(), false)
		}
		if err != nil {
			return err
		}
		return s.cancelIn(ctx, tx, now, p, req, reason, message, nil, out)
	})
	if err != nil && !errors.Is(err, errHeld) {
		return nil, s.done("cancelling an offering", err)
	}
	return out, nil
}

// cancelIn is the cancel in the transaction of the command or of the school admin's decision on a teacher's request (slice 2D.5);
// the notice to the offering's teachers leaves out `skip`, the people who asked, who get the notice of the decision instead.
func (s *Service) cancelIn(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *epochsv1.CancelOfferingRequest,
	reason, message string, skip []string, out *epochsv1.CancelOfferingResponse) error {
	// A change of a series of the module runs alone (the order of series.go: this lock, then the plans, then the offerings); the
	// command took it already, the decision on a teacher's request takes it here.
	if !req.GetPreview() {
		if err := lockSeriesIfMay(ctx, tx, p, req.GetOfferingId()); err != nil {
			return err
		}
	}
	r, err := lockFor(ctx, tx, p, now, req.GetOfferingId())
	if err != nil {
		return err
	}
	// A draft was never seen by the families: it is changed, not cancelled.
	if r.status == Draft {
		return status.Error(codes.FailedPrecondition, "draft")
	}
	enrolled, _, err := counts(ctx, tx, r.offering.Id)
	if err != nil {
		return err
	}
	// Whoever a pickup restriction names is answered without the child, and cancels every offering like one with enrolments, so that it never
	// tells whether the child is in it, and nobody loses a module by her click (REQ-CUST-SAFE-012).
	held, seen := enrolled > 0, enrolled
	if kept := people.KeptBack(ctx); len(kept) > 0 {
		held = true
		if err := tx.QueryRow(ctx, `SELECT count(*)::integer FROM enrolments en JOIN epoch_plans pl USING (plan_id)
			WHERE en.offering_id = $1::uuid AND en.status IN `+counted+` AND pl.student_id <> ALL($2::uuid[])`, r.offering.Id, kept).Scan(&seen); err != nil {
			return err
		}
	}
	// The plain confirmation of an offering nobody held when the page opened: enrolments that came in since
	// hold it back and are counted, for everyone who asks.
	if req.GetOnlyIfEmpty() && held {
		out.Enrolments = int32(seen)
		out.Offering = r.offering
		return errHeld
	}
	// An offering with enrolments is the school admin's to cancel: a teacher's cancel is a request to her (slice 2D.5, UJ-14.E4).
	if held && !p.Roles.Has(authz.RoleSchoolAdmin) {
		return s.askToCancel(ctx, tx, now, p, r.offering, seen, reason, message, req.GetPreview(), out)
	}
	// Students lose a running module only when it holds enrolments: an empty offering is cancelled without a word.
	var started bool
	if err := tx.QueryRow(ctx, `SELECT $3 AND lower(active_period) <= $2::date FROM epochs WHERE epoch_id = $1::uuid`,
		r.offering.Fields.EpochId, catalog.Day(now).Format(time.DateOnly), held).Scan(&started); err != nil {
		return err
	}
	out.Enrolments = int32(seen)
	if started {
		out.Warnings = []string{WarningEpochStarted}
	}
	if req.GetPreview() || started && reason == "" {
		// Only the warnings, or held back: the offering as it is, nothing written.
		out.Offering = r.offering
		return errHeld
	}
	if _, err := tx.Exec(ctx, `
		UPDATE module_offerings SET status = $2, updated_at = $3, row_version = row_version + 1
		WHERE offering_id = $1::uuid`, r.offering.Id, Cancelled, now); err != nil {
		return err
	}
	// The cancelled offering leaves its series (slice 2D.23; REQ-CUST-ACAD-047): the other members stay, and a series that is left
	// with one offering ends.
	if err := s.leaveSeries(ctx, tx, now, p, r.offering); err != nil {
		return err
	}
	var students []string
	if enrolled > 0 {
		if s.Places == nil {
			return errors.New("offerings: no places to cancel the enrolments in")
		}
		if students, err = s.Places.CancelEnrolments(ctx, tx, now, r.offering.Id); err != nil {
			return err
		}
	}
	if err := tellCancelled(ctx, tx, p, now, r.offering, students, message, skip); err != nil {
		return err
	}
	// A request to cancel it that is still open has no point any more; the decision of an approved one settles itself.
	if len(skip) == 0 && s.overrides != nil {
		// Only the school admin is named as the one who closed it; a teacher who cancels an offering without enrolments closes it
		// without a decider. The closure has no audit row of its own: the cancel is audited below, as with an approved request.
		decider := ""
		if p.Roles.Has(authz.RoleSchoolAdmin) {
			decider = p.UserID
		}
		if err := s.overrides.Supersede(ctx, tx, now, decider, KindCancelRequest, r.offering.Id); err != nil {
			return err
		}
	}
	// One audit row (UJ-14.S16): who cancelled which offering; after the start with the reason (UJ-17.E18).
	if err := audit.Append(ctx, tx, now, audit.Entry{
		ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.OfferingCancelled, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: r.offering.Id, Field: "offering", Before: Released, After: r.offering.ModuleTitle,
		Reason: reason, Override: started,
	}); err != nil {
		return err
	}
	out.Warnings = nil
	if r, err = one(ctx, tx, p, now, r.offering.Id); err != nil {
		return err
	}
	out.Offering = r.offering
	return changed(ctx, tx, now, r.offering)
}

// tellCancelled tells everyone concerned once (never the actor): the circles of the enrolled students (the student,
// her guardians, her coach) that the offering is cancelled and its window free again, and its teachers that it is
// cancelled; a teacher in such a circle (a coach, say) gets the circle's notice only. `skip` are the teachers who asked for the
// cancel and have the notice of the decision: they are left out of the teachers' notice, never out of a circle they belong to.
func tellCancelled(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, o *epochsv1.Offering, students []string, message string, skip []string) error {
	family := map[string]bool{}
	for _, st := range students {
		circle, err := catalog.EnrolledCircle(ctx, tx, catalog.Day(now), st, o.Id)
		if err != nil {
			return err
		}
		for _, u := range circle {
			family[u] = true
		}
	}
	people := make([]string, 0, len(family))
	for u := range family {
		people = append(people, u)
	}
	sort.Strings(people)
	teachers, err := teacherIDs(ctx, tx, o.Id)
	if err != nil {
		return err
	}
	title := o.ModuleTitle
	if g := o.Fields.GetGroupLabel(); g != "" {
		title += " · " + g
	}
	b := notify.NewBatch(p.UserID, now)
	for _, u := range people {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindOfferingCancelledPlan, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: o.Id,
			Params: notify.Params{Before: title, After: values(o)["time"], Message: message}}, u); err != nil {
			return err
		}
	}
	for _, t := range teachers {
		if slices.Contains(people, t) || slices.Contains(skip, t) {
			continue
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindOfferingCancelled, SubjectKind: notify.SubjectAccount, SubjectID: t, RelatedID: o.Id,
			Params: notify.Params{After: o.ModuleTitle, Message: message}}, t); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// lockSeriesCommand takes the lock that lets one change of a series of the module run at a time (changeSeries takes the same
// one); an invalid or unknown offering locks nothing. Taking it twice in a transaction does nothing the second time.
func lockSeriesCommand(ctx context.Context, tx pgx.Tx, offeringID string) error {
	if !isUUID(offeringID) {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('series:' || module_id::text)) FROM module_offerings WHERE offering_id = $1::uuid`, offeringID)
	return err
}

// mayChangeOffering reads, without a lock, whether the caller may change the offering: the school admin and its teachers.
func mayChangeOffering(ctx context.Context, tx pgx.Tx, p session.Principal, offeringID string) (bool, error) {
	if !isUUID(offeringID) {
		return false, nil
	}
	var may bool
	err := tx.QueryRow(ctx, `
		SELECT $2 OR EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = $1::uuid AND t.user_id = $3::uuid)`,
		offeringID, p.Roles.Has(authz.RoleSchoolAdmin), p.UserID).Scan(&may)
	return may, err
}

// lockSeriesIfMay takes the series lock for somebody who may change the offering; anyone else locks nothing and is refused by lockFor.
func lockSeriesIfMay(ctx context.Context, tx pgx.Tx, p session.Principal, offeringID string) error {
	may, err := mayChangeOffering(ctx, tx, p, offeringID)
	if err == nil && may {
		err = lockSeriesCommand(ctx, tx, offeringID)
	}
	return err
}
