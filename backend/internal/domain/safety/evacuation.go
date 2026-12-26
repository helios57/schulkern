package safety

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// The assembly point (*Sammelplatz*; slice 7B.4, REQ-CUST-SAFE-008). An alarm takes over who is expected at its site when it starts, and nobody goes from
// that list. Ticks are facts that never change; what holds follows from all of them (stand). This file reads an alarm; starting, ticking and ending are in
// evacuation_start.go, evacuation_marks.go and evacuation_end.go.

// EventEvacuation is the type of the live event of an alarm. It names nobody.
var EventEvacuation = string((&safetyv1.EvacuationChanged{}).ProtoReflect().Descriptor().FullName())

// quietAfter is how long an alarm stays alive without a start or a tick.
const quietAfter = 30 * time.Minute

const (
	drill     = "DRILL"
	emergency = "EMERGENCY"
)

// Where somebody stands on the list.
const (
	expected    = "EXPECTED"
	justLeft    = "JUST_LEFT"
	aboutToCome = "ABOUT_TO_COME"
	away        = "AWAY"
	added       = "ADDED"
)

// What was answered about somebody who was open.
const (
	wentHome = "HOME"
	notYet   = "NOT_YET"
	found    = "FOUND"
	toCase   = "CASE"
)

// alarm is a row of evacuation_events.
type alarm struct {
	id, kind, siteID, site      string
	day                         time.Time
	unknown, school             bool
	comingFrom                  string
	started, counting, lastSign time.Time
	ended                       *time.Time
	notEnded                    bool
	endedBy, told               string
	expected, unanswered        int
	total                       numbers
	// missed are the children among the missing, once the alarm has ended.
	missed    []string
	version   int64
	startedBy string
}

// numbers are those of the end.
type numbers struct{ present, notHere, added, children, adults, visits int }

func (n numbers) missing() int { return n.children + n.adults + n.visits }

func (n numbers) wire() *safetyv1.EvacuationCount {
	return &safetyv1.EvacuationCount{Children: int32(n.children), Adults: int32(n.adults), Visits: int32(n.visits)}
}

// quiet reports whether the alarm takes no tick tapped at the instant: nobody had started or ticked for half an hour.
func (a *alarm) quiet(at time.Time) bool { return at.After(a.lastSign.Add(quietAfter)) }

// reopened: an emergency was started while the drill ran, and opened everybody again.
func (a *alarm) reopened() bool { return a.counting.After(a.started) }

// from is the instant from which the ticks count: the emergency after a drill, else the start of everything.
func (a *alarm) from() time.Time {
	if a.reopened() {
		return a.counting
	}
	return time.Time{}
}

const alarms = `
	SELECT e.event_id::text, e.kind, coalesce(e.site_id::text, ''), e.site_name, e.day, e.unknown, e.school, e.coming_from, e.started_at, e.counting_since,
	       e.last_sign_at, e.ended_at, e.not_ended, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(e.told, ''), e.expected, e.unanswered,
	       e.present, e.not_here, e.added, e.missing_children, e.missing_adults, e.missing_visits, e.row_version,
	       coalesce((SELECT v.first_name || ' ' || v.last_name FROM evacuation_starts s JOIN users v USING (user_id) WHERE s.event_id = e.event_id ORDER BY s.tapped_at, s.turned, s.start_id LIMIT 1), '')
	FROM evacuation_events e LEFT JOIN users u ON u.user_id = e.ended_by `

func readAlarms(ctx context.Context, db command.Querier, where string, args ...any) ([]*alarm, error) {
	rows, err := db.Query(ctx, alarms+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*alarm, error) {
		a := &alarm{}
		return a, r.Scan(&a.id, &a.kind, &a.siteID, &a.site, &a.day, &a.unknown, &a.school, &a.comingFrom, &a.started, &a.counting, &a.lastSign, &a.ended, &a.notEnded,
			&a.endedBy, &a.told, &a.expected, &a.unanswered, &a.total.present, &a.total.notHere, &a.total.added, &a.total.children, &a.total.adults, &a.total.visits,
			&a.version, &a.startedBy)
	})
}

// byID is the alarm with the ID, or the one that a start with this ID belongs to; with lock nobody else changes it meanwhile.
func byID(ctx context.Context, tx pgx.Tx, id string, lock bool) (*alarm, error) {
	if !command.IsUUID(id) {
		return nil, command.Missing("evacuation")
	}
	if lock {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM evacuation_events WHERE event_id = $1::uuid OR event_id = (SELECT event_id FROM evacuation_starts WHERE start_id = $1::uuid) FOR UPDATE`, id); err != nil {
			return nil, err
		}
	}
	list, err := readAlarms(ctx, tx, `WHERE e.event_id = $1::uuid OR e.event_id = (SELECT event_id FROM evacuation_starts WHERE start_id = $1::uuid)`, id)
	if err == nil && len(list) == 0 {
		err = command.Missing("evacuation")
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// somebody is a person of an alarm with her ticks.
type somebody struct {
	entry                  string
	id, student, who       string
	first, last, class     string
	levelID, level         string
	standing               string
	why                    int
	otherSite, from, until string
	remark, answer         string
	ticks                  []tick
	state                  state
	heads                  []tick
	hint                   *time.Time
	// missed: somebody said in the drill before the emergency that she is missing.
	missed bool
	// sight is what the ticks that arrived after the end say of her.
	sight    *tick
	reported bool
	name     string
}

func (p *somebody) kind() onsite.Kind {
	return map[string]onsite.Kind{"ADULT": onsite.Grownup, "CHILD": onsite.Child, "VISITOR": onsite.Visitor}[p.who]
}

func (p *somebody) full() string {
	if p.who == "VISITOR" {
		return p.name
	}
	return strings.TrimSpace(p.first + " " + p.last)
}

// missing: somebody says that she is missing, or nobody has ticked her although she was expected, was there in the drill before the emergency, or was said to
// be missing in it: whoever stood at the assembly point then can be back in the house, and whoever was missed was not found, whatever her standing.
func (p *somebody) missing() bool {
	return p.state == stateMissing || p.state == stateOpen && (p.standing == expected || p.hint != nil || p.missed)
}

// unsettled: she had just left or was about to come, and nobody has said anything about her.
func (p *somebody) unsettled() bool {
	return (p.standing == justLeft || p.standing == aboutToCome) && p.state == stateOpen && p.hint == nil && !p.missed
}

// shown: whoever was added and taken back stands on no list, unless somebody saw her after the end.
func (p *somebody) shown() bool {
	return p.standing != added || p.missing() || p.state == statePresent || p.sight != nil
}

var states = map[string]state{"PRESENT": statePresent, "MISSING": stateMissing, "NOT_HERE": stateNotHere, "OPEN": stateOpen}

// readPeople are the people of an alarm with what holds of each, the adults first, then the children and the visitors, by name.
func readPeople(ctx context.Context, db command.Querier, a *alarm) ([]*somebody, error) {
	rows, err := db.Query(ctx, `
		SELECT p.entry_id::text, p.person_id::text, coalesce(p.student_id::text, ''), p.who, p.first_name, p.last_name, p.class_name, coalesce(p.level_id::text, ''),
		       coalesce(l.name, ''), p.standing, p.why, p.other_site, p.from_time, p.until_time, p.remark, coalesce(p.answer, '')
		FROM evacuation_people p LEFT JOIN school_levels l USING (level_id) WHERE p.event_id = $1::uuid`, a.id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*somebody, error) {
		p := &somebody{}
		return p, r.Scan(&p.entry, &p.id, &p.student, &p.who, &p.first, &p.last, &p.class, &p.levelID, &p.level, &p.standing, &p.why, &p.otherSite, &p.from, &p.until, &p.remark, &p.answer)
	})
	if err != nil {
		return nil, err
	}
	of := make(map[string]*somebody, len(out))
	var all onsite.View
	for _, p := range out {
		of[p.entry] = p
		all.Here = append(all.Here, onsite.Entry{Somebody: onsite.Somebody{Kind: p.kind(), ID: p.id, First: p.first, Last: p.last}})
	}
	names := all.Names()
	ticks, err := ticksOf(ctx, db, a.id, "")
	if err != nil {
		return nil, err
	}
	for entry, list := range ticks {
		if p := of[entry]; p != nil {
			p.ticks = list
		}
	}
	// Only an emergency after a drill has ticks that do not count.
	from := a.from()
	for _, p := range out {
		p.name = names[p.id]
		counting, before := since(p.ticks, from)
		p.state, p.heads = stand(counting)
		switch was, heads := stand(before); was {
		case statePresent:
			p.hint = &heads[0].tapped
		case stateMissing:
			p.missed = true
		}
		p.sight = sight(p.ticks, from)
	}
	slices.SortStableFunc(out, func(x, y *somebody) int {
		return cmp.Or(cmp.Compare(x.kind(), y.kind()), strings.Compare(people.Sorted(x.name), people.Sorted(y.name)), strings.Compare(x.id, y.id))
	})
	return out, nil
}

// ticksOf are the ticks of an alarm by the entry of its list, in the order of the taps; student leaves out everybody else, "" nobody.
func ticksOf(ctx context.Context, db command.Querier, event, student string) (map[string][]tick, error) {
	rows, err := db.Query(ctx, `
		SELECT m.entry_id::text, m.mark_id::text, m.state, coalesce(m.user_id::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''), m.tapped_at, m.received_at, m.late, m.replaces::text[]
		FROM evacuation_marks m JOIN evacuation_people p USING (entry_id) LEFT JOIN users u USING (user_id) WHERE p.event_id = $1::uuid AND ($2 = '' OR p.student_id = NULLIF($2, '')::uuid)
		ORDER BY m.tapped_at, m.mark_id`, event, student)
	if err != nil {
		return nil, err
	}
	out := map[string][]tick{}
	var entry, said string
	var t tick
	_, err = pgx.ForEachRow(rows, []any{&entry, &t.id, &said, &t.userID, &t.by, &t.tapped, &t.received, &t.late, &t.replaces}, func() error {
		t.state = states[said]
		out[entry] = append(out[entry], t)
		t.replaces = nil
		return nil
	})
	return out, err
}

// count takes the numbers of a list.
func count(list []*somebody) numbers {
	var n numbers
	for _, p := range list {
		switch {
		case p.missing():
			switch p.who {
			case "CHILD":
				n.children++
			case "ADULT":
				n.adults++
			default:
				n.visits++
			}
		case p.state == statePresent && p.standing == added:
			n.added++
			n.present++
		case p.state == statePresent:
			n.present++
		case p.state == stateNotHere && p.standing != added:
			n.notHere++
		}
	}
	return n
}

func clockOf(t time.Time) string { return t.In(clock.Zurich).Format("15:04") }

func wireKind(kind string) safetyv1.EvacuationKind {
	if kind == emergency {
		return safetyv1.EvacuationKind_EVACUATION_KIND_EMERGENCY
	}
	return safetyv1.EvacuationKind_EVACUATION_KIND_DRILL
}

// wire is the alarm as the pages show it; without numbers for a reader who does not see everybody of the site.
func (a *alarm) wire(now time.Time, noNumbers, mine bool) *safetyv1.Evacuation {
	out := &safetyv1.Evacuation{Id: a.id, Kind: wireKind(a.kind), Day: command.WireDay(a.day), Since: clockOf(a.started), StartedBy: a.startedBy, LastSign: clockOf(a.lastSign), Mine: mine}
	if a.siteID != "" || a.site != "" {
		out.Site = &safetyv1.AttendancePlace{Id: a.siteID, Name: a.site}
	}
	if a.ended == nil {
		if out.Quiet = a.quiet(now); !out.Quiet {
			out.QuietInSeconds = int32(a.lastSign.Add(quietAfter).Sub(now)/time.Second) + 1
		}
		return out
	}
	out.End = &safetyv1.EvacuationEnd{Clock: clockOf(*a.ended), By: a.endedBy, Told: a.told, NotEnded: a.notEnded, Minutes: int32(a.ended.Sub(a.started) / time.Minute)}
	if !noNumbers {
		out.End.Missing, out.Unanswered = a.total.wire(), int32(a.unanswered)
	}
	return out
}

func (t tick) wire() *safetyv1.EvacuationTick {
	return &safetyv1.EvacuationTick{Id: t.id, State: t.state, By: t.by, Clock: clockOf(t.tapped)}
}

var wireStanding = map[string]safetyv1.EvacuationGroup{
	expected: safetyv1.EvacuationGroup_EVACUATION_GROUP_EXPECTED, justLeft: safetyv1.EvacuationGroup_EVACUATION_GROUP_JUST_LEFT,
	aboutToCome: safetyv1.EvacuationGroup_EVACUATION_GROUP_ABOUT_TO_COME, away: safetyv1.EvacuationGroup_EVACUATION_GROUP_AWAY,
	added: safetyv1.EvacuationGroup_EVACUATION_GROUP_ADDED,
}

var wireWho = map[string]safetyv1.EvacuationWho{"ADULT": safetyv1.EvacuationWho_EVACUATION_WHO_ADULT, "CHILD": safetyv1.EvacuationWho_EVACUATION_WHO_CHILD,
	"VISITOR": safetyv1.EvacuationWho_EVACUATION_WHO_VISITOR}

var wireAnswer = map[string]safetyv1.EvacuationAnswer{wentHome: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_HOME, notYet: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_NOT_YET,
	found: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_FOUND, toCase: safetyv1.EvacuationAnswer_EVACUATION_ANSWER_CASE}

func (p *somebody) wire() *safetyv1.EvacuationPerson {
	out := &safetyv1.EvacuationPerson{Id: p.id, Name: p.name, FullName: p.full(), ClassName: p.class, Who: wireWho[p.who], LevelId: p.levelID, Level: p.level,
		Group: wireStanding[p.standing], Note: safetyv1.AttendanceNote(p.why), Site: p.otherSite, From: p.from, Until: p.until, Remark: p.remark, Reported: p.reported, Missed: p.missed,
		State: p.state, Answer: wireAnswer[p.answer]}
	for _, t := range p.heads {
		out.Ticks = append(out.Ticks, t.wire())
	}
	if p.hint != nil {
		out.Hint = clockOf(*p.hint)
	}
	if p.sight != nil {
		out.Late = p.sight.wire()
	}
	return out
}

// counter is who may work with the alarms.
func counter(ctx context.Context, action authz.Action) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), action) {
		err = command.Denied("evacuation")
	}
	return p, err
}

// keptFrom are the children whom a pickup restriction keeps from the caller, of a read and of a command.
func keptFrom(ctx context.Context) []string {
	if again, ok := people.Again(ctx); ok {
		return people.LeftOut(again)
	}
	return people.LeftOut(ctx)
}

// withoutNumbers reports whether the reader sees not everybody of a site (REQ-CUST-SAFE-012), for a read and for a command.
func withoutNumbers(ctx context.Context, tx pgx.Tx, now time.Time, siteID string) (bool, error) {
	kept := keptFrom(ctx)
	if len(kept) == 0 {
		return false, nil
	}
	today := command.Today(now)
	closed, err := onsite.SitesOf(ctx, tx, kept, today, today)
	return closed[siteID], err
}

// without returns the list without the children whom a pickup restriction keeps from the reader: her answers know nothing of them. They are on the list of a
// site whose numbers she reads when they are there for a day only.
func without(ctx context.Context, list []*somebody) []*somebody {
	kept := keptFrom(ctx)
	if len(kept) == 0 {
		return list
	}
	return slices.DeleteFunc(slices.Clone(list), func(p *somebody) bool { return slices.Contains(kept, p.student) })
}

// asRead gives an alarm that has ended the numbers of the reader, from whom children can be kept.
func (a *alarm) asRead(ctx context.Context, tx pgx.Tx) error {
	if a.ended == nil || len(people.LeftOut(ctx)) == 0 {
		return nil
	}
	list, err := readPeople(ctx, tx, a)
	if err != nil {
		return err
	}
	a.recount(without(ctx, list))
	return nil
}

func (a *alarm) recount(list []*somebody) {
	a.total, a.expected, a.unanswered = count(list), 0, 0
	for _, p := range list {
		if p.standing == expected {
			a.expected++
		}
		if p.missing() && p.answer == "" {
			a.unanswered++
		}
	}
}

// asks is the name of whom a reader without numbers asks for them.
func (s *Attendance) asks(ctx context.Context, tx pgx.Tx, now time.Time, siteID, userID string) (string, error) {
	d, err := s.onsite.On(ctx, tx, now, command.Today(now))
	if err != nil {
		return "", err
	}
	return onsite.WhoCounts(ctx, tx, now, d, siteID, clockOf(now), userID)
}

// ListRunningEvacuations are the alarms that run, for the red bar.
func (s *Attendance) ListRunningEvacuations(ctx context.Context, _ *safetyv1.ListRunningEvacuationsRequest) (*safetyv1.ListRunningEvacuationsResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.ListRunningEvacuationsResponse{}
	err = s.run.Read(ctx, "reading the alarms that run", func(tx pgx.Tx, now time.Time) error {
		list, err := readAlarms(ctx, tx, `WHERE e.ended_at IS NULL OR ($1 AND e.not_ended AND e.unanswered > 0) ORDER BY e.started_at, e.event_id`, p.Roles.Has(authz.RoleSchoolAdmin))
		if err != nil {
			return err
		}
		for _, a := range list {
			if a.ended != nil {
				no, err := withoutNumbers(ctx, tx, now, a.siteID)
				if err != nil {
					return err
				}
				if err := a.asRead(ctx, tx); err != nil {
					return err
				}
				if a.unanswered > 0 {
					out.Open = append(out.Open, a.wire(now, no, true))
				}
				continue
			}
			var mine bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM evacuation_told WHERE event_id = $1::uuid AND user_id = $2::uuid)`, a.id, p.UserID).Scan(&mine); err != nil {
				return err
			}
			out.Running = append(out.Running, a.wire(now, true, mine))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetEvacuation is an alarm with everybody on its list.
func (s *Attendance) GetEvacuation(ctx context.Context, req *safetyv1.GetEvacuationRequest) (*safetyv1.GetEvacuationResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetEvacuationResponse{}
	err = s.run.Read(ctx, "reading an alarm", func(tx pgx.Tx, now time.Time) error {
		a, err := byID(ctx, tx, req.GetEvacuationId(), false)
		if err != nil {
			return err
		}
		list, err := readPeople(ctx, tx, a)
		if err != nil {
			return err
		}
		if a.ended == nil {
			if err := s.reported(ctx, tx, now, a, list); err != nil {
				return err
			}
		}
		if a.ended != nil && len(people.LeftOut(ctx)) > 0 {
			a.recount(without(ctx, list))
		}
		if out.NoNumbers, err = withoutNumbers(ctx, tx, now, a.siteID); err != nil {
			return err
		}
		if out.NoNumbers {
			if out.AskName, err = s.asks(ctx, tx, now, a.siteID, p.UserID); err != nil {
				return err
			}
		}
		levels, err := places(ctx, tx, levelList)
		if err != nil {
			return err
		}
		for _, l := range levels {
			out.Levels = append(out.Levels, l.wire())
		}
		var told bool
		if err := tx.QueryRow(ctx, `
			SELECT u.first_name || ' ' || u.last_name, EXISTS (SELECT 1 FROM evacuation_told WHERE event_id = $1::uuid AND user_id = $2::uuid)
			FROM users u WHERE u.user_id = $2::uuid`, a.id, p.UserID).Scan(&out.Me, &told); err != nil {
			return err
		}
		out.Evacuation = a.wire(now, out.NoNumbers, told)
		for _, x := range list {
			if !x.shown() {
				continue
			}
			out.People = append(out.People, x.wire())
			out.Counting = out.Counting || slices.ContainsFunc(x.ticks, func(t tick) bool { return t.userID == p.UserID })
		}
		d, err := settings.ReadDay(ctx, tx)
		if err != nil {
			return err
		}
		out.Unknown, out.School, out.DayUntil, out.Reopened, out.ComingFrom = a.unknown, a.school, d.Ends, a.reopened(), a.comingFrom
		out.Clock = clockOf(now)
		out.MayAnswer = a.unanswered > 0 && !out.NoNumbers && (!a.notEnded || p.Roles.Has(authz.RoleSchoolAdmin))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// reported marks whoever was expected at the start and is reported absent now: she stays on the list, with that beside her name.
func (s *Attendance) reported(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, list []*somebody) error {
	d, err := s.onsite.On(ctx, tx, now, a.day)
	if err != nil {
		return err
	}
	at := clockOf(a.started)
	gone := map[string]bool{}
	for _, x := range d.People {
		gone[x.ID] = slices.ContainsFunc(x.Stays, func(y onsite.Stay) bool { return y.State == onsite.Gone && y.From <= at && at < y.Until })
	}
	for _, p := range list {
		p.reported = p.standing == expected && p.who == "CHILD" && gone[p.id]
	}
	return nil
}

// changedAlarm tells the open pages that something changed, naming nobody.
func changedAlarm(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm) error {
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers, events.ScopeCare}, Type: EventEvacuation, EntityID: a.id, RowVersion: a.version})
}

// touch counts a change of the alarm, with its last sign.
func touch(ctx context.Context, tx pgx.Tx, a *alarm) error {
	return tx.QueryRow(ctx, `UPDATE evacuation_events SET kind = $2, started_at = $3, counting_since = $4, last_sign_at = $5, row_version = row_version + 1 WHERE event_id = $1::uuid RETURNING row_version`,
		a.id, a.kind, a.started, a.counting, a.lastSign).Scan(&a.version)
}
