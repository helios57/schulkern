package meals_test

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// The lunch list (slice 7B.7; REQ-CUST-OPS-021; UJ-03.S88, S89).

const (
	claudia = "claudia.schmid@example.ch"
	inWeek  = mealsv1.LunchListView_LUNCH_LIST_VIEW_WEEK
	onDay   = mealsv1.LunchListView_LUNCH_LIST_VIEW_DAY
)

// away says who is absent, as the feature absences does.
type away struct{ list []presence.Span }

func (a *away) Away(_ context.Context, _ presence.Querier, first, last time.Time, _ []string) (out []presence.Span, err error) {
	for _, s := range a.list {
		if !s.Day.Before(first) && !s.Day.After(last) {
			out = append(out, s)
		}
	}
	return out, nil
}

// board is the lunch with two sites on Tuesday 2027-01-12, 07:00: the 5./6. Klasse and the OS at Lernwil, the others at Spielhausen.
type board struct {
	*lunch
	absent               *away
	lists                meals.LunchListService
	lernwil, spielhausen string
	home                 string // the child whose week has no midday
}

func newBoard(t *testing.T) *board {
	t.Helper()
	b := &board{lunch: newLunch(t), absent: &away{}}
	b.clock.Set(at(2027, 1, 12, 7, 0))
	b.spielhausen = b.one(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	b.lernwil = b.one(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	b.exec(`UPDATE classes SET site_id = CASE WHEN name IN ('Basisstufe', '3./4. Klasse') THEN $1::uuid ELSE $2::uuid END`, b.spielhausen, b.lernwil)
	hooks := &presence.Hooks{}
	hooks.AddSource(b.absent)
	hooks.SetLunch(meals.Lunching)
	hooks.SetMiddays(func(context.Context, presence.Querier, time.Time, []string) (func(string) (bool, bool), error) {
		return func(id string) (bool, bool) { return id != b.home, true }, nil
	})
	b.svc = b.svc.WithPresence(hooks)
	b.lists = meals.LunchListService{Service: b.svc, Onsite: onsite.NewHooks(hooks), Duty: &duty.Hooks{}}
	return b
}

func (b *board) signUp(name string, menu mealsv1.MealMenu, weekdays ...int32) string {
	b.t.Helper()
	id := b.one(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
	b.subscribe(b.as(andrea), id, &mealsv1.MealPlan{Weekdays: weekdays, Menu: menu, Period: mealsv1.MealPeriod_MEAL_PERIOD_YEAR, FirstDay: day(2027, 1, 12)})
	return id
}

func (b *board) list(ctx context.Context, req *mealsv1.GetLunchListRequest) *mealsv1.GetLunchListResponse {
	b.t.Helper()
	out, err := b.lists.GetLunchList(ctx, req)
	if err != nil {
		b.t.Fatal(err)
	}
	return out
}

// kitchen is how many eat on a day by the kitchen list.
func (b *board) kitchen(d *commonv1.LocalDate, site string) int32 {
	b.t.Helper()
	out, err := b.svc.GetKitchenDay(b.as(elena), &mealsv1.GetKitchenDayRequest{Day: d, SiteId: site})
	if err != nil {
		b.t.Fatal(err)
	}
	return int32(len(out.Guests))
}

func (b *board) visit(name string, eats bool, d string) {
	b.t.Helper()
	b.exec(`INSERT INTO visits (first_name, last_name, day, site_id, parts, eats, updated_at) VALUES ($1, 'Wenger', $2::date, $3::uuid, B'111', $4, '2027-01-01')`,
		name, d, b.lernwil, eats)
}

// lines are the groups of a day with their names, then the children with their own food.
func lines(d *mealsv1.LunchDay) (out []string) {
	for _, g := range d.Groups {
		out = append(out, strings.TrimPrefix(g.Kind.String(), "LUNCH_GROUP_KIND_")+" "+g.Name+": "+strings.Join(namesOf(g.People), ", "))
	}
	return out
}

func namesOf(people []*mealsv1.LunchPerson) (out []string) {
	for _, p := range people {
		out = append(out, p.Name)
	}
	return out
}

func TestLunchList_dayAndWeek(t *testing.T) {
	b := newBoard(t)
	b.signUp("Emma Vogel", veg, 2)
	ben := b.signUp("Ben Kaufmann", std, 2)
	jonas := b.signUp("Jonas Flury", std, 2)
	mia := b.signUp("Mia Roth", std, 2)
	leo := b.signUp("Leo Keller", std, 2)
	if err := b.weekly(andrea, b.user(lukas), day(2027, 1, 12), 2); err != nil {
		t.Fatal(err)
	}
	b.exec(`UPDATE staff_subscriptions SET site_id = $1::uuid`, b.lernwil)
	b.visit("Sara", true, "2027-01-12")
	b.visit("Urs", false, "2027-01-12")
	tuesday := presence.Span{Day: time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC), Halves: presence.Whole, Why: presence.Absent}
	gone := tuesday
	gone.StudentID = jonas
	trip := tuesday
	trip.StudentID, trip.Why = ben, presence.OutWithSchool
	b.absent.list = []presence.Span{gone}
	if err := b.cancel(b.as(andrea), mia, day(2027, 1, 12)); err != nil {
		t.Fatal(err)
	}

	got := b.list(b.as(lukas), &mealsv1.GetLunchListRequest{View: onDay, SiteId: b.lernwil})
	d := got.Days[0]
	if text := strings.Join(lines(d), "; "); text != "LEVEL Primarschule: Ben K., Emma V.; STAFF : Lukas M.; VISITS : Sara W." || d.Portions != 4 || !d.Served {
		t.Errorf("the day: %s, %d portions", text, d.Portions)
	}
	if own := namesOf(d.OwnFood); !slices.Contains(own, "Mia R.") || slices.Contains(own, "Jonas F.") || slices.Contains(own, "Leo K.") {
		t.Errorf("their own food: %v", own)
	}
	if total := b.kitchen(day(2027, 1, 12), b.lernwil); total != d.Portions {
		t.Errorf("the kitchen cooks %d, the list says %d", total, d.Portions)
	}
	// The week is what is registered: Jonas and Mia stand in it, the visit does not.
	week := b.list(b.as(lukas), &mealsv1.GetLunchListRequest{View: inWeek, SiteId: b.lernwil})
	if text := strings.Join(lines(week.Days[1]), "; "); len(week.Days) != 5 || text != "LEVEL Primarschule: Ben K., Emma V.; LEVEL Orientierungsschule: Jonas F., Mia R.; STAFF : Lukas M." || week.Days[1].Portions != 5 {
		t.Errorf("the week: %s", text)
	}
	if !proto.Equal(week.Day, day(2027, 1, 11)) || week.Days[0].Portions != 0 || len(week.Days[0].OwnFood) == 0 {
		t.Errorf("Monday: %v", week.Days[0])
	}
	// With a level only its children stand there; the portions stay those of the site.
	os := got.Levels[slices.IndexFunc(got.Levels, func(p *mealsv1.LunchPlace) bool { return p.Name == "Primarschule" })].Id
	if x := b.list(b.as(lukas), &mealsv1.GetLunchListRequest{View: onDay, SiteId: b.lernwil, LevelId: os}).Days[0]; len(x.Groups) != 1 || x.Portions != 4 {
		t.Errorf("one level: %v", lines(x))
	}

	// Menus and tags are for the kitchen and the care staff alone, and only on the day.
	for who, reads := range map[string]bool{elena: true, claudia: true, lukas: false, karin: false, andrea: false} {
		a := b.list(b.as(who), &mealsv1.GetLunchListRequest{View: onDay, SiteId: b.lernwil})
		text := a.String()
		if a.Hints != reads || strings.Contains(text, "tags:") != reads || strings.Contains(text, "menu:") != reads {
			t.Errorf("%s reads %s", who, text)
		}
		if w := b.list(b.as(who), &mealsv1.GetLunchListRequest{View: inWeek}); w.Hints || strings.Contains(w.String(), "tags:") {
			t.Errorf("%s reads hints in the week", who)
		}
	}
	b.exec(`UPDATE student_diet_tags SET revoked_at = '2026-11-02T09:00:00Z', life_threatening = false`)
	if a := b.list(b.as(elena), &mealsv1.GetLunchListRequest{View: onDay}); strings.Contains(a.String(), "tags:") {
		t.Error("a tag without a consent")
	}

	// A child whose week has no midday eats all the same; the office reads it, nobody else.
	b.home = ben
	for who, reads := range map[string]bool{andrea: true, karin: true, lukas: false, elena: false} {
		for _, v := range []mealsv1.LunchListView{onDay, inWeek} {
			if text := b.list(b.as(who), &mealsv1.GetLunchListRequest{View: v, SiteId: b.lernwil}).String(); strings.Contains(text, "no_midday:") != reads {
				t.Errorf("%s, %s: the midday that is not in the week: %t", who, v, !reads)
			}
		}
	}
	b.home = ""

	// Whoever is out with the school, comes later or goes earlier stands there with it.
	early, late := tuesday, tuesday
	early.StudentID, early.Halves = leo, presence.Halves{Afternoon: true}
	late.StudentID, late.Halves = mia, presence.Halves{Morning: true}
	b.absent.list = []presence.Span{trip, early, late}
	notes := map[string]mealsv1.LunchNote{}
	for _, x := range b.list(b.as(andrea), &mealsv1.GetLunchListRequest{View: onDay}).Days {
		for _, g := range x.Groups {
			for _, p := range g.People {
				notes[p.Name] = p.Note
			}
		}
		for _, p := range x.OwnFood {
			notes[p.Name] = p.Note
		}
	}
	if notes["Leo K."] != mealsv1.LunchNote_LUNCH_NOTE_PARTLY || notes["Mia R."] != mealsv1.LunchNote_LUNCH_NOTE_PARTLY || notes["Ben K."] != mealsv1.LunchNote_LUNCH_NOTE_AWAY || notes["Emma V."] != 0 {
		t.Errorf("the notes: %v", notes)
	}

	// A day without lunch has nobody.
	if x := b.list(b.as(lukas), &mealsv1.GetLunchListRequest{View: onDay, Day: day(2027, 1, 16)}).Days[0]; x.Served || len(x.Groups) != 0 || x.Portions != 0 {
		t.Errorf("a Saturday: %v", x)
	}
	for _, c := range []struct {
		req  *mealsv1.GetLunchListRequest
		want string
	}{{&mealsv1.GetLunchListRequest{}, "view"}, {&mealsv1.GetLunchListRequest{View: onDay, Day: day(2027, 2, 30)}, "day"}, {&mealsv1.GetLunchListRequest{View: onDay, SiteId: key()}, "site_id"}} {
		_, err := b.lists.GetLunchList(b.as(lukas), c.req)
		want(t, c.want, err, codes.InvalidArgument, c.want)
	}
}

// The page opens with what the person chose last, and on a weekend with the week to come.
func TestLunchList_keptChoice(t *testing.T) {
	b := newBoard(t)
	keep := func(site, level string) {
		b.exec(`INSERT INTO contact_list_scopes (user_id, list, site_id, level_id, updated_at) VALUES ($1::uuid, 'LUNCH', nullif($2, '')::uuid, nullif($3, '')::uuid, '2027-01-12')
			ON CONFLICT (user_id, list) DO UPDATE SET site_id = excluded.site_id, level_id = excluded.level_id`, b.user(karin), site, level)
	}
	open := func() *mealsv1.GetLunchListResponse {
		t.Helper()
		return b.list(b.as(karin), &mealsv1.GetLunchListRequest{View: inWeek, Kept: true})
	}
	first := open()
	if first.SiteId != "" || first.LevelId != "" || len(first.Sites) != 2 || len(first.Levels) < 2 || len(first.Pairs) < 3 {
		t.Errorf("the first time: %v", first)
	}
	keep(b.lernwil, "")
	if a := open(); a.SiteId != b.lernwil {
		t.Errorf("she chose Lernwil: %v", a.SiteId)
	}
	level := first.Levels[0].Id
	keep("", level)
	if a := open(); a.LevelId != level {
		t.Errorf("she chose a level: %v", a.LevelId)
	}
	b.clock.Set(at(2027, 1, 16, 9, 0))
	if a := open(); !proto.Equal(a.Day, day(2027, 1, 18)) {
		t.Errorf("on a Saturday it opens on %v", a.Day)
	}
}

// On random days the number of the list is the kitchen's, at every site, whatever is registered, cancelled, added, away or announced.
func TestLunchList_countsAsTheKitchen(t *testing.T) {
	b := newBoard(t)
	r := rand.New(rand.NewPCG(7, 11))
	for _, name := range []string{"Emma Vogel", "Ben Kaufmann", "Jonas Flury", "Mia Roth", "Leo Keller", "Mael Wyss", "Lena Flückiger"} {
		id := b.signUp(name, std, []int32{1, 3, 5}[r.IntN(3)], 2, 4)
		for range 2 {
			d := 12 + r.IntN(18)
			if err := b.cancel(b.as(andrea), id, day(2027, 1, d)); err != nil && !strings.Contains(err.Error(), "no_meal") {
				t.Logf("cancelling: %v", err)
			}
			b.absent.list = append(b.absent.list, presence.Span{StudentID: id, Day: time.Date(2027, 1, 12+r.IntN(18), 0, 0, 0, 0, time.UTC),
				Halves: []presence.Halves{presence.Whole, {Morning: true}, {Afternoon: true}}[r.IntN(3)], Why: presence.Absent})
		}
	}
	if err := b.weekly(andrea, b.user(lukas), day(2027, 1, 12), 2, 4, 5); err != nil {
		t.Fatal(err)
	}
	b.visit("Sara", true, "2027-01-14")
	b.visit("Urs", true, "2027-01-16")
	most := int32(0)
	for d := 12; d < 30; d++ {
		for _, site := range []string{"", b.lernwil, b.spielhausen} {
			n := b.list(b.as(karin), &mealsv1.GetLunchListRequest{View: onDay, Day: day(2027, 1, d), SiteId: site}).Days[0].Portions
			if k := b.kitchen(day(2027, 1, d), site); k != n {
				t.Errorf("January %d, site %q: the kitchen cooks %d, the list says %d", d, site, k, n)
			}
			most = max(most, n)
		}
	}
	if most < 5 {
		t.Errorf("at most %d eat", most)
	}
}

type weekFile struct {
	grpc.ServerStream
	ctx  context.Context
	name string
	data []byte
}

func (f *weekFile) Context() context.Context { return f.ctx }
func (f *weekFile) Send(m *mealsv1.ExportLunchWeekResponse) error {
	f.name, f.data = m.FileName, append(f.data, m.Data...)
	return nil
}

func (b *board) paper(ctx context.Context, svc meals.LunchListService, site, level string) (string, string) {
	b.t.Helper()
	f := &weekFile{ctx: ctx}
	if err := svc.ExportLunchWeek(&mealsv1.ExportLunchWeekRequest{Day: day(2027, 1, 14), SiteId: site, LevelId: level}, f); err != nil {
		b.t.Fatal(err)
	}
	return f.name, string(pdftest.Plain(f.data))
}

func TestLunchList_paper(t *testing.T) {
	b := newBoard(t)
	b.signUp("Emma Vogel", veg, 2)
	b.signUp("Leo Keller", veg, 2)
	if err := b.weekly(andrea, b.user(lukas), day(2027, 1, 12), 2); err != nil {
		t.Fatal(err)
	}
	b.exec(`UPDATE staff_subscriptions SET site_id = $1::uuid`, b.lernwil)
	name, text := b.paper(b.as(karin), b.lists, b.lernwil, "")
	if name != "mittagessen-lernwil-2027-01-11.pdf" {
		t.Error(name)
	}
	for _, x := range []string{"Anmeldungen Mittagessen Lernwil", "Woche vom 11.01.2027", "Primarschule \\(1\\)", "Emma V.", "Betreuungsteam \\(1\\)", "Lukas M.", "2 Portionen", "Eigenes Essen \\(", "Vertraulich"} {
		if !strings.Contains(text, x) {
			t.Errorf("the paper has no %q", x)
		}
	}
	if strings.Contains(text, "Leo K.") || strings.Contains(strings.ToLower(text), "vegetarisch") || strings.Contains(text, "Milch") {
		t.Error("the paper shows the other site, or a hint")
	}
	if n := b.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'LUNCH_WEEK_PRINTED'`); n != "1" {
		t.Errorf("%s audit rows", n)
	}
	for _, c := range []struct {
		req  *mealsv1.ExportLunchWeekRequest
		want string
	}{{&mealsv1.ExportLunchWeekRequest{}, "day"}, {&mealsv1.ExportLunchWeekRequest{Day: day(2027, 1, 11), SiteId: key()}, "site_id"}} {
		want(t, c.want, b.lists.ExportLunchWeek(c.req, &weekFile{ctx: b.as(karin)}), codes.InvalidArgument, c.want)
	}
	// A search leaves the people it found, their number and the word in the head.
	week := b.list(b.as(karin), &mealsv1.GetLunchListRequest{View: inWeek, SiteId: b.lernwil, Day: day(2027, 1, 14)})
	var emma string
	for _, d := range week.Days {
		for _, g := range d.Groups {
			for _, x := range g.People {
				if x.Name == "Emma V." {
					emma = x.Id
				}
			}
		}
	}
	f := &weekFile{ctx: b.as(karin)}
	if err := b.lists.ExportLunchWeek(&mealsv1.ExportLunchWeekRequest{Day: day(2027, 1, 14), SiteId: b.lernwil, Search: &commonv1.ListSearch{Text: "emma", Ids: []string{emma}}}, f); err != nil {
		t.Fatal(err)
	}
	found := string(pdftest.Plain(f.data))
	for x, there := range map[string]bool{"Emma V.": true, "1 Portion": true, "Suche: \xab" + "emma\xbb": true, "Lukas M.": false, "Betreuungsteam": false, "2 Portionen": false} {
		if strings.Contains(found, x) != there {
			t.Errorf("the paper of a search: %q %v", x, !there)
		}
	}
	if got := b.one(`SELECT after_value FROM admin_audit_log WHERE action = 'LUNCH_WEEK_PRINTED' ORDER BY entry_id DESC LIMIT 1`); !strings.Contains(got, `"searched":true`) || strings.Contains(got, "emma") {
		t.Errorf("the trail of a search: %s", got)
	}
	want(t, "nobody found", b.lists.ExportLunchWeek(&mealsv1.ExportLunchWeekRequest{Day: day(2027, 1, 14), SiteId: b.lernwil, Search: &commonv1.ListSearch{Text: "niemand"}}, f), codes.FailedPrecondition, "empty")
	want(t, "a long search", b.lists.ExportLunchWeek(&mealsv1.ExportLunchWeekRequest{Day: day(2027, 1, 14), Search: &commonv1.ListSearch{Text: strings.Repeat("a", 101)}}, f), codes.InvalidArgument, "search")
	// With a level the number says that it is the whole site's.
	level := b.one(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	if _, text := b.paper(b.as(karin), b.lists, b.lernwil, level); !strings.Contains(text, "ganzer Standort") || strings.Contains(text, "Lukas M.") {
		t.Error("the paper of a level does not say whose the portions are")
	}
	// A weekday without lunch still says who is there with her own food, like the page.
	page := b.list(b.as(karin), &mealsv1.GetLunchListRequest{View: inWeek, SiteId: b.lernwil, Day: day(2027, 1, 14)})
	// A weekday the school does not serve says so; a big school takes several pages.
	b.exec(`INSERT INTO meal_weekdays (site_id, weekdays) VALUES ($1::uuid, 15)`, b.lernwil)
	before := strings.Count(func() string { _, x := b.paper(b.as(karin), b.lists, b.lernwil, ""); return x }(), "Eigenes Essen \\(")
	if on := len(slices.DeleteFunc(page.Days, func(d *mealsv1.LunchDay) bool { return len(d.OwnFood) == 0 })); before != on || on != 5 {
		t.Errorf("their own food stands on %d days of the page and %d of the paper", on, before)
	}
	b.exec(`WITH s AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) SELECT 'Kind' || n, 'Muster', 'de-CH', '2026-08-01', '2026-08-01' FROM generate_series(1, 150) n RETURNING student_id)
		INSERT INTO student_enrollments (student_id, class_id, active_period, grade) SELECT s.student_id, e.class_id, e.active_period, e.grade
		FROM s CROSS JOIN (SELECT e.* FROM student_enrollments e JOIN students x USING (student_id) WHERE x.last_name = 'Vogel' LIMIT 1) e`)
	if _, text := b.paper(b.as(karin), b.lists, b.lernwil, ""); strings.Count(text, "Vertraulich") < 2 || !strings.Contains(text, "Kind150 M.") || !strings.Contains(text, "Kein Mittagessen") {
		t.Errorf("a big school: %d pages", strings.Count(text, "Vertraulich"))
	}
}

// A pickup restriction names Claudia Schmid for Emma Vogel of Lernwil: she reads no name of Emma and no number for Lernwil, whether Emma eats or not
// (REQ-CUST-SAFE-012).
func TestLunchList_restricted(t *testing.T) {
	b := newBoard(t)
	b.signUp("Ben Kaufmann", std, 2)
	emma := b.one(`SELECT student_id::text FROM students WHERE first_name = 'Emma' AND last_name = 'Vogel'`)
	ctx := b.as(claudia)
	pool, guard := namedfx.Named(t, ctx, b.pool, b.clock, emma)
	hooks := &presence.Hooks{}
	hooks.AddSource(b.absent)
	svc := meals.LunchListService{Service: meals.NewService(pool, b.clock, quiet()).WithPresence(hooks), Onsite: onsite.NewHooks(hooks), Duty: &duty.Hooks{}}
	read := func(view mealsv1.LunchListView, site string) *mealsv1.GetLunchListResponse {
		t.Helper()
		req := &mealsv1.GetLunchListRequest{View: view, SiteId: site}
		out, err := svc.GetLunchList(guard(ctx, "/schulkern.meals.v1.LunchListService/GetLunchList", req), req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	paper := func() string {
		t.Helper()
		req := &mealsv1.ExportLunchWeekRequest{Day: day(2027, 1, 14), SiteId: b.lernwil}
		_, text := b.paper(guard(ctx, "/schulkern.meals.v1.LunchListService/ExportLunchWeek", req), svc, b.lernwil, "")
		return text
	}
	views := []mealsv1.LunchListView{onDay, inWeek}
	before := []*mealsv1.GetLunchListResponse{read(onDay, b.lernwil), read(inWeek, b.lernwil)}
	onPaper := paper()
	for i, a := range before {
		if !a.NoNumbers || a.AskName == "" || strings.Contains(a.String(), "Emma") || strings.Contains(a.String(), "portions:") {
			t.Errorf("view %d: %v", i, a)
		}
	}
	b.signUp("Emma Vogel", veg, 2)
	for i, v := range views {
		if a := read(v, b.lernwil); !proto.Equal(a, before[i]) {
			t.Errorf("view %d reads otherwise once Emma eats", i)
		}
	}
	if text := paper(); text != onPaper || strings.Contains(text, "Emma") || strings.Contains(text, "Portion") && !strings.Contains(text, "nicht in den Portionen") {
		t.Error("the paper says something of Emma")
	}
	if a := read(onDay, ""); !a.NoNumbers {
		t.Error("the whole school has numbers")
	}
	if a := read(onDay, b.spielhausen); a.NoNumbers || a.AskName != "" {
		t.Errorf("Spielhausen: %v", a)
	}
}

// A child who begins in the middle of the week stands in the week from then on under her level, and a level that begins with her is in the filter, so a
// remembered choice stays (REQ-CUST-GOV-050).
func TestLunchList_beginsInTheWeek(t *testing.T) {
	b := newBoard(t)
	b.signUp("Jonas Flury", std, 2, 4)
	// The whole level begins on Thursday.
	b.exec(`UPDATE student_enrollments SET active_period = daterange('2027-01-14', upper(active_period)) WHERE grade >= 9`)
	week := func(req *mealsv1.GetLunchListRequest) *mealsv1.GetLunchListResponse { return b.list(b.as(karin), req) }
	all := week(&mealsv1.GetLunchListRequest{View: inWeek, SiteId: b.lernwil})
	if a, c := strings.Join(lines(all.Days[1]), "; "), strings.Join(lines(all.Days[3]), "; "); a != "" || c != "LEVEL Orientierungsschule: Jonas F." {
		t.Errorf("Tuesday %q, Thursday %q", a, c)
	}
	i := slices.IndexFunc(all.Levels, func(p *mealsv1.LunchPlace) bool { return p.Name == "Orientierungsschule" })
	if i < 0 {
		t.Fatalf("the levels of the filter: %v", all.Levels)
	}
	b.exec(`INSERT INTO contact_list_scopes (user_id, list, site_id, level_id, updated_at) VALUES ($1::uuid, 'LUNCH', $2::uuid, $3::uuid, '2027-01-12')`, b.user(karin), b.lernwil, all.Levels[i].Id)
	if kept := week(&mealsv1.GetLunchListRequest{View: inWeek, Kept: true}); kept.LevelId != all.Levels[i].Id || len(lines(kept.Days[3])) != 1 {
		t.Errorf("the remembered level: %q", kept.LevelId)
	}
}

// Whoever reads the lunch list hears of everything that changes it: an absence of a child who brings her own food, and changed half-days. The event says that
// something changed and nothing else, because the lists of the team have readers who must not learn of whom or when.
func TestLunchList_live(t *testing.T) {
	b := newBoard(t)
	mia := b.one(`SELECT student_id::text FROM students WHERE first_name = 'Mia' AND last_name = 'Roth'`)
	heard := func(what string, do func(tx pgx.Tx) error) {
		t.Helper()
		b.exec(`DELETE FROM domain_events`)
		if err := pgx.BeginFunc(context.Background(), b.pool, do); err != nil {
			t.Fatal(err)
		}
		if got := b.one(`SELECT coalesce(string_agg(DISTINCT array_to_string(ARRAY(SELECT unnest(scopes) ORDER BY 1), ' ') || ' ' || length(payload), ', '), '') FROM domain_events WHERE type LIKE '%LunchListChanged'`); got != "care kitchen office teachers 0" {
			t.Errorf("%s: %q", what, got)
		}
		if got := b.one(`SELECT count(*)::text FROM domain_events WHERE type LIKE '%KitchenChanged' AND scopes <> '{kitchen}'`); got != "0" {
			t.Errorf("%s: the days of the kitchen reach others", what)
		}
	}
	tuesday := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)
	heard("an absence of a child with her own food", func(tx pgx.Tx) error {
		return b.svc.AbsenceChanged(context.Background(), tx, presence.AbsenceChanged{StudentID: mia, ActorUserID: b.user(karin), At: b.clock.Now(), Days: []presence.DayChange{{Day: tuesday, After: presence.Whole}}})
	})
	heard("changed half-days", func(tx pgx.Tx) error {
		return meals.HalfDays{}.HalfDaysChanged(context.Background(), tx, b.clock.Now(), b.user(karin), halfdays.Change{StudentID: mia, Locale: i18n.DeCH,
			Weeks: []halfdays.Week{{From: tuesday, To: tuesday.AddDate(0, 1, 0), Before: halfdays.All, After: halfdays.All}}})
	})
	heard("a cancelled lunch", func(pgx.Tx) error {
		return b.cancel(b.as(andrea), b.signUp("Emma Vogel", veg, 2), day(2027, 1, 12))
	})
}

// REQ-CUST-GOV-062: a lunch that goes on by the month meets a school year in preparation. On its first days nobody eats, the week names no child and no month is
// billed; once the year is released and she is enrolled, the list has her and the month its flat rate.
func TestLunchList_overAYearInPreparation(t *testing.T) {
	b := newBoard(t)
	b.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'MONTH']`)
	b.must(b.bills(flat(950), 2027, 2))
	b.subscribe(b.as(andrea), b.leo, tueThu(month, day(2027, 1, 14)))
	b.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	b.exec(`WITH y AS (SELECT academic_year_id FROM academic_years WHERE name = '2027/28') SELECT prepare_year(academic_year_id) FROM y`)
	b.goTo(2027, 8, 31)
	children := func(view mealsv1.LunchListView) (n int) {
		t.Helper()
		for _, d := range b.list(b.as(elena), &mealsv1.GetLunchListRequest{View: view, Day: day(2027, 8, 31)}).Days {
			for _, g := range d.Groups {
				if g.Kind == mealsv1.LunchGroupKind_LUNCH_GROUP_KIND_LEVEL {
					n += len(g.People)
				}
			}
			n += len(d.OwnFood)
		}
		return n
	}
	autumn := func() string {
		return b.one(`SELECT coalesce(string_agg(account_key || ' ' || amount_rappen, ', ' ORDER BY account_key), '') FROM billable_lines WHERE student_id = $1::uuid AND account_key LIKE 'FLAT:%' AND account_key >= 'FLAT:2027-08'`, b.leo)
	}
	if d, w, billed := children(onDay), children(inWeek), autumn(); d != 0 || w != 0 || billed != "" {
		t.Errorf("in preparation: %d on the day, %d in the week, billed %q", d, w, billed)
	}
	b.exec(`UPDATE academic_years SET released_at = '2027-08-31' WHERE name = '2027/28'`)
	b.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period)
		SELECT $1::uuid, class_id, 4, '[2027-08-16,2028-07-08)' FROM classes JOIN academic_years USING (academic_year_id) WHERE academic_years.name = '2027/28' ORDER BY classes.name LIMIT 1`, b.leo)
	b.settle()
	// In the week she eats on Tuesday and Thursday and brings her own food on the other three days.
	if d, w, billed := children(onDay), children(inWeek), autumn(); d != 1 || w != 5 || billed != "FLAT:2027-08 7500" {
		t.Errorf("released: %d on the day, %d in the week, billed %q", d, w, billed)
	}
}
