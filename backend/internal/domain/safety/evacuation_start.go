package safety

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// maxAgo is how long a tap may have waited on a device: longer than any day at school.
const maxAgo = 7 * 24 * time.Hour

// tappedAt counts back from now: the clock of the device never counts.
func tappedAt(now time.Time, agoMs int64) (time.Time, error) {
	if agoMs < 0 || agoMs > maxAgo.Milliseconds() {
		return time.Time{}, command.Invalid("ago_ms")
	}
	return now.Add(-time.Duration(agoMs) * time.Millisecond), nil
}

// alive reports whether a start tapped at the instant belongs to the alarm: on its day, no longer than half an hour after the last start or tick, and at
// most as long before its start (a device without a network that started first).
func (a *alarm) alive(at time.Time) bool {
	return command.Today(at).Equal(a.day) && !a.quiet(at) && !at.Before(a.started.Add(-quietAfter))
}

// StartEvacuation starts an alarm at a site, or joins the one that runs.
func (s *Attendance) StartEvacuation(ctx context.Context, req *safetyv1.StartEvacuationRequest) (*safetyv1.StartEvacuationResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	kind := map[safetyv1.EvacuationKind]string{safetyv1.EvacuationKind_EVACUATION_KIND_DRILL: drill, safetyv1.EvacuationKind_EVACUATION_KIND_EMERGENCY: emergency}[req.GetKind()]
	if kind == "" {
		return nil, command.Invalid("kind")
	}
	out := &safetyv1.StartEvacuationResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "StartEvacuation", out, func(tx pgx.Tx, now time.Time) error {
		tapped, err := tappedAt(now, req.GetAgoMs())
		if err != nil {
			return err
		}
		sites, err := places(ctx, tx, siteList)
		if err != nil {
			return err
		}
		if req.GetSiteId() == "" && len(sites) > 0 {
			return command.Invalid("site_id")
		}
		site, err := pick(sites, req.GetSiteId(), func() (string, error) { return "", nil })
		if err != nil {
			return err
		}
		// Two starts at a site come one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('evacuation:' || $1))`, site.ID); err != nil {
			return err
		}
		start := func(a *alarm) error {
			_, err := tx.Exec(ctx, `INSERT INTO evacuation_starts (start_id, event_id, user_id, kind, tapped_at, received_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)`,
				req.GetIdempotencyKey(), a.id, p.UserID, kind, tapped, now)
			out.EvacuationId = a.id
			return err
		}
		runs, earlier, err := s.atSite(ctx, tx, site, tapped)
		if err != nil {
			return err
		}
		if runs != nil && runs.alive(tapped) {
			out.Joined = true
			if err := start(runs); err != nil {
				return err
			}
			return s.join(ctx, tx, now, runs, p.UserID, kind, tapped, out)
		}
		// A start that arrives late belongs to the alarm of its time, which has ended meanwhile; but an emergency of the last half hour is never lost in a drill.
		fresh := now.Sub(tapped) < quietAfter
		if earlier != nil && !(kind == emergency && earlier.kind == drill && fresh) {
			out.Joined = true
			if err := start(earlier); err != nil {
				return err
			}
			if err := touch(ctx, tx, earlier); err != nil {
				return err
			}
			return changedAlarm(ctx, tx, now, earlier)
		}
		past := runs != nil && tapped.Before(runs.started)
		if runs != nil && !past {
			if err := s.close(ctx, tx, now, runs); err != nil {
				return err
			}
		}
		a, err := s.begin(ctx, tx, now, site, kind, tapped, past)
		if err != nil {
			return err
		}
		if err := start(a); err != nil {
			return err
		}
		if past {
			// Something newer runs at the site: this one is only written down.
			if err := s.close(ctx, tx, now, a); err != nil {
				return err
			}
			return changedAlarm(ctx, tx, now, a)
		}
		if err := s.concern(ctx, tx, now, a, p.UserID); err != nil {
			return err
		}
		if fresh {
			if err := tellAlarm(ctx, tx, now, p.UserID, a, alarmStarted); err != nil {
				return err
			}
		}
		if err := remindAt(ctx, tx, now, a, a.lastSign.Add(quietAfter)); err != nil {
			return err
		}
		return changedAlarm(ctx, tx, now, a)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// atSite is the alarm that runs at the site, and the last ended one in whose time the instant lies.
func (s *Attendance) atSite(ctx context.Context, tx pgx.Tx, site place, tapped time.Time) (runs, earlier *alarm, err error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM evacuation_events WHERE coalesce(site_id::text, '') = $1 AND ended_at IS NULL FOR UPDATE`, site.ID); err != nil {
		return nil, nil, err
	}
	list, err := readAlarms(ctx, tx, `WHERE coalesce(e.site_id::text, '') = $1 AND (e.ended_at IS NULL OR e.day = $2::date AND e.ended_at >= $3) ORDER BY e.started_at`, site.ID, command.Today(tapped), tapped)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range list {
		switch {
		case a.ended == nil:
			runs = a
		case a.alive(tapped):
			earlier = a
		}
	}
	return runs, earlier, nil
}

// join adds a start to an alarm that runs: the drill becomes an emergency, and everybody is opened again; a drill changes nothing about an emergency.
func (s *Attendance) join(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, userID, kind string, tapped time.Time, out *safetyv1.StartEvacuationResponse) error {
	// Once an emergency has opened the list again, its border stays: a start that arrives late would count a tick of the drill for it.
	reopened := a.reopened()
	if tapped.After(a.lastSign) {
		a.lastSign = tapped
	}
	turned := kind == emergency && a.kind == drill
	switch {
	case turned:
		a.kind = emergency
		if tapped.After(a.started) {
			a.counting = tapped
			break
		}
		fallthrough
	case !reopened:
		// A device without a network started first: its ticks count from there.
		if tapped.Before(a.started) {
			a.started, a.counting = tapped, tapped
		}
	}
	out.EmergencyRuns = kind == drill && a.kind == emergency
	if err := s.concern(ctx, tx, now, a, userID); err != nil {
		return err
	}
	if err := touch(ctx, tx, a); err != nil {
		return err
	}
	if turned {
		if err := tellAlarm(ctx, tx, now, userID, a, alarmTurned); err != nil {
			return err
		}
	}
	return changedAlarm(ctx, tx, now, a)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// begin writes a new alarm with the list of its moment; past: something newer runs at the site, so it never does.
func (s *Attendance) begin(ctx context.Context, tx pgx.Tx, now time.Time, site place, kind string, tapped time.Time, past bool) (*alarm, error) {
	day := command.Today(tapped)
	d, err := s.onsite.On(ctx, tx, now, day)
	if err != nil {
		return nil, err
	}
	v := d.At(site.ID, clockOf(tapped))
	a := &alarm{kind: kind, siteID: site.ID, site: site.Name, day: day, unknown: !d.School || v.Phase != onsite.During, school: d.School, comingFrom: v.ComingFrom,
		started: tapped, counting: tapped, lastSign: tapped, expected: len(v.Here), version: 1}
	if err := tx.QueryRow(ctx, `
		INSERT INTO evacuation_events (kind, site_id, site_name, day, unknown, school, coming_from, started_at, counting_since, last_sign_at, expected, ended_at)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7, $8, $8, $8, $9, CASE WHEN $10 THEN $8::timestamptz END) RETURNING event_id::text`,
		a.kind, a.siteID, a.site, a.day, a.unknown, a.school, a.comingFrom, tapped, a.expected, past).Scan(&a.id); err != nil {
		return nil, err
	}
	sites, err := places(ctx, tx, siteList)
	if err != nil {
		return nil, err
	}
	for _, g := range groupsOf(v) {
		for _, e := range g.list {
			if err := addPerson(ctx, tx, a.id, e, g.standing, siteName(sites, e.SiteID, site.ID)); err != nil {
				return nil, err
			}
		}
	}
	return a, nil
}

type group struct {
	standing string
	list     []onsite.Entry
}

// groupsOf are the people of a view as the assembly point has them.
func groupsOf(v onsite.View) []group {
	return []group{{expected, v.Here}, {justLeft, v.JustLeft}, {aboutToCome, v.Coming}, {away, v.Away}}
}

func siteName(sites []place, id, own string) string {
	i := slices.IndexFunc(sites, func(x place) bool { return x.ID == id })
	if i < 0 || id == own {
		return ""
	}
	return sites[i].Name
}

// addPerson puts somebody on the list of an alarm; of a visitor only the initial of the last name stays.
func addPerson(ctx context.Context, tx pgx.Tx, event string, e onsite.Entry, standing, site string) error {
	who, student, last := "ADULT", "", e.Last
	switch e.Kind {
	case onsite.Child:
		who, student = "CHILD", e.ID
	case onsite.Visitor:
		who, last = "VISITOR", initial(e.Last)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO evacuation_people (event_id, person_id, student_id, who, first_name, last_name, class_name, level_id, standing, why, other_site, from_time, until_time, remark)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $7, NULLIF($8, '')::uuid, $9, $10, $11, $12, $13, $14) ON CONFLICT (event_id, person_id) DO NOTHING`,
		event, e.ID, student, who, e.First, last, e.Class, e.Level, standing, int(e.Why), site, e.From, e.Until, e.Remark)
	return err
}

func initial(name string) string {
	for _, r := range name {
		return string(r)
	}
	return ""
}

// concern remembers who hears of the alarm: everybody concerned now, and whoever started it.
func (s *Attendance) concern(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm, starter string) error {
	d, err := s.onsite.On(ctx, tx, now, a.day)
	if err != nil {
		return err
	}
	users, err := onsite.Concerned(ctx, tx, now, d, a.siteID, a.lastSign.In(clock.Zurich).Format("15:04"))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO evacuation_told (event_id, user_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, a.id, append(users, starter))
	return err
}

// close closes an alarm that nobody ended; the school admins hear how many are still open on it.
func (s *Attendance) close(ctx context.Context, tx pgx.Tx, now time.Time, a *alarm) error {
	list, err := readPeople(ctx, tx, a)
	if err != nil {
		return err
	}
	a.notEnded = true
	if err := finish(ctx, tx, now, a, list, "", ""); err != nil {
		return err
	}
	if a.unanswered > 0 {
		if err := tellAlarm(ctx, tx, now, "", a, alarmNotEnded); err != nil {
			return err
		}
	}
	return changedAlarm(ctx, tx, now, a)
}

// TurnIntoEmergency makes a drill an emergency and keeps the ticks, because somebody who is counting has the people before her.
func (s *Attendance) TurnIntoEmergency(ctx context.Context, req *safetyv1.TurnIntoEmergencyRequest) (*safetyv1.TurnIntoEmergencyResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.TurnIntoEmergencyResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "TurnIntoEmergency", out, func(tx pgx.Tx, now time.Time) error {
		tapped, err := tappedAt(now, req.GetAgoMs())
		if err != nil {
			return err
		}
		a, err := byID(ctx, tx, req.GetEvacuationId(), true)
		if err != nil {
			return err
		}
		switch {
		case a.ended != nil:
			return command.Refused("ended")
		case a.quiet(tapped):
			return command.Refused("quiet")
		case a.kind == emergency:
			return nil
		}
		var counts bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM evacuation_marks m JOIN evacuation_people p USING (entry_id) WHERE p.event_id = $1::uuid AND m.user_id = $2::uuid)`, a.id, p.UserID).Scan(&counts); err != nil {
			return err
		}
		if !counts {
			return command.Refused("not_counting")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO evacuation_starts (start_id, event_id, user_id, kind, turned, tapped_at, received_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, true, $5, $6)`,
			req.GetIdempotencyKey(), a.id, p.UserID, emergency, tapped, now); err != nil {
			return err
		}
		a.kind, a.lastSign = emergency, later(a.lastSign, tapped)
		if err := touch(ctx, tx, a); err != nil {
			return err
		}
		if err := tellAlarm(ctx, tx, now, p.UserID, a, alarmTurned); err != nil {
			return err
		}
		return changedAlarm(ctx, tx, now, a)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
