package daysheet

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The view *Team* of the day sheet (#565; REQ-CUST-GOV-100 to -103; UJ-17.S245 to S249, E245 to E248). It stores no sheet: who works comes from the staff
// plan (core/onsite), who is *nicht da* from the marks of this view (team_away_marks) and the absences of the plan, the offerings from the definition the children's view reads (view.offerings), the coachings from plans.CoachingsOn,
// the dates of the school from core/dates. This file works the day out; team_change.go enters substitutes, meetings and notes.

// TeamService implements TeamDayService.
type TeamService struct {
	epochsv1.UnimplementedTeamDayServiceServer
	sheet *Service
	run   command.Runner
}

// lesson is a duty of the day: an offering or a coaching with whoever holds it.
type lesson struct {
	id, title    string
	coaching     bool
	children     []string // first names, of a coaching
	grid, site   string   // site "" while neither the room nor the grid has one
	level        string
	starts, ends string
	colour       int32
	own          bool // of the grid and the site shown
	at           []int
	holders      []string
	subs         map[string]string // who stands in, by whom she stands in for (onsite.Person.ID)
	open         bool
	// special: an offering of a special day. decided: a decision of a special day says who stands in for the person, so it is changed there.
	special bool
	decided map[string]bool
	// personal is the student whose personal offering it is. unnamed: the reader may not know what it is, so the title is empty.
	personal string
	unnamed  bool
}

// acts reports whether the person holds the lesson on the day.
func (l *lesson) acts(id string) bool { return slices.Contains(l.actors(), id) }

// posts are the places of the lesson: its teachers or its coach, and whoever is no teacher of it any more but has a substitute on the day.
func (l *lesson) posts() []string {
	out := slices.Clone(l.holders)
	for _, id := range slices.Sorted(maps.Keys(l.subs)) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// actors are those who hold it on the day: at each place whoever stands in there, else the teacher herself.
func (l *lesson) actors() (out []string) {
	for _, id := range l.posts() {
		if sub := l.subs[id]; sub != "" {
			id = sub
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// placeOf is the place an entry in the row of the person is about: her own, or whom she stands in for; the first one without a person.
func (l *lesson) placeOf(id string) string {
	posts := l.posts()
	if i := slices.IndexFunc(posts, func(x string) bool { return x == id || id != "" && l.subs[x] == id }); i >= 0 {
		return posts[i]
	}
	if id == "" && len(posts) > 0 {
		return posts[0]
	}
	return ""
}

// people are all of them, there or not.
func (l *lesson) people() []string { return append(l.posts(), l.actors()...) }

// span is a time at which somebody is marked *nicht da*; no times is the whole day.
type span struct{ from, until string }

// team is the day as the page and the PDF read it.
type team struct {
	*view
	reader        session.Principal
	site, level   string
	sites, levels []*epochsv1.TeamPlace
	times         settings.SchoolDay
	adults        map[string]onsite.Adult
	planned       map[string]bool
	workers       []onsite.Person
	names         map[string]string
	full          map[string]string // first and last name
	marks         map[string][]span
	lessons       []*lesson
	dropped       []*lesson // of the place shown, and nobody is at a special day then any more
	dates         []dates.Date
	personNotes   map[string]noteRow
	note          noteRow
	rows          []string // Person.ID in the order of the page
	accounts      map[string]bool
	today         time.Time
	works         map[string]bool // who works at the school on the day (workers)
}

type noteRow struct {
	text    string
	version int64
}

// minute is the end of something without one: it takes the instant alone.
func minute(starts, ends string) string {
	if ends != "" {
		return ends
	}
	return starts + "~" // sorts right behind the start
}

func overlap(a, b, c, d string) bool { return a < d && c < b }

// weekdayFrom is the day, or the Monday after a weekend.
func weekdayFrom(day time.Time) time.Time {
	for weekdayOf(day) > 5 {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

// find resolves the request: the epoch, the day, the site, the level and their grid. ok is false while the school has no epoch.
func (s *TeamService) find(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *epochsv1.GetTeamDayRequest) (*team, bool, error) {
	t := &team{reader: p, today: catalog.Day(now)}
	v, found, err := s.sheet.when(ctx, tx, now, req.GetEpochId(), req.GetDate(), 0)
	if err != nil || !found {
		return nil, false, err
	}
	t.view = v
	if v.date.IsZero() {
		day := weekdayFrom(catalog.Day(now))
		if day.Before(v.epoch.First) || day.After(v.epoch.Last) {
			day = weekdayFrom(v.epoch.First)
		}
		v.date, v.weekday = day, weekdayOf(day)
	}
	r := &reader{ctx: ctx, db: tx}
	place := func(row pgx.CollectableRow) (*epochsv1.TeamPlace, error) {
		x := &epochsv1.TeamPlace{}
		return x, row.Scan(&x.Id, &x.Name)
	}
	t.sites = rows(r, `SELECT site_id::text, name FROM sites ORDER BY lower(name)`, place)
	t.levels = rows(r, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`, place)
	if r.err != nil {
		return nil, false, r.err
	}
	own, err := onsite.PlacesOf(ctx, tx, v.date, p.UserID)
	if err != nil {
		return nil, false, err
	}
	slices.SortStableFunc(own, func(a, b onsite.PlannedAt) int { return cmp.Compare(b2i(a.LevelID == ""), b2i(b.LevelID == "")) })
	if len(own) == 0 {
		own = []onsite.PlannedAt{{}}
	}
	if t.site, err = pick(t.sites, req.GetSiteId(), own[0].SiteID, "site"); err != nil {
		return nil, false, err
	}
	if t.level, err = pick(t.levels, req.GetLevelId(), own[0].LevelID, "level"); err != nil {
		return nil, false, err
	}
	// The grid of the place, by the rule that gives a child hers (student_grid_id).
	var gridID string
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT time_grid_id FROM time_grids WHERE (site_id IS NULL OR site_id::text = $1) AND (level_id IS NULL OR level_id::text = $2)
		ORDER BY (site_id IS NOT NULL AND level_id IS NOT NULL) DESC, (site_id IS NOT NULL) DESC, (level_id IS NOT NULL) DESC LIMIT 1), default_time_grid_id())::text`,
		t.site, t.level).Scan(&gridID); err != nil {
		return nil, false, err
	}
	return t, true, v.pickGrid(ctx, tx, now, gridID, p.UserID)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// pick is the place asked for, else the reader's own one, else the first.
func pick(list []*epochsv1.TeamPlace, asked, own, what string) (string, error) {
	has := func(id string) bool {
		return slices.ContainsFunc(list, func(x *epochsv1.TeamPlace) bool { return x.Id == id })
	}
	switch {
	case asked != "" && !isUUID(asked):
		return "", command.Invalid(what + "_id")
	case asked != "" && !has(command.Canonical(asked)):
		return "", command.Missing(what)
	case asked != "":
		return command.Canonical(asked), nil
	case has(own):
		return own, nil
	case len(list) > 0:
		return list[0].Id, nil
	}
	return "", nil
}

// lessonsOf are the offerings, those of a special day too, and the coachings of the day with whoever holds them. The offerings of the epoch and their holders
// are those of teacher_days, whoever stands in is in lesson_substitutes. In a command, whose tables hold every child, a personal offering of a child kept from
// the caller is not among them, as on the page (REQ-CUST-SAFE-012).
func lessonsOf(ctx context.Context, tx pgx.Tx, v *view, day time.Time) ([]*lesson, error) {
	offerings, err := v.offerings(ctx, tx)
	if err != nil {
		return nil, err
	}
	kept := people.KeptBack(ctx)
	offerings = slices.DeleteFunc(offerings, func(o offering) bool { return slices.Contains(kept, o.Personal) })
	r := &reader{ctx: ctx, db: tx}
	type holder struct {
		lesson, user string
		special      bool
	}
	holders := rows(r, `SELECT t.lesson_id::text, t.user_id::text, t.kind = 'SPECIAL' FROM teacher_days(NULL, $1::date, $1::date) t JOIN users u ON u.user_id = t.user_id
		WHERE NOT t.stands_in AND t.state IN ('HELD', 'COVERED') ORDER BY u.last_name COLLATE "und-x-icu", u.first_name, u.user_id`,
		func(row pgx.CollectableRow) (x holder, err error) { return x, row.Scan(&x.lesson, &x.user, &x.special) }, dateText(day))
	special := []string{}
	for _, x := range holders {
		if x.special && !slices.Contains(special, x.lesson) {
			special = append(special, x.lesson)
		}
	}
	// One of a special day belongs to the grid that a child of hers has on the day, and to every grid while it has no child (as on the sheet of the children).
	sites := map[string]string{}
	if len(special) > 0 {
		offerings = append(offerings, rows(r, `
			SELECT d.lesson_id::text, d.title, to_char(d.starts_at, 'HH24:MI'), to_char(d.ends_at, 'HH24:MI'), coalesce(d.site_id::text, ''),
			       CASE WHEN coalesce((SELECT bool_or(student_week_grid_id(s.student_id, $2::date)::text = $3) FROM student_lessons(NULL, $2::date, $2::date) s WHERE s.lesson_id = d.lesson_id), true)
			            THEN $3 ELSE '' END
			FROM lesson_details($1::uuid[]) d ORDER BY d.starts_at, d.lesson_id`, func(row pgx.CollectableRow) (o offering, err error) {
			var site string
			o.Special = true
			err = row.Scan(&o.ID, &o.Title, &o.Start, &o.End, &site, &o.Grid)
			sites[o.ID] = site
			return o, err
		}, special, dateText(day), v.grid.ID)...)
	}
	if r.err != nil {
		return nil, r.err
	}
	ids := make([]string, len(offerings))
	by := map[string]*lesson{}
	var out []*lesson
	for i, o := range offerings {
		l := &lesson{id: o.ID, title: o.Title, grid: o.Grid, starts: o.Start, ends: o.End, colour: o.colour(), special: o.Special, site: sites[o.ID], personal: o.Personal}
		l.at, _ = placed(o, v.grid.ID, v.windows)
		ids[i], by[o.ID] = o.ID, l
		out = append(out, l)
	}
	for _, x := range holders {
		if l := by[x.lesson]; l != nil {
			l.holders = append(l.holders, x.user)
		}
	}
	coachings, err := plans.CoachingsOn(ctx, tx, day)
	if err != nil {
		return nil, err
	}
	for _, c := range coachings {
		l := &lesson{id: c.ID, coaching: true, children: c.First, grid: c.Grid, starts: c.Starts, ends: c.Ends, colour: c.Colour, holders: []string{c.Coach}}
		for i, w := range v.windows {
			if overlap(l.starts, l.ends, w.Start, w.End) {
				l.at = append(l.at, i)
			}
		}
		by[c.ID] = l
		out = append(out, l)
	}
	for _, x := range rows(r, `SELECT o.offering_id::text, coalesce(coalesce(r.site_id, g.site_id)::text, ''), coalesce(g.level_id::text, '') FROM module_offerings o
		JOIN time_grids g ON g.time_grid_id = o.grid_id LEFT JOIN rooms r ON r.room_id = o.room_id WHERE o.offering_id = ANY($1::uuid[])
		UNION ALL SELECT a.appointment_id::text, coalesce(g.site_id::text, ''), coalesce(g.level_id::text, '') FROM coaching_appointments a
		JOIN time_grids g ON g.time_grid_id = a.grid_id WHERE a.first_day <= $2::date AND (a.last_day IS NULL OR a.last_day >= $2::date)`,
		func(row pgx.CollectableRow) (x [3]string, err error) { return x, row.Scan(&x[0], &x[1], &x[2]) }, ids, dateText(day)) {
		if l := by[x[0]]; l != nil {
			l.site, l.level = x[1], x[2]
		}
	}
	type standIn struct {
		lesson, replaced, person string
		special                  bool
	}
	for _, x := range rows(r, `SELECT lesson_id::text, replaced_id::text, person_id::text, special FROM lesson_substitutes WHERE day = $1::date`,
		func(row pgx.CollectableRow) (x standIn, err error) {
			return x, row.Scan(&x.lesson, &x.replaced, &x.person, &x.special)
		}, dateText(day)) {
		if l := by[x.lesson]; l != nil {
			if l.subs == nil {
				l.subs, l.decided = map[string]string{}, map[string]bool{}
			}
			l.subs[x.replaced], l.decided[x.replaced] = x.person, x.special
		}
	}
	return out, r.err
}

// load reads the day and works out who is on the page and what is open.
func (t *team) load(ctx context.Context, tx pgx.Tx) error {
	day := t.date
	list, err := onsite.Adults(ctx, tx, day, day, "")
	if err != nil {
		return err
	}
	t.adults = map[string]onsite.Adult{}
	for _, a := range list {
		t.adults[a.ID] = a
	}
	if t.planned, err = onsite.Planned(ctx, tx, day); err != nil {
		return err
	}
	if t.workers, err = onsite.WorkersOn(ctx, tx, day); err != nil {
		return err
	}
	t.works = map[string]bool{}
	for _, w := range t.workers {
		t.works[w.ID] = true
	}
	if t.times, err = settings.ReadDay(ctx, tx); err != nil {
		return err
	}
	if t.lessons, err = lessonsOf(ctx, tx, t.view, day); err != nil {
		return err
	}
	if t.dropped, err = t.stillDropped(ctx, tx); err != nil {
		return err
	}
	if err := t.unname(ctx, tx); err != nil {
		return err
	}
	if t.dates, err = dates.TeamOn(ctx, tx, day); err != nil {
		return err
	}
	if t.marks, err = awayMarks(ctx, tx, day, ""); err != nil {
		return err
	}
	r := &reader{ctx: ctx, db: tx}
	t.personNotes = map[string]noteRow{}
	type personNote struct {
		user string
		noteRow
	}
	for _, x := range rows(r, `SELECT user_id::text, note, row_version FROM team_person_notes WHERE day = $1::date`,
		func(row pgx.CollectableRow) (x personNote, err error) {
			return x, row.Scan(&x.user, &x.text, &x.version)
		}, dateText(day)) {
		t.personNotes[x.user] = x.noteRow
	}
	for _, x := range rows(r, `SELECT note, row_version FROM team_day_notes WHERE day = $1::date AND coalesce(site_id::text, '') = $2 AND coalesce(level_id::text, '') = $3`,
		func(row pgx.CollectableRow) (x noteRow, err error) { return x, row.Scan(&x.text, &x.version) }, dateText(day), t.site, t.level) {
		t.note = x
	}
	if r.err != nil {
		return r.err
	}
	for _, l := range t.lessons {
		// A grid of several sites and an offering without a room say nothing about where: it is where its people work then.
		l.own = l.grid == t.grid.ID && (l.site == t.site || t.site == "" ||
			l.site == "" && (len(l.holders) == 0 || slices.ContainsFunc(l.holders, func(id string) bool { return !t.elsewhere(id, l) })))
		posts := l.posts()
		l.open = l.own && len(posts) > 0 && !slices.ContainsFunc(posts, func(id string) bool { return t.filled(l, id) })
	}
	if err := t.name(ctx, tx); err != nil {
		return err
	}
	t.order()
	return nil
}

// stillDropped are the offerings of the place that are dropped on the day although none of their teachers is at a special day then any more (REQ-CUST-ACAD-114): the
// special day may be gone, so this is where the school admin finds them and takes them back.
func (t *team) stillDropped(ctx context.Context, tx pgx.Tx) ([]*lesson, error) {
	r := &reader{ctx: ctx, db: tx}
	return rows(r, `
		SELECT o.offering_id::text, l.title, coalesce(to_char(l.starts_at, 'HH24:MI'), ''), coalesce(to_char(l.ends_at, 'HH24:MI'), ''), coalesce(o.personal_for_student_id::text, ''),
		       ARRAY(SELECT t.user_id::text FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id WHERE t.offering_id = o.offering_id
		             ORDER BY u.last_name COLLATE "und-x-icu", u.first_name, u.user_id)
		FROM lesson_drops d JOIN module_offerings o ON o.offering_id = d.offering_id JOIN time_grids g ON g.time_grid_id = o.grid_id
		JOIN LATERAL lesson_details(ARRAY[o.offering_id]) l ON true LEFT JOIN rooms r ON r.room_id = o.room_id
		WHERE d.day = $1::date AND o.grid_id = $2::uuid AND coalesce(r.site_id, g.site_id, NULLIF($3, '')::uuid) IS NOT DISTINCT FROM NULLIF($3, '')::uuid
		  AND special_day_clash(o.offering_id, NULL, d.day) IS NULL
		ORDER BY l.starts_at, l.title COLLATE "und-x-icu", o.offering_id`,
		func(row pgx.CollectableRow) (*lesson, error) {
			l := &lesson{own: true}
			return l, row.Scan(&l.id, &l.title, &l.starts, &l.ends, &l.personal, &l.holders)
		}, dateText(t.date), t.grid.ID, t.site), r.err
}

// unname takes the title of a personal offering from whoever may not know what it is: teachers and the office read every offering, of the rest of the staff only
// the circle of its student and whoever holds it (AGENTS §5). Its time stays, so the day is complete.
func (t *team) unname(ctx context.Context, tx pgx.Tx) error {
	if t.reader.Roles&(authz.RoleTeacher|authz.Office) != 0 {
		return nil
	}
	for _, l := range slices.Concat(t.lessons, t.dropped) {
		if l.personal == "" || slices.Contains(l.people(), t.reader.UserID) {
			continue
		}
		circle, err := catalog.CircleOf(ctx, tx, t.today, l.personal)
		if err != nil {
			return err
		}
		if !slices.Contains(circle, t.reader.UserID) {
			l.title, l.unnamed = "", true
		}
	}
	return nil
}

// awayMarks are the times at which people are marked *nicht da* on the day, by onsite.Person.ID and by time; id narrows it to one of them.
func awayMarks(ctx context.Context, tx pgx.Tx, day time.Time, id string) (map[string][]span, error) {
	r, out := &reader{ctx: ctx, db: tx}, map[string][]span{}
	for _, x := range rows(r, `SELECT coalesce(m.user_id, m.member_id)::text, coalesce(to_char(x.starts_at, 'HH24:MI'), ''), coalesce(to_char(x.ends_at, 'HH24:MI'), '')
		FROM team_away_marks x JOIN staff_members m USING (member_id) WHERE x.day = $1::date AND ($2 = '' OR coalesce(m.user_id, m.member_id)::text = $2) ORDER BY 1, 2`,
		func(row pgx.CollectableRow) (x [3]string, err error) { return x, row.Scan(&x[0], &x[1], &x[2]) }, dateText(day), id) {
		out[x[0]] = append(out[x[0]], span{x[1], x[2]})
	}
	return out, r.err
}

// seenMarks are the marks as the page sends them back (TeamPerson.away_seen).
func seenMarks(list []span) string {
	var out []string
	for _, x := range list {
		if x.from == "" {
			return "day"
		}
		out = append(out, x.from+"–"+x.until)
	}
	return strings.Join(out, ", ")
}

// name gives everybody who stands on the page the first name with the beginning of the last name, and the whole last name where two would read alike.
func (t *team) name(ctx context.Context, tx pgx.Tx) error {
	full := map[string][2]string{}
	t.accounts = map[string]bool{}
	for _, w := range t.workers {
		full[w.ID] = [2]string{w.First, w.Last}
		t.accounts[w.ID] = w.Login()
	}
	missing := []string{}
	for _, l := range slices.Concat(t.lessons, t.dropped) {
		for _, id := range l.people() {
			if _, ok := full[id]; !ok && id != "" {
				missing = append(missing, id)
			}
		}
	}
	for _, d := range t.dates {
		missing = append(missing, d.Team...)
	}
	r := &reader{ctx: ctx, db: tx}
	for _, x := range rows(r, `SELECT user_id::text, first_name, last_name, true FROM users WHERE user_id = ANY($1::uuid[])
		UNION ALL SELECT member_id::text, first_name, last_name, false FROM staff_members WHERE member_id = ANY($1::uuid[]) AND user_id IS NULL`,
		func(row pgx.CollectableRow) (x struct {
			id, first, last string
			login           bool
		}, err error) {
			return x, row.Scan(&x.id, &x.first, &x.last, &x.login)
		}, missing) {
		full[x.id], t.accounts[x.id] = [2]string{x.first, x.last}, x.login
	}
	short := func(n [2]string) string {
		for _, c := range n[1] {
			return n[0] + " " + string(c) + "."
		}
		return n[0]
	}
	count := map[string]int{}
	for _, n := range full {
		count[strings.ToLower(short(n))]++
	}
	t.names, t.full = map[string]string{}, map[string]string{}
	for id, n := range full {
		t.full[id] = n[0] + " " + n[1]
		if t.names[id] = short(n); count[strings.ToLower(short(n))] > 1 {
			t.names[id] = n[0] + " " + n[1]
		}
	}
	return r.err
}

// order decides who is on the page: whoever the staff plan has at the place in one part of the day, there or absent, and whoever holds one of its lessons.
func (t *team) order() {
	on := map[string]bool{}
	for id, a := range t.adults {
		for _, st := range a.Days[t.date] {
			if (st.There || st.Away) && t.here(st) {
				on[id] = true
			}
		}
	}
	for _, l := range t.lessons {
		if !l.own {
			continue
		}
		for _, id := range l.people() {
			if id != "" {
				on[id] = true
			}
		}
	}
	for id := range on {
		t.rows = append(t.rows, id)
	}
	slices.SortFunc(t.rows, func(a, b string) int {
		return cmp.Or(strings.Compare(strings.ToLower(t.names[a]), strings.ToLower(t.names[b])), cmp.Compare(a, b))
	})
}

// here reports whether a part of a plan is at the place shown; a plan without a level is for the whole site.
func (t *team) here(st onsite.Stand) bool {
	return st.SiteID == t.site && (st.LevelID == "" || t.level == "" || st.LevelID == t.level)
}

// part is the part of the day in which most of a time lies.
func (t *team) part(from, until string) settings.Part {
	best, most := settings.Morning, 0
	if from >= t.times.Ends {
		best = settings.Afternoon
	}
	for _, part := range settings.DayParts {
		if b, e := t.times.Window(part); overlap(from, until, b, e) {
			if n := lasting(max(from, b), min(until, e)); n > most {
				best, most = part, n
			}
		}
	}
	return best
}

// stand is how the person is planned in that part of the day.
func (t *team) stand(id, from, until string) (onsite.Stand, bool) {
	a, ok := t.adults[id]
	if !ok {
		return onsite.Stand{}, false
	}
	return a.Days[t.date][t.part(from, until)], true
}

// elsewhere reports whether the person works at another site at the time of a lesson, or on the whole day if she is not planned then.
func (t *team) elsewhere(id string, l *lesson) bool {
	st, ok := t.stand(id, l.starts, l.ends)
	if !ok {
		return false
	}
	if st.There || st.Away {
		return st.SiteID != t.site
	}
	other := false
	for _, x := range t.adults[id].Days[t.date] {
		if (x.There || x.Away) && x.SiteID == t.site {
			return false
		}
		other = other || x.There || x.Away
	}
	return other
}

// where is the site of a lesson; neither a room nor a grid of one site says it, so it is where whoever holds it works then.
func (t *team) where(l *lesson) string {
	if l.site != "" {
		return l.site
	}
	for _, id := range l.holders {
		if st, _ := t.stand(id, l.starts, l.ends); st.There || st.Away {
			return st.SiteID
		}
	}
	return ""
}

// filled reports whether somebody holds a place of a lesson on the day: whoever stands in, also when the staff plan says that she does not work then, because
// the office entered her all the same; else the teacher herself when she is there. Whoever has left the school holds nothing.
func (t *team) filled(l *lesson, post string) bool {
	if sub := l.subs[post]; sub != "" {
		return t.works[sub] && t.state(sub, l.starts, l.ends) != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY
	}
	state := t.state(post, l.starts, l.ends)
	return t.works[post] && state != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY && state != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_OFF
}

// lasting is the minutes of a time.
func lasting(from, until string) int {
	a, err1 := time.Parse("15:04", from)
	b, err2 := time.Parse("15:04", until)
	if err1 != nil || err2 != nil {
		return 1 // an instant
	}
	return int(b.Sub(a).Minutes())
}

// state is how the person is at a time. *Nicht da* goes before what the plan says, so a mark counts also when she would not work then.
func (t *team) state(id, from, until string) epochsv1.TeamBlockState {
	st, ok := t.stand(id, from, until)
	switch {
	case st.Away, slices.ContainsFunc(t.marks[id], func(x span) bool { return x.from == "" || overlap(from, until, x.from, x.until) }):
		return epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY
	case !ok && t.planned[id], ok && !st.There:
		return epochsv1.TeamBlockState_TEAM_BLOCK_STATE_OFF
	case !ok:
		return epochsv1.TeamBlockState_TEAM_BLOCK_STATE_UNSPECIFIED
	case !t.here(st):
		return epochsv1.TeamBlockState_TEAM_BLOCK_STATE_ELSEWHERE
	}
	return epochsv1.TeamBlockState_TEAM_BLOCK_STATE_HERE
}

// warnings are what does not fit when the person does something at a time (REQ-CUST-GOV-102): whatever else she has then, that she is *nicht da*, does not work
// then, or works at another site than the one of a lesson. except is the lesson or date itself. They never prevent anything.
func (t *team) warnings(id, from, until, site, except string) (out []*epochsv1.TeamWarning) {
	add := func(w *epochsv1.TeamWarning) {
		w.Name = t.full[id]
		out = append(out, w)
	}
	for _, l := range t.lessons {
		if l.id != except && l.acts(id) && overlap(from, until, l.starts, l.ends) {
			add(&epochsv1.TeamWarning{StartsAt: l.starts, Title: l.title, Children: l.children, Unnamed: l.unnamed})
		}
	}
	for _, d := range t.dates {
		if d.ID != except && slices.Contains(d.Team, id) && overlap(from, until, d.Start, minute(d.Start, d.End)) {
			add(&epochsv1.TeamWarning{StartsAt: d.Start, Title: d.Title})
		}
	}
	st, _ := t.stand(id, from, until)
	outside := &epochsv1.TeamWarning{Outside: true, Part: corev1.DayPart(t.part(from, until)), Weekday: int32(t.weekday)}
	switch state := t.state(id, from, until); {
	case state == epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY:
		add(&epochsv1.TeamWarning{Away: true})
	case state == epochsv1.TeamBlockState_TEAM_BLOCK_STATE_OFF:
		add(outside)
	case st.There && site != "" && st.SiteID != site:
		outside.Place = t.placeName(st)
		add(outside)
	}
	return out
}

// free reports whether the person is there at the time and has nothing to do.
func (t *team) free(id, from, until string) bool {
	return t.state(id, from, until) == epochsv1.TeamBlockState_TEAM_BLOCK_STATE_HERE && len(t.warnings(id, from, until, "", "")) == 0
}

// duty is a lesson as it stands in the row of a person.
func (t *team) duty(l *lesson, id string) *epochsv1.TeamDuty {
	d := &epochsv1.TeamDuty{Id: l.id, Title: l.title, Coaching: l.coaching, Children: l.children, StartsAt: l.starts, EndsAt: l.ends, Colour: l.colour, Elsewhere: !l.own, Open: l.open, Unnamed: l.unnamed}
	d.ReplacedId = l.placeOf(id)
	d.Special = l.special || l.decided[d.ReplacedId]
	if sub := l.subs[d.ReplacedId]; sub != "" {
		if d.SubstituteId = sub; id == sub {
			d.Substitute = true
		} else {
			d.SubstitutedBy = t.names[sub]
		}
	}
	// Whoever is not there needs no warning about her own lesson: it is open, or somebody stands in.
	if id != "" && l.acts(id) && t.state(id, l.starts, l.ends) != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY {
		site := l.site
		if d.Substitute {
			site = t.where(l)
		}
		d.Warnings = t.warnings(id, l.starts, l.ends, site, l.id)
	}
	return d
}

// placeName is the site and the level of a part of a plan.
func (t *team) placeName(st onsite.Stand) string {
	var out []string
	for _, x := range t.sites {
		if x.Id == st.SiteID && len(t.sites) > 1 {
			out = append(out, x.Name)
		}
	}
	for _, x := range t.levels {
		if x.Id == st.LevelID {
			out = append(out, x.Name)
		}
	}
	return strings.Join(out, " · ")
}

func (t *team) office() bool { return t.reader.Roles&authz.Office != 0 }

// person is the row of somebody.
func (t *team) person(id string) *epochsv1.TeamPerson {
	n := t.personNotes[id]
	out := &epochsv1.TeamPerson{PersonId: id, Name: t.names[id], Me: id == t.reader.UserID, Note: n.text, NoteVersion: n.version}
	if t.accounts[id] {
		out.UserId = id
	}
	if t.office() || out.Me {
		out.AwaySeen = seenMarks(t.marks[id])
	}
	for _, st := range t.adults[id].Days[t.date] {
		out.AwayByPlan = out.AwayByPlan || st.Away
	}
	shown := map[string]bool{}
	for i, w := range t.windows {
		c := &epochsv1.TeamCell{WindowId: w.ID, State: t.state(id, w.Start, w.End)}
		if c.State == epochsv1.TeamBlockState_TEAM_BLOCK_STATE_ELSEWHERE {
			st, _ := t.stand(id, w.Start, w.End)
			c.Place = t.placeName(st)
		}
		for _, l := range t.lessons {
			if slices.Contains(l.at, i) && slices.Contains(l.people(), id) {
				c.Duties, shown[l.id] = append(c.Duties, t.duty(l, id)), true
			}
		}
		out.Cells = append(out.Cells, c)
	}
	for _, l := range t.lessons {
		if !shown[l.id] && slices.Contains(l.people(), id) && l.starts != "" {
			out.Reminders = append(out.Reminders, &epochsv1.TeamReminder{StartsAt: l.starts, EndsAt: l.ends, Duty: t.duty(l, id)})
		}
	}
	others := func(list []string) (names []string) {
		for _, x := range list {
			if x != id {
				names = append(names, t.names[x])
			}
		}
		slices.Sort(names)
		return names
	}
	for _, d := range t.dates {
		if !slices.Contains(d.Team, id) {
			continue
		}
		x := &epochsv1.TeamReminder{StartsAt: d.Start, EndsAt: d.End, Title: d.Title, With: others(d.Team)}
		if d.Meeting {
			x.MeetingId = d.ID
		}
		if until := minute(d.Start, d.End); t.state(id, d.Start, until) != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY {
			x.Warnings = t.warnings(id, d.Start, until, "", d.ID)
		}
		out.Reminders = append(out.Reminders, x)
	}
	slices.SortStableFunc(out.Reminders, func(a, b *epochsv1.TeamReminder) int { return cmp.Compare(a.StartsAt, b.StartsAt) })
	return out
}

// present reports whether somebody is at the place on the day, for a part of it at least. Of somebody without a week in the plan only her lessons say so.
func (t *team) present(id string) bool {
	a, ok := t.adults[id]
	if !ok {
		return t.works[id] && !t.planned[id] && slices.ContainsFunc(t.lessons, func(l *lesson) bool {
			return l.own && l.acts(id) && t.state(id, l.starts, l.ends) != epochsv1.TeamBlockState_TEAM_BLOCK_STATE_AWAY
		})
	}
	return slices.ContainsFunc(a.Stays(t.date, t.times), func(x onsite.Stay) bool {
		return t.here(onsite.Stand{SiteID: x.SiteID, LevelID: x.LevelID}) && !covered(x.From, x.Until, t.marks[id])
	})
}

// covered reports whether marks, in their order, take up the whole of a time.
func covered(from, until string, marks []span) bool {
	for _, x := range marks {
		if x.from == "" {
			return true
		}
		if x.from <= from && x.until > from {
			from = x.until
		}
	}
	return from >= until
}

// opened are the lessons nobody holds, each with who is there and not assigned.
func (t *team) opened() (out []*epochsv1.TeamOpen) {
	for _, l := range t.lessons {
		if !l.open {
			continue
		}
		x := &epochsv1.TeamOpen{Duty: t.duty(l, "")}
		for _, id := range l.actors() {
			x.Away = append(x.Away, t.names[id])
		}
		for _, id := range t.rows {
			if t.free(id, l.starts, l.ends) {
				x.Free = append(x.Free, &epochsv1.TeamColleague{Id: id, Name: t.names[id]})
			}
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b *epochsv1.TeamOpen) int { return cmp.Compare(a.Duty.StartsAt, b.Duty.StartsAt) })
	return out
}

// mayMeet reports whether the reader changes a meeting: the office every one, everybody else those she takes part in.
func mayMeet(p session.Principal, people []string) bool {
	return p.Roles&authz.Office != 0 || slices.Contains(people, p.UserID)
}

// day reads the request and loads the day.
func (s *TeamService) day(ctx context.Context, req *epochsv1.GetTeamDayRequest, do func(tx pgx.Tx, now time.Time, t *team) error) error {
	p, err := teamReader(ctx)
	if err != nil {
		return err
	}
	return s.run.Read(ctx, "reading the team of a day", func(tx pgx.Tx, now time.Time) error {
		t, found, err := s.find(ctx, tx, now, p, req)
		if err != nil {
			return err
		}
		if !found {
			return do(tx, now, nil)
		}
		if err := t.load(ctx, tx); err != nil {
			return err
		}
		return do(tx, now, t)
	})
}

// teamReader is the caller when she is of the team.
func teamReader(ctx context.Context) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), authz.ActionTeamDay) {
		err = command.Denied("team_day")
	}
	return p, err
}

// GetTeamDay reads the team of a day. See the contract in teamday.proto.
func (s *TeamService) GetTeamDay(ctx context.Context, req *epochsv1.GetTeamDayRequest) (*epochsv1.GetTeamDayResponse, error) {
	out := &epochsv1.GetTeamDayResponse{}
	err := s.day(ctx, req, func(_ pgx.Tx, now time.Time, t *team) error {
		if t == nil {
			return nil
		}
		for _, e := range t.epochs {
			out.Epochs = append(out.Epochs, catalog.EpochProto(e, now))
		}
		out.Epoch, out.Date, out.Sites, out.Levels, out.SiteId, out.LevelId = catalog.EpochProto(t.epoch, now), localDate(t.date), t.sites, t.levels, t.site, t.level
		for _, w := range t.windows {
			out.Windows = append(out.Windows, &epochsv1.DaySheetWindow{Id: w.ID, Position: int32(w.Position), Number: int32(w.Number), StartsAt: w.Start, EndsAt: w.End, Fixed: w.Fixed, Label: w.Label})
		}
		for _, id := range t.rows {
			out.People = append(out.People, t.person(id))
			if t.present(id) {
				out.Present++
			}
		}
		out.Open, out.Note, out.NoteVersion, out.MayEnter = t.opened(), t.note.text, t.note.version, t.office()
		for _, l := range t.dropped {
			x := &epochsv1.TeamDropped{OfferingId: l.id, Title: l.title, Unnamed: l.unnamed, StartsAt: l.starts, EndsAt: l.ends}
			for _, id := range l.holders {
				x.Teachers = append(x.Teachers, t.names[id])
			}
			out.Dropped = append(out.Dropped, x)
		}
		out.MayTakeBack = t.reader.Roles.Has(authz.RoleSchoolAdmin)
		for _, d := range t.dates {
			if !d.Meeting || !mayMeet(t.reader, d.Team) {
				continue
			}
			x := &epochsv1.TeamMeeting{Id: d.ID, StartsAt: d.Start, EndsAt: d.End, Title: d.Title, MayChange: true, Version: d.Version}
			for _, id := range d.Team {
				x.People = append(x.People, &epochsv1.TeamColleague{Id: id, Name: t.names[id]})
			}
			out.Meetings = append(out.Meetings, x)
		}
		for _, w := range t.workers {
			c := &epochsv1.TeamColleague{Id: w.ID, Name: t.names[w.ID]}
			if w.Login() {
				out.Staff = append(out.Staff, c)
			}
			if t.office() {
				out.Substitutes = append(out.Substitutes, c)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
