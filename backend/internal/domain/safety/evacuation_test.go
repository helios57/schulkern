package safety_test

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

const (
	petra   = "petra.lang@example.ch"
	andrea  = "andrea.brunner@example.ch"
	there   = safetyv1.EvacuationState_EVACUATION_STATE_PRESENT
	missing = safetyv1.EvacuationState_EVACUATION_STATE_MISSING
	notHere = safetyv1.EvacuationState_EVACUATION_STATE_NOT_HERE
	open    = safetyv1.EvacuationState_EVACUATION_STATE_OPEN
	aDrill  = safetyv1.EvacuationKind_EVACUATION_KIND_DRILL
	anAlarm = safetyv1.EvacuationKind_EVACUATION_KIND_EMERGENCY
)

var tuesday = time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)

func (s *school) at(day int, at string) {
	s.t.Helper()
	x, err := time.Parse("15:04", at)
	if err != nil {
		s.t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 1, day, x.Hour(), x.Minute(), 0, 0, clock.Zurich))
}

func (s *school) as(who string) context.Context {
	ctx, ok := s.known[who]
	if !ok {
		if ctx = testfx.As(s.t, s.pool, who); s.known != nil {
			s.known[who] = ctx
		}
	}
	return ctx
}

func (s *school) id(name string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce((SELECT student_id FROM students WHERE first_name || ' ' || last_name = $1), (SELECT user_id FROM users WHERE first_name || ' ' || last_name = $1))::text`, name)
}

func start(ctx context.Context, svc *safety.Attendance, kind safetyv1.EvacuationKind, site string, ago time.Duration) (*safetyv1.StartEvacuationResponse, error) {
	return svc.StartEvacuation(ctx, &safetyv1.StartEvacuationRequest{IdempotencyKey: key(), Kind: kind, SiteId: site, AgoMs: ago.Milliseconds()})
}

func (s *school) starts(who string, svc *safety.Attendance, kind safetyv1.EvacuationKind) *safetyv1.StartEvacuationResponse {
	s.t.Helper()
	out, err := start(s.as(who), svc, kind, s.lernwil, 0)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *school) list(who string, svc *safety.Attendance, id string) *safetyv1.GetEvacuationResponse {
	s.t.Helper()
	out, err := svc.GetEvacuation(s.as(who), &safetyv1.GetEvacuationRequest{EvacuationId: id})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func tick(person string, state safetyv1.EvacuationState, ago time.Duration, replaces ...string) *safetyv1.EvacuationMark {
	return &safetyv1.EvacuationMark{Id: key(), PersonId: person, State: state, AgoMs: ago.Milliseconds(), Replaces: replaces}
}

func (s *school) ticks(who string, svc *safety.Attendance, id string, marks ...*safetyv1.EvacuationMark) []string {
	s.t.Helper()
	out, err := svc.MarkEvacuation(s.as(who), &safetyv1.MarkEvacuationRequest{EvacuationId: id, Marks: marks})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.TooLate
}

func of(a *safetyv1.GetEvacuationResponse, name string) *safetyv1.EvacuationPerson {
	i := slices.IndexFunc(a.People, func(p *safetyv1.EvacuationPerson) bool { return p.FullName == name || p.Name == name })
	if i < 0 {
		return nil
	}
	return a.People[i]
}

// gone are the people whom the page names as missing, and those who have no answer.
func gone(a *safetyv1.GetEvacuationResponse) (missingIDs, unsettled []string) {
	for _, p := range a.People {
		switch {
		case p.State == missing || p.State == open && p.Group == safetyv1.EvacuationGroup_EVACUATION_GROUP_EXPECTED:
			missingIDs = append(missingIDs, p.Id)
		case p.State == open && (p.Group == safetyv1.EvacuationGroup_EVACUATION_GROUP_JUST_LEFT || p.Group == safetyv1.EvacuationGroup_EVACUATION_GROUP_ABOUT_TO_COME):
			unsettled = append(unsettled, p.Id)
		}
	}
	return missingIDs, unsettled
}

func (s *school) all(who string, svc *safety.Attendance, id string, but ...string) {
	s.t.Helper()
	var marks []*safetyv1.EvacuationMark
	for _, p := range s.list(who, svc, id).People {
		if p.Group == safetyv1.EvacuationGroup_EVACUATION_GROUP_EXPECTED && p.State == open && !slices.Contains(but, p.FullName) {
			marks = append(marks, tick(p.Id, there, 0))
		}
	}
	s.ticks(who, svc, id, marks...)
}

func (s *school) end(who string, svc *safety.Attendance, id, told string) error {
	s.t.Helper()
	m, u := gone(s.list(who, svc, id))
	return second(svc.EndEvacuation(s.as(who), &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id, Told: told, MissingIds: m, UnsettledIds: u}))
}

func (s *school) found(who string, svc *safety.Attendance, id, person string) error {
	return second(svc.AnswerOpenPerson(s.as(who), &safetyv1.AnswerOpenPersonRequest{IdempotencyKey: key(), EvacuationId: id, PersonId: person, Answer: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_FOUND}))
}

// notices are what the people read about alarms: "Karin: started DRILL|14:00|12.01.2027|Lernwil ".
func (s *school) notices() []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT u.first_name, n.payload FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 ORDER BY n.created_at, u.first_name`, safety.KindAlarm)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var who string
		var payload []byte
		if err := rows.Scan(&who, &payload); err != nil {
			s.t.Fatal(err)
		}
		p, err := notify.ParseParams(payload)
		if err != nil {
			s.t.Fatal(err)
		}
		out = append(out, who+": "+strings.Join([]string{p.Subject, p.Before, p.After}, " "))
	}
	return out
}

func told(list []string, what string) (who []string) {
	for _, n := range list {
		if name, rest, _ := strings.Cut(n, ": "); strings.HasPrefix(rest, what) {
			who = append(who, name)
		}
	}
	return who
}

// An alarm from the start to the log: who is on it, who hears of it, the numbers, and what the log keeps (UJ-09.S84, S86).
func TestEvacuation(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	s.exec(`INSERT INTO visits (day, site_id, parts, first_name, last_name, eats, updated_at) VALUES ('2027-01-12', $1::uuid, B'011', 'Sara', 'Wenger', false, '2027-01-11')`, s.lernwil)
	a := s.starts(claudia, svc, aDrill)
	if a.Joined || a.EmergencyRuns {
		t.Fatalf("the first start: %v", a)
	}
	id := a.EvacuationId
	l := s.list(claudia, svc, id)
	if e := l.Evacuation; e.Since != "14:00" || e.StartedBy != "Claudia Schmid" || e.Site.GetName() != "Lernwil" || e.Kind != aDrill || !e.Mine || e.Quiet || e.QuietInSeconds != 1801 || e.End != nil {
		t.Errorf("the alarm: %v", e)
	}
	if p := of(l, "Emma Vogel"); p == nil || p.Name != "Emma V." || p.ClassName == "" || p.Who != safetyv1.EvacuationWho_EVACUATION_WHO_CHILD || p.State != open || p.Level == "" {
		t.Errorf("Emma: %v", p)
	}
	if of(l, "Leo Keller") != nil || of(l, "Sara W.") == nil || l.Unknown || l.NoNumbers || l.Counting || l.Me != "Claudia Schmid" || len(l.Levels) == 0 {
		t.Errorf("the list: %v", l)
	}
	// Lukas Meier has no plan; nobody of the families hears of it, and whoever started it knows.
	who := told(s.notices(), "started DRILL|14:00|12.01.2027|Lernwil")
	for _, name := range []string{"Petra", "Karin", "Andrea", "Lukas"} {
		if !slices.Contains(who, name) {
			t.Errorf("%s does not hear of it: %v", name, who)
		}
	}
	if slices.Contains(who, "Claudia") || slices.Contains(who, "Mirjam") {
		t.Errorf("told: %v", who)
	}

	// Two tick Emma at once: she counts once. One takes back what she has seen, and somebody else's tick stays.
	emma, leo := s.id("Emma Vogel"), s.id("Leo Keller")
	mine := tick(emma, there, 0)
	s.ticks(petra, svc, id, mine)
	s.ticks(lukas, svc, id, tick(emma, there, 0))
	s.ticks(petra, svc, id, tick(emma, open, 0, mine.Id))
	if p := of(s.list(petra, svc, id), "Emma Vogel"); p.State != there || len(p.Ticks) != 2 || p.Ticks[0].By == "" {
		t.Errorf("Emma, ticked by two: %v", p)
	}
	// Leo came over from Spielhausen, Ruth from nowhere.
	guest := &safetyv1.EvacuationMark{Id: key(), PersonId: key(), State: there, FirstName: " Ruth ", LastName: "Keller"}
	s.ticks(claudia, svc, id, tick(leo, there, 0), guest, tick(s.id("Beat Zimmermann"), there, 0))
	l = s.list(claudia, svc, id)
	if p := of(l, "Leo Keller"); p == nil || p.Group != safetyv1.EvacuationGroup_EVACUATION_GROUP_ADDED || p.State != there {
		t.Fatalf("Leo: %v", p)
	}
	if p := of(l, "Ruth K."); p == nil || p.Who != safetyv1.EvacuationWho_EVACUATION_WHO_VISITOR {
		t.Errorf("Ruth: %v", p)
	}
	if p := of(l, "Beat Zimmermann"); p == nil || p.Who != safetyv1.EvacuationWho_EVACUATION_WHO_ADULT || !l.Counting {
		t.Errorf("Beat: %v", p)
	}
	s.ticks(claudia, svc, id, tick(leo, open, 0, of(l, "Leo Keller").Ticks[0].Id))
	if of(s.list(claudia, svc, id), "Leo Keller") != nil {
		t.Error("Leo was taken back and is still there")
	}

	// *Es ist ein Ernstfall* belongs to whoever counts.
	turn := func(who string) error {
		return second(svc.TurnIntoEmergency(s.as(who), &safetyv1.TurnIntoEmergencyRequest{IdempotencyKey: key(), EvacuationId: id}))
	}
	want(t, "Karin has ticked nobody", turn(karin), codes.FailedPrecondition, "not_counting")
	if err := turn(petra); err != nil {
		t.Fatal(err)
	}
	if err := turn(petra); err != nil {
		t.Errorf("a second time: %v", err)
	}
	if l = s.list(petra, svc, id); l.Evacuation.Kind != anAlarm || l.Reopened || of(l, "Emma Vogel").State != there {
		t.Errorf("the emergency: %v", l.Evacuation)
	}
	if who := told(s.notices(), "turned EMERGENCY|14:00"); !slices.Contains(who, "Claudia") || !slices.Contains(who, "Karin") || slices.Contains(who, "Petra") {
		t.Errorf("told of the emergency: %v", who)
	}

	// Somebody is missing: the page names her, and who was told is needed; what the page showed must still hold.
	s.at(12, "14:10")
	s.all(petra, svc, id, "Mia Roth", "Sara W.", "Claudia Schmid")
	s.ticks(petra, svc, id, tick(s.id("Kevin Imhof"), notHere, 0, of(s.list(petra, svc, id), "Kevin Imhof").Ticks[0].Id))
	want(t, "nobody was told", s.end(karin, svc, id, " "), codes.InvalidArgument, "told")
	want(t, "too long", s.end(karin, svc, id, strings.Repeat("x", 201)), codes.InvalidArgument, "told")
	want(t, "the page said nobody", second(svc.EndEvacuation(s.as(karin), &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id, Told: "x"})), codes.Aborted, "stale")
	s.at(12, "14:16")
	if err := s.end(karin, svc, id, "Einsatzleitung"); err != nil {
		t.Fatal(err)
	}
	want(t, "ended already", s.end(karin, svc, id, "x"), codes.FailedPrecondition, "ended")
	want(t, "an emergency after the end", turn(petra), codes.FailedPrecondition, "ended")
	l = s.list(andrea, svc, id)
	if e := l.Evacuation.End; e.GetClock() != "14:16" || e.By != "Karin Tobler" || e.Told != "Einsatzleitung" || e.Minutes != 16 || e.NotEnded || !proto.Equal(e.Missing, &safetyv1.EvacuationCount{Children: 1, Adults: 1, Visits: 1}) ||
		l.Evacuation.Unanswered != 2 || !l.MayAnswer {
		t.Errorf("the end: %v", l.Evacuation)
	}
	if who := told(s.notices(), "ended EMERGENCY|14:00|12.01.2027|Lernwil 1|1|1"); !slices.Contains(who, "Petra") {
		t.Errorf("told of the end: %v", s.notices())
	}

	// The visits of the day are deleted, the log keeps the initial; a tick that comes now changes no number.
	s.exec(`DELETE FROM visits`)
	mia := s.id("Mia Roth")
	s.at(12, "14:20")
	s.ticks(lukas, svc, id, tick(mia, there, 8*time.Minute))
	l = s.list(karin, svc, id)
	if p := of(l, "Mia Roth"); p.State != open || p.Late.GetClock() != "14:12" || p.Late.GetBy() != "Lukas Meier" || l.Evacuation.End.Missing.Children != 1 {
		t.Errorf("Mia, seen late: %v", p)
	}
	logged, err := svc.GetEvacuationLog(s.as(andrea), &safetyv1.GetEvacuationLogRequest{EvacuationId: id})
	if err != nil {
		t.Fatal(err)
	}
	if len(logged.Starts) != 2 || logged.Starts[0].By != "Claudia Schmid" || logged.Starts[0].Kind != aDrill || !logged.Starts[1].Turned || logged.Starts[1].By != "Petra Lang" {
		t.Errorf("the starts: %v", logged.Starts)
	}
	if len(logged.Missing) != 3 || logged.NotHere != 1 || logged.Added != 2 || logged.Expected != logged.Present-2+3+1 {
		t.Errorf("the numbers: expected %d, there %d, gone %d, added %d, missing %v", logged.Expected, logged.Present, logged.NotHere, logged.Added, logged.Missing)
	}
	last := logged.Lines[slices.IndexFunc(logged.Lines, func(x *safetyv1.EvacuationLogLine) bool { return x.Late })]
	if last.Clock != "14:12" || last.Received != "14:20" || last.Name != "Mia R." || !strings.Contains(fmt.Sprint(logged.Missing), "Sara W.") || strings.Contains(fmt.Sprint(logged), "Wenger") {
		t.Errorf("the late line: %v", last)
	}

	// Found: whoever reads the list says so, once for each.
	if err := s.found(lukas, svc, id, s.id("Claudia Schmid")); err != nil {
		t.Fatal(err)
	}
	want(t, "twice", s.found(lukas, svc, id, s.id("Claudia Schmid")), codes.FailedPrecondition, "answered")
	want(t, "Emma was there", s.found(lukas, svc, id, emma), codes.NotFound, "person")
	want(t, "no answer", second(svc.AnswerOpenPerson(s.as(lukas), &safetyv1.AnswerOpenPersonRequest{IdempotencyKey: key(), EvacuationId: id, PersonId: mia,
		Answer: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_HOME})), codes.InvalidArgument, "answer")
	if n := s.list(karin, svc, id).Evacuation.Unanswered; n != 1 {
		t.Errorf("%d without an answer", n)
	}
	past, err := svc.ListEvacuations(s.as(karin), &safetyv1.ListEvacuationsRequest{})
	if err != nil || len(past.Evacuations) != 1 || past.More || past.Evacuations[0].Id != id {
		t.Errorf("the alarms: %v, %v", past, err)
	}
	if older, err := svc.ListEvacuations(s.as(karin), &safetyv1.ListEvacuationsRequest{BeforeId: id}); err != nil || len(older.Evacuations) != 0 {
		t.Errorf("before the first: %v, %v", older, err)
	}
}

// Two people start at the same moment, one a drill and one an emergency: one alarm, an emergency, both starts in the log; a drill at the other site goes
// on by itself, and one that is asked for while the emergency runs starts nothing (UJ-09.E82).
func TestEvacuation_startedTwice(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	other, err := start(s.as(karin), svc, aDrill, s.spielhausen, 0)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		s.exec(`DELETE FROM evacuation_events WHERE event_id <> $1::uuid`, other.EvacuationId)
		s.exec(`DELETE FROM background_jobs`)
		var wg sync.WaitGroup
		got := make([]*safetyv1.StartEvacuationResponse, 2)
		for i, x := range []struct {
			who  string
			kind safetyv1.EvacuationKind
		}{{lukas, aDrill}, {petra, anAlarm}} {
			ctx := s.as(x.who)
			wg.Go(func() {
				var err error
				if got[i], err = start(ctx, svc, x.kind, s.lernwil, 0); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			return
		}
		if got[0].EvacuationId != got[1].EvacuationId || got[0].Joined == got[1].Joined {
			t.Fatalf("two alarms: %v", got)
		}
		l := s.list(lukas, svc, got[0].EvacuationId)
		if l.Evacuation.Kind != anAlarm || s.text(`SELECT count(*)::text FROM evacuation_starts WHERE event_id = $1::uuid`, got[0].EvacuationId) != "2" ||
			s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1`, safety.JobQuiet) != "1" {
			t.Fatalf("the alarm: %v", l.Evacuation)
		}
	}
	// Whoever was first above is chance: here the drill was, and the emergency of the same moment turns it.
	s.exec(`DELETE FROM evacuation_events WHERE event_id <> $1::uuid`, other.EvacuationId)
	first, turned := s.starts(lukas, svc, aDrill), s.starts(petra, svc, anAlarm)
	if l := s.list(lukas, svc, first.EvacuationId); first.Joined || !turned.Joined || turned.EvacuationId != first.EvacuationId || l.Evacuation.Kind != anAlarm {
		t.Fatalf("a drill, and an emergency at the same moment: %v, %v, %v", first, turned, l.Evacuation)
	}
	runs, err := svc.ListRunningEvacuations(s.as(lukas), &safetyv1.ListRunningEvacuationsRequest{})
	if err != nil || len(runs.Running) != 2 || len(runs.Open) != 0 || !slices.ContainsFunc(runs.Running, func(e *safetyv1.Evacuation) bool { return e.Site.Name == "Spielhausen" && e.Kind == aDrill }) {
		t.Errorf("what runs: %v, %v", runs, err)
	}
	if a := s.starts(andrea, svc, aDrill); !a.EmergencyRuns || !a.Joined {
		t.Errorf("a drill during an emergency: %v", a)
	}
	// The same start sent twice is one.
	req := &safetyv1.StartEvacuationRequest{IdempotencyKey: key(), Kind: anAlarm, SiteId: s.lernwil}
	a, err1 := svc.StartEvacuation(s.as(andrea), req)
	b, err2 := svc.StartEvacuation(s.as(andrea), req)
	if err1 != nil || err2 != nil || !proto.Equal(a, b) {
		t.Errorf("sent twice: %v %v, %v %v", a, err1, b, err2)
	}
}

// An emergency that is started while a drill runs opens everybody again; the ticks of the drill are hints, also one that arrives later. Whom a pickup
// restriction names reads a running alarm the same with the child on it and without (UJ-09.E92).
// @UJ-09.E92
func TestEvacuation_emergencyAfterADrill(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	id := s.starts(lukas, svc, aDrill).EvacuationId
	emma, mia := s.id("Emma Vogel"), s.id("Mia Roth")
	s.at(12, "14:05")
	s.ticks(lukas, svc, id, tick(emma, there, 0))
	s.at(12, "14:08")
	if a := s.starts(petra, svc, anAlarm); a.EvacuationId != id || !a.Joined || a.EmergencyRuns {
		t.Fatalf("the emergency: %v", a)
	}
	l := s.list(lukas, svc, id)
	if p := of(l, "Emma Vogel"); p.State != open || p.Hint != "14:05" || !l.Reopened || l.Evacuation.Kind != anAlarm {
		t.Errorf("Emma after the start: %v", p)
	}
	s.at(12, "14:10")
	s.ticks(lukas, svc, id, tick(mia, there, 4*time.Minute))
	if p := of(s.list(lukas, svc, id), "Mia Roth"); p.State != open || p.Hint != "14:06" {
		t.Errorf("Mia, ticked in the drill and sent later: %v", p)
	}
	s.ticks(lukas, svc, id, tick(mia, there, 0))
	if p := of(s.list(lukas, svc, id), "Mia Roth"); p.State != there || p.Hint != "14:06" {
		t.Errorf("Mia, ticked again: %v", p)
	}
	if who := told(s.notices(), "turned"); !slices.Contains(who, "Lukas") || slices.Contains(who, "Petra") {
		t.Errorf("told: %v", who)
	}
	// The start of a device without a network arrives late: it moves the border of the emergency over no tick of the drill.
	if a, err := start(s.as(karin), svc, anAlarm, s.lernwil, 5*time.Minute+30*time.Second); err != nil || a.EvacuationId != id {
		t.Fatalf("the late start: %v, %v", a, err)
	}
	if p := of(s.list(lukas, svc, id), "Emma Vogel"); p.State != open {
		t.Errorf("Emma, ticked in the drill, after the late start: %v", p)
	}

	// Whoever was there in the drill can be back in the house, on whatever part of the list she stands: a visitor typed in, and somebody who had left.
	s.exec(`DELETE FROM evacuation_events`)
	id = s.starts(lukas, svc, aDrill).EvacuationId
	sara := tick(key(), there, 0)
	sara.FirstName, sara.LastName = "Sara", "Wenger"
	s.exec(`UPDATE evacuation_people SET standing = 'AWAY' WHERE student_id = $1::uuid`, emma)
	s.exec(`UPDATE evacuation_people SET standing = 'JUST_LEFT' WHERE student_id = $1::uuid`, mia)
	kevin := s.id("Kevin Imhof")
	s.exec(`UPDATE evacuation_people SET standing = 'AWAY' WHERE student_id = $1::uuid`, kevin)
	s.ticks(lukas, svc, id, sara, tick(emma, there, 0), tick(mia, there, 0), tick(kevin, missing, 0))
	s.at(12, "14:11")
	s.starts(petra, svc, anAlarm)
	s.all(petra, svc, id)
	l = s.list(lukas, svc, id)
	for _, name := range []string{"Sara W.", "Emma Vogel", "Mia Roth"} {
		if p := of(l, name); p == nil || p.State != open || p.Hint != "14:10" {
			t.Errorf("%s in the emergency: %v", name, p)
		}
	}
	// Somebody had said in the drill that Kevin is missing, and nobody has said anything since.
	if p := of(l, "Kevin Imhof"); p.State != open || p.Hint != "" || !p.Missed {
		t.Errorf("Kevin in the emergency: %v", p)
	}
	want(t, "the end without them", second(svc.EndEvacuation(s.as(petra), &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id, Told: "x"})), codes.Aborted, "stale")
	if err := second(svc.EndEvacuation(s.as(petra), &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id, Told: "x", MissingIds: []string{sara.PersonId, emma, mia, kevin}})); err != nil {
		t.Fatal(err)
	}
	if n := s.list(petra, svc, id).Evacuation.End.Missing; n.Children != 3 || n.Visits != 1 {
		t.Errorf("missing at the end: %v", n)
	}

	// Somebody who has ticked nobody has to start an emergency instead.
	s.exec(`DELETE FROM evacuation_events`)
	id = s.starts(lukas, svc, aDrill).EvacuationId
	want(t, "not counting", second(svc.TurnIntoEmergency(s.as(petra), &safetyv1.TurnIntoEmergencyRequest{IdempotencyKey: key(), EvacuationId: id})), codes.FailedPrecondition, "not_counting")
	s.restricted(svc)
}

// restricted: Claudia Schmid works at Lernwil, where the class of Emma is, and may not know of her: the running alarm reads the same for her with Emma on
// it and without, her ticks count, and she does not end it; at Spielhausen she does (UJ-09.E90, E92).
func (s *school) restricted(open *safety.Attendance) {
	t := s.t
	t.Helper()
	emma, ctx := s.id("Emma Vogel"), s.as(claudia)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, emma)
	svc := s.service(pool)
	read := func(id string) *safetyv1.GetEvacuationResponse {
		t.Helper()
		req := &safetyv1.GetEvacuationRequest{EvacuationId: id}
		out, err := svc.GetEvacuation(guard(ctx, methodOf+"GetEvacuation", req), req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	ends := func(id string, asked []string) error {
		req := &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id, Told: "Karin", MissingIds: asked}
		return second(svc.EndEvacuation(guard(ctx, methodOf+"EndEvacuation", req), req))
	}
	var seen []*safetyv1.GetEvacuationResponse
	for _, away := range []bool{false, true} {
		s.at(12, "14:00")
		s.exec(`DELETE FROM evacuation_events`)
		s.exec(`DELETE FROM notifications`)
		s.absent.list = nil
		if away {
			s.absent.list = []presence.Span{{StudentID: emma, Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
		}
		id := s.starts(petra, open, aDrill).EvacuationId
		if (of(s.list(petra, open, id), "Emma Vogel") == nil) != away {
			t.Fatal("Emma is on the wrong list")
		}
		req := &safetyv1.MarkEvacuationRequest{EvacuationId: id, Marks: []*safetyv1.EvacuationMark{tick(s.id("Mia Roth"), there, 0)}}
		if _, err := svc.MarkEvacuation(guard(ctx, methodOf+"MarkEvacuation", req), req); err != nil {
			t.Fatal(err)
		}
		if of(s.list(petra, open, id), "Mia Roth").State != there {
			t.Error("her tick does not count")
		}
		got := read(id)
		if !got.NoNumbers || got.AskName != "Petra Lang" || of(got, "Emma Vogel") != nil || of(got, "Mia Roth") == nil || got.MayAnswer {
			t.Errorf("what she reads: %v", got)
		}
		want(t, "she ends it", ends(id, nil), codes.FailedPrecondition, "ask_office")
		s.all(petra, open, id)
		if err := s.end(petra, open, id, ""); err != nil {
			t.Fatal(err)
		}
		if n := s.notices(); !slices.Contains(n, "Claudia: ended DRILL|14:00|12.01.2027|Lernwil ") || !slices.Contains(n, "Karin: ended DRILL|14:00|12.01.2027|Lernwil 0|0|0") {
			t.Errorf("the notices of the end: %v", n)
		}
		after := read(id)
		if after.Evacuation.End.Missing != nil {
			t.Errorf("she reads a number: %v", after.Evacuation)
		}
		for _, x := range []*safetyv1.GetEvacuationResponse{got, after} {
			x.Evacuation.Id = ""
			for _, p := range x.People {
				for _, y := range p.Ticks {
					y.Id = ""
				}
			}
			seen = append(seen, x)
		}
	}
	if !proto.Equal(seen[0], seen[2]) || !proto.Equal(seen[1], seen[3]) {
		t.Errorf("she reads otherwise while Emma is absent:\n%v\n%v", seen[0], seen[2])
	}
	a, err := start(s.as(petra), open, aDrill, s.spielhausen, 0)
	if err != nil {
		t.Fatal(err)
	}
	other := read(a.EvacuationId)
	if other.NoNumbers {
		t.Error("no numbers for Spielhausen")
	}
	asked, _ := gone(other)
	if err := ends(a.EvacuationId, asked); err != nil {
		t.Errorf("she ends the drill at Spielhausen: %v", err)
	}
	// Emma is at Spielhausen for a day, and missing: Claudia reads its numbers without her, and somebody else ends it.
	s.at(12, "14:40")
	s.exec(`DELETE FROM notifications`)
	if a, err = start(s.as(petra), open, aDrill, s.spielhausen, 0); err != nil {
		t.Fatal(err)
	}
	s.all(petra, open, a.EvacuationId)
	s.ticks(petra, open, a.EvacuationId, tick(emma, missing, 0))
	if other = read(a.EvacuationId); other.NoNumbers || strings.Contains(fmt.Sprint(other), "Emma") {
		t.Errorf("Spielhausen with Emma: %v", other)
	}
	asked, _ = gone(other)
	want(t, "she ends it without the one she cannot name", ends(a.EvacuationId, asked), codes.FailedPrecondition, "ask_office")
	s.exec(`INSERT INTO evacuation_told (event_id, user_id) SELECT $1::uuid, user_id FROM users WHERE email = $2`, a.EvacuationId, claudia)
	if err := s.end(petra, open, a.EvacuationId, "Karin"); err != nil {
		t.Fatal(err)
	}
	if n := s.notices(); !slices.Contains(n, "Karin: ended DRILL|14:40|12.01.2027|Spielhausen 1|0|0") || !slices.Contains(n, "Claudia: ended DRILL|14:40|12.01.2027|Spielhausen 0|0|0") {
		t.Errorf("the notices with Emma missing: %v", n)
	}
	if e := read(a.EvacuationId).Evacuation; e.End.Missing.Children != 0 || e.Unanswered != 0 {
		t.Errorf("the end as Claudia reads it: %v", e)
	}
	lists := &safetyv1.GetEvacuationListsRequest{SiteId: s.lernwil}
	kept, err := svc.GetEvacuationLists(guard(ctx, methodOf+"GetEvacuationLists", lists), lists)
	if err != nil || !kept.NoNumbers || kept.AskName == "" || strings.Contains(fmt.Sprint(kept), "Emma") {
		t.Errorf("what her device keeps: %v, %v", kept.GetNoNumbers(), err)
	}
}

// The same ticks in another order, twice and from two devices give the same state; how long ago counts, never a clock of the device; families and the
// other staff do nothing here (UJ-09.E84).
// @UJ-09.E84
func TestEvacuation_everyOrder(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	who := []string{s.id("Emma Vogel"), s.id("Mia Roth"), s.id("Kevin Imhof")}
	r := rand.New(rand.NewPCG(3, 4))
	var first map[string]string
	var id string
	for round := range 6 {
		s.exec(`DELETE FROM evacuation_events`)
		s.at(12, "14:00")
		id = s.starts(claudia, svc, aDrill).EvacuationId
		s.at(12, "14:10")
		m := []*safetyv1.EvacuationMark{tick(who[0], there, 9*time.Minute), tick(who[1], there, 8*time.Minute), tick(who[2], there, 8*time.Minute)}
		m = append(m, tick(who[1], open, 7*time.Minute, m[1].Id), tick(who[0], there, 6*time.Minute), tick(who[2], notHere, 5*time.Minute, m[2].Id), tick(who[0], open, 4*time.Minute, m[0].Id))
		if round == 0 {
			s.ticks(petra, svc, id, m...)
		} else {
			r.Shuffle(len(m), func(i, j int) { m[i], m[j] = m[j], m[i] })
			for _, x := range m {
				s.ticks([]string{petra, lukas}[r.IntN(2)], svc, id, x)
			}
			if late := s.ticks(petra, svc, id, m...); len(late) != 0 {
				t.Errorf("sent twice: %v", late)
			}
		}
		got := map[string]string{}
		for _, p := range s.list(claudia, svc, id).People {
			got[p.FullName] = fmt.Sprint(p.State, len(p.Ticks))
		}
		if first == nil {
			first = got
			if got["Emma Vogel"] != fmt.Sprint(there, 2) || got["Mia Roth"] != fmt.Sprint(open, 1) || got["Kevin Imhof"] != fmt.Sprint(notHere, 1) {
				t.Fatalf("the state: %v", got)
			}
		} else if !maps.Equal(first, got) {
			t.Errorf("another order gives %v, not %v", got, first)
		}
		if at := s.text(`SELECT to_char(last_sign_at AT TIME ZONE 'Europe/Zurich', 'HH24:MI') FROM evacuation_events`); at != "14:06" {
			t.Errorf("the last sign: %s", at)
		}
	}
	admin := s.as(karin)
	bad := func(m *safetyv1.EvacuationMark) error {
		return second(svc.MarkEvacuation(admin, &safetyv1.MarkEvacuationRequest{EvacuationId: id, Marks: []*safetyv1.EvacuationMark{m}}))
	}
	for name, m := range map[string]*safetyv1.EvacuationMark{
		"mark_id": {Id: "x", PersonId: who[0], State: there}, "person_id": {Id: key(), PersonId: key(), State: there}, "state": {Id: key(), PersonId: who[0]},
		"replaces": {Id: key(), PersonId: who[0], State: there, Replaces: []string{"x"}}, "ago_ms": {Id: key(), PersonId: who[0], State: there, AgoMs: -1},
		"name": {Id: key(), PersonId: key(), State: there, FirstName: strings.Repeat("x", 61)},
	} {
		want(t, name, bad(m), codes.InvalidArgument, name)
	}
	want(t, "no person", bad(&safetyv1.EvacuationMark{Id: key(), PersonId: "x", State: there}), codes.InvalidArgument, "person_id")
	want(t, "no ticks", second(svc.MarkEvacuation(admin, &safetyv1.MarkEvacuationRequest{EvacuationId: id})), codes.InvalidArgument, "marks")
	want(t, "another alarm", second(svc.MarkEvacuation(admin, &safetyv1.MarkEvacuationRequest{EvacuationId: key(), Marks: []*safetyv1.EvacuationMark{tick(who[0], there, 0)}})), codes.NotFound, "evacuation")
	want(t, "no alarm", second(svc.GetEvacuation(admin, &safetyv1.GetEvacuationRequest{EvacuationId: "x"})), codes.NotFound, "evacuation")
	for field, req := range map[string]*safetyv1.StartEvacuationRequest{
		"idempotency_key": {Kind: aDrill, SiteId: s.lernwil}, "kind": {IdempotencyKey: key(), SiteId: s.lernwil}, "site_id": {IdempotencyKey: key(), Kind: aDrill},
		"ago_ms": {IdempotencyKey: key(), Kind: aDrill, SiteId: s.lernwil, AgoMs: 8 * 24 * 60 * 60 * 1000},
	} {
		want(t, field, second(svc.StartEvacuation(admin, req)), codes.InvalidArgument, field)
	}
	want(t, "another site", second(start(admin, svc, aDrill, key(), 0)), codes.InvalidArgument, "site_id")
	want(t, "ago_ms", second(svc.TurnIntoEmergency(admin, &safetyv1.TurnIntoEmergencyRequest{IdempotencyKey: key(), EvacuationId: id, AgoMs: -1})), codes.InvalidArgument, "ago_ms")
	want(t, "before nothing", second(svc.ListEvacuations(admin, &safetyv1.ListEvacuationsRequest{BeforeId: "x"})), codes.InvalidArgument, "before_id")
	want(t, "the lists of no site", second(svc.GetEvacuationLists(admin, &safetyv1.GetEvacuationListsRequest{SiteId: key()})), codes.InvalidArgument, "site_id")

	calls := map[string]func(ctx context.Context) error{
		"start": func(ctx context.Context) error { return second(start(ctx, svc, anAlarm, s.lernwil, 0)) },
		"tick": func(ctx context.Context) error {
			return second(svc.MarkEvacuation(ctx, &safetyv1.MarkEvacuationRequest{EvacuationId: id, Marks: []*safetyv1.EvacuationMark{tick(who[0], there, 0)}}))
		},
		"end": func(ctx context.Context) error {
			return second(svc.EndEvacuation(ctx, &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id}))
		},
		"turn": func(ctx context.Context) error {
			return second(svc.TurnIntoEmergency(ctx, &safetyv1.TurnIntoEmergencyRequest{IdempotencyKey: key(), EvacuationId: id}))
		},
		"answer": func(ctx context.Context) error {
			return second(svc.AnswerOpenPerson(ctx, &safetyv1.AnswerOpenPersonRequest{IdempotencyKey: key(), EvacuationId: id, PersonId: who[0], Answer: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_FOUND}))
		},
		"read": func(ctx context.Context) error {
			return second(svc.GetEvacuation(ctx, &safetyv1.GetEvacuationRequest{EvacuationId: id}))
		},
		"lists": func(ctx context.Context) error {
			return second(svc.GetEvacuationLists(ctx, &safetyv1.GetEvacuationListsRequest{}))
		},
		"runs": func(ctx context.Context) error {
			return second(svc.ListRunningEvacuations(ctx, &safetyv1.ListRunningEvacuationsRequest{}))
		},
		"log": func(ctx context.Context) error {
			return second(svc.GetEvacuationLog(ctx, &safetyv1.GetEvacuationLogRequest{EvacuationId: id}))
		},
		"past": func(ctx context.Context) error {
			return second(svc.ListEvacuations(ctx, &safetyv1.ListEvacuationsRequest{}))
		},
	}
	for _, address := range []string{"mirjam@example.ch", "elena.rossi@example.ch", "beat.frei@example.ch", "thomas.graf@example.ch", "nora@example.ch"} {
		if s.text(`SELECT count(*)::text FROM users WHERE email = $1`, address) == "0" {
			continue
		}
		for name, call := range calls {
			want(t, address+" "+name, call(s.as(address)), codes.PermissionDenied, "evacuation")
		}
	}
	for name, call := range calls {
		if name == "log" || name == "past" {
			want(t, "a teacher reads the "+name, call(s.as(lukas)), codes.PermissionDenied, "evacuation")
		}
		if err := call(context.Background()); status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s of nobody: %v", name, err)
		}
	}
}

// Around noon a start joins the count that runs; after it a new list has whoever has just left and who comes soon in groups of their own, who are asked about at
// the end, and whoever was reported absent for the morning has that beside her name (UJ-09.S92, E88).
func TestEvacuation_aroundNoon(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	laura, dario := s.id("Laura Dubach"), s.id("Dario Zaugg")
	s.absent.list = []presence.Span{{StudentID: laura, Day: tuesday, Halves: presence.Halves{Morning: true}, Why: presence.Absent}}
	s.exec(`UPDATE school_settings SET midday_from = '11:45', midday_until = '13:30'`)
	s.at(12, "11:30")
	id := s.starts(claudia, svc, aDrill).EvacuationId
	if of(s.list(claudia, svc, id), "Laura Dubach").GetGroup() == safetyv1.EvacuationGroup_EVACUATION_GROUP_EXPECTED {
		t.Error("Laura is expected in the morning")
	}
	s.at(12, "11:50")
	if a := s.starts(petra, svc, aDrill); a.EvacuationId != id {
		t.Error("the count began anew at noon")
	}
	s.at(12, "11:58")
	if err := s.end(petra, svc, id, "niemand"); err != nil {
		t.Fatal(err)
	}
	s.at(12, "12:05")
	id = s.starts(claudia, svc, aDrill).EvacuationId
	l := s.list(claudia, svc, id)
	if p := of(l, "Laura Dubach"); p == nil || p.Group != safetyv1.EvacuationGroup_EVACUATION_GROUP_EXPECTED || p.Note != safetyv1.AttendanceNote_ATTENDANCE_NOTE_MISSED_MORNING {
		t.Errorf("Laura at midday: %v", p)
	}
	s.at(12, "12:20")
	s.absent.list = append(s.absent.list, presence.Span{StudentID: dario, Day: tuesday, Halves: presence.Whole, Why: presence.Absent})
	if p := of(s.list(claudia, svc, id), "Dario Zaugg"); p == nil || !p.Reported {
		t.Errorf("Dario was reported absent since: %v", p)
	}
	if err := s.end(petra, svc, id, "niemand"); err != nil {
		t.Fatal(err)
	}
	// After the end of the school day everybody was there just now, nobody is expected, and nobody ever reads that all are there.
	s.absent.list = nil
	s.at(12, "17:10")
	id = s.starts(claudia, svc, aDrill).EvacuationId
	l = s.list(claudia, svc, id)
	m, asked := gone(l)
	if !l.Unknown || !l.School || l.DayUntil != "16:00" || len(m) != 0 || len(asked) == 0 {
		t.Errorf("after school: %d missing, %d without an answer, %t", len(m), len(asked), l.Unknown)
	}
	emma := s.id("Emma Vogel")
	s.ticks(claudia, svc, id, tick(emma, missing, 0))
	if m, _ := gone(s.list(claudia, svc, id)); !slices.Equal(m, []string{emma}) {
		t.Errorf("Emma is missed: %v", m)
	}
	s.ticks(claudia, svc, id, tick(emma, there, 0, of(s.list(claudia, svc, id), "Emma Vogel").Ticks[0].Id))
	if err := s.end(claudia, svc, id, ""); err != nil {
		t.Fatal(err)
	}
	if n := told(s.notices(), "ended DRILL|17:10|12.01.2027|Lernwil ?"); len(n) == 0 {
		t.Errorf("the end after school: %v", s.notices())
	}
	log, err := svc.GetEvacuationLog(s.as(karin), &safetyv1.GetEvacuationLogRequest{EvacuationId: id})
	if err != nil || len(log.Asked) != len(asked)-1 || log.Asked[0].Answer != safetyv1.EvacuationAnswer_EVACUATION_ANSWER_HOME {
		t.Errorf("whoever had gone home: %v, %v", log.GetAsked(), err)
	}
	// On a Saturday nobody is expected; whoever is there is added by hand.
	s.at(16, "10:00")
	id = s.starts(claudia, svc, aDrill).EvacuationId
	s.ticks(claudia, svc, id, tick(emma, there, 0))
	if l = s.list(claudia, svc, id); l.School || !l.Unknown || len(l.People) != 1 {
		t.Errorf("on a Saturday: %v", l)
	}
}

// Nobody ends a drill: every half hour whoever started it and the school admins hear so, it takes no tick any more, and the next start closes it; the
// school admin says what was with each who is open. A start that was tapped in its time belongs to it, and alarms nobody (UJ-09.E87).
func TestEvacuation_nobodyEnds(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	id := s.starts(claudia, svc, aDrill).EvacuationId
	s.at(12, "14:10")
	s.all(petra, svc, id, "Julia Widmer", "Kevin Imhof")
	job := jobs.Job{Kind: safety.JobQuiet, Payload: []byte(id)}
	due := func() string {
		return s.text(`SELECT to_char(max(run_at) AT TIME ZONE 'Europe/Zurich', 'HH24:MI') FROM background_jobs WHERE kind = $1`, safety.JobQuiet)
	}
	run := func(at string) {
		t.Helper()
		s.at(12, at)
		if err := svc.Quiet(context.Background(), job); err != nil {
			t.Fatal(err)
		}
	}
	if due() != "14:30" {
		t.Errorf("the first look: %s", due())
	}
	run("14:30")
	if n := told(s.notices(), "open"); len(n) != 0 || due() != "14:40" {
		t.Errorf("at half past two: %v, next %s", n, due())
	}
	run("14:40")
	if n := told(s.notices(), "open DRILL|14:00"); !slices.Equal(n, []string{"Claudia", "Karin"}) || due() != "15:10" {
		t.Errorf("at 14:40: %v, next %s", n, due())
	}
	s.at(12, "14:45")
	if late := s.ticks(claudia, svc, id, tick(s.id("Julia Widmer"), there, 0), tick(s.id("Kevin Imhof"), notHere, 0)); len(late) != 2 {
		t.Errorf("ticks after half an hour: %v", late)
	}
	l := s.list(claudia, svc, id)
	if !l.Evacuation.Quiet || l.Evacuation.LastSign != "14:10" || of(l, "Julia Widmer").State != open {
		t.Errorf("the quiet alarm: %v", l.Evacuation)
	}
	want(t, "an emergency on a quiet list", second(svc.TurnIntoEmergency(s.as(petra), &safetyv1.TurnIntoEmergencyRequest{IdempotencyKey: key(), EvacuationId: id})), codes.FailedPrecondition, "quiet")
	run("15:12")
	if n := told(s.notices(), "open DRILL|14:00"); len(n) != 4 || due() != "15:40" {
		t.Errorf("at 15:12: %v, next %s", n, due())
	}

	s.at(13, "09:00")
	s.exec(`DELETE FROM notifications`)
	next := s.starts(petra, svc, anAlarm)
	if next.Joined || next.EvacuationId == id {
		t.Fatalf("the old list goes on: %v", next)
	}
	if n := told(s.notices(), "not_ended DRILL|14:00|12.01.2027|Lernwil 2|0|0"); !slices.Equal(n, []string{"Karin"}) {
		t.Errorf("told that nobody ended it: %v", s.notices())
	}
	for _, p := range s.list(petra, svc, next.EvacuationId).People {
		if p.State != open || p.Hint != "" {
			t.Errorf("%s is ticked on the new list", p.Name)
		}
	}
	runs, err := svc.ListRunningEvacuations(s.as(karin), &safetyv1.ListRunningEvacuationsRequest{})
	if err != nil || len(runs.Open) != 1 || runs.Open[0].Unanswered != 2 || !runs.Open[0].End.NotEnded {
		t.Errorf("what is open: %v, %v", runs, err)
	}
	want(t, "a teacher answers", s.found(petra, svc, id, s.id("Julia Widmer")), codes.PermissionDenied, "answer")
	want(t, "of a running one", s.found(karin, svc, next.EvacuationId, s.id("Mia Roth")), codes.FailedPrecondition, "running")
	for _, name := range []string{"Julia Widmer", "Kevin Imhof"} {
		if err := s.found(karin, svc, id, s.id(name)); err != nil {
			t.Fatal(err)
		}
	}
	if runs, _ := svc.ListRunningEvacuations(s.as(karin), &safetyv1.ListRunningEvacuationsRequest{}); len(runs.Open) != 0 {
		t.Errorf("answered, and still open: %v", runs.Open)
	}
	// Lukas had tapped on Tuesday at 14:20 without a network.
	s.exec(`DELETE FROM notifications`)
	late, err := start(s.as(lukas), svc, anAlarm, s.lernwil, 18*time.Hour+40*time.Minute)
	if err != nil || late.EvacuationId != id || !late.Joined || len(s.notices()) != 0 {
		t.Errorf("the late start: %v, %v, %v", late, err, s.notices())
	}
	// One tapped at a time without any alarm is written down without a word to the others, and leaves the running one alone.
	old, err := start(s.as(lukas), svc, aDrill, s.lernwil, 22*time.Hour)
	if err != nil || old.EvacuationId == id || old.EvacuationId == next.EvacuationId || len(told(s.notices(), "started")) != 0 || s.list(petra, svc, next.EvacuationId).Evacuation.End != nil {
		t.Errorf("an old start: %v, %v, %v", old, err, s.notices())
	}
	if err := svc.Quiet(context.Background(), job); err != nil || due() != "09:30" {
		t.Errorf("the job of an alarm that is over: %v, %s", err, due())
	}
	if err := svc.Quiet(context.Background(), jobs.Job{Payload: []byte(key())}); err != nil {
		t.Errorf("the job of no alarm: %v", err)
	}
}

// A device without a network starts first and arrives second: one alarm, from the earlier start on, with the ticks of both (UJ-09.E83).
func TestEvacuation_startedWithoutANetwork(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	s.at(12, "14:05")
	id := s.starts(petra, svc, anAlarm).EvacuationId
	s.at(12, "14:08")
	req := &safetyv1.StartEvacuationRequest{IdempotencyKey: key(), Kind: aDrill, SiteId: s.lernwil, AgoMs: (6 * time.Minute).Milliseconds()}
	a, err := svc.StartEvacuation(s.as(lukas), req)
	if err != nil || a.EvacuationId != id {
		t.Fatalf("the start of 14:02: %v, %v", a, err)
	}
	// The ticks name the start that the device knows, and this one was tapped before the other start.
	s.ticks(lukas, svc, req.IdempotencyKey, tick(s.id("Emma Vogel"), there, 5*time.Minute))
	l := s.list(petra, svc, id)
	if p := of(l, "Emma Vogel"); p.State != there || p.Ticks[0].Clock != "14:03" || l.Evacuation.Since != "14:02" || l.Evacuation.StartedBy != "Lukas Meier" {
		t.Errorf("Emma: %v, the alarm %v", p, l.Evacuation)
	}
	// An emergency of a few minutes ago is never lost in a drill that has ended meanwhile.
	s.exec(`DELETE FROM evacuation_events`)
	id = s.starts(petra, svc, aDrill).EvacuationId
	s.at(12, "14:12")
	if err := s.end(petra, svc, id, "niemand"); err != nil {
		t.Fatal(err)
	}
	s.exec(`DELETE FROM notifications`)
	a, err = start(s.as(lukas), svc, anAlarm, s.lernwil, 2*time.Minute)
	if err != nil || a.EvacuationId == id || len(told(s.notices(), "started EMERGENCY|14:10")) == 0 {
		t.Errorf("the emergency after the drill: %v, %v", a, err)
	}
	// The lists a device keeps: one for every moment until the evening, and everybody of the school.
	kept, err := svc.GetEvacuationLists(s.as(claudia), &safetyv1.GetEvacuationListsRequest{})
	if err != nil || kept.Site.GetName() != "Lernwil" || kept.Moments[0].From != "14:12" || kept.Moments[0].Unknown || !kept.Moments[len(kept.Moments)-1].Unknown || kept.Me != "Claudia Schmid" ||
		kept.LeftSeconds != 9*3600+48*60 {
		t.Fatalf("the lists: %v, %v", kept, err)
	}
	all := map[string]bool{}
	for _, p := range kept.People {
		all[p.FullName] = true
	}
	if !all["Leo Keller"] || !all["Beat Zimmermann"] || !all["Emma Vogel"] {
		t.Errorf("everybody: %v", slices.Sorted(maps.Keys(all)))
	}
	for _, seat := range kept.Moments[0].Seats {
		if kept.People[seat.Person].FullName == "Leo Keller" {
			t.Error("Leo is expected at Lernwil")
		}
	}
}

// A school without sites has one assembly point.
func TestEvacuation_withoutSites(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	s.exec(`DELETE FROM staff_members`)
	s.exec(`UPDATE classes SET site_id = NULL`)
	s.exec(`DELETE FROM sites`)
	svc := s.service(s.pool)
	a, err := start(s.as(claudia), svc, aDrill, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if l := s.list(claudia, svc, a.EvacuationId); l.Evacuation.Site != nil || of(l, "Leo Keller") == nil || of(l, "Emma Vogel") == nil {
		t.Errorf("the alarm of a school without sites: %v", l.Evacuation)
	}
	if b, err := start(s.as(petra), svc, aDrill, "", 0); err != nil || b.EvacuationId != a.EvacuationId {
		t.Errorf("a second start: %v, %v", b, err)
	}
}

func TestEvacuation_aLostDatabase(t *testing.T) {
	t.Parallel()
	s := newSchool(t)
	svc := s.service(s.pool)
	id := s.starts(petra, svc, anAlarm).EvacuationId
	leo, emma, admin := s.id("Leo Keller"), s.id("Emma Vogel"), s.as(karin)
	pool, cut := testfx.Faulty(t, s.pool)
	broken := s.service(pool)
	state := `SELECT concat_ws('|', (SELECT count(*) FROM evacuation_events), (SELECT count(*) FROM evacuation_marks), (SELECT count(*) FROM evacuation_people), (SELECT count(*) FROM evacuation_starts),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM background_jobs), (SELECT string_agg(row_version || kind || coalesce(ended_at::text, ''), ',') FROM evacuation_events))`
	loses := func(what string, do func() error) {
		t.Helper()
		cut.EveryStatement(t, s.pool, what, state, do)
	}
	loses("reading", func() error {
		return second(broken.GetEvacuation(admin, &safetyv1.GetEvacuationRequest{EvacuationId: id}))
	})
	loses("what runs", func() error {
		return second(broken.ListRunningEvacuations(admin, &safetyv1.ListRunningEvacuationsRequest{}))
	})
	loses("the lists", func() error { return second(broken.GetEvacuationLists(admin, &safetyv1.GetEvacuationListsRequest{})) })
	loses("the log", func() error {
		return second(broken.GetEvacuationLog(admin, &safetyv1.GetEvacuationLogRequest{EvacuationId: id}))
	})
	loses("the alarms", func() error { return second(broken.ListEvacuations(admin, &safetyv1.ListEvacuationsRequest{})) })
	loses("a tick", func() error {
		return second(broken.MarkEvacuation(admin, &safetyv1.MarkEvacuationRequest{EvacuationId: id, Marks: []*safetyv1.EvacuationMark{tick(leo, there, 0)}}))
	})
	loses("a start that joins", func() error { return second(start(admin, broken, anAlarm, s.lernwil, 0)) })
	s.exec(`UPDATE evacuation_events SET kind = 'DRILL'`)
	loses("a turn", func() error {
		return second(broken.TurnIntoEmergency(admin, &safetyv1.TurnIntoEmergencyRequest{IdempotencyKey: key(), EvacuationId: id}))
	})
	s.clock.Set(s.clock.Now().Add(31 * time.Minute))
	loses("the reminder", func() error {
		if err := broken.Quiet(context.Background(), jobs.Job{Payload: []byte(id)}); err != nil {
			return status.Error(codes.Internal, jobs.Class(err))
		}
		return nil
	})
	loses("a start that closes the old one", func() error { return second(start(admin, broken, anAlarm, s.lernwil, 0)) })
	loses("an answer", func() error {
		return second(broken.AnswerOpenPerson(admin, &safetyv1.AnswerOpenPersonRequest{IdempotencyKey: key(), EvacuationId: id, PersonId: emma, Answer: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_FOUND}))
	})
	id = s.text(`SELECT event_id::text FROM evacuation_events WHERE ended_at IS NULL`)
	s.all(karin, svc, id, "Emma Vogel")
	m, u := gone(s.list(karin, svc, id))
	loses("the end", func() error {
		return second(broken.EndEvacuation(admin, &safetyv1.EndEvacuationRequest{IdempotencyKey: key(), EvacuationId: id, Told: "x", MissingIds: m, UnsettledIds: u}))
	})
}
