package seed

// Who is there on the demo (REQ-CUST-GOV-055, -056, REQ-CUST-SAFE-013): every class teacher works at the site of her class with its level, the office and
// the care for the whole of a site, an intern has no login, one teacher is away for a morning, and one visit is announced.

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	morning   = corev1.DayPart_DAY_PART_MORNING
	midday    = corev1.DayPart_DAY_PART_MIDDAY
	afternoon = corev1.DayPart_DAY_PART_AFTERNOON
)

func (d *daily) onsite() error {
	run := d.run("onsite")
	svc, visits, office := onsite.NewServiceOn(run), onsite.NewVisitsOn(run), d.as(Karin)
	type place struct{ user, last, site, level string }
	// The class teachers with the site of the class and the level of most of its children, then the office and the care at the sites in turn.
	rows, err := d.tx.Query(d.ctx, `
		WITH class AS (
			SELECT DISTINCT ON (c.class_teacher_user_id) c.class_teacher_user_id AS user_id, coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY name LIMIT 1)) AS site_id,
			       (SELECT l FROM (SELECT student_level_id(e.student_id, $1::date, $1::date) AS l FROM student_enrollments e WHERE e.class_id = c.class_id AND e.active_period @> $1::date) x
			        GROUP BY l ORDER BY count(*) DESC, l LIMIT 1) AS level_id
			FROM classes c JOIN academic_years y USING (academic_year_id) WHERE c.class_teacher_user_id IS NOT NULL AND c.archived_at IS NULL AND lower(y.period) <= $1::date
			ORDER BY c.class_teacher_user_id, y.period DESC, c.name),
		site AS (SELECT site_id, row_number() OVER (ORDER BY name) - 1 AS n, count(*) OVER () AS sites FROM sites),
		others AS (SELECT x.id::uuid AS user_id, x.n - 1 AS n FROM unnest($2::text[]) WITH ORDINALITY x (id, n))
		SELECT u.user_id::text, u.last_name, coalesce(c.site_id::text, ''), coalesce(c.level_id::text, '') FROM class c JOIN users u USING (user_id)
		UNION ALL
		SELECT u.user_id::text, u.last_name, coalesce(s.site_id::text, ''), '' FROM others o JOIN users u USING (user_id) LEFT JOIN site s ON s.n = o.n % s.sites
		WHERE o.user_id NOT IN (SELECT user_id FROM class)
		ORDER BY 2, 1`, d.today, []string{d.users[Karin.Persona], d.users[Andrea.Persona], d.users[Claudia.Persona]})
	if err != nil {
		return err
	}
	staff, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p place, err error) {
		return p, row.Scan(&p.user, &p.last, &p.site, &p.level)
	})
	if err != nil {
		return err
	}
	from, err := time.Parse(time.DateOnly, d.today)
	if err != nil {
		return err
	}
	week := func(site, level string, free int, parts ...corev1.DayPart) (out []*corev1.StaffSlot) {
		for day := int32(1); day <= 5; day++ {
			for _, part := range parts {
				if int(day) != free || part == morning {
					out = append(out, &corev1.StaffSlot{Weekday: day, Part: part, SiteId: site, LevelId: level})
				}
			}
		}
		return out
	}
	var first place
	for i, p := range staff {
		if p.level != "" && first.user == "" {
			first = p
		}
		// Everybody has one free afternoon, not the same.
		if _, err := svc.SaveStaffPlan(office, &corev1.SaveStaffPlanRequest{IdempotencyKey: d.key(), PersonId: p.user, From: localDate(from), Slots: week(p.site, p.level, 1+i%5, morning, midday, afternoon)}); err != nil {
			return fmt.Errorf("the plan of %s: %w", p.last, err)
		}
	}
	day, ok, err := presence.NextSchoolDay(d.ctx, d.tx, d.now)
	if err != nil || !ok || first.user == "" {
		return err
	}
	intern, err := svc.SaveStaffMember(office, &corev1.SaveStaffMemberRequest{IdempotencyKey: d.key(), FirstName: "Nina", LastName: "Baumgartner", SiteId: first.site, LastDay: localDate(day.AddDate(0, 1, 0))})
	if err != nil {
		return err
	}
	if _, err := svc.SaveStaffPlan(office, &corev1.SaveStaffPlanRequest{IdempotencyKey: d.key(), PersonId: intern.Id, ExpectedVersion: intern.Version, From: localDate(from), Slots: week(first.site, first.level, 0, morning, midday)}); err != nil {
		return err
	}
	if _, err := svc.SaveStaffAbsence(office, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: d.key(), PersonId: staff[len(staff)-1].user, FirstDay: localDate(day), LastDay: localDate(day), Parts: []corev1.DayPart{morning}}); err != nil {
		return err
	}
	var trial string
	if err := d.tx.QueryRow(d.ctx, `SELECT kind_id::text FROM visit_kinds WHERE removed_at IS NULL ORDER BY position LIMIT 1`).Scan(&trial); err != nil {
		return err
	}
	_, err = visits.SaveVisit(office, &corev1.SaveVisitRequest{IdempotencyKey: d.key(), Visit: &corev1.Visit{Day: localDate(day), SiteId: first.site, LevelId: first.level, Parts: []corev1.DayPart{morning, midday},
		FirstName: "Sara", LastName: "Wenger", KindId: trial, Eats: true}})
	return err
}
