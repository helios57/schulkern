package plans

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// Enrolling on a student's behalf (slice 2C.3; REQ-CUST-ACAD-008, REQ-CUST-ACAD-009, REQ-CUST-GOV-015;
// UJ-16.S6, S25, UJ-17.S36, E27; DATA-MODEL §4, "Pending and decision"; PROFILES §3, "Epoch plan: build and
// submit", "Changes and who is informed"): the student's coach, the secretary and the school admin enrol,
// remove and submit for a student. Every change is marked (`entered_by`), audited and told to the
// student's circle and the offering's teachers; it leaves the state of the plan as it is. Staff who may
// decide (the coach, the offering's teachers, the school admin) accept their own entry with a warning in
// the same call; the secretary's waits as PENDING for them.

// The outcomes of the notice KindStaffEnrolment (Params.Before) that staff on behalf write; Params.After is
// the offering's title, Params.Message the name of the person who acted.
const (
	outcomeBehalf          = "behalf"
	outcomeBehalfPending   = "behalf_pending"
	outcomeBehalfRequested = "behalf_requested"
	// outcomeBehalfWaitlisted: the offering is full after its draw, the student is at the end of its waitlist.
	outcomeBehalfWaitlisted = "behalf_waitlisted"
	outcomeBehalfRemoved    = "behalf_removed"
	outcomeBehalfSubmitted  = "behalf_submitted"
	// outcomeBehalfSwapped tells the family of a student whom only the coach enrols of one change of the confirmed plan: Params.Subject are
	// the modules that went, Params.After the one that came.
	outcomeBehalfSwapped = "behalf_swapped"
	// outcomeBehalfSwappedPending is the same while the one that came waits for a decision.
	outcomeBehalfSwappedPending = "behalf_swapped_pending"
	// outcomeBehalfSwappedRequested and outcomeBehalfSwappedWaitlisted are the same when the one that came is a place asked for before the
	// draw, or a rank on the waitlist.
	outcomeBehalfSwappedRequested  = "behalf_swapped_requested"
	outcomeBehalfSwappedWaitlisted = "behalf_swapped_waitlisted"
)

// behalfOutcomes is the one place that decides what a notice says about an entry by the staff, by the state it was saved in.
var behalfOutcomes = map[string]struct{ entry, clash, swap, trial string }{
	Confirmed:  {outcomeBehalf, outcomeBehalfClash, outcomeBehalfSwapped, outcomeTrialEnrolled},
	Pending:    {outcomeBehalfPending, outcomeBehalfPending, outcomeBehalfSwappedPending, outcomeBehalfPending},
	Requested:  {outcomeBehalfRequested, outcomeBehalfRequestedClash, outcomeBehalfSwappedRequested, outcomeBehalfRequested},
	Waitlisted: {outcomeBehalfWaitlisted, outcomeBehalfWaitlisted, outcomeBehalfSwappedWaitlisted, outcomeBehalfWaitlisted},
}

// deciderOf tells whether the caller may decide about an enrolment of the student in the offering: the school
// admin, the student's coach and a teacher of the offering.
func deciderOf(ctx context.Context, db people.Querier, now time.Time, p session.Principal, student, offering string) (bool, error) {
	if ok, err := decidesFor(ctx, db, now, p, student); err != nil || ok {
		return ok, err
	}
	var teaches bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM module_offering_teachers WHERE offering_id = $1::uuid AND user_id = $2::uuid)`,
		offering, p.UserID).Scan(&teaches)
	return teaches, err
}

// behalfEntry is what the audit row and the notice of an entry on behalf say.
type behalfEntry struct {
	// state is the one the entry was saved in.
	state string
	// warned: a decider accepted an entry with a warning in the same step (an override with her comment).
	warned  bool
	comment string
	// revived: the entry replaced a rejected one.
	revived bool
}

// titleOf is the title of an offering with its group label.
func titleOf(ctx context.Context, tx querier, offering string) (title string, err error) {
	err = tx.QueryRow(ctx, `SELECT m.title || coalesce(' · ' || o.group_label, '') FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.offering_id = $1::uuid`, offering).Scan(&title)
	return title, err
}

// onBehalf writes the audit row and the notices of an enrolment staff made for a student, and of the
// enrolments it replaced.
func (s *Service) onBehalf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering string, replaced []string, e behalfEntry) error {
	title, err := titleOf(ctx, tx, offering)
	if err != nil {
		return err
	}
	before := ""
	if e.revived {
		before = Rejected
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.EnrolledOnBehalf,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offering, Field: "offering", Before: before, After: title,
		Reason: e.comment, Override: e.warned}); err != nil {
		return err
	}
	// The family of a student whom only the coach enrols hears of a swap in the confirmed plan once, old → new.
	var swapped []string
	if len(replaced) > 0 {
		if swapped, err = s.hearsSwap(ctx, tx, now, student, offering); err != nil {
			return err
		}
	}
	if err := s.tellBehalf(ctx, tx, p, now, student, offering, title, behalfOutcomes[e.state].entry, swapped...); err != nil {
		return err
	}
	var gone []string
	for _, id := range replaced {
		old, err := s.removedOnBehalf(ctx, tx, p, now, student, id, swapped)
		if err != nil {
			return err
		}
		gone = append(gone, old)
	}
	if len(swapped) == 0 {
		return nil
	}
	return s.tellSwap(ctx, tx, p, now, student, offering, gone, title, e.state, swapped)
}

// tellSwap tells the family of a swap in the confirmed plan once: what went, what came and in which state, and who did it.
func (s *Service) tellSwap(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering string, gone []string, came, state string, to []string) error {
	params := notify.Params{Before: behalfOutcomes[state].swap, After: came, Subject: strings.Join(gone, ", ")}
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&params.Message); err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindStaffEnrolment, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offering, Params: params}, to...); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// hearsSwap is the family of a student whom only the coach enrols, when the plan of the offering's epoch is confirmed; nobody else.
func (s *Service) hearsSwap(ctx context.Context, tx pgx.Tx, now time.Time, student, offering string) ([]string, error) {
	coach, err := onlyCoach(ctx, tx, now, student)
	if err != nil || !coach {
		return nil, err
	}
	confirmed, err := confirmedFor(ctx, tx, student, offering)
	if err != nil || !confirmed {
		return nil, err
	}
	return s.family(ctx, tx, now, student)
}

// onBehalfRemoved writes the audit row and the notices of an enrolment staff removed for a student; also are further people to tell.
func (s *Service) onBehalfRemoved(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering string, also ...string) error {
	_, err := s.removedOnBehalf(ctx, tx, p, now, student, offering, nil, also...)
	return err
}

// removedOnBehalf is onBehalfRemoved without a notice to `skip`; it returns the title of what went.
func (s *Service) removedOnBehalf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering string, skip []string, also ...string) (string, error) {
	title, err := titleOf(ctx, tx, offering)
	if err != nil {
		return "", err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.RemovedOnBehalf,
		SubjectKind: audit.KindStudent, SubjectID: student, RelatedID: offering, Field: "offering", Before: title}); err != nil {
		return "", err
	}
	return title, s.tellCircle(ctx, tx, p, now, student, offering, KindStaffEnrolment, notify.Params{Before: outcomeBehalfRemoved, After: title}, skip, also...)
}

// onBehalfSubmitted writes the audit row and the notices of a plan staff submitted for a student (the epoch's
// number is Params.After of the notice).
func (s *Service) onBehalfSubmitted(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, planID, epoch string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SubmittedOnBehalf,
		SubjectKind: audit.KindStudent, SubjectID: student, Field: "epoch", After: epoch}); err != nil {
		return err
	}
	// A plan with nothing but what came with a copy is empty for the family (REQ-CUST-ACAD-104): they hear of it when it is confirmed.
	var unseen []string
	if empty, err := catalog.PlanUnseen(ctx, tx, planID); err != nil {
		return err
	} else if empty {
		if unseen, err = s.family(ctx, tx, now, student); err != nil {
			return err
		}
	}
	return s.tellBehalf(ctx, tx, p, now, student, "", epoch, outcomeBehalfSubmitted, unseen...)
}

// tellBehalf writes the notice to the student's circle (herself, her guardians with custody or academic
// view and not information only, her coach) and the offering's teachers (none for a plan), never to the
// actor and never to `skip`, and sends the live event of the plan to them and the office.
func (s *Service) tellBehalf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering, title, outcome string, skip ...string) error {
	return s.tellCircle(ctx, tx, p, now, student, offering, KindStaffEnrolment, notify.Params{Before: outcome, After: title}, skip)
}

// tellCircle writes a notice of the kind to the student's circle and the offering's teachers, never to the actor and never to
// `skip` (the requester of a decided request, who has the notice of the decision instead). also are further people who are told. Params.Message is the actor's name.
func (s *Service) tellCircle(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student, offering, kind string, params notify.Params, skip []string, also ...string) error {
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), student)
	if err != nil {
		return err
	}
	var teachers []string
	if offering != "" {
		if teachers, err = teachersOf(ctx, tx, offering); err != nil {
			return err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&params.Message); err != nil {
		return err
	}
	everyone := append(append(circle, teachers...), slices.DeleteFunc(slices.Clone(also), func(u string) bool { return u == "" })...)
	// An entry that waits for a decision goes to the deciders: also the coach's deputy of the day (slice 2D.19; PROFILES §3).
	if kind == KindStaffEnrolment && params.Before == outcomeBehalfPending {
		coach, err := coachOf(ctx, tx, student, now)
		if err != nil {
			return err
		}
		deputy, err := deputyOf(ctx, tx, now, coach, student)
		if err != nil {
			return err
		}
		if deputy != "" && !slices.Contains(everyone, deputy) {
			everyone = append(everyone, deputy)
		}
	}
	quiet, err := s.quietFamily(ctx, tx, now, student, offering)
	if err != nil {
		return err
	}
	b := notify.NewBatch(p.UserID, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: offering, Params: params},
		without(everyone, append(quiet, skip...))...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range everyone {
		if sc := events.UserScope(u); !contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	return planChanged(ctx, tx, now, scopes, student)
}
