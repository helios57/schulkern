package safety

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// Attendance implements AttendanceService: *Wer ist da* (slice 7B.3; REQ-CUST-SAFE-012 to -014). Who is where says core/onsite; here is who may read
// it, which site is hers, and what somebody reads from whom a pickup restriction keeps a child of the site: no number, on any day.
type Attendance struct {
	safetyv1.UnimplementedAttendanceServiceServer
	run    command.Runner
	onsite *onsite.Hooks
	duty   *duty.Hooks
}

// NewAttendance returns the service.
func NewAttendance(run command.Runner, o *onsite.Hooks, d *duty.Hooks) *Attendance {
	return &Attendance{run: run, onsite: o, duty: d}
}

func reader(ctx context.Context) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), authz.ActionAttendance) {
		err = command.Denied("attendance")
	}
	return p, err
}

type place struct{ ID, Name string }

func places(ctx context.Context, tx pgx.Tx, sql string) ([]place, error) {
	rows, err := tx.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[place])
}

const (
	siteList  = `SELECT site_id::text, name FROM sites ORDER BY lower(name), site_id`
	levelList = `SELECT level_id::text, name FROM school_levels ORDER BY grade_from, level_id`
)

func (p place) wire() *safetyv1.AttendancePlace {
	return &safetyv1.AttendancePlace{Id: p.ID, Name: p.Name}
}

// pick is the site asked for, else own; in a school without sites the empty one.
func pick(sites []place, asked string, own func() (string, error)) (place, error) {
	named := func(id string) int { return slices.IndexFunc(sites, func(s place) bool { return s.ID == id }) }
	if asked != "" {
		i := named(asked)
		if i < 0 {
			return place{}, command.Invalid("site_id")
		}
		return sites[i], nil
	}
	if len(sites) == 0 {
		return place{}, nil
	}
	id, err := own()
	return sites[max(named(id), 0)], err
}

// ownSite is where the reader works: by her plan now, else on the day, else the site of her class or her coachees; "" for none.
func (s *Attendance) ownSite(ctx context.Context, tx pgx.Tx, d onsite.Day, now time.Time, at, userID string) (string, error) {
	if i := slices.IndexFunc(d.People, func(x onsite.Somebody) bool { return x.Kind == onsite.Grownup && x.ID == userID }); i >= 0 {
		me := d.People[i]
		if j := slices.IndexFunc(me.Stays, func(x onsite.Stay) bool { return x.From <= at && at < x.Until }); j >= 0 {
			return me.Stays[j].SiteID, nil
		}
		return me.SiteID, nil
	}
	own, err := lists.Reader{Now: now, Duty: s.duty}.OwnPlace(ctx, tx, userID)
	return own.SiteID, err
}

// GetAttendance is who is at a site now, or in a part of a day.
func (s *Attendance) GetAttendance(ctx context.Context, req *safetyv1.GetAttendanceRequest) (*safetyv1.GetAttendanceResponse, error) {
	p, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetAttendanceResponse{}
	err = s.run.Read(ctx, "reading who is there", func(tx pgx.Tx, now time.Time) error {
		z := now.In(clock.Zurich)
		at, today := z.Format("15:04"), command.Today(now)
		day, part := today, settings.Part(req.GetPart())
		if req.GetDay() != nil {
			var ok bool
			if day, ok = command.Day(req.GetDay()); !ok {
				return command.Invalid("day")
			}
		}
		if req.GetPart() < 0 || part > settings.Afternoon {
			return command.Invalid("part")
		}
		if part == 0 && !day.Equal(today) {
			part = settings.Morning
		}
		d, err := s.onsite.On(ctx, tx, now, day)
		if err != nil {
			return err
		}
		if part == settings.Midday && !d.Times.HasMidday() {
			return command.Invalid("part")
		}
		sites, err := places(ctx, tx, siteList)
		if err != nil {
			return err
		}
		levels, err := places(ctx, tx, levelList)
		if err != nil {
			return err
		}
		site, err := pick(sites, req.GetSiteId(), func() (string, error) { return s.ownSite(ctx, tx, d, now, at, p.UserID) })
		if err != nil {
			return err
		}
		var v onsite.View
		if part == 0 {
			v = d.At(site.ID, at)
			next := 24 * 60 * 60
			if v.Next != "" {
				if t, err := time.Parse("15:04", v.Next); err == nil {
					next = t.Hour()*60*60 + t.Minute()*60
				}
			}
			out.NextInSeconds = int32(next - (z.Hour()*60*60 + z.Minute()*60 + z.Second()))
		} else {
			v = d.In(site.ID, part)
		}
		out.Day, out.Now, out.Clock, out.Phase, out.Part, out.School = command.WireDay(day), part == 0, at, safetyv1.AttendancePhase(v.Phase), corev1.DayPart(v.Part), d.School
		out.DayFrom, out.DayUntil, out.HasMidday, out.LeftUntil, out.ComingFrom = d.Times.Begins, d.Times.Ends, d.Times.HasMidday(), v.LeftUntil, v.ComingFrom
		out.NoStaffPlan = !d.Planned[site.ID]
		if site.ID != "" {
			out.Site = site.wire()
		}
		for _, x := range sites {
			out.Sites = append(out.Sites, x.wire())
		}
		there := d.Levels[site.ID]
		for _, x := range levels {
			if there[x.ID] || slices.ContainsFunc(v.Here, func(e onsite.Entry) bool { return e.Level == x.ID }) {
				out.Levels = append(out.Levels, x.wire())
			}
		}
		w := writer{names: v.Names(), sites: map[string]string{}}
		for _, x := range sites {
			w.sites[x.ID] = x.Name
		}
		out.Groups = w.groups(v.Here, levels)
		out.Away, out.JustLeft, out.Coming = w.people(v.Away), w.people(v.JustLeft), w.people(v.Coming)
		if kept := people.LeftOut(ctx); len(kept) > 0 {
			closed, err := onsite.SitesOf(ctx, tx, kept, today, day)
			if err != nil {
				return err
			}
			if closed[site.ID] {
				out.NoNumbers = true
				out.AskName, err = onsite.WhoCounts(ctx, tx, now, d, site.ID, at, p.UserID)
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// writer puts the people of a view into the answer.
type writer struct{ names, sites map[string]string }

func (w writer) person(e onsite.Entry) *safetyv1.AttendancePerson {
	return &safetyv1.AttendancePerson{Id: e.ID, Name: w.names[e.ID], Adult: e.Kind == onsite.Grownup, Note: safetyv1.AttendanceNote(e.Why), Site: w.sites[e.SiteID],
		From: e.From, Until: e.Until, Remark: e.Remark}
}

func (w writer) people(list []onsite.Entry) []*safetyv1.AttendancePerson {
	var out []*safetyv1.AttendancePerson
	for _, e := range list {
		out = append(out, w.person(e))
	}
	return out
}

// groups are the people by level in the order of the school, then those without one, then the visits; the adults stand first in each.
func (w writer) groups(list []onsite.Entry, levels []place) []*safetyv1.AttendanceGroup {
	var out []*safetyv1.AttendanceGroup
	for _, l := range append(slices.Clone(levels), place{}) {
		g := &safetyv1.AttendanceGroup{LevelId: l.ID, Name: l.Name}
		for _, e := range list {
			if e.Kind != onsite.Visitor && (e.Level == l.ID || l.ID == "" && !slices.ContainsFunc(levels, func(x place) bool { return x.ID == e.Level })) {
				g.People = append(g.People, w.person(e))
			}
		}
		if len(g.People) > 0 {
			out = append(out, g)
		}
	}
	visits := &safetyv1.AttendanceGroup{Visits: true}
	for _, e := range list {
		if e.Kind == onsite.Visitor {
			visits.People = append(visits.People, w.person(e))
		}
	}
	if len(visits.People) > 0 {
		out = append(out, visits)
	}
	return out
}

// bytesPerPiece is how much of a file one message carries.
const bytesPerPiece = 128 << 10

// ExportAttendanceWeek is the week of a site on paper, for the emergency folder.
func (s *Attendance) ExportAttendanceWeek(req *safetyv1.ExportAttendanceWeekRequest, stream grpc.ServerStreamingServer[safetyv1.ExportAttendanceWeekResponse]) error {
	ctx := stream.Context()
	p, err := reader(ctx)
	if err != nil {
		return err
	}
	monday, ok := command.Day(req.GetWeek())
	if !ok || monday.Weekday() != time.Monday {
		return command.Invalid("week")
	}
	now := s.run.Clock.Now()
	var name string
	var file []byte
	err = pgx.BeginTxFunc(ctx, s.run.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		sites, err := places(ctx, tx, siteList)
		if err != nil {
			return err
		}
		if req.GetSiteId() == "" && len(sites) > 0 {
			return command.Invalid("site_id")
		}
		site, err := pick(sites, req.GetSiteId(), nil)
		if err != nil {
			return err
		}
		week := sheet{site: site, monday: monday}
		if week.look, err = lists.ReadLook(ctx, tx, now, p.UserID); err != nil {
			return err
		}
		if week.levels, err = places(ctx, tx, levelList); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT phone FROM school_settings), '')`).Scan(&week.phone); err != nil {
			return err
		}
		for i := range 5 {
			d, err := s.onsite.Usual(ctx, tx, monday.AddDate(0, 0, i))
			if err != nil {
				return err
			}
			week.days = append(week.days, d)
		}
		if kept := people.LeftOut(ctx); len(kept) > 0 {
			closed, err := onsite.SitesOf(ctx, tx, kept, command.Today(now), monday)
			if err != nil {
				return err
			}
			if week.noNumbers = closed[site.ID]; week.noNumbers {
				at := now.In(clock.Zurich).Format("15:04")
				today, err := s.onsite.On(ctx, tx, now, command.Today(now))
				if err != nil {
					return err
				}
				if week.ask, err = onsite.WhoCounts(ctx, tx, now, today, site.ID, at, p.UserID); err != nil {
					return err
				}
			}
		}
		name, file = week.name(), week.render()
		after, err := json.Marshal(map[string]string{"site": site.Name, "week": command.ISO(monday)})
		if err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.AttendanceWeekPrinted, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "attendance_week", After: string(after)})
	})
	if err != nil {
		return s.run.Done("exporting the week of a site", err)
	}
	for piece := range slices.Chunk(file, bytesPerPiece) {
		if err := stream.Send(&safetyv1.ExportAttendanceWeekResponse{FileName: name, Data: piece}); err != nil {
			return err
		}
	}
	return nil
}

// fileWord is a name for a file: letters, digits and hyphens.
func fileWord(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case strings.ContainsRune("äöüéèàç", r):
			b.WriteString(map[rune]string{'ä': "ae", 'ö': "oe", 'ü': "ue", 'é': "e", 'è': "e", 'à': "a", 'ç': "c"}[r])
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func itoa(n int) string { return strconv.Itoa(n) }

var _ safetyv1.AttendanceServiceServer = (*Attendance)(nil)
