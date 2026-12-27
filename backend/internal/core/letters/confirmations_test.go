package letters_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// What was decided about the confirmations of a child before something happens to her: nothing, because the day of the year was over when the school set it, or each of the four; and where two were finished, in which order the office noted them as sent.
const (
	stateNone      = "none"
	stateWaiting   = "waiting"
	stateFinished  = "finished"
	stateSent      = "sent"
	stateExitFirst = "sent, the one of leaving first"
	stateDiscarded = "discarded"
)

// The table of the states (WORKFLOW §3.19; REQ-CUST-COMM-036 to -039): what happens to a child in March (or on her first day) against what was decided about her in February. Each cell says what
// is due afterwards, which letters the PDFs of Talwil hold, and of which confirmations her parents have the copy once everything that can be noted as sent was noted.
// S is the confirmation of school, X that of leaving; @B is due under Bergwil, everything else under Talwil. The children of the second block had their last school day,
// 19 February, entered in February already, so that two confirmations were decided; in which order they were noted as sent changes nothing.
var states = []struct {
	child                                    string
	none, waiting, finished, sent, discarded string
}{
	{"Stays", "||", "S||", "|S|S", "|S|S", "||"},
	{"Moves", "||", "S@B||", "S@B||", "S@B|S|S", "S@B||"},
	{"Leaves", "X||", "X||", "X||", "X|S|S", "X||"},
	{"Returns", "S||", "S||", "|S|S", "|S|S", "||"},
	{"Untaken", "||", "||", "||", "|S|S", "||"},
	{"Renamed", "||", "S||", "S||", "|S|S", "||"},
	{"Graduates", "||", "S||", "|S|S", "|S|S", "||"},
	{"Quits", "X||", "X||", "X||", "X|S|S", "X||"},
	{"Enters", "S||", "S||", "S||", "S||", "S||"},

	{"Gone", "X||", "X||", "|X|X", "|SX|SX", "||"},
	{"Corrected", "X||", "X||", "X||", "X|SX|SX", "X||"},
	{"Kept", "||", "S||", "|S|S", "S|SX|SX", "||"},
	{"Back", "S||", "S||", "|S|S", "S|SX|SX", "||"},
	{"Emigrates", "X@B||", "X@B||", "X@B||", "|SX|SX", "||"},
}

func TestConfirmations_states(t *testing.T) {
	for _, state := range []string{stateNone, stateWaiting, stateFinished, stateSent, stateExitFirst, stateDiscarded} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			o := newOffice(t)
			s := o.site
			s.home(sandra, "Seeweg")
			ids := map[string]string{}
			for i, x := range states {
				id := s.text(`INSERT INTO students (preferred_locale, first_name, last_name, birth_date, created_at, updated_at) VALUES ('de-CH', $1, 'Keller', '2017-04-02', $2, $2) RETURNING student_id::text`, x.child, s.clock.Now())
				ids[x.child] = id
				from, until, grade := "2026-08-24", "2027-07-03", 4
				switch {
				case x.child == "Enters":
					from = "2027-03-01"
				case x.child == "Graduates" || x.child == "Quits":
					grade = 11
				case i >= 9:
					until = "2027-02-20"
				}
				s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, daterange($2::date, $3::date), $4, e.class_id FROM student_enrollments e WHERE e.student_id = $5::uuid`,
					id, from, until, grade, s.leo)
				s.guardian(sandra, id)
				o.belongs(id, "", o.talwil)
			}

			// February.
			if state == stateNone {
				o.day(1, 5)
			} else {
				o.day(2, 9)
			}
			due := func(kind corev1.ConfirmationKind) []*corev1.Confirmation {
				return slices.DeleteFunc(o.of(talwil).Due, func(c *corev1.Confirmation) bool { return c.Kind != kind })
			}
			var finished []string
			for _, kind := range []corev1.ConfirmationKind{corev1.ConfirmationKind_CONFIRMATION_KIND_SCHOOL, corev1.ConfirmationKind_CONFIRMATION_KIND_EXIT} {
				switch state {
				case stateDiscarded:
					for _, c := range due(kind) {
						s.ok("discarding", o.settle(c, false))
					}
				case stateFinished, stateSent, stateExitFirst:
					id, err := o.finish(o.talwil, due(kind)...)
					s.ok("finishing", err)
					if finished = append(finished, id); state == stateSent {
						s.ok("sent", o.sent(andrea, id, nil))
					}
				}
				s.clock.Advance(time.Hour)
			}
			if state == stateExitFirst {
				for _, id := range slices.Backward(finished) {
					s.ok("sent", o.sent(andrea, id, nil))
					s.clock.Advance(time.Hour)
				}
			}

			// March.
			s.clock.Set(time.Date(2027, 3, 1, 9, 0, 0, 0, clock.Zurich))
			until := func(child, day string) {
				s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, ids[child], day)
			}
			again := func(child string) {
				s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2027-03-01,2027-07-03)', grade, class_id FROM student_enrollments WHERE student_id = $1::uuid`, ids[child])
			}
			o.belongs(ids["Moves"], o.talwil, o.bergwil)
			o.belongs(ids["Emigrates"], o.talwil, o.bergwil)
			until("Leaves", "2027-03-06")
			until("Quits", "2027-03-06")
			until("Graduates", "2027-06-26") // a week before the others
			until("Returns", "2027-02-20")
			again("Returns")
			again("Back")
			until("Kept", "2027-07-03")
			until("Corrected", "2027-02-27")
			s.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, ids["Untaken"])
			s.exec(`UPDATE students SET last_name = 'Keller-Wyss' WHERE student_id = $1::uuid`, ids["Renamed"])
			s.clock.Set(time.Date(2027, 3, 10, 9, 0, 0, 0, clock.Zurich))

			// What is due, what the PDFs hold, and what the parents get.
			of := func(id string) (out string) {
				for name, mark := range map[string]string{talwil: "", bergwil: "@B"} {
					for _, c := range o.of(name).Due {
						if c.StudentId == id && c.Kind == corev1.ConfirmationKind_CONFIRMATION_KIND_SCHOOL {
							out += "S" + mark
						} else if c.StudentId == id {
							out += "X" + mark
						}
					}
				}
				return out
			}
			var files []*pieces
			sendings := o.of(talwil).Sendings
			slices.Reverse(sendings) // the oldest first
			for _, x := range sendings {
				p, err := o.file(andrea, sendingFile(x.Id))
				s.ok("the file", err)
				files = append(files, p)
			}
			got := map[string]string{}
			for _, x := range states {
				got[x.child] = of(ids[x.child]) + "|"
				for i, word := range []string{"Schulbestätigung für ", "Austrittsbestätigung für "} {
					if slices.ContainsFunc(files, func(p *pieces) bool { return shows(p, word+x.child+" Keller") }) {
						got[x.child] += "SX"[i : i+1]
					}
				}
			}
			for _, x := range sendings {
				if err := o.sent(andrea, x.Id, nil); state == stateSent || state == stateExitFirst {
					s.refused("all of it is sent", err, codes.FailedPrecondition, "out")
				} else {
					s.ok("noting what can be noted", err)
				}
			}
			for _, x := range states {
				got[x.child] += "|" + s.text(`SELECT coalesce(string_agg(CASE WHEN l.name = 'Schulbestätigung' THEN 'S' ELSE 'X' END, '' ORDER BY l.name DESC), '') FROM letters l JOIN letter_recipients r USING (letter_id)
					WHERE l.student_id = $1::uuid AND r.sent_at IS NOT NULL`, ids[x.child])
				got[x.child] = strings.Replace(got[x.child], "XS", "SX", 1)
				want := map[string]string{stateNone: x.none, stateWaiting: x.waiting, stateFinished: x.finished, stateSent: x.sent, stateExitFirst: x.sent, stateDiscarded: x.discarded}[state]
				s.eq(x.child+" (due|in the PDF|copies)", got[x.child], want)
			}
		})
	}
}

// What is finished and not true any more: nobody notes it as sent, and nobody finishes the new one beside it.
func TestConfirmations_notTrueAnyMore(t *testing.T) {
	o := newOffice(t)
	s := o.site
	o.day(2, 9)
	until := func(day string) {
		s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, s.leo, day)
	}
	exit := func() *corev1.Confirmation {
		list := o.of(talwil).Due
		at := slices.IndexFunc(list, func(c *corev1.Confirmation) bool { return c.LastDay != nil })
		if at < 0 {
			t.Fatalf("no confirmation of leaving is due: %v", list)
		}
		return list[at]
	}
	until("2027-04-01")
	old := exit()
	id, err := o.finish(o.talwil, old)
	s.ok("finishing", err)
	until("2027-04-10")
	s.refused("the old day", o.sent(andrea, id, old), codes.Aborted, "stale")
	s.refused("all of it", o.sent(andrea, id, nil), codes.Aborted, "stale")
	_, err = o.file(andrea, sendingFile(id))
	s.refused("nothing of it is a letter to send", err, codes.FailedPrecondition, "incomplete")
	next, err := o.finish(o.talwil, exit())
	s.ok("the corrected day", err)
	s.eq("it took the place of the old one", s.text(`SELECT count(*)::text || ' ' || count(DISTINCT l.letter_id)::text FROM commune_confirmations x JOIN letters l USING (confirmation_id) WHERE x.kind = 'EXIT'`), "1 1")
	until("2027-07-03")
	s.refused("he stays", o.sent(andrea, next, nil), codes.Aborted, "stale")
	s.eq("the parents heard nothing", o.notices(letters.KindSent), 0)
}

// What was sent counts until something else went out after it: a child who is about to leave is confirmed as leaving alone, and one who stays after all as going to the school again.
func TestConfirmations_leftAndLeftAgain(t *testing.T) {
	o := newOffice(t)
	s := o.site
	o.day(2, 9)
	until := func(day string) {
		s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, s.leo, day)
	}
	all := func(want string) {
		t.Helper()
		var list []*corev1.Confirmation
		for _, c := range o.of(talwil).Due {
			if c.StudentId == s.leo {
				list = append(list, c)
			}
		}
		s.eq("due", names(list), want)
		if len(list) > 0 {
			id, err := o.finish(o.talwil, list...)
			s.ok("finishing", err)
			s.clock.Advance(time.Minute)
			s.ok("sent", o.sent(andrea, id, nil))
			s.clock.Advance(time.Minute)
		}
	}
	all("Leo Keller")
	until("2027-04-01")
	all("Leo Keller until 31.3.")
	until("2027-07-03")
	all("Leo Keller")
	all("")
	until("2027-04-10")
	all("Leo Keller until 9.4.")
	until("2027-04-16")
	all("Leo Keller until 15.4.")
	until("2027-04-10") // the first day was right, and the commune knows the other one
	all("Leo Keller until 9.4.")
	all("")
	until("2027-07-03")
	all("Leo Keller")
	until("2027-04-10") // the same day again, after the commune read that he stays
	all("Leo Keller until 9.4.")
	all("")

	// He stays while his confirmation of school, older than the one of leaving that went out, still lies there: it does not count any more, and the new one takes its place.
	until("2027-07-03")
	school, err := o.finish(o.talwil, o.of(talwil).Due[0])
	s.ok("finishing", err)
	until("2027-04-16")
	s.clock.Advance(time.Minute)
	exit, err := o.finish(o.talwil, o.of(talwil).Due[0])
	s.ok("finishing the exit", err)
	s.ok("the exit first", o.sent(andrea, exit, nil))
	until("2027-07-03")
	s.clock.Advance(time.Minute)
	s.refused("the old one", o.sent(andrea, school, nil), codes.Aborted, "stale")
	all("Leo Keller")
	all("")
}

// What the commune heard counts for that commune alone, and beyond the end of the school year.
func TestConfirmations_removedAndNextYear(t *testing.T) {
	o := newOffice(t)
	s := o.site
	o.day(2, 9)
	finish := func() {
		id, err := o.finish(o.talwil, o.of(talwil).Due...)
		s.ok("finishing", err)
		s.clock.Advance(time.Minute)
		s.ok("sent", o.sent(andrea, id, nil))
		s.clock.Advance(time.Minute)
	}
	finish()
	s.eq("nothing is open", o.due(talwil), "")
	before := o.due("")
	list := o.communes().Communes
	at := slices.IndexFunc(list, func(c *corev1.Commune) bool { return c.Id == o.talwil })
	_, err := o.com.RemoveCommune(o.as(andrea), &corev1.RemoveCommuneRequest{IdempotencyKey: key(), Id: o.talwil, Version: list[at].Version, ConfirmedChildren: 2})
	s.ok("removing the commune", err)
	s.eq("its children stood nowhere", strings.Contains(before, "Leo Keller"), false)
	s.eq("Leo and Norah have no commune now", fmt.Sprint(strings.Contains(o.due(""), "Leo Keller"), strings.Contains(o.due(""), "Norah Keller")), "true true")

	// He leaves at the end of the year, and comes in September after all. The new year is not prepared yet, and would only ask for him later.
	o.talwil = o.commune(talwil, "")
	o.belongs(s.leo, "", o.talwil)
	finish()
	o.day(10, 15)
	s.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2027-06-01') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Alle' FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT e.student_id, '[2027-08-16,2028-07-01)', 5, c.class_id FROM student_enrollments e, c WHERE e.student_id <> $1::uuid`, s.leo)
	s.clock.Set(time.Date(2027, 9, 20, 9, 0, 0, 0, clock.Zurich))
	s.eq("he did not come back", o.due(talwil), "Leo Keller until 2.7.")
	finish()
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-09-20,2028-07-01)', 5, class_id FROM classes WHERE name = 'Alle'`, s.leo)
	s.eq("he goes to the school", o.due(talwil), "Leo Keller (entry)")
	finish()
	s.eq("the commune knows", o.due(talwil), "")
}

// UJ-19.S57: the parents have the letter of the commune when the office notes it as sent, whoever is a household then, and nobody can send or delete it before.
func TestConfirmations_copyOnlyWithTheSending(t *testing.T) {
	o := newOffice(t)
	s := o.site
	s.home(sandra, "Seeweg")
	s.home(reto, "Bergweg")
	o.day(2, 9)
	id, err := o.finish(o.bergwil, o.of(bergwil).Due...)
	s.ok("finishing", err)
	list := func() []*corev1.Letter {
		out, err := s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{StudentId: s.mael})
		s.ok("the letters", err)
		return out.Letters
	}
	for _, l := range list() {
		s.eq("nothing to send", l.MaySend, false)
		_, err := s.svc.SendLetter(s.as(andrea), &corev1.SendLetterRequest{IdempotencyKey: key(), Id: l.Id})
		s.refused("sending it as a letter", err, codes.FailedPrecondition, "by_post")
		_, err = s.svc.RemoveLetter(s.as(andrea), &corev1.RemoveLetterRequest{IdempotencyKey: key(), Id: l.Id})
		s.refused("deleting it", err, codes.FailedPrecondition, "commune")
	}
	// A third household joins before it is sent, and two of the office click at the same moment.
	o.guardian(mirjam, s.mael)
	s.home(mirjam, "Talweg")
	s.clock.Advance(24 * time.Hour)
	var both sync.WaitGroup
	errs := make([]error, 2)
	for i, who := range []string{andrea, karin} {
		ctx := s.as(who)
		both.Go(func() {
			_, errs[i] = o.com.MarkConfirmationsSent(ctx, &corev1.MarkConfirmationsSentRequest{IdempotencyKey: key(), SendingId: id})
		})
	}
	both.Wait()
	slices.SortFunc(errs, func(a, b error) int { return int(status.Code(a)) - int(status.Code(b)) })
	s.ok("one of them", errs[0])
	s.refused("the other", errs[1], codes.FailedPrecondition, "out")
	s.eq("one letter, and each guardian has it once", s.text(`SELECT count(DISTINCT letter_id)::text || ': ' || string_agg(u.first_name, ' ' ORDER BY u.first_name) FROM letters JOIN letter_recipients r USING (letter_id)
		JOIN guardians USING (guardian_id) JOIN users u USING (user_id) WHERE student_id = $1::uuid AND r.sent_at = $2`, s.mael, s.clock.Now()), "1: Mirjam Reto Sandra")
	s.eq("one notice for each of them", s.text(`SELECT string_agg(u.first_name, ' ' ORDER BY u.first_name) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, letters.KindSent), "Mirjam Reto Sandra")
}

// REQ-CUST-COMM-037: her own child is left out, and the rest of the commune goes on.
func TestConfirmations_ownChild(t *testing.T) {
	o := newOffice(t)
	s := o.site
	o.day(2, 9)
	o.guardian(andrea, s.leo)
	id, err := o.finish(o.talwil, slices.DeleteFunc(o.of(talwil).Due, func(c *corev1.Confirmation) bool { return c.Own })...)
	s.ok("finishing the others", err)
	leo := o.of(talwil).Due[0]
	_, err = o.com.FinishConfirmations(o.as(karin), &corev1.FinishConfirmationsRequest{IdempotencyKey: key(), CommuneId: o.talwil, Items: []*corev1.Confirmation{leo}})
	s.ok("Leo's", err)
	// Both in one sending.
	s.exec(`UPDATE commune_confirmations SET sending_id = $1::uuid`, id)
	s.exec(`DELETE FROM commune_sendings WHERE sending_id <> $1::uuid`, id)
	s.refused("her own child", o.sent(andrea, id, leo), codes.PermissionDenied, "student")
	p, err := o.file(andrea, sendingFile(id))
	s.ok("the file", err)
	s.eq("without Leo", fmt.Sprint(shows(p, "Schulbestätigung für Norah Keller"), shows(p, "Schulbestätigung für Leo Keller")), "true false")
	s.ok("the rest", o.sent(andrea, id, nil))
	list := o.of(talwil).Sendings[0].Confirmations
	s.eq("Leo, Norah", fmt.Sprint(list[0].SentAt != nil, list[1].SentAt != nil), "false true")
	s.refused("only hers is left", o.sent(andrea, id, nil), codes.PermissionDenied, "student")
	s.ok("somebody else", o.sent(karin, id, nil))
}

// The file is made of what is still there: the letters of whoever left go before the list of what was sent.
func TestConfirmations_fileAfterAYear(t *testing.T) {
	o := newOffice(t)
	s := o.site
	o.day(2, 9)
	id, err := o.finish(o.talwil, o.of(talwil).Due...)
	s.ok("finishing", err)
	s.ok("sent", o.sent(andrea, id, nil))
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-02-10') WHERE student_id = $1::uuid`, s.leo)
	s.exec(`UPDATE letter_settings SET letter_years = 1`)
	s.clock.Set(time.Date(2028, 6, 1, 3, 30, 0, 0, clock.Zurich))
	s.ok("the night", letters.Maintain(context.Background(), s.pool, s.clock.Now()))
	p, err := o.file(andrea, sendingFile(id))
	s.ok("the file", err)
	s.eq("Norah, not Leo", fmt.Sprint(shows(p, "Schulbestätigung für Norah Keller"), shows(p, "Schulbestätigung für Leo Keller")), "true false")
}

// REQ-CUST-SAFE-012: what somebody takes back whom a restriction keeps from Leo leaves the confirmation of Leo where it is.
func TestConfirmations_takenBackBySomebodyNamed(t *testing.T) {
	o := newOffice(t)
	s := o.site
	o.day(2, 9)
	_, err := o.finish(o.talwil, o.of(talwil).Due...)
	s.ok("finishing", err)
	ctx := o.as(andrea)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, s.leo)
	o.with(pool, o.keys(o.spec))
	com := o.svc.Communes()
	const rpc = "/schulkern.core.v1.CommuneService/"
	read := &corev1.ListConfirmationsRequest{}
	list, err := com.ListConfirmations(guard(ctx, rpc+"ListConfirmations", read), read)
	s.ok("the confirmations", err)
	at := slices.IndexFunc(list.Communes, func(g *corev1.CommuneConfirmations) bool { return g.Name == talwil })
	back := &corev1.SettleConfirmationRequest{IdempotencyKey: key(), Item: list.Communes[at].Sendings[0].Confirmations[0], Restore: true}
	s.eq("she sees Norah", back.Item.ChildName, "Norah Keller")
	_, err = com.SettleConfirmation(guard(ctx, rpc+"SettleConfirmation", back), back)
	s.ok("taking Norah back", err)
	s.eq("Leo's is there", s.text(`SELECT count(*)::text FROM commune_confirmations c JOIN commune_sendings d USING (sending_id) WHERE c.student_id = $1::uuid`, s.leo), 1)
}

// statements keeps what a call sends to the database.
type statements struct{ list []pgx.TraceQueryStartData }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.list = append(s.list, d)
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// The overview of the office asks for the confirmations of the whole school. In a new installation no table has statistics: the estimate of every statement stays below the one above which
// PostgreSQL compiles it, which takes longer than the answer (WORKFLOW §3.17; schoolyear.TestPlansStaySmall). Asked is the estimate, never the time.
func TestConfirmations_plansStaySmall(t *testing.T) {
	o := newOffice(t)
	s := o.site
	ctx := context.Background()
	s.exec(`WITH n AS (INSERT INTO students (preferred_locale, first_name, last_name, birth_date, created_at, updated_at) SELECT 'de-CH', 'Kind' || i, 'Keller', '2017-04-02', $1, $1 FROM generate_series(1, 400) i RETURNING student_id),
		e AS (INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT n.student_id, e.active_period, 4, e.class_id FROM n, student_enrollments e WHERE e.student_id = $2::uuid)
		INSERT INTO student_communes SELECT student_id, $3::uuid FROM n`, s.clock.Now(), s.leo, o.talwil)
	o.day(2, 9)
	due := o.of(talwil).Due
	s.eq("the whole school", len(due), 402)
	_, err := o.finish(o.talwil, due[:20]...)
	s.ok("finishing", err)

	sent := &statements{}
	cfg := s.pool.Config()
	cfg.ConnConfig.Tracer = sent
	traced, err := pgxpool.NewWithConfig(ctx, cfg)
	s.ok("the pool", err)
	defer traced.Close()
	o.with(traced, o.keys(o.spec))
	_, err = o.svc.Communes().ListConfirmations(o.as(karin), &corev1.ListConfirmationsRequest{})
	s.ok("the list", err)

	s.exec(`SELECT pg_clear_relation_stats('public', c.relname::text) FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace`)
	s.exec(`SELECT pg_clear_attribute_stats('public', c.relname::text, a.attname::text, false) FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace`)
	limit, err := strconv.ParseFloat(s.text(`SELECT setting FROM pg_settings WHERE name = 'jit_above_cost'`), 64)
	s.ok("the limit", err)
	asked := 0
	for _, q := range sent.list {
		if !strings.Contains(q.SQL, "commune_confirmations") && !strings.Contains(q.SQL, "student_communes") {
			continue
		}
		asked++
		var plan []struct {
			Plan struct {
				Cost float64 `json:"Total Cost"`
			}
		}
		s.ok("the plan", json.Unmarshal([]byte(s.text(`EXPLAIN (FORMAT JSON) `+q.SQL, q.Args...)), &plan))
		if cost := plan[0].Plan.Cost; cost <= 0 || cost > limit/10 {
			t.Errorf("a plan of %.0f, compiled above %.0f:\n%s", cost, limit, q.SQL)
		}
	}
	s.eq("statements about the whole school: the communes, what was decided, who goes, who left", asked, 4)
}
