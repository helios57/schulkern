package seed

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// The rounds of conferences of the public demo (feature comm, #516, REQ-CUST-COMM-025): the templates a school of this kind begins with, one round that is
// open, so a family chooses a slot, and one that is prepared, so the teams are set and the slots opened. The dates lie ahead whenever the demo is restored.

// demoTimes are the beginnings of the slots of a level for a length in minutes.
type demoTimes struct {
	level   string
	minutes int32
	starts  []string
	forAll  bool
}

var (
	middleTimes = demoTimes{"Mittelstufe", 20, []string{"08:00", "08:25", "08:50", "09:15", "09:50", "10:15", "10:40", "11:05", "11:30", "12:05", "12:30", "13:00"}, true}
	basisTimes  = demoTimes{"Basisstufe", 25, []string{"08:00", "08:40", "09:20", "10:00", "10:40", "11:20", "12:00"}, true}
)

// demoPlans are the two templates.
var demoPlans = []struct {
	name   string
	levels []demoTimes
	ahead  int // how many days from now its round is
	open   bool
}{
	{"1. Elterngespräch", []demoTimes{{"Oberstufe", 20, []string{"08:00", "08:25", "08:50", "09:15", "09:50", "10:15", "10:40", "11:05", "11:35", "12:00", "12:25", "12:50", "13:15"}, true}, middleTimes, basisTimes}, 28, true},
	{"2. Elterngespräch", []demoTimes{{"Oberstufe", 35, []string{"08:00", "08:40", "09:20", "10:00", "10:40", "11:20", "12:00", "12:40", "13:20"}, false}, middleTimes, basisTimes}, 70, false},
}

// demoDeadline is how many days before the round the families choose, demoRemind how many days before that they are reminded.
const demoDeadline, demoRemind = 14, 3

func (d *daily) conferences() error {
	svc, office := comm.NewRoundsIn(d.tx, feature.Deps{Clock: instant{d.now}, Log: d.run(comm.Name).Log}), d.as(Karin)
	for _, p := range demoPlans {
		var groups []*commv1.ConferenceSettings
		for _, x := range p.levels {
			var level string
			err := d.tx.QueryRow(d.ctx, `SELECT level_id::text FROM school_levels WHERE name = $1`, x.level).Scan(&level)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // a school without the levels of the demo
			}
			if err != nil {
				return err
			}
			groups = append(groups, &commv1.ConferenceSettings{LevelId: level, Minutes: x.minutes, Starts: x.starts, ForAll: x.forAll, Assign: x.forAll, DeadlineDays: demoDeadline, Remind: true, RemindDays: demoRemind})
		}
		if len(groups) == 0 {
			return nil
		}
		if _, err := svc.SaveConferencePlan(office, &commv1.SaveConferencePlanRequest{IdempotencyKey: d.key(), Plan: &commv1.ConferencePlan{Name: p.name, Groups: groups}}); err != nil {
			return err
		}
		date, day, err := d.conferenceDate(p.name, p.ahead)
		if err != nil || date == "" {
			return err // in the last weeks of a school year there is no round to come
		}
		round := &commv1.ConferenceRound{Name: p.name}
		for _, g := range groups {
			round.Groups = append(round.Groups, &commv1.ConferenceGroup{Settings: g, DateId: date, Deadline: localDate(day.AddDate(0, 0, -demoDeadline))})
		}
		out, err := svc.SaveConferenceRound(office, &commv1.SaveConferenceRoundRequest{IdempotencyKey: d.key(), Round: round})
		if err != nil {
			return err
		}
		if p.open {
			if _, err := svc.OpenConferenceRound(office, &commv1.OpenConferenceRoundRequest{IdempotencyKey: d.key(), RoundId: out.RoundId, Version: 1}); err != nil {
				return err
			}
		}
	}
	return nil
}

// conferenceDate writes a date for a round on the first Wednesday so many days ahead that is a school day; "" when the school year is over by then.
func (d *daily) conferenceDate(title string, ahead int) (id string, day time.Time, err error) {
	z := d.now.In(clock.Zurich)
	from := time.Date(z.Year(), z.Month(), z.Day()+ahead, 0, 0, 0, 0, time.UTC)
	err = d.tx.QueryRow(d.ctx, `SELECT s FROM school_days($1::date, $1::date + 60) s WHERE extract(isodow FROM s) = 3 ORDER BY s LIMIT 1`, from.Format(time.DateOnly)).Scan(&day)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
		return "", day, err
	}
	err = d.tx.QueryRow(d.ctx, `
		INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, starts_at, ends_at)
		SELECT y.academic_year_id, k.kind_id, $1, $2::date, $2::date, '08:00', '14:00' FROM released_years y, date_kinds k WHERE y.period @> $2::date AND k.name = 'Elterngespräche' RETURNING date_id::text`,
		title, day.Format(time.DateOnly)).Scan(&id)
	return id, day, err
}
