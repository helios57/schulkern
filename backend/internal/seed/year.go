package seed

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The demo school year (REQ-TECH-QA-011): released offerings in every epoch, an open enrolment window
// on every day, and the plans of the students with a login. It is written through the services of the
// epochs feature, run inside the reset's transaction under a clock that stands at the instant of each
// step, so every rule of the services holds.

// OpenWindowDays is how many days the window the reset opens stays open; it closes at EpochClosesAt.
const OpenWindowDays = 14

// instant is the clock of a service in the reset: it stands at one instant.
type instant struct{ t time.Time }

func (i instant) Now() time.Time { return i.t.In(clock.Zurich) }

// slot is a stretch of a weekday ("HH:MM" bounds); day 0 is no fixed time and clashes with nothing.
type slot struct {
	day        int
	start, end string
}

func (a slot) clash(b slot) bool {
	return a.day != 0 && a.day == b.day && a.start < b.end && b.start < a.end
}

// agenda holds what teachers and rooms are busy with.
type agenda map[string][]slot

func (a agenda) free(id string, s slot) bool {
	return id == "" || !slices.ContainsFunc(a[id], func(x slot) bool { return x.clash(s) })
}

func (a agenda) book(id string, s slot) {
	if id != "" && s.day != 0 {
		a[id] = append(a[id], s)
	}
}

// entry is a module of the catalog as the year plans with it.
type entry struct {
	demoModule
	kind epochsv1.ModuleKind
}

// spec is an offering of an epoch: planned, then created and released.
type spec struct {
	e                *entry
	study            bool
	teacher, second  string
	room             string
	day, first, last int
	ownStart, ownEnd string
	noTime           bool
	max, min, pass   int
	group, topic     string
	at               slot
	id, grid         string
}

// blockGrid is a grid of the Basisstufe or the Mittelstufe at one site (BlockGrids) as written.
type blockGrid struct{ id, site string }

type year struct {
	blockGrids []blockGrid
	ctx        context.Context
	tx         pgx.Tx
	now        time.Time
	log        *slog.Logger
	admin      session.Principal
	keys       []string // the idempotency keys the commands use in turn (key)
	sent       int      // how many commands were sent
	instants   []time.Time
	openJobs   []string                      // the enrolment-open jobs that existed before the seed wrote anything
	modules    map[string]string             // title → module ID
	rooms      map[string]string             // name → room ID
	teachers   map[string]string             // last name → user ID
	entries    []*entry                      // the modules the grid of the OS classes offers
	children   []*entry                      // those of the grids of the Basisstufe and the Mittelstufe
	past       map[string]record             // student ID → what she took in the epochs written so far
	written    map[string]int                // student ID → how many feedbacks she has
	first      map[string]*spec              // student ID → the first module she took
	upper      string                        // the grid of the OS classes (UpperGrid)
	windows    map[int][]settings.TimeWindow // weekday → windows of the grid of the OS classes
	coached    map[string][]slot             // student ID → when she has coaching (DemoAppointments)
}

// commandKeys is how many idempotency keys the commands of a reset use in turn.
const commandKeys = 64

// key is the idempotency key of the next command. A key takes an advisory lock that the transaction keeps to its end, and a reset sends
// thousands of commands in one transaction: with a key for each it held most of what the lock table of the demo's server has room for
// (checkLocks in the tests). So a few keys go round, and the stored answers are deleted before a key comes again. A failed deletion
// fails the transaction, so the next command reports it.
func (y *year) key() string {
	if len(y.keys) < commandKeys {
		y.keys = append(y.keys, uuid.New().String())
	} else if y.sent%commandKeys == 0 {
		_, _ = y.tx.Exec(y.ctx, `DELETE FROM processed_commands WHERE idempotency_key = ANY($1::uuid[])`, y.keys)
	}
	y.sent++
	return y.keys[(y.sent-1)%commandKeys]
}

func (y *year) at(t time.Time) instant {
	y.instants = append(y.instants, t)
	return instant{t}
}

func (y *year) as(p session.Principal) context.Context { return session.WithPrincipal(y.ctx, p) }

// writeDemoYear writes the demo's school year (see the section above); accounts maps the personas to
// their accounts.
func writeDemoYear(ctx context.Context, tx pgx.Tx, now time.Time, accounts map[string]string) error {
	y := &year{ctx: ctx, tx: tx, now: now, log: slog.Default(), modules: map[string]string{}, rooms: map[string]string{},
		teachers: map[string]string{}, windows: map[int][]settings.TimeWindow{}, coached: map[string][]slot{},
		past: map[string]record{}, first: map[string]*spec{}, written: map[string]int{},
		admin: session.Principal{UserID: accounts[Karin.Persona], SessionID: "demo-seed", Roles: authz.RoleSchoolAdmin}}
	var err error
	if y.modules, err = writeDemoModules(ctx, tx, now); err != nil {
		return err
	}
	if err := y.load(); err != nil {
		return err
	}
	if err := y.tx.QueryRow(ctx, `SELECT coalesce(array_agg(job_id::text), '{}') FROM background_jobs WHERE kind = $1`, catalog.JobEnrolmentOpen).Scan(&y.openJobs); err != nil {
		return err
	}
	eps, err := y.openWindow()
	if err != nil {
		return err
	}
	if eps, err = y.firstWindow(eps); err != nil {
		return err
	}
	if eps, err = y.spareEpoch(eps); err != nil {
		return err
	}
	townGrid, err := y.towns(ctx)
	if err != nil {
		return fmt.Errorf("towns: %w", err)
	}
	gridIDs, err := y.ids(`SELECT name, time_grid_id::text FROM time_grids`)
	if err != nil {
		return err
	}
	if err := y.colours(); err != nil {
		return err
	}
	if err := y.types(gridIDs); err != nil {
		return err
	}
	if err := y.offerModules(); err != nil {
		return err
	}
	if err := y.alsoVisible(y.upper); err != nil {
		return err
	}
	if err := y.coaching(gridIDs); err != nil {
		return err
	}
	// Only a grid that a student uses gets offerings (her planner needs them; the others would only cost time).
	var grids []blockGrid
	if ok, err := y.used(townGrid); err != nil {
		return err
	} else if ok {
		grids = append(grids, blockGrid{id: townGrid})
	}
	for _, g := range y.blockGrids {
		if ok, err := y.used(g.id); err != nil {
			return err
		} else if ok {
			grids = append(grids, g)
		}
	}
	all := make([][]*spec, len(eps))
	for i, e := range eps {
		var busy agenda
		if all[i], busy, err = y.layoutAll(i, grids); err != nil {
			return fmt.Errorf("epoch %d: %w", e.Number, err)
		}
		if err := y.release(e, all[i]); err != nil {
			return fmt.Errorf("epoch %d: %w", e.Number, err)
		}
		if err := y.offers(e, gridIDs[OffersGrid], busy); err != nil {
			return fmt.Errorf("epoch %d: %w", e.Number, err)
		}
	}
	if err := y.plans(eps, all, accounts[Nora.Persona]); err != nil {
		return err
	}
	// The towns lie TravelMinutes apart (REQ-CUST-ACAD-050); set after the plans, so the demo's own picks stay as planned.
	if err := y.travel(ctx); err != nil {
		return err
	}
	if err := y.lunch(accounts); err != nil {
		return fmt.Errorf("lunch: %w", err)
	}
	return y.tidy()
}

// DemoPreparer is the teacher who prepares epochs beside the school admin in the demo (issue #559; REQ-CUST-ACAD-105).
const DemoPreparer = "Lang"

// spareDays are the days of the short epoch at the end of the demo's school year.
const spareDays = 12

// spareEpoch names who prepares epochs and, while the last epoch has not begun, takes the last two weeks of the school year from it for a short epoch
// without offerings: the one a visitor copies an epoch into. The epochs it returns are those the seed fills.
func (y *year) spareEpoch(eps []catalog.Epoch) ([]catalog.Epoch, error) {
	if _, err := y.tx.Exec(y.ctx, `INSERT INTO epoch_preparers (user_id, named_by, named_at) VALUES ($1::uuid, $2::uuid, $3)`,
		y.teachers[DemoPreparer], y.admin.UserID, y.now); err != nil {
		return nil, fmt.Errorf("who prepares the epochs: %w", err)
	}
	last := eps[len(eps)-1]
	if last.StatusAt(y.now).State != catalog.Planned {
		return eps, nil
	}
	spare := last.Dates
	spare.First = mondayFrom(last.Last.AddDate(0, 0, 1-spareDays))
	d := last.Dates
	d.Last = spare.First.AddDate(0, 0, -3)
	d.ClosingFirst, d.ClosingLast = d.Last.AddDate(0, 0, -4), d.Last
	if err := y.saveEpoch(last.ID, d); err != nil {
		return nil, fmt.Errorf("epoch %d: %w", last.Number, err)
	}
	spare.EnrolLast = spare.First.AddDate(0, 0, -17)
	spare.EnrolFirst = spare.EnrolLast.AddDate(0, 0, -11)
	if err := y.saveEpoch("", spare); err != nil {
		return nil, fmt.Errorf("the short epoch: %w", err)
	}
	all, err := catalog.List(y.ctx, y.tx, last.YearID)
	if err != nil {
		return nil, err
	}
	return all[:len(eps)], nil
}

// moduleWindows are the windows of a weekday of a grid as the settings take them, all for offerings.
func moduleWindows(day int, windows []GridWindow) []settings.TimeWindow {
	out := make([]settings.TimeWindow, 0, len(windows))
	for i, w := range windows {
		out = append(out, settings.TimeWindow{Weekday: day, Position: i + 1, Start: w.Start, End: w.End, Kind: settings.WindowModule})
	}
	return out
}

// load reads rooms and teachers, and lists the catalog.
func (y *year) load() error {
	rows, err := y.tx.Query(y.ctx, `SELECT name, room_id::text FROM rooms`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return err
		}
		y.rooms[name] = id
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range Teachers {
		var id string
		if err := y.tx.QueryRow(y.ctx, `SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2 AND roles & $3 <> 0`,
			t.FirstName, t.LastName, int32(authz.RoleTeacher)).Scan(&id); err != nil {
			return fmt.Errorf("teacher %s: %w", t.LastName, err)
		}
		y.teachers[t.LastName] = id
	}
	y.catalog()
	return nil
}

// catalog lists the windows of the grid of the OS classes and the modules the offerings are planned from.
func (y *year) catalog() {
	for day := 1; day <= settings.Weekdays; day++ {
		y.windows[day] = moduleWindows(day, UpperWindows(day))
	}
	// The catalog: the modules of Modules (with the demo's rules, limits and topics), then the demo's.
	for _, m := range Modules {
		d := demoModule{Title: m.Title, Subject: m.Subject, Kind: m.Kind, Workload: m.Workload, Owner: m.Owner}
		for _, r := range demoRules {
			if r.Title == m.Title {
				d.Grades, d.Requires, d.Agreement = r.Grades, r.Requires, r.Agreement
			}
		}
		if l, ok := demoLimits[m.Title]; ok {
			d.Max, d.Min = l[0], l[1]
		}
		d.Topics, d.Children = demoTopics[m.Title], slices.Contains(demoChildren, m.Title)
		y.offer(d)
	}
	for _, m := range demoModules {
		if m.Title != StudyTimeTitle {
			y.offer(m)
		}
	}
}

// offer adds a module to the lists of the grids that offer it.
func (y *year) offer(m demoModule) {
	e := &entry{demoModule: m, kind: m.Kind}
	if !m.Younger {
		y.entries = append(y.entries, e)
	}
	if m.Children {
		y.children = append(y.children, e)
	}
}

func dateOf(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// openWindow makes sure an enrolment window is open at the reset instant when one can be: when none
// is, the window of the next epoch that starts after today moves to open today for OpenWindowDays
// (not beyond the day before the epoch starts) and close at EpochClosesAt, saved through the catalog
// service so the jobs of the window are queued as usual. With no later epoch (the last one runs, or
// the summer break) or a moved window that would already be closed, nothing moves and the demo has
// no open window. It returns the epochs of the school year in order.
func (y *year) openWindow() ([]catalog.Epoch, error) {
	from, _, _ := SchoolYear(y.now)
	var yearID string
	if err := y.tx.QueryRow(y.ctx, `SELECT academic_year_id::text FROM academic_years WHERE period @> $1::date`,
		from.Format(time.DateOnly)).Scan(&yearID); err != nil {
		return nil, fmt.Errorf("the school year: %w", err)
	}
	eps, err := catalog.List(y.ctx, y.tx, yearID)
	if err != nil {
		return nil, err
	}
	today := catalog.Day(y.now)
	open := slices.IndexFunc(eps, func(e catalog.Epoch) bool { return e.StatusAt(y.now).State == catalog.EnrolmentOpen })
	if open >= 0 {
		return eps, catalog.ScheduleDraw(y.ctx, y.tx, y.now, eps[open].ID, eps[open].Dates)
	}
	target := slices.IndexFunc(eps, func(e catalog.Epoch) bool { return e.First.After(today) })
	if target < 0 {
		return eps, nil
	}
	d := eps[target].Dates
	d.EnrolFirst = today
	d.EnrolLast = today.AddDate(0, 0, OpenWindowDays-1)
	if latest := d.First.AddDate(0, 0, -1); d.EnrolLast.After(latest) {
		d.EnrolLast = latest
	}
	d.ClosesAt = EpochClosesAt
	moved := eps[target]
	moved.Dates = d
	if moved.StatusAt(y.now).State != catalog.EnrolmentOpen {
		return eps, nil // the window would be closed already (after the closing time of the day before the epoch)
	}
	if err := y.saveEpoch(eps[target].ID, d); err != nil {
		return nil, fmt.Errorf("opening the window of epoch %d: %w", eps[target].Number, err)
	}
	return catalog.List(y.ctx, y.tx, yearID)
}

// firstWindow moves the window of the first epoch to its first days as soon as they are over: before them nobody is enrolled at the
// school of the demo, so nobody could have made a plan. During them nothing moves, so the demo never has two open windows.
func (y *year) firstWindow(eps []catalog.Epoch) ([]catalog.Epoch, error) {
	first := eps[0]
	d := first.Dates
	d.EnrolFirst, d.EnrolLast, d.ClosesAt = d.First, d.First.AddDate(0, 0, firstEnrolmentDays-1), EpochClosesAt
	if _, closes := d.Window(); y.now.Before(closes) {
		return eps, nil
	}
	if err := y.saveEpoch(first.ID, d); err != nil {
		return nil, fmt.Errorf("the window of epoch %d: %w", first.Number, err)
	}
	return catalog.List(y.ctx, y.tx, first.YearID)
}

// saveEpoch saves the dates of an epoch through the catalog service, so the jobs of its window are queued as usual.
func (y *year) saveEpoch(id string, d catalog.Dates) error {
	_, err := catalog.NewServiceOn(y.tx, y.at(y.now), y.log).SaveEpoch(y.as(y.admin), &epochsv1.SaveEpochRequest{IdempotencyKey: y.key(), Id: id, Dates: &epochsv1.EpochDates{
		FirstDay: dateOf(d.First), LastDay: dateOf(d.Last), EnrolmentFirstDay: dateOf(d.EnrolFirst), EnrolmentLastDay: dateOf(d.EnrolLast),
		EnrolmentClosesAt: d.ClosesAt, ClosingFirstDay: dateOf(d.ClosingFirst), ClosingLastDay: dateOf(d.ClosingLast),
	}})
	return err
}

// The own times (after the last window) of offerings that have one, in turn.
var ownTimes = []slot{{3, "16:00", "17:30"}, {5, "16:00", "17:30"}, {1, "16:00", "17:30"}, {2, "16:00", "17:30"}, {4, "16:00", "17:30"}}

// Rooms by subject, best first; every offering falls back to the classrooms.
var roomsOf = map[string][]string{
	"Werken": {"Werkraum"}, "Technik": {"Labor", "Zimmer 5"}, "Naturlehre": {"Labor"}, "Theater": {"Aula"}, "Sport": {"Aula"},
	"Gestalten": {"Zimmer 5", "Zimmer 4"}, "": {"Küche"},
}

var classrooms = []string{"Zimmer 2", "Zimmer 3", "Zimmer 4", "Zimmer 5", "Lernraum", "Aula"}

// layoutAll plans the offerings of an epoch on the grid of the OS classes and then on the other grids a student uses, and answers when
// each teacher is busy then.
func (y *year) layoutAll(ei int, grids []blockGrid) ([]*spec, agenda, error) {
	specs, busy := y.layout(ei), agenda{}
	y.bookCoaches(busy)
	for _, sp := range specs {
		busy.book(sp.teacher, sp.at)
		busy.book(sp.second, sp.at)
	}
	for n, g := range grids {
		windows, block := townWindows, g.site != ""
		if block {
			windows = func(day int) []GridWindow { return BlockWindows(g.site, day) }
		}
		more, err := y.townLayout(ei*townStep+n, g.id, windows, block, busy)
		if err != nil {
			return nil, nil, err
		}
		specs = append(specs, more...)
	}
	return specs, busy, nil
}

// layout plans the offerings of the grid of the OS classes in epoch ei (0-based): one study-time offering per module window, and
// the modules of the catalog spread over the windows by load, with their own times and without a
// fixed time as the module says; teachers and rooms never double-booked.
func (y *year) layout(ei int) []*spec {
	teachers, rooms := agenda{}, agenda{}
	y.bookCoaches(teachers)
	load := map[[2]int]int{}
	tload := map[string]int{}
	var out []*spec
	order := []string{}
	for _, t := range Teachers {
		order = append(order, y.teachers[t.LastName])
	}
	pickTeacher := func(preferred string, s slot, not string) string {
		cands := append([]string{preferred}, order...)
		slices.SortStableFunc(cands[1:], func(a, b string) int { return tload[a] - tload[b] })
		for _, c := range cands {
			if c != not && teachers.free(c, s) {
				return c
			}
		}
		return ""
	}
	pickRoom := func(e *entry, s slot) string {
		names := append(append([]string{}, roomsOf[e.Subject]...), classrooms...)
		for _, n := range names {
			if id := y.rooms[n]; id != "" && rooms.free(id, s) {
				return id
			}
		}
		return ""
	}
	study := &entry{demoModule: demoModule{Title: StudyTimeTitle, Kind: studyTime, Owner: "Hofer"}, kind: studyTime}
	k := ei
	for day := 1; day <= settings.Weekdays; day++ {
		for _, w := range y.windows[day] {
			s := slot{day, w.Start, w.End}
			t := pickTeacher(order[k%len(order)], s, "")
			k++
			sp := &spec{e: study, study: true, teacher: t, room: y.rooms["Lernraum"], day: day, first: w.Position, last: w.Position, at: s, grid: y.upper}
			teachers.book(t, s)
			rooms.book(sp.room, s)
			tload[t]++
			load[[2]int{day, w.Position}] += 2
			out = append(out, sp)
		}
	}
	rng := rand.New(rand.NewPCG(uint64(ei+1), 2027))
	for idx, e := range y.entries {
		// Six of ten modules with windows, so every window holds several offerings, and half of the others: a student who took a module
		// finds others in the next epoch.
		windowed := e.kind != tasks && e.kind != selfStudy && !e.Own
		if turn := (idx*7 + ei*3) % 10; turn >= 6 || (turn >= 5 && !windowed) {
			continue
		}
		copies := 1
		if idx%14 == ei && (e.kind == guided || e.kind == guidedTasks) && !e.Own {
			copies = 2
		}
		for c := 0; c < copies; c++ {
			sp := &spec{e: e, max: e.Max, min: e.Min, grid: y.upper}
			if len(e.Topics) > 0 {
				sp.topic = e.Topics[ei%len(e.Topics)]
			}
			if (e.kind == tasks || e.kind == guidedTasks) && idx%3 == 0 {
				sp.pass = 60
			}
			if copies == 2 {
				sp.group = []string{"Gruppe A", "Gruppe B"}[c]
			}
			owner := y.teachers[e.Owner]
			switch {
			case e.kind == tasks || e.kind == selfStudy:
				sp.noTime, sp.teacher = true, owner
			case e.Own:
				for j := range ownTimes {
					o := ownTimes[(idx+ei+j)%len(ownTimes)]
					t := pickTeacher(owner, o, "")
					if r := pickRoom(e, o); t != "" && (r != "" || e.Subject == "") {
						sp.teacher, sp.room, sp.day, sp.ownStart, sp.ownEnd, sp.at = t, r, o.day, o.start, o.end, o
						break
					}
				}
			default:
				length := 1
				if e.Workload >= 20 || (e.Workload >= 15 && idx%4 == 0) {
					length = 2
				}
				type cand struct {
					day, first, load, rot int
				}
				var cands []cand
				for day := 1; day <= settings.Weekdays; day++ {
					ws := y.windows[day]
					for i := 0; i+length <= len(ws); i++ {
						l := 0
						for j := 0; j < length; j++ {
							l += load[[2]int{day, ws[i+j].Position}]
						}
						cands = append(cands, cand{day, i, l, rng.IntN(1000)})
					}
				}
				slices.SortFunc(cands, func(a, b cand) int {
					if a.load != b.load {
						return a.load - b.load
					}
					return a.rot - b.rot
				})
				for _, cd := range cands {
					ws := y.windows[cd.day]
					s := slot{cd.day, ws[cd.first].Start, ws[cd.first+length-1].End}
					t := pickTeacher(owner, s, "")
					r := pickRoom(e, s)
					if t == "" || r == "" {
						continue
					}
					sp.teacher, sp.room, sp.day, sp.first, sp.last, sp.at = t, r, cd.day, ws[cd.first].Position, ws[cd.first+length-1].Position, s
					// The planner lists an offering in its first window, so that one counts twice.
					load[[2]int{cd.day, ws[cd.first].Position}] += 2
					for j := 1; j < length; j++ {
						load[[2]int{cd.day, ws[cd.first+j].Position}]++
					}
					if length == 1 && idx%11 == 0 {
						if second := pickTeacher("", s, t); second != "" && second != t {
							sp.second = second
							teachers.book(second, s)
						}
					}
					break
				}
			}
			if sp.teacher == "" || (!sp.noTime && sp.at.day == 0) {
				continue // no free place for it this epoch
			}
			teachers.book(sp.teacher, sp.at)
			rooms.book(sp.room, sp.at)
			tload[sp.teacher]++
			out = append(out, sp)
		}
	}
	return out
}

// release creates and releases the planned offerings of the epoch as the school admin.
func (y *year) release(e catalog.Epoch, specs []*spec) error {
	svc := offerings.NewServiceOn(y.tx, y.at(y.now), y.log)
	ctx := y.as(y.admin)
	for _, sp := range specs {
		f := &epochsv1.OfferingFields{EpochId: e.ID, NoFixedTime: sp.noTime, RoomId: sp.room, MaxParticipants: int32(sp.max), MinParticipants: int32(sp.min),
			GridId: sp.grid, GroupLabel: sp.group, Topic: sp.topic, PassPercent: int32(sp.pass), SecondTeacherId: sp.second}
		if grades := demoPriority[sp.e.Title]; sp.max > 0 && len(grades) > 0 {
			f.Priority = &epochsv1.PlacePriority{Rule: epochsv1.PriorityRule_PRIORITY_RULE_GRADES, Grades: grades}
		}
		switch {
		case sp.noTime:
		case sp.ownStart != "":
			f.Weekday, f.OwnStart, f.OwnEnd = int32(sp.day), sp.ownStart, sp.ownEnd
		default:
			f.Weekday, f.FirstWindow, f.LastWindow = int32(sp.day), int32(sp.first), int32(sp.last)
		}
		made, err := svc.CreateOffering(ctx, &epochsv1.CreateOfferingRequest{IdempotencyKey: y.key(), ModuleId: y.modules[sp.e.Title], TeacherId: sp.teacher, Fields: f})
		if err != nil {
			return fmt.Errorf("offering of %s: %w", sp.e.Title, err)
		}
		released, err := svc.ReleaseOffering(ctx, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: y.key(), OfferingId: made.Offering.Id})
		if err != nil {
			return fmt.Errorf("releasing %s: %w", sp.e.Title, err)
		}
		if released.Offering.GetStatus() != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
			return fmt.Errorf("offering of %s was held back (%v)", sp.e.Title, released.Warnings)
		}
		sp.id = made.Offering.Id
	}
	return nil
}

// tidy removes what the commands left that has no place in a seed: their stored answers, and the
// live events and notices of the epochs they wrote (the reset starts everyone with an empty list).
func (y *year) tidy() error {
	if _, err := y.tx.Exec(y.ctx, `DELETE FROM processed_commands WHERE idempotency_key = ANY($1::uuid[])`, y.keys); err != nil {
		return err
	}
	if _, err := y.tx.Exec(y.ctx, `DELETE FROM notifications WHERE (kind LIKE 'epochs.%' OR kind LIKE 'meals.%') AND created_at = ANY($1::timestamptz[])`, y.instants); err != nil {
		return err
	}
	// The neutral emails those notices would send (the reset tells nobody anything).
	if _, err := y.tx.Exec(y.ctx, `DELETE FROM background_jobs WHERE feature = $1 AND kind = $2 AND status = 'QUEUED'
		AND (position('epochs.' in encode(payload, 'escape')) > 0 OR position('meals.' in encode(payload, 'escape')) > 0) AND created_at = ANY($3::timestamptz[])`, jobs.FeatureCore, notify.JobNoticeEmail, y.instants); err != nil {
		return err
	}
	// The "enrolment open" job the catalog queues for a window it saves: only the ones this seed
	// queued (none existed before it), so the reset tells nobody. The draw job stays.
	if _, err := y.tx.Exec(y.ctx, `DELETE FROM background_jobs WHERE kind = $1 AND status = 'QUEUED' AND NOT (job_id::text = ANY($2::text[]))`,
		catalog.JobEnrolmentOpen, y.openJobs); err != nil {
		return err
	}
	if _, err := y.tx.Exec(y.ctx, `DELETE FROM domain_events WHERE (type LIKE 'schulkern.epochs.%' OR type LIKE 'schulkern.meals.%') AND created_at = ANY($1::timestamptz[])`, y.instants); err != nil {
		return err
	}
	// The trail was emptied at the start of the reset (demo.go), so every row now is the seed's own.
	_, err := y.tx.Exec(y.ctx, `TRUNCATE admin_audit_log`)
	return err
}
