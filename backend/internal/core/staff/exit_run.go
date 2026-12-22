package staff

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// JobExit carries out the exit planned for a person. Its payload names the exit alone: what it finds then decides.
const JobExit = "staff.exit"

func enqueueExit(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobExit, RunAt: exitAt(x.LastDay),
		Payload: protowire.AppendString(protowire.AppendTag(nil, jobRecord, protowire.BytesType), x.ID)})
}

// runExit is the handler of JobExit. A second run of the same day finds the exit done; one queued for an earlier plan
// finds a later day and leaves it to the job of that plan.
func (s *Service) runExit(ctx context.Context, job jobs.Job) error {
	id, err := decodeRecord(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("staff: an exit job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	var out ranExit
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		out, err = s.RunExit(ctx, tx, now, id)
		return err
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	if len(out.sessions) > 0 {
		s.endSessions(out.sessions)
	}
	if out.done {
		s.people.Told(ctx, out.handed)
	}
	s.wake()
	return nil
}

type ranExit struct {
	done     bool
	sessions []string
	handed   people.HandedOver
}

// RunExit carries an exit out in tx when it is still planned and its last day is over: what the person holds goes to the
// successor, her staff roles end with everything signed in with them, and the successor reads what she took over. The
// only active school admin does not leave: she is told, and the day moves on by one.
func (s *Service) RunExit(ctx context.Context, tx pgx.Tx, now time.Time, id string) (ranExit, error) {
	x, err := scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.exit_id = $1::uuid AND x.state = 'PLANNED'`, id))
	if err != nil || x == nil || exitAt(x.LastDay).After(now) {
		return ranExit{}, err
	}
	// Every school admin's account is held, so that none of them leaves or is locked beside this exit.
	ids, err := otherAdmins(ctx, tx, x.UserID)
	if err != nil {
		return ranExit{}, err
	}
	named := append(slices.Clone(ids), x.UserID)
	if x.SuccessorID != "" {
		named = append(named, x.SuccessorID)
	}
	// The students first, then the accounts (the lock order): the handover takes them again.
	after := x.LastDay.AddDate(0, 0, 1)
	if err := s.people.LockHandover(ctx, tx, x.UserID, after); err != nil {
		return ranExit{}, err
	}
	accounts, err := lockAccounts(ctx, tx, named...)
	if err != nil {
		return ranExit{}, err
	}
	if x, err = lockPlanned(ctx, tx, x.UserID); err != nil || x == nil || x.ID != id || exitAt(x.LastDay).After(now) {
		return ranExit{}, err // changed, lifted or done meanwhile
	}
	batch := notify.NewBatch(x.PlannedBy, now)
	others := slices.DeleteFunc(slices.Clone(ids), func(a string) bool {
		return !accounts[a].admin()
	})
	leaver := accounts[x.UserID]
	if leaver.status == string(auth.StatusActive) && leaver.roles.Has(authz.RoleSchoolAdmin) && len(others) == 0 {
		return ranExit{}, s.postpone(ctx, tx, now, x, true)
	}
	successor := accounts[x.SuccessorID]
	if !successor.roles.Staff() || successor.status == "LOCKED" {
		// The successor is not there any more: the one who planned it takes over, or another school admin.
		x.SuccessorID = x.PlannedBy
		if !slices.Contains(others, x.SuccessorID) {
			if len(others) == 0 {
				// Nobody can act for the school just now (the only school admin is being recovered): the next day again.
				return ranExit{}, s.postpone(ctx, tx, now, x, false)
			}
			x.SuccessorID = others[0]
		}
		successor = accounts[x.SuccessorID]
		x.SuccessorName = successor.name
	}
	actor := people.Actor{UserID: x.PlannedBy, Roles: accounts[x.PlannedBy].roles}
	handed, err := s.people.HandOver(ctx, tx, now, people.Handover{From: x.UserID, FromName: x.Name, To: x.SuccessorID, ToName: x.SuccessorName,
		ToTeaches: successor.roles.Has(authz.RoleTeacher), After: after, Actor: actor}, batch)
	if err != nil {
		return ranExit{}, err
	}
	sessions, err := people.EndStaffAccess(ctx, tx, now, x.PlannedBy, x.UserID)
	if err != nil {
		return ranExit{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE staff_exits SET state = 'DONE', successor_id = $2::uuid, ended_at = $3, row_version = row_version + 1 WHERE exit_id = $1::uuid`,
		x.ID, x.SuccessorID, now); err != nil {
		return ranExit{}, fmt.Errorf("staff: ending an exit: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.ExitDone,
		SubjectKind: audit.KindStaff, SubjectID: x.UserID, RelatedID: x.SuccessorID, Field: "handover", Before: x.SuccessorName,
		After: itemsText(handed.Items)}); err != nil {
		return ranExit{}, err
	}
	// The successor reads what she took over, also when it was she who planned the exit.
	own := notify.NewBatch("", now)
	if x.SuccessorID != x.PlannedBy {
		own = batch
	}
	if _, err := own.Add(ctx, tx, notify.Notice{Kind: notify.KindStaffHandover, SubjectKind: notify.SubjectAccount, SubjectID: x.SuccessorID,
		RelatedID: x.UserID, Params: notify.Params{Subject: x.Name, After: itemsText(handed.Items), Message: x.Message}}, x.SuccessorID); err != nil {
		return ranExit{}, err
	}
	for _, b := range []*notify.Batch{batch, own} {
		if err := b.Close(ctx, tx); err != nil {
			return ranExit{}, err
		}
	}
	for _, id := range []string{x.UserID, x.SuccessorID} {
		if err := people.Announce(ctx, tx, now, id); err != nil {
			return ranExit{}, err
		}
	}
	return ranExit{done: true, sessions: sessions, handed: handed}, nil
}

// postpone moves an exit that cannot be carried out by a day; the only active school admin is told why hers does.
func (s *Service) postpone(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit, onlyAdmin bool) error {
	next := *x
	next.LastDay = x.LastDay.AddDate(0, 0, 1)
	for !exitAt(next.LastDay).After(now) {
		next.LastDay = next.LastDay.AddDate(0, 0, 1)
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET last_day = $2::date, row_version = row_version + 1 WHERE exit_id = $1::uuid`, x.ID, dayText(next.LastDay)); err != nil {
		return fmt.Errorf("staff: postponing an exit: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{Action: audit.ExitPlanned, SubjectKind: audit.KindStaff, SubjectID: x.UserID, RelatedID: x.SuccessorID,
		Field: "exit", Before: exitText(x), After: exitText(&next)}); err != nil {
		return err
	}
	batch := notify.NewBatch("", now)
	told := x.UserID
	if !onlyAdmin {
		told = ""
	}
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindStaffExit, SubjectKind: notify.SubjectAccount, SubjectID: x.UserID, RelatedID: x.UserID,
		Params: notify.Params{Before: dayText(x.LastDay), After: dayText(next.LastDay), Subject: notify.ExitOnlyAdmin, From: x.SuccessorName}}, told); err != nil {
		return err
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	if err := enqueueExit(ctx, tx, now, &next); err != nil {
		return err
	}
	return people.Announce(ctx, tx, now, x.UserID)
}
