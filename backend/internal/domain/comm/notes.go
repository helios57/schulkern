package comm

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// What was said in a conference with parents, and the short talks nobody planned (slice 9B.45; REQ-CUST-COMM-028, -029; UJ-04.S95 to S97, E94, E95). A text is
// sealed and leaves the server only in the answers of ConferenceNoteService. Who reads and writes is asked of noteSight, who of the parents reads of
// noteReaders, both at every call.

const (
	noteInternal = "INTERNAL"
	noteParents  = "PARENTS"
)

// errNoKeys: without a key no note could be sealed.
var errNoKeys = errors.New("SCHULKERN_FIELD_KEYS is missing: the notes of a conference cannot be sealed")

// note is a stored note; text is empty with unreadable, when the stored value does not open.
type note struct {
	id, kind, text, by string
	writer             string // the account of by
	unreadable, shared bool
	at                 time.Time // written, or shared
	version            int64
}

func (n *note) wire() *commv1.ConferenceNote {
	if n == nil {
		return nil
	}
	day := dayOf(n.at)
	return &commv1.ConferenceNote{NoteId: n.id, Text: n.text, Unreadable: n.unreadable, ByName: n.by, Day: wireDay(&day), At: hourOf(n.at), RowVersion: n.version}
}

// entry is a booked conference or a short talk (kind) about a child.
type entry struct {
	id, student, kind string
	at                time.Time
	round             string
	// apart: the parents come to a conference each. It is what holds for the child now, and once something is shared what held then.
	apart bool
	// people are the accounts of whoever was there from the school, of a talk of its writer; came those of the guardians.
	people, team, came, names []string
	guardian                  string
	notes                     []note
}

func (e entry) talk() bool { return e.kind != "" }

// ref names an entry: the page of a talk makes its ID, so the ID alone does not keep it apart from a booking.
type ref struct {
	id   string
	talk bool
}

func (e entry) ref() ref { return ref{e.id, e.talk()} }

func (e entry) begun(now time.Time) bool { return !e.at.After(now) }

// open is the note of a kind that is not shared, nil for none.
func (e entry) open(kind string) *note {
	if i := slices.IndexFunc(e.notes, func(n note) bool { return n.kind == kind && !n.shared }); i >= 0 {
		return &e.notes[i]
	}
	return nil
}

func (e entry) hasShared() bool {
	return slices.ContainsFunc(e.notes, func(n note) bool { return n.shared })
}

const selectEntries = `
	SELECT b.booking_id::text AS id, b.student_id::text, '' AS kind, lower(s.period) AS at, coalesce(r.name, ''), coalesce(b.notes_apart, c.separate_parents),
	       ARRAY(SELECT w.user_id::text FROM conference_people(c.series_id) w ORDER BY w.place, w.user_id),
	       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM conference_people(c.series_id) w JOIN users u ON u.user_id = w.user_id ORDER BY w.place, w.user_id),
	       ARRAY(SELECT a.user_id::text FROM conference_booking_attendees a JOIN users u USING (user_id) WHERE a.booking_id = b.booking_id ORDER BY u.last_name, u.first_name, a.user_id),
	       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM conference_booking_attendees a JOIN users u USING (user_id) WHERE a.booking_id = b.booking_id ORDER BY u.last_name, u.first_name, a.user_id),
	       ''
	FROM conference_bookings b JOIN conference_slots s USING (slot_id) JOIN conference_series c USING (series_id) LEFT JOIN conference_rounds r ON r.round_id = c.round_id
	WHERE b.status = 'CONFIRMED' AND b.student_id = ANY($1::uuid[]) AND ($2::uuid IS NULL OR b.booking_id = $2::uuid)
	UNION ALL
	SELECT t.talk_id::text, t.student_id::text, t.kind, t.held_at, '',
	       CASE WHEN EXISTS (SELECT 1 FROM conference_notes n WHERE n.talk_id = t.talk_id AND n.shared_at IS NOT NULL) THEN t.apart
	            ELSE coalesce((SELECT x.separate FROM conference_round_students x JOIN conference_rounds r USING (round_id) WHERE x.student_id = t.student_id ORDER BY r.created_at DESC, r.round_id DESC LIMIT 1),
	                          (SELECT separate_conferences FROM comm_settings), true) END,
	       ARRAY(SELECT u.user_id::text FROM users u WHERE u.user_id = t.created_by), ARRAY(SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = t.created_by),
	       ARRAY(SELECT g.user_id::text FROM guardians g WHERE g.guardian_id = t.guardian_id),
	       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = t.guardian_id), coalesce(t.guardian_id::text, '')
	FROM conference_talks t WHERE t.student_id = ANY($1::uuid[]) AND ($2::uuid IS NULL OR t.talk_id = $2::uuid)
	ORDER BY at DESC, id DESC`

// entries reads the conferences and talks about children with their notes, the newest first; id narrows them to one.
func (s *Service) entries(ctx context.Context, tx pgx.Tx, students []string, id *string) ([]entry, error) {
	rows, err := tx.Query(ctx, selectEntries, students, id)
	if err != nil {
		return nil, err
	}
	at := map[ref]int{}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (e entry, err error) {
		err = r.Scan(&e.id, &e.student, &e.kind, &e.at, &e.round, &e.apart, &e.people, &e.team, &e.came, &e.names, &e.guardian)
		return e, err
	})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, e := range list {
		ids[i], at[e.ref()] = e.id, i
	}
	rows, err = tx.Query(ctx, `
		SELECT n.note_id::text, coalesce(n.booking_id, n.talk_id)::text, n.talk_id IS NOT NULL, n.student_id::text, n.kind, n.place, n.text_sealed, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(n.written_by::text, ''),
		       n.shared_at IS NOT NULL, coalesce(n.shared_at, n.written_at), n.row_version
		FROM conference_notes n LEFT JOIN users u ON u.user_id = n.written_by
		WHERE n.booking_id = ANY($1::uuid[]) OR n.talk_id = ANY($1::uuid[]) ORDER BY n.shared_at NULLS LAST, n.note_id`, ids)
	if err != nil {
		return nil, err
	}
	var n note
	var of ref
	var student, place string
	var sealed []byte
	_, err = pgx.ForEachRow(rows, []any{&n.id, &of.id, &of.talk, &student, &n.kind, &place, &sealed, &n.by, &n.writer, &n.shared, &n.at, &n.version}, func() error {
		plain, err := s.FieldKeys.Open(sealed, crypto.AAD(student, place))
		n.text, n.unreadable = string(plain), err != nil
		if i, ok := at[of]; ok {
			list[i].notes = append(list[i].notes, n)
		}
		return nil
	})
	return list, err
}

// noteReader is a guardian who reads what is shared.
type noteReader struct{ user, name string }

// noteReaders says who of the parents reads what is shared of each entry: everybody who may confer about the child (may_confer), or when the parents come apart
// the household that was there; a talk with nobody of them goes to a child's only household. Whoever a pickup restriction names reads nothing (REQ-CUST-SAFE-012).
func noteReaders(ctx context.Context, db querier, today time.Time, list []entry) (map[ref][]noteReader, error) {
	together, apart := map[string]bool{}, map[string]bool{}
	for _, e := range list {
		together[e.student], apart[e.student] = false, true
	}
	all, err := parties(ctx, db, today, together)
	if err != nil {
		return nil, err
	}
	each, err := parties(ctx, db, today, apart)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT DISTINCT u.user_id::text, u.first_name || ' ' || u.last_name FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u USING (user_id) WHERE sg.student_id = ANY($1::uuid[])`, keys(together))
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var user, name string
	if _, err := pgx.ForEachRow(rows, []any{&user, &name}, func() error { names[user] = name; return nil }); err != nil {
		return nil, err
	}
	out := map[ref][]noteReader{}
	for _, e := range list {
		from := all[e.student]
		if e.apart {
			from = each[e.student]
		}
		for _, p := range from {
			if e.apart && !p.meets(e.came) && (len(from) > 1 || len(e.came) > 0) {
				continue
			}
			for _, u := range p.users {
				out[e.ref()] = append(out[e.ref()], noteReader{u, names[u]})
			}
		}
	}
	return out, nil
}

// noteSight is what somebody of the school may do with the notes about a child. It is asked at every call.
//
//   - The team of the child's level (dates.Team, and the class teacher of a class there), her coach or the deputy of today and the school admin read every note
//     and write down short talks. The care of the level writes them down too, and reads those of others only with the school's setting (care_notes).
//   - Whoever was in a conference from the school reads and writes its notes, the school admin those of every one.
//   - A short talk is read, changed, shared and removed by its writer, and changed, shared and removed by the coach or her deputy and the school admin.
//   - The secretary, and whoever is in the team of a conference alone, know which conferences took place.
//   - About her own child, and one a pickup restriction keeps from her, nobody reads anything here (people.OwnChildren).
type noteSight struct {
	user, student, name string
	reads, admin, coach bool
	// talks: she may write down a talk; lists: she knows which conferences took place.
	talks, lists bool
}

// there: she was at the conference, or wrote the talk down.
func (x noteSight) there(e entry) bool { return slices.Contains(e.people, x.user) }

func (x noteSight) opens(e entry) bool { return x.reads || x.there(e) }

func (x noteSight) writes(e entry) bool { return x.admin || x.there(e) || e.talk() && x.coach }

// onlyCare: of a level she belongs to its care, not to its teachers.
func onlyCare(p session.Principal) bool {
	return p.Roles.Has(authz.RoleCareStaff) && !p.Roles.Has(authz.RoleTeacher)
}

// careReads is the school's setting: the care of a level reads the notes about its children.
func careReads(ctx context.Context, db querier) (on bool, err error) {
	return on, db.QueryRow(ctx, `SELECT care_notes FROM comm_settings`).Scan(&on)
}

func (s *Service) noteSight(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student string) (noteSight, error) {
	x := noteSight{user: p.UserID, student: student}
	if !isUUID(student) || p.Roles&(authz.RoleTeacher|authz.RoleCareStaff|authz.Office) == 0 {
		return x, denied("student")
	}
	today := dayOf(now)
	here, _, err := people.WhoIsHere(ctx, tx, today)
	if err != nil {
		return x, err
	}
	i := slices.IndexFunc(here, func(c people.Pupil) bool { return c.ID == student })
	if i < 0 {
		return x, denied("student")
	}
	own, err := people.OwnChildren(ctx, tx, today, p.UserID)
	if err != nil {
		return x, err
	}
	if own[student] {
		return x, denied("student")
	}
	team, err := dates.TeamOf(ctx, tx, today, p.UserID, p.Roles, here)
	if err != nil {
		return x, err
	}
	x.name = here[i].FirstName + " " + here[i].LastName
	x.admin, x.coach = isAdmin(p), team.ActsAsCoach(student)
	x.talks = x.admin || x.coach || team.Has(here[i].ListedStudent) || team.HasClass(here[i].ListedStudent)
	if x.reads = x.talks; x.reads && onlyCare(p) && !x.admin {
		if x.reads, err = careReads(ctx, tx); err != nil {
			return x, err
		}
	}
	if x.lists = x.reads || isOffice(p); !x.lists {
		var wrote bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM conference_round_team WHERE student_id = $1::uuid AND user_id = $2::uuid)
			    OR EXISTS (SELECT 1 FROM conference_bookings b JOIN conference_slots s USING (slot_id), conference_people(s.series_id) w WHERE b.student_id = $1::uuid AND b.status = 'CONFIRMED' AND w.user_id = $2::uuid),
			       EXISTS (SELECT 1 FROM conference_talks WHERE student_id = $1::uuid AND created_by = $2::uuid)`,
			student, p.UserID).Scan(&x.lists, &wrote)
		if err == nil && !x.lists && !x.talks && !wrote {
			err = denied("student")
		}
	}
	return x, err
}

var talkKinds = map[commv1.ShortTalkKind]string{
	commv1.ShortTalkKind_SHORT_TALK_KIND_PHONE:     "PHONE",
	commv1.ShortTalkKind_SHORT_TALK_KIND_IN_PERSON: "IN_PERSON",
	commv1.ShortTalkKind_SHORT_TALK_KIND_EMAIL:     "EMAIL",
	commv1.ShortTalkKind_SHORT_TALK_KIND_OTHER:     "OTHER",
}

func wireTalkKind(kind string) commv1.ShortTalkKind {
	for k, v := range talkKinds {
		if v == kind {
			return k
		}
	}
	return commv1.ShortTalkKind_SHORT_TALK_KIND_UNSPECIFIED
}

// NoteService implements ConferenceNoteService.
type NoteService struct {
	commv1.UnimplementedConferenceNoteServiceServer
	*Service
}

// ListConferenceNotes lists the conferences and talks about a child for the school.
func (s NoteService) ListConferenceNotes(ctx context.Context, req *commv1.ListConferenceNotesRequest) (*commv1.ListConferenceNotesResponse, error) {
	out := &commv1.ListConferenceNotesResponse{}
	return out, s.read(ctx, "listing the notes about a child", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		x, err := s.noteSight(ctx, tx, p, now, req.GetStudentId())
		if err != nil {
			return err
		}
		list, err := s.entries(ctx, tx, []string{x.student}, nil)
		if err != nil {
			return err
		}
		who, err := noteReaders(ctx, tx, dayOf(now), list)
		if err != nil {
			return err
		}
		out.StudentName, out.MayTalk = x.name, x.talks
		for _, e := range list {
			if !x.opens(e) && (e.talk() || !x.lists) {
				continue
			}
			day := dayOf(e.at)
			w := &commv1.ConferenceEntry{Kind: wireTalkKind(e.kind), Day: wireDay(&day), StartsAt: hourOf(e.at), Planned: !e.begun(now), RoundName: e.round, Team: e.team, GuardianNames: e.names,
				GuardianId: e.guardian, MayWrite: e.begun(now) && x.writes(e)}
			if e.talk() {
				w.TalkId = e.id
			} else {
				w.BookingId = e.id
			}
			if x.opens(e) {
				w.Internal, w.Draft = e.open(noteInternal).wire(), e.open(noteParents).wire()
				for _, n := range e.notes {
					if n.shared {
						w.Shared = append(w.Shared, n.wire())
					}
				}
			}
			if w.MayWrite {
				for _, r := range who[e.ref()] {
					w.Readers = append(w.Readers, &commv1.ConferenceNotePerson{Id: r.user, Name: r.name})
				}
			}
			out.Entries = append(out.Entries, w)
		}
		return nil
	})
}

// ListSharedConferenceNotes lists what was shared with a guardian.
func (s NoteService) ListSharedConferenceNotes(ctx context.Context, _ *commv1.ListSharedConferenceNotesRequest) (*commv1.ListSharedConferenceNotesResponse, error) {
	out := &commv1.ListSharedConferenceNotesResponse{}
	return out, s.read(ctx, "listing the shared notes", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		mine, err := ownChildren(ctx, tx, dayOf(now), p.UserID)
		if err != nil || len(mine) == 0 {
			return err
		}
		list, err := s.entries(ctx, tx, keys(mine), nil)
		if err != nil {
			return err
		}
		who, err := noteReaders(ctx, tx, dayOf(now), list)
		if err != nil {
			return err
		}
		first := map[string]string{}
		rows, err := tx.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[])`, keys(mine))
		if err != nil {
			return err
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { first[id] = name; return nil }); err != nil {
			return err
		}
		for _, e := range list {
			if !e.hasShared() || !slices.ContainsFunc(who[e.ref()], func(r noteReader) bool { return r.user == p.UserID }) {
				continue
			}
			day := dayOf(e.at)
			w := &commv1.SharedConference{StudentName: first[e.student], Kind: wireTalkKind(e.kind), Day: wireDay(&day), StartsAt: hourOf(e.at), RoundName: e.round, Team: e.team}
			for _, n := range e.notes {
				if n.shared {
					w.Notes = append(w.Notes, n.wire())
				}
			}
			out.Conferences = append(out.Conferences, w)
		}
		return nil
	})
}

// GetShortTalkForm is what a new talk begins with.
func (s NoteService) GetShortTalkForm(ctx context.Context, req *commv1.GetShortTalkFormRequest) (*commv1.GetShortTalkFormResponse, error) {
	out := &commv1.GetShortTalkFormResponse{}
	return out, s.read(ctx, "reading the form of a talk", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		x, err := s.noteSight(ctx, tx, p, now, req.GetStudentId())
		if err == nil && !x.talks {
			err = denied("student")
		}
		if err != nil {
			return err
		}
		day := dayOf(now)
		out.StudentName, out.Day, out.StartsAt = x.name, wireDay(&day), hourOf(now)
		rows, err := tx.Query(ctx, `
			SELECT g.guardian_id::text, u.first_name || ' ' || u.last_name FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u USING (user_id)
			WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date ORDER BY u.last_name, u.first_name, g.guardian_id`, x.student, iso(day))
		if err != nil {
			return err
		}
		out.Guardians, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.ConferenceNotePerson, error) {
			w := &commv1.ConferenceNotePerson{}
			return w, r.Scan(&w.Id, &w.Name)
		})
		return err
	})
}
