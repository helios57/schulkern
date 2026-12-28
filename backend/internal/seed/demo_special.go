package seed

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// demoSpecial are the two offerings of the special week of the public demo (issue 562, REQ-CUST-ACAD-110): who holds them, and a maximum.
var demoSpecial = []struct {
	title, description, teacher string
	max                         int32
}{
	{"Hütte bauen", "Wir bauen im Wald eine Hütte aus Ästen. Bitte Regenkleider und Handschuhe mitnehmen.", "Meier", 0},
	{"Tierspuren", "Wir suchen Spuren im Wald und giessen sie mit Gips ab.", DemoPreparer, 12},
}

// special writes the special week «Projektwoche Wald» of the levels Mittelstufe and Oberstufe in Spielhausen, two to three weeks ahead whenever the demo is
// restored: released, with its enrolment window open. The children whom their coach enrols are in an offering; the others choose for themselves.
func (d *daily) special() error {
	z := d.now.In(clock.Zurich)
	today := time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
	var epoch string
	var monday time.Time
	err := d.tx.QueryRow(d.ctx, `SELECT e.epoch_id::text, m::date FROM epochs e, generate_series(date_trunc('week', $1::date::timestamp) + interval '21 days', $1::date + interval '120 days', interval '7 days') m
		WHERE year_released(e.academic_year_id) AND e.active_period @> daterange(m::date, m::date + 5) AND (SELECT count(*) FROM school_days(m::date, m::date + 4)) = 5
		ORDER BY m LIMIT 1`, today.Format(time.DateOnly)).Scan(&epoch, &monday)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // in the last weeks of a school year there is no week to come
	}
	if err != nil {
		return err
	}
	f := &epochsv1.SpecialDayFields{EpochId: epoch, Name: "Projektwoche Wald", FirstDay: localDate(monday), LastDay: localDate(monday.AddDate(0, 0, 4)), InYearReport: true,
		Times:        []*epochsv1.SpecialDayTime{{StartsAt: "08:00", EndsAt: "12:00"}},
		WindowOpens:  timestamppb.New(time.Date(z.Year(), z.Month(), z.Day()-1, 8, 0, 0, 0, clock.Zurich)),
		WindowCloses: timestamppb.New(time.Date(z.Year(), z.Month(), z.Day()+7, 18, 0, 0, 0, clock.Zurich))}
	rows, err := d.tx.Query(d.ctx, `SELECT s.site_id::text, l.level_id::text FROM sites s, school_levels l WHERE s.name = $1 AND l.name IN ('Mittelstufe', 'Oberstufe') ORDER BY l.name`, offersSite)
	if err != nil {
		return err
	}
	if f.Places, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.SpecialDayPlace, error) {
		p := &epochsv1.SpecialDayPlace{}
		return p, r.Scan(&p.SiteId, &p.LevelId)
	}); err != nil || len(f.Places) == 0 {
		return err
	}
	svc, office := special.NewService(d.run("epochs")), d.as(Karin)
	made, err := svc.SaveSpecialDay(office, &epochsv1.SaveSpecialDayRequest{IdempotencyKey: d.key(), Fields: f})
	if err != nil {
		return err
	}
	var offerings []string
	for _, x := range demoSpecial {
		var teacher string
		if err := d.tx.QueryRow(d.ctx, `SELECT user_id::text FROM users WHERE last_name = $1 AND roles & $2 <> 0 ORDER BY user_id LIMIT 1`, x.teacher, int32(authz.RoleTeacher)).Scan(&teacher); err != nil {
			return err
		}
		o, err := svc.SaveSpecialOffering(office, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: d.key(), SpecialDayId: made.Day.Id, Fields: &epochsv1.SpecialOfferingFields{
			Title: x.title, Description: x.description, Days: weekDays(monday), StartsAt: "08:00", EndsAt: "12:00", MaxParticipants: x.max, TeacherIds: []string{teacher}}})
		if err != nil {
			return err
		}
		if _, err := svc.ReleaseSpecialOffering(office, &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: d.key(), OfferingId: o.Offering.Id, RowVersion: o.Offering.RowVersion}); err != nil {
			return err
		}
		offerings = append(offerings, o.Offering.Id)
	}
	if _, err := svc.ReleaseSpecialDay(office, &epochsv1.ReleaseSpecialDayRequest{IdempotencyKey: d.key(), SpecialDayId: made.Day.Id, RowVersion: made.Day.RowVersion}); err != nil {
		return err
	}
	rows, err = d.tx.Query(d.ctx, `SELECT s.student_id::text FROM students s WHERE special_day_of(s.student_id, $1::date) = $2::uuid AND student_enrolled_by(s.student_id, $3::date) = 'COACH'
		ORDER BY s.last_name, s.first_name, s.student_id`, command.ISO(monday), made.Day.Id, command.ISO(today))
	if err != nil {
		return err
	}
	children, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for i, child := range children {
		in := offerings[0]
		if i%4 == 1 { // as many as the smaller one has room for, and a few places for whoever chooses herself
			in = offerings[1]
		}
		if _, err := svc.SetSpecialEnrolment(office, &epochsv1.SetSpecialEnrolmentRequest{IdempotencyKey: d.key(), OfferingId: in, StudentId: child, Enrolled: true}); err != nil {
			return err
		}
	}
	return nil
}

// weekDays are the five days from a Monday on.
func weekDays(monday time.Time) (out []*commonv1.LocalDate) {
	for i := range 5 {
		out = append(out, localDate(monday.AddDate(0, 0, i)))
	}
	return out
}
