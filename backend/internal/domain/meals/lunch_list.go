package meals

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The lunch list (*Anmeldungen Mittagessen*, slice 7B.7; REQ-CUST-OPS-021; UJ-03.S88, S89). A day asks the function of the kitchen list who eats
// (eating), so the two never differ; the week shows what is registered. Who is at the school at midday is asked of core/onsite: a child who is there
// without a lunch brings her own food.

// LunchListService implements LunchListService.
type LunchListService struct {
	mealsv1.UnimplementedLunchListServiceServer
	*Service
	Onsite *onsite.Hooks
	Duty   *duty.Hooks
}

// listed is somebody who eats, or who brings her own food, on a day of the list.
type listed struct {
	guest
	id, level string
	entry     onsite.Entry
	noMidday  bool
}

// listDay is a day of the list for one site or all.
type listDay struct {
	day      time.Time
	served   bool
	portions int
	eat, own []listed
	// shown are the names of everybody of the day before a search.
	shown map[string]string
}

// lunchList is what the page and the paper show.
type lunchList struct {
	rules    rules
	children map[string]map[string]people.ListedStudent // by day, then by ID
	levels   []settings.Level
	sites    []people.Ref
}

// openList reads what the days of the list need. The children are those of each day: one may begin, leave or change her level in the middle of a week.
func openList(ctx context.Context, tx pgx.Tx, days ...time.Time) (lunchList, error) {
	l := lunchList{children: map[string]map[string]people.ListedStudent{}}
	var err error
	if l.rules, err = readRules(ctx, tx, false); err != nil {
		return l, err
	}
	for _, day := range days {
		enrolled, err := people.EnrolledStudents(ctx, tx, day)
		if err != nil {
			return l, err
		}
		of := map[string]people.ListedStudent{}
		for _, c := range enrolled {
			of[c.ID] = c
		}
		l.children[iso(day)] = of
	}
	if l.sites, err = people.Sites(ctx, tx); err != nil {
		return l, err
	}
	l.levels, err = settings.ReadLevels(ctx, tx)
	return l, err
}

// schoolWeek are the five weekdays from a Monday on.
func schoolWeek(monday time.Time) (out []time.Time) {
	for i := range 5 {
		out = append(out, monday.AddDate(0, 0, i))
	}
	return out
}

// real is a day of a site ("" is all) as it is: who eats by the kitchen's own function, and who is there without a lunch.
func (s LunchListService) real(ctx context.Context, tx pgx.Tx, l lunchList, now, day time.Time, siteID string) (listDay, error) {
	out := listDay{day: day}
	calendar, err := readCalendar(ctx, tx)
	if err != nil {
		return out, err
	}
	out.served = l.rules.serves(calendar, siteID, day)
	guests, err := s.eating(ctx, tx, l.rules, calendar, now, day)
	if err != nil {
		return out, err
	}
	there, err := s.Onsite.On(ctx, tx, now, day)
	if err != nil {
		return out, err
	}
	usual, err := s.Onsite.Usual(ctx, tx, day)
	if err != nil {
		return out, err
	}
	l.fill(&out, guests, there, usual, true)
	return out.at(siteID), nil
}

// registered is a day of a site ("" is all) as the weeks alone say it: the subscriptions, whatever is cancelled or added and whether the day has school or not.
func (s LunchListService) registered(ctx context.Context, tx pgx.Tx, l lunchList, day time.Time, siteID string) (listDay, error) {
	out := listDay{day: day, served: slices.ContainsFunc(l.rules.Sites, func(x site) bool { return (siteID == "" || x.ID == siteID) && x.on(day).Has(day) })}
	guests, err := subscribed(ctx, tx, day)
	if err != nil {
		return out, err
	}
	guests = slices.DeleteFunc(guests, func(g guest) bool { return !l.rules.served(g.Site, day).Has(day) })
	there, err := s.Onsite.Usual(ctx, tx, day)
	if err != nil {
		return out, err
	}
	l.fill(&out, guests, there, there, false)
	return out.at(siteID), nil
}

// fill sorts the day: who eats with what stands beside her name, and the children who are there at midday without a lunch. Whoever eats is there at midday
// (presence), so whether her week holds the midday is asked of the usual day.
func (l lunchList) fill(out *listDay, guests []guest, there, usual onsite.Day, notes bool) {
	begin, end := there.Times.Window(settings.Midday)
	atMidday := func(x onsite.Stay) bool { return x.From < end && x.Until > begin }
	known := map[string]onsite.Somebody{}
	for _, p := range there.People {
		if p.Kind == onsite.Child {
			known[p.ID] = p
		}
	}
	planned := map[string]bool{}
	for _, p := range usual.People {
		planned[p.ID] = slices.ContainsFunc(p.Stays, atMidday)
	}
	eats := map[string]bool{}
	for i, g := range guests {
		x := listed{guest: g, id: cmp.Or(g.StudentID, g.PersonID, g.VisitID, "guest")}
		x.Site = l.rules.place(g.Site)
		if g.StudentID != "" {
			eats[g.StudentID] = true
			p, ok := known[g.StudentID]
			x.level = l.children[iso(out.day)][g.StudentID].LevelID
			x.noMidday = there.Times.HasMidday() && !planned[g.StudentID]
			if ok && notes {
				x.entry = noted(p, begin, end)
			}
		}
		if g.Kind == mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_GUEST {
			x.id += strconv.Itoa(i)
		}
		out.eat = append(out.eat, x)
	}
	for id, p := range known {
		i := slices.IndexFunc(p.Stays, func(x onsite.Stay) bool { return x.State == onsite.Here && atMidday(x) })
		if eats[id] || i < 0 || begin == end {
			continue
		}
		x := listed{guest: guest{FirstName: p.First, LastName: p.Last, Site: l.rules.place(p.Stays[i].SiteID), StudentID: id}, id: id, level: p.Stays[i].LevelID}
		if notes {
			x.entry = noted(p, begin, end)
		}
		out.own = append(out.own, x)
	}
}

// noted is what stands beside the name of a child on a day: away with the school at midday, or absent for a part of the day.
func noted(p onsite.Somebody, begin, end string) (e onsite.Entry) {
	for i, x := range p.Stays {
		switch {
		case x.State == onsite.Trip && x.From < end && x.Until > begin:
			return onsite.Entry{Why: onsite.OnTrip}
		case x.State != onsite.Gone:
		case i == 0:
			e.Why, e.From = onsite.Partly, x.Until
		case i == len(p.Stays)-1:
			e.Why, e.Until = onsite.Partly, x.From
		case e.Why == onsite.Plain:
			e = onsite.Entry{Why: onsite.Between, From: x.From, Until: x.Until}
		}
	}
	return e
}

// at narrows a day to a site; "" is all.
func (d listDay) at(siteID string) listDay {
	elsewhere := func(x listed) bool { return siteID != "" && x.Site != siteID }
	d.eat, d.own = slices.DeleteFunc(slices.Clone(d.eat), elsewhere), slices.DeleteFunc(slices.Clone(d.own), elsewhere)
	d.portions = len(d.eat)
	return d
}

// found is a day with whom a search left; the number of portions is theirs then.
func (d listDay) found(search lists.Search) listDay {
	if !search.On() {
		return d
	}
	// The names stay as the page shows them: two who read alike are told apart also when only one of them is found.
	d.shown = d.names()
	id := func(x listed) string { return x.id }
	d.eat, d.own = lists.Found(search, d.eat, id), lists.Found(search, d.own, id)
	d.portions = len(d.eat)
	return d
}

// names are the names of a day: first name and initial, or both whole where two would read alike; of a guest what the kitchen reads.
func (d listDay) names() map[string]string {
	if d.shown != nil {
		return d.shown
	}
	var v onsite.View
	for _, x := range slices.Concat(d.eat, d.own) {
		if x.Kind != mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_GUEST {
			v.Here = append(v.Here, onsite.Entry{Somebody: onsite.Somebody{ID: x.id, First: x.FirstName, Last: x.LastName}})
		}
	}
	out := v.Names()
	for _, x := range d.eat {
		if x.Kind == mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_GUEST {
			out[x.id] = x.Name
		}
	}
	return out
}

// listGroup is a group of the list.
type listGroup struct {
	kind  mealsv1.LunchGroupKind
	level settings.Level
	list  []listed
}

// groups are the children by level in the order of the school, then those without one, then the staff, the guests and the visits; with a level only its
// children. Each is sorted by the name that is shown.
func (l lunchList) groups(d listDay, names map[string]string, levelID string) (out []listGroup) {
	add := func(g listGroup, is func(x listed) bool) {
		for _, x := range d.eat {
			if is(x) {
				g.list = append(g.list, x)
			}
		}
		if len(g.list) > 0 {
			byName(g.list, names)
			out = append(out, g)
		}
	}
	for _, v := range append(slices.Clone(l.levels), settings.Level{}) {
		if levelID == "" || v.ID == levelID {
			add(listGroup{kind: mealsv1.LunchGroupKind_LUNCH_GROUP_KIND_LEVEL, level: v}, func(x listed) bool { return x.StudentID != "" && x.level == v.ID })
		}
	}
	if levelID != "" {
		return out
	}
	for _, k := range []struct {
		group mealsv1.LunchGroupKind
		kind  mealsv1.KitchenGuestKind
	}{{mealsv1.LunchGroupKind_LUNCH_GROUP_KIND_STAFF, mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_STAFF},
		{mealsv1.LunchGroupKind_LUNCH_GROUP_KIND_GUESTS, mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_GUEST},
		{mealsv1.LunchGroupKind_LUNCH_GROUP_KIND_VISITS, mealsv1.KitchenGuestKind_KITCHEN_GUEST_KIND_VISITOR}} {
		add(listGroup{kind: k.group}, func(x listed) bool { return x.Kind == k.kind })
	}
	return out
}

func byName(list []listed, names map[string]string) {
	slices.SortStableFunc(list, func(a, b listed) int {
		return cmp.Or(strings.Compare(people.Sorted(names[a.id]), people.Sorted(names[b.id])), strings.Compare(a.id, b.id))
	})
}

// ownFood are the children with their own food, by name.
func (d listDay) ownFood(names map[string]string, levelID string) []listed {
	out := slices.DeleteFunc(slices.Clone(d.own), func(x listed) bool { return levelID != "" && x.level != levelID })
	byName(out, names)
	return out
}

// numbers says whether the reader reads numbers of the site: whoever does not see everybody there gets none, on any day, and who gives them
// (REQ-CUST-SAFE-012).
func (s LunchListService) numbers(ctx context.Context, tx pgx.Tx, p session.Principal, now, day time.Time, siteID string) (hidden bool, ask string, err error) {
	kept := people.LeftOut(ctx)
	if len(kept) == 0 {
		return false, "", nil
	}
	today := dayOf(now)
	closed, err := onsite.SitesOf(ctx, tx, kept, today, day)
	if err != nil || !(closed[siteID] || siteID == "" && len(closed) > 0) {
		return false, "", err
	}
	if siteID == "" {
		for id := range closed {
			siteID = max(siteID, id)
		}
	}
	d, err := s.Onsite.On(ctx, tx, now, today)
	if err != nil {
		return true, "", err
	}
	ask, err = onsite.WhoCounts(ctx, tx, now, d, siteID, now.In(clock.Zurich).Format("15:04"), p.UserID)
	return true, ask, err
}

// weekOf is the Monday of the week of the day; from Saturday on that of the next week when no day was asked for.
func weekOf(day time.Time, asked bool) time.Time {
	if !asked && isoWeekday(day) > 5 {
		day = day.AddDate(0, 0, 7)
	}
	return day.AddDate(0, 0, 1-isoWeekday(day))
}

// GetLunchList returns the list of a week or of a day.
func (s LunchListService) GetLunchList(ctx context.Context, req *mealsv1.GetLunchListRequest) (*mealsv1.GetLunchListResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	week := req.GetView() == mealsv1.LunchListView_LUNCH_LIST_VIEW_WEEK
	if !week && req.GetView() != mealsv1.LunchListView_LUNCH_LIST_VIEW_DAY {
		return nil, invalid("view")
	}
	var day time.Time
	if req.GetDay() != nil {
		var ok bool
		if day, ok = parseDay(req.GetDay()); !ok {
			return nil, invalid("day")
		}
	}
	out := &mealsv1.GetLunchListResponse{}
	err = s.read(ctx, "reading the lunch list", func(tx pgx.Tx, now time.Time) error {
		asked := !day.IsZero()
		if !asked {
			day = dayOf(now)
		}
		if week {
			day = weekOf(day, asked)
		}
		days := []time.Time{day}
		if week {
			days = schoolWeek(day)
		}
		l, err := openList(ctx, tx, days...)
		if err != nil {
			return err
		}
		out.Day, out.Today = wireDay(day), wireDay(dayOf(now))
		l.places(out)
		siteID, levelID := req.GetSiteId(), req.GetLevelId()
		if req.GetKept() {
			scope, err := lists.Reader{Now: now, Duty: s.Duty}.ScopeOf(ctx, tx, p.UserID, lists.ListLunch)
			if err != nil {
				return err
			}
			siteID, levelID = scope.SiteID, scope.LevelID
			if !l.knows(siteID) || len(l.sites) < 2 {
				siteID = ""
			}
			if !slices.ContainsFunc(out.Pairs, func(x *mealsv1.LunchPair) bool { return x.LevelId == levelID && (siteID == "" || x.SiteId == siteID) }) || len(out.Levels) < 2 {
				levelID = ""
			}
		} else if !l.knows(siteID) {
			return invalid("site_id")
		}
		out.SiteId, out.LevelId = siteID, levelID
		if out.NoNumbers, out.AskName, err = s.numbers(ctx, tx, p, now, day, siteID); err != nil {
			return err
		}
		out.Hints = !week && authz.Allow(subject(p), authz.ActionLunchHints)
		w := listWriter{list: l, office: p.Roles&authz.Office != 0, levelID: levelID, numbers: !out.NoNumbers}
		if out.Hints {
			if err := w.hints(ctx, tx, p, dayOf(now), day); err != nil {
				return err
			}
		}
		if !week {
			d, err := s.real(ctx, tx, l, now, day, siteID)
			out.Days = append(out.Days, w.day(d))
			return err
		}
		for _, day := range days {
			d, err := s.registered(ctx, tx, l, day, siteID)
			if err != nil {
				return err
			}
			out.Days = append(out.Days, w.day(d))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (l lunchList) knows(siteID string) bool {
	return siteID == "" || slices.ContainsFunc(l.sites, func(s people.Ref) bool { return s.ID == siteID })
}

// places are what the filter offers: every site, and the levels that the children have, with where.
func (l lunchList) places(out *mealsv1.GetLunchListResponse) {
	type pair struct{ site, level string }
	has := map[pair]bool{}
	levels := map[string]bool{}
	for _, of := range l.children {
		for _, c := range of {
			has[pair{c.SiteID, c.LevelID}], levels[c.LevelID] = true, true
		}
	}
	for _, s := range l.sites {
		out.Sites = append(out.Sites, &mealsv1.LunchPlace{Id: s.ID, Name: s.Name})
	}
	for _, v := range l.levels {
		if levels[v.ID] {
			out.Levels = append(out.Levels, &mealsv1.LunchPlace{Id: v.ID, Name: v.Name})
		}
	}
	pairs := make([]pair, 0, len(has))
	for p := range has {
		pairs = append(pairs, p)
	}
	slices.SortFunc(pairs, func(a, b pair) int { return cmp.Or(cmp.Compare(a.site, b.site), cmp.Compare(a.level, b.level)) })
	for _, p := range pairs {
		out.Pairs = append(out.Pairs, &mealsv1.LunchPair{SiteId: p.site, LevelId: p.level})
	}
}

// listWriter puts a day into the answer.
type listWriter struct {
	list            lunchList
	office, numbers bool
	levelID         string
	// tags are nil for a reader without hints; own are her own children, of whom she reads what she reads as a guardian.
	tags   map[string][]diet.Tag
	flag   map[string]bool
	served map[string]dish
	own    map[string]bool
}

// hints reads the tags of all children with a consent.
func (w *listWriter) hints(ctx context.Context, tx pgx.Tx, p session.Principal, today, day time.Time) error {
	ids := slices.Collect(maps.Keys(w.list.children[iso(day)]))
	var err error
	if w.tags, err = diet.Consented(ctx, tx, ids); err != nil {
		return err
	}
	if w.flag, err = diet.Flagged(ctx, tx, ids); err != nil {
		return err
	}
	if w.own, err = people.OwnChildren(ctx, tx, today, p.UserID); err != nil {
		return err
	}
	dishes, err := readDishes(ctx, tx, day, day, true)
	w.served = map[string]dish{}
	for _, d := range dishes {
		w.served[d.Menu] = d
	}
	return err
}

func (w *listWriter) person(x listed, names map[string]string) *mealsv1.LunchPerson {
	out := &mealsv1.LunchPerson{Id: x.id, Name: names[x.id], SiteId: x.Site, From: x.entry.From, Until: x.entry.Until, NoMidday: w.office && x.noMidday}
	switch x.entry.Why {
	case onsite.OnTrip:
		out.Note = mealsv1.LunchNote_LUNCH_NOTE_AWAY
	case onsite.Partly:
		out.Note = mealsv1.LunchNote_LUNCH_NOTE_PARTLY
	case onsite.Between:
		out.Note = mealsv1.LunchNote_LUNCH_NOTE_GONE
	}
	if w.served == nil || w.own[x.StudentID] {
		return out
	}
	out.Menu = wireMenu(x.Menu)
	out.Tags = tags(w.tags[x.StudentID], w.served[x.Menu])
	if w.flag[x.StudentID] {
		out.Tags = append(out.Tags, &mealsv1.KitchenTag{State: mealsv1.KitchenTagState_KITCHEN_TAG_STATE_ASK_PARENTS})
	}
	return out
}

func (w *listWriter) day(d listDay) *mealsv1.LunchDay {
	names := d.names()
	out := &mealsv1.LunchDay{Day: wireDay(d.day), Served: d.served}
	if w.numbers {
		out.Portions = int32(d.portions)
	}
	for _, g := range w.list.groups(d, names, w.levelID) {
		o := &mealsv1.LunchGroup{Kind: g.kind, LevelId: g.level.ID, Name: g.level.Name}
		for _, x := range g.list {
			o.People = append(o.People, w.person(x, names))
		}
		out.Groups = append(out.Groups, o)
	}
	for _, x := range d.ownFood(names, w.levelID) {
		out.OwnFood = append(out.OwnFood, w.person(x, names))
	}
	return out
}

// bytesPerPiece is how much of a file one message carries.
const bytesPerPiece = 128 << 10

// ExportLunchWeek is the week of a site on paper.
func (s LunchListService) ExportLunchWeek(req *mealsv1.ExportLunchWeekRequest, stream grpc.ServerStreamingServer[mealsv1.ExportLunchWeekResponse]) error {
	ctx := stream.Context()
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	day, ok := parseDay(req.GetDay())
	if !ok {
		return invalid("day")
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return err
	}
	now := s.clock.Now()
	var name string
	var file []byte
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		monday := weekOf(day, true)
		l, err := openList(ctx, tx, schoolWeek(monday)...)
		if err != nil {
			return err
		}
		if !l.knows(req.GetSiteId()) {
			return invalid("site_id")
		}
		paper := lunchWeek{list: l, monday: monday, levelID: req.GetLevelId(), search: search}
		if i := slices.IndexFunc(l.sites, func(x people.Ref) bool { return x.ID == req.GetSiteId() }); i >= 0 {
			paper.site = l.sites[i].Name
		}
		if paper.look, err = lists.ReadLook(ctx, tx, now, p.UserID); err != nil {
			return err
		}
		if paper.noNumbers, paper.ask, err = s.numbers(ctx, tx, p, now, monday, req.GetSiteId()); err != nil {
			return err
		}
		for _, day := range schoolWeek(monday) {
			d, err := s.registered(ctx, tx, l, day, req.GetSiteId())
			if err != nil {
				return err
			}
			paper.days = append(paper.days, d.found(search))
		}
		// A search that finds nobody gives no empty paper.
		if search.On() && !slices.ContainsFunc(paper.days, func(d listDay) bool { return len(d.eat)+len(d.own) > 0 }) {
			return refused("empty")
		}
		name, file = paper.name(), paper.render()
		what := map[string]any{"site": paper.site, "week": iso(monday)}
		if search.On() {
			what["searched"] = true
		}
		after, err := json.Marshal(what)
		if err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.LunchWeekPrinted, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "lunch_week", After: string(after)})
	})
	if err != nil {
		return s.done("exporting the week of the lunch", err)
	}
	for piece := range slices.Chunk(file, bytesPerPiece) {
		if err := stream.Send(&mealsv1.ExportLunchWeekResponse{FileName: name, Data: piece}); err != nil {
			return err
		}
	}
	return nil
}

var _ mealsv1.LunchListServiceServer = LunchListService{}
