package meals

import (
	"context"
	"encoding/json"
	"slices"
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

// maxPrice bounds a price per meal: CHF 1000.
const maxPrice = 100000

// since is the day from which the prices and weekdays shown hold: the last entry's.
func (r rules) since() time.Time {
	last := r.tariffs[0].Day
	for _, s := range r.Sites {
		last = later(last, s.held[0].Day)
	}
	return last
}

// settings are what the form shows: the values that hold in the end, with the day from which they do when it is still to come.
func (r rules) settings(now time.Time) *mealsv1.MealSettings {
	w := r.wire(now)
	out := &mealsv1.MealSettings{PriceRappen: r.tariffs[0].Price, StaffPriceRappen: r.tariffs[0].Staff, Cutoff: r.Cutoff, Periods: w.Periods, CostCentre: r.CostCentre, Sites: w.Sites, Version: r.Version,
		WeekdaysBy: mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_FAMILY, Billing: r.modes[0].wire(dayOf(now)), NextMonth: wireDay(nextMonth(dayOf(now)))}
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
	t := tariff{Price: w.GetPriceRappen(), Staff: w.GetStaffPriceRappen()}
	r := rules{tariffs: []tariff{t}, Cutoff: w.GetCutoff(), CostCentre: strings.TrimSpace(w.GetCostCentre())}
	price := func(p int64) bool { return p >= 0 && p <= maxPrice && p%5 == 0 }
	if !price(t.Price) {
		return r, invalid("price")
	}
	if !price(t.Staff) {
		return r, invalid("staff_price")
	}
	if t, err := time.Parse("15:04", r.Cutoff); err != nil || t.Format("15:04") != r.Cutoff {
		return r, invalid("cutoff")
	}
	for _, p := range w.GetPeriods() {
		name, ok := periodName(p)
		if !ok || slices.Contains(r.Periods, name) {
			return r, invalid("periods")
		}
		r.Periods = append(r.Periods, name)
	}
	if len(r.Periods) == 0 {
		return r, invalid("periods")
	}
	if by := w.GetWeekdaysBy(); by < 0 || by > mealsv1.MealWeekdaysBy_MEAL_WEEKDAYS_BY_OFFICE {
		return r, invalid("weekdays_by")
	}
	if w.GetBilling() != nil {
		m, err := cleanMode(w.GetBilling())
		if err != nil {
			return r, err
		}
		r.modes = []mode{m}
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
	billing := map[string]any{"mode": r.modes[0].Name}
	if r.modes[0].Name == modeFlat {
		billing["from"] = iso(r.modes[0].Day)
		var pupils, staff []string
		for _, a := range r.modes[0].Rates {
			pupils, staff = append(pupils, CHF(a.Pupil)), append(staff, CHF(a.Staff))
		}
		billing["rates"], billing["staff_rates"] = pupils, staff
	}
	b, _ := json.Marshal(map[string]any{"weekdays_by_office": r.ByOffice, "billing": billing, "price": CHF(r.tariffs[0].Price), "staff_price": CHF(r.tariffs[0].Staff), "cutoff": r.Cutoff, "periods": r.Periods, "cost_centre": r.CostCentre, "weekdays": sites})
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
		// Prices and weekdays hold from a day on: the days before it, eaten and billed, never change (REQ-CUST-OPS-004).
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
			UPDATE meal_settings SET cutoff = $1::text::time, periods = $2, cost_centre = $3, weekdays_by = coalesce(NULLIF($4, ''), weekdays_by), row_version = row_version + 1`,
			next.Cutoff, next.Periods, next.CostCentre, by); err != nil {
			return err
		}
		if len(next.modes) > 0 {
			from, movedFrom, err := before.billingFrom(req, dayOf(now))
			if err != nil {
				return err
			}
			if err := setMode(ctx, tx, before, next.modes[0], from, movedFrom); err != nil {
				return err
			}
		}
		if err := setTariff(ctx, tx, before, next.tariffs[0], valid, planned); err != nil {
			return err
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
		if after.audited() != before.audited() || !after.since().Equal(before.since()) || !after.modes[0].Day.Equal(before.modes[0].Day) {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
				SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "meals", Before: before.audited(), After: after.audited()}); err != nil {
				return err
			}
			// The lines follow the prices and weekdays: the job of the night runs at once.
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

// setTariff writes the prices that hold from the day on, in place of every later entry. moved is the day of the planned change that the form
// moved to another one, zero for none: that change is replaced also when the new day is later. The same values on the same day write nothing.
func setTariff(ctx context.Context, tx pgx.Tx, r rules, t tariff, valid, moved time.Time) error {
	last, from := r.tariffs[0], valid
	if !moved.IsZero() && last.Day.Equal(moved) {
		from = earlier(valid, moved)
	} else if last.Price == t.Price && last.Staff == t.Staff {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM meal_prices WHERE valid_from >= $1`, from); err != nil {
		return err
	}
	if held := r.tariff(from.AddDate(0, 0, -1)); held.Price == t.Price && held.Staff == t.Staff {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO meal_prices (valid_from, price_rappen, staff_price_rappen) VALUES ($1, $2, $3)`, valid, t.Price, t.Staff)
	return err
}

// setWeekdays writes the meal weekdays of a site from the day on, like setTariff. The days before keep what held on them: a site without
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
