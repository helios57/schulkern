//go:build e2e

package main

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The leak test of the enrolments that came with a copy (UJ-17.E223, REQ-CUST-ACAD-104): two schools that differ in nothing but them, and a mother, her
// daughter and a teacher who is their father call every RPC there is in both, in the same order: she and her daughter the reads and the commands, he the
// reads. Every answer is the same; also when the staff submitted the plan that holds nothing else, but for him, whom it waits for as her coach.

var uuids = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// quietAt is in the enrolment window of Epoch 3.
var quietAt = time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)

// endsHer are the commands that end what the walk needs, for everybody alike, and the live stream.
var endsHer = regexp.MustCompile(`/(EndAllSessions|EndSession|Subscribe)$`)

// byChance are the calls that answer with a key of the installation or a new secret, which no two schools share.
var byChance = regexp.MustCompile(`/(GetPush|SetPush|RenewPush|CreateApiKey)$`)

// feedPath is the address of a calendar in an answer: a new secret, whose calendar is compared in its place.
var feedPath = regexp.MustCompile(ical.Path + `[A-Za-z0-9_-]{43}\.ics`)

type quietSchool struct {
	*harness
	known ids
	names map[string]string
}

// newQuietSchool makes one: state is that of Nora's plan with the three copied enrolments, "" for the school without them.
func newQuietSchool(t *testing.T, state string) *quietSchool {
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
	if state != "" {
		// Nora alone: how many take part in an offering says no name, and her brother's place counts for her like anybody's.
		h.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, state, submitted_at, created_at, updated_at)
			SELECT st.student_id, e.epoch_id, 16, 18, $2, CASE WHEN $2 = 'SUBMITTED' THEN $1::timestamptz END, $1, $1 FROM students st, epochs e
			WHERE st.user_id IS NOT NULL AND st.last_name = 'Keller' AND e.number = 3`, quietAt, state)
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

// feed is what a phone gets at the address of a calendar.
func (q *quietSchool) feed(path string) string {
	q.t.Helper()
	res, err := http.Get(q.ready.URL + path)
	if err != nil {
		q.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		q.t.Fatalf("a calendar address: %d %v", res.StatusCode, err)
	}
	return string(body)
}

// said is an answer with the IDs numbered in the order in which they come, because what the two schools create has other IDs, and with the calendar in the
// place of its address.
func (q *quietSchool) said(text string) string {
	text = feedPath.ReplaceAllStringFunc(text, q.feed)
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
	without := newQuietSchool(t, "")
	want := without.everything(t)
	if len(want) < 500 || !slices.ContainsFunc(want, func(a string) bool {
		return strings.Contains(a, "PlanService/Enrol ") && strings.Contains(a, `"enrolment"`)
	}) {
		t.Fatalf("%d answers, or nobody picked an offering: the walk says nothing about the choices", len(want))
	}
	for _, state := range []string{"DRAFT", "SUBMITTED"} {
		with := newQuietSchool(t, state)
		three := with.known["offering_id"][:3]
		if n := with.text(`SELECT count(*)::text FROM enrolments WHERE quiet AND status = 'CONFIRMED'`); n != "3" {
			t.Fatalf("%s: %s enrolments came with the copy, want 3", state, n)
		}
		got := with.everything(t)
		if len(want) != len(got) {
			t.Fatalf("%s: %d answers without, %d with", state, len(want), len(got))
		}
		n := 0
		for i := range want {
			// As her coach the father hears that the staff submitted her plan: it waits for him.
			if want[i] == got[i] || state == "SUBMITTED" && strings.HasPrefix(want[i], "the coach ") {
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
			t.Errorf("%s: %.120s\n without … %.500s\n with    … %.500s", state, want[i], want[i][from:], got[i][from:])
		}
		if n > 10 {
			t.Errorf("%s: %d calls answer differently", state, n)
		}
		// For her coach who is not of the family they are there, by the same call: the walk left something out, and it is not lost.
		with.exec(`DELETE FROM student_guardians WHERE guardian_id = '00000000-0000-4000-8000-0000000000a1'`)
		with.exec(`UPDATE users SET roles = roles & ~1 WHERE email = $1`, seed.Lukas.Email)
		with.setClock(quietAt.Add(2 * time.Minute)) // a new sign-in needs a new code
		m := "/schulkern.epochs.v1.PlanService/GetPlan"
		d := methodDesc(t, m)
		req := dynamicpb.NewMessage(d.Input())
		req.Set(d.Input().Fields().ByName("student_id"), protoreflect.ValueOfString(with.text(`SELECT student_id::text FROM students WHERE user_id = (SELECT user_id FROM users WHERE email = $1)`, seed.Nora.Email)))
		req.Set(d.Input().Fields().ByName("epoch_id"), protoreflect.ValueOfString(with.text(`SELECT epoch_id::text FROM epochs WHERE number = 3`)))
		plan := answerTo(with.reader(seed.Lukas)(), d, m, req)
		for _, id := range three {
			if !strings.Contains(plan, id) {
				t.Errorf("%s: the coach does not read the copied offering %s: %.500s", state, id, plan)
			}
		}
	}
}

// The calendar on the phone of a family, whatever address it has: the mother's, her daughter's and the one the office made for her son, who has no account;
// and the file the office takes for him. Until the coach confirms the plan each is that of the school without the copy, from then on the modules are in it.
func TestQuiet_everyCalendarAddress(t *testing.T) {
	t.Parallel()
	calendars := func(state string) (q *quietSchool, read func() map[string]string) {
		t.Helper()
		q = newQuietSchool(t, state)
		leo := q.text(`SELECT student_id::text FROM students WHERE last_name = 'Keller' AND user_id IS NULL`)
		if state != "" {
			q.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, state, submitted_at, created_at, updated_at)
				SELECT $1::uuid, epoch_id, target_min_ws, target_max_ws, state, submitted_at, created_at, updated_at FROM epoch_plans WHERE plan_id IN (SELECT plan_id FROM enrolments WHERE quiet)`, leo)
			q.exec(`INSERT INTO enrolments (plan_id, offering_id, status, quiet, entered_by, created_at, updated_at)
				SELECT his.plan_id, en.offering_id, en.status, true, en.entered_by, en.created_at, en.updated_at FROM enrolments en JOIN epoch_plans hers USING (plan_id)
				JOIN epoch_plans his ON his.epoch_id = hers.epoch_id AND his.student_id = $1::uuid WHERE en.quiet`, leo)
		}
		office := q.rpcAs(seed.Karin)
		call := func(rpc interface {
			Unary(string, proto.Message, proto.Message) (int, string)
		}, method string, req, res proto.Message) {
			t.Helper()
			if code, msg := rpc.Unary(method, req, res); code != 0 {
				t.Fatalf("%s: %d %s", method, code, msg)
			}
		}
		const own, his = "/schulkern.account.v1.CalendarService/CreateCalendarFeed", "/schulkern.core.v1.OfficeCalendarService/"
		var hers, daughters accountv1.CreateCalendarFeedResponse
		var sons corev1.CreatePersonCalendarFeedResponse
		call(q.rpcAs(seed.Mirjam), own, &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY}, &hers)
		call(q.rpcAs(seed.Nora), own, &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT}, &daughters)
		const pupils = corev1.CalendarGroup_CALENDAR_GROUP_STUDENTS
		call(office, his+"CreatePersonCalendarFeed", &corev1.CreatePersonCalendarFeedRequest{Group: pupils, PersonId: leo}, &sons)
		return q, func() map[string]string {
			t.Helper()
			var file corev1.ExportPersonCalendarResponse
			call(office, his+"ExportPersonCalendar", &corev1.ExportPersonCalendarRequest{Group: pupils, PersonId: leo}, &file)
			return map[string]string{"the mother": q.said(hers.Path), "her daughter": q.said(daughters.Path), "her son without an account": q.said(sons.Path), "the file of the office": q.said(string(file.Data))}
		}
	}
	_, read := calendars("")
	want := read()
	with, read := calendars("SUBMITTED")
	titles := strings.Split(with.text(`SELECT string_agg(DISTINCT m.title, '|') FROM enrolments en JOIN module_offerings o USING (offering_id) JOIN modules m USING (module_id) WHERE en.quiet`), "|")
	for who, got := range read() {
		if got != want[who] {
			t.Errorf("%s: the calendar speaks of what came with the copy\n without … %.600s\n with    … %.600s", who, want[who], got)
		}
	}
	coach := with.rpcAs(seed.Lukas)
	for _, st := range with.known["student_id"] {
		var res epochsv1.ConfirmPlanResponse
		if code, msg := coach.Unary("/schulkern.epochs.v1.CoachService/ConfirmPlan", &epochsv1.ConfirmPlanRequest{IdempotencyKey: uuid.New().String(), StudentId: st,
			EpochId: with.known["epoch_id"][1], OverrideReason: "besprochen"}, &res); code != 0 {
			t.Fatalf("confirming: %d %s", code, msg)
		}
	}
	for who, got := range read() {
		for _, title := range titles {
			if !strings.Contains(got, title) {
				t.Errorf("%s: %s is missing after the plan was confirmed", who, title)
			}
		}
	}
}
