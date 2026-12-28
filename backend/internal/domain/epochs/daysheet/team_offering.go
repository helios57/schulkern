package daysheet

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// GetOfferingTimeWarnings says before an offering is saved what does not fit for its teachers. See the contract in teamday.proto.
func (s *TeamService) GetOfferingTimeWarnings(ctx context.Context, req *epochsv1.GetOfferingTimeWarningsRequest) (*epochsv1.GetOfferingTimeWarningsResponse, error) {
	p, err := teamReader(ctx)
	if err != nil {
		return nil, err
	}
	starts, err := command.Clock("starts_at", req.GetStartsAt())
	if err == nil && starts == "" {
		err = command.Invalid("starts_at")
	}
	if err != nil {
		return nil, err
	}
	ends, err := command.Clock("ends_at", req.GetEndsAt())
	if err == nil && ends <= starts {
		err = command.Invalid("ends_at")
	}
	if err != nil {
		return nil, err
	}
	if req.GetWeekday() < 1 || req.GetWeekday() > 5 {
		return nil, command.Invalid("weekday")
	}
	epoch := command.Canonical(req.GetEpochId())
	if epoch == "" {
		return nil, command.Invalid("epoch_id")
	}
	id, grid, room := req.GetOfferingId(), req.GetGridId(), req.GetRoomId()
	for _, x := range []struct {
		name string
		id   *string
	}{{"offering_id", &id}, {"grid_id", &grid}, {"room_id", &room}} {
		if *x.id == "" {
			continue
		}
		if *x.id = command.Canonical(*x.id); *x.id == "" {
			return nil, command.Invalid(x.name)
		}
	}
	teachers := make([]string, 0, len(req.GetTeacherIds())+1)
	for _, x := range req.GetTeacherIds() {
		if x = command.Canonical(x); x == "" {
			return nil, command.Invalid("teacher_ids")
		}
		teachers = append(teachers, x)
	}
	out := &epochsv1.GetOfferingTimeWarningsResponse{}
	return out, s.run.Read(ctx, "checking the time of an offering", func(tx pgx.Tx, now time.Time) error {
		var site, lead string
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(coalesce((SELECT site_id FROM rooms WHERE room_id::text = $1),
			                         (SELECT site_id FROM time_grids WHERE time_grid_id = coalesce(nullif($2, '')::uuid, default_time_grid_id())))::text, ''),
			       coalesce((SELECT user_id::text FROM module_offering_teachers WHERE offering_id::text = $3 AND lead), CASE WHEN $3 = '' THEN $4 ELSE '' END)`, room, grid, id, p.UserID).Scan(&site, &lead); err != nil {
			return err
		}
		if req.GetKeepsLead() && lead != "" {
			teachers = slices.Insert(teachers, 0, lead)
		}
		r := &reader{ctx: ctx, db: tx}
		days := rows(r, `SELECT d FROM epochs e CROSS JOIN LATERAL school_days(greatest(lower(e.active_period), $2::date), upper(e.active_period) - 1) d
			WHERE e.epoch_id = $1::uuid AND extract(isodow FROM d) = $3 ORDER BY d`, func(row pgx.CollectableRow) (d time.Time, err error) { return d, row.Scan(&d) }, epoch, dateText(catalog.Day(now)), req.GetWeekday())
		names := map[string]string{}
		for _, x := range rows(r, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id::text = ANY($1)`,
			func(row pgx.CollectableRow) (x [2]string, err error) { return x, row.Scan(&x[0], &x[1]) }, teachers) {
			names[x[0]] = x[1]
		}
		if r.err != nil {
			return r.err
		}
		// A lesson of any week counts; that she does not work then only when it is so in every week: a single day off says nothing about the epoch.
		seen, away, found := map[string]int{}, map[string]int{}, map[string][]*epochsv1.TeamWarning{}
		for _, day := range days {
			t, ok, err := s.find(ctx, tx, now, p, &epochsv1.GetTeamDayRequest{EpochId: epoch, Date: localDate(day)})
			if err != nil || !ok {
				return err
			}
			if err := t.load(ctx, tx); err != nil {
				return err
			}
			t.dates, t.marks = nil, nil
			t.lessons = slices.DeleteFunc(t.lessons, func(l *lesson) bool { return l.special }) // a single day too
			for _, l := range t.lessons {
				l.subs = nil
			}
			for _, who := range teachers {
				if names[who] == "" {
					continue
				}
				t.full[who] = names[who]
				for _, w := range t.warnings(who, starts, ends, site, id) {
					if w.Away {
						away[who]++ // the day says nothing about where she works then
					}
					key := fmt.Sprint(who, w.Outside, w.Away, w.Place, w.StartsAt, w.Title, w.Children)
					if seen[key]++; seen[key] == 1 {
						found[who] = append(found[who], w)
					}
				}
			}
		}
		for _, who := range teachers {
			for _, w := range found[who] {
				if w.Away || w.Outside && seen[fmt.Sprint(who, w.Outside, w.Away, w.Place, w.StartsAt, w.Title, w.Children)]+away[who] < len(days) {
					continue
				}
				out.Warnings = append(out.Warnings, w)
			}
			delete(found, who) // the same person named twice
		}
		return nil
	})
}
