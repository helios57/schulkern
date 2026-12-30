package meals

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// EventSettings is the type of the live event of saved settings.
var EventSettings = string((&mealsv1.MealSettingsChanged{}).ProtoReflect().Descriptor().FullName())

// since is the day from which the weekdays shown hold: the last entry's.
func (r rules) since() time.Time {
	var last time.Time
	for _, s := range r.Sites {
		last = later(last, s.held[0].Day)
	}
	return last
}

// settings are what the form shows: the values that hold in the end, with the day from which they do when it is still to come.
func (r rules) settings(now time.Time) *mealsv1.MealSettings {
	out := &mealsv1.MealSettings{Cutoff: r.Cutoff, CostCentre: r.CostCentre, Sites: r.wire(now).Sites, Version: r.Version,
		WeekdaysBy: mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_FAMILY, Billing: r.flat[0].wire(dayOf(now)), NextMonth: wireDay(nextMonth(dayOf(now)))}
	if r.ByOffice {
		out.WeekdaysBy = mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_OFFICE
	}
	if since := r.since(); since.After(dayOf(now)) {
		out.ValidFrom = wireDay(since)
	}
	return out
}

// GetMealSettings returns the lunch settings.
func (s *Service) GetMealSettings(ctx context.Context, _ *mealsv1.GetMealSettingsRequest) (*mealsv1.GetMealSettingsResponse, error) {
	out := &mealsv1.GetMealSettingsResponse{}
	err := s.read(ctx, "reading the settings", func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		out.Settings = r.settings(now)
		return nil
	})
	return out, err
}

// clean checks the settings of a request and returns them as rules (without the sites).
func clean(w *mealsv1.MealSettings) (rules, error) {
	r := rules{Cutoff: w.GetCutoff(), CostCentre: strings.TrimSpace(w.GetCostCentre())}
	if t, err := time.Parse("15:04", r.Cutoff); err != nil || t.Format("15:04") != r.Cutoff {
		return r, invalid("cutoff")
	}
	if by := w.GetWeekdaysBy(); by < 0 || by > mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_OFFICE {
		return r, invalid("weekdays_by")
	}
	if w.GetBilling() != nil {
		x, err := cleanRates(w.GetBilling())
		if err != nil {
			return r, err
		}
		r.flat = []rates{x}
	}
	if r.CostCentre == "" || utf8.RuneCountInString(r.CostCentre) > 60 {
		return r, invalid("cost_centre")
	}
	return r, nil
}

// audited are the settings as the audit row holds them.
func (r rules) audited() string {
	sites := map[string]string{}
	for _, s := range r.Sites {
		sites[s.Name] = weekdayList(s.Days)
	}
	var pupils, staff []string
	for _, a := range r.flat[0].Amounts {
		pupils, staff = append(pupils, CHF(a.Pupil)), append(staff, CHF(a.Staff))
	}
	billing := map[string]any{"from": iso(r.flat[0].Day), "rates": pupils, "staff_rates": staff}
	b, _ := json.Marshal(map[string]any{"weekdays_by_office": r.ByOffice, "billing": billing, "cutoff": r.Cutoff, "cost_centre": r.CostCentre, "weekdays": sites})
	return string(b)
}

// SaveMealSettings saves the lunch settings.
func (s *Service) SaveMealSettings(ctx context.Context, req *mealsv1.SaveMealSettingsRequest) (*mealsv1.SaveMealSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	next, err := clean(req.GetSettings())
	if err != nil {
		return nil, err
	}
	out := &mealsv1.SaveMealSettingsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveMealSettings", out, func(tx pgx.Tx, now time.Time) error {
		var version int64
		if err := tx.QueryRow(ctx, `SELECT row_version FROM meal_settings FOR UPDATE`).Scan(&version); err != nil {
			return err
		}
		if version != req.GetSettings().GetVersion() {
			return status.Error(codes.Aborted, "stale")
		}
		before, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		// Weekdays hold from a day on: the days before it, eaten and billed, never change (REQ-CUST-OPS-004).
		valid, planned := before.openDay(now), before.since()
		if req.GetValidFrom() != nil {
			day, ok := parseDay(req.GetValidFrom())
			switch {
			case !ok:
				return invalid("valid_from")
			case day.Before(valid):
				return refused("first_day_past")
			}
			valid = day
		}
		// The form shows one day for a change that is still to come. Another day moves that change; the same one leaves it alone.
		if !planned.After(dayOf(now)) || planned.Equal(valid) {
			planned = time.Time{}
		}
		by := map[mealsv1.MealWeekdaysBy]string{mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_FAMILY: "FAMILY", mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_OFFICE: "OFFICE"}[req.GetSettings().GetWeekdaysBy()]
		if _, err := tx.Exec(ctx, `
			UPDATE meal_settings SET cutoff = $1::text::time, cost_centre = $2, weekdays_by = coalesce(NULLIF($3, ''), weekdays_by), row_version = row_version + 1`,
			next.Cutoff, next.CostCentre, by); err != nil {
			return err
		}
		if len(next.flat) > 0 {
			from, movedFrom, err := before.billingFrom(req, dayOf(now))
			if err != nil {
				return err
			}
			if err := setRates(ctx, tx, before, next.flat[0], from, movedFrom); err != nil {
				return err
			}
		}
		for _, w := range req.GetSettings().GetSites() {
			days, ok := ParseWeekdays(w.GetWeekdays())
			own, known := before.site(w.GetSiteId())
			if !known || (!ok && len(w.GetWeekdays()) > 0) {
				return invalid("sites")
			}
			if err := setWeekdays(ctx, tx, own, days, valid, planned); err != nil {
				return err
			}
		}
		after, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		if after.audited() != before.audited() || !after.since().Equal(before.since()) || !after.flat[0].Day.Equal(before.flat[0].Day) {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
				SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "meals", Before: before.audited(), After: after.audited()}); err != nil {
				return err
			}
			// The lines follow the amounts and weekdays: the job of the night runs at once.
			if err := jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobSettle}); err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeSchool}, Type: EventSettings, EntityID: kitchenID, RowVersion: after.Version}); err != nil {
				return err
			}
		}
		out.Settings, out.SavedAt = after.settings(now), timestamppb.New(now)
		return nil
	}, func(tx pgx.Tx, now, at time.Time) error {
		r, err := readRules(ctx, tx, false)
		out.Settings, out.SavedAt = r.settings(now), timestamppb.New(at)
		return err
	})

	if err != nil {
		return nil, err
	}
	return out, nil
}

// setWeekdays writes the meal weekdays of a site from the day on, in place of every later entry. moved is the day of the planned change that the form
// moved to another one, zero for none: that change is replaced also when the new day is later. The same weekdays on the same day write nothing. The days before keep what held on them: a site without
// entries of its own takes over the whole history of the school it belongs to.
func setWeekdays(ctx context.Context, tx pgx.Tx, s site, days Weekdays, valid, moved time.Time) error {
	last, from := s.held[0], valid
	if !moved.IsZero() && last.Day.Equal(moved) {
		from = earlier(valid, moved)
	} else if s.Days == days {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO meal_weekdays (site_id, valid_from, weekdays)
		SELECT NULLIF($1, '')::uuid, h.valid_from, h.weekdays
		FROM (SELECT valid_from, weekdays FROM meal_weekdays WHERE site_id IS NULL
		      UNION ALL SELECT '0001-01-01', $2 WHERE NOT EXISTS (SELECT 1 FROM meal_weekdays WHERE site_id IS NULL)) h
		WHERE NOT EXISTS (SELECT 1 FROM meal_weekdays WHERE site_id IS NOT DISTINCT FROM NULLIF($1, '')::uuid)`, s.ID, int16(EveryWeekday)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM meal_weekdays WHERE site_id IS NOT DISTINCT FROM NULLIF($1, '')::uuid AND valid_from >= $2`, s.ID, from); err != nil {
		return err
	}
	if s.on(from.AddDate(0, 0, -1)) == days {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO meal_weekdays (site_id, valid_from, weekdays) VALUES (NULLIF($1, '')::uuid, $2, $3)`, s.ID, valid, int16(days))
	return err
}
