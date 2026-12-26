package people

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// A coach changed in a row of the coach list (REQ-CUST-GOV-065; UJ-17.S128, E129): the change holds at once, like every other one (moveCoachees), but
// for a short time it can be undone, and the notices leave only after it. Several changes of a student within it make one notice, from the first
// coach to the last.

// CoachUndo is how long a change can be undone.
const CoachUndo = time.Minute

// JobCoachNotices writes the notices of a change that cannot be undone any more.
const JobCoachNotices = "people.coach_notices"

var (
	// ErrUndoOver: the time to undo the change is over, its notices are on their way.
	ErrUndoOver = errors.New("people: the change of the coach cannot be undone any more")
	// ErrMovedAgain: the student has got another coach since.
	ErrMovedAgain = errors.New("people: the coach was changed once more")
)

// coachRef is a coach by her account and her name, both "" for none.
type coachRef struct{ id, name string }

// tellCoach writes the notices of a changed coach into batch: the student with a login, her family, the old and the new coach and the old one's deputy
// of today, who loses the student too (owner, 2026-12-18; PROFILES §3). The same coach again is no change.
// skip are accounts that hear of it in another way.
func tellCoach(ctx context.Context, db TxDB, today time.Time, batch *notify.Batch, studentID, studentUser string, before, after coachRef, message string,
	skip ...string) error {
	if before.id == after.id {
		return nil
	}
	if err := holdDeputies(ctx, db, []string{before.id, after.id}); err != nil {
		return err
	}
	family, _, err := familyOf(ctx, db, today, studentID)
	if err != nil {
		return err
	}
	deputy, err := DeputyFor(ctx, db, today, before.id, studentID)
	if err != nil {
		return err
	}
	_, err = batch.Add(ctx, db, notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: studentID,
		Params: notify.Params{Before: before.name, After: after.name, Message: message}}, without(append([]string{studentUser, before.id, deputy, after.id}, family...), skip...)...)
	if err != nil {
		return err
	}
	return tellNewCoachDeputies(ctx, db, today, batch, studentID, before, after, false, skip...)
}

// openMove is a change that can still be undone.
type openMove struct {
	id       string
	before   coachRef
	own, set string
	// message goes with the notices, actor made the change; wasMessage and wasActor are those of the change before the last one, for its undo.
	message, actor, wasMessage, wasActor string
	// coaches are everybody who was the student's coach since before: she leaves them for good only when the change is closed.
	coaches []string
	due     time.Time
}

// readMove locks and returns the open change of a student, nil for none. The caller holds the student.
func readMove(ctx context.Context, db TxDB, studentID string) (*openMove, error) {
	var m openMove
	err := db.QueryRow(ctx, `
		SELECT move_id::text, coalesce(before_id::text, ''), before_name, coalesce(own_id::text, ''), set_id::text, message, was_message,
		       coalesce(moved_by::text, ''), coalesce(was_by::text, ''), coaches::text[], due_at
		FROM coach_moves WHERE student_id = $1::uuid FOR UPDATE`, studentID).
		Scan(&m.id, &m.before.id, &m.before.name, &m.own, &m.set, &m.message, &m.wasMessage, &m.actor, &m.wasActor, &m.coaches, &m.due)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("people: reading a change of a coach: %w", err)
	}
	return &m, nil
}

// takeMove returns the open change of a student and removes it: whoever takes it tells the people concerned, and lets the student leave its coaches.
func takeMove(ctx context.Context, db TxDB, studentID string) (*openMove, error) {
	m, err := readMove(ctx, db, studentID)
	if err != nil || m == nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, `DELETE FROM coach_moves WHERE student_id = $1::uuid`, studentID); err != nil {
		return nil, fmt.Errorf("people: closing a change of a coach: %w", err)
	}
	return m, nil
}

// keepMove stores the change and plans its notices. The student has no other open change (takeMove).
func keepMove(ctx context.Context, db TxDB, now time.Time, studentID string, m openMove) error {
	if _, err := db.Exec(ctx, `
		INSERT INTO coach_moves (student_id, move_id, before_id, before_name, own_id, set_id, message, was_message, was_by, coaches, moved_by, due_at)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, NULLIF($5, '')::uuid, $6::uuid, $7, $8, NULLIF($9, '')::uuid, $10::uuid[], NULLIF($11, '')::uuid, $12)`,
		studentID, m.id, m.before.id, m.before.name, m.own, m.set, m.message, m.wasMessage, m.wasActor, m.coaches, m.actor, m.due); err != nil {
		return fmt.Errorf("people: keeping a change of a coach: %w", err)
	}
	payload := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), studentID)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobCoachNotices, Payload: payload, RunAt: m.due, IdempotencyKey: "coach_notices:" + m.id})
}

// Undoable is a change that can be undone until an instant.
type Undoable struct {
	ID    string
	Until time.Time
}

// MoveCoach gives one student the coach, as MoveCoachees does, and lets the notices wait until the change cannot be undone any more.
func MoveCoach(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID, target, message string) (Move, Undoable, error) {
	u := Undoable{ID: uuid.NewV7().String(), Until: now.Add(CoachUndo)}
	move, err := moveCoachees(ctx, db, now, today, actor, []string{studentID}, target, message, func(m moving, _, text string) error {
		next := openMove{id: u.ID, before: coachRef{m.coachID, m.coachName}, own: m.ownCoach, set: target, message: text, actor: actor.UserID, due: u.Until}
		open, err := takeMove(ctx, db, m.studentID)
		if err != nil {
			return err
		}
		if open != nil {
			// The people concerned know of no other coach than the first one.
			next.before, next.wasMessage, next.wasActor, next.coaches = open.before, open.message, open.actor, open.coaches
		}
		next.coaches = nonEmpty(append(next.coaches, m.coachID)...)
		return keepMove(ctx, db, now, m.studentID, next)
	})
	move.Open = true
	return move, u, err
}

// coachOf returns the account of a student and her coach in effect on the day; ErrNotFound for one who is not enrolled.
func coachOf(ctx context.Context, db TxDB, today time.Time, studentID string) (user string, coach coachRef, err error) {
	err = db.QueryRow(ctx, `
		SELECT coalesce(s.user_id::text, ''), coalesce(co.user_id::text, ''), coalesce(co.first_name || ' ' || co.last_name, '')
		FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date JOIN classes c ON c.class_id = e.class_id
		`+coachJoin+` WHERE s.student_id = $1::uuid`, studentID, today.Format(time.DateOnly)).Scan(&user, &coach.id, &coach.name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", coachRef{}, ErrNotFound
	}
	if err != nil {
		return "", coachRef{}, fmt.Errorf("people: reading a coach: %w", err)
	}
	return user, coach, nil
}

// UndoMoveCoach restores the coach as she was before the change with the ID: ErrMovedAgain when the student has got another coach since (set is the one
// the change gave her), ErrUndoOver when the time is over. What an earlier change of the same minute left untold is told a minute from now, with its own
// message and as the change of the person who made it: the move is then still open.
func UndoMoveCoach(ctx context.Context, db TxDB, now, today time.Time, actor Actor, studentID, moveID, set string) (Move, error) {
	if !isUUID(studentID) || !isUUID(moveID) || !isUUID(set) {
		return Move{}, invalid("move_id")
	}
	if err := LockStudents(ctx, db, []string{studentID}); err != nil {
		return Move{}, err
	}
	m, err := readMove(ctx, db, studentID)
	if err != nil {
		return Move{}, err
	}
	_, is, err := coachOf(ctx, db, today, studentID)
	if err != nil {
		return Move{}, err
	}
	switch {
	case is.id != set || m != nil && m.id != moveID:
		return Move{}, ErrMovedAgain
	case m == nil || !now.Before(m.due):
		return Move{}, ErrUndoOver
	}
	if _, err := db.Exec(ctx, `
		UPDATE student_enrollments SET coach_user_id = NULLIF($3, '')::uuid WHERE student_id = $1::uuid AND active_period @> $2::date`,
		studentID, today.Format(time.DateOnly), m.own); err != nil {
		return Move{}, fmt.Errorf("people: undoing a change of a coach: %w", err)
	}
	_, again, err := coachOf(ctx, db, today, studentID)
	if err != nil {
		return Move{}, err
	}
	if err := audit.Append(ctx, db, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.CoachChanged,
		SubjectKind: audit.KindStudent, SubjectID: studentID, Field: "coach", Before: is.name, After: again.name}); err != nil {
		return Move{}, err
	}
	if _, err := takeMove(ctx, db, studentID); err != nil {
		return Move{}, err
	}
	open := again.id != m.before.id && again.id != ""
	if open {
		// It is the earlier change again: its message, and the person who made it.
		m.message, m.actor, m.wasMessage, m.wasActor = m.wasMessage, m.wasActor, "", ""
		m.id, m.set, m.due = uuid.NewV7().String(), again.id, now.Add(CoachUndo)
		m.coaches = append(m.coaches, is.id)
		if err := keepMove(ctx, db, now, studentID, *m); err != nil {
			return Move{}, err
		}
	}
	_, guardians, err := familyOf(ctx, db, today, studentID)
	if err != nil {
		return Move{}, err
	}
	return Move{Moved: []string{studentID}, Guardians: guardians, Coaches: nonEmpty(is.id, again.id), Open: open, Left: map[string][]string{studentID: m.coaches},
		From: map[string]string{studentID: is.id}, To: map[string]string{studentID: again.id}}, nil
}

// sendCoachNotices is the handler of JobCoachNotices: it tells the change from the coach the people concerned know of to the coach of now, and the student
// leaves the others for good (what a feature keeps of her and them ends, as the person who made the change). A change that was undone, told already or made once more since has nothing to tell here.
func (s *Service) sendCoachNotices(ctx context.Context, job jobs.Job) error {
	_, _, n := protowire.ConsumeTag(job.Payload)
	if n < 0 {
		return nil
	}
	student, m := protowire.ConsumeString(job.Payload[n:])
	if m < 0 || !isUUID(student) {
		return nil
	}
	now, today := s.clock.Now(), s.today()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := LockStudents(ctx, tx, []string{student}); err != nil {
			return err
		}
		open, err := readMove(ctx, tx, student)
		if err != nil || open == nil || now.Before(open.due) {
			return err
		}
		if _, err := takeMove(ctx, tx, student); err != nil {
			return err
		}
		actor := Actor{UserID: open.actor}
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT roles FROM users WHERE user_id = NULLIF($1, '')::uuid), 0)`, open.actor).Scan(&actor.Roles); err != nil {
			return err
		}
		if err := s.hooks.coachesLeft(ctx, tx, now, actor, map[string][]string{student: open.coaches}); err != nil {
			return err
		}
		user, is, err := coachOf(ctx, tx, today, student)
		if errors.Is(err, ErrNotFound) {
			return nil // she left within the minute: her exit tells it
		}
		if err != nil {
			return err
		}
		batch := notify.NewBatch(open.actor, now)
		if err := tellCoach(ctx, tx, today, batch, student, user, open.before, is, open.message); err != nil {
			return err
		}
		return batch.Close(ctx, tx)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	s.wake()
	return nil
}
