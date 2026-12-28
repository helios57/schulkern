package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The templates of the rounds, and making, changing and opening a round (UJ-04.S90, S91): the office.

const (
	maxRoundName = 80
	maxGroups    = 30
)

// readPlans reads the templates by name; id "" for all.
func readPlans(ctx context.Context, db querier, id string) ([]*commv1.ConferencePlan, error) {
	rows, err := db.Query(ctx, `
		SELECT p.plan_id::text, p.row_version, p.name, coalesce(g.level_id::text, ''), coalesce(g.site_id::text, ''), g.minutes, ARRAY(SELECT to_char(t, 'HH24:MI') FROM unnest(g.starts) t ORDER BY t),
		       g.for_all, g.deadline_days, g.remind, g.remind_days, g.assign, g.texts
		FROM conference_plans p JOIN conference_plan_groups g USING (plan_id) LEFT JOIN school_levels l USING (level_id) LEFT JOIN sites s USING (site_id)
		WHERE $1 = '' OR p.plan_id = NULLIF($1, '')::uuid ORDER BY lower(p.name), p.plan_id, l.grade_from NULLS FIRST, s.name NULLS FIRST`, id)
	if err != nil {
		return nil, err
	}
	var out []*commv1.ConferencePlan
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		p, g := &commv1.ConferencePlan{}, &commv1.ConferenceSettings{}
		if err := r.Scan(&p.PlanId, &p.Version, &p.Name, &g.LevelId, &g.SiteId, &g.Minutes, &g.Starts, &g.ForAll, &g.DeadlineDays, &g.Remind, &g.RemindDays, &g.Assign, &g.Texts); err != nil {
			return struct{}{}, err
		}
		if len(out) == 0 || out[len(out)-1].PlanId != p.PlanId {
			out = append(out, p)
		}
		out[len(out)-1].Groups = append(out[len(out)-1].Groups, g)
		return struct{}{}, nil
	})
	return out, err
}

const (
	levelsSQL = `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`
	sitesSQL  = `SELECT site_id::text, name FROM sites ORDER BY lower(name)`
)

func namedPlaces(ctx context.Context, db querier, sql string) ([]*commv1.ConferencePlace, error) {
	rows, err := db.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.ConferencePlace, error) {
		x := &commv1.ConferencePlace{}
		return x, r.Scan(&x.Id, &x.Name)
	})
}

// ListConferencePlans lists the templates and what the forms of the office offer.
func (s RoundService) ListConferencePlans(ctx context.Context, _ *commv1.ListConferencePlansRequest) (*commv1.ListConferencePlansResponse, error) {
	out := &commv1.ListConferencePlansResponse{}
	return out, s.read(ctx, "listing the templates", func(tx pgx.Tx, _ session.Principal, now time.Time) (err error) {
		if out.Plans, err = readPlans(ctx, tx, ""); err != nil {
			return err
		}
		if out.Levels, err = namedPlaces(ctx, tx, levelsSQL); err != nil {
			return err
		}
		if out.Sites, err = namedPlaces(ctx, tx, sitesSQL); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT d.date_id::text, d.title, d.first_day, ARRAY(SELECT concat_ws(' · ', l.name, s.name) FROM school_date_places p LEFT JOIN school_levels l USING (level_id) LEFT JOIN sites s USING (site_id)
			       WHERE p.date_id = d.date_id ORDER BY 1)
			FROM school_dates d WHERE NOT d.draft AND NOT d.meeting AND d.first_day > $1::date ORDER BY d.first_day, d.title, d.date_id`, iso(dayOf(now)))
		if err != nil {
			return err
		}
		out.Dates, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.ConferenceDate, error) {
			x := &commv1.ConferenceDate{}
			var day time.Time
			var places []string
			err := r.Scan(&x.DateId, &x.Title, &day, &places)
			x.Day, x.Places = wireDay(&day), strings.Join(places, ", ")
			return x, err
		})
		for _, l := range i18n.Locales {
			params := map[string]string{"until": "{Frist}", "student": "{Vorname}"}
			out.DefaultTexts = append(out.DefaultTexts, i18n.T(l, i18n.NoticeConferenceReminderAll, params),
				i18n.T(l, i18n.NoticeConferenceReminderAll, params)+" "+i18n.T(l, i18n.NoticeConferenceAssigning, nil), i18n.T(l, i18n.NoticeConferenceReminderFree, params))
		}
		return err
	})
}

// parseSettings checks the settings of a level at a site; plan is for a template, which counts the days to its deadline.
func parseSettings(ctx context.Context, tx pgx.Tx, in *commv1.ConferenceSettings, plan bool) (roundSettings, error) {
	x := roundSettings{level: in.GetLevelId(), site: in.GetSiteId(), minutes: int(in.GetMinutes()), starts: slices.Sorted(slices.Values(in.GetStarts())), forAll: in.GetForAll(),
		remind: in.GetRemind(), remindDays: int(in.GetRemindDays()), assign: in.GetAssign(), texts: []string{"", "", "", ""}}
	for table, id := range map[string]string{"level": x.level, "site": x.site} {
		if id == "" {
			continue
		}
		var ok bool
		if isUUID(id) {
			sql := map[string]string{"level": `SELECT EXISTS (SELECT 1 FROM school_levels WHERE level_id = $1::uuid)`, "site": `SELECT EXISTS (SELECT 1 FROM sites WHERE site_id = $1::uuid)`}[table]
			if err := tx.QueryRow(ctx, sql, id).Scan(&ok); err != nil {
				return x, err
			}
		}
		if !ok {
			return x, invalid("groups")
		}
	}
	switch {
	case x.minutes < 5 || x.minutes > 240:
		return x, invalid("minutes")
	case len(x.starts) == 0 || len(x.starts) > maxSlots:
		return x, invalid("starts")
	case x.remindDays < 1 || x.remindDays > 60:
		return x, invalid("remind_days")
	case x.assign && !x.forAll:
		return x, invalid("assign")
	case plan && (in.GetDeadlineDays() < 1 || in.GetDeadlineDays() > 120):
		return x, invalid("deadline_days")
	}
	day := time.Date(2000, 1, 3, 0, 0, 0, 0, time.UTC)
	last := at(day, "00:00")
	for _, start := range x.starts {
		if !isClock(start) || at(day, start).Before(last) {
			return x, invalid("starts")
		}
		last = at(day, start).Add(time.Duration(x.minutes) * time.Minute)
	}
	if dayOf(last) != day {
		return x, invalid("starts")
	}
	if n := len(in.GetTexts()); n != 0 && n != len(x.texts) {
		return x, invalid("texts")
	}
	for i, t := range in.GetTexts() {
		if x.texts[i] = paragraphs(t); tooLong(x.texts[i], MaxMessage) {
			return x, invalid("texts")
		}
	}
	return x, nil
}

// twice reports a level at a site that stands there more than once.
func twice(list []roundSettings) bool {
	seen := map[string]bool{}
	for _, x := range list {
		if seen[x.level+"/"+x.site] {
			return true
		}
		seen[x.level+"/"+x.site] = true
	}
	return false
}

func roundName(s string) (string, error) {
	s = line(s)
	if s == "" || tooLong(s, maxRoundName) {
		return "", invalid("name")
	}
	return s, nil
}

// SaveConferencePlan saves a template.
func (s RoundService) SaveConferencePlan(ctx context.Context, req *commv1.SaveConferencePlanRequest) (*commv1.SaveConferencePlanResponse, error) {
	out := &commv1.SaveConferencePlanResponse{}
	reread := func(tx pgx.Tx, _ session.Principal, _ time.Time) error {
		list, err := readPlans(ctx, tx, out.GetPlan().GetPlanId())
		if err == nil && len(list) > 0 {
			out.Plan = list[0]
		}
		return err
	}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveConferencePlan", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		name, err := roundName(req.GetPlan().GetName())
		if err != nil {
			return err
		}
		if n := len(req.GetPlan().GetGroups()); n == 0 || n > maxGroups {
			return invalid("groups")
		}
		var groups []roundSettings
		for _, g := range req.GetPlan().GetGroups() {
			x, err := parseSettings(ctx, tx, g, true)
			if err != nil {
				return err
			}
			groups = append(groups, x)
		}
		if twice(groups) {
			return invalid("groups")
		}
		id := req.GetPlan().GetPlanId()
		if id == "" {
			err = tx.QueryRow(ctx, `INSERT INTO conference_plans (name) VALUES ($1) RETURNING plan_id::text`, name).Scan(&id)
		} else {
			if err := holdPlan(ctx, tx, id, req.GetPlan().GetVersion()); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE conference_plans SET name = $2, row_version = row_version + 1 WHERE plan_id = $1::uuid`, id, name)
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "conference_plans_name_key" {
			return status.Error(codes.AlreadyExists, "name")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conference_plan_groups WHERE plan_id = $1::uuid`, id); err != nil {
			return err
		}
		for i, g := range groups {
			if _, err := tx.Exec(ctx, `
				INSERT INTO conference_plan_groups (plan_id, level_id, site_id, minutes, starts, for_all, deadline_days, remind, remind_days, assign, texts)
				VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5::text[]::time[], $6, $7, $8, $9, $10, $11)`,
				id, g.level, g.site, g.minutes, g.starts, g.forAll, req.GetPlan().GetGroups()[i].GetDeadlineDays(), g.remind, g.remindDays, g.assign, g.texts); err != nil {
				return err
			}
		}
		out.Plan = &commv1.ConferencePlan{PlanId: id}
		return reread(tx, p, now)
	}, reread)
}

func holdPlan(ctx context.Context, tx pgx.Tx, id string, version int64) error {
	if !isUUID(id) {
		return missing("plan")
	}
	var stored int64
	err := tx.QueryRow(ctx, `SELECT row_version FROM conference_plans WHERE plan_id = $1::uuid FOR UPDATE`, id).Scan(&stored)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return missing("plan")
	case err == nil && stored != version:
		return errStale()
	}
	return err
}

// RemoveConferencePlan removes a template.
func (s RoundService) RemoveConferencePlan(ctx context.Context, req *commv1.RemoveConferencePlanRequest) (*commv1.RemoveConferencePlanResponse, error) {
	out := &commv1.RemoveConferencePlanResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RemoveConferencePlan", out, func(tx pgx.Tx, _ session.Principal, _ time.Time) error {
		if err := holdPlan(ctx, tx, req.GetPlanId(), req.GetVersion()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM conference_plans WHERE plan_id = $1::uuid`, req.GetPlanId())
		return err
	})
}

// parseGroup checks a group of a round; old is the stored one.
func parseGroup(ctx context.Context, tx pgx.Tx, today time.Time, in *commv1.ConferenceGroup, old *roundGroup) (roundGroup, error) {
	g := roundGroup{id: in.GetGroupId(), date: in.GetDateId()}
	var err error
	if g.roundSettings, err = parseSettings(ctx, tx, in.GetSettings(), false); err != nil {
		return g, err
	}
	switch {
	case old != nil && g.date == old.date:
		g.day = old.day
	case !isUUID(g.date):
		return g, invalid("date_id")
	default:
		err := tx.QueryRow(ctx, `SELECT first_day FROM school_dates WHERE date_id = $1::uuid AND NOT draft AND first_day > $2::date`, g.date, iso(today)).Scan(&g.day)
		if errors.Is(err, pgx.ErrNoRows) {
			err = invalid("date_id")
		}
		if err != nil {
			return g, err
		}
	}
	deadline, ok := parseDay(in.GetDeadline())
	if !ok || !deadline.Before(g.day) || deadline.Before(today) && (old == nil || !deadline.Equal(old.deadline)) {
		return g, invalid("deadline")
	}
	g.deadline = deadline
	return g, nil
}

// SaveConferenceRound makes or changes a round.
func (s RoundService) SaveConferenceRound(ctx context.Context, req *commv1.SaveConferenceRoundRequest) (*commv1.SaveConferenceRoundResponse, error) {
	out := &commv1.SaveConferenceRoundResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveConferenceRound", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		in, today := req.GetRound(), dayOf(now)
		name, err := roundName(in.GetName())
		if err != nil {
			return err
		}
		if n := len(in.GetGroups()); n == 0 || n > maxGroups {
			return invalid("groups")
		}
		var old round
		if in.GetRoundId() != "" {
			if old, err = holdRound(ctx, tx, in.GetRoundId(), in.GetVersion()); err != nil {
				return err
			}
		}
		var groups []roundGroup
		var settings []roundSettings
		for _, x := range in.GetGroups() {
			was := old.group(x.GetGroupId())
			if x.GetGroupId() != "" && was == nil {
				return invalid("groups")
			}
			g, err := parseGroup(ctx, tx, today, x, was)
			if err != nil {
				return err
			}
			groups, settings = append(groups, g), append(settings, g.roundSettings)
		}
		if twice(settings) {
			return invalid("groups")
		}
		if old.open {
			out.RoundId = old.id
			return s.changeOpen(ctx, tx, now, p.UserID, old, name, groups, out)
		}
		out.RoundId = old.id
		if old.id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO conference_rounds (name, created_by, created_at) VALUES ($1, $2::uuid, $3) RETURNING round_id::text`, name, p.UserID, now).Scan(&out.RoundId); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE conference_rounds SET name = $2, row_version = row_version + 1 WHERE round_id = $1::uuid`, old.id, name); err != nil {
			return err
		}
		stay := []string{}
		for _, g := range groups {
			if g.id != "" {
				stay = append(stay, g.id)
			}
		}
		for i, g := range groups {
			if err := writeGroup(ctx, tx, out.RoundId, &g); err != nil {
				return err
			}
			groups[i] = g
			stay = append(stay, g.id)
		}
		if err := s.syncChildren(ctx, tx, round{id: out.RoundId, groups: groups}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conference_round_groups WHERE round_id = $1::uuid AND NOT (group_id = ANY($2::uuid[]))`, out.RoundId, stay); err != nil {
			return err
		}
		list, err := readRounds(ctx, tx, out.RoundId)
		if err != nil {
			return err
		}
		if old.id == "" {
			// The teams look at their children and block the times they are not there.
			if err := tellTeams(ctx, tx, now, p.UserID, KindConferenceRound, list[0], ""); err != nil {
				return err
			}
		}
		if err := followRoundLater(ctx, tx, now, list[0]); err != nil {
			return err
		}
		return roundLive(ctx, tx, now, out.RoundId)
	})
}

func writeGroup(ctx context.Context, tx pgx.Tx, roundID string, g *roundGroup) error {
	if g.id == "" {
		return tx.QueryRow(ctx, `
			INSERT INTO conference_round_groups (round_id, level_id, site_id, date_id, day, deadline, minutes, starts, for_all, remind, remind_days, assign, texts)
			VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5::date, $6::date, $7, $8::text[]::time[], $9, $10, $11, $12, $13) RETURNING group_id::text`,
			roundID, g.level, g.site, g.date, iso(g.day), iso(g.deadline), g.minutes, g.starts, g.forAll, g.remind, g.remindDays, g.assign, g.texts).Scan(&g.id)
	}
	_, err := tx.Exec(ctx, `
		UPDATE conference_round_groups SET level_id = NULLIF($2, '')::uuid, site_id = NULLIF($3, '')::uuid, date_id = NULLIF($4, '')::uuid, day = $5::date, deadline = $6::date, minutes = $7,
		       starts = $8::text[]::time[], for_all = $9, remind = $10, remind_days = $11, assign = $12, texts = $13 WHERE group_id = $1::uuid`,
		g.id, g.level, g.site, g.date, iso(g.day), iso(g.deadline), g.minutes, g.starts, g.forAll, g.remind, g.remindDays, g.assign, g.texts)
	return err
}

// changeOpen changes what can still change once the families choose: the deadline, the reminder, the assignment and the slots. The families who have not
// answered hear of another deadline.
func (s RoundService) changeOpen(ctx context.Context, tx pgx.Tx, now time.Time, actor string, old round, name string, groups []roundGroup, out *commv1.SaveConferenceRoundResponse) error {
	if len(groups) != len(old.groups) {
		return refused("opened")
	}
	if _, err := tx.Exec(ctx, `UPDATE conference_rounds SET name = $2, row_version = row_version + 1 WHERE round_id = $1::uuid`, old.id, name); err != nil {
		return err
	}
	var later []string
	for _, g := range groups {
		was := old.group(g.id)
		if was == nil || g.level != was.level || g.site != was.site || g.date != was.date || g.minutes != was.minutes || g.forAll != was.forAll {
			return refused("opened")
		}
		if err := writeGroup(ctx, tx, old.id, &g); err != nil {
			return err
		}
		if !g.deadline.Equal(was.deadline) {
			// A deadline to come settles the round once more; whoever was reminded of the old one is reminded of the new one.
			if _, err := tx.Exec(ctx, `UPDATE conference_round_groups SET settled_at = NULL, reminded_at = NULL WHERE group_id = $1::uuid`, g.id); err != nil {
				return err
			}
			later = append(later, g.id)
		}
		if slices.Equal(g.starts, was.starts) {
			continue
		}
		series, err := column(ctx, tx, `SELECT series_id::text FROM conference_series WHERE group_id = $1::uuid ORDER BY series_id`, g.id)
		if err != nil {
			return err
		}
		begins := make([]time.Time, len(g.starts))
		for i, start := range g.starts {
			begins[i] = at(g.day, start)
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM conference_slots WHERE series_id = ANY($1::uuid[]) ORDER BY slot_id FOR UPDATE`, series); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE conference_slots s SET removed = true WHERE series_id = ANY($1::uuid[]) AND NOT removed AND NOT (lower(period) = ANY($2::timestamptz[]))
			  AND NOT EXISTS (SELECT 1 FROM conference_bookings b WHERE b.slot_id = s.slot_id AND b.status = 'CONFIRMED')`, series, begins); err != nil {
			return err
		}
		var kept int32
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM conference_slots WHERE series_id = ANY($1::uuid[]) AND NOT removed AND NOT (lower(period) = ANY($2::timestamptz[]))`, series, begins).Scan(&kept); err != nil {
			return err
		}
		out.Kept += kept
		if err := fillSlots(ctx, tx, g, series...); err != nil {
			return err
		}
	}
	list, err := readRounds(ctx, tx, old.id)
	if err != nil {
		return err
	}
	if len(later) > 0 {
		open, err := s.openParties(ctx, tx, now, list[0], later)
		if err != nil {
			return err
		}
		if err := tellInvited(ctx, tx, now, actor, list[0], open); err != nil {
			return err
		}
	}
	if err := followRoundLater(ctx, tx, now, list[0]); err != nil {
		return err
	}
	return roundLive(ctx, tx, now, old.id)
}

// RemoveConferenceRound removes a round before its slots are open.
func (s RoundService) RemoveConferenceRound(ctx context.Context, req *commv1.RemoveConferenceRoundRequest) (*commv1.RemoveConferenceRoundResponse, error) {
	out := &commv1.RemoveConferenceRoundResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RemoveConferenceRound", out, func(tx pgx.Tx, _ session.Principal, now time.Time) error {
		r, err := holdRound(ctx, tx, req.GetRoundId(), req.GetVersion())
		if err != nil {
			return err
		}
		if r.open {
			return refused("opened")
		}
		if err := roundLive(ctx, tx, now, r.id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM conference_rounds WHERE round_id = $1::uuid`, r.id)
		return err
	})
}

// OpenConferenceRound opens the slots and invites the families.
func (s RoundService) OpenConferenceRound(ctx context.Context, req *commv1.OpenConferenceRoundRequest) (*commv1.OpenConferenceRoundResponse, error) {
	out := &commv1.OpenConferenceRoundResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "OpenConferenceRound", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, err := holdRound(ctx, tx, req.GetRoundId(), req.GetVersion())
		if err != nil {
			return err
		}
		if r.open {
			return refused("opened")
		}
		for _, g := range r.groups {
			if g.deadline.Before(dayOf(now)) || !g.deadline.Before(g.day) {
				return refused("past")
			}
			if _, err := tx.Exec(ctx, `UPDATE conference_round_groups SET day = $2::date WHERE group_id = $1::uuid`, g.id, iso(g.day)); err != nil {
				return err
			}
		}
		if err := s.syncChildren(ctx, tx, r); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE conference_rounds SET opened_at = $2, row_version = row_version + 1 WHERE round_id = $1::uuid`, r.id, now); err != nil {
			return err
		}
		r.open = true
		children, err := roundChildren(ctx, tx, r.id)
		if err != nil {
			return err
		}
		for _, c := range children {
			if c.excluded || len(c.team) == 0 {
				continue
			}
			if err := invite(ctx, tx, now, p.UserID, r, *r.group(c.group), c); err != nil {
				return err
			}
			out.Invited++
		}
		open, err := s.openParties(ctx, tx, now, r, nil)
		if err != nil {
			return err
		}
		if err := tellInvited(ctx, tx, now, p.UserID, r, open); err != nil {
			return err
		}
		if err := tellTeams(ctx, tx, now, p.UserID, KindConferenceRound, r, "open"); err != nil {
			return err
		}
		if err := followRoundLater(ctx, tx, now, r); err != nil {
			return err
		}
		return roundLive(ctx, tx, now, r.id)
	})
}
