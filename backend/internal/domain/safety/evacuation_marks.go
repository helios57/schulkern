package safety

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

const (
	// maxMarks is how many ticks one call brings, maxReplaced how many of them one takes back.
	maxMarks    = 200
	maxReplaced = 50
	maxVisitor  = 60
)

// MarkEvacuation takes ticks, in any order. Each has an ID from its device and counts once, however often it is sent, so the call needs no key.
func (s *Attendance) MarkEvacuation(ctx context.Context, req *safetyv1.MarkEvacuationRequest) (*safetyv1.MarkEvacuationResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	if n := len(req.GetMarks()); n == 0 || n > maxMarks {
		return nil, command.Invalid("marks")
	}
	for _, m := range req.GetMarks() {
		switch {
		case !command.IsUUID(m.GetId()):
			return nil, command.Invalid("mark_id")
		case !command.IsUUID(m.GetPersonId()):
			return nil, command.Invalid("person_id")
		case m.GetState() < statePresent || m.GetState() > stateOpen:
			return nil, command.Invalid("state")
		case len(m.GetReplaces()) > maxReplaced || slices.ContainsFunc(m.GetReplaces(), func(id string) bool { return !command.IsUUID(id) }):
			return nil, command.Invalid("replaces")
		case utf8.RuneCountInString(m.GetFirstName()) > maxVisitor || utf8.RuneCountInString(m.GetLastName()) > maxVisitor:
			return nil, command.Invalid("name")
		}
	}
	marks := slices.Clone(req.GetMarks())
	slices.SortStableFunc(marks, func(a, b *safetyv1.EvacuationMark) int { return int(max(min(b.GetAgoMs()-a.GetAgoMs(), 1), -1)) })
	out := &safetyv1.MarkEvacuationResponse{}
	now := s.run.Clock.Now()
	err = pgx.BeginFunc(ctx, s.run.Pool, askingAgain(ctx, func(tx pgx.Tx) error {
		out.TooLate = nil
		a, err := byID(ctx, tx, req.GetEvacuationId(), true)
		if err != nil {
			return err
		}
		var day *onsite.Day
		changed := false
		late := map[string]bool{}
		for _, m := range marks {
			tapped, err := tappedAt(now, m.GetAgoMs())
			if err != nil {
				return err
			}
			var known bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM evacuation_marks WHERE mark_id = $1::uuid)`, m.GetId()).Scan(&known); err != nil {
				return err
			}
			if known {
				continue
			}
			if a.quiet(tapped) {
				out.TooLate = append(out.TooLate, m.GetId())
				continue
			}
			var entry, student string
			err = tx.QueryRow(ctx, `SELECT entry_id::text, coalesce(student_id::text, '') FROM evacuation_people WHERE event_id = $1::uuid AND person_id = $2::uuid`, a.id, m.GetPersonId()).Scan(&entry, &student)
			if err == pgx.ErrNoRows {
				if day == nil {
					d, err := s.onsite.On(ctx, tx, now, a.day)
					if err != nil {
						return err
					}
					day = &d
				}
				entry, err = s.addTo(ctx, tx, now, *day, a, m)
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO evacuation_marks (mark_id, entry_id, state, user_id, tapped_at, received_at, late, replaces) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5, $6, $7, $8::uuid[])`,
				m.GetId(), entry, storedState[m.GetState()], p.UserID, tapped, now, a.ended != nil, append([]string{}, m.GetReplaces()...)); err != nil {
				return err
			}
			if a.ended == nil {
				a.lastSign = later(a.lastSign, tapped)
			} else if student != "" {
				late[student] = true
			}
			changed = true
		}
		if !changed {
			return nil
		}
		if len(late) > 0 {
			list, err := readPeople(ctx, tx, a)
			if err != nil {
				return err
			}
			for _, x := range list {
				if late[x.student] {
					if err := seenLate(ctx, tx, now, a.id, x, p.UserID); err != nil {
						return err
					}
				}
			}
		}
		if err := touch(ctx, tx, a); err != nil {
			return err
		}
		return changedAlarm(ctx, tx, now, a)
	}))
	if err != nil {
		return nil, s.run.Done("ticking at the assembly point", err)
	}
	s.run.Woken()
	return out, nil
}

var storedState = map[state]string{statePresent: "PRESENT", stateMissing: "MISSING", stateNotHere: "NOT_HERE", stateOpen: "OPEN"}

// addTo puts somebody on the list who was not on it (*zusätzlich da*): a child or an adult of the school, else a visitor by the name that was typed.
func (s *Attendance) addTo(ctx context.Context, tx pgx.Tx, now time.Time, d onsite.Day, a *alarm, m *safetyv1.EvacuationMark) (string, error) {
	all, err := onsite.Everybody(ctx, tx, now, d)
	if err != nil {
		return "", err
	}
	e := onsite.Entry{Somebody: onsite.Somebody{Kind: onsite.Visitor, ID: m.GetPersonId(), First: strings.TrimSpace(m.GetFirstName()), Last: strings.TrimSpace(m.GetLastName())}}
	if i := slices.IndexFunc(all, func(x onsite.Entry) bool { return x.ID == m.GetPersonId() }); i >= 0 {
		e = all[i]
		e.Why = onsite.Plain
	} else if e.First == "" {
		return "", command.Invalid("person_id")
	}
	if err := addPerson(ctx, tx, a.id, e, added, ""); err != nil {
		return "", err
	}
	var entry string
	return entry, tx.QueryRow(ctx, `SELECT entry_id::text FROM evacuation_people WHERE event_id = $1::uuid AND person_id = $2::uuid`, a.id, e.ID).Scan(&entry)
}
