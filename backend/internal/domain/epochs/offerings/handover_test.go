package offerings_test

import (
	"context"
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
// once, the two themselves of nothing; an epoch that is over and a cancelled offering stay as they were.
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
	leads, seconds, both, draft, past, gone := add(leaver, third, 2, true), add(third, leaver, 2, true), add(leaver, next, 2, true),
		add(leaver, "", 3, false), add(leaver, "", 1, true), add(leaver, "", 2, false)
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, gone)
	student := s.students(1)[0]
	s.enrol(student, epoch(2), leads, "CONFIRMED")
	s.exec(`DELETE FROM notifications`)
	// The day after the last day of the first epoch: that one is over.
	after, err := time.Parse(time.DateOnly, s.id(`SELECT upper(active_period)::text FROM epochs WHERE number = 1`))
	if err != nil {
		t.Fatal(err)
	}
	h := people.Handover{From: leaver, FromName: "Alt", To: next, ToName: "Neu", ToTeaches: true, After: after, Actor: people.Actor{UserID: karinID, Roles: authz.RoleSchoolAdmin}}
	var x offerings.Handover
	items, err := x.Holds(bg, s.pool, leaver, after)
	modules := s.count(`SELECT count(*) FROM modules WHERE owner_user_id = $1::uuid`, leaver)
	if err != nil || len(items) != 2 || items[0].Kind != "offerings" || items[0].Count != 4 || items[1].Count != modules {
		t.Fatalf("she holds %+v, %v; %d modules", items, err, modules)
	}
	run := func(h people.Handover) error {
		return pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
			batch := notify.NewBatch(h.Actor.UserID, s.clk.Now())
			if err := x.HandOver(bg, tx, s.clk.Now(), h, batch); err != nil {
				return err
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
		"a draft": {draft, "new*"}, "an epoch that is over": {past, "old*"}, "a cancelled one": {gone, "old*"}} {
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
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND actor_user_id = $1::uuid`, karinID); n != 3 {
		t.Errorf("%d released offerings in the trail", n)
	}
	// Nothing is left; and without a planner (her account is gone) the successor's name stands for the reading.
	if items, err := x.Holds(bg, s.pool, leaver, after); err != nil || len(items) != 0 {
		t.Errorf("she still holds %+v, %v", items, err)
	}
	if err := run(people.Handover{From: next, To: third, After: after}); err != nil {
		t.Fatalf("without a planner: %v", err)
	}
	s.pool.Close()
	if _, err := x.Holds(bg, s.pool, leaver, after); err == nil {
		t.Error("a closed pool")
	}
}
