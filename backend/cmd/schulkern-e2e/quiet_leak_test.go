//go:build e2e

package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The leak test of the enrolments that came with a copy (UJ-17.E223, REQ-CUST-ACAD-104): two schools that differ in nothing but them, and a mother, her
// daughter and a teacher who is their father call every RPC there is in both, the reads and the commands, in the same order. Every answer is the same.

var uuids = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// quietAt is in the enrolment window of Epoch 3.
var quietAt = time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)

// endsHer are the commands that end what the walk needs, for everybody alike, and the live stream.
var endsHer = regexp.MustCompile(`/(EndAllSessions|EndSession|Subscribe)$`)

// byChance are the calls that answer with a key of the installation or a new secret, which no two schools share.
var byChance = regexp.MustCompile(`/(GetPush|SetPush|RenewPush|CreateApiKey|CreateCalendarFeed)$`)

type quietSchool struct {
	*harness
	known ids
	names map[string]string
}

func newQuietSchool(t *testing.T, copied bool) *quietSchool {
	t.Helper()
	h := apiHarness(t, walkFeatures)
	h.setClock(quietAt)
	q := &quietSchool{harness: h, names: map[string]string{}}
	list := func(sql string, args ...any) []string { return strings.Split(h.text(sql, args...), ",") }
	keller := `SELECT string_agg(student_id::text, ',' ORDER BY first_name) FROM students WHERE last_name = 'Keller'`
	// Epoch 3 offers six modules: the first three come with the copy, 4 and 5 stand at the time of 1 and 2, 6 at a time of its own with a limit.
	h.exec(`DELETE FROM module_offerings WHERE epoch_id = (SELECT epoch_id FROM epochs WHERE number = 3)`)
	h.exec(`WITH m AS (SELECT module_id, owner_user_id, row_number() OVER (ORDER BY title) AS n FROM modules WHERE kind = 'GUIDED' AND archived_at IS NULL AND owner_user_id IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM module_rules r WHERE r.module_id = modules.module_id) ORDER BY title LIMIT 6),
		     o AS (INSERT INTO module_offerings (offering_id, module_id, epoch_id, grid_id, weekday, first_window, last_window, max_participants, status, released_at, created_at, updated_at)
			SELECT ('00000000-0000-4000-8000-00000000000' || n)::uuid, m.module_id, e.epoch_id, g.time_grid_id, 1 + (n - 1) % 3, CASE WHEN n = 6 THEN 2 ELSE 1 END, CASE WHEN n = 6 THEN 2 ELSE 1 END,
			       CASE WHEN n = 6 THEN 2 END, 'RELEASED', $1, $1, $1 FROM m, epochs e, time_grids g WHERE e.number = 3 AND g.is_default RETURNING offering_id, module_id)
		INSERT INTO module_offering_teachers (offering_id, user_id, lead) SELECT o.offering_id, m.owner_user_id, true FROM o JOIN m USING (module_id)`, quietAt)
	// Their coach is their father too: what he reads, in whatever view, is what a father reads about his own children.
	h.exec(`UPDATE users SET roles = roles | 1 WHERE email = $1`, seed.Lukas.Email)
	h.exec(`WITH g AS (INSERT INTO guardians (guardian_id, user_id, created_at, updated_at) SELECT '00000000-0000-4000-8000-0000000000a1'::uuid, user_id, $2, $2 FROM users WHERE email = $1 RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT st.student_id, g.guardian_id, true, true, false, true, true, false, '[2026-08-01,)' FROM g, students st WHERE st.last_name = 'Keller'`, seed.Lukas.Email, quietAt)
	h.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, seed.Nora.Email)
	// Every plan of a Keller child in Epoch 3 is as if nobody had begun it.
	h.exec(`DELETE FROM epoch_plans WHERE epoch_id = (SELECT epoch_id FROM epochs WHERE number = 3) AND student_id IN (SELECT student_id FROM students WHERE last_name = 'Keller')`)
	if copied {
		// Nora alone: how many take part in an offering says no name, and her brother's place counts for her like anybody's.
		h.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
			SELECT st.student_id, e.epoch_id, 16, 18, $1, $1 FROM students st, epochs e WHERE st.user_id IS NOT NULL AND st.last_name = 'Keller' AND e.number = 3`, quietAt)
		h.exec(`INSERT INTO enrolments (plan_id, offering_id, status, quiet, entered_by, created_at, updated_at)
			SELECT pl.plan_id, o.offering_id, 'CONFIRMED', true, (SELECT user_id FROM users WHERE email = $1), $2, $2 FROM epoch_plans pl JOIN epochs e USING (epoch_id) JOIN students st USING (student_id)
			JOIN LATERAL (SELECT offering_id FROM module_offerings o WHERE o.epoch_id = e.epoch_id AND o.status = 'RELEASED' ORDER BY offering_id LIMIT 3) o ON true
			WHERE st.user_id IS NOT NULL AND st.last_name = 'Keller' AND e.number = 3`, seed.Karin.Email, quietAt)
	}
	q.known = ids{
		"student_id":  list(keller),
		"epoch_id":    list(`SELECT string_agg(epoch_id::text, ',' ORDER BY number) FROM epochs WHERE number IN (2, 3)`),
		"offering_id": list(`SELECT string_agg(offering_id::text, ',' ORDER BY offering_id) FROM (SELECT offering_id FROM module_offerings WHERE epoch_id = (SELECT epoch_id FROM epochs WHERE number = 3) AND status = 'RELEASED' ORDER BY offering_id LIMIT 6) o`),
		"module_id":   list(`SELECT string_agg(DISTINCT module_id::text, ',') FROM module_offerings WHERE epoch_id = (SELECT epoch_id FROM epochs WHERE number = 3) AND status = 'RELEASED'`),
		"class_id":    list(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse'`),
		"year_id":     list(`SELECT academic_year_id::text FROM academic_years`),
		"grid_id":     list(`SELECT time_grid_id::text FROM time_grids WHERE is_default`),
		"level_id":    list(`SELECT level_id::text FROM school_levels ORDER BY name LIMIT 1`),
		"user_id":     {h.userID(seed.Lukas)},
	}
	if len(q.known["offering_id"]) != 6 || len(q.known["student_id"]) != 2 {
		t.Fatalf("the school has %d offerings and %d children", len(q.known["offering_id"]), len(q.known["student_id"]))
	}
	return q
}

// said is an answer with the IDs numbered in the order in which they come: what the two schools create has other IDs.
func (q *quietSchool) said(text string) string {
	return uuids.ReplaceAllStringFunc(text, func(id string) string {
		if q.names[id] == "" {
			q.names[id] = fmt.Sprintf("#%d", len(q.names))
		}
		return q.names[id]
	})
}

// walk asks one person's every call, the commands with keys of their own, and returns the answers in order.
func (q *quietSchool) walk(t *testing.T, name string, person reader, commands bool, out *[]string) {
	t.Helper()
	methods := authz.RPCs()
	slices.Sort(methods)
	rpc := person()
	n := 0
	for _, m := range methods {
		if endsHer.MatchString(m) || byChance.MatchString(m) || authz.Reads(m) == commands {
			continue
		}
		d := methodDesc(t, m)
		var key protoreflect.FieldDescriptor
		if commands {
			key = d.Input().Fields().ByName("idempotency_key")
		}
		for i, req := range q.known.requests(d) {
			if n++; n%200 == 0 {
				q.sockets[len(q.sockets)-1].Close() // one session opens six sockets at most
				rpc = person()
			}
			if view := d.Input().Fields().ByName("view"); commands && view != nil {
				req.Clear(view) // a view she does not have is refused before anything is read
			}
			if key != nil {
				req.Set(key, protoreflect.ValueOfString(fmt.Sprintf("%08x-0000-4000-8000-%012x", len(*out), i)))
			}
			got := q.said(answerTo(rpc, d, m, req))
			*out = append(*out, fmt.Sprintf("%s %s %d: %s", name, m, i, got))
			if strings.HasPrefix(got, "7 permission denied") {
				break
			}
		}
	}
}

// everything is the walk of the family: what she reads, what she does, and what she reads then.
func (q *quietSchool) everything(t *testing.T) []string {
	t.Helper()
	people := []struct {
		name string
		as   reader
	}{{"the mother", q.reader(seed.Mirjam)}, {"her daughter", q.reader(seed.Nora)}, {"the coach", q.reader(seed.Lukas)}}
	var out []string
	for _, commands := range []bool{false, true, false} {
		for _, p := range people {
			if commands && p.name == "the coach" {
				continue // as staff he works on everything
			}
			q.walk(t, p.name, p.as, commands, &out)
		}
	}
	return out
}

// @UJ-17.E223
func TestQuiet_theFamilyGetsTheSameAnswersToEveryCall(t *testing.T) {
	t.Parallel()
	without, with := newQuietSchool(t, false), newQuietSchool(t, true)
	want, got := without.everything(t), with.everything(t)
	if len(want) != len(got) || len(want) < 500 {
		t.Fatalf("%d answers without, %d with", len(want), len(got))
	}
	enrolled, n := 0, 0
	for i := range want {
		if strings.Contains(want[i], "PlanService/Enrol ") && strings.Contains(want[i], `"enrolment"`) {
			enrolled++
		}
		if want[i] == got[i] {
			continue
		}
		if n++; n > 10 {
			continue
		}
		at := 0
		for at < min(len(want[i]), len(got[i])) && want[i][at] == got[i][at] {
			at++
		}
		from := max(0, at-150)
		t.Errorf("%.120s\n without … %.500s\n with    … %.500s", want[i], want[i][from:], got[i][from:])
	}
	if n > 10 {
		t.Errorf("%d calls answer differently", n)
	}
	if enrolled == 0 {
		t.Error("nobody picked an offering: the walk says nothing about the choices")
	}
	// The other school really holds them, and no choice of the family removed one.
	if n := with.text(`SELECT count(*)::text FROM enrolments WHERE quiet AND status = 'CONFIRMED'`); n == "0" {
		t.Error("nothing came with a copy")
	}
}
