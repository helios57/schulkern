package safety

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// rollRule is how a level of a site checks in: whether everybody is open until she is ticked, whether the parents of a missing child wait until somebody
// decides it, and until when the two lists of a day have to be finished ("" for no deadline).
type rollRule struct {
	Ticking   bool   `json:"ticking"`
	Wait      bool   `json:"parents_wait"`
	Morning   string `json:"morning"`
	Afternoon string `json:"afternoon"`
}

func (r rollRule) due(half settings.Part) string {
	if half == settings.Morning {
		return r.Morning
	}
	return r.Afternoon
}

// rollRules are the settings of the check-in; own are the rules of single levels by site and level.
type rollRules struct {
	school               rollRule
	own                  map[[2]string]rollRule
	window               time.Duration
	infoOnly             bool
	lateCount, lateWeeks int
	version              int64
}

func (r rollRules) of(site, level string) rollRule {
	if own, ok := r.own[[2]string{site, level}]; ok {
		return own
	}
	return r.school
}

func readRollRules(ctx context.Context, db command.Querier, lock string) (rollRules, error) {
	r := rollRules{own: map[[2]string]rollRule{}}
	var minutes int
	if err := db.QueryRow(ctx, `SELECT window_minutes::int, tells_info_only, late_count::int, late_weeks::int, row_version FROM roll_call_settings`+lock).
		Scan(&minutes, &r.infoOnly, &r.lateCount, &r.lateWeeks, &r.version); err != nil {
		return r, err
	}
	r.window = time.Duration(minutes) * time.Minute
	rows, err := db.Query(ctx, `SELECT school, coalesce(site_id::text, ''), coalesce(level_id::text, ''), ticking, parents_wait, morning_due, afternoon_due FROM roll_call_rules`)
	if err != nil {
		return r, err
	}
	var school bool
	var site, level string
	var x rollRule
	_, err = pgx.ForEachRow(rows, []any{&school, &site, &level, &x.Ticking, &x.Wait, &x.Morning, &x.Afternoon}, func() error {
		if school {
			r.school = x
		} else {
			r.own[[2]string{site, level}] = x
		}
		return nil
	})
	return r, err
}

func (r rollRule) wire(site, level place, own bool) *safetyv1.RollCallRule {
	return &safetyv1.RollCallRule{SiteId: site.ID, SiteName: site.Name, LevelId: level.ID, LevelName: level.Name, Own: own, Ticking: r.Ticking, ParentsWait: r.Wait,
		MorningDue: r.Morning, AfternoonDue: r.Afternoon}
}

// checkIns are the levels of every site that have children, in the order of the school: a site and a level each.
func checkIns(ctx context.Context, tx pgx.Tx, now time.Time) (out [][2]place, err error) {
	sites, err := places(ctx, tx, siteList)
	if err != nil {
		return nil, err
	}
	levels, err := places(ctx, tx, levelList)
	if err != nil {
		return nil, err
	}
	children, _, err := people.WhoIsHere(ctx, tx, command.Today(now))
	if err != nil {
		return nil, err
	}
	has := map[[2]string]bool{}
	for _, c := range children {
		has[[2]string{c.SiteID, c.LevelID}] = true
	}
	if len(sites) == 0 {
		sites = []place{{}}
	}
	for _, s := range sites {
		for _, l := range levels {
			if has[[2]string{s.ID, l.ID}] {
				out = append(out, [2]place{s, l})
			}
		}
	}
	return out, nil
}

// GetRollCallSettings is how the levels check in.
func (s *RollCalls) GetRollCallSettings(ctx context.Context, _ *safetyv1.GetRollCallSettingsRequest) (*safetyv1.GetRollCallSettingsResponse, error) {
	if _, err := caller(ctx, authz.ActionDailySettings, "settings"); err != nil {
		return nil, err
	}
	out := &safetyv1.GetRollCallSettingsResponse{}
	err := s.run.Read(ctx, "reading the settings of the check-in", func(tx pgx.Tx, now time.Time) error {
		r, err := readRollRules(ctx, tx, "")
		if err != nil {
			return err
		}
		out.Settings = &safetyv1.RollCallSettings{School: r.school.wire(place{}, place{}, true), WindowMinutes: int32(r.window / time.Minute), TellsInfoOnly: r.infoOnly,
			LateCount: int32(r.lateCount), LateWeeks: int32(r.lateWeeks), Version: r.version}
		list, err := checkIns(ctx, tx, now)
		for _, x := range list {
			_, own := r.own[[2]string{x[0].ID, x[1].ID}]
			out.Settings.Rules = append(out.Settings.Rules, r.of(x[0].ID, x[1].ID).wire(x[0], x[1], own))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func ruleOf(w *safetyv1.RollCallRule) (rollRule, error) {
	r := rollRule{Ticking: w.GetTicking(), Wait: w.GetParentsWait()}
	var err error
	if r.Morning, err = command.Clock("due", w.GetMorningDue()); err == nil {
		r.Afternoon, err = command.Clock("due", w.GetAfternoonDue())
	}
	return r, err
}

// text is the settings as the audit row holds them.
func (r rollRules) text() string {
	own := map[string]rollRule{}
	for k, x := range r.own {
		own[k[0]+"/"+k[1]] = x
	}
	b, _ := json.Marshal(map[string]any{"school": r.school, "own": own, "window_minutes": int(r.window / time.Minute), "info_only": r.infoOnly, "late_count": r.lateCount,
		"late_weeks": r.lateWeeks})
	return string(b)
}

// rulesOf reads the settings of a request.
func rulesOf(w *safetyv1.RollCallSettings) (rollRules, error) {
	is := rollRules{own: map[[2]string]rollRule{}, window: time.Duration(w.GetWindowMinutes()) * time.Minute, infoOnly: w.GetTellsInfoOnly(), lateCount: int(w.GetLateCount()),
		lateWeeks: int(w.GetLateWeeks())}
	switch {
	case w.GetWindowMinutes() < 5 || w.GetWindowMinutes() > 30:
		return is, command.Invalid("window_minutes")
	case is.lateCount < 1 || is.lateCount > 50:
		return is, command.Invalid("late_count")
	case is.lateWeeks < 1 || is.lateWeeks > 52:
		return is, command.Invalid("late_weeks")
	}
	var err error
	if is.school, err = ruleOf(w.GetSchool()); err != nil {
		return is, err
	}
	for _, x := range w.GetRules() {
		if x.GetSiteId() != "" && !command.IsUUID(x.GetSiteId()) || !command.IsUUID(x.GetLevelId()) {
			return is, command.Invalid("rules")
		}
		r, err := ruleOf(x)
		if err != nil {
			return is, err
		}
		if x.GetOwn() {
			is.own[[2]string{x.GetSiteId(), x.GetLevelId()}] = r
		}
	}
	return is, nil
}

// SaveRollCallSettings saves it. The reminders of today follow the new deadlines.
func (s *RollCalls) SaveRollCallSettings(ctx context.Context, req *safetyv1.SaveRollCallSettingsRequest) (*safetyv1.SaveRollCallSettingsResponse, error) {
	p, err := caller(ctx, authz.ActionDailySettings, "settings")
	if err != nil {
		return nil, err
	}
	is, err := rulesOf(req.GetSettings())
	if err != nil {
		return nil, err
	}
	out := &safetyv1.SaveRollCallSettingsResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveRollCallSettings", out, func(tx pgx.Tx, now time.Time) error {
		was, err := readRollRules(ctx, tx, " FOR UPDATE")
		if err != nil {
			return err
		}
		if was.version != req.GetSettings().GetVersion() {
			return command.Stale()
		}
		list, err := checkIns(ctx, tx, now)
		if err != nil {
			return err
		}
		there := func(k [2]string) bool {
			return slices.ContainsFunc(list, func(x [2]place) bool { return x[0].ID == k[0] && x[1].ID == k[1] })
		}
		for k := range is.own {
			if !there(k) {
				return command.Invalid("rules")
			}
		}
		// A level that has no child just now keeps its rule: the page did not show it.
		for k, r := range was.own {
			if !there(k) {
				is.own[k] = r
			}
		}
		if out.Version = was.version; was.text() == is.text() {
			return nil
		}
		if err := is.save(ctx, tx, &out.Version); err != nil {
			return err
		}
		if err := planDues(ctx, tx, now, is); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID,
			Field: "roll_call", Before: was.text(), After: is.text()}); err != nil {
			return err
		}
		return changedRoll(ctx, tx, now, audit.SchoolID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r rollRules) save(ctx context.Context, tx pgx.Tx, version *int64) error {
	if err := tx.QueryRow(ctx, `UPDATE roll_call_settings SET window_minutes = $1, tells_info_only = $2, late_count = $3, late_weeks = $4, row_version = row_version + 1 RETURNING row_version`,
		int(r.window/time.Minute), r.infoOnly, r.lateCount, r.lateWeeks).Scan(version); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM roll_call_rules WHERE NOT school`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE roll_call_rules SET ticking = $1, parents_wait = $2, morning_due = $3, afternoon_due = $4`, r.school.Ticking, r.school.Wait, r.school.Morning,
		r.school.Afternoon); err != nil {
		return err
	}
	for k, x := range r.own {
		if _, err := tx.Exec(ctx, `INSERT INTO roll_call_rules (site_id, level_id, ticking, parents_wait, morning_due, afternoon_due) VALUES (NULLIF($1, '')::uuid, $2::uuid, $3, $4, $5, $6)`,
			k[0], k[1], x.Ticking, x.Wait, x.Morning, x.Afternoon); err != nil {
			return err
		}
	}
	return nil
}
