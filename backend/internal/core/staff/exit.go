package staff

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// The exit of a staff member (slice 5C.3; REQ-CUST-GOV-013; UJ-11.S4, S41, E4, E40): a school admin plans the last day
// and who takes over; until then nothing changes, and the plan can be changed and lifted. At the end of that day a job
// carries it out (exit_run.go): her staff roles, sessions and keys end, then what she holds goes to the successor, and
// everyone concerned is told. The job looks at the plan as it stands then, never at the one it was queued for.

// MaxExitAhead is how far ahead an exit is planned.
const MaxExitAhead = 2 * 366 * 24 * time.Hour

var (
	// ErrLastDay: the last day is missing, over or too far ahead.
	ErrLastDay = errors.New("staff: the last day lies in the past or too far ahead")
	// ErrSuccessor: nobody was named, or somebody who cannot take over: the person herself, no staff member, a locked
	// account, or one whose own exit is planned for that day or before.
	ErrSuccessor = errors.New("staff: the successor cannot take over")
	// ErrMessage: the message is too long or has more than one line.
	ErrMessage = errors.New("staff: a message of at most 200 characters")
	// ErrStale: the exit was planned, changed, lifted or carried out since the page was read.
	ErrStale = errors.New("staff: the exit has changed")
	// ErrNoExit: there is no planned exit.
	ErrNoExit = errors.New("staff: no exit is planned")
	// errWarned holds a plan with a warning back until a reason is given.
	errWarned = errors.New("staff: the plan needs a reason")
)

// WarningSuccessorNoTeacher: a teacher's successor does not have the teacher role.
const WarningSuccessorNoTeacher = "SUCCESSOR_NO_TEACHER"

// WarningIsSuccessor: the person herself is the successor of somebody who leaves on her last day or later. The plan is held
// back until it names who takes her place there.
const WarningIsSuccessor = "IS_SUCCESSOR"

// The states of an exit (staff_exits.state).
const (
	Planned = "PLANNED"
	// Ended: the access is over, and the handover is still open.
	Ended  = "ENDED"
	Done   = "DONE"
	Lifted = "LIFTED"
)

// Exit is a staff member's planned or carried-out exit, with the names as they are now.
type Exit struct {
	ID, UserID, Name             string
	SuccessorID, SuccessorName   string
	PlannedBy                    string
	LastDay                      time.Time
	State, Message, OverrideNote string
	Version                      int64
	// ToldOpen: the school admins were told that something is open: the access while PLANNED, the handover while ENDED.
	ToldOpen bool
}

const exitQuery = `
	SELECT x.exit_id::text, x.user_id::text, u.first_name || ' ' || u.last_name, coalesce(x.successor_id::text, ''),
	       coalesce(s.first_name || ' ' || s.last_name, ''), coalesce(x.planned_by::text, ''), x.last_day, x.state,
	       coalesce(x.message, ''), coalesce(x.override_reason, ''), x.row_version, x.told_open_at IS NOT NULL
	FROM staff_exits x JOIN users u ON u.user_id = x.user_id LEFT JOIN users s ON s.user_id = x.successor_id `

func scanExit(row pgx.Row) (*Exit, error) {
	var x Exit
	err := row.Scan(&x.ID, &x.UserID, &x.Name, &x.SuccessorID, &x.SuccessorName, &x.PlannedBy, &x.LastDay, &x.State, &x.Message,
		&x.OverrideNote, &x.Version, &x.ToldOpen)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("staff: reading an exit: %w", err)
	}
	return &x, nil
}

// CurrentExit is the planned exit of a person, else the one whose handover is open, else the one carried out while she has no staff role
// since; nil without one.
func CurrentExit(ctx context.Context, db people.Querier, userID string) (*Exit, error) {
	return scanExit(db.QueryRow(ctx, exitQuery+`
		WHERE x.user_id = $1::uuid AND (x.state IN ('PLANNED', 'ENDED') OR (x.state = 'DONE' AND u.roles & $2 = 0))
		ORDER BY x.state = 'PLANNED' DESC, x.state = 'ENDED' DESC, x.last_day DESC, x.exit_id DESC LIMIT 1`, userID, int32(authz.StaffRoles)))
}

func lockPlanned(ctx context.Context, tx pgx.Tx, userID string) (*Exit, error) {
	return scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.user_id = $1::uuid AND x.state = 'PLANNED' FOR UPDATE OF x`, userID))
}

// exitAt is when an exit is carried out: at 23:59 of the last day in Zurich.
func exitAt(lastDay time.Time) time.Time {
	return time.Date(lastDay.Year(), lastDay.Month(), lastDay.Day(), 23, 59, 0, 0, clock.Zurich)
}

func dayText(d time.Time) string { return d.Format(time.DateOnly) }

// ExitPlan is what a school admin enters. Version is the one of the planned exit her page shows, 0 for none.
type ExitPlan struct {
	UserID, SuccessorID   string
	LastDay               time.Time
	Message, OverrideNote string
	Version               int64
	// ReplacementID takes her place where she is the successor of others who leave.
	ReplacementID string
}

// Warnings hold a plan back.
type Warnings struct {
	Codes []string
	// For are the names of those whose successor she is (WarningIsSuccessor).
	For []string
}

// planner is what a plan is checked against, read under the locks of the accounts.
type planner struct {
	leaver, successor account
	warnings          Warnings
	// of are the exits whose successor she is, as they get another one.
	of []Exit
	// own: her successor needs a reason; over are the exits of of whose replacement needs one.
	own  bool
	over map[string]bool
}

// teaches is whether what a person leaves takes the role as a teacher: she has it, or holds something of it without (an admin who
// wrote modules).
func (s *Service) teaches(ctx context.Context, tx pgx.Tx, id string, roles authz.Role, lastDay time.Time) (bool, error) {
	if roles.Has(authz.RoleTeacher) {
		return true, nil
	}
	return s.people.OpenForTeacher(ctx, tx, id, lastDay)
}

// canTakeOver is ErrSuccessor unless the account is a staff member's who is not locked and does not leave on the day or
// before.
func canTakeOver(ctx context.Context, tx pgx.Tx, id string, a account, lastDay time.Time) error {
	if !a.roles.Staff() || a.status == "LOCKED" {
		return ErrSuccessor
	}
	var leavesToo bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_exits WHERE user_id = $1::uuid AND state = 'PLANNED' AND last_day <= $2::date)`,
		id, dayText(lastDay)).Scan(&leavesToo); err != nil {
		return fmt.Errorf("staff: reading the successor's exit: %w", err)
	}
	if leavesToo {
		return ErrSuccessor
	}
	return nil
}

// checkPlan checks who leaves, when and who takes over. It locks the accounts of the actor, the leaver and those who take
// over. The actor is a school admin who can act and never the leaver.
func (s *Service) checkPlan(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, in ExitPlan) (planner, error) {
	if !isUUID(in.UserID) {
		return planner{}, ErrNotFound
	}
	ids := []string{actor.UserID, in.UserID}
	for _, id := range []string{in.SuccessorID, in.ReplacementID} {
		if isUUID(id) {
			ids = append(ids, id)
		}
	}
	if err := people.HoldAdmins(ctx, tx); err != nil {
		return planner{}, err
	}
	accounts, err := lockAccounts(ctx, tx, now, ids...)
	if err != nil {
		return planner{}, err
	}
	p := planner{leaver: accounts[in.UserID], successor: accounts[in.SuccessorID]}
	switch {
	case !accounts[actor.UserID].admin():
		return planner{}, ErrNotAdmin
	case !p.leaver.roles.Staff():
		return planner{}, ErrNotFound
	case in.UserID == actor.UserID:
		return planner{}, ErrSelf
	case in.LastDay.IsZero() || !exitAt(in.LastDay).After(now) || in.LastDay.After(now.Add(MaxExitAhead)):
		return planner{}, ErrLastDay
	case in.SuccessorID == in.UserID:
		return planner{}, ErrSuccessor
	}
	if err := keepsAdmin(ctx, tx, now, in); err != nil {
		return planner{}, err
	}
	if err := canTakeOver(ctx, tx, in.SuccessorID, p.successor, in.LastDay); err != nil {
		return planner{}, err
	}
	if !p.successor.roles.Has(authz.RoleTeacher) {
		if p.own, err = s.teaches(ctx, tx, in.UserID, p.leaver.roles, in.LastDay); err != nil {
			return planner{}, err
		}
		if p.own {
			p.warnings.Codes = append(p.warnings.Codes, WarningSuccessorNoTeacher)
		}
	}
	err = s.replaceSuccessor(ctx, tx, in, accounts[in.ReplacementID], &p)
	return p, err
}

// keepsAdmin refuses a last day after which the school would have no active school admin, by the days of the roles and the other planned exits
// (people.AdminSpans): people.ErrLastAdmin.
func keepsAdmin(ctx context.Context, tx pgx.Tx, now time.Time, in ExitPlan) error {
	spans, err := people.AdminSpans(ctx, tx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(spans, func(s people.AdminSpan) bool { return s.UserID == in.UserID })
	if i < 0 {
		return nil
	}
	d := now.In(clock.Zurich)
	spans[i].Exit = in.LastDay
	if !people.Covered(spans, time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)) {
		return people.ErrLastAdmin
	}
	return nil
}

// replaceSuccessor finds the exits whose successor she is and whose day is hers or later: by then she would be gone.
// Without a replacement they are a warning; with one, p.of are the exits it takes.
func (s *Service) replaceSuccessor(ctx context.Context, tx pgx.Tx, in ExitPlan, replacement account, p *planner) error {
	rows, err := tx.Query(ctx, exitQuery+`WHERE x.successor_id = $1::uuid AND x.state = 'PLANNED' AND x.last_day >= $2::date ORDER BY x.last_day, x.exit_id`,
		in.UserID, dayText(in.LastDay))
	if err != nil {
		return fmt.Errorf("staff: reading whose successor she is: %w", err)
	}
	if p.of, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (x Exit, err error) {
		got, err := scanExit(r)
		if err == nil {
			x = *got
		}
		return x, err
	}); err != nil {
		return fmt.Errorf("staff: reading whose successor she is: %w", err)
	}
	if len(p.of) > 0 && in.ReplacementID == "" {
		p.warnings.Codes = append(p.warnings.Codes, WarningIsSuccessor)
		for _, x := range p.of {
			p.warnings.For = append(p.warnings.For, x.Name)
		}
		return nil
	}
	for _, x := range p.of {
		if in.ReplacementID == in.UserID || in.ReplacementID == x.UserID {
			return ErrSuccessor
		}
		if err := canTakeOver(ctx, tx, in.ReplacementID, replacement, x.LastDay); err != nil {
			return err
		}
		if replacement.roles.Has(authz.RoleTeacher) {
			continue
		}
		var roles int32
		if err := tx.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid`, x.UserID).Scan(&roles); err != nil {
			return fmt.Errorf("staff: reading whose successor she is: %w", err)
		}
		over, err := s.teaches(ctx, tx, x.UserID, authz.Role(roles), x.LastDay)
		if err != nil {
			return err
		}
		if over {
			if p.over == nil {
				p.over = map[string]bool{}
			}
			p.over[x.ID] = true
			if !slices.Contains(p.warnings.Codes, WarningSuccessorNoTeacher) {
				p.warnings.Codes = append(p.warnings.Codes, WarningSuccessorNoTeacher)
			}
		}
	}
	return nil
}

// moveSuccessor gives the exits whose successor she is to the replacement, with the reason where the replacement needs one: on the day
// nothing goes to somebody without the role as a teacher otherwise. The reason of the former successor goes with her. Everyone
// concerned is told.
func moveSuccessor(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, in ExitPlan, p planner, batch *notify.Batch) error {
	for _, was := range p.of {
		note := ""
		if p.over[was.ID] {
			note = in.OverrideNote
		}
		if _, err := tx.Exec(ctx, `
			UPDATE staff_exits SET successor_id = $2::uuid, override_reason = NULLIF($3, ''), row_version = row_version + 1
			WHERE exit_id = $1::uuid AND state = 'PLANNED'`, was.ID, in.ReplacementID, note); err != nil {
			return fmt.Errorf("staff: replacing a successor: %w", err)
		}
		is, err := lockPlanned(ctx, tx, was.UserID)
		if err != nil {
			return err
		}
		if is == nil {
			continue // lifted a moment ago
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.ExitPlanned,
			SubjectKind: audit.KindStaff, SubjectID: was.UserID, RelatedID: is.SuccessorID, Field: "exit", Before: exitText(&was), After: exitText(is),
			Reason: note, Override: note != ""}); err != nil {
			return err
		}
		if err := tellExit(ctx, tx, batch, &was, is); err != nil {
			return err
		}
		if err := people.Announce(ctx, tx, now, was.UserID); err != nil {
			return err
		}
	}
	return nil
}

// PlanExit plans a person's exit or changes the planned one. The person and the successor are told, a former successor
// too. A warning without a reason holds it back: errWarned with the warnings. sessionID is the actor's: the change takes
// roles away, so it asks for a second factor of the last 10 minutes.
func (s *Service) PlanExit(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, sessionID string, in ExitPlan, batch *notify.Batch) (*Exit, Warnings, error) {
	in.Message, in.OverrideNote = strings.TrimSpace(in.Message), strings.TrimSpace(in.OverrideNote)
	if utf8.RuneCountInString(in.Message) > people.MaxMessage || strings.ContainsAny(in.Message, "\r\n") {
		return nil, Warnings{}, ErrMessage
	}
	if utf8.RuneCountInString(in.OverrideNote) > MaxReason {
		return nil, Warnings{}, ErrReason
	}
	p, err := s.checkPlan(ctx, tx, now, actor, in)
	if err != nil {
		return nil, Warnings{}, err
	}
	old, err := lockPlanned(ctx, tx, in.UserID)
	if err != nil {
		return nil, Warnings{}, err
	}
	if version(old) != in.Version {
		return nil, Warnings{}, ErrStale
	}
	if slices.Contains(p.warnings.Codes, WarningIsSuccessor) || (len(p.warnings.Codes) > 0 && in.OverrideNote == "") {
		return nil, p.warnings, errWarned
	}
	if err := moveSuccessor(ctx, tx, now, actor, in, p, batch); err != nil {
		return nil, Warnings{}, err
	}
	if !p.own {
		in.OverrideNote = ""
	}
	if old != nil && old.LastDay.Equal(in.LastDay) && old.SuccessorID == in.SuccessorID && old.Message == in.Message && old.OverrideNote == in.OverrideNote {
		return old, Warnings{}, auth.StepUpHeld(ctx, tx, sessionID, now)
	}
	if old == nil {
		_, err = tx.Exec(ctx, `
			INSERT INTO staff_exits (user_id, last_day, successor_id, message, override_reason, planned_by, planned_at, row_version)
			VALUES ($1::uuid, $2::date, $3::uuid, NULLIF($4, ''), NULLIF($5, ''), $6::uuid, $7, 1)`,
			in.UserID, dayText(in.LastDay), in.SuccessorID, in.Message, in.OverrideNote, actor.UserID, now)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE staff_exits SET last_day = $2::date, successor_id = $3::uuid, message = NULLIF($4, ''), override_reason = NULLIF($5, ''),
			       planned_by = $6::uuid, planned_at = $7, told_open_at = NULL, row_version = row_version + 1 WHERE exit_id = $1::uuid`,
			old.ID, dayText(in.LastDay), in.SuccessorID, in.Message, in.OverrideNote, actor.UserID, now)
	}
	if err != nil {
		return nil, Warnings{}, fmt.Errorf("staff: planning an exit: %w", err)
	}
	x, err := lockPlanned(ctx, tx, in.UserID)
	if err != nil {
		return nil, Warnings{}, err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.ExitPlanned,
		SubjectKind: audit.KindStaff, SubjectID: x.UserID, RelatedID: x.SuccessorID, Field: "exit", Before: exitText(old), After: exitText(x),
		Reason: in.OverrideNote, Override: in.OverrideNote != ""}); err != nil {
		return nil, Warnings{}, err
	}
	if err := tellExit(ctx, tx, batch, old, x); err != nil {
		return nil, Warnings{}, err
	}
	if err := enqueueExit(ctx, tx, now, x); err != nil {
		return nil, Warnings{}, err
	}
	return x, Warnings{}, auth.StepUpHeld(ctx, tx, sessionID, now)
}

// LiftExit lifts the planned exit; the person and the successor are told, and nothing happens on the day.
func LiftExit(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, sessionID, userID string, planned int64, batch *notify.Batch) (*Exit, error) {
	if !isUUID(userID) {
		return nil, ErrNotFound
	}
	accounts, err := lockAccounts(ctx, tx, now, actor.UserID, userID)
	if err != nil {
		return nil, err
	}
	switch {
	case !accounts[actor.UserID].admin():
		return nil, ErrNotAdmin
	case userID == actor.UserID:
		return nil, ErrSelf
	}
	x, err := lockPlanned(ctx, tx, userID)
	switch {
	case err != nil:
		return nil, err
	case x == nil:
		return nil, ErrNoExit
	case x.Version != planned:
		return nil, ErrStale
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET state = 'LIFTED', ended_at = $2, row_version = row_version + 1 WHERE exit_id = $1::uuid`, x.ID, now); err != nil {
		return nil, fmt.Errorf("staff: lifting an exit: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.ExitLifted,
		SubjectKind: audit.KindStaff, SubjectID: x.UserID, RelatedID: x.SuccessorID, Field: "exit", Before: exitText(x)}); err != nil {
		return nil, err
	}
	if err := tellExit(ctx, tx, batch, x, nil); err != nil {
		return nil, err
	}
	return x, auth.StepUpHeld(ctx, tx, sessionID, now)
}

func version(x *Exit) int64 {
	if x == nil {
		return 0
	}
	return x.Version
}

// exitText is an exit in the audit trail: "2027-01-15 · Sarah Kunz", "" for none.
func exitText(x *Exit) string {
	if x == nil {
		return ""
	}
	return dayText(x.LastDay) + " · " + x.SuccessorName
}

// tellExit tells the leaver and the successor of a plan, a change or a lift (is nil), and a former successor that she is
// none any more. Params: Before and After the old and the new last day (After empty: lifted), Subject the leaver's name,
// From the successor's; the related account is the leaver.
func tellExit(ctx context.Context, tx pgx.Tx, batch *notify.Batch, was, is *Exit) error {
	x := is
	if x == nil {
		x = was
	}
	add := func(kind, to string, p notify.Params) error {
		if to == "" {
			return nil // the account of the successor was deleted since
		}
		_, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: to, RelatedID: x.UserID, Params: p}, to)
		return err
	}
	p := notify.Params{Subject: x.Name, From: x.SuccessorName}
	if was != nil {
		p.Before = dayText(was.LastDay)
	}
	if is != nil {
		p.After, p.Message = dayText(is.LastDay), is.Message
	}
	if err := add(notify.KindStaffExit, x.UserID, p); err != nil {
		return err
	}
	if was != nil && is != nil && was.SuccessorID != is.SuccessorID {
		// Another successor: she hears of a plan, the former one that it is not she any more.
		if err := add(notify.KindStaffExit, was.SuccessorID, notify.Params{Before: p.Before, After: notify.ExitReplaced, Subject: x.Name, From: is.SuccessorName}); err != nil {
			return err
		}
		p.Before = ""
	}
	return add(notify.KindStaffExit, x.SuccessorID, p)
}

// itemsText is what went to the successor, as the notice and the trail keep it: "coachees=10;offerings=6".
func itemsText(items []people.HandoverItem) string {
	parts := make([]string, 0, len(items))
	for _, i := range items {
		parts = append(parts, i.Kind+"="+strconv.Itoa(i.Count))
	}
	return strings.Join(parts, ";")
}
