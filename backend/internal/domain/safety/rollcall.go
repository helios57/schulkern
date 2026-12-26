package safety

import (
	"context"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// EventRollCall is the type of the live event of a check-in list. It names nobody.
var EventRollCall = string((&safetyv1.RollCallChanged{}).ProtoReflect().Descriptor().FullName())

// RollCalls implements RollCallService: the check-in of a half-day (REQ-CUST-SAFE-001 to -003, -006; UJ-09.S1, S10, S11, S50, S98). What was said
// together is in rollcall_verdict.go, the lists in rollcall_list.go, a missing child becomes a case in rollcall_case.go, and the deadlines are in rollcall_due.go.
type RollCalls struct {
	safetyv1.UnimplementedRollCallServiceServer
	run    command.Runner
	onsite *onsite.Hooks
	duty   *duty.Hooks
	keys   *crypto.Keys
}

// NewRollCalls returns the service; keys open the important information of a child.
func NewRollCalls(run command.Runner, o *onsite.Hooks, d *duty.Hooks, keys *crypto.Keys) *RollCalls {
	return &RollCalls{run: run, onsite: o, duty: d, keys: keys}
}

func caller(ctx context.Context, action authz.Action, what string) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), action) {
		err = command.Denied(what)
	}
	return p, err
}

// maxLastSeen is the longest text about where a child was seen last.
const maxLastSeen = 120

// ownRoll reports whether somebody belongs to the team of a list: by core/onsite, or because she stands in for whoever is responsible for one of the children.
func (s *RollCalls) ownRoll(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, l *rollList, userID string) (bool, error) {
	team, err := onsite.TeamAt(ctx, tx, now, d.Day, l.site.ID, l.level.ID)
	if err != nil || slices.Contains(team, userID) {
		return err == nil, err
	}
	whom, err := s.duty.StandsInFor(ctx, tx, now, userID)
	return slices.ContainsFunc(l.children, func(c *rollChild) bool { return slices.Contains(whom, c.ID) }), err
}

// mayTick refuses whoever neither belongs to the team of the list nor to the office.
func (s *RollCalls) mayTick(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, l *rollList, p session.Principal) error {
	if p.Roles&authz.Office != 0 {
		return nil
	}
	own, err := s.ownRoll(ctx, tx, now, d, l, p.UserID)
	if err == nil && !own {
		err = command.Denied("roll_call")
	}
	return err
}

// siteOf is the site of a request; a school with sites needs one.
func siteOf(ctx context.Context, tx pgx.Tx, id string) (place, error) {
	sites, err := places(ctx, tx, siteList)
	if err != nil {
		return place{}, err
	}
	if id == "" && len(sites) > 0 {
		return place{}, command.Invalid("site_id")
	}
	return pick(sites, id, nil)
}

// halfOf reads a half-day of a request.
func halfOf(p corev1.DayPart) (settings.Part, error) {
	if half := settings.Part(p); half == settings.Morning || half == settings.Afternoon {
		return half, nil
	}
	return 0, command.Invalid("part")
}

// GetRollCalls are the lists of a site for a half-day.
func (s *RollCalls) GetRollCalls(ctx context.Context, req *safetyv1.GetRollCallsRequest) (*safetyv1.GetRollCallsResponse, error) {
	p, err := caller(ctx, authz.ActionRollCall, "roll_call")
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetRollCallsResponse{}
	err = s.run.Read(ctx, "reading the check-in", func(tx pgx.Tx, now time.Time) error {
		at, today := now.In(clock.Zurich).Format("15:04"), command.Today(now)
		day := today
		if req.GetDay() != nil {
			var ok bool
			if day, ok = command.Day(req.GetDay()); !ok {
				return command.Invalid("day")
			}
		}
		site, err := siteOf(ctx, tx, req.GetSiteId())
		if err != nil {
			return err
		}
		d, err := s.day(ctx, tx, now, day)
		if err != nil {
			return err
		}
		half := halfNow(d.Times, at)
		if req.GetPart() != 0 || !day.Equal(today) {
			if half, err = halfOf(req.GetPart()); err != nil {
				return err
			}
		}
		out.Day, out.Part, out.Clock = command.WireDay(day), corev1.DayPart(half), at
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT phone FROM school_settings), '')`).Scan(&out.SchoolPhone); err != nil {
			return err
		}
		if day.After(today) {
			return nil
		}
		lists, err := rolls(ctx, tx, now, d, half, site, nil)
		if err != nil {
			return err
		}
		closed, err := withoutNumbers(ctx, tx, now, site.ID)
		if err != nil {
			return err
		}
		// The afternoon can be ticked from the beginning of its Übergang on: a child who was here in the morning is not here again by that.
		opens := day.Equal(today) && (half == settings.Morning || halfNow(d.Times, at) == half)
		home, err := onsite.HomeLevels(ctx, tx, d.Day, site.ID, p.UserID)
		if err != nil {
			return err
		}
		// Whoever only coaches a child of another level ticks there too, and finds it folded.
		known := slices.ContainsFunc(lists, func(l *rollList) bool { return home[l.level.ID] })
		for _, l := range lists {
			w := l.wire()
			team, err := s.ownRoll(ctx, tx, now, d, l, p.UserID)
			if err != nil {
				return err
			}
			w.Own = team && (home[l.level.ID] || !known)
			w.MayTick = opens && (team || p.Roles&authz.Office != 0)
			w.MayFinish = w.MayTick && l.done == nil && !closed
			w.Overdue = day.Equal(today) && l.done == nil && w.Due != "" && at >= w.Due
			for i, e := range w.Entries {
				if err := caseOf(ctx, tx, p, l.children[i].open, e); err != nil {
					return err
				}
			}
			out.Lists = append(out.Lists, w)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// caseOf puts the open case of a child on her row, for whoever may read it.
func caseOf(ctx context.Context, tx pgx.Tx, p session.Principal, c *missingCase, e *safetyv1.RollCallEntry) error {
	if c == nil {
		return nil
	}
	e.ParentsWait = c.waits()
	who, err := relationTo(ctx, tx, p, c)
	if err == nil && who.staff {
		e.CaseId = c.id
	}
	return err
}

var tickStates = map[rollState]state{rollHere: statePresent, rollMissing: stateMissing, rollOpen: stateOpen}

func checkMarks(marks []*safetyv1.RollCallMark) error {
	if n := len(marks); n == 0 || n > maxMarks {
		return command.Invalid("marks")
	}
	for _, m := range marks {
		arrived, err := command.Clock("arrived", m.GetArrived())
		switch {
		case !command.IsUUID(m.GetId()):
			return command.Invalid("mark_id")
		case !command.IsUUID(m.GetStudentId()):
			return command.Invalid("student_id")
		case tickStates[m.GetState()] == 0:
			return command.Invalid("state")
		case err != nil || arrived != "" && m.GetState() != rollHere:
			return command.Invalid("arrived")
		case utf8.RuneCountInString(m.GetLastSeen()) > maxLastSeen:
			return command.Invalid("last_seen")
		case len(m.GetReplaces()) > maxReplaced || slices.ContainsFunc(m.GetReplaces(), func(id string) bool { return !command.IsUUID(id) }):
			return command.Invalid("replaces")
		case m.GetDecides() && m.GetState() == rollOpen:
			return command.Invalid("decides")
		}
	}
	return nil
}

// known refuses a tick that replaces itself or one that nobody has heard of: what it replaces is stored, or stands before it in the call.
func known(ctx context.Context, tx pgx.Tx, day time.Time, marks []*safetyv1.RollCallMark) error {
	var before, asked []string
	for _, m := range marks {
		for _, id := range m.GetReplaces() {
			if !slices.Contains(before, id) {
				asked = append(asked, id)
			}
		}
		before = append(before, m.GetId())
	}
	var all bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM unnest($1::uuid[]) x (id) WHERE NOT EXISTS (SELECT FROM roll_call_marks m WHERE m.mark_id = x.id AND m.day = $2::date))`, asked, day).Scan(&all)
	if err == nil && !all {
		err = command.Invalid("replaces")
	}
	return err
}

// oneByOne lets everything that writes a statement about a child, a case or a look at a list come one after the other: replay reads the whole day of a child, on the
// lists of both half-days and of every site, and her cases of the days before. Whoever writes takes it before he reads what he decides from.
func oneByOne(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('safety.roll_calls'))`)
	return err
}

// MarkRollCall takes ticks, in any order. Each has an ID from its device and counts once, so the call needs no key.
func (s *RollCalls) MarkRollCall(ctx context.Context, req *safetyv1.MarkRollCallRequest) (*safetyv1.MarkRollCallResponse, error) {
	p, err := caller(ctx, authz.ActionRollCall, "roll_call")
	if err != nil {
		return nil, err
	}
	half, err := halfOf(req.GetPart())
	if err != nil {
		return nil, err
	}
	day, ok := command.Day(req.GetDay())
	if !ok {
		return nil, command.Invalid("day")
	}
	if err := checkMarks(req.GetMarks()); err != nil {
		return nil, err
	}
	marks := req.GetMarks()
	out := &safetyv1.MarkRollCallResponse{}
	now := s.run.Clock.Now()
	err = pgx.BeginFunc(ctx, s.run.Pool, askingAgain(ctx, func(tx pgx.Tx) error {
		out.NotTaken = nil
		left := func(reason string, marks ...*safetyv1.RollCallMark) {
			for _, m := range marks {
				out.NotTaken = append(out.NotTaken, &safetyv1.RollCallNotTaken{Id: m.GetId(), StudentId: m.GetStudentId(), Reason: reason})
			}
		}
		if !day.Equal(command.Today(now)) {
			left("too_late", marks...)
			return nil
		}
		if err := oneByOne(ctx, tx); err != nil {
			return err
		}
		d, err := s.day(ctx, tx, now, day)
		if err != nil {
			return err
		}
		if half == settings.Afternoon && halfNow(d.Times, now.In(clock.Zurich).Format("15:04")) != half {
			return command.Refused("too_early")
		}
		if err := known(ctx, tx, day, marks); err != nil {
			return err
		}
		lists, lost, err := listsWith(ctx, tx, now, d, half, marks)
		if err != nil {
			return err
		}
		of := func(l *rollList) func(m *safetyv1.RollCallMark) bool {
			return func(m *safetyv1.RollCallMark) bool {
				return slices.ContainsFunc(l.children, func(c *rollChild) bool { return c.ID == m.GetStudentId() })
			}
		}
		var took []*rollList
		var refused error
		if left("student", lost...); len(lost) > 0 {
			refused = command.Missing("student")
		}
		for _, l := range lists {
			switch err := s.mayTick(ctx, tx, now, d, l, p); {
			case err != nil && status.Code(err) != codes.PermissionDenied:
				return err
			case err != nil:
				refused = err
				for _, m := range marks {
					if of(l)(m) {
						left("roll_call", m)
					}
				}
				marks = slices.DeleteFunc(slices.Clone(marks), of(l))
				continue
			}
			took = append(took, l)
		}
		if len(took) == 0 {
			return refused // nothing of the call was taken
		}
		// What comes late about the morning also changes what the lists of the afternoon say.
		var after, then []*rollList
		if half == settings.Morning && halfNow(d.Times, clockOf(now)) == settings.Afternoon {
			if after, _, err = listsWith(ctx, tx, now, d, settings.Afternoon, marks); err != nil {
				return err
			}
		}
		for _, l := range took {
			if err := l.hold(ctx, tx); err != nil {
				return err
			}
			if err := l.takeAll(ctx, tx, now, d, marks, p); err != nil {
				return err
			}
		}
		if len(after) > 0 {
			if then, _, err = listsWith(ctx, tx, now, d, settings.Afternoon, marks); err != nil {
				return err
			}
		}
		for i, l := range then {
			if err := l.hold(ctx, tx); err != nil {
				return err
			}
			for _, c := range l.children {
				if err := l.count(ctx, tx, c); err != nil {
					return err
				}
			}
			if err := l.changed(ctx, tx, now, d, after[i].differing()); err != nil {
				return err
			}
		}
		return nil
	}))
	if err != nil {
		return nil, s.run.Done("ticking at the check-in", err)
	}
	s.run.Woken()
	return out, nil
}

// listsWith are the lists on which the students of the ticks stand, and the ticks about whoever is on none.
func listsWith(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, half settings.Part, marks []*safetyv1.RollCallMark) (out []*rollList, lost []*safetyv1.RollCallMark, err error) {
	sites, err := places(ctx, tx, siteList)
	if err != nil {
		return nil, nil, err
	}
	if len(sites) == 0 {
		sites = []place{{}}
	}
	left := map[string]bool{}
	for _, m := range marks {
		left[m.GetStudentId()] = true
	}
	for _, site := range sites {
		lists, err := rolls(ctx, tx, now, d, half, site, nil)
		if err != nil {
			return nil, nil, err
		}
		for _, l := range lists {
			before := len(left)
			for _, c := range l.children {
				delete(left, c.ID)
			}
			if len(left) < before {
				out = append(out, l)
			}
		}
	}
	for _, m := range marks {
		if left[m.GetStudentId()] {
			lost = append(lost, m)
		}
	}
	return out, lost, nil
}

// takeAll stores the ticks of a list, and then decides once about each child from everything that is known.
func (l *rollList) takeAll(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, marks []*safetyv1.RollCallMark, p session.Principal) error {
	var changed []*rollChild
	lastSeen, was := map[string]string{}, l.differing()
	for _, m := range marks {
		i := slices.IndexFunc(l.children, func(c *rollChild) bool { return c.ID == m.GetStudentId() })
		if i < 0 {
			continue
		}
		c := l.children[i]
		added, err := l.take(ctx, tx, now, c, m, p)
		if err != nil {
			return err
		}
		if !added {
			continue
		}
		if m.GetLastSeen() != "" {
			lastSeen[c.ID] = m.GetLastSeen()
		}
		if !slices.Contains(changed, c) {
			changed = append(changed, c)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	for _, c := range changed {
		if l.done != nil && !c.ended { // she came on the list after its end
			if err := l.ends(ctx, tx, c, heldNone); err != nil {
				return err
			}
		}
		if err := l.settle(ctx, tx, now, d, c, "", lastSeen[c.ID]); err != nil {
			return err
		}
	}
	return l.changed(ctx, tx, now, d, was)
}

// changed is what follows on a list from new statements: who decides between two who contradict each other since then, was are those who did before, and the next look.
func (l *rollList) changed(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, was []*rollChild) error {
	anew := slices.DeleteFunc(l.differing(), func(c *rollChild) bool {
		return slices.ContainsFunc(was, func(o *rollChild) bool { return o.ID == c.ID })
	})
	if err := l.teamKnows(ctx, tx, now, d, anew); err != nil {
		return err
	}
	if err := l.awaitLook(ctx, tx, now, d, len(anew) > 0); err != nil {
		return err
	}
	return changedRoll(ctx, tx, now, l.id)
}

// take stores a tick; false for one that is there already. The time of a tap is counted back from its arrival, so a slow network makes it later than it was; but
// whoever answers a tick has seen it, and is later.
func (l *rollList) take(ctx context.Context, tx pgx.Tx, now time.Time, c *rollChild, m *safetyv1.RollCallMark, p session.Principal) (bool, error) {
	tapped, err := tappedAt(now, m.GetAgoMs())
	if err != nil {
		return false, err
	}
	tapped = tapped.Truncate(time.Microsecond) // as the database keeps it
	for _, w := range c.words {
		if w.kind == wordTick && slices.Contains(m.GetReplaces(), w.id) && !tapped.After(w.tapped) {
			tapped = w.tapped.Add(time.Microsecond)
		}
	}
	w := word{kind: wordTick, half: l.half, arrived: m.GetArrived(), decides: m.GetDecides(), tick: tick{id: m.GetId(), state: tickStates[m.GetState()], userID: p.UserID, tapped: tapped}}
	tag, err := tx.Exec(ctx, `
		INSERT INTO roll_call_marks (mark_id, student_id, day, half, state, arrived, user_id, tapped_at, received_at, replaces, decides)
		VALUES ($1::uuid, $2::uuid, $3::date, $4, $5, $6, $7::uuid, $8, $9, $10::uuid[], $11)
		ON CONFLICT (mark_id) DO NOTHING`, w.id, c.ID, l.day, int(l.half), storedState[w.state], w.arrived, p.UserID, tapped, now, append([]string{}, m.GetReplaces()...), w.decides)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	c.words = append(c.words, w)
	return true, nil
}

// FinishRollCall finishes a list: whoever is missing without a report becomes a case.
func (s *RollCalls) FinishRollCall(ctx context.Context, req *safetyv1.FinishRollCallRequest) (*safetyv1.FinishRollCallResponse, error) {
	p, err := caller(ctx, authz.ActionRollCall, "roll_call")
	if err != nil {
		return nil, err
	}
	half, err := halfOf(req.GetPart())
	if err != nil {
		return nil, err
	}
	out := &safetyv1.FinishRollCallResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "FinishRollCall", out, func(tx pgx.Tx, now time.Time) error {
		if err := oneByOne(ctx, tx); err != nil {
			return err
		}
		site, err := siteOf(ctx, tx, req.GetSiteId())
		if err != nil {
			return err
		}
		today, at := command.Today(now), now.In(clock.Zurich).Format("15:04")
		d, err := s.day(ctx, tx, now, today)
		if err != nil {
			return err
		}
		if half == settings.Afternoon && halfNow(d.Times, at) != half {
			return command.Refused("too_early")
		}
		level := req.GetLevelId()
		lists, err := rolls(ctx, tx, now, d, half, site, &level)
		if err != nil {
			return err
		}
		if len(lists) == 0 {
			return command.Invalid("level_id")
		}
		if err := s.mayTick(ctx, tx, now, d, lists[0], p); err != nil {
			return err
		}
		if no, err := withoutNumbers(ctx, tx, now, site.ID); err != nil || no {
			if err == nil {
				err = command.Refused("ask_office")
			}
			return err
		}
		l := lists[0]
		if err := l.hold(ctx, tx); err != nil {
			return err
		}
		if l.done != nil {
			return command.Refused("done")
		}
		// Two people contradict each other about a child: whoever finishes says first which holds.
		if two := l.differing(); len(two) > 0 {
			if slices.ContainsFunc(two, func(c *rollChild) bool { return slices.Contains(keptFrom(ctx), c.ID) }) {
				return command.Refused("ask_office")
			}
			return command.Stale()
		}
		missing := l.missing()
		is, hers := []string{}, []string{}
		for _, c := range missing {
			if is = append(is, c.ID); !slices.Contains(keptFrom(ctx), c.ID) {
				hers = append(hers, c.ID)
			}
		}
		slices.Sort(is)
		slices.Sort(hers)
		said := slices.Compact(slices.Sorted(slices.Values(req.GetMissingIds())))
		if len(hers) < len(is) && slices.Equal(said, hers) {
			return command.Refused("ask_office") // somebody is missing whom she cannot name
		}
		if !slices.Equal(said, is) {
			return command.Stale()
		}
		return l.finish(ctx, tx, now, d, p.UserID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
