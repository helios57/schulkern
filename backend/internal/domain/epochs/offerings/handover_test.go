package offerings_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-11.S4 (Go), the part of the epochs feature: a teacher who leaves hands her offerings of the epochs that are not over
// and her modules to her successor; the enrolled families, their coaches and a second teacher are told of the new teacher
// once, the two themselves of nothing. Of an epoch that is over only an offering whose completion sheet is open goes, and
// tells nobody; the others and a cancelled offering stay as they were.
func TestHandover_offeringsAndModules(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	karinID := s.only(authz.RoleSchoolAdmin, 0)
	karin := s.as(karinID)
	leaver := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	next := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), leaver)
	third := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), leaver, next)
	epoch := func(n int) string { return s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, n) }
	add := func(teacher, second string, number int, release bool) string {
		t.Helper()
		made, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher,
			ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
			Fields:   &epochsv1.OfferingFields{EpochId: epoch(number), Weekday: 2, FirstWindow: 4, LastWindow: 4, SecondTeacherId: second}})
		if err != nil {
			t.Fatal(err)
		}
		if release {
			s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, made.Offering.Id)
		}
		return made.Offering.Id
	}
	filled := add(leaver, "", 1, true)
	leads, seconds, both, draft, past, gone := add(leaver, third, 2, true), add(third, leaver, 2, true), add(leaver, next, 2, true),
		add(leaver, "", 3, false), add(leaver, "", 1, true), add(leaver, "", 2, false)
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, gone)
	student := s.students(1)[0]
	s.enrol(student, epoch(2), leads, "CONFIRMED")
	s.enrol(s.students(2)[1], epoch(1), filled, "CONFIRMED")
	s.exec(`INSERT INTO module_completions (enrolment_id, status, recorded_at) SELECT enrolment_id, 'COMPLETED', '2026-10-09T10:00:00Z' FROM enrolments WHERE offering_id = $1::uuid`, filled)
	s.exec(`DELETE FROM notifications`)
	// The first day after the first epoch: that one is over.
	last, err := time.Parse(time.DateOnly, s.id(`SELECT upper(active_period)::text FROM epochs WHERE number = 1`))
	if err != nil {
		t.Fatal(err)
	}
	h := people.Handover{From: leaver, FromName: "Alt", To: people.Taker{ID: next, Name: "Neu"}, LastDay: last, Actor: people.Actor{UserID: karinID, Roles: authz.RoleSchoolAdmin}}
	var x offerings.Handover
	holds := func(day time.Time) []people.HandoverItem {
		t.Helper()
		units, err := x.Units(bg, s.pool, leaver, day)
		if err != nil {
			t.Fatal(err)
		}
		return people.HandoverItems(units)
	}
	modules := s.count(`SELECT count(*) FROM modules WHERE owner_user_id = $1::uuid`, leaver)
	if items := holds(last); len(items) != 2 || items[0].Kind != "offerings" || items[0].Count != 4 || items[1].Count != modules {
		t.Fatalf("she holds %+v; %d modules", items, modules)
	}
	// On the last day of the first epoch its offering is still hers to hand over.
	if items := holds(last.AddDate(0, 0, -1)); items[0].Kind != "offerings" || items[0].Count != 6 {
		t.Fatalf("on the last day of an epoch she holds %+v", items)
	}
	// An open completion sheet of the epoch that is over goes over by its name; a filled one, a trial and one of an earlier
	// school year stay.
	s.enrol(student, epoch(1), past, "CONFIRMED")
	if items := holds(last); len(items) != 3 || items[1].Kind != "sheets" || items[1].Count != 1 || items[1].Names[0] != "Töpfern" {
		t.Fatalf("with an open sheet she holds %+v", items)
	}
	// In the next school year the sheet is one of an earlier year and stays; the last day before it, it still goes over.
	s.exec(`INSERT INTO academic_years (name, period, released_at) SELECT 'danach', daterange(upper(period), upper(period) + 300), '2026-08-17' FROM academic_years WHERE period @> '2026-10-06'::date`)
	begins, err := time.Parse(time.DateOnly, s.id(`SELECT lower(period)::text FROM academic_years WHERE name = 'danach'`))
	if err != nil {
		t.Fatal(err)
	}
	sheets := func(day time.Time) bool {
		return slices.ContainsFunc(holds(day), func(i people.HandoverItem) bool { return i.Kind == "sheets" })
	}
	if !sheets(begins.AddDate(0, 0, -1)) || sheets(begins) {
		t.Fatalf("the open sheet on the last day of its year: %v, on the first of the next: %v", sheets(begins.AddDate(0, 0, -1)), sheets(begins))
	}
	s.exec(`UPDATE enrolments SET trial = true WHERE offering_id = $1::uuid`, past)
	if items := holds(last); len(items) != 2 {
		t.Fatalf("with a trial she holds %+v", items)
	}
	s.exec(`UPDATE enrolments SET trial = false WHERE offering_id = $1::uuid`, past)
	run := func(h people.Handover) error {
		return pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
			batch := notify.NewBatch(h.Actor.UserID, s.clk.Now())
			units, err := x.Units(bg, tx, h.From, h.LastDay)
			if err != nil {
				return err
			}
			for _, u := range units {
				if err := x.HandOver(bg, tx, s.clk.Now(), h, u, batch); err != nil {
					return err
				}
			}
			return batch.Close(bg, tx)
		})
	}
	for _, c := range []struct{ table, op, when string }{{"module_offering_teachers", "DELETE", ""}, {"module_offering_teachers", "INSERT", ""},
		{"module_offerings", "UPDATE", ""}, {"modules", "UPDATE", ""}, {"notifications", "INSERT", ""}, {"admin_audit_log", "INSERT", ""}, {"domain_events", "INSERT", ""}} {
		unplant := s.plant(c.table, c.op, c.when)
		if err := run(h); err == nil {
			t.Errorf("%s %s failing: no error", c.op, c.table)
		}
		unplant()
	}
	if err := run(h); err != nil {
		t.Fatal(err)
	}
	teachers := func(id string) string {
		return s.id(`SELECT coalesce(string_agg(CASE user_id WHEN $2::uuid THEN 'old' WHEN $3::uuid THEN 'new' ELSE 'third' END || CASE WHEN lead THEN '*' ELSE '' END, ' ' ORDER BY lead DESC), '')
			FROM module_offering_teachers WHERE offering_id = $1::uuid`, id, leaver, next)
	}
	for name, c := range map[string]struct{ id, want string }{"she led": {leads, "new* third"}, "she was the second": {seconds, "third* new"}, "both taught": {both, "new*"},
		"a draft": {draft, "new*"}, "an open sheet": {past, "new*"}, "an epoch that is over": {filled, "old*"}, "a cancelled one": {gone, "old*"}} {
		if got := teachers(c.id); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if n := s.count(`SELECT count(*) FROM modules WHERE owner_user_id = $1::uuid`, leaver); n != 0 {
		t.Errorf("%d modules left", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE user_id IN ($1::uuid, $2::uuid)`, leaver, next); n != 0 {
		t.Errorf("%d notices for the two", n)
	}
	// The second teacher and the lead of the other one is the same person: one entry per offering.
	if n := s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2`, third, offerings.KindOfferingChanged); n != 2 {
		t.Errorf("%d entries for the colleague", n)
	}
	circle := s.count(`SELECT count(DISTINCT user_id) FROM notifications WHERE kind = $1 AND user_id <> $2::uuid`, offerings.KindOfferingChanged, third)
	if circle == 0 || s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id <> $2::uuid`, offerings.KindOfferingChanged, third) != circle {
		t.Errorf("the circle of the enrolled student: %d people", circle)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND actor_user_id = $1::uuid`, karinID); n != 4 {
		t.Errorf("%d released offerings in the trail", n)
	}
	// Nothing is left; and without a planner (her account is gone) the successor's name stands for the reading.
	if items := holds(last); len(items) != 0 {
		t.Errorf("she still holds %+v", items)
	}
	if err := run(people.Handover{From: next, To: people.Taker{ID: third}, LastDay: last}); err != nil {
		t.Fatalf("without a planner: %v", err)
	}
	s.pool.Close()
	if _, err := x.Units(bg, s.pool, leaver, last); err == nil {
		t.Error("a closed pool")
	}
}
