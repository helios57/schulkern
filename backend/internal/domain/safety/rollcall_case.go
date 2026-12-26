package safety

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// A child who is missing at the check-in, or gone after it, is a case of missing.go (REQ-CUST-SAFE-002, -003, -015). By the rule of her level her guardians are
// told at once, and the office when they do not answer in time; or the team and the school admins are told first, and one of them decides.

// JobWindow calls the office for a child whose guardians have not answered in time; its payload is the case.
const JobWindow = Name + ".parents_silent"

// finish writes what the finished list says of every child, opens the cases, and looks again after whoever comes later.
func (l *rollList) finish(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, by string) error {
	// A tick that came first, while this end waited for it, is on the list that is finished.
	end := now
	for _, c := range l.children {
		for _, w := range c.words {
			if w.kind == wordTick && w.half == l.half {
				end = later(end, w.tapped)
			}
		}
	}
	if err := tx.QueryRow(ctx, `UPDATE roll_calls SET done_at = $2, done_by = $3::uuid, open_since = NULL WHERE roll_call_id = $1::uuid RETURNING done_at`, l.id, end, by).Scan(&l.done); err != nil {
		return err
	}
	for _, c := range l.children {
		if err := l.ends(ctx, tx, c, c.held()); err != nil {
			return err
		}
		if err := l.settle(ctx, tx, now, d, c, by, ""); err != nil {
			return err
		}
	}
	if err := l.lookAt(ctx, tx, now, d, now.Add(lookEvery)); err != nil {
		return err
	}
	return changedRoll(ctx, tx, now, l.id)
}

// settle lets the cases of a child follow what was said of her until now, in the order in which it was seen: replay says whether she is missing, and here only what is
// stored of it changes. by is whoever finished the list; lastSeen are the words of the new report.
func (l *rollList) settle(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, c *rollChild, by, lastSeen string) error {
	if err := l.count(ctx, tx, c); err != nil {
		return err
	}
	_, day := replay(c.facts)
	if day.found != nil {
		if err := l.sighted(ctx, tx, now, c, day); err != nil {
			return err
		}
	}
	if day.case_ != nil {
		if by == "" && day.last != nil { // seen before the end of the list, and arrived after it
			by = day.last.userID
		}
		return l.report(ctx, tx, now, d, c, day, by, lastSeen)
	}
	return nil
}

// sighted ends the cases of a child that the last sighting of the day ends.
func (l *rollList) sighted(ctx context.Context, tx pgx.Tx, now time.Time, c *rollChild, day moment) error {
	list, err := readCases(ctx, tx, openOfChild, c.ID)
	if err != nil {
		return err
	}
	late := ""
	if t, a := day.found, l.now(c).arrived; a != nil && a.id == t.id && c.result == resultLate {
		if late = t.arrived; late == "" {
			late = clockOf(t.tapped)
		}
	}
	ends, stays := over(list, day.found.tapped, &day)
	for _, k := range ends {
		if stays {
			err = endSeen(ctx, tx, now, k, *day.found)
		} else {
			err = arrive(ctx, tx, now, k, late, *day.found)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// over is the one place that says which of the open cases of a child it ends that somebody knew at t where she was, and whether another one stays: then she is
// missing all the same, and nobody may read that she is found (R4). A case that began later than t stays. day is what replay says of a day of the check-in, nil
// when somebody closes another case: the cases that stand for the time in which she is missing by it stay, or every one when none does; and when she is not missing
// by it, the case of the check-in ends, also by a tick from just before Fertig that arrives late.
func over(list []*missingCase, t time.Time, day *moment) (ends []*missingCase, stays bool) {
	var missing *spell
	if day != nil {
		missing = day.case_
	}
	stands := func(k *missingCase) bool {
		if missing == nil {
			return false
		} else if missing.source == sourceEvacuation {
			return k.source == sourceEvacuation && !k.since.Before(missing.first.tapped)
		}
		return k.source != sourceEvacuation
	}
	if missing != nil && !slices.ContainsFunc(list, stands) {
		return nil, true
	}
	for _, k := range list {
		if stands(k) || k.since.After(t) && (day == nil || k.source == sourceEvacuation) {
			stays = true
		} else {
			ends = append(ends, k)
		}
	}
	return ends, stays
}

// endSeen ends a case of a child who was seen at t and is missing since a later alarm: nobody hears of it. While the police looks for her it stays,
// and says who saw her.
func endSeen(ctx context.Context, tx pgx.Tx, now time.Time, k *missingCase, t word) error {
	if k.policeKnows() {
		return seenBy(ctx, tx, now, k, t)
	}
	if err := foundAt(ctx, tx, k, t.tapped); err != nil {
		return err
	}
	if err := endQuietly(ctx, tx, now, k, outcomeReplaced); err != nil {
		return err
	}
	ended, err := caseByID(ctx, tx, k.id)
	if err == nil {
		*k = *ended
	}
	return err
}

// report opens the case of a child, or lets the one of today follow. One that nobody has closed on a day before ends as replaced, so that today's alarm goes out;
// whether the police looks for her goes on.
func (l *rollList) report(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, c *rollChild, day moment, by, lastSeen string) error {
	x := day.case_
	list, err := readCases(ctx, tx, openOfChild, c.ID)
	if err != nil {
		return err
	}
	var police *time.Time
	var policeBy *string
	var replaced []*missingCase
	// The case of the alarm was closed by a sighting that does not hold any more: she is gone since the alarm.
	if x.source == sourceEvacuation && !slices.ContainsFunc(list, func(k *missingCase) bool { return k.source == sourceEvacuation }) {
		gone := *x
		gone.source = sourceGone
		x = &gone
	}
	for _, old := range list {
		if x.source == sourceEvacuation && old.source != sourceEvacuation {
			continue // one for which the police looks for her: she was seen since
		}
		if command.Today(old.opened).Equal(command.Today(now)) {
			return follow(ctx, tx, now, old, x, day, by, lastSeen)
		}
		if old.policeKnows() {
			police, policeBy = old.police, &old.policeByID
		}
		if old.source == sourceEvacuation {
			continue
		}
		if err := endQuietly(ctx, tx, now, old, outcomeReplaced); err != nil {
			return err
		}
		replaced = append(replaced, old)
	}
	team, err := onsite.TeamAt(ctx, tx, now, d.Day, l.site.ID, l.level.ID)
	if err != nil {
		return err
	}
	if x.first.kind == wordTick {
		by = x.first.userID
	}
	// Whoever reports a child whom nobody expects at this moment is heard by the team, and one of them decides whether the guardians are alarmed.
	wait := l.rule.Wait || c.away()
	var since *time.Time
	if wait {
		since = &now
	}
	atOnce := x.source == sourceGone && !wait
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO missing_child_cases (student_id, source, drill, site_name, class_name, opened_at, opened_by, told, tells_office, parents_wait_since, roll_call_id, half, level_name, last_seen, police_at, police_by,
			since_at)
		VALUES ($1::uuid, $2, false, $3, $4, $5, NULLIF($6, '')::uuid, '', $7, $8, $9::uuid, $10, $11, $12, $13, NULLIF($14, '')::uuid, $15) RETURNING case_id::text`,
		c.ID, x.source, l.site.Name, c.Class, now, by, atOnce, since, l.id, int(x.half), l.level.Name, lastSeen, police, policeBy, x.first.tapped).Scan(&id); err != nil {
		return err
	}
	m, err := caseByID(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, old := range replaced {
		if err := handOver(ctx, tx, now, old); err != nil {
			return err
		}
	}
	if wait {
		if err := knows(ctx, tx, now, m, authz.RoleSchoolAdmin, team); err != nil {
			return err
		}
		if err := tellCase(ctx, tx, now, by, m, caseOpened, staffOf); err != nil {
			return err
		}
	} else {
		if err := tellParents(ctx, tx, now, "", by, m, d.rules.infoOnly); err != nil {
			return err
		}
		if err := awaitAnswer(ctx, tx, now, by, m, d.rules); err != nil {
			return err
		}
	}
	if m.waits() {
		rules, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		if err := decideBy(ctx, tx, now, m.id, now.Add(rules.takeOver)); err != nil {
			return err
		}
	}
	return changedCase(ctx, tx, now, m)
}

// follow lets the open case of the day say what holds now: since when she is missing, whether somebody had seen her before, and that a sighting which the police was
// told of does not hold any more. Whoever has heard that she was seen, or how a case of hers ended, hears that she is missing again; the others know it, and nobody
// is alarmed twice. But nobody waits for an answer any more about a child who was there.
func follow(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, x *spell, day moment, by, lastSeen string) error {
	alarm := c.source == sourceEvacuation
	// A tick at the assembly point stands, however late it arrives; one of the check-in that ends no case does not hold any more, or she is missing since.
	checkIn := c.seenState == storedState[statePresent]
	if checkIn && alarm {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM roll_call_marks WHERE student_id = $1::uuid AND tapped_at = $2)`, c.student, *c.seenAt).Scan(&checkIn); err != nil {
			return err
		}
	}
	// Two things leave the case open, and replay does not know them: a tick at the assembly point, and a parent who has her while the police looks for her. They
	// hold until somebody misses her after it; the end of the alarm of this case is no such word.
	var known *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT greatest(max(m.seen_at) FILTER (WHERE m.source = 'EVACUATION' AND NOT EXISTS (SELECT 1 FROM roll_call_marks k WHERE k.student_id = m.student_id AND k.tapped_at = m.seen_at)),
			max((SELECT max(a.answered_at) FROM missing_child_answers a WHERE a.case_id = m.case_id AND a.with_me AND NOT a.hint)))
		FROM missing_child_cases m WHERE m.student_id = $1::uuid AND m.closed_at IS NULL`, c.student).Scan(&known); err != nil {
		return err
	}
	var missed time.Time
	if x.first.id != c.id {
		missed = x.first.tapped
	}
	if day.last != nil && day.last.is(stateMissing) {
		missed, by = later(missed, day.last.tapped), day.last.userID
	}
	var users []string
	if known == nil || missed.After(*known) {
		var err error
		if users, err = audience(ctx, tx, now, c.id, heardOtherwise(c)); err != nil {
			return err
		}
	}
	if !checkIn && len(users) == 0 && (lastSeen == "" || lastSeen == c.lastSeen) && (alarm || c.source == x.source && c.since.Equal(x.first.tapped)) {
		return nil
	}
	if err := tx.QueryRow(ctx, `
		UPDATE missing_child_cases SET last_seen = CASE WHEN $2 = '' THEN last_seen ELSE $2 END, row_version = row_version + 1,
			source = CASE WHEN $5 THEN source ELSE $3 END, half = CASE WHEN $5 THEN half ELSE $6 END, since_at = CASE WHEN $5 THEN since_at ELSE $4 END,
			seen_state = CASE WHEN NOT $7 THEN seen_state END, seen_at = CASE WHEN NOT $7 THEN seen_at END, seen_by = CASE WHEN NOT $7 THEN seen_by END,
			seen_received_at = CASE WHEN NOT $7 THEN seen_received_at END
		WHERE case_id = $1::uuid RETURNING row_version, source, coalesce(since_at, opened_at), coalesce(half, 0)::int`, c.id, lastSeen, x.source, x.first.tapped, alarm, int(x.half), checkIn).Scan(&c.version, &c.source, &c.since, &c.half); err != nil {
		return err
	}
	what, actor := caseAgain, by
	if checkIn && (day.found == nil || day.found.tapped.Before(*c.seenAt)) {
		what, actor, c.unseen = caseUnseen, "", clockAt(c.seenAt)
	}
	if len(users) > 0 {
		if _, err := tellThem(ctx, tx, now, actor, c, what, users); err != nil {
			return err
		}
	}
	if c.source == sourceGone && !c.waits() {
		if err := escalate(ctx, tx, now, "", c); err != nil {
			return err
		}
	}
	return changedCase(ctx, tx, now, c)
}

// awaitAnswer is what follows once the guardians of a child of the check-in were alerted: they have their time to answer. Nobody waits for an answer about a
// child who was here and is gone, or when none of them could be reached.
func awaitAnswer(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase, r rollRules) error {
	if c.source == sourceGone || c.waits() {
		return escalate(ctx, tx, now, actor, c)
	}
	ends := now.Add(r.window)
	if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET window_ends = $2, row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING window_ends, row_version`, c.id, ends).Scan(&c.windowEnds, &c.version); err != nil {
		return err
	}
	return silentAt(ctx, tx, now, c.id, ends)
}

func silentAt(ctx context.Context, tx pgx.Tx, now time.Time, id string, at time.Time) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobWindow, Payload: []byte(id), RunAt: at, IdempotencyKey: JobWindow + ":" + id + ":" + at.UTC().Format(time.RFC3339Nano)})
}

// knows puts on the case whoever has one of the roles and the accounts named: they read it and hear what becomes of it. Whom a pickup restriction names does not.
func knows(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, roles authz.Role, users []string) error {
	if users == nil {
		users = []string{}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO missing_child_told (case_id, user_id, parent)
		SELECT $1::uuid, u.user_id, false FROM users u WHERE u.status = 'ACTIVE' AND NOT pickup_restricted($2::uuid, u.user_id, daterange($3::date, NULL))
		  AND (roles_at(u.user_id, u.roles, $4) & $5 <> 0 OR u.user_id = ANY($6::uuid[])) ON CONFLICT DO NOTHING`, c.id, c.student, command.Today(now), now, int32(roles), users)
	return err
}

// teamKnows puts the team of the list on the open cases of children about whom two people contradict each other: any of them decides, so all of them read the case.
func (l *rollList) teamKnows(ctx context.Context, tx pgx.Tx, now time.Time, d checkDay, children []*rollChild) error {
	for _, c := range children {
		list, err := readCases(ctx, tx, openOfChild, c.ID)
		if err != nil {
			return err
		}
		for _, k := range list {
			team, err := onsite.TeamAt(ctx, tx, now, d.Day, l.site.ID, l.level.ID)
			if err != nil {
				return err
			}
			if err := knows(ctx, tx, now, k, 0, team); err != nil {
				return err
			}
			if err := changedCase(ctx, tx, now, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// escalate calls the office: the guardians did not answer in time, do not know where the child is, or nobody of them could be reached. It is called again after
// each take-over time until somebody takes the case.
func escalate(ctx context.Context, tx pgx.Tx, now time.Time, actor string, c *missingCase) error {
	if c.escalated != nil || c.closed != nil {
		return nil
	}
	if err := knows(ctx, tx, now, c, authz.Office, nil); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET escalated_at = $2, tells_office = true, row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING escalated_at, row_version`,
		c.id, now).Scan(&c.escalated, &c.version); err != nil {
		return err
	}
	c.office = true
	if err := tellCase(ctx, tx, now, actor, c, caseEscalated, staffOf); err != nil {
		return err
	}
	return callAgain(ctx, tx, now, c)
}

func callAgain(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase) error {
	rules, err := readRules(ctx, tx, "")
	if err != nil {
		return err
	}
	return silentAt(ctx, tx, now, c.id, now.Add(rules.takeOver))
}

// Silent is the job at the end of the guardians' time, and then after each take-over time until somebody takes the case, on the day of the case until the school
// day is over.
func (s *Missing) Silent(ctx context.Context, job jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		if err := oneByOne(ctx, tx); err != nil {
			return err
		}
		list, err := readCases(ctx, tx, `WHERE m.case_id = $1::uuid AND m.closed_at IS NULL FOR UPDATE OF m`, string(job.Payload))
		if err != nil || len(list) == 0 {
			return err
		}
		c := list[0]
		if c.escalated == nil {
			if err := escalate(ctx, tx, now, "", c); err != nil {
				return err
			}
			return changedCase(ctx, tx, now, c)
		}
		rules, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		times, err := settings.ReadDay(ctx, tx)
		if err != nil || c.taken != nil || now.Before(c.escalated.Add(rules.takeOver)) || !command.Today(now).Equal(command.Today(c.opened)) || clockOf(now) >= times.Ends {
			return err
		}
		if err := tellCase(ctx, tx, now, "", c, caseEscalated, staffOf); err != nil {
			return err
		}
		return callAgain(ctx, tx, now, c)
	}))
}

const openOfChild = `WHERE m.student_id = $1::uuid AND m.closed_at IS NULL ORDER BY m.opened_at FOR UPDATE OF m`

// seenBy says on a case for which the police looks for the child who saw her last.
func seenBy(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, t word) error {
	if c.seenState == storedState[statePresent] && !t.tapped.After(*c.seenAt) {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE missing_child_cases SET seen_state = 'PRESENT', seen_at = $2, seen_by = NULLIF($3, '')::uuid, seen_received_at = $4, row_version = row_version + 1 WHERE case_id = $1::uuid`,
		c.id, t.tapped, t.userID, now); err != nil {
		return err
	}
	return changedCase(ctx, tx, now, c)
}

// arrive closes the case of a child whom somebody has seen; late is when she came, "" for in time. While the police looks for her, the case only says so.
func arrive(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, late string, t word) (err error) {
	by := t.userID
	if c.policeKnows() {
		if err := seenBy(ctx, tx, now, c, t); err != nil {
			return err
		}
		if c, err = caseByID(ctx, tx, c.id); err != nil {
			return err
		}
		if err := tellCase(ctx, tx, now, by, c, caseSeen, unseenBy(c)); err != nil {
			return err
		}
		return changedCase(ctx, tx, now, c)
	}
	outcome := outcomeFound
	if late != "" {
		outcome = outcomeLate
	}
	if err := foundAt(ctx, tx, c, t.tapped); err != nil {
		return err
	}
	if err := closeCase(ctx, tx, now, c, by, outcome, "", late); err != nil {
		return err
	}
	return changedCase(ctx, tx, now, c)
}

// reported closes the case of a child whose absence was reported meanwhile for the half-day of the check-in, also on a later day, or for this very time of it:
// whoever reported it knows where she is.
func reported(ctx context.Context, tx pgx.Tx, hooks *presence.Hooks, f presence.AbsenceChanged) error {
	if err := oneByOne(ctx, tx); err != nil {
		return err
	}
	list, err := readCases(ctx, tx, openOfChild, f.StudentID)
	if err != nil {
		return err
	}
	today := command.Today(f.At)
	for _, c := range list {
		day := command.Today(c.opened)
		if c.source == sourceEvacuation || c.policeKnows() {
			continue
		}
		days, err := hooks.On(ctx, tx, day, []string{c.student})
		if err != nil {
			return err
		}
		at, err := hooks.Now(ctx, tx, f.At, []string{c.student})
		if err != nil {
			return err
		}
		times, err := settings.ReadDay(ctx, tx)
		if err != nil {
			return err
		}
		away, half := days[c.student].AwayOn(presence.Absent), settings.Part(c.half)
		whole := half == settings.Morning && away.Morning || half == settings.Afternoon && away.Afternoon
		if !whole && !(day.Equal(today) && halfNow(times, clockOf(f.At)) == half && at[c.student].Why == presence.Absent) {
			continue
		}
		if err := closeCase(ctx, tx, f.At, c, f.ActorUserID, outcomeReported, "", ""); err != nil {
			return err
		}
		if err := changedCase(ctx, tx, f.At, c); err != nil {
			return err
		}
	}
	return nil
}

// closeLeft closes the cases of children who are not at the school any more: nobody looks for them here.
func closeLeft(ctx context.Context, tx pgx.Tx, now time.Time) error {
	if err := oneByOne(ctx, tx); err != nil {
		return err
	}
	list, err := readCases(ctx, tx, `WHERE m.closed_at IS NULL ORDER BY m.opened_at, m.case_id FOR UPDATE OF m`)
	if err != nil || len(list) == 0 {
		return err
	}
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.student
	}
	_, left, err := attending.At(ctx, tx, command.Today(now), ids...)
	if err != nil {
		return err
	}
	for _, c := range list {
		if _, ok := left[c.student]; !ok || c.policeKnows() {
			continue
		}
		if err := endQuietly(ctx, tx, now, c, outcomeLeft); err != nil {
			return err
		}
	}
	return nil
}

// endQuietly closes a case that nobody has to hear of any more; the open pages read it again.
func endQuietly(ctx context.Context, tx pgx.Tx, now time.Time, c *missingCase, outcome string) error {
	if err := tx.QueryRow(ctx, `UPDATE missing_child_cases SET closed_at = $2, outcome = $3, row_version = row_version + 1 WHERE case_id = $1::uuid RETURNING row_version`, c.id, now, outcome).Scan(&c.version); err != nil {
		return err
	}
	if outcome == outcomeReplaced {
		if err := handOver(ctx, tx, now, c); err != nil {
			return err
		}
	}
	return changedCase(ctx, tx, now, c)
}
