package comm_test

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A teacher who is away and the colleague who reads for her (slice 8A.4; REQ-CUST-COMM-014; UJ-04.S8) on a clone of the fixtures.

const (
	autoRuth = "Lukas Meier: Ich bin bis 12.11.2026 abwesend. Ruth Ammann vertritt mich, liest mit und antwortet dir."
	question = "Mirjam Keller: Darf Leo danach direkt nach Hause?"
)

type setAway = func(*commv1.SetOutOfOfficeRequest)

// away enters an absence of the teacher from a November day to another one, or what change makes of it.
func (s *site) away(teacher, delegate string, first, last int, change setAway) (*commv1.SetOutOfOfficeResponse, error) {
	s.t.Helper()
	req := &commv1.SetOutOfOfficeRequest{IdempotencyKey: key(), Absence: &commv1.Absence{FirstDay: day(2026, 11, first), LastDay: day(2026, 11, last), DelegateId: s.user(delegate)}}
	if change != nil {
		change(req)
	}
	return s.messages.SetOutOfOffice(s.as(teacher), req)
}

func (s *site) mustAway(teacher, delegate string, first, last int, change setAway) {
	s.t.Helper()
	out, err := s.away(teacher, delegate, first, last, change)
	if err != nil || out.DelegateAway != nil {
		s.t.Fatal(out.GetDelegateAway(), err)
	}
}

// absent reads the absences of a teacher.
func (s *site) absent(teacher string) []*commv1.Absence {
	s.t.Helper()
	have, err := s.messages.GetOutOfOffice(s.as(teacher), &commv1.GetOutOfOfficeRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return have.Absences
}

// of makes a request one about the first absence of the teacher.
func (s *site) of(teacher string, more ...setAway) setAway {
	s.t.Helper()
	a := s.absent(teacher)[0]
	return func(r *commv1.SetOutOfOfficeRequest) {
		r.Absence.Id, r.Absence.Version = a.Id, a.Version
		for _, f := range more {
			f(r)
		}
	}
}

func remove(r *commv1.SetOutOfOfficeRequest) { r.Remove = true }
func anyway(r *commv1.SetOutOfOfficeRequest) { r.Anyway = true }
func saying(text string) setAway {
	return func(r *commv1.SetOutOfOfficeRequest) { r.Absence.Reply = text }
}

// UJ-04.S8: the colleague reads and answers what reaches the teacher in these days, and nothing from before or after.
func TestAway_aColleagueReadsAndAnswers(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(november(2, 9, 0))
	running := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Leo schläft schlecht. Das ist nur für dich.")
	s.run()
	s.mustAway(lukas, ruth, 9, 12, nil)
	s.wantTold(ruth, "Lukas Meier ist vom 09.11. bis 12.11.2026 abwesend, und du vertrittst sie oder ihn in den Nachrichten.")
	told := len(s.told(lukas))

	s.clock.Set(november(10, 9, 20))
	s.run()
	list, err := s.messages.ListThreads(s.as(ruth), &commv1.ListThreadsRequest{})
	if err != nil || len(list.Threads) != 0 || len(list.StandsInFor) != 1 || list.StandsInFor[0].Name != "Lukas Meier" || list.StandsInFor[0].AwayUntil.GetDay() != 12 {
		t.Errorf("nothing reached him since he left: %v %v", list, err)
	}
	s.wantReads("a conversation from before", ruth, running, noThread)
	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Darf Leo danach direkt nach Hause?")
	s.wantReads("the answer comes at once", mirjam, id, "Du: Darf Leo danach direkt nach Hause?\n"+autoRuth)
	s.wantReads("his colleague", ruth, id, question+"\n"+autoRuth)
	if got := s.told(ruth); len(got) != 2 || got[1] != "Neue Nachricht zu Leo, in Vertretung von Lukas Meier." {
		t.Errorf("she is told: %v", got)
	}
	if got := get[string](s, `SELECT string_agg(DISTINCT kind, ',') FROM notifications WHERE user_id = $1::uuid AND related_id = $2::uuid`, s.user(ruth), id); got != comm.KindMessageFor {
		t.Errorf("her notice leads to a conversation that she loses: %s", got)
	}
	if got := s.told(lukas); len(got) != told {
		t.Errorf("he is left in peace: %v", got)
	}
	if got := s.topics(ruth, 0); !slices.Equal(got, []string{"*Leo Keller with Mirjam Keller: " + strings.TrimPrefix(autoRuth, "Lukas Meier: ")}) {
		t.Errorf("her list: %v", got)
	}
	if err := s.reply(ruth, id, "Das geht in Ordnung."); err != nil {
		t.Fatal(err)
	}
	got, err := s.thread(mirjam, id)
	if err != nil || len(got.Messages) != 3 || !got.Messages[1].Automatic || got.Messages[1].StandsInFor != "" || got.Messages[2].Automatic || got.Messages[2].StandsInFor != "Lukas Meier" ||
		got.Recipient.Deputy != "Ruth Ammann" || got.Recipient.Name != "Lukas Meier" || got.Recipient.Waits {
		t.Errorf("what the page marks: %v %v", got, err)
	}
	// A second message gets no second automatic answer.
	if err := s.reply(mirjam, id, "Danke."); err != nil {
		t.Fatal(err)
	}
	s.wantReads("once per conversation", ruth, id, question+"\n"+autoRuth+"\nDu: Das geht in Ordnung.\nMirjam Keller: Danke.")
	if got, _ = s.thread(ruth, id); got.EarlierOnly != "" {
		t.Errorf("nothing stands before it: %q", got.EarlierOnly)
	}
	// In a running conversation she reads what arrives now. What the mother wrote to him alone stays with him, and the page says so.
	if err := s.reply(mirjam, running, "Es geht ihm besser."); err != nil {
		t.Fatal(err)
	}
	s.wantReads("a running conversation", ruth, running, "Mirjam Keller: Es geht ihm besser.\n"+autoRuth)
	if got, _ = s.thread(ruth, running); got.EarlierOnly != "Lukas Meier" {
		t.Errorf("who sees the earlier ones: %q", got.EarlierOnly)
	}
	if got, _ = s.thread(lukas, running); got.EarlierOnly != "" || len(got.Messages) != 3 {
		t.Errorf("he sees it all: %v", got)
	}
	if got := s.topics(ruth, 0); len(got) != 2 || strings.Contains(strings.Join(got, ""), "schläft") {
		t.Errorf("her list: %v", got)
	}
	s.wantReads("another teacher", petra, id, noThread)

	// The last evening she still reads; at midnight it is over, in the morning both are told.
	s.clock.Set(november(12, 23, 59))
	s.run()
	if _, err := s.thread(ruth, id); err != nil {
		t.Errorf("on the last evening: %v", err)
	}
	s.clock.Set(november(13, 0, 0))
	s.wantReads("at midnight", ruth, id, noThread)
	if err := s.reply(ruth, id, "Noch etwas."); err == nil {
		t.Error("she writes after the last day")
	}
	if got := s.topics(ruth, 0); len(got) != 0 {
		t.Errorf("her list afterwards: %v", got)
	}
	s.run()
	quiet := len(s.told(ruth))
	s.clock.Set(november(13, 6, 0))
	s.run()
	s.run()
	if got := s.told(ruth); len(got) != quiet+1 || got[quiet] != "Deine Vertretung von Lukas Meier ist seit dem 12.11.2026 zu Ende. Die Gespräche stehen nicht mehr bei dir." {
		t.Errorf("she learns that it is over, once and in the morning: %v", got)
	}
	if got := s.told(lukas); len(got) != told+1 || !strings.HasPrefix(got[told], "Du bist zurück: Die Vertretung durch Ruth Ammann ist seit dem 12.11.2026 zu Ende.") {
		t.Errorf("he is told: %v", got)
	}
	s.wantReads("he has it all", lukas, id, question+"\n"+strings.Replace(autoRuth, "Lukas Meier", "Du", 1)+"\nRuth Ammann: Das geht in Ordnung.\nMirjam Keller: Danke.")

	// Later she stands in for him again: what she read then stays closed.
	s.mustAway(lukas, ruth, 23, 24, nil)
	s.clock.Set(november(23, 10, 0))
	s.wantReads("a new absence", ruth, id, noThread)
}

// A co-teacher who is away has a stand-in of her own: the family reads her name, and has an answer from each of the two.
func TestAway_theCoTeacher(t *testing.T) {
	s := newSite(t)
	anna := s.student("Anna", "Nussbaum")
	esther := get[string](s, `SELECT email::text FROM users WHERE first_name = 'Esther' AND last_name = 'Nussbaum'`)
	s.clock.Set(november(9, 10, 0))
	s.mustAway(ruth, petra, 9, 12, nil)
	s.mustAway(lukas, hofer, 9, 10, nil)
	out, err := s.messages.StartThread(s.as(esther), &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: anna, Recipient: s.to(toTeacher, lukas), CoTeacherId: s.user(ruth), Topic: "Pausen", Text: "Hallo"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.thread(esther, out.ThreadId)
	if err != nil || got.Recipient.Deputy != "Miriam Hofer" || len(got.ReadsAlong) != 1 || got.ReadsAlong[0].Name != "Ruth Ammann" || got.ReadsAlong[0].Deputy != "Petra Lang" {
		t.Errorf("who reads: %v %v", got, err)
	}
	for _, who := range []string{hofer, petra} {
		if text := s.reads(who, out.ThreadId); !strings.HasPrefix(text, "Esther Nussbaum: Hallo") || strings.Count(text, "abwesend") != 2 {
			t.Errorf("%s reads %q", who, text)
		}
	}
	if err := s.reply(petra, out.ThreadId, "Ich schaue."); err != nil {
		t.Fatal(err)
	}
	if text := s.reads(hofer, out.ThreadId); !strings.HasSuffix(text, "Petra Lang: Ich schaue.") {
		t.Errorf("the other stand-in: %q", text)
	}
	// When one of the two stands in for the other, she reads on her own place, and is told once.
	s.clock.Set(november(13, 10, 0))
	s.run()
	s.mustAway(lukas, ruth, 16, 17, nil)
	s.clock.Set(november(16, 10, 0))
	before := len(s.told(ruth))
	if err := s.reply(esther, out.ThreadId, "Danke."); err != nil {
		t.Fatal(err)
	}
	if told := s.told(ruth)[before:]; !slices.Equal(told, []string{"Neue Nachricht zu Anna."}) {
		t.Errorf("she is told %v", told)
	}
	if got, _ = s.thread(ruth, out.ThreadId); got.EarlierOnly != "" || got.Thread.StandsInFor != "" || len(got.Messages) < 5 {
		t.Errorf("on her own place she reads it all: %v", got)
	}
}

// A stand-in who reads along anyway has a message on her own place first and on the teacher's later: she is told once.
func TestAway_onTwoPlaces(t *testing.T) {
	s := newSite(t)
	esther := get[string](s, `SELECT email::text FROM users WHERE first_name = 'Esther' AND last_name = 'Nussbaum'`)
	s.clock.Set(november(9, 12, 0))
	s.ownHours(lukas, &commv1.QuietHours{From: "13:00", Until: "07:00"})
	s.clock.Set(november(9, 14, 0))
	req := &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: s.student("Anna", "Nussbaum"), Recipient: s.to(toTeacher, lukas), CoTeacherId: s.user(ruth), Topic: "Pausen", Text: "Hallo"}
	if _, err := s.messages.StartThread(s.as(esther), req); err != nil {
		t.Fatal(err)
	}
	s.mustAway(lukas, ruth, 9, 12, nil)
	if got := s.told(ruth); len(got) != 2 || got[0] != "Neue Nachricht zu Anna." || !strings.HasPrefix(got[1], "Lukas Meier ist vom 09.11.") {
		t.Errorf("she is told %v", got)
	}
}

// Two messages of a family at the same moment get one automatic answer: both have looked for one before either has written it.
func TestAway_oneAnswerForTwoAtOnce(t *testing.T) {
	s := newSite(t)
	ctx := t.Context()
	s.clock.Set(november(9, 9, 0))
	id := s.begin(mirjam, s.student("Leo", "Keller"), s.to(toTeacher, lukas), "Eins")
	s.mustAway(lukas, ruth, 9, 12, nil)
	// The words of the school are held until both wait for them, on their way to the answer.
	hold, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `LOCK TABLE auto_replies IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			if err := s.reply(mirjam, id, "Zwei"); err != nil {
				t.Error(err)
			}
		})
	}
	testfx.Eventually(t, "both wait", func() bool {
		return s.count(`pg_locks l JOIN pg_class c ON c.oid = l.relation WHERE c.relname = 'auto_replies' AND NOT l.granted AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())`) == 2
	})
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	both.Wait()
	if n := s.count(`messages WHERE automatic AND thread_id = $1::uuid`, id); n != 1 {
		t.Errorf("%d automatic answers", n)
	}
}

// The automatic answer: her own words with what is true when they are sent, for those who read her language; the school's words for everyone
// else; again when a change makes it say something new; and never one that names somebody who does not read.
func TestAway_theAutomaticAnswer(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(november(10, 10, 0))
	const words = "Bis {Datum} im Lager. Wendet euch an {Vertretung}."
	s.mustAway(lukas, ruth, 10, 12, saying(words))
	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Eins")
	s.wantReads("in his words", mirjam, id, "Du: Eins\nLukas Meier: Bis 12.11.2026 im Lager. Wendet euch an Ruth Ammann.")
	// Two days more: the next messages, all at once, get the new date once.
	s.mustAway(lukas, ruth, 10, 14, s.of(lukas, saying(words)))
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			if err := s.reply(mirjam, id, "Zwei"); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if got := s.reads(mirjam, id); strings.Count(got, "Bis 14.11.2026 im Lager.") != 1 || strings.Count(got, "Lager") != 2 {
		t.Errorf("one new answer: %q", got)
	}
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user(mirjam))
	id = s.begin(mirjam, leo, s.to(toTeacher, lukas), "Deux")
	s.wantReads("in French", mirjam, id, "Du: Deux\nLukas Meier: Je suis absent·e jusqu'au 14.11.2026. Ruth Ammann me remplace, lit tes messages et te répond.")

	// The school changes its words; one that is empty is refused.
	have, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	next := have.Settings
	if len(next.AutoReplies) != 4 || next.AutoReplies[1].Locale != "fr-CH" {
		t.Fatalf("the words of the school: %v", next.AutoReplies)
	}
	next.AutoReplies[1].Text = " "
	_, err = s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: next})
	s.want("an empty text", err, codes.InvalidArgument, "auto_replies")
	next.AutoReplies[1].Text = "Absence jusqu'au {Datum}."
	if _, err := s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: next}); err != nil {
		t.Fatal(err)
	}
	id = s.begin(mirjam, leo, s.to(toTeacher, lukas), "Trois")
	s.wantReads("in the new words", mirjam, id, "Du: Trois\nLukas Meier: Absence jusqu'au 14.11.2026.")

	// Ruth cannot read it: no answer says that she does. The mother reads whom it waits for, and he learns it, once in his absence.
	s.parent(ruth, "Leo", "Keller")
	told := len(s.told(lukas))
	id = s.begin(mirjam, leo, s.to(toTeacher, lukas), "Quatre")
	s.wantReads("no answer that is not true", mirjam, id, "Du: Quatre")
	if got := s.waits(mirjam, id); got != "*Lukas Meier 16. 07:30" {
		t.Errorf("it waits for %q", got)
	}
	s.wantReads("the other parent", ruth, id, noThread)
	s.begin(mirjam, leo, s.to(toTeacher, lukas), "Cinq")
	if got := s.told(lukas)[told:]; !slices.Equal(got, []string{"Während deiner Abwesenheit vom 10.11. bis 14.11.2026 wartet eine Nachricht auf dich, weil deine Vertretung sie nicht lesen kann."}) {
		t.Errorf("he learns it: %v", got)
	}
}

// An absence entered during the day holds from that moment: what he had before stays his.
func TestAway_fromNowOn(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(november(9, 9, 0))
	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Eins")
	s.clock.Set(november(9, 10, 0))
	s.mustAway(lukas, ruth, 9, 12, nil)
	s.wantReads("of the morning", ruth, id, noThread)
	if err := s.reply(mirjam, id, "Zwei"); err != nil {
		t.Fatal(err)
	}
	s.wantReads("from now on", ruth, id, "Mirjam Keller: Zwei\n"+autoRuth)
	// A longer absence with the same colleague goes on; with another one it begins anew.
	s.clock.Set(november(10, 10, 0))
	s.mustAway(lukas, ruth, 9, 13, s.of(lukas))
	s.wantReads("a day more", ruth, id, "Mirjam Keller: Zwei\n"+autoRuth)
	s.mustAway(lukas, hofer, 9, 13, s.of(lukas))
	s.wantReads("the former one", ruth, id, noThread)
	s.wantReads("the new one", hofer, id, noThread)
	if err := s.reply(mirjam, id, "Drei"); err != nil {
		t.Fatal(err)
	}
	if got := s.reads(hofer, id); !strings.HasPrefix(got, "Mirjam Keller: Drei\nLukas Meier: Ich bin bis 13.11.2026 abwesend. Miriam Hofer") {
		t.Errorf("the new one, from now on: %q", got)
	}
	s.mustAway(lukas, ruth, 9, 13, s.of(lukas))
	s.wantReads("the first one again begins anew too", ruth, id, noThread)
}

// What is refused and what is asked, and who learns of a change.
func TestAway_entering(t *testing.T) {
	s := newSite(t)
	s.clock.Set(november(2, 9, 0))
	refuse := func(what, message string, first, last int, delegate string, change setAway) {
		t.Helper()
		_, err := s.away(lukas, delegate, first, last, change)
		s.want(what, err, codes.InvalidArgument, message)
	}
	refuse("oneself", "delegate_id", 9, 12, lukas, nil)
	refuse("the office", "delegate_id", 9, 12, andrea, nil)
	refuse("a day that is over", "first_day", 1, 12, ruth, nil)
	refuse("the wrong way round", "last_day", 12, 9, ruth, nil)
	refuse("too long", "reply", 9, 12, ruth, saying(strings.Repeat("x", 501)))
	s.mustAway(lukas, ruth, 9, 12, nil)
	refuse("the same days twice", "overlap", 12, 13, ruth, nil)
	stale := s.of(lukas)
	s.mustAway(lukas, ruth, 9, 11, s.of(lukas))
	_, err := s.away(lukas, ruth, 9, 10, stale)
	s.want("another tab", err, codes.Aborted, "stale")

	// Several absences stand beside each other.
	s.mustAway(lukas, hofer, 20, 20, nil)
	if got := s.absent(lukas); len(got) != 2 || got[1].DelegateName != "Miriam Hofer" {
		t.Errorf("his absences: %v", got)
	}
	// Petra chooses Lukas, who is away on a day of hers: she is asked, and may do it all the same.
	same := key()
	with := func(r *commv1.SetOutOfOfficeRequest) { r.IdempotencyKey = same }
	for range 2 {
		// The answer was lost: the second one asks the same, and names him.
		out, err := s.away(petra, lukas, 11, 13, with)
		if err != nil || out.DelegateAway.GetFirstDay().GetDay() != 9 || out.DelegateAway.GetLastDay().GetDay() != 11 || out.DelegateAway.GetDelegateName() != "Lukas Meier" ||
			len(out.OutOfOffice.GetTeachers()) == 0 || len(s.absent(petra)) != 0 {
			t.Fatalf("a question, and nothing saved: %v %v", out, err)
		}
	}
	s.mustAway(petra, lukas, 11, 13, func(r *commv1.SetOutOfOfficeRequest) { with(r); anyway(r) })
	if got := s.absent(petra); len(got) != 1 || got[0].DelegateAwayFrom.GetDay() != 9 || got[0].DelegateGone {
		t.Errorf("her card says it: %v", got)
	}
	// Ruth goes away in his days later on: he learns it.
	s.mustAway(ruth, hofer, 10, 10, nil)
	if got := s.told(lukas); got[len(got)-1] != "Ruth Ammann, deine Vertretung, ist vom 10.11. bis 10.11.2026 selbst abwesend. Bitte wähle im Konto jemand anderen." {
		t.Errorf("he learns it: %v", got)
	}

	// Her account is locked: he and the office are told, once, and his card names it. Unlocked, all is as before.
	account := func(status string) {
		s.exec(`UPDATE users SET status = $2 WHERE user_id = $1::uuid`, s.user(ruth), status)
		s.changed(s.user(ruth))
		s.changed(s.user(ruth))
	}
	him, office := len(s.told(lukas)), len(s.told(andrea))
	account("LOCKED")
	if got := s.told(lukas)[him:]; !slices.Equal(got, []string{"Deine Vertretung vom 09.11. bis 11.11.2026 kann dich nicht mehr vertreten. Bitte wähle im Konto jemand anderen, sonst warten die Nachrichten auf dich."}) {
		t.Errorf("he is told %v", got)
	}
	if got := s.told(andrea)[office:]; !slices.Equal(got, []string{"Lukas Meier ist vom 09.11. bis 11.11.2026 abwesend, und die gewählte Vertretung kann nicht mehr einspringen. Nachrichten an Lukas Meier warten."}) {
		t.Errorf("the office is told %v", got)
	}
	if !s.absent(lukas)[0].DelegateGone {
		t.Error("his card does not name it")
	}
	account("ACTIVE")
	if s.absent(lukas)[0].DelegateGone || len(s.told(lukas)) != him+1 {
		t.Error("she can again")
	}

	// Taking it back tells her, and twice is stale.
	taken := s.of(lukas, remove)
	s.mustAway(lukas, ruth, 9, 11, taken)
	if got := s.told(ruth); got[len(got)-1] != "Du vertrittst Lukas Meier nicht mehr in den Nachrichten." || len(s.absent(lukas)) != 1 {
		t.Errorf("the former one: %v", got)
	}
	_, err = s.away(lukas, ruth, 9, 11, taken)
	s.want("taken back twice", err, codes.Aborted, "stale")
	if err := comm.AbsenceJob(s.pool, s.clock, []byte("x")); err != nil {
		t.Errorf("a payload nobody can read is dropped: %v", err)
	}
}

// Taken back while it runs it ends at once, and nobody tells him what he did himself.
func TestAway_backEarly(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(november(2, 9, 0))
	s.mustAway(lukas, ruth, 9, 12, nil)
	s.clock.Set(november(10, 10, 0))
	s.run()
	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Eins")
	s.mustAway(lukas, ruth, 9, 12, s.of(lukas, remove))
	s.wantReads("he is back", ruth, id, noThread)
	told := len(s.told(lukas))
	if err := s.reply(mirjam, id, "Zwei"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`messages WHERE automatic AND thread_id = $1::uuid`, id); n != 1 {
		t.Errorf("%d automatic answers", n)
	}
	s.clock.Set(november(14, 10, 0))
	s.run()
	if got := s.told(lukas)[told:]; !slices.Equal(got, []string{"Neue Nachricht zu Leo."}) {
		t.Errorf("he is told %v", got)
	}
}

// Every end of the right reaches the open page of whoever had it.
func TestAway_openPagesFollow(t *testing.T) {
	s := newSite(t)
	s.clock.Set(november(9, 10, 0))
	s.mustAway(lukas, ruth, 9, 12, nil)
	follows := func(what, who string, do func()) {
		t.Helper()
		before := get[string](s, `SELECT coalesce(max(event_id::text), '') FROM domain_events`)
		do()
		if n := s.count(`domain_events WHERE type = 'schulkern.comm.v1.MessagesChanged' AND event_id::text > $1 AND 'user:' || $2::text = ANY(scopes)`, before, s.user(who)); n == 0 {
			t.Errorf("%s: the page of %s stays", what, who)
		}
	}
	follows("a guardian of Leo changed", ruth, func() { s.changed(s.student("Leo", "Keller")) })
	follows("she lost her role", ruth, func() { s.changed(s.user(ruth)) })
	follows("he chooses somebody else", ruth, func() { s.mustAway(lukas, hofer, 9, 12, s.of(lukas)) })
	follows("the last day is over", hofer, func() { s.clock.Set(november(13, 0, 0)); s.run() })
}

// The last day of the stand-in falls into the absence: her access ends in the night, and in the same moment nobody reads for him any more. He and the
// office learn it, and what waited for her goes to him.
func TestAway_theStandInLeavesTheSchool(t *testing.T) {
	s := newSite(t)
	staff.NewService(s.pool, s.clock, slog.New(slog.DiscardHandler), "", func() {}, func([]string) {}).WithPeople(s.people).Register(s.runner)
	s.clock.Set(november(6, 12, 0))
	s.mustAway(lukas, ruth, 9, 13, nil)
	exit := get[string](s, `INSERT INTO staff_exits (user_id, last_day, state, planned_by, planned_at, row_version) VALUES ($1::uuid, '2026-11-10', 'PLANNED', $2::uuid, $3, 1) RETURNING exit_id::text`,
		s.user(ruth), s.user(karin), s.clock.Now())
	if err := jobs.Enqueue(context.Background(), s.pool, s.clock.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: staff.JobExit, RunAt: november(11, 0, 0),
		Payload: protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), exit)}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(november(10, 20, 0))
	id := s.begin(mirjam, s.student("Leo", "Keller"), s.to(toTeacher, lukas), "Darf Leo danach direkt nach Hause?")
	if got := s.waits(mirjam, id); got != "Ruth Ammann 11. 07:30" {
		t.Fatalf("it waits for %q", got)
	}
	him, office := len(s.told(lukas)), len(s.told(andrea))
	s.clock.Set(november(11, 0, 0))
	s.run()
	begins := func(list []string, with string) bool {
		return slices.ContainsFunc(list, func(x string) bool { return strings.HasPrefix(x, with) })
	}
	if got := s.told(lukas)[him:]; !begins(got, "Deine Vertretung vom 09.11. bis 13.11.2026 kann dich nicht mehr vertreten.") {
		t.Errorf("he is told %v", got)
	}
	if got := s.told(andrea)[office:]; !begins(got, "Lukas Meier ist vom 09.11. bis 13.11.2026 abwesend, und die gewählte Vertretung kann nicht mehr einspringen.") {
		t.Errorf("the office is told %v", got)
	}
	if got := s.waits(mirjam, id); got != "*Lukas Meier 16. 07:30" {
		t.Errorf("then it waits for %q", got)
	}
}
