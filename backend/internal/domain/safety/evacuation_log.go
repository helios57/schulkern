package safety

import (
	"cmp"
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

// logPage is how many alarms one page of the log has.
const logPage = 50

// ListEvacuations is the log of the school.
func (s *Attendance) ListEvacuations(ctx context.Context, req *safetyv1.ListEvacuationsRequest) (*safetyv1.ListEvacuationsResponse, error) {
	if _, err := counter(ctx, authz.ActionEvacuationLog); err != nil {
		return nil, err
	}
	if id := req.GetBeforeId(); id != "" && !command.IsUUID(id) {
		return nil, command.Invalid("before_id")
	}
	out := &safetyv1.ListEvacuationsResponse{}
	err := s.run.Read(ctx, "reading the alarms", func(tx pgx.Tx, now time.Time) error {
		list, err := readAlarms(ctx, tx, `WHERE $1 = '' OR (e.started_at, e.event_id) < (SELECT b.started_at, b.event_id FROM evacuation_events b WHERE b.event_id = NULLIF($1, '')::uuid)
			ORDER BY e.started_at DESC, e.event_id DESC LIMIT $2`, req.GetBeforeId(), logPage+1)
		if err != nil {
			return err
		}
		if out.More = len(list) > logPage; out.More {
			list = list[:logPage]
		}
		for _, a := range list {
			no, err := withoutNumbers(ctx, tx, now, a.siteID)
			if err != nil {
				return err
			}
			if err := a.asRead(ctx, tx); err != nil {
				return err
			}
			out.Evacuations = append(out.Evacuations, a.wire(now, no, false))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetEvacuationLog is who did what in an alarm, and its numbers.
func (s *Attendance) GetEvacuationLog(ctx context.Context, req *safetyv1.GetEvacuationLogRequest) (*safetyv1.GetEvacuationLogResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuationLog)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetEvacuationLogResponse{}
	err = s.run.Read(ctx, "reading the log of an alarm", func(tx pgx.Tx, now time.Time) error {
		a, err := byID(ctx, tx, req.GetEvacuationId(), false)
		if err != nil {
			return err
		}
		if out.NoNumbers, err = withoutNumbers(ctx, tx, now, a.siteID); err != nil {
			return err
		}
		if out.NoNumbers {
			if out.AskName, err = s.asks(ctx, tx, now, a.siteID, p.UserID); err != nil {
				return err
			}
		}
		if err := a.asRead(ctx, tx); err != nil {
			return err
		}
		out.Evacuation = a.wire(now, out.NoNumbers, false)
		rows, err := tx.Query(ctx, `
			SELECT s.tapped_at, coalesce(u.first_name || ' ' || u.last_name, ''), s.kind, s.turned FROM evacuation_starts s LEFT JOIN users u USING (user_id)
			WHERE s.event_id = $1::uuid ORDER BY s.tapped_at, s.turned, s.start_id`, a.id)
		if err != nil {
			return err
		}
		var at time.Time
		var by, kind string
		var turned bool
		if _, err := pgx.ForEachRow(rows, []any{&at, &by, &kind, &turned}, func() error {
			out.Starts = append(out.Starts, &safetyv1.EvacuationStart{Clock: clockOf(at), By: by, Kind: wireKind(kind), Turned: turned})
			return nil
		}); err != nil {
			return err
		}
		list, err := readPeople(ctx, tx, a)
		if err != nil {
			return err
		}
		type line struct {
			tick
			name string
		}
		var lines []line
		for _, x := range list {
			for _, t := range x.ticks {
				lines = append(lines, line{t, x.name})
			}
			if a.ended != nil && x.missing() {
				out.Missing = append(out.Missing, x.wire())
			}
			if x.answer == wentHome || x.answer == notYet {
				out.Asked = append(out.Asked, x.wire())
			}
		}
		slices.SortStableFunc(lines, func(x, y line) int { return cmp.Or(x.tapped.Compare(y.tapped), cmp.Compare(x.id, y.id)) })
		for _, x := range lines {
			w := &safetyv1.EvacuationLogLine{Clock: clockOf(x.tapped), Name: x.name, State: x.state, By: x.by, Late: x.late}
			if x.received.Sub(x.tapped) >= time.Minute {
				w.Received = clockOf(x.received)
			}
			out.Lines = append(out.Lines, w)
		}
		if !out.NoNumbers {
			n := a.total
			if a.ended == nil {
				n = count(list)
			}
			out.Expected, out.Present, out.NotHere, out.Added = int32(a.expected), int32(n.present), int32(n.notHere), int32(n.added)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetEvacuationLists is what a device keeps for a time without a network: the list of every moment until the end of the day, and everybody of the school.
func (s *Attendance) GetEvacuationLists(ctx context.Context, req *safetyv1.GetEvacuationListsRequest) (*safetyv1.GetEvacuationListsResponse, error) {
	p, err := counter(ctx, authz.ActionEvacuation)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetEvacuationListsResponse{}
	err = s.run.Read(ctx, "reading the lists of an alarm", func(tx pgx.Tx, now time.Time) error {
		z := now.In(clock.Zurich)
		at := z.Format("15:04")
		d, err := s.onsite.On(ctx, tx, now, command.Today(now))
		if err != nil {
			return err
		}
		sites, err := places(ctx, tx, siteList)
		if err != nil {
			return err
		}
		site, err := pick(sites, req.GetSiteId(), func() (string, error) { return s.ownSite(ctx, tx, d, now, at, p.UserID) })
		if err != nil {
			return err
		}
		if site.ID != "" {
			out.Site = site.wire()
		}
		out.Day, out.Clock, out.LeftSeconds = command.WireDay(d.Date), at, int32(24*60*60-(z.Hour()*60*60+z.Minute()*60+z.Second()))
		if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&out.Me); err != nil {
			return err
		}
		if out.NoNumbers, err = withoutNumbers(ctx, tx, now, site.ID); err != nil {
			return err
		}
		if out.NoNumbers {
			if out.AskName, err = onsite.WhoCounts(ctx, tx, now, d, site.ID, at, p.UserID); err != nil {
				return err
			}
		}
		levels, err := places(ctx, tx, levelList)
		if err != nil {
			return err
		}
		named := map[string]string{}
		for _, l := range levels {
			named[l.ID] = l.Name
		}
		all, err := onsite.Everybody(ctx, tx, now, d)
		if err != nil {
			return err
		}
		names := onsite.View{Here: all}.Names()
		place := map[string]int32{}
		for i, e := range all {
			place[e.ID] = int32(i)
			who := map[onsite.Kind]string{onsite.Grownup: "ADULT", onsite.Child: "CHILD", onsite.Visitor: "VISITOR"}[e.Kind]
			x := &somebody{id: e.ID, who: who, first: e.First, last: e.Last, class: e.Class, name: names[e.ID], levelID: e.Level, level: named[e.Level], remark: e.Remark, state: stateOpen, standing: added,
				otherSite: siteName(sites, e.Somebody.SiteID, "")}
			out.People = append(out.People, x.wire())
		}
		for from := at; from != ""; {
			v := d.At(site.ID, from)
			m := &safetyv1.EvacuationMoment{From: from, Unknown: !d.School || v.Phase != onsite.During}
			for _, g := range groupsOf(v) {
				for _, e := range g.list {
					m.Seats = append(m.Seats, &safetyv1.EvacuationSeat{Person: place[e.ID], Group: wireStanding[g.standing], Note: safetyv1.AttendanceNote(e.Why),
						Site: siteName(sites, e.SiteID, site.ID), From: e.From, Until: e.Until})
				}
			}
			out.Moments = append(out.Moments, m)
			from = v.Next
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
