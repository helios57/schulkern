package comm_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The notes of the conferences and the short talks (slice 9B.45; REQ-CUST-COMM-028, -029; UJ-04.S95 to S97, E94, E95).

const (
	internalNote = commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_INTERNAL
	parentsNote  = commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_PARENTS
	byPhone      = commv1.ShortTalkKind_SHORT_TALK_KIND_PHONE
)

// held is a round on 4 November in which the conference about Leo took place at 08:00; now is 09:00.
func (s *site) held() (round, leo string) {
	s.t.Helper()
	round, leo = s.opened(), s.student("Leo", "Keller")
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false); err != nil {
		s.t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 11, 4, 9, 0, 0, 0, clock.Zurich))
	return round, leo
}

func (s *site) entries(email, student string) *commv1.ListConferenceNotesResponse {
	s.t.Helper()
	out, err := s.notes.ListConferenceNotes(s.as(email), &commv1.ListConferenceNotesRequest{StudentId: student})
	if err != nil {
		s.t.Fatalf("%s: %v", email, err)
	}
	return out
}

func (s *site) write(email string, e *commv1.ConferenceEntry, kind commv1.ConferenceNoteKind, text string, version int64) (int64, error) {
	out, err := s.notes.SaveConferenceNote(s.as(email), &commv1.SaveConferenceNoteRequest{IdempotencyKey: key(), BookingId: e.BookingId, TalkId: e.TalkId, Kind: kind, Text: text, RowVersion: version})
	return out.GetRowVersion(), err
}

func (s *site) mustWrite(email string, e *commv1.ConferenceEntry, kind commv1.ConferenceNoteKind, text string, version int64) int64 {
	s.t.Helper()
	v, err := s.write(email, e, kind, text, version)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

// share shares the draft of the entry at the place in the list with the readers the page names.
func (s *site) share(email, student string, at int) error {
	e := s.entries(email, student).Entries[at]
	req := &commv1.ShareConferenceNoteRequest{IdempotencyKey: key(), NoteId: e.GetDraft().GetNoteId(), RowVersion: e.GetDraft().GetRowVersion()}
	for _, r := range e.Readers {
		req.ReaderIds = append(req.ReaderIds, r.Id)
	}
	_, err := s.notes.ShareConferenceNote(s.as(email), req)
	return err
}

// may is what somebody reads and does with the newest entry about a child, in words; "-" when she is denied.
func (s *site) may(email, student string) string {
	s.t.Helper()
	out, err := s.notes.ListConferenceNotes(s.as(email), &commv1.ListConferenceNotesRequest{StudentId: student})
	if status.Code(err) == codes.PermissionDenied && status.Convert(err).Message() == "student" {
		return "-"
	}
	if err != nil {
		s.t.Fatal(err)
	}
	words := []string{"lists"}
	for _, e := range out.Entries {
		if e.TalkId != "" {
			words = append(words, "talk")
		}
		if e.MayWrite {
			words = append(words, "writes")
		}
		for _, n := range append([]*commv1.ConferenceNote{e.Internal, e.Draft}, e.Shared...) {
			if n != nil {
				words = append(words, n.Text)
			}
		}
	}
	if out.MayTalk {
		words = append(words, "talks")
	}
	return strings.Join(words, " ")
}

// received is what a guardian reads, as "Mael 08:00: text | text; …".
func (s *site) received(email string) string {
	s.t.Helper()
	out, err := s.notes.ListSharedConferenceNotes(s.as(email), &commv1.ListSharedConferenceNotesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	var all []string
	for _, c := range out.Conferences {
		var texts []string
		for _, n := range c.Notes {
			texts = append(texts, n.Text)
		}
		all = append(all, c.StudentName+" "+c.StartsAt+": "+strings.Join(texts, " | "))
	}
	return strings.Join(all, "; ")
}

func (s *site) talk(email, student string, change func(*commv1.SaveShortTalkRequest)) (*commv1.SaveShortTalkResponse, error) {
	z := s.clock.Now().In(clock.Zurich)
	req := &commv1.SaveShortTalkRequest{IdempotencyKey: key(), StudentId: student, Kind: byPhone, Day: day(z.Year(), int(z.Month()), z.Day()), StartsAt: "07:30", Text: "Anruf"}
	if change != nil {
		change(req)
	}
	if req.TalkId == "" {
		req.TalkId = key()
	}
	return s.notes.SaveShortTalk(s.as(email), req)
}

// UJ-04.S95, S96: the team writes both notes, the parents read what is shared and hear of it, and afterwards it is only added to.
func TestNotes_theWholeWay(t *testing.T) {
	s := newSite(t)
	s.opened()
	leo := s.student("Leo", "Keller")
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, false); err != nil {
		t.Fatal(err)
	}
	e := s.entries(lukas, leo).Entries[0]
	if !e.Planned || e.MayWrite || e.RoundName != "1. Elterngespräch" || !slices.Equal(e.Team, []string{"Lukas Meier"}) || !slices.Equal(e.GuardianNames, []string{"Mirjam Keller"}) {
		t.Errorf("before it: %v", e)
	}
	_, err := s.write(lukas, e, internalNote, "zu früh", 0)
	s.want("before it begins", err, codes.FailedPrecondition, "not_begun")

	s.clock.Set(time.Date(2026, 11, 4, 8, 0, 0, 0, clock.Zurich))
	inside := s.mustWrite(lukas, e, internalNote, "Intern", 0)
	first := s.mustWrite(lukas, e, parentsNote, "Für euch", 0)
	_, err = s.write(karin, e, parentsNote, "Überschrieben", 0)
	s.want("without having seen his", err, codes.Aborted, "stale")
	second := s.mustWrite(karin, e, parentsNote, "Für euch\n\nzwei", first)
	_, err = s.write(lukas, e, parentsNote, "Meines", first)
	s.want("after hers", err, codes.Aborted, "stale")
	s.eq("nothing yet", s.received(mirjam), "")
	n := len(s.told(mirjam))

	// The readers are those she saw.
	d := s.entries(lukas, leo).Entries[0]
	if d.Draft.ByName != "Karin Tobler" || d.Draft.RowVersion != second || len(d.Readers) != 1 || d.Readers[0].Name != "Mirjam Keller" {
		t.Errorf("before sharing: %v", d)
	}
	_, err = s.notes.ShareConferenceNote(s.as(lukas), &commv1.ShareConferenceNoteRequest{IdempotencyKey: key(), NoteId: d.Draft.NoteId, RowVersion: second, ReaderIds: []string{s.user(reto)}})
	s.want("other readers", err, codes.Aborted, "readers")
	_, err = s.notes.ShareConferenceNote(s.as(lukas), &commv1.ShareConferenceNoteRequest{IdempotencyKey: key(), NoteId: d.Draft.NoteId, RowVersion: first, ReaderIds: []string{s.user(mirjam)}})
	s.want("a text she did not read", err, codes.Aborted, "stale")
	_, err = s.notes.ShareConferenceNote(s.as(lukas), &commv1.ShareConferenceNoteRequest{IdempotencyKey: key(), NoteId: d.Internal.NoteId, RowVersion: inside, ReaderIds: []string{s.user(mirjam)}})
	s.want("the internal one", err, codes.PermissionDenied, "entry")
	if got := s.told(mirjam); len(got) != n {
		t.Fatalf("she heard before it was shared: %q", got[n:])
	}
	if err := s.share(lukas, leo, 0); err != nil {
		t.Fatal(err)
	}
	s.eq("shared", s.received(mirjam), "Leo 08:00: Für euch\n\nzwei")
	if got := s.told(mirjam); len(got) != n+1 || got[n] != "Gespräch zu Leo vom 04.11.2026, 08:00: Die Schule hat Notizen mit Ihnen geteilt." {
		t.Errorf("she hears %q", got[n:])
	}

	// From then on it stays as it is.
	_, err = s.write(lukas, e, parentsNote, "Doch anders", second)
	s.want("changing what is shared", err, codes.Aborted, "stale")
	more := s.mustWrite(lukas, e, parentsNote, "Nachtrag", 0)
	s.eq("an addition that is not shared", s.received(mirjam), "Leo 08:00: Für euch\n\nzwei")
	if got := s.told(mirjam); len(got) != n+1 {
		t.Errorf("an addition that is not shared tells nobody: %q", got)
	}
	// Whoever has a removed one open does not write over the next.
	if v := s.mustWrite(lukas, e, parentsNote, " \n", more); v != 0 {
		t.Errorf("removed: %d", v)
	}
	next := s.mustWrite(karin, e, parentsNote, "Nachtrag 2", 0)
	_, err = s.write(lukas, e, parentsNote, "alt", more)
	s.want("the removed one", err, codes.Aborted, "stale")
	s.mustWrite(karin, e, parentsNote, "Nachtrag 2.", next)
	if err := s.share(karin, leo, 0); err != nil {
		t.Fatal(err)
	}
	s.eq("both", s.received(mirjam), "Leo 08:00: Für euch\n\nzwei | Nachtrag 2.")
	if got := s.told(mirjam); len(got) != n+2 {
		t.Errorf("the addition: %q", got)
	}
	s.want("nothing left to share", s.share(karin, leo, 0), codes.PermissionDenied, "entry")
	_, err = s.write(lukas, e, commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_UNSPECIFIED, "x", 0)
	s.want("for whom", err, codes.InvalidArgument, "kind")
	_, err = s.write(lukas, e, internalNote, strings.Repeat("ä", 5001), inside)
	s.want("too long", err, codes.InvalidArgument, "text")
}

// UJ-04.E94: who reads and writes what, by role, by level and by relation.
func TestNotes_whoReads(t *testing.T) {
	const simon = "simon.hunziker@example.ch" // he coaches in the Orientierungsschule
	s := newSite(t)
	_, leo := s.held()
	e := s.entries(lukas, leo).Entries[0]
	s.mustWrite(lukas, e, internalNote, "INTERN", 0)
	s.mustWrite(lukas, e, parentsNote, "ENTWURF", 0)
	if _, err := s.talk(lukas, leo, nil); err != nil {
		t.Fatal(err)
	}
	all := "lists writes INTERN ENTWURF talk writes Anruf talks"
	s.eq("the coach", s.may(lukas, leo), all)
	s.eq("the school admin", s.may(karin, leo), all)
	s.eq("the secretary", s.may(andrea, leo), "lists")
	s.eq("a teacher of another level", s.may(simon, leo), "-")
	s.eq("the care staff of nowhere", s.may(claudia, leo), "-")
	for _, email := range []string{simon, kitchen} {
		s.exec(`INSERT INTO staff_places (user_id, level_id) VALUES ($1::uuid, $2::uuid)`, s.user(email), s.level(primar))
	}
	team := "lists INTERN ENTWURF talk Anruf talks"
	s.eq("a teacher of the level", s.may(simon, leo), team)
	for _, email := range []string{kitchen, mirjam, thomas, nora} {
		s.eq(email, s.may(email, leo), "-")
	}
	_, err := s.write(simon, e, internalNote, "x", 0)
	s.want("a colleague who was not there", err, codes.PermissionDenied, "entry")
	_, err = s.write(andrea, e, internalNote, "x", 0)
	s.want("the secretary writes", err, codes.PermissionDenied, "entry")
	_, err = s.talk(andrea, leo, nil)
	s.want("the secretary notes a talk", err, codes.PermissionDenied, "student")
	_, err = s.notes.GetShortTalkForm(s.as(andrea), &commv1.GetShortTalkFormRequest{StudentId: leo})
	s.want("the secretary is not asked", err, codes.PermissionDenied, "student")
	s.want("the parents share", s.shareAs(mirjam, lukas, leo), codes.PermissionDenied, "entry")
	s.want("a colleague shares", s.shareAs(simon, lukas, leo), codes.PermissionDenied, "entry")

	// About her own child she reads what a parent reads, also as the coach; whom a restriction names reads nothing.
	s.father(lukas, leo)
	s.eq("the coach is his father", s.may(lukas, leo), "-")
	_, err = s.write(lukas, e, internalNote, "x", 0)
	s.want("he writes", err, codes.PermissionDenied, "entry")
	s.eq("as a parent nothing is shared", s.received(lukas), "")

	// Whoever was in the conference reads that one alone.
	s.exec(`DELETE FROM staff_places WHERE user_id = $1::uuid`, s.user(simon))
	s.exec(`UPDATE conference_round_team SET user_id = $1::uuid WHERE student_id = $2::uuid`, s.user(simon), leo)
	s.eq("a teacher of another level who was there", s.may(simon, leo), "lists writes INTERN ENTWURF")
	_, err = s.talk(simon, leo, nil)
	s.want("he notes a talk", err, codes.PermissionDenied, "student")
}

// careNotes sets *Betreuungspersonen einer Stufe lesen die Gesprächsnotizen ihrer Stufe*.
func (s *site) careNotes(on bool) {
	s.t.Helper()
	got, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
	if err == nil {
		got.Settings.CareNotes = &on
		_, err = s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: got.Settings})
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// UJ-04.E96: the care of a level reads what she wrote herself and the conferences she was at, and with the school's setting everything about her level, from the
// list of the conferences on.
func TestNotes_theCare(t *testing.T) {
	s := newSite(t)
	round, leo := s.held()
	e := s.entries(lukas, leo).Entries[0]
	s.mustWrite(lukas, e, internalNote, "INTERN", 0)
	s.mustWrite(lukas, e, parentsNote, "ENTWURF", 0)
	if _, err := s.talk(lukas, leo, func(r *commv1.SaveShortTalkRequest) { r.StartsAt = "07:00" }); err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO staff_places (user_id, level_id) VALUES ($1::uuid, $2::uuid)`, s.user(claudia), s.level(primar))
	// listed is what the list of the conferences says about Leo.
	listed := func() string {
		out, err := s.rounds.GetConferenceRound(s.as(claudia), &commv1.GetConferenceRoundRequest{RoundId: round})
		if status.Code(err) == codes.NotFound {
			return "-"
		}
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(out.Rows, func(r *commv1.ConferenceRow) bool { return r.StudentId == leo })
		if i < 0 {
			return "without him"
		}
		if r := out.Rows[i]; r.Notes {
			return strings.TrimSpace("notes " + r.Remark)
		}
		return "no notes"
	}
	if _, err := s.rounds.SaveConferenceRemark(s.as(lukas), &commv1.SaveConferenceRemarkRequest{IdempotencyKey: key(), RoundId: round, StudentId: leo, Version: s.row(lukas, round, "Keller Leo").Version,
		Remark: "Bemerkung"}); err != nil {
		t.Fatal(err)
	}
	s.eq("as delivered", s.may(claudia, leo), "lists talks")
	s.eq("as delivered, the list", listed(), "-")
	own, err := s.talk(claudia, leo, func(r *commv1.SaveShortTalkRequest) { r.StartsAt, r.Text = "08:50", "IHRES" })
	if err != nil {
		t.Fatal(err)
	}
	s.eq("her own talk", s.may(claudia, leo), "lists talk writes IHRES talks")

	s.careNotes(true)
	s.eq("switched on", s.may(claudia, leo), "lists talk writes IHRES INTERN ENTWURF talk Anruf talks")
	s.eq("switched on, the list, without the remark of the team", listed(), "notes")
	_, err = s.write(claudia, e, internalNote, "x", 0)
	s.want("she was not there", err, codes.PermissionDenied, "entry")
	s.eq("of another level", s.may(claudia, s.norah()), "-")
	// A page from before the setting leaves it as it is, and the audit trail has the change.
	got, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got.Settings.CareNotes, got.Settings.AttachmentMaxMb = nil, 7
	saved, err := s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: got.Settings})
	if err != nil || !saved.Settings.GetCareNotes() {
		t.Errorf("a page from before the setting: %v %v", saved, err)
	}
	if n := get[int](s, `SELECT count(*)::int FROM admin_audit_log WHERE before_value LIKE '%care_notes=false%' AND after_value LIKE '%care_notes=true%'`); n != 1 {
		t.Errorf("%d entries of the audit trail", n)
	}

	s.careNotes(false)
	s.eq("switched off", s.may(claudia, leo), "lists talk writes IHRES talks")
	s.eq("switched off, the list", listed(), "-")
	s.exec(`DELETE FROM staff_places WHERE user_id = $1::uuid`, s.user(claudia))
	s.eq("she works elsewhere now", s.may(claudia, leo), "lists talk writes IHRES")
	if _, err := s.notes.RemoveShortTalk(s.as(claudia), &commv1.RemoveShortTalkRequest{IdempotencyKey: key(), TalkId: own.TalkId, RowVersion: own.RowVersion}); err != nil {
		t.Fatal(err)
	}
	s.eq("without one", s.may(claudia, leo), "-")
	s.exec(`UPDATE conference_round_team SET user_id = $1::uuid WHERE student_id = $2::uuid`, s.user(claudia), leo)
	s.eq("she was at the conference", s.may(claudia, leo), "lists writes INTERN ENTWURF")
	s.eq("the list of her own conferences", listed(), "notes Bemerkung")
}

// REQ-CUST-COMM-028: the class teacher of a class of the level reads the notes without a place entered, and no week plans by that (REQ-CUST-ACAD-098).
func TestNotes_theClassTeacher(t *testing.T) {
	const simon = "simon.hunziker@example.ch" // he coaches in the Orientierungsschule
	s := newSite(t)
	_, leo := s.held()
	s.mustWrite(lukas, s.entries(lukas, leo).Entries[0], internalNote, "INTERN", 0)
	s.eq("a teacher without a class there", s.may(simon, leo), "-")
	class := get[string](s, `SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, leo)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE class_id = $2::uuid`, s.user(lukas), class)
	s.exec(`UPDATE classes SET class_teacher_user_id = $1::uuid WHERE class_id = $2::uuid`, s.user(simon), class)
	s.eq("the class teacher", s.may(simon, leo), "lists INTERN talks")
	ctx, today := context.Background(), s.clock.Now()
	here, _, err := people.WhoIsHere(ctx, s.pool, today)
	if err != nil {
		t.Fatal(err)
	}
	team, err := dates.TeamOf(ctx, s.pool, today, s.user(simon), authz.RoleTeacher, here)
	if err != nil {
		t.Fatal(err)
	}
	if x := here[slices.IndexFunc(here, func(c people.Pupil) bool { return c.ID == leo })].ListedStudent; team.Has(x) || !team.HasClass(x) {
		t.Errorf("the team of the week plans has her %v, the class %v", team.Has(x), team.HasClass(x))
	}
}

// UJ-04.S97: the answer to the first save was lost, and the changed text takes the place of the first, also when both arrive at once. Nobody else's talk is
// reached with an ID, and what somebody else wrote since is not written over.
func TestNotes_theAnswerWasLost(t *testing.T) {
	s := newSite(t)
	leo, id := s.student("Leo", "Keller"), key()
	send := func(email, student, text string) error {
		_, err := s.talk(email, student, func(r *commv1.SaveShortTalkRequest) { r.TalkId, r.Text = id, text })
		return err
	}
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		ctx := s.as(lukas)
		wg.Go(func() {
			_, errs[i] = s.notes.SaveShortTalk(ctx, &commv1.SaveShortTalkRequest{IdempotencyKey: key(), TalkId: id, StudentId: leo, Kind: byPhone, Day: day(2026, 9, 21), StartsAt: "07:30", Text: "Erster"})
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if err := send(lukas, leo, "Zweiter"); err != nil {
		t.Fatal(err)
	}
	s.eq("one talk", s.may(lukas, leo), "lists talk writes Zweiter talks")
	s.want("somebody else with the ID", send(karin, leo, "x"), codes.PermissionDenied, "entry")
	s.want("about another child", send(lukas, s.student("Mael", "Wyss"), "x"), codes.PermissionDenied, "entry")
	v := s.entries(karin, leo).Entries[0].Draft.RowVersion
	if _, err := s.talk(karin, "", func(r *commv1.SaveShortTalkRequest) { r.TalkId, r.RowVersion, r.Text = id, v, "Ergänzt" }); err != nil {
		t.Fatal(err)
	}
	s.want("after the school admin", send(lukas, leo, "Dritter"), codes.Aborted, "stale")
	s.eq("hers stays", s.may(lukas, leo), "lists talk writes Ergänzt talks")

	// Shared and added to in another tab meanwhile: the guardian of the talk decides who reads it, so a late second save changes nothing of it.
	id = key()
	mael := s.student("Mael", "Wyss")
	with := func(email, text string) error {
		_, err := s.talk(lukas, mael, func(r *commv1.SaveShortTalkRequest) { r.TalkId, r.GuardianId, r.Text = id, s.guardian(email), text })
		return err
	}
	if err := with(sandra, "Erster"); err != nil {
		t.Fatal(err)
	}
	if err := s.shareAs(lukas, lukas, mael); err != nil {
		t.Fatal(err)
	}
	if _, err := s.notes.SaveConferenceNote(s.as(lukas), &commv1.SaveConferenceNoteRequest{IdempotencyKey: key(), TalkId: id, Kind: commv1.ConferenceNoteKind_CONFERENCE_NOTE_KIND_PARENTS, Text: "Nachtrag"}); err != nil {
		t.Fatal(err)
	}
	s.want("after it was shared", with(reto, "Dritter"), codes.Aborted, "stale")
	s.eq("she reads it", s.received(sandra), "Mael 07:30: Erster")
	s.eq("he does not", s.received(reto), "")
}

// The page makes the ID of a talk, so it may name anything: the ID of a conference is refused, and where one stands already nobody reads across.
func TestNotes_theIDOfAConference(t *testing.T) {
	s := newSite(t)
	_, leo := s.held()
	mael, e := s.student("Mael", "Wyss"), s.entries(lukas, leo).Entries[0]
	s.mustWrite(lukas, e, internalNote, "INTERN", 0)
	for _, child := range []string{leo, mael} {
		_, err := s.talk(lukas, child, func(r *commv1.SaveShortTalkRequest) { r.TalkId = e.BookingId })
		s.want("the ID of a conference", err, codes.PermissionDenied, "entry")
	}
	s.exec(`INSERT INTO conference_talks (talk_id, student_id, kind, held_at, created_at) VALUES ($1::uuid, $2::uuid, 'PHONE', $3, $3)`, e.BookingId, mael, s.clock.Now())
	s.eq("the talk has no note of the conference", s.may(karin, mael), "lists talk writes talks")
	s.exec(`UPDATE conference_talks SET student_id = $2::uuid WHERE talk_id = $1::uuid`, e.BookingId, leo)
	s.eq("both of one child", s.may(karin, leo), "lists talk writes writes INTERN talks")
}

// shareAs shares what somebody else sees.
func (s *site) shareAs(email, seenBy, student string) error {
	e := s.entries(seenBy, student).Entries[0]
	req := &commv1.ShareConferenceNoteRequest{IdempotencyKey: key(), NoteId: e.Draft.NoteId, RowVersion: e.Draft.RowVersion}
	for _, r := range e.Readers {
		req.ReaderIds = append(req.ReaderIds, r.Id)
	}
	_, err := s.notes.ShareConferenceNote(s.as(email), req)
	return err
}

// UJ-04.E95: parents who come apart read the notes of their own conference alone, a talk only the one it was held with.
func TestNotes_separatedParents(t *testing.T) {
	s := newSite(t)
	s.apart()
	id := s.opened(func(id string) {
		if err := s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Separate = true }); err != nil {
			t.Fatal(err)
		}
	})
	mael := s.student("Mael", "Wyss")
	for email, start := range map[string]string{sandra: "08:25", reto: "08:50"} {
		if _, err := s.book(email, s.slotAt(email, "Mael", start), mael, false); err != nil {
			t.Fatal(err)
		}
	}
	s.clock.Set(time.Date(2026, 11, 4, 9, 30, 0, 0, clock.Zurich))
	list := s.entries(lukas, mael).Entries // 08:50 his, 08:25 hers
	s.mustWrite(lukas, list[0], parentsNote, "für Reto", 0)
	s.mustWrite(lukas, list[1], parentsNote, "für Sandra", 0)
	for i := range 2 {
		if err := s.share(lukas, mael, i); err != nil {
			t.Fatal(err)
		}
	}
	s.eq("his", s.received(reto), "Mael 08:50: für Reto")
	s.eq("hers", s.received(sandra), "Mael 08:25: für Sandra")
	s.want("together afterwards", s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Separate = false }), codes.FailedPrecondition, "apart")

	// A talk: with nobody of them it is for nobody, with her for her.
	saved, err := s.talk(lukas, mael, func(r *commv1.SaveShortTalkRequest) { r.StartsAt = "09:10" })
	if err != nil {
		t.Fatal(err)
	}
	s.want("a talk with nobody", s.share(lukas, mael, 0), codes.FailedPrecondition, "nobody")
	if _, err := s.talk(lukas, "", func(r *commv1.SaveShortTalkRequest) {
		r.TalkId, r.RowVersion, r.GuardianId, r.StartsAt = saved.TalkId, saved.RowVersion, s.guardian(sandra), "09:10"
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.share(lukas, mael, 0); err != nil {
		t.Fatal(err)
	}
	s.eq("the talk", s.received(sandra), "Mael 09:10: Anruf; Mael 08:25: für Sandra")
	s.eq("not his", s.received(reto), "Mael 08:50: für Reto")
	// What held when it was shared holds on: a later round in which they come together opens nothing.
	s.exec(`UPDATE conference_round_students SET separate = false WHERE student_id = $1::uuid`, mael)
	s.eq("still not his", s.received(reto), "Mael 08:50: für Reto")

	// REQ-CUST-SAFE-012: whoever a restriction names reads nothing any more, and nothing is shared with him.
	s.banReto(mael)
	s.eq("a restriction names him", s.received(reto), "")
	s.mustWrite(lukas, list[0], parentsNote, "mehr", 0)
	s.want("sharing with him", s.share(lukas, mael, 1), codes.FailedPrecondition, "nobody")
}

// Parents who come together both read, also the one who was not there, never one who is only informed.
func TestNotes_together(t *testing.T) {
	s := newSite(t)
	round := s.opened()
	mael := s.student("Mael", "Wyss")
	s.graf(mael)
	if _, err := s.book(sandra, s.slotAt(sandra, "Mael", "08:00"), mael, false); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 11, 4, 9, 0, 0, 0, clock.Zurich))
	s.mustWrite(lukas, s.entries(lukas, mael).Entries[0], parentsNote, "für beide", 0)
	if err := s.share(lukas, mael, 0); err != nil {
		t.Fatal(err)
	}
	s.eq("hers", s.received(sandra), "Mael 08:00: für beide")
	s.eq("his", s.received(reto), "Mael 08:00: für beide")
	s.eq("only informed", s.received(daniel), "")
	// Apart from now on: what both read stays with both, also what is added to it.
	if err := s.child(lukas, round, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Separate = true }); err != nil {
		t.Fatal(err)
	}
	s.eq("he still reads it", s.received(reto), "Mael 08:00: für beide")
	s.mustWrite(lukas, s.entries(lukas, mael).Entries[0], parentsNote, "Nachtrag", 0)
	if err := s.share(lukas, mael, 0); err != nil {
		t.Fatal(err)
	}
	s.eq("he reads the addition", s.received(reto), "Mael 08:00: für beide | Nachtrag")
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, mael, s.guardian(reto))
	s.eq("his right ended", s.received(reto), "")
}

// UJ-04.S97: a short talk is prepared, saved, changed and removed; what is not right names its field.
func TestNotes_shortTalk(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	form, err := s.notes.GetShortTalkForm(s.as(lukas), &commv1.GetShortTalkFormRequest{StudentId: leo})
	if err != nil || form.StudentName != "Leo Keller" || form.StartsAt != "10:12" || form.Day.Day != 21 || len(form.Guardians) != 1 || form.Guardians[0].Name != "Mirjam Keller" {
		t.Fatalf("the form: %v %v", form, err)
	}
	for field, change := range map[string]func(*commv1.SaveShortTalkRequest){
		"talk_id":     func(r *commv1.SaveShortTalkRequest) { r.TalkId = "neu" },
		"text":        func(r *commv1.SaveShortTalkRequest) { r.Text = " \n " },
		"kind":        func(r *commv1.SaveShortTalkRequest) { r.Kind = 0 },
		"day":         func(r *commv1.SaveShortTalkRequest) { r.Day = day(2026, 9, 22) },
		"starts_at":   func(r *commv1.SaveShortTalkRequest) { r.StartsAt = "10:13" },
		"guardian_id": func(r *commv1.SaveShortTalkRequest) { r.GuardianId = s.guardian(reto) },
	} {
		_, err := s.talk(lukas, leo, change)
		s.want(field, err, codes.InvalidArgument, field)
	}
	saved, err := s.talk(lukas, leo, func(r *commv1.SaveShortTalkRequest) { r.GuardianId, r.StartsAt = form.Guardians[0].Id, form.StartsAt })
	if err != nil {
		t.Fatal(err)
	}
	e := s.entries(karin, leo).Entries[0]
	if e.TalkId != saved.TalkId || e.Kind != byPhone || !slices.Equal(e.GuardianNames, []string{"Mirjam Keller"}) || !slices.Equal(e.Team, []string{"Lukas Meier"}) || e.Draft.Text != "Anruf" {
		t.Errorf("the talk: %v", e)
	}
	_, err = s.write(lukas, e, parentsNote, "x", 0)
	s.want("adding to one that is not shared", err, codes.FailedPrecondition, "not_shared")
	_, err = s.write(lukas, e, internalNote, "x", 0)
	s.want("an internal note of a talk", err, codes.InvalidArgument, "kind")
	again := func(email string, version int64) (*commv1.SaveShortTalkResponse, error) {
		return s.talk(email, "", func(r *commv1.SaveShortTalkRequest) {
			r.TalkId, r.RowVersion, r.Text = saved.TalkId, version, "Zwei Zeilen"
		})
	}
	// A colleague of the level reads it, the writer and the school admin change it.
	s.exec(`INSERT INTO staff_places (user_id, level_id) VALUES ($1::uuid, $2::uuid)`, s.user(ryser), s.level(primar))
	_, err = again(ryser, saved.RowVersion)
	s.want("a colleague changes it", err, codes.PermissionDenied, "entry")
	next, err := again(karin, saved.RowVersion)
	if err != nil {
		t.Fatal(err)
	}
	_, err = again(lukas, saved.RowVersion)
	s.want("after hers", err, codes.Aborted, "stale")
	remove := func(version int64) error {
		_, err := s.notes.RemoveShortTalk(s.as(lukas), &commv1.RemoveShortTalkRequest{IdempotencyKey: key(), TalkId: saved.TalkId, RowVersion: version})
		return err
	}
	s.want("removing what she did not read", remove(saved.RowVersion), codes.Aborted, "stale")
	if err := s.share(lukas, leo, 0); err != nil {
		t.Fatal(err)
	}
	s.want("removing what is shared", remove(next.RowVersion), codes.Aborted, "stale")
	_, err = again(karin, next.RowVersion)
	s.want("changing what is shared", err, codes.Aborted, "stale")
	s.mustWrite(lukas, e, parentsNote, "Nachtrag", 0)

	if got := s.received(mirjam); !strings.Contains(got, "Leo 07:30: Zwei Zeilen") {
		t.Errorf("the only household does not read a talk with somebody else: %q", got)
	}

	other, err := s.talk(ryser, leo, func(r *commv1.SaveShortTalkRequest) { r.Kind = commv1.ShortTalkKind_SHORT_TALK_KIND_OTHER })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.notes.RemoveShortTalk(s.as(ryser), &commv1.RemoveShortTalkRequest{IdempotencyKey: key(), TalkId: other.TalkId, RowVersion: other.RowVersion}); err != nil {
		t.Error(err)
	}
	if n := len(s.entries(lukas, leo).Entries); n != 1 {
		t.Errorf("%d talks", n)
	}
}

// The texts are sealed and stand nowhere else: not in the tables, the events, the notices, the stored answers or the printed list of the round. A value that does
// not open is shown as such and never written over.
func TestNotes_sealed(t *testing.T) {
	s := newSite(t)
	id, leo := s.held()
	e := s.entries(lukas, leo).Entries[0]
	s.mustWrite(lukas, e, internalNote, "GEHEIM", 0)
	s.mustWrite(lukas, e, parentsNote, "GEHEIM", 0)
	if err := s.share(lukas, leo, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.talk(lukas, leo, func(r *commv1.SaveShortTalkRequest) { r.Text = "GEHEIM" }); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"conference_notes", "conference_talks", "domain_events", "notifications", "processed_commands", "background_jobs"} {
		if n := get[int](s, `SELECT count(*)::int FROM `+table+` x WHERE x::text LIKE '%GEHEIM%' OR x::text LIKE '%'||encode('GEHEIM', 'hex')||'%'`); n != 0 {
			t.Errorf("%s holds the text", table)
		}
	}
	if n := get[int](s, `SELECT count(*)::int FROM domain_events x WHERE x.type LIKE '%ConferenceNotesChanged' AND x::text LIKE '%'||$1||'%'`, leo); n != 0 {
		t.Error("the live event names the child")
	}
	for _, who := range []string{lukas, andrea, claudia} {
		if file, err := s.rounds.ExportConferenceRoundPdf(s.as(who), &commv1.ExportConferenceRoundPdfRequest{RoundId: id}); err == nil && strings.Contains(string(pdftest.Plain(file.Data)), "GEHEIM") {
			t.Errorf("the list of %s holds a note", who)
		}
	}
	// The internal note under the place of the shared one.
	s.exec(`UPDATE conference_notes n SET text_sealed = (SELECT text_sealed FROM conference_notes WHERE kind = 'PARENTS' AND booking_id = n.booking_id) WHERE kind = 'INTERNAL'`)
	got := s.entries(lukas, leo).Entries
	n := got[slices.IndexFunc(got, func(x *commv1.ConferenceEntry) bool { return x.BookingId != "" })].Internal
	if !n.Unreadable || n.Text != "" {
		t.Errorf("a value of another place: %v", n)
	}
	_, err := s.write(lukas, e, internalNote, "neu", n.RowVersion)
	s.want("writing over it", err, codes.FailedPrecondition, "unreadable")
}

// Two people who write the first note at the same time: one is stored, the other hears that she did not see it.
func TestNotes_race(t *testing.T) {
	s := newSite(t)
	_, leo := s.held()
	e := s.entries(lukas, leo).Entries[0]
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		who := []string{lukas, karin}[i%2]
		ctx := s.as(who)
		wg.Go(func() {
			_, errs[i] = s.notes.SaveConferenceNote(ctx, &commv1.SaveConferenceNoteRequest{IdempotencyKey: key(), BookingId: e.BookingId, Kind: internalNote, Text: who})
		})
	}
	wg.Wait()
	stored := 0
	for _, err := range errs {
		switch {
		case err == nil:
			stored++
		case status.Code(err) != codes.Aborted:
			t.Error(err)
		}
	}
	if stored != 1 {
		t.Errorf("%d of them were stored", stored)
	}
}

// The notes and the talks stay beyond the school year and go with the child.
func TestNotes_retention(t *testing.T) {
	s := newSite(t)
	_, leo := s.held()
	s.mustWrite(lukas, s.entries(lukas, leo).Entries[0], internalNote, "Intern", 0)
	norah := s.norah()
	for _, x := range []string{leo, norah} {
		if _, err := s.talk(karin, x, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows := func() int {
		if err := comm.Retention(context.Background(), s.pool, time.Date(2027, 7, 10, 3, 30, 0, 0, clock.Zurich)); err != nil {
			t.Fatal(err)
		}
		return get[int](s, `SELECT ((SELECT count(*) FROM conference_notes) + (SELECT count(*) FROM conference_talks))::int`)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2028-07-01')`)
	if n := rows(); n != 5 {
		t.Errorf("after the year %d of 5 are there", n)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-06-01') WHERE student_id = $1::uuid`, leo)
	if n := rows(); n != 2 {
		t.Errorf("after Leo has left %d of the 2 about Norah are there", n)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-06-01') WHERE student_id = $1::uuid`, norah)
	if n := rows(); n != 0 {
		t.Errorf("%d stay about a child of whom there is a talk alone", n)
	}
}
