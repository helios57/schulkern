package comm

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// Writing, sharing and removing the notes (UJ-04.S95 to S97, E94, E95). Every change holds the slot of the conference or the talk, so two people never write
// at once, and a version that is not the stored one is refused: the page then shows both texts.

// KindConferenceNotes tells the parents that there are notes of a conference or a talk for them (After its time). It holds nothing of them.
const KindConferenceNotes = "comm.conference_notes"

// written holds a conference or a talk for a change by somebody who may write there; anything else is PERMISSION_DENIED "entry", also an unknown one.
func (s *Service) written(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, booking, talk string) (e entry, err error) {
	id, sql := booking, `SELECT b.student_id::text FROM conference_bookings b JOIN conference_slots s USING (slot_id) WHERE b.booking_id = $1::uuid FOR UPDATE OF s`
	if talk != "" {
		id, sql = talk, `SELECT student_id::text FROM conference_talks WHERE talk_id = $1::uuid FOR UPDATE`
	}
	if !isUUID(id) || booking != "" && talk != "" {
		return e, denied("entry")
	}
	var student string
	if err := tx.QueryRow(ctx, sql, id).Scan(&student); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = denied("entry")
		}
		return e, err
	}
	x, err := s.noteSight(ctx, tx, p, now, student)
	if status.Code(err) == codes.PermissionDenied {
		return e, denied("entry")
	}
	if err != nil {
		return e, err
	}
	list, err := s.entries(ctx, tx, []string{student}, &id)
	switch {
	case err != nil:
		return e, err
	case len(list) == 0 || !x.writes(list[0]):
		return e, denied("entry")
	case !list[0].begun(now):
		return e, refused("not_begun")
	}
	return list[0], nil
}

// is reports whether the caller had the stored note open; 0 means there was none.
func (n *note) is(version int64) error {
	switch {
	case n == nil && version == 0:
		return nil
	case n == nil || n.version != version:
		return errStale()
	case n.unreadable:
		return refused("unreadable")
	}
	return nil
}

// put writes the text of a note, a new one with old nil, and returns its version.
func (s *Service) put(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, e entry, kind, text string, old *note) (version int64, err error) {
	id := uuid.NewV7().String()
	if old != nil {
		id = old.id
	}
	sealed, err := s.FieldKeys.Seal([]byte(text), crypto.AAD(e.student, "conference_note/"+id))
	if err != nil {
		return 0, err
	}
	column := "booking_id"
	if e.talk() {
		column = "talk_id"
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO conference_notes (note_id, student_id, `+column+`, kind, text_sealed, written_by, written_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6::uuid, $7)
		ON CONFLICT (note_id) DO UPDATE SET text_sealed = excluded.text_sealed, written_by = excluded.written_by, written_at = excluded.written_at, row_version = excluded.row_version
		RETURNING row_version`, id, e.student, e.id, kind, sealed, p.UserID, now).Scan(&version)
	return version, err
}

// noteLive tells the open pages of the school, and of the parents who read, that something changed.
func noteLive(ctx context.Context, tx pgx.Tx, now time.Time, id string, accounts ...string) error {
	return announce(ctx, tx, now, id, &commv1.ConferenceNotesChanged{}, accounts, scopeTeachers, events.ScopeCare, scopeOffice)
}

// SaveConferenceNote saves a note of a conference, or what is added to something shared.
func (s NoteService) SaveConferenceNote(ctx context.Context, req *commv1.SaveConferenceNoteRequest) (*commv1.SaveConferenceNoteResponse, error) {
	out := &commv1.SaveConferenceNoteResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveConferenceNote", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text := paragraphs(req.GetText())
		if tooLong(text, maxText) {
			return invalid("text")
		}
		e, err := s.written(ctx, tx, p, now, req.GetBookingId(), req.GetTalkId())
		if err != nil {
			return err
		}
		kind := noteParents
		switch {
		case req.GetKind() == commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_INTERNAL && !e.talk():
			kind = noteInternal
		case req.GetKind() != commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_PARENTS:
			return invalid("kind")
		case e.talk() && !e.hasShared():
			return refused("not_shared")
		}
		old := e.open(kind)
		if err := old.is(req.GetRowVersion()); err != nil {
			return err
		}
		switch {
		case text != "":
			if out.RowVersion, err = s.put(ctx, tx, p, now, e, kind, text, old); err != nil {
				return err
			}
		case old != nil:
			if _, err := tx.Exec(ctx, `DELETE FROM conference_notes WHERE note_id = $1::uuid`, old.id); err != nil {
				return err
			}
		}
		return noteLive(ctx, tx, now, e.id)
	})
}

// ShareConferenceNote shares a note with the parents whom the caller saw, and tells them.
func (s NoteService) ShareConferenceNote(ctx context.Context, req *commv1.ShareConferenceNoteRequest) (*commv1.ShareConferenceNoteResponse, error) {
	out := &commv1.ShareConferenceNoteResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "ShareConferenceNote", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if !isUUID(req.GetNoteId()) {
			return denied("entry")
		}
		var booking, talk string
		err := tx.QueryRow(ctx, `SELECT coalesce(booking_id::text, ''), coalesce(talk_id::text, '') FROM conference_notes WHERE note_id = $1::uuid AND kind = 'PARENTS'`, req.GetNoteId()).Scan(&booking, &talk)
		if errors.Is(err, pgx.ErrNoRows) {
			return denied("entry")
		}
		if err != nil {
			return err
		}
		e, err := s.written(ctx, tx, p, now, booking, talk)
		if err != nil {
			return err
		}
		n := e.open(noteParents)
		if n == nil || n.id != req.GetNoteId() {
			return errStale()
		}
		if err := n.is(req.GetRowVersion()); err != nil {
			return err
		}
		who, err := noteReaders(ctx, tx, dayOf(now), []entry{e})
		if err != nil {
			return err
		}
		var to []string
		for _, r := range who[e.ref()] {
			to = append(to, r.user)
		}
		if len(to) == 0 {
			return refused("nobody")
		}
		slices.Sort(to)
		shown := to
		if kept := people.KeptBack(ctx); len(kept) > 0 {
			// Whom a pickup restriction keeps from the caller the page did not name to her either; they are told all the same.
			hidden, err := accountsOf(ctx, tx, kept)
			if err != nil {
				return err
			}
			shown = slices.DeleteFunc(slices.Clone(to), func(u string) bool { return slices.Contains(hidden, u) })
		}
		if seen := slices.Sorted(slices.Values(req.GetReaderIds())); !slices.Equal(seen, shown) {
			return status.Error(codes.Aborted, "readers")
		}
		// Who reads stays as it is now, also when the parents of the child come together or apart later.
		keep := `UPDATE conference_bookings SET notes_apart = $2 WHERE booking_id = $1::uuid`
		if e.talk() {
			keep = `UPDATE conference_talks SET apart = $2 WHERE talk_id = $1::uuid`
		}
		if _, err := tx.Exec(ctx, keep, e.id, e.apart); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE conference_notes SET shared_by = $2::uuid, shared_at = $3, row_version = nextval('conference_note_versions') WHERE note_id = $1::uuid`, n.id, p.UserID, now); err != nil {
			return err
		}
		batch := notify.NewBatch(p.UserID, now)
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindConferenceNotes, SubjectKind: notify.SubjectStudent, SubjectID: e.student, RelatedID: e.id, Params: notify.Params{After: stamp(e.at)}}, to...); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		return noteLive(ctx, tx, now, e.id, to...)
	})
}

// accountsOf reads the accounts of the guardians of children.
func accountsOf(ctx context.Context, tx pgx.Tx, students []string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = ANY($1::uuid[]) AND g.user_id IS NOT NULL`, students)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ownTalk is the talk with the ID that the page of the caller made, when it is stored already: the answer to its first save was lost, and what she sends now
// takes the place of that one. ABORTED "stale" when somebody else wrote since, or when it is shared. Two saves of one ID run one after the other.
func (s *Service) ownTalk(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id, student string) (e entry, old *note, err error) {
	e = entry{id: id, student: student}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, id); err != nil {
		return e, nil, err
	}
	var known, booking bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_talks WHERE talk_id = $1::uuid), EXISTS (SELECT 1 FROM conference_bookings WHERE booking_id = $1::uuid)`, id).Scan(&known, &booking); err != nil {
		return e, nil, err
	}
	if booking {
		return e, nil, denied("entry") // the ID of a conference is never the one of a talk
	}
	if !known {
		return e, nil, nil
	}
	if e, err = s.written(ctx, tx, p, now, "", id); err != nil {
		return e, nil, err
	}
	if e.student != student || !slices.Contains(e.people, p.UserID) {
		return e, nil, denied("entry")
	}
	if e.hasShared() {
		return e, nil, errStale() // from then on it is only added to
	}
	if old = e.open(noteParents); old == nil || old.writer != p.UserID {
		return e, nil, errStale()
	}
	return e, old, old.is(old.version)
}

// SaveShortTalk saves a short talk.
func (s NoteService) SaveShortTalk(ctx context.Context, req *commv1.SaveShortTalkRequest) (*commv1.SaveShortTalkResponse, error) {
	out := &commv1.SaveShortTalkResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveShortTalk", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		var e entry
		var old *note
		if req.GetRowVersion() == 0 {
			x, err := s.noteSight(ctx, tx, p, now, req.GetStudentId())
			if err == nil && !x.talks {
				err = denied("student")
			}
			if err != nil {
				return err
			}
			if !isUUID(req.GetTalkId()) {
				return invalid("talk_id")
			}
			if e, old, err = s.ownTalk(ctx, tx, p, now, req.GetTalkId(), req.GetStudentId()); err != nil {
				return err
			}
		} else {
			var err error
			if e, err = s.written(ctx, tx, p, now, "", req.GetTalkId()); err != nil {
				return err
			}
			if e.hasShared() {
				return errStale() // from then on it is only added to
			}
			old = e.open(noteParents)
			if err := old.is(req.GetRowVersion()); err != nil {
				return err
			}
		}
		text := paragraphs(req.GetText())
		if text == "" || tooLong(text, maxText) {
			return invalid("text")
		}
		if e.kind = talkKinds[req.GetKind()]; e.kind == "" {
			return invalid("kind")
		}
		day, ok := parseDay(req.GetDay())
		if !ok || day.After(dayOf(now)) {
			return invalid("day")
		}
		if !isClock(req.GetStartsAt()) {
			return invalid("starts_at")
		}
		t, _ := time.Parse("15:04", req.GetStartsAt())
		e.at = time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, clock.Zurich)
		if e.at.After(now) {
			return invalid("starts_at")
		}
		if g := req.GetGuardianId(); g != "" && g != e.guardian {
			if !isUUID(g) {
				return invalid("guardian_id")
			}
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid AND valid_period @> $3::date)`, e.student, g, iso(dayOf(now))).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return invalid("guardian_id")
			}
		}
		stored, err := tx.Exec(ctx, `
			INSERT INTO conference_talks (talk_id, student_id, kind, held_at, guardian_id, created_by, created_at) VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, '')::uuid, $6::uuid, $7)
			ON CONFLICT (talk_id) DO UPDATE SET kind = excluded.kind, held_at = excluded.held_at, guardian_id = excluded.guardian_id
			WHERE conference_talks.student_id = excluded.student_id`, e.id, e.student, e.kind, e.at, req.GetGuardianId(), p.UserID, now)
		if err != nil {
			return err
		}
		if stored.RowsAffected() == 0 {
			return denied("entry") // the ID of a talk about a child who is kept from the caller
		}
		out.TalkId = e.id
		if out.RowVersion, err = s.put(ctx, tx, p, now, e, noteParents, text, old); err != nil {
			return err
		}
		return noteLive(ctx, tx, now, e.id)
	})
}

// RemoveShortTalk removes a talk that is not shared.
func (s NoteService) RemoveShortTalk(ctx context.Context, req *commv1.RemoveShortTalkRequest) (*commv1.RemoveShortTalkResponse, error) {
	out := &commv1.RemoveShortTalkResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RemoveShortTalk", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		e, err := s.written(ctx, tx, p, now, "", req.GetTalkId())
		if err != nil {
			return err
		}
		if n := e.open(noteParents); e.hasShared() || n == nil || n.version != req.GetRowVersion() {
			return errStale()
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conference_talks WHERE talk_id = $1::uuid`, e.id); err != nil {
			return err
		}
		return noteLive(ctx, tx, now, e.id)
	})
}
