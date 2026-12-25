//go:build e2e

package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The leak test of the next school year (UJ-07.E21, REQ-CUST-GOV-062): whoever may not read the preparation gets the same answer to every
// call as without one. It walks the authorization matrix, so a new RPC is covered the day it is added.

// readers are the calls that change nothing (the list of the client, core/rpc/call-queue.ts).
var readers = regexp.MustCompile(`/(Get|List|Search|Find|Count|Export|DryRun|Quote|Preview|CheckYearReportSentences|WhoAmI)`)

// told are the answers that may differ, each with its reason.
var told = map[string]string{
	"UP-10 /schulkern.core.v1.GovernanceService/ListAuditEntries":        "the DPO reads the audit trail, and creating a school year stands in it",
	"UP-10 /schulkern.health.v1.HealthAccessLogService/ListHealthAccess": "every read of health data is an entry, also those of this test",
}

// ids are what the requests are filled with: by the name of a field, and for a bare "id" all of them.
type ids map[string][]string

// requests fills a request of every method in several ways: each ID in turn, a day of this school year and one of the next.
func (v ids) requests(d protoreflect.MethodDescriptor) []*dynamicpb.Message {
	var out []*dynamicpb.Message
	seen := map[string]bool{}
	add := func(m *dynamicpb.Message) {
		b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if !seen[string(b)] {
			seen[string(b)] = true
			out = append(out, m)
		}
	}
	add(dynamicpb.NewMessage(d.Input()))
	turns := 1
	for i := range d.Input().Fields().Len() {
		turns = max(turns, len(v.values(d.Input().Fields().Get(i))))
	}
	for _, day := range []*commonv1.LocalDate{{Year: 2027, Month: 1, Day: 11}, {Year: 2027, Month: 8, Day: 23}} {
		for turn := range turns {
			m := dynamicpb.NewMessage(d.Input())
			v.fill(m, turn, day, 0)
			add(m)
		}
	}
	return out
}

// values are the IDs a field takes, nil for a field that holds none.
func (v ids) values(f protoreflect.FieldDescriptor) []string {
	if f.Kind() != protoreflect.StringKind {
		return nil
	}
	name := strings.TrimSuffix(string(f.Name()), "s")
	if name == "id" {
		var all []string
		for _, k := range slices.Sorted(maps.Keys(v)) {
			all = append(all, v[k]...)
		}
		return all
	}
	if name == "academic_year_id" {
		name = "year_id"
	}
	return v[name]
}

func (v ids) fill(m protoreflect.Message, turn int, day *commonv1.LocalDate, depth int) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		var value protoreflect.Value
		switch f.Kind() {
		case protoreflect.StringKind:
			switch list := v.values(f); {
			case len(list) > 0:
				value = protoreflect.ValueOfString(list[turn%len(list)])
			case f.Name() == "query" || f.Name() == "search":
				value = protoreflect.ValueOfString("Zimmerli")
			default:
				continue
			}
		case protoreflect.EnumKind:
			if f.Enum().Values().Len() < 2 {
				continue
			}
			value = protoreflect.ValueOfEnum(f.Enum().Values().Get(1 + turn%(f.Enum().Values().Len()-1)).Number())
		case protoreflect.MessageKind:
			if f.IsMap() || depth > 2 || f.ContainingOneof() != nil && !f.HasOptionalKeyword() && f.ContainingOneof().Fields().Get(0) != f {
				continue
			}
			var inner protoreflect.Message
			if f.IsList() {
				inner = m.NewField(f).List().NewElement().Message()
			} else {
				inner = m.NewField(f).Message()
			}
			if f.Message().FullName() == "schulkern.common.v1.LocalDate" {
				for j, n := range []int32{day.Year, day.Month, day.Day} {
					inner.Set(inner.Descriptor().Fields().Get(j), protoreflect.ValueOfInt32(n))
				}
			} else {
				v.fill(inner, turn, day, depth+1)
			}
			value = protoreflect.ValueOfMessage(inner)
		default:
			continue
		}
		if f.IsList() {
			list := m.Mutable(f).List()
			list.Append(value)
		} else {
			m.Set(f, value)
		}
	}
}

// answers asks every reading call as one person and returns the answers by person, method and request; what she may not call at all is asked once.
func answers(t *testing.T, name string, rpc *testfx.RPC, v ids) map[string]string {
	t.Helper()
	out := map[string]string{}
	methods := authz.RPCs()
	slices.Sort(methods)
	for _, m := range methods {
		d := methodDesc(t, m)
		if !readers.MatchString(m) || d.IsStreamingServer() || d.IsStreamingClient() {
			continue
		}
		for i, req := range v.requests(d) {
			got := answerTo(rpc, d, m, req)
			out[fmt.Sprintf("%s %s %d", name, m, i)] = got
			if got == "7 permission denied" {
				break
			}
		}
	}
	return out
}

// version is a number that only says that somebody saved the settings.
var version = regexp.MustCompile(`"version":\s*"\d+"`)

func answerTo(rpc *testfx.RPC, d protoreflect.MethodDescriptor, method string, req proto.Message) string {
	res := dynamicpb.NewMessage(d.Output())
	code, msg := rpc.Unary(method, req, res)
	if code != 0 {
		return fmt.Sprintf("%d %s", code, msg)
	}
	text := protojson.MarshalOptions{}.Format(res)
	text = strings.ReplaceAll(text, `":  `, `": `) // protojson spaces its output by chance, so nobody relies on it
	if strings.HasSuffix(method, "/GetSchoolSettings") {
		text = version.ReplaceAllString(text, `"version": "0"`)
	}
	return strings.Join(strings.Fields(text), " ")
}

// differ names the first calls that answer differently.
func differ(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	if len(before) < 100 || len(before) != len(after) {
		t.Errorf("%s: %d answers before, %d after", what, len(before), len(after))
	}
	n := 0
	for _, k := range slices.Sorted(maps.Keys(before)) {
		call := k[:strings.LastIndex(k, " ")]
		if before[k] == after[k] || told[call] != "" {
			continue
		}
		if n++; n <= 10 {
			a, b := before[k], after[k]
			i := 0
			for i < len(a) && i < len(b) && a[i] == b[i] {
				i++
			}
			from := max(0, i-120)
			t.Errorf("%s: %s\n before … %.400s\n after  … %.400s", what, k, a[from:], b[from:])
		}
	}
	if n > 10 {
		t.Errorf("%s: %d calls answer differently", what, n)
	}
}

// @UJ-07.E21
func TestSchoolYear_aPreparationIsNoAnswerToAnybodyElse(t *testing.T) {
	h := apiHarness(t, walkFeatures)
	h.exec(`UPDATE student_enrollments SET coach_user_id = (SELECT user_id FROM users WHERE email = $1) WHERE student_id IN (SELECT student_id FROM students WHERE last_name = 'Keller')`, seed.Lukas.Email)
	karin := h.rpcAs(seed.Karin)
	staff, others := map[string]*testfx.RPC{}, map[string]*testfx.RPC{}
	for _, p := range seed.People() {
		switch {
		case p.Status != "ACTIVE" || p.Roles&authz.Office != 0:
		case p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0:
			staff[p.Persona] = h.rpcAs(p)
		default:
			others[p.Persona] = h.rpcAs(p)
		}
	}
	others["student"] = h.rpcAs(osStudent(t))
	if len(staff) < 2 || len(others) < 6 {
		t.Fatalf("%d staff, %d others", len(staff), len(others))
	}
	one := func(sql string, args ...any) string { return h.text(sql, args...) }
	known := ids{
		"student_id":  strings.Split(one(`SELECT string_agg(student_id::text, ',' ORDER BY first_name) FROM students WHERE first_name IN ('Leo', 'Emma', 'Dario', 'Norah')`), ","),
		"class_id":    {one(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse'`)},
		"epoch_id":    strings.Split(one(`SELECT string_agg(epoch_id::text, ',' ORDER BY number) FROM epochs WHERE number IN (3, 5)`), ","),
		"module_id":   {one(`SELECT module_id::text FROM modules ORDER BY title LIMIT 1`)},
		"guardian_id": {one(`SELECT g.guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = $1`, seed.Mirjam.Email)},
		"user_id":     {h.userID(seed.Lukas)},
		"year_id":     {one(`SELECT academic_year_id::text FROM academic_years`)},
		"grid_id":     {one(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)},
		"level_id":    {one(`SELECT level_id::text FROM school_levels ORDER BY name LIMIT 1`)},
		"site_id":     {one(`SELECT coalesce((SELECT site_id::text FROM sites ORDER BY name LIMIT 1), '')`)},
	}
	known["coach_user_id"], known["teacher_id"], known["person_id"] = known["user_id"], known["user_id"], known["student_id"][:1]

	// The feed of a mother: the calendar of her family.
	var feed accountv1.CreateCalendarFeedResponse
	unary(t, others[seed.Mirjam.Persona], calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY}, &feed)
	calendar := func() string {
		res, err := http.Get(h.ready.URL + feed.GetPath())
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return fmt.Sprintf("%d %x %d", res.StatusCode, sha256.Sum256(b), len(b))
	}
	all := func(people map[string]*testfx.RPC) map[string]string {
		out := map[string]string{}
		for _, name := range slices.Sorted(maps.Keys(people)) {
			maps.Copy(out, answers(t, name, people[name], known))
		}
		return out
	}

	// Without a next year.
	h.quiesce()
	first, feedBefore := all(others), calendar()
	differ(t, "the same school asked twice", first, all(others))
	outside := func() string {
		return one(`SELECT (SELECT count(*) FROM notifications) || ' notices, ' || (SELECT count(*) FROM background_jobs WHERE kind LIKE '%email%') || ' emails'`)
	}
	told := outside()

	// The next year with its epochs, but nothing for the children yet: what staff plan is there.
	var current corev1.GetSchoolSettingsResponse
	unary(t, karin, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &current)
	unary(t, karin, "/schulkern.core.v1.SettingsService/SaveSchoolSettings", &corev1.SaveSchoolSettingsRequest{
		IdempotencyKey: uuid.New().String(), ExpectedVersion: current.GetSettings().GetVersion(),
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: &corev1.SchoolCalendar{
			FirstDay: &commonv1.LocalDate{Year: 2027, Month: 8, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2028, Month: 7, Day: 7},
			Holidays: []*corev1.Holiday{{Name: "Herbstferien", FirstDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 11}, LastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 22}}}}},
	}, &corev1.SaveSchoolSettingsResponse{})
	year := one(`SELECT academic_year_id::text FROM academic_years WHERE NOT year_released(academic_year_id)`)
	unary(t, karin, "/schulkern.epochs.v1.CatalogService/SaveEpoch", &epochsv1.SaveEpochRequest{IdempotencyKey: uuid.New().String(), YearId: year, Dates: &epochsv1.EpochDates{
		FirstDay: &commonv1.LocalDate{Year: 2027, Month: 8, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 8},
		EnrolmentFirstDay: &commonv1.LocalDate{Year: 2027, Month: 7, Day: 5}, EnrolmentLastDay: &commonv1.LocalDate{Year: 2027, Month: 7, Day: 9}, EnrolmentClosesAt: "18:00",
		ClosingFirstDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 4}, ClosingLastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 8}}}, &epochsv1.SaveEpochResponse{})
	unary(t, karin, "/schulkern.epochs.v1.CatalogService/SetYearPlanningDate", &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: uuid.New().String(), YearId: year,
		Date: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 11}}, &epochsv1.SetYearPlanningDateResponse{})
	h.quiesce()
	planned := all(staff)

	// Everything about the children: every group and every child to another class, grade, level and coach, other class teachers, and Noa, who enters, with
	// her mother's account; a mother of today is linked to her too.
	h.exec(`UPDATE year_class_moves m SET to_class_id = (SELECT class_id FROM classes c WHERE c.academic_year_id = $1::uuid AND c.class_id IS DISTINCT FROM m.to_class_id ORDER BY name LIMIT 1)`, year)
	h.exec(`UPDATE classes SET class_teacher_user_id = (SELECT user_id FROM users WHERE email = $2), name = name || ' neu' WHERE academic_year_id = $1::uuid`, year, seed.Lukas.Email)
	h.exec(`INSERT INTO year_student_choices (academic_year_id, student_id, grade, class_set, class_id, level_id, coach_set, coach_user_id, seen, set_at)
		SELECT $1::uuid, e.student_id, CASE WHEN e.grade > 5 THEN 5 ELSE 11 END, true, (SELECT class_id FROM classes WHERE academic_year_id = $1::uuid ORDER BY name DESC LIMIT 1),
		       (SELECT level_id FROM school_levels ORDER BY name LIMIT 1), true, (SELECT user_id FROM users WHERE email = $2), '', '2027-01-11T08:00:00Z'
		FROM student_enrollments e WHERE e.active_period @> '2027-07-02'::date`, year, seed.Lukas.Email)
	h.exec(`WITH u AS (INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at) VALUES ('ruth.zimmerli@example.ch', 'Ruth', 'Zimmerli', $1, 'NOT_INVITED', 'de-CH', '2027-01-11T08:00:00Z', '2027-01-11T08:00:00Z') RETURNING user_id),
		g AS (INSERT INTO guardians (user_id, created_at, updated_at) SELECT user_id, '2027-01-11T08:00:00Z', '2027-01-11T08:00:00Z' FROM u RETURNING guardian_id),
		s AS (INSERT INTO students (first_name, last_name, birth_date, preferred_locale, created_at, updated_at) VALUES ('Noa', 'Zimmerli', '2021-03-14', 'de-CH', '2027-01-11T08:00:00Z', '2027-01-11T08:00:00Z') RETURNING student_id),
		l AS (INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
			SELECT student_id, guardian_id, true, true, true, true, true, false, '[2027-08-16,)'::daterange FROM s, g
			UNION ALL SELECT student_id, guardian_id, true, true, true, true, true, false, '[2027-08-16,)' FROM s, guardians JOIN users USING (user_id) WHERE email = $2)
		INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) SELECT student_id, '2027-08-16', 1, 'OFFICE', '2027-01-11T08:00:00Z' FROM s`, int32(authz.RoleGuardian), seed.Mirjam.Email)
	h.quiesce()

	differ(t, "with a preparation", first, all(others))
	differ(t, "teachers and care staff, with the children prepared", planned, all(staff))
	if got := calendar(); got != feedBefore {
		t.Errorf("the calendar of the family: %s, before %s", got, feedBefore)
	}
	if got := outside(); got != told {
		t.Errorf("%s, before %s", got, told)
	}

	// Every ID of the next year is an ID that does not exist: word for word the same refusal.
	next := ids{
		"year_id": {year}, "epoch_id": {one(`SELECT epoch_id::text FROM epochs WHERE academic_year_id = $1::uuid`, year)},
		"class_id": {one(`SELECT class_id::text FROM classes WHERE academic_year_id = $1::uuid ORDER BY name LIMIT 1`, year)}, "student_id": {one(`SELECT student_id::text FROM student_entries`)},
	}
	asked := 0
	unknown := func(people map[string]*testfx.RPC, fields ...string) {
		for _, name := range slices.Sorted(maps.Keys(people)) {
			for _, m := range authz.RPCs() {
				d := methodDesc(t, m)
				if !readers.MatchString(m) || d.IsStreamingServer() || d.IsStreamingClient() {
					continue
				}
				for _, field := range fields {
					for i := range d.Input().Fields().Len() {
						f := d.Input().Fields().Get(i)
						if f.Kind() != protoreflect.StringKind || len(ids{field: next[field]}.values(f)) == 0 {
							continue
						}
						id, none := next[field][0], uuid.New().String()
						ask2 := func(value string) string {
							req := dynamicpb.NewMessage(d.Input())
							known.fill(req, 0, &commonv1.LocalDate{Year: 2027, Month: 1, Day: 11}, 0)
							if f.IsList() {
								req.Mutable(f).List().Set(0, protoreflect.ValueOfString(value))
							} else {
								req.Set(f, protoreflect.ValueOfString(value))
							}
							return strings.ReplaceAll(answerTo(people[name], d, m, req), value, "ID")
						}
						asked++
						if got, want := ask2(id), ask2(none); got != want {
							t.Errorf("%s %s with the %s of the next year: %.300s, an unknown one: %.300s", name, m, field, got, want)
						}
					}
				}
			}
		}
	}
	unknown(others, "year_id", "epoch_id", "class_id", "student_id")
	unknown(staff, "class_id", "student_id")
	if asked < 200 {
		t.Errorf("only %d calls with an ID of the next year", asked)
	}
	// The live events that name the year reach staff alone.
	for _, id := range []string{year, next["epoch_id"][0], next["student_id"][0]} {
		if n := h.count(`SELECT count(*) FROM domain_events WHERE (entity_id::text = $1 OR position(convert_to($1, 'UTF8') IN payload) > 0) AND NOT scopes <@ '{office,teachers}'::text[]`, id); n != 0 {
			t.Errorf("%d live events name %s to others", n, id)
		}
	}
}
