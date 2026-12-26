package comm_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// REQ-CUST-COMM-026: the assignment is the same for the same round, however often it is worked out.
func TestRounds_theAssignmentRepeatsItself(t *testing.T) {
	s := newSite(t)
	id := s.opened()
	s.clock.Set(time.Date(2026, 10, 29, 5, 30, 0, 0, clock.Zurich))
	result := func() string {
		if err := comm.FollowRound(s.pool, s.clock, id); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range s.readRound(andrea, id).Rows {
			out = append(out, r.StudentName+" "+r.StartsAt)
		}
		return strings.Join(out, "\n")
	}
	first := result()
	s.exec(`DELETE FROM conference_bookings`)
	s.exec(`DELETE FROM conference_busy`)
	s.exec(`UPDATE conference_round_groups SET settled_at = NULL`)
	if again := result(); first != again || !strings.Contains(first, "Keller Leo 0") {
		t.Errorf("two results:\n%s\n\n%s", first, again)
	}
}

// Nobody of the school is in two conferences, whoever is faster and on whatever way it is made (AGENTS.md §5, Bookings).
// @UJ-04.E90
func TestRounds_nobodyIsInTwoPlaces(t *testing.T) {
	s := newSite(t)
	id := s.opened(func(id string) {
		// Lukas is in the team of a child of another coach, too.
		if err := s.child(andrea, id, "Nussbaum Anna", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(lukas)) }); err != nil {
			t.Fatal(err)
		}
	})
	anna := s.row(andrea, id, "Nussbaum Anna")
	parent := get[string](s, `SELECT email FROM users WHERE user_id = $1::uuid`, anna.GuardianIds[0])
	race := func(calls ...func() error) (done int) {
		errs := make([]error, len(calls))
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, call := range calls {
			wg.Go(func() { <-start; errs[i] = call() })
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err == nil {
				done++
			} else if c := status.Code(err); c != codes.AlreadyExists && c != codes.FailedPrecondition {
				t.Errorf("the slower one hears %v", err)
			}
		}
		return done
	}
	booking := func(email, first, student, start string) func() error {
		slot, ctx := s.slotAt(email, first, start), s.as(email)
		return func() error {
			_, err := s.conferences.BookConference(ctx, &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: slot, StudentId: student, AcceptOverlap: true})
			return err
		}
	}
	// Two families of the same coach, and a third whose team he is only a part of.
	families := []struct{ email, first, student string }{{mirjam, "Leo", s.student("Leo", "Keller")}, {sandra, "Mael", s.student("Mael", "Wyss")}, {parent, "Anna", anna.StudentId}}
	var calls []func() error
	for _, x := range families {
		calls = append(calls, booking(x.email, x.first, x.student, "08:25"))
	}
	if n := race(calls...); n != 1 {
		t.Errorf("%d families have him at 08:25", n)
	}
	// A slot of his own beside a booking.
	ctx := s.as(lukas)
	offer := &commv1.PublishConferencesRequest{IdempotencyKey: key(), Audience: s.klasse("3./4. Klasse"), Day: day(2026, 11, 4), First: "09:15", Count: 1, Minutes: 30, SeparateParents: true}
	i := slices.IndexFunc(families, func(x struct{ email, first, student string }) bool { return !s.offers(x.email, x.first).Booked })
	if n := race(booking(families[i].email, families[i].first, families[i].student, "09:15"),
		func() error { _, err := s.conferences.PublishConferences(ctx, offer); return err }); n != 1 {
		t.Errorf("%d of a booking and a slot of his own at 09:15", n)
	}
	// The assignment while the school enters families at the same time.
	s.clock.Set(time.Date(2026, 10, 29, 5, 30, 0, 0, clock.Zurich))
	calls = nil
	for _, r := range s.readRound(andrea, id).Rows {
		if r.Status == stillOpen && len(r.GuardianIds) > 0 && len(calls) < 6 {
			free, err := s.rounds.ListConferenceTimes(s.as(andrea), &commv1.ListConferenceTimesRequest{RoundId: id, StudentId: r.StudentId})
			if err != nil || len(free.Times) == 0 {
				t.Fatal(err)
			}
			req := &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: free.Times[0].SlotId, StudentId: r.StudentId, Guardians: r.GuardianIds}
			as := s.as(andrea)
			calls = append(calls, func() error { _, err := s.conferences.EnterConference(as, req); return err })
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := comm.FollowRound(s.pool, s.clock, id); err != nil {
			t.Errorf("the assignment: %v", err)
		}
	})
	race(calls...)
	wg.Wait()
	if n := s.overlaps(); n != 0 {
		t.Errorf("%d times two conferences at once", n)
	}
	for _, r := range s.readRound(andrea, id).Rows {
		if r.Status == stillOpen {
			t.Errorf("%s has no slot and no answer: %v", r.StudentName, r.Unplaced)
		}
	}
	if n := get[int](s, `SELECT count(*) FROM (SELECT student_id FROM conference_bookings WHERE status = 'CONFIRMED' GROUP BY student_id HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d children have two conferences", n)
	}
}

// REQ-CUST-COMM-027, UJ-04.E92, E93: who reads what of the list, on the page and on paper.
func TestRounds_whoReadsWhat(t *testing.T) {
	s := newSite(t)
	id := s.opened(func(id string) {
		if err := s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Excluded, r.Reason = true, "GEHEIMGRUND" }); err != nil {
			t.Fatal(err)
		}
		if err := s.child(andrea, id, "Nussbaum Anna", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(claudia)) }); err != nil {
			t.Fatal(err)
		}
	})
	leo := s.student("Leo", "Keller")
	if err := s.bookWith(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, "ELTERNWORT"); err != nil {
		t.Fatal(err)
	}
	remark := func(email, text string) error {
		r := s.row(andrea, id, "Keller Leo")
		_, err := s.rounds.SaveConferenceRemark(s.as(email), &commv1.SaveConferenceRemarkRequest{IdempotencyKey: key(), RoundId: id, StudentId: leo, Version: r.Version, Remark: text})
		return err
	}
	if err := remark(lukas, "GEHEIMWORT"); err != nil {
		t.Fatal(err)
	}
	s.want("a colleague of the level writes", remark(claudia, "x"), codes.PermissionDenied, "student")
	s.want("too long", remark(lukas, strings.Repeat("x", 501)), codes.InvalidArgument, "remark")
	for _, x := range []struct {
		email   string
		secrets bool
	}{{lukas, true}, {andrea, true}, {karin, true}, {claudia, false}} {
		a, b := s.row(x.email, id, "Keller Leo"), s.row(x.email, id, "Wyss Mael")
		if a == nil || b == nil {
			t.Fatalf("%s does not see the list of the level", x.email)
		}
		if a.Note != "ELTERNWORT" || (a.Remark == "GEHEIMWORT") != x.secrets || (b.Reason == "GEHEIMGRUND") != x.secrets || a.Manage != x.secrets || b.Status != notInvited {
			t.Errorf("%s reads %v and %v", x.email, a, b)
		}
		for _, person := range []bool{false, true} {
			file, err := s.rounds.ExportConferenceRoundPdf(s.as(x.email), &commv1.ExportConferenceRoundPdfRequest{RoundId: id, ByPerson: person})
			if err != nil {
				t.Fatal(err)
			}
			text := string(pdftest.Plain(file.Data))
			if !strings.Contains(text, "ELTERNWORT") || strings.Contains(text, "GEHEIM") || !strings.Contains(text, "Keller Leo") {
				t.Errorf("%s prints:\n%s", x.email, text)
			}
		}
	}
	if file, err := s.rounds.ExportConferenceRoundPdf(s.as(claudia), &commv1.ExportConferenceRoundPdfRequest{RoundId: id, UserId: s.user(ryser), LevelId: s.level(upper)}); err != nil ||
		!strings.Contains(string(pdftest.Plain(file.Data)), upper) {
		t.Errorf("a list without anybody: %v", err)
	}
	// Searched, the file holds the found children alone and says so; a search opens nothing she may not read.
	word := &commonv1.ListSearch{Text: "keller", Ids: []string{s.student("Leo", "Keller")}}
	file, err := s.rounds.ExportConferenceRoundPdf(s.as(claudia), &commv1.ExportConferenceRoundPdfRequest{RoundId: id, Search: word})
	if text := string(pdftest.Plain(file.GetData())); err != nil || !strings.Contains(text, "Keller Leo") || strings.Contains(text, "Wyss Mael") || !strings.Contains(text, "keller") {
		t.Errorf("the found one alone: %v\n%s", err, text)
	}
	_, err = s.rounds.ExportConferenceRoundPdf(s.as(claudia), &commv1.ExportConferenceRoundPdfRequest{RoundId: id, Search: &commonv1.ListSearch{Text: strings.Repeat("x", 101)}})
	s.want("a word too long", err, codes.InvalidArgument, "search")
	// What she narrowed the list to is there the next time.
	kept := &commv1.ConferenceView{RoundId: id, ByPerson: true, UserId: s.user(lukas), Status: booked}
	keep := func(v *commv1.ConferenceView) error {
		_, err := s.rounds.SaveConferenceView(s.as(claudia), &commv1.SaveConferenceViewRequest{IdempotencyKey: key(), Choice: v})
		return err
	}
	if err := keep(kept); err != nil {
		t.Fatal(err)
	}
	if out, err := s.rounds.ListConferenceRounds(s.as(claudia), &commv1.ListConferenceRoundsRequest{}); err != nil || !proto.Equal(out.Kept, kept) {
		t.Errorf("her choice: %v %v", out, err)
	}
	s.want("a level there is not", keep(&commv1.ConferenceView{LevelId: key()}), codes.InvalidArgument, "choice")
	s.want("a status there is not", keep(&commv1.ConferenceView{Status: 99}), codes.InvalidArgument, "choice")
	// Claudia is in no team above, so she reads nothing of that level, and somebody of no team reads nothing at all.
	if r := s.row(claudia, id, "Keller Norah"); r != nil {
		t.Errorf("another level: %v", r)
	}
	s.exec(`DELETE FROM conference_round_team WHERE user_id = $1::uuid`, s.user(claudia))
	_, err = s.rounds.GetConferenceRound(s.as(claudia), &commv1.GetConferenceRoundRequest{RoundId: id})
	s.want("in no team", err, codes.NotFound, "round")
	if out, err := s.rounds.ListConferenceRounds(s.as(claudia), &commv1.ListConferenceRoundsRequest{}); err != nil || len(out.Rounds) != 0 {
		t.Errorf("her rounds: %v %v", out, err)
	}
	// Whoever is a parent of the child reads as a parent, also the coach himself: his own conference, without a word of the team.
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, s.user(lukas), monday)
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, valid_period, custody, academic_view, billing, pickup, consent_authority, info_only) SELECT $1::uuid, guardian_id, daterange('2026-08-17', NULL), true, true, false, true, true, false FROM guardians WHERE user_id = $2::uuid`, leo, s.user(lukas))
	if r := s.row(lukas, id, "Keller Leo"); r == nil || r.Remark != "" || r.Manage || r.Inside || r.Version != 0 || len(r.GuardianIds) != 0 {
		t.Errorf("his own child: %v", r)
	}
	s.want("he writes about his own child", remark(lukas, "x"), codes.PermissionDenied, "student")
	// What a family reads holds none of it, and neither does an event.
	if text := fmt.Sprint(s.family(mirjam), s.told(mirjam), s.told(sandra), s.told(claudia)); strings.Contains(text, "GEHEIM") {
		t.Errorf("it reached somebody else: %s", text)
	}
	if n := get[int](s, `SELECT count(*) FROM domain_events e WHERE position('GEHEIM'::bytea IN e.payload) > 0`); n != 0 {
		t.Errorf("%d events hold it", n)
	}
}

// Nobody free, told to the school admins once.
// @UJ-04.E91
func TestRounds_noFreeTime(t *testing.T) {
	s := newSite(t)
	r := s.newRound()
	r.Groups[0].Settings.Starts = []string{"08:00"}
	id, err := s.saveRound(andrea, r)
	if err != nil {
		t.Fatal(err)
	}
	s.openRound(id)
	s.morningOf(time.October, 29)
	unplaced := 0
	for _, x := range s.readRound(andrea, id).Rows {
		if x.Unplaced {
			unplaced++
		}
	}
	if unplaced == 0 {
		t.Fatal("everybody has a slot")
	}
	s.last(karin, fmt.Sprintf("1. Elterngespräch: Für %d Gespräche fand Schulkern keine freie Zeit.", unplaced))
	n := len(s.told(karin))
	s.morningOf(time.October, 31)
	if got := s.told(karin); len(got) != n {
		t.Errorf("she hears it every morning: %q", got[n:])
	}
	// More slots and a later deadline: the family that has none reads both and is asked again.
	who := sandra
	if s.offers(sandra, "Mael").Booked {
		who = mirjam
	}
	open := s.readRound(andrea, id).Round
	at := slices.IndexFunc(open.Groups, func(g *commv1.ConferenceGroup) bool { return g.Settings.ForAll })
	open.Groups[at].Deadline, open.Groups[at].Settings.Starts = day(2026, 11, 1), morning
	if _, err := s.saveRound(andrea, open); err != nil {
		t.Fatal(err)
	}
	s.run()
	first := map[string]string{sandra: "Mael", mirjam: "Leo"}[who]
	s.last(who, "1. Elterngespräch für "+first+" am 04.11.2026: Bitte tragen Sie sich bis am 01.11.2026 ein. Sonst teilen wir Ihnen einen Termin zu.")
	if got := startsOf(s.offers(who, first)); !strings.HasPrefix(got, "08:25, 08:50") {
		t.Errorf("the new times are not there: %s", got)
	}
}

// UJ-04.S90: the templates of the school.
func TestRounds_templates(t *testing.T) {
	s := newSite(t)
	settings := func() *commv1.ConferenceSettings {
		return &commv1.ConferenceSettings{LevelId: s.level(primar), Minutes: 25, Starts: []string{"08:40", "08:00"}, ForAll: true, DeadlineDays: 14, Remind: true, RemindDays: 3, Assign: true,
			Texts: []string{"Bis {Frist} für {Vorname}!", "", "", ""}}
	}
	save := func(p *commv1.ConferencePlan) (*commv1.ConferencePlan, error) {
		out, err := s.rounds.SaveConferencePlan(s.as(karin), &commv1.SaveConferencePlanRequest{IdempotencyKey: key(), Plan: p})
		return out.GetPlan(), err
	}
	for _, x := range []struct {
		field  string
		change func(*commv1.ConferenceSettings)
	}{
		{"minutes", func(x *commv1.ConferenceSettings) { x.Minutes = 4 }},
		{"starts", func(x *commv1.ConferenceSettings) { x.Starts = []string{"08:00", "08:10"} }},
		{"starts", func(x *commv1.ConferenceSettings) { x.Starts = []string{"23:50"} }},
		{"starts", func(x *commv1.ConferenceSettings) { x.Starts = nil }},
		{"remind_days", func(x *commv1.ConferenceSettings) { x.RemindDays = 0 }},
		{"assign", func(x *commv1.ConferenceSettings) { x.ForAll = false }},
		{"deadline_days", func(x *commv1.ConferenceSettings) { x.DeadlineDays = 0 }},
		{"groups", func(x *commv1.ConferenceSettings) { x.LevelId = key() }},
		{"texts", func(x *commv1.ConferenceSettings) { x.Texts = []string{"a"} }},
		{"texts", func(x *commv1.ConferenceSettings) { x.Texts[1] = strings.Repeat("a", 501) }},
	} {
		g := settings()
		x.change(g)
		_, err := save(&commv1.ConferencePlan{Name: "Runde", Groups: []*commv1.ConferenceSettings{g}})
		s.want(x.field, err, codes.InvalidArgument, x.field)
	}
	_, err := save(&commv1.ConferencePlan{Name: " ", Groups: []*commv1.ConferenceSettings{settings()}})
	s.want("no name", err, codes.InvalidArgument, "name")
	_, err = save(&commv1.ConferencePlan{Name: "Runde", Groups: []*commv1.ConferenceSettings{settings(), settings()}})
	s.want("a level twice", err, codes.InvalidArgument, "groups")
	_, err = save(&commv1.ConferencePlan{Name: "Runde"})
	s.want("no level", err, codes.InvalidArgument, "groups")

	p, err := save(&commv1.ConferencePlan{Name: "1. Elterngespräch", Groups: []*commv1.ConferenceSettings{settings()}})
	if err != nil || p.Groups[0].Starts[0] != "08:00" || p.Groups[0].DeadlineDays != 14 {
		t.Fatalf("the template: %v %v", p, err)
	}
	_, err = save(&commv1.ConferencePlan{Name: "1. elterngespräch", Groups: []*commv1.ConferenceSettings{settings()}})
	s.want("the name twice", err, codes.AlreadyExists, "name")
	p.Name = "Erstes Gespräch"
	if _, err := save(p); err != nil {
		t.Fatal(err)
	}
	_, err = save(p)
	s.want("an old version", err, codes.Aborted, "stale")
	r := s.newRound()
	list, err := s.rounds.ListConferencePlans(s.as(andrea), &commv1.ListConferencePlansRequest{})
	if err != nil || len(list.Plans) != 1 || len(list.Dates) != 1 || len(list.Levels) != 4 || len(list.DefaultTexts) != 3*len(i18n.Locales) || !strings.Contains(list.DefaultTexts[0], "{Frist}") {
		t.Fatalf("the form: %v %v", list, err)
	}
	remove := func(id string, version int64) error {
		_, err := s.rounds.RemoveConferencePlan(s.as(karin), &commv1.RemoveConferencePlanRequest{IdempotencyKey: key(), PlanId: id, Version: version})
		return err
	}
	s.want("removing an old version", remove(p.PlanId, 1), codes.Aborted, "stale")
	s.want("no template", remove("x", 1), codes.NotFound, "plan")
	if err := remove(p.PlanId, 2); err != nil {
		t.Error(err)
	}
	s.want("gone", remove(p.PlanId, 2), codes.NotFound, "plan")

	// The text of the school reaches the families.
	r.Groups[0].Settings.Texts = settings().Texts
	id, err := s.saveRound(andrea, r)
	if err != nil {
		t.Fatal(err)
	}
	s.openRound(id)
	s.morningOf(time.October, 25)
	s.last(sandra, "Bis 28.10.2026 für Mael! Sonst teilen wir Ihnen einen Termin zu.")
}

// UJ-04.S91: a round changes until it is open, afterwards only what still can.
func TestRounds_changing(t *testing.T) {
	s := newSite(t)
	for what, x := range map[string]struct {
		change func(*commv1.ConferenceRound)
		field  string
	}{
		"no date":                  {func(r *commv1.ConferenceRound) { r.Groups[0].DateId = "" }, "date_id"},
		"a date there is not":      {func(r *commv1.ConferenceRound) { r.Groups[0].DateId = key() }, "date_id"},
		"a deadline after the day": {func(r *commv1.ConferenceRound) { r.Groups[0].Deadline = day(2026, 11, 4) }, "deadline"},
		"a deadline that is over":  {func(r *commv1.ConferenceRound) { r.Groups[0].Deadline = day(2026, 9, 1) }, "deadline"},
		"no groups":                {func(r *commv1.ConferenceRound) { r.Groups = nil }, "groups"},
		"a group of nowhere":       {func(r *commv1.ConferenceRound) { r.Groups[0].GroupId = key() }, "groups"},
	} {
		bad := s.newRound()
		x.change(bad)
		_, err := s.saveRound(andrea, bad)
		s.want(what, err, codes.InvalidArgument, x.field)
	}
	s.exec(`DELETE FROM school_dates`)
	id, err := s.saveRound(andrea, s.newRound())
	if err != nil {
		t.Fatal(err)
	}
	below := func(r *commv1.ConferenceRound) *commv1.ConferenceGroup {
		return r.Groups[slices.IndexFunc(r.Groups, func(g *commv1.ConferenceGroup) bool { return g.Settings.ForAll })]
	}
	if err := s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Team = append(r.Team, s.user(claudia)) }); err != nil {
		t.Fatal(err)
	}
	// Another group for the primary school in the place of the old one: the team stays with the child.
	now := s.readRound(andrea, id).Round
	below(now).GroupId = ""
	if _, err := s.saveRound(andrea, now); err != nil {
		t.Fatal(err)
	}
	if got := s.row(lukas, id, "Keller Leo"); len(got.Team) != 2 {
		t.Errorf("her team is gone: %v", got)
	}
	now.Groups = s.readRound(andrea, id).Round.Groups
	_, err = s.saveRound(andrea, now)
	s.want("an old version", err, codes.Aborted, "stale")
	// The date of the school year moves, and so does the round.
	s.exec(`UPDATE school_dates SET first_day = '2026-11-11', last_day = '2026-11-11'`)
	if d := s.readRound(andrea, id).Round.Groups[0].Day; d.Day != 11 {
		t.Errorf("the round stays on %v", d)
	}
	s.openRound(id)
	leo := s.student("Leo", "Keller")
	if _, err := s.book(mirjam, s.slotAt(mirjam, "Leo", "08:25"), leo, false); err != nil {
		t.Fatal(err)
	}
	now = s.readRound(andrea, id).Round
	below(now).Settings.Minutes = 15
	_, err = s.saveRound(andrea, now)
	s.want("another length", err, codes.FailedPrecondition, "opened")
	below(now).Settings.Minutes, below(now).Settings.Starts = 20, []string{"14:00", "15:00"}
	out, err := s.rounds.SaveConferenceRound(s.as(andrea), &commv1.SaveConferenceRoundRequest{IdempotencyKey: key(), Round: now})
	if err != nil || out.Kept != 1 {
		t.Fatalf("the slot that is booked stays: %v %v", out, err)
	}
	s.eq("the new times", startsOf(s.offers(sandra, "Mael")), "14:00, 15:00")
	s.eq("hers", s.mine(mirjam), "Leo bei Lukas Meier, Claudia Schmid 08:25-08:45")
	// The date moves again: the round stays, and the office reads that.
	s.exec(`UPDATE school_dates SET first_day = '2026-11-12', last_day = '2026-11-12'`)
	if g := s.readRound(andrea, id).Round.Groups[0]; g.Day.Day != 11 || g.MovedTo.GetDay() != 12 {
		t.Errorf("an open round moved: %v", g)
	}
	version := s.readRound(andrea, id).Round.Version
	_, err = s.rounds.RemoveConferenceRound(s.as(andrea), &commv1.RemoveConferenceRoundRequest{IdempotencyKey: key(), RoundId: id, Version: version})
	s.want("removing an open round", err, codes.FailedPrecondition, "opened")
	_, err = s.rounds.OpenConferenceRound(s.as(andrea), &commv1.OpenConferenceRoundRequest{IdempotencyKey: key(), RoundId: id, Version: version})
	s.want("opening it twice", err, codes.FailedPrecondition, "opened")

	// A team that changes while the conference is booked must be free, and everybody hears of it.
	s.offer(ryser, &commv1.PublishConferencesRequest{IdempotencyKey: key(), Audience: s.klasse("5./6. Klasse"), Day: day(2026, 11, 11), First: "08:30", Count: 1, Minutes: 30})
	team := func(emails ...string) error {
		return s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) {
			r.Team = nil
			for _, e := range emails {
				r.Team = append(r.Team, s.user(e))
			}
		})
	}
	s.want("a colleague who is taken", team(lukas, ryser), codes.FailedPrecondition, "busy")
	if err := team(lukas, hofer); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "Gespräch zu Leo am 11.11.2026, 08:25 mit Lukas Meier, Miriam Hofer: Der Termin steht fest.")
	s.last(claudia, "Gespräch zu Leo am 11.11.2026, 08:25: findet neu ohne dich statt.")
	s.want("excluding her now", s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Excluded = true }), codes.FailedPrecondition, "opened")
	s.want("nobody", team(), codes.InvalidArgument, "team")
	s.want("a parent in the team", team(lukas, reto), codes.InvalidArgument, "team")
	s.want("the same person twice", team(lukas, lukas), codes.InvalidArgument, "team")
	s.want("not her coach", s.child(ryser, id, "Keller Leo", func(*commv1.SaveConferenceChildRequest) {}), codes.PermissionDenied, "student")

	// The next round begins with the team of this one.
	next := s.newRound()
	next.Name = "2. Elterngespräch"
	second, err := s.saveRound(andrea, next)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.row(lukas, second, "Keller Leo"); len(r.Team) != 2 || r.Team[1].Name != "Miriam Hofer" {
		t.Errorf("the team of the last conference: %v", r)
	}
	if list, err := s.rounds.ListConferenceRounds(s.as(lukas), &commv1.ListConferenceRoundsRequest{}); err != nil || len(list.Rounds) != 2 || list.Rounds[0].RoundId != second {
		t.Errorf("the next round first: %v %v", list, err)
	}
	if _, err := s.rounds.RemoveConferenceRound(s.as(andrea), &commv1.RemoveConferenceRoundRequest{IdempotencyKey: key(), RoundId: second, Version: 1}); err != nil {
		t.Error(err)
	}
}

// UJ-04.S92, E93: a child who comes to the school after the opening is not invited until somebody says so; one who left has no conference any more.
func TestRounds_comingAndGoing(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	enrolled := func(student, until string) {
		s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-08-17', $2::date) WHERE student_id = $1::uuid`, student, until)
	}
	enrolled(leo, "2026-10-01")
	id := s.opened()
	if s.row(andrea, id, "Keller Leo") != nil {
		t.Fatal("Leo is not at the school on that day")
	}
	enrolled(leo, "2027-07-03")
	if _, err := s.book(sandra, s.slotAt(sandra, "Mael", "08:00"), mael, false); err != nil {
		t.Fatal(err)
	}
	enrolled(mael, "2026-09-22")
	s.morningOf(time.September, 22)
	if r := s.row(andrea, id, "Keller Leo"); r == nil || r.Status != notInvited {
		t.Fatalf("Leo has just come: %v", r)
	}
	if n := get[int](s, `SELECT count(*)::int FROM conference_bookings WHERE status = 'CONFIRMED'`); n != 0 {
		t.Errorf("%d conferences about a child who has left", n)
	}
	if err := s.child(lukas, id, "Keller Leo", func(r *commv1.SaveConferenceChildRequest) { r.Excluded = false }); err != nil {
		t.Fatal(err)
	}
	s.last(mirjam, "1. Elterngespräch für Leo am 04.11.2026: Bitte tragen Sie sich bis am 28.10.2026 ein. Sonst teilen wir Ihnen einen Termin zu.")
	if got := startsOf(s.offers(mirjam, "Leo")); !strings.HasPrefix(got, "08:00, ") {
		t.Errorf("the slot of the child who left is free again: %s", got)
	}
}

// REQ-CUST-COMM-027: the remarks go with the school year; that a conference took place stays while the child is at the school.
func TestRounds_retention(t *testing.T) {
	s := newSite(t)
	id := s.opened(func(id string) {
		if err := s.child(lukas, id, "Wyss Mael", func(r *commv1.SaveConferenceChildRequest) { r.Excluded, r.Reason = true, "Grund" }); err != nil {
			t.Fatal(err)
		}
	})
	leo := s.student("Leo", "Keller")
	if err := s.bookWith(mirjam, s.slotAt(mirjam, "Leo", "08:00"), leo, "Lesen"); err != nil {
		t.Fatal(err)
	}
	if err := s.answerRound(mirjam, "Norah", commv1.ConferenceAnswer_CONFERENCE_ANSWER_NONE, "Danke"); err != nil {
		t.Fatal(err)
	}
	r := s.row(lukas, id, "Keller Leo")
	if _, err := s.rounds.SaveConferenceRemark(s.as(lukas), &commv1.SaveConferenceRemarkRequest{IdempotencyKey: key(), RoundId: id, StudentId: leo, Version: r.Version, Remark: "intern"}); err != nil {
		t.Fatal(err)
	}
	words := func() int {
		return get[int](s, `SELECT ((SELECT count(*) FROM conference_bookings WHERE note IS NOT NULL) + (SELECT count(*) FROM conference_answers WHERE note IS NOT NULL)
			+ (SELECT count(*) FROM conference_round_students WHERE remark IS NOT NULL) + (SELECT count(*) FROM conference_round_students WHERE exclude_reason IS NOT NULL))::int`)
	}
	past := func(email string) (*commv1.ListChildConferencesResponse, error) {
		return s.rounds.ListChildConferences(s.as(email), &commv1.ListChildConferencesRequest{StudentId: leo})
	}
	clean := func(day time.Time) {
		if err := comm.Retention(context.Background(), s.pool, day); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := past(lukas); err != nil || len(list.Conferences) != 0 {
		t.Errorf("before it took place: %v %v", list, err)
	}
	last := time.Date(2027, 7, 2, 12, 0, 0, 0, clock.Zurich)
	clean(last)
	if n := words(); n != 4 {
		t.Errorf("on the last day of the year %d of 4 remarks are there", n)
	}
	clean(last.AddDate(0, 0, 1))
	if n := words(); n != 0 {
		t.Errorf("%d remarks stay after the year", n)
	}
	s.clock.Set(last)
	list, err := past(lukas)
	if err != nil || len(list.Conferences) != 1 || list.Conferences[0].RoundName != "1. Elterngespräch" || !slices.Equal(list.Conferences[0].Team, []string{"Lukas Meier"}) {
		t.Errorf("that it took place: %v %v", list, err)
	}
	_, err = past(ryser)
	s.want("a teacher of another class", err, codes.PermissionDenied, "student")
	// She leaves: nothing of it stays.
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-08-17', '2027-06-01') WHERE student_id = $1::uuid`, leo)
	clean(last)
	if n := get[int](s, `SELECT ((SELECT count(*) FROM conference_bookings WHERE student_id = $1::uuid) + (SELECT count(*) FROM conference_round_students WHERE student_id = $1::uuid))::int`, leo); n != 0 {
		t.Errorf("%d rows of a child who left", n)
	}
}
