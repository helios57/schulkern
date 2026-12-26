package lists_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear/yearrpc"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The lists of the school year in preparation and the two parts the team has early (REQ-CUST-GOV-062, -085; UJ-07.S23, S41 to S44, E33, E40).

const (
	partCoaches = corev1.YearPart_YEAR_PART_COACHES
	partClasses = corev1.YearPart_YEAR_PART_CLASSES
	wholeTeam   = corev1.YearPartAudience_YEAR_PART_AUDIENCE_TEAM
	byPlace     = corev1.YearPartAudience_YEAR_PART_AUDIENCE_PLACES
)

// early is the school with 2027/28 in preparation, the parts of the team and the preparation itself.
type early struct {
	*school
	next  string
	parts *yearparts.Service
	years *yearrpc.Service
}

func newEarly(t *testing.T) *early {
	t.Helper()
	e := &early{school: newSchool(t)}
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	if err := settings.SaveCalendar(context.Background(), e.pool, day(2027, 1, 11), settings.Calendar{First: day(2027, 8, 16), Last: day(2028, 7, 7)}); err != nil {
		t.Fatal(err)
	}
	e.next = e.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2027/28'`)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.parts = yearparts.NewService(e.pool, e.clock, log, func() {}, map[yearparts.Part]yearparts.Content{yearparts.Coaches: lists.EarlyCoaches(), yearparts.Classes: lists.EarlyClasses()})
	e.years = yearrpc.NewService(e.pool, e.clock, log).Tells(e.parts.ChildrenChanged)
	return e
}

func (e *early) release(part corev1.YearPart, who corev1.YearPartAudience, change func(*corev1.SaveYearPartRequest)) *corev1.SaveYearPartResponse {
	e.t.Helper()
	req := &corev1.SaveYearPartRequest{IdempotencyKey: idem(), YearId: e.next, Part: part, Audience: who}
	if change != nil {
		change(req)
	}
	out, err := e.parts.SaveYearPart(e.as("Karin Tobler"), req)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *early) part(who string, part corev1.YearPart) *corev1.GetYearPartResponse {
	e.t.Helper()
	out, err := e.parts.GetYearPart(e.as(who), &corev1.GetYearPartRequest{YearId: e.next, Part: part})
	if err != nil {
		e.t.Fatal(who, err)
	}
	return out
}

// coach gives a child another coach in the preparation, as the secretary does in the list.
func (e *early) coach(child, coach string) {
	e.t.Helper()
	list, err := e.years.ListYearStudents(e.as("Andrea Brunner"), &corev1.ListYearStudentsRequest{StudentId: e.student(child)})
	if err != nil {
		e.t.Fatal(err)
	}
	c, id := list.Students[0].Choice, e.user(coach)
	if c == nil {
		c = &corev1.YearChoice{}
	}
	c.CoachUserId = &id
	if _, err := e.years.SaveYearStudents(e.as("Andrea Brunner"), &corev1.SaveYearStudentsRequest{IdempotencyKey: idem(), YearId: e.next,
		Students: []*corev1.YearStudentSave{{StudentId: e.student(child), Version: list.Students[0].Version, Choice: c}}}); err != nil {
		e.t.Fatal(err)
	}
}

// ids are the children for whom the condition over the year in preparation holds: n is the child there, c her class.
func (e *early) ids(condition string, args ...any) []string {
	e.t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT n.student_id::text FROM year_enrolments($1::uuid, '2027-08-16') n LEFT JOIN classes c ON c.class_id = n.class_id
		WHERE n.state IN ('STAYS', 'ENTERS') AND (`+condition+`) ORDER BY 1`, append([]any{e.next}, args...)...)
	if err != nil {
		e.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func coachees(list []*corev1.CoachListChild) (out []string) {
	for _, c := range list {
		out = append(out, c.StudentId)
	}
	slices.Sort(out)
	return out
}

func pupils(list []*corev1.ClassListChild) (out []string) {
	for _, c := range list {
		out = append(out, c.StudentId)
	}
	slices.Sort(out)
	return out
}

func yearNames(list []*corev1.ListPlace) (out []string) {
	for _, y := range list {
		out = append(out, y.Name)
	}
	return out
}

// UJ-07.S23 (Go): the office reads and prints both lists of the year in preparation with exactly its children; the running year stays the one that is
// shown, and a teacher does not learn that there is another one.
func TestPreparedLists_office(t *testing.T) {
	e := newEarly(t)
	andrea, all := e.as("Andrea Brunner"), e.ids("true")
	if len(all) != 46 {
		t.Fatalf("%d children in the year", len(all))
	}
	for _, running := range []string{"", e.next} {
		classes, pupil := e.classes(andrea, running)
		coaches, coachee := e.coaches(andrea, running)
		equal(t, "the years of the class list", yearNames(classes.Years), []string{"2027/28", "2026/27"})
		equal(t, "the years of the coach list", yearNames(coaches.Years), []string{"2027/28", "2026/27"})
		if classes.PreparedYearId != e.next || coaches.PreparedYearId != e.next || !coaches.CanChange || classes.CoachesHidden {
			t.Errorf("the heads: %v %v", classes, coaches)
		}
		if running == "" {
			if len(pupil) != 55 || len(coachee) != 55 {
				t.Errorf("the running year: %d and %d", len(pupil), len(coachee))
			}
			continue
		}
		equal(t, "the class list", pupils(pupil), all)
		equal(t, "the coach list", coachees(coachee), all)
	}
	text := e.classesPdf(andrea, "klassenliste-2027-28.pdf", &corev1.ExportClassListPdfRequest{YearId: e.next, StudentIds: all, WithCoach: true})
	if !strings.Contains(text, "In Vorbereitung") || !strings.Contains(text, "11.01.2027") {
		t.Errorf("the class list does not say that it is a preparation: %.300s", text)
	}
	if text := e.coachesPdf(andrea, &corev1.ExportCoachListPdfRequest{YearId: e.next}); !strings.Contains(text, "In Vorbereitung") {
		t.Errorf("the coach list does not say that it is a preparation: %.300s", text)
	}

	lukas := e.as("Lukas Meier")
	first, _ := e.classes(lukas, "")
	equal(t, "the years of a teacher", yearNames(first.Years), []string{"2026/27"})
	if first.PreparedYearId != "" {
		t.Error("a teacher learns that a year is in preparation")
	}
	want(t, "the class list by ID", e.svc.GetClassList(&corev1.GetClassListRequest{YearId: e.next}, &sent[corev1.GetClassListResponse]{ctx: lukas}), codes.NotFound, "year")
	want(t, "the coach list by ID", e.svc.GetCoachList(&corev1.GetCoachListRequest{YearId: e.next}, &sent[corev1.GetCoachListResponse]{ctx: lukas}), codes.NotFound, "year")
}

// A child without a class stands last on the lists of the preparation, page and paper.
func TestPreparedLists_withoutAClass(t *testing.T) {
	e := newEarly(t)
	e.exec(`INSERT INTO year_student_choices (academic_year_id, student_id, class_set, seen, set_at) VALUES ($1::uuid, $2::uuid, true, '', '2027-01-11')`, e.next, e.mael)
	andrea := e.as("Andrea Brunner")
	_, list := e.classes(andrea, e.next)
	i := slices.IndexFunc(list, func(c *corev1.ClassListChild) bool { return c.StudentId == e.mael })
	if len(list) != 46 || i < 0 || list[i].ClassName != "" {
		t.Fatalf("Mael without a class: %d of %d", i, len(list))
	}
	if text := e.classesPdf(andrea, "klassenliste-2027-28.pdf", &corev1.ExportClassListPdfRequest{YearId: e.next, StudentIds: []string{e.mael}}); !strings.Contains(text, "ohne Klasse") {
		t.Errorf("the paper: %.300s", text)
	}
}

// UJ-07.E40 (Go): whoever has a part reads the children of her level at her site, also those of others, and nothing of the other part; never her
// own child and never one whom a pickup restriction keeps from her. The numbers of the page and of the part are the same.
//
// @UJ-07.E40
func TestParts_whoReadsWhom(t *testing.T) {
	e := newEarly(t)
	petra := e.user("Petra Lang")
	e.exec(`INSERT INTO staff_places (user_id, site_id, level_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`, petra, e.lernwil, e.oberstufe)
	here := e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid OR n.coach = $4::uuid`, e.lernwil, e.oberstufe, petra)
	others := e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid AND n.coach <> $4::uuid`, e.lernwil, e.oberstufe, petra)
	if len(others) < 3 || len(here) == 46 {
		t.Fatalf("%d children, %d of others", len(here), len(others))
	}
	// One child of a colleague is her own, another must not meet her.
	own, banned := others[0], others[1]
	e.link("Petra Lang", own, people.Flags{Custody: true, AcademicView: true})
	e.forbid(banned, "Petra Lang", "[2027-01-01,)")
	sees := slices.DeleteFunc(slices.Clone(here), func(id string) bool { return id == own || id == banned })

	e.release(partCoaches, wholeTeam, nil)
	ctx := e.as("Petra Lang")
	first, list := e.coaches(ctx, e.next)
	equal(t, "the children on the coach list", coachees(list), sees)
	if first.CanChange || first.PreparedYearId != e.next {
		t.Errorf("the head: %v", first)
	}
	for _, c := range list {
		if c.ClassName != "" {
			t.Errorf("%s: the class is a part of its own", c.Name)
		}
	}
	want(t, "the class list", e.svc.GetClassList(&corev1.GetClassListRequest{YearId: e.next}, &sent[corev1.GetClassListResponse]{ctx: ctx}), codes.NotFound, "year")

	// The two are not on her paper either, and when all three get another coach she is told of the third alone.
	name := func(id string) string {
		return e.text(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, id)
	}
	last := func(id string) string {
		return e.text(`SELECT last_name FROM students WHERE student_id = $1::uuid`, id)
	}
	initial := func(id string) string {
		return e.text(`SELECT first_name || ' ' || left(last_name, 1) || '.' FROM students WHERE student_id = $1::uuid`, id)
	}
	paper := e.coachesPdf(ctx, &corev1.ExportCoachListPdfRequest{YearId: e.next})
	if strings.Contains(paper, initial(own)) || strings.Contains(paper, initial(banned)) || !strings.Contains(paper, initial(others[2])) {
		t.Errorf("the paper of the coaches: %.600s", paper)
	}
	if _, err := e.parts.ConfirmYearPart(ctx, &corev1.ConfirmYearPartRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, Round: e.part("Petra Lang", partCoaches).Mine.Round}); err != nil {
		t.Fatal(err)
	}
	var lines []*corev1.YearPartLine
	for _, id := range []string{own, banned, others[2]} {
		e.coach(name(id), "Petra Lang")
	}
	changes := e.part("Karin Tobler", partCoaches).Kept.Changes
	if len(changes) != 3 {
		t.Fatalf("the changes: %v", changes)
	}
	for _, c := range changes {
		lines = append(lines, &corev1.YearPartLine{State: c.State, Text: "Coach neu: " + c.ChildAfter.Name})
	}
	if _, err := e.parts.SendYearPartNews(e.as("Karin Tobler"), &corev1.SendYearPartNewsRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, Lines: lines}); err != nil {
		t.Fatal(err)
	}
	if got := e.part("Petra Lang", partCoaches).Mine.ChangedIds; !slices.Equal(got, []string{others[2]}) {
		t.Errorf("she is to confirm %q", got)
	}
	told := e.text(`SELECT coalesce(string_agg(encode(n.payload, 'escape'), ' '), '') FROM notifications n WHERE n.user_id = $1::uuid`, petra)
	if strings.Contains(told, initial(own)) || strings.Contains(told, initial(banned)) || !strings.Contains(told, initial(others[2])) {
		t.Errorf("she is told %q", told)
	}

	e.release(partClasses, wholeTeam, nil)
	head, pupil := e.classes(ctx, e.next)
	seen := pupils(pupil)
	if head.CoachesHidden || slices.Contains(seen, own) || slices.Contains(seen, banned) || !slices.Contains(seen, others[2]) {
		t.Errorf("the class list: %v, %d children", head.CoachesHidden, len(seen))
	}
	if _, list := e.coaches(ctx, e.next); list[0].ClassName == "" {
		t.Error("with both parts the class stands on the coach list")
	}
	// The classes alone say nothing of the coaches.
	if _, err := e.parts.WithdrawYearPart(e.as("Karin Tobler"), &corev1.WithdrawYearPartRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, RowVersion: e.part("Karin Tobler", partCoaches).Kept.RowVersion}); err != nil {
		t.Fatal(err)
	}
	head, pupil = e.classes(ctx, e.next)
	if !head.CoachesHidden || slices.ContainsFunc(pupil, func(c *corev1.ClassListChild) bool { return c.CoachName != "" }) {
		t.Error("the class list shows the coaches")
	}
	text := e.classesPdf(ctx, "klassenliste-2027-28.pdf", &corev1.ExportClassListPdfRequest{YearId: e.next, StudentIds: append(slices.Clone(seen), own, banned), WithCoach: true})
	if strings.Contains(text, "Coach") || !strings.Contains(text, "In Vorbereitung") {
		t.Errorf("her paper: %.300s", text)
	}

	if strings.Contains(text, last(own)) || strings.Contains(text, last(banned)) || !strings.Contains(text, last(others[2])) {
		t.Errorf("the children on her paper: %.600s", text)
	}
	// The care staff read the coaches and never the classes, as in a year that runs; whoever works nowhere special reads all of them.
	e.release(partCoaches, wholeTeam, nil)
	if e.part("Claudia Schmid", partCoaches).Mine == nil {
		t.Error("the coaches for the care staff")
	}
	_, err := e.parts.GetYearPart(e.as("Claudia Schmid"), &corev1.GetYearPartRequest{YearId: e.next, Part: partClasses})
	want(t, "the classes for the care staff", err, codes.NotFound, "year")
	if _, list := e.coaches(e.as("Claudia Schmid"), e.next); len(list) != 46 {
		t.Errorf("Claudia reads %d children", len(list))
	}
	if ids := candidates(e.part("Karin Tobler", partClasses).Kept, nil); slices.Contains(ids, e.user("Claudia Schmid")) || !slices.Contains(ids, petra) {
		t.Error("who can be chosen for the classes")
	}
	// The office reads its own child too, but never one a restriction keeps from it.
	e.link("Andrea Brunner", own, people.Flags{Custody: true})
	e.forbid(banned, "Andrea Brunner", "[2027-01-01,)")
	_, list = e.coaches(e.as("Andrea Brunner"), e.next)
	if got := coachees(list); len(got) != 45 || !slices.Contains(got, own) || slices.Contains(got, banned) {
		t.Errorf("the secretary reads %d children", len(got))
	}
}

// Whoever has no place of her own entered reads the sites and levels where she has a child or a class; a teacher without any reads nobody when the school shows
// the teachers their own site alone.
func TestParts_withoutAPlace(t *testing.T) {
	e := newEarly(t)
	e.release(partCoaches, wholeTeam, nil)
	_, list := e.coaches(e.as("Miriam Hofer"), e.next)
	if len(list) == 0 || len(list) == 46 {
		t.Errorf("Miriam reads %d children", len(list))
	}
	for _, c := range list {
		if c.SiteId != e.spielhausen && c.CoachUserId != e.user("Miriam Hofer") {
			t.Errorf("%s is not where Miriam works", c.Name)
		}
	}
	id := e.text(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		SELECT 'nina@example.ch', 'Nina', 'Neu', roles, 'ACTIVE', 'de-CH', created_at, updated_at FROM users WHERE email = 'petra.lang@example.ch' RETURNING user_id::text`)
	if _, list := e.coaches(e.as("Nina Neu"), e.next); len(list) != 46 {
		t.Errorf("%s reads %d children", id, len(list))
	}
	e.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	if _, list := e.coaches(e.as("Nina Neu"), e.next); len(list) != 0 {
		t.Errorf("with the own site alone she reads %d children", len(list))
	}
}

// UJ-07.S42, S43 (Go): a changed coach is there at once and tells nobody; the notice she sends goes to whoever reads the child, who confirms only her
// anew; a feedback about a child is read by the school admins alone.
func TestParts_changesAndFeedback(t *testing.T) {
	e := newEarly(t)
	e.exec(`INSERT INTO staff_places (user_id, site_id, level_id) SELECT user_id, $1::uuid, $2::uuid FROM users WHERE first_name IN ('Petra', 'Simon')`, e.lernwil, e.oberstufe)
	e.release(partCoaches, wholeTeam, nil)
	petra, simon, karin := e.as("Petra Lang"), e.as("Simon Hunziker"), e.as("Karin Tobler")
	mine := e.part("Petra Lang", partCoaches).Mine
	if mine == nil || !mine.Open {
		t.Fatalf("Petra: %v", mine)
	}
	if _, err := e.parts.ConfirmYearPart(petra, &corev1.ConfirmYearPartRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, Round: mine.Round}); err != nil {
		t.Fatal(err)
	}
	e.exec(`DELETE FROM notifications`)
	child := e.text(`SELECT s.first_name || ' ' || s.last_name FROM students s WHERE student_id = $1::uuid`,
		e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid AND n.coach = $4::uuid`, e.lernwil, e.oberstufe, e.user("Petra Lang"))[0])
	e.coach(child, "Simon Hunziker")
	if n := e.text(`SELECT count(*)::text FROM notifications`); n != "0" {
		t.Errorf("%s notices for a change in the preparation", n)
	}
	changes := e.part("Karin Tobler", partCoaches).Kept.Changes
	if len(changes) != 1 || changes[0].EntryId != e.student(child) || changes[0].ChildBefore.CoachName != "Petra Lang" || changes[0].ChildAfter.CoachName != "Simon Hunziker" || changes[0].ChildAfter.ClassName != "" {
		t.Fatalf("the changes: %v", changes)
	}
	// She renames nobody by it: another class is no change of this part.
	if len(e.part("Karin Tobler", partClasses).Kept.Changes) != 0 {
		t.Error("the classes are not released and have nothing to tell")
	}
	out, err := e.parts.SendYearPartNews(karin, &corev1.SendYearPartNewsRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches,
		Lines: []*corev1.YearPartLine{{State: changes[0].State, Text: child + " kommt zu Simon Hunziker"}}})
	if err != nil {
		t.Fatal(err)
	}
	if told := e.text(`SELECT count(*)::text FROM notifications n JOIN users u USING (user_id) WHERE u.first_name = 'Miriam'`); out.Told < 2 || told != "0" {
		t.Errorf("%d told, Miriam %s times: the child is not at her place", out.Told, told)
	}
	if mine := e.part("Petra Lang", partCoaches).Mine; mine.Open || !slices.Equal(mine.ChangedIds, []string{e.student(child)}) {
		t.Errorf("Petra confirms anew: %v", mine)
	}
	if _, err := e.parts.AddYearPartFeedback(simon, &corev1.AddYearPartFeedbackRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, EntryId: e.student(child), Text: "Lieber nicht."}); err != nil {
		t.Fatal(err)
	}
	if got := e.part("Karin Tobler", partCoaches).Kept.Feedback; len(got) != 1 || got[0].Name != "Simon Hunziker" || !strings.HasPrefix(got[0].About, strings.Fields(child)[0]) {
		t.Errorf("the feedback: %v", got)
	}
	if got := e.part("Andrea Brunner", partCoaches); got.Kept != nil {
		t.Error("the secretary reads the feedback")
	}
	// Nobody answers about a child she does not read, and it sounds like a child who is not there.
	far := e.ids(`c.site_id = $2::uuid`, e.spielhausen)[0]
	for name, id := range map[string]string{"a child elsewhere": far, "nobody": idem()} {
		_, err := e.parts.AddYearPartFeedback(simon, &corev1.AddYearPartFeedbackRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, EntryId: id, Text: "x"})
		want(t, name, err, codes.NotFound, "entry")
	}
}

// Whoever loses a part by a change of the preparation is told with the changes, once, and gets no line; whoever still has it gets hers.
func TestParts_lostByAnotherCoach(t *testing.T) {
	e := newEarly(t)
	daniel, petra := e.user("Daniel Ryser"), e.user("Petra Lang")
	// Daniel stands nowhere, leads no class, and Emma alone brings him to a level at a site.
	e.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, daniel)
	e.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid`, daniel, petra)
	child := e.ids(`c.class_id IS NOT NULL AND coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid`, e.lernwil, e.oberstufe)[0]
	name := e.text(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, child)
	e.coach(name, "Daniel Ryser")
	e.release(partCoaches, byPlace, func(r *corev1.SaveYearPartRequest) {
		r.Places = []*corev1.SchoolPlace{{SiteId: e.lernwil, LevelId: e.oberstufe}}
	})
	told := func(who string) string {
		return e.text(`SELECT coalesce(string_agg(split_part(kind, '.', 2), ' ' ORDER BY kind), '') FROM notifications WHERE user_id = $1::uuid AND kind LIKE '%.part\_%'`, who)
	}
	if told(daniel) != "part_open" {
		t.Fatalf("Daniel was told %q", told(daniel))
	}
	e.exec(`DELETE FROM notifications`)
	send := func() {
		t.Helper()
		changes := e.part("Karin Tobler", partCoaches).Kept.Changes
		if len(changes) != 1 {
			t.Fatalf("the changes: %v", changes)
		}
		if _, err := e.parts.SendYearPartNews(e.as("Karin Tobler"), &corev1.SendYearPartNewsRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches,
			Lines: []*corev1.YearPartLine{{State: changes[0].State, Text: "x"}}}); err != nil {
			t.Fatal(err)
		}
	}
	e.coach(name, "Petra Lang")
	if told(daniel) != "" {
		t.Errorf("before the changes are sent he was told %q", told(daniel))
	}
	send()
	if told(daniel) != "part_withdrawn" || told(petra) != "part_news" {
		t.Errorf("Daniel was told %q, Petra %q", told(daniel), told(petra))
	}
	e.coach(name, "Simon Hunziker")
	send()
	if told(daniel) != "part_withdrawn" {
		t.Errorf("he is told once: %q", told(daniel))
	}
}

// A database that fails in the middle is an answer and never half a list.
func TestParts_everyStatement(t *testing.T) {
	e := newEarly(t)
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	content := lists.EarlyCoaches()
	entries, _, _, err := content.Entries(ctx, tx, e.next)
	if err != nil || len(entries) != 46 {
		t.Fatal(len(entries), err)
	}
	for n := 1; ; n++ {
		db := &faulty{Tx: tx, left: n}
		_, _, _, first := content.Entries(ctx, db, e.next)
		var second error
		if first == nil {
			_, second = content.Sees(ctx, db, e.clock.Now(), entries, []string{e.user("Petra Lang")})
		}
		if db.left > 0 {
			if first != nil || second != nil {
				t.Fatal(first, second)
			}
			if n < 8 {
				t.Errorf("only %d statements", n)
			}
			return
		}
		if first == nil && second == nil {
			t.Errorf("statement %d failed and nobody says so", n)
		}
	}
}

// faulty answers with an error at the statement number left.
type faulty struct {
	pgx.Tx
	left int
}

var errBroken = context.DeadlineExceeded

type brokenRow struct{}

func (brokenRow) Scan(...any) error { return errBroken }

func (f *faulty) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if f.left--; f.left == 0 {
		return nil, errBroken
	}
	return f.Tx.Query(ctx, sql, args...)
}

func (f *faulty) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if f.left--; f.left == 0 {
		return brokenRow{}
	}
	return f.Tx.QueryRow(ctx, sql, args...)
}

// candidates are who can have the part and, with a place, who of them works there.
func candidates(kept *corev1.KeptYearPart, at *yearparts.Place) (out []string) {
	for _, c := range kept.GetEligible() {
		if at == nil || slices.ContainsFunc(c.Places, func(p *corev1.SchoolPlace) bool { return at.Meets(yearparts.Place{Site: p.SiteId, Level: p.LevelId}) }) {
			out = append(out, c.UserId)
		}
	}
	return out
}

// An own child is one also before she enters: by a link that begins later, and by the address the office wrote down with her entry, however it is written.
// The same for a pickup restriction that begins later (REQ-CUST-GOV-085).
func TestParts_ownChildWhoComesLater(t *testing.T) {
	for name, set := range map[string]func(e *early, child string){
		"a link from the first school day": func(e *early, child string) {
			e.link("Claudia Schmid", child, people.Flags{Custody: true})
			e.exec(`UPDATE student_guardians SET valid_period = '[2027-08-16,)' WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, child, e.guardian("Claudia Schmid"))
		},
		"the address of the entry": func(e *early, child string) {
			e.exec(`UPDATE student_entries SET guardian_first_name = 'Claudia', guardian_last_name = 'Schmid', guardian_email = (SELECT upper(email::text) FROM users WHERE user_id = $2::uuid) WHERE student_id = $1::uuid`,
				child, e.user("Claudia Schmid"))
		},
		"a restriction from the first school day": func(e *early, child string) {
			e.exec(`INSERT INTO pickup_restrictions (student_id, user_id, person_name, reference, valid_period, recorded_at) VALUES ($1::uuid, $2::uuid, 'Claudia Schmid', 'KESB 2027-2', '[2027-08-16,)', '2027-01-01')`, child, e.user("Claudia Schmid"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEarly(t)
			child, all := e.ids(`n.state = 'STAYS'`)[0], 46
			if name == "the address of the entry" {
				child, all = e.text(`WITH n AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Noa', 'Zimmerli', 'de-CH', '2027-01-01', '2027-01-01') RETURNING student_id)
					INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) SELECT student_id, '2027-08-16', 3, 'OFFICE', '2027-01-01' FROM n RETURNING student_id::text`), 47
			}
			e.release(partCoaches, wholeTeam, nil)
			claudia := e.as("Claudia Schmid")
			if _, list := e.coaches(claudia, e.next); !slices.Contains(coachees(list), child) || len(list) != all {
				t.Fatalf("before: %d children", len(list))
			}
			set(e, child)
			if _, list := e.coaches(claudia, e.next); slices.Contains(coachees(list), child) || len(list) != all-1 {
				t.Errorf("she reads %d children, her own among them", len(list))
			}
			_, err := e.parts.AddYearPartFeedback(claudia, &corev1.AddYearPartFeedbackRequest{IdempotencyKey: idem(), YearId: e.next, Part: partCoaches, EntryId: child, Text: "x"})
			want(t, "a feedback about her", err, codes.NotFound, "entry")
		})
	}
}

// Released by site and level, a part goes to whoever works there, entered or by her children, and nobody reads a child of another place in it.
func TestParts_bySiteAndLevel(t *testing.T) {
	for name, part := range map[string]corev1.YearPart{"coaches": partCoaches, "classes": partClasses} {
		t.Run(name, func(t *testing.T) {
			e := newEarly(t)
			reads := func(who string) []string {
				if part == partCoaches {
					_, list := e.coaches(e.as(who), e.next)
					return coachees(list)
				}
				_, list := e.classes(e.as(who), e.next)
				return pupils(list)
			}
			nothing := func(who string) {
				t.Helper()
				_, err := e.parts.GetYearPart(e.as(who), &corev1.GetYearPartRequest{YearId: e.next, Part: part})
				want(t, who, err, codes.NotFound, "year")
			}
			is := func(what string, got, want []string) {
				t.Helper()
				if len(want) == 0 {
					t.Fatalf("%s: nobody to read", what)
				}
				equal(t, what, got, want)
			}
			e.text(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
				SELECT 'nina@example.ch', 'Nina', 'Neu', roles, 'ACTIVE', 'de-CH', created_at, updated_at FROM users WHERE email = 'petra.lang@example.ch' RETURNING user_id::text`)

			// Emma, the one child of the Mittelstufe Petra coaches, goes to Daniel.
			e.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE coach_user_id = $1::uuid AND grade <= 8`, e.user("Petra Lang"), e.user("Daniel Ryser"))
			// Petra and Simon stand nowhere and have children of the Oberstufe alone: a part for the Mittelstufe is none of theirs, nor of Nina, who has none.
			e.release(part, byPlace, func(r *corev1.SaveYearPartRequest) { r.Places = []*corev1.SchoolPlace{{LevelId: e.mittelstufe}} })
			nothing("Petra Lang")
			nothing("Simon Hunziker")
			nothing("Nina Neu")
			kept := e.part("Karin Tobler", part).Kept
			at := candidates(kept, &yearparts.Place{Level: e.mittelstufe})
			for _, r := range kept.Readers {
				if !slices.Contains(at, r.UserId) {
					t.Errorf("%s has the part and the form does not name her", r.Name)
				}
			}
			if slices.Contains(at, e.user("Petra Lang")) || slices.Contains(at, e.user("Nina Neu")) || !slices.Contains(candidates(kept, nil), e.user("Nina Neu")) || !slices.Contains(at, e.user("Daniel Ryser")) {
				t.Errorf("the form names %q", at)
			}
			// Daniel has it by his children, and reads those of the Mittelstufe where he works.
			is("the Mittelstufe of Daniel", reads("Daniel Ryser"), e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid`, e.lernwil, e.mittelstufe))
			// Nina leads a class nobody is in yet: she works at its site, at no level in particular, until the class is archived.
			class := e.text(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id) VALUES ($1::uuid, 'Neue Klasse', $2::uuid, $3::uuid) RETURNING class_id::text`, e.next, e.user("Nina Neu"), e.lernwil)
			is("the Mittelstufe of Nina", reads("Nina Neu"), e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid`, e.lernwil, e.mittelstufe))
			e.exec(`UPDATE classes SET archived_at = '2027-01-11' WHERE class_id = $1::uuid`, class)
			nothing("Nina Neu")

			// Petra works at both levels: she reads the one that is released, also of the children she coaches or leads herself.
			e.exec(`INSERT INTO staff_places (user_id, site_id, level_id) SELECT $1::uuid, $2::uuid, l FROM unnest($3::uuid[]) l`, e.user("Petra Lang"), e.lernwil, []string{e.mittelstufe, e.oberstufe})
			is("the Mittelstufe of Petra", reads("Petra Lang"), e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid`, e.lernwil, e.mittelstufe))
			// The same when both come from her children; one without a class yet is at no site.
			e.exec(`DELETE FROM staff_places`)
			e.coach(e.text(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, e.ids(`c.class_id IS NOT NULL AND coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid`, e.lernwil, e.mittelstufe)[0]), "Petra Lang")
			is("the Mittelstufe of her child", reads("Petra Lang"), e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = $3::uuid`, e.lernwil, e.mittelstufe))
			// The whole team: both.
			e.release(part, wholeTeam, func(r *corev1.SaveYearPartRequest) { r.RowVersion = e.part("Karin Tobler", part).Kept.RowVersion })
			is("both levels", reads("Petra Lang"), e.ids(`coalesce(c.site_id, $2::uuid) = $2::uuid AND n.level_id = ANY($3::uuid[])`, e.lernwil, []string{e.mittelstufe, e.oberstufe}))
			if len(reads("Nina Neu")) != 46 {
				t.Error("with the whole team Nina reads every child")
			}
			// One site: nobody of the other one, for Miriam, who works there.
			e.release(part, byPlace, func(r *corev1.SaveYearPartRequest) {
				r.Places, r.RowVersion = []*corev1.SchoolPlace{{SiteId: e.lernwil}}, e.part("Karin Tobler", part).Kept.RowVersion
			})
			nothing("Miriam Hofer")
		})
	}
}
