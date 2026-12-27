package comm_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The questions of a list of children to the parents (slice 9B.22; REQ-CUST-GOV-094): UJ-17.E213 to E215. Lukas is the teacher of the 3./4. Klasse with Leo and Mael.

const thirdFourth = "3./4. Klasse"

func text(v string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Text{Text: v}}
}

// fest is a list with a question to each family and one about each child, narrowed to a class ("" for the whole school).
func (s *site) fest(owner, class string) *corev1.ChildListSummary {
	s.t.Helper()
	d := &corev1.ChildListDefinition{Title: "Schulfest", Note: "Wir feiern am 3. Oktober.", Shows: corev1.ChildListShows_CHILD_LIST_SHOWS_BOTH, GroupKey: "core.class",
		Fields: []*corev1.ChildListOwnField{
			{Id: key(), Name: "Anzahl Personen", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER, PerFamily: true},
			{Id: key(), Name: "Macht beim Theater mit", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO}}}
	for _, f := range d.Fields {
		d.Columns = append(d.Columns, &corev1.ChildListColumn{Key: "own." + f.Id})
	}
	if class != "" {
		d.Columns = append(d.Columns, &corev1.ChildListColumn{Key: "core.class", Filter: []string{"=" + class}})
	}
	saved, err := s.lists.SaveChildList(s.as(owner), &corev1.SaveChildListRequest{IdempotencyKey: key(), Definition: d})
	if err != nil {
		s.t.Fatal(err)
	}
	return s.list(owner, saved.ListId)
}

// list is a list as the person has it, nil for none.
func (s *site) list(email, id string) *corev1.ChildListSummary {
	s.t.Helper()
	all, err := s.lists.ListChildLists(s.as(email), &corev1.ListChildListsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, l := range all.Lists {
		if l.Id == id {
			return l
		}
	}
	return nil
}

func (s *site) ask(email, list string, until *commonv1.LocalDate) (*commv1.ListRequest, error) {
	out, err := s.asks.SendListRequest(s.as(email), &commv1.SendListRequestRequest{OpeningId: key(), IdempotencyKey: key(), ListId: list, AnswerUntil: until, HintDays: 3})
	return out.GetRequest(), err
}

func (s *site) mustAsk(email, list string, until *commonv1.LocalDate) *commv1.ListRequest {
	s.t.Helper()
	x, err := s.ask(email, list, until)
	if err != nil {
		s.t.Fatal(err)
	}
	return x
}

func (s *site) request(email, list string) *commv1.ListRequest {
	s.t.Helper()
	out, err := s.asks.GetListRequest(s.as(email), &commv1.GetListRequestRequest{OpeningId: key(), ListId: list})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.Request
}

// asked are the questions to a guardian as "name child value", "?" for one without an answer.
func (s *site) askedOn(email, id string) (*commv1.GetListQuestionsResponse, string) {
	s.t.Helper()
	out, err := s.asks.GetListQuestions(s.as(email), &commv1.GetListQuestionsRequest{AnnouncementId: id})
	if err != nil {
		s.t.Fatal(err)
	}
	var rows []string
	for _, q := range out.Questions {
		row := strings.TrimSpace(q.Name + " " + q.ChildName)
		switch v := q.Value.GetValue().(type) {
		case *corev1.ChildValue_Text:
			row += ": " + v.Text
		case *corev1.ChildValue_YesNo:
			row += fmt.Sprintf(": %t", v.YesNo)
		default:
			if row += ": –"; !q.Answered {
				row = strings.TrimSuffix(row, "–") + "?"
			}
		}
		rows = append(rows, row)
	}
	return out, strings.Join(rows, " | ")
}

// answers all questions of a guardian: her family comes with so many, and every child plays or not.
func (s *site) answerList(email, id, persons string, plays bool) error {
	s.t.Helper()
	q, _ := s.askedOn(email, id)
	req := &commv1.AnswerListQuestionsRequest{IdempotencyKey: key(), AnnouncementId: id}
	for _, x := range q.Questions {
		v := text(persons)
		if x.Kind == corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO {
			v = &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: plays}}
		}
		req.Answers = append(req.Answers, &commv1.ListAnswer{FieldId: x.FieldId, UnitId: x.UnitId, Value: v})
	}
	_, err := s.asks.AnswerListQuestions(s.as(email), req)
	return err
}

func (s *site) mustAnswerList(email, id, persons string, plays bool) {
	s.t.Helper()
	if err := s.answerList(email, id, persons, plays); err != nil {
		s.t.Fatal(err)
	}
}

// together gives the guardians one household.
func (s *site) together(emails ...string) {
	s.t.Helper()
	home := get[string](s, `INSERT INTO households (street, postal_code, town, country_code) VALUES ('Dorfweg', '3000', 'Hofmatt', 'CH') RETURNING household_id::text`)
	for _, e := range emails {
		s.exec(`UPDATE guardians SET household_id = $2::uuid WHERE user_id = $1::uuid`, s.user(e), home)
	}
}

// wantHeard is wantTold once the sending has run, which is a job.
func (s *site) wantHeard(email string, want ...string) {
	s.t.Helper()
	s.run()
	s.wantTold(email, want...)
}

type sentPieces[T any] struct {
	grpc.ServerStream
	ctx context.Context
	got []*T
}

func (p *sentPieces[T]) Context() context.Context { return p.ctx }
func (p *sentPieces[T]) Send(m *T) error          { p.got = append(p.got, m); return nil }

func (s *site) table(email, list string) *corev1.ChildListTable {
	s.t.Helper()
	return s.pieces(email, list)[0].Table
}

// cell is the first column of a child in the list.
func (s *site) cell(email, list, student string) string {
	s.t.Helper()
	for _, p := range s.pieces(email, list) {
		for _, r := range p.Rows {
			if r.StudentId == student {
				return r.Cells[0].Text
			}
		}
	}
	s.t.Fatal("the child is not in the list")
	return ""
}

func (s *site) pieces(email, list string) []*corev1.ReadChildListResponse {
	s.t.Helper()
	out := &sentPieces[corev1.ReadChildListResponse]{ctx: s.as(email)}
	if err := s.lists.ReadChildList(&corev1.ReadChildListRequest{ListId: list, OpeningId: key()}, out); err != nil {
		s.t.Fatal(err)
	}
	return out.got
}

// UJ-17.E213: one answer for a household, one for each of two, and a family in several groups.
//
// @UJ-17.E213
func TestListQuestions_families(t *testing.T) {
	t.Run("households", householdsAnswer)
	t.Run("both parents at once", bothParentsAtOnce)
	t.Run("in two groups", familyInTwoGroups)
	t.Run("an answer that does not open", brokenAnswerStays)
}

// UJ-17.E214: the last day, who still enters an answer after it, and the hint to the owner.
//
// @UJ-17.E214
func TestListRequest_lastDay(t *testing.T) {
	t.Run("the last day", lastDay)
	t.Run("the hint", hintToTheOwner)
	t.Run("the hint about children a health field chose", hintWithoutNumber)
	t.Run("a list deleted after the last day", oldListGoesQuietly)
	t.Run("the owner keeps it", ownerKeepsTheRequest)
}

// UJ-17.E215: who asks, who is asked, and a child who joins the list later.
//
// @UJ-17.E215
func TestListRequest_rights(t *testing.T) {
	t.Run("who asks whom", whoAsksWhom)
	t.Run("who is not asked", whoIsNotAsked)
	t.Run("a child who comes later", remindExtendAndRemove)
	t.Run("the names of the children", namesAsOnTheList)
	t.Run("who was asked stays hidden", whoWasAskedStaysHidden)
	t.Run("no other call knows the questions", questionsAreClosed)
	t.Run("asked by a filter that is gone", formerFilterIsLogged)
	t.Run("the household of her own", ownHousehold)
	t.Run("the family of her own child", ownChildInTheNumbers)
	t.Run("the opening is logged", openingIsLogged)
}

// Who may ask whom: a teacher the parents of her own class, the office everybody, and nobody else.
func whoAsksWhom(t *testing.T) {
	s := newSite(t)
	school := s.fest(lukas, "")
	if x := s.request(lukas, school.Id); !x.MaySend || !x.Foreign || x.Families == 0 {
		t.Errorf("the whole school for a teacher: %v", x)
	}
	_, err := s.ask(claudia, s.fest(claudia, "").Id, day(2026, 9, 30))
	s.want("the care staff ask", err, codes.PermissionDenied, "list")
	_, err = s.ask(lukas, school.Id, day(2026, 9, 30))
	s.want("a teacher asks the whole school", err, codes.PermissionDenied, "audience")
	own := s.fest(lukas, thirdFourth)
	before := s.request(lukas, own.Id)
	x := s.mustAsk(lukas, own.Id, day(2026, 9, 30))
	if before.Families == 0 || x.Families != before.Families || x.Missing != x.Families || x.Foreign {
		t.Errorf("before %v, after %v", before, x)
	}
	_, err = s.ask(lukas, own.Id, day(2026, 9, 30))
	s.want("the same list again", err, codes.FailedPrecondition, "asked")
	// The office asks the parents of all children, and it has the list of the teacher now.
	all := s.fest(andrea, "")
	if x := s.mustAsk(andrea, all.Id, day(2026, 9, 30)); x.Families <= before.Families {
		t.Errorf("the whole school: %v", x)
	}
	if l := s.list(andrea, own.Id); l == nil || l.MayChange || l.OwnerName != "Lukas Meier" {
		t.Errorf("the office has the list: %v", l)
	}
	if s.list(hofer, own.Id) != nil {
		t.Error("another teacher has it too")
	}
	_, err = s.asks.GetListRequest(s.as(hofer), &commv1.GetListRequestRequest{OpeningId: key(), ListId: own.Id})
	s.want("another teacher", err, codes.NotFound, "list")
	// Whom he shares it with fills it in and prints it, and asks nobody.
	if _, err := s.lists.ShareChildList(s.as(lukas), &corev1.ShareChildListRequest{IdempotencyKey: key(), ListId: own.Id, UserIds: []string{s.user(hofer)}}); err != nil {
		t.Fatal(err)
	}
	if x := s.request(hofer, own.Id); x.MaySend || x.AnnouncementId == "" {
		t.Errorf("shared: %v", x)
	}
	_, err = s.asks.ExtendListRequest(s.as(hofer), &commv1.ExtendListRequestRequest{OpeningId: key(), IdempotencyKey: key(), ListId: own.Id})
	s.want("she asks more families", err, codes.PermissionDenied, "list")
	_, err = s.asks.ChangeListRequest(s.as(hofer), &commv1.ChangeListRequestRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId, Version: x.Version, AnswerUntil: day(2026, 10, 2)})
	if err == nil {
		t.Error("she moved the last day")
	}
	for what, req := range map[string]*commv1.SendListRequestRequest{
		"answer_until": {AnswerUntil: day(2026, 9, 20)},
		"hint_days":    {AnswerUntil: day(2026, 9, 30), HintDays: 31},
	} {
		req.OpeningId, req.IdempotencyKey, req.ListId = key(), key(), s.fest(lukas, thirdFourth).Id
		_, err := s.asks.SendListRequest(s.as(lukas), req)
		s.want(what, err, codes.InvalidArgument, what)
	}
}

// A household answers once and both parents see it; separated parents answer each for theirs; a child has one answer for all of them. Nobody reads another's.
func householdsAnswer(t *testing.T) {
	s := newSite(t)
	list := s.fest(lukas, thirdFourth)
	s.apart()
	id := s.mustAsk(lukas, list.Id, day(2026, 9, 30)).AnnouncementId
	if _, got := s.askedOn(sandra, id); got != "Anzahl Personen: ? | Macht beim Theater mit Mael: ?" {
		t.Errorf("Sandra is asked: %s", got)
	}
	s.mustAnswerList(sandra, id, "3", true)
	if _, got := s.askedOn(reto, id); got != "Anzahl Personen: ? | Macht beim Theater mit Mael: true" {
		t.Errorf("apart, Reto reads: %s", got)
	}
	s.mustAnswerList(reto, id, "2", false)
	if _, got := s.askedOn(sandra, id); got != "Anzahl Personen: 3 | Macht beim Theater mit Mael: false" {
		t.Errorf("Sandra reads: %s", got)
	}
	if got := s.cell(lukas, list.Id, s.student("Mael", "Wyss")); got != "Reto Wyss: 2\nSandra Wyss: 3" {
		t.Errorf("two households in the list: %q", got)
	}
	n := s.table(lukas, list.Id).Total.Numbers[0]
	if n.Sum != "5" {
		t.Errorf("both households count: %v", n)
	}
	s.together(sandra, reto)
	s.mustAnswerList(sandra, id, "4", true)
	if _, got := s.askedOn(reto, id); got != "Anzahl Personen: 4 | Macht beim Theater mit Mael: true" {
		t.Errorf("together, Reto reads: %s", got)
	}
	if got := s.cell(lukas, list.Id, s.student("Mael", "Wyss")); got != "4" {
		t.Errorf("one household in the list: %q", got)
	}
}

// A family with children in two groups counts in both and once in total, with the hint.
func familyInTwoGroups(t *testing.T) {
	s := newSite(t)
	list := s.fest(andrea, "")
	id := s.mustAsk(andrea, list.Id, day(2026, 9, 30)).AnnouncementId
	s.mustAnswerList(mirjam, id, "4", true) // Leo and Norah
	got := s.table(andrea, list.Id)
	var in []string
	for _, g := range got.Groups {
		if g.Numbers[0].Sum == "4" {
			in = append(in, g.Name)
		}
	}
	if !slices.Equal(in, []string{thirdFourth, "OS 7/8"}) || got.Total.Numbers[0].Sum != "4" || !got.FamiliesOverlap {
		t.Errorf("in %v, in total %v, the hint %t", in, got.Total.Numbers[0], got.FamiliesOverlap)
	}
}

// The last day: until then the parents answer, after it only the school does, and a new one opens it again and is told to whoever has not answered.
func lastDay(t *testing.T) {
	s := newSite(t)
	list := s.fest(lukas, thirdFourth)
	s.together(sandra, reto)
	x := s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	id := x.AnnouncementId
	s.wantHeard(mirjam, "Die Schule bittet um deine Antwort: «Schulfest», bis 30.09.2026.")
	s.mustAnswerList(sandra, id, "3", true)
	s.clock.Set(time.Date(2026, 9, 30, 23, 0, 0, 0, clock.Zurich))
	s.mustAnswerList(reto, id, "5", true)
	s.clock.Set(time.Date(2026, 10, 1, 7, 0, 0, 0, clock.Zurich))
	s.want("a day late", s.answerList(mirjam, id, "2", true), codes.FailedPrecondition, "late")
	if q, _ := s.askedOn(mirjam, id); !q.Over || q.MayAnswer {
		t.Errorf("after the last day: %v", q)
	}
	_, err := s.asks.ExtendListRequest(s.as(lukas), &commv1.ExtendListRequestRequest{OpeningId: key(), IdempotencyKey: key(), ListId: list.Id})
	s.want("more families after it", err, codes.FailedPrecondition, "over")
	_, err = s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: id})
	s.want("a reminder after it", err, codes.FailedPrecondition, "over")

	// The office and whoever asked enter an answer, and the family hears of it once a day; whom the list is shared with is too late.
	leo, home := s.student("Leo", "Keller"), get[string](s, `SELECT coalesce(household_id, guardian_id)::text FROM guardians WHERE user_id = $1::uuid`, s.user(mirjam))
	fill := func(who, field, unit string, v *corev1.ChildValue) error {
		_, err := s.lists.FillChildList(s.as(who), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: list.Id, FieldId: field, StudentId: leo, UnitId: unit, Value: v})
		return err
	}
	fields := list.Definition.Fields
	if _, err := s.lists.ShareChildList(s.as(lukas), &corev1.ShareChildListRequest{IdempotencyKey: key(), ListId: list.Id, UserIds: []string{s.user(hofer)}}); err != nil {
		t.Fatal(err)
	}
	s.want("shared and late", fill(hofer, fields[0].Id, home, text("7")), codes.PermissionDenied, "late")
	if err := fill(andrea, fields[0].Id, home, text("2")); err != nil {
		t.Fatal(err)
	}
	if err := fill(lukas, fields[1].Id, leo, &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: true}}); err != nil {
		t.Fatal(err)
	}
	s.wantHeard(mirjam, "Die Schule bittet um deine Antwort: «Schulfest», bis 30.09.2026.", "Die Schule hat zu «Schulfest» eine Antwort für euch eingetragen.")

	// A new last day: those who answered change it again and hear nothing, the others are told.
	esther := get[string](s, `SELECT u.email FROM users u WHERE u.first_name = 'Esther' AND u.last_name = 'Nussbaum'`)
	s.run()
	was := len(s.told(sandra))
	x = s.request(lukas, list.Id)
	change := &commv1.ChangeListRequestRequest{IdempotencyKey: key(), AnnouncementId: id, Version: x.Version, AnswerUntil: day(2026, 10, 9), HintDays: 3}
	if _, err := s.asks.ChangeListRequest(s.as(lukas), change); err != nil {
		t.Fatal(err)
	}
	change.IdempotencyKey = key()
	_, err = s.asks.ChangeListRequest(s.as(lukas), change)
	s.want("from what she no longer sees", err, codes.Aborted, "stale")
	s.run()
	if got := s.told(esther); len(got) != 2 || got[1] != "«Schulfest»: Du kannst neu bis 09.10.2026 antworten. Deine Antwort fehlt noch." {
		t.Errorf("Esther was told %q", got)
	}
	s.run()
	if got := s.told(sandra); len(got) != was {
		t.Errorf("Sandra has answered and was told %q", got)
	}
	s.mustAnswerList(sandra, id, "6", false)
}

// Both parents of a household answer at the same moment: one after the other, both get their answer, and the last one holds whole.
func bothParentsAtOnce(t *testing.T) {
	s := newSite(t)
	list := s.fest(lukas, thirdFourth)
	s.together(sandra, reto)
	id := s.mustAsk(lukas, list.Id, day(2026, 9, 30)).AnnouncementId
	q, _ := s.askedOn(sandra, id)
	send := func(email, persons string, plays bool, backwards bool) func() error {
		ctx := s.as(email)
		req := &commv1.AnswerListQuestionsRequest{IdempotencyKey: key(), AnnouncementId: id, Answers: []*commv1.ListAnswer{
			{FieldId: q.Questions[0].FieldId, UnitId: q.Questions[0].UnitId, Value: text(persons)},
			{FieldId: q.Questions[1].FieldId, UnitId: q.Questions[1].UnitId, Value: &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: plays}}}}}
		if backwards {
			slices.Reverse(req.Answers)
		}
		return func() error { _, err := s.asks.AnswerListQuestions(ctx, req); return err }
	}
	mother, father := send(sandra, "3", true, false), send(reto, "5", false, true)
	var hers, his error
	var wg sync.WaitGroup
	defer wg.Wait()
	release := testfx.Hold(t, s.pool, `AFTER INSERT OR UPDATE ON child_list_answers FOR EACH ROW`)
	defer release()
	wg.Go(func() { hers = mother() })
	testfx.Eventually(t, "her answer is on its way", testfx.Waiting(t, s.pool, 1))
	wg.Go(func() { his = father() })
	testfx.Eventually(t, "his waits for it", testfx.Waiting(t, s.pool, 2))
	release()
	wg.Wait()
	if hers != nil || his != nil {
		t.Fatalf("she %v, he %v", hers, his)
	}
	if _, got := s.askedOn(sandra, id); got != "Anzahl Personen: 5 | Macht beim Theater mit Mael: false" {
		t.Errorf("what holds: %s", got)
	}
	if n := get[int](s, `SELECT count(*) FROM child_list_answers`); n != 2 {
		t.Errorf("%d answers are stored", n)
	}
}

// The hint to the owner: on the morning three days before, only when answers are missing, once for each last day, and it moves with it.
func hintToTheOwner(t *testing.T) {
	const hint = "«Schulfest»: Bis %s fehlen noch Antworten (%d)."
	s := newSite(t)
	list := s.fest(lukas, thirdFourth)
	x := s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	s.mustAnswerList(mirjam, x.AnnouncementId, "4", true)
	missing := s.request(lukas, list.Id).Missing // as the card shows it
	if missing != x.Families-1 {
		t.Fatalf("%d of %d are missing", missing, x.Families)
	}
	at := func(d, h int, month time.Month) {
		s.clock.Set(time.Date(2026, month, d, h, 0, 0, 0, clock.Zurich))
		s.run()
	}
	at(27, 4, time.September)
	s.wantHeard(lukas)
	// The last day moves before the hint: the old morning says nothing.
	version := s.request(lukas, list.Id).Version
	if _, err := s.asks.ChangeListRequest(s.as(lukas), &commv1.ChangeListRequestRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId, Version: version, AnswerUntil: day(2026, 10, 8), HintDays: 3}); err != nil {
		t.Fatal(err)
	}
	at(27, 6, time.September)
	s.wantHeard(lukas)
	at(5, 6, time.October)
	first := fmt.Sprintf(hint, "08.10.2026", missing)
	s.wantHeard(lukas, first)
	at(6, 6, time.October)
	s.wantHeard(lukas, first)
	// Changed again, also only the days before it: one hint for the new last day.
	for _, days := range []int32{5, 4} {
		version = s.request(lukas, list.Id).Version
		if _, err := s.asks.ChangeListRequest(s.as(lukas), &commv1.ChangeListRequestRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId, Version: version, AnswerUntil: day(2026, 10, 9), HintDays: days}); err != nil {
			t.Fatal(err)
		}
	}
	at(7, 6, time.October)
	at(8, 6, time.October)
	s.wantHeard(lukas, first, fmt.Sprintf(hint, "09.10.2026", missing))
	s.run()
	if got := s.told(andrea); slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, "Schulfest") }) {
		t.Errorf("the office was told: %q", got)
	}

	// Everybody has answered: no hint.
	quiet := s.fest(andrea, thirdFourth)
	q := s.mustAsk(andrea, quiet.Id, day(2026, 10, 14))
	for _, f := range quiet.Definition.Fields {
		column, from := "student_id", `SELECT student_id FROM announcement_students WHERE announcement_id = $2::uuid`
		if f.PerFamily {
			column, from = "guardian_id", `SELECT DISTINCT g.guardian_id FROM announcement_students a JOIN student_guardians USING (student_id) JOIN guardians g USING (guardian_id) WHERE a.announcement_id = $2::uuid`
		}
		s.exec(`INSERT INTO child_list_answers (field_id, `+column+`, answered_at) SELECT $1::uuid, x, '2026-10-08' FROM (`+from+`) y (x)`, f.Id, q.AnnouncementId)
	}
	if x := s.request(andrea, quiet.Id); x.Missing != 0 {
		t.Fatalf("%d are missing", x.Missing)
	}
	_, err := s.announcements.RemindUnread(s.as(andrea), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: q.AnnouncementId})
	s.want("nobody is missing", err, codes.FailedPrecondition, "all_answered")
	at(11, 6, time.October)
	at(13, 6, time.October)
	s.run()
	if got := s.told(andrea); slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, "Schulfest") }) {
		t.Errorf("without a missing answer: %q", got)
	}
}

// Where a health field narrows the list, or narrowed it, the card asks for the second factor before it says how many are missing, so the hint names no number.
func hintWithoutNumber(t *testing.T) {
	for name, gone := range map[string]bool{"now": false, "before": true} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			k := s.keeps("test.sick", health, andrea)
			k.of[s.student("Leo", "Keller")] = "ja"
			list := s.narrowed(andrea, s.fest(andrea, ""), "test.sick", "filled")
			_, err := s.asks.SendListRequest(s.confirmed(andrea), &commv1.SendListRequestRequest{IdempotencyKey: key(), ListId: list.Id, OpeningId: key(), AnswerUntil: day(2026, 9, 30), HintDays: 3})
			s.must(err)
			if gone {
				s.narrowed(andrea, list, "test.sick", "")
			}
			s.clock.Set(time.Date(2026, time.September, 27, 6, 0, 0, 0, clock.Zurich))
			s.run()
			got := slices.DeleteFunc(s.told(andrea), func(n string) bool { return !strings.Contains(n, "Schulfest") })
			if want := "«Schulfest»: Bis 30.09.2026 fehlen noch Antworten."; !slices.Equal(got, []string{want}) {
				t.Errorf("the hint: %q", got)
			}
		})
	}
}

// A reminder goes only by a click and only to whoever has not answered; a child who comes later is asked only when somebody says so; a list that is deleted takes its
// request back.
func remindExtendAndRemove(t *testing.T) {
	const asks, reminds = "Die Schule bittet um deine Antwort: «Schulfest», bis 30.09.2026.", "Erinnerung: Deine Antwort zu «Schulfest» fehlt noch. Bitte antworte bis 30.09.2026."
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	// Leo comes to the class only after the parents were asked.
	was := get[string](s, `SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date`, leo, monday)
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, leo, s.class("Basisstufe"))
	list := s.fest(lukas, thirdFourth)
	x := s.mustAsk(lukas, list.Id, day(2026, 9, 30))
	s.wantHeard(mirjam)
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, leo, was)
	if now := s.request(lukas, list.Id); !slices.Equal(now.NewChildren, []string{"Leo Keller"}) || now.Families != x.Families {
		t.Errorf("a new child: %v", now)
	}
	s.wantHeard(mirjam)
	if _, err := s.asks.ExtendListRequest(s.as(lukas), &commv1.ExtendListRequestRequest{OpeningId: key(), IdempotencyKey: key(), ListId: list.Id}); err != nil {
		t.Fatal(err)
	}
	s.wantHeard(mirjam, asks)
	if now := s.request(lukas, list.Id); len(now.NewChildren) != 0 || now.Families != x.Families+1 {
		t.Errorf("after asking: %v", now)
	}
	_, err := s.asks.ExtendListRequest(s.as(lukas), &commv1.ExtendListRequestRequest{OpeningId: key(), IdempotencyKey: key(), ListId: list.Id})
	s.want("nobody is new", err, codes.FailedPrecondition, "empty")

	s.mustAnswerList(sandra, x.AnnouncementId, "3", true)
	if _, err := s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: x.AnnouncementId}); err != nil {
		t.Fatal(err)
	}
	s.wantHeard(mirjam, asks, reminds)
	s.wantHeard(sandra, asks)
	todo := func(email string) (out []string) {
		all, err := s.announcements.ListAnnouncements(s.as(email), &commv1.ListAnnouncementsRequest{View: corev1.Role_ROLE_GUARDIAN})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range all.ToDo {
			out = append(out, r.Title)
		}
		return out
	}
	if a, b := todo(mirjam), todo(sandra); !slices.Equal(a, []string{"Schulfest"}) || len(b) != 0 {
		t.Errorf("to do: Mirjam %q, Sandra %q", a, b)
	}

	// The questions stay as they are now, the name too.
	d := s.list(lukas, list.Id)
	d.Definition.Fields[0].Name = "Wie viele kommen?"
	_, err = s.lists.SaveChildList(s.as(lukas), &corev1.SaveChildListRequest{IdempotencyKey: key(), ListId: d.Id, RowVersion: d.RowVersion, Definition: d.Definition})
	s.want("another question", err, codes.FailedPrecondition, "answered")
	if _, err := s.lists.DeleteChildList(s.as(andrea), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: d.Id, RowVersion: d.RowVersion}); err == nil {
		t.Error("the office deleted the list of a teacher")
	}
	if _, err := s.lists.DeleteChildList(s.as(lukas), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: d.Id, RowVersion: d.RowVersion}); err != nil {
		t.Fatal(err)
	}
	s.wantHeard(mirjam, asks, reminds, "«Schulfest» ist zurückgezogen. Es braucht keine Antwort mehr.")
	if n := get[int](s, `SELECT count(*) FROM child_list_answers`); n != 0 {
		t.Errorf("%d answers stay", n)
	}
	if todo := todo(mirjam); len(todo) != 0 {
		t.Errorf("still to do: %q", todo)
	}
}

// Whom a pickup restriction keeps from the child is not asked and answers for nobody.
func whoIsNotAsked(t *testing.T) {
	s := newSite(t)
	s.apart()
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT $1::uuid, guardian_id, 'KESB 2026-1', '[2026-09-01,)', $3 FROM guardians WHERE user_id = $2::uuid`,
		s.student("Mael", "Wyss"), s.user(reto), s.clock.Now())
	list := s.fest(lukas, thirdFourth)
	id := s.mustAsk(lukas, list.Id, day(2026, 9, 30)).AnnouncementId
	s.wantHeard(reto)
	_, err := s.asks.GetListQuestions(s.as(reto), &commv1.GetListQuestionsRequest{AnnouncementId: id})
	if err == nil {
		t.Error("Reto reads the questions about Mael")
	}
	s.mustAnswerList(sandra, id, "2", true)

	// A guardian of no child of the list, one who only gets information, and an answer in the name of another family.
	others := s.mustAsk(andrea, s.fest(andrea, "5./6. Klasse").Id, day(2026, 9, 30)).AnnouncementId
	_, err = s.asks.GetListQuestions(s.as(sandra), &commv1.GetListQuestionsRequest{AnnouncementId: others})
	s.want("the questions of other families", err, codes.NotFound, "announcement")
	s.graf(s.student("Mael", "Wyss"))
	_, err = s.asks.GetListQuestions(s.as(daniel), &commv1.GetListQuestionsRequest{AnnouncementId: id})
	s.want("who only reads", err, codes.NotFound, "announcement")
	if _, got := s.askedOn(mirjam, id); got != "Anzahl Personen: ? | Macht beim Theater mit Leo: ?" {
		t.Errorf("Mirjam: %s", got)
	}
	q, _ := s.askedOn(sandra, id)
	_, err = s.asks.AnswerListQuestions(s.as(mirjam), &commv1.AnswerListQuestionsRequest{IdempotencyKey: key(), AnnouncementId: id,
		Answers: []*commv1.ListAnswer{{FieldId: q.Questions[0].FieldId, UnitId: q.Questions[0].UnitId, Value: text("9")}}})
	s.want("for another family", err, codes.PermissionDenied, "question")
}
