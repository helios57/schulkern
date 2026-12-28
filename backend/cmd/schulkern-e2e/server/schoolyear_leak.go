//go:build e2e

package server

import (
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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
		if !readers.MatchString(m) {
			continue
		}
		for i, req := range v.requests(d) {
			got := answerTo(rpc, d, m, req)
			out[fmt.Sprintf("%s %s %d", name, m, i)] = got
			if strings.HasPrefix(got, "7 permission denied") {
				break
			}
		}
	}
	return out
}

// version is a number that only says that somebody saved the settings.
var version = regexp.MustCompile(`"version":\s*"\d+"`)

// answerTo is the whole answer of a call: every message of a stream (the phone list, the class list, the coaches, the plans, the diagnoses, the emergency
// list) up to its end.
func answerTo(rpc *testfx.RPC, d protoreflect.MethodDescriptor, method string, req proto.Message) string {
	var text string
	if d.IsStreamingServer() {
		for stream := rpc.Open(method, req); ; {
			r := rpc.Next(stream)
			if r.Done && (r.Code != 0 || r.Reset) {
				return fmt.Sprintf("%d %s after %s", r.Code, r.Message, text)
			}
			if r.Done {
				break
			}
			res := dynamicpb.NewMessage(d.Output())
			if err := proto.Unmarshal(r.Data, res); err != nil {
				return err.Error()
			}
			text += protojson.MarshalOptions{}.Format(res) + " "
		}
	} else {
		res := dynamicpb.NewMessage(d.Output())
		if code, msg := rpc.Unary(method, req, res); code != 0 {
			return fmt.Sprintf("%d %s", code, msg)
		}
		text = protojson.MarshalOptions{}.Format(res)
	}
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

// reader opens the socket of a signed-in person. Each time she asks she gets a new one: the server closes a socket that answers no ping for 40 seconds, and
// the client of the tests answers one only while it reads, never while the others are being asked.
type reader func() *testfx.RPC

func (h *harness) reader(p seed.Person) reader {
	h.t.Helper()
	cookies := h.fullSession(p)
	return func() *testfx.RPC {
		h.t.Helper()
		_, ticket := h.ticket(cookies)
		socket := h.upgrade(h.ready.URL, ticket)
		if socket.Status != http.StatusSwitchingProtocols {
			h.t.Fatalf("upgrade: %d", socket.Status)
		}
		h.sockets = append(h.sockets, socket)
		return testfx.NewRPC(h.t, socket)
	}
}

// leakTest is a school with everybody who reads something of it.
type leakTest struct {
	*harness
	karin reader
	// known fills the requests; year is the next one once it is planned.
	known ids
	year  string
}

func newLeakTest(t *testing.T) *leakTest {
	h := apiHarness(t, walkFeatures)
	h.exec(`UPDATE student_enrollments SET coach_user_id = (SELECT user_id FROM users WHERE email = $1) WHERE student_id IN (SELECT student_id FROM students WHERE last_name = 'Keller')`, seed.Lukas.Email)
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
	return &leakTest{harness: h, karin: h.reader(seed.Karin), known: known}
}

// people signs everybody in but the office and the school admin: the staff, who read what is planned, and the others.
func (l *leakTest) people() (staff, others map[string]reader) {
	staff, others = map[string]reader{}, map[string]reader{}
	for _, p := range seed.People() {
		switch {
		case p.Status != "ACTIVE" || p.Roles&authz.Office != 0:
		case p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0:
			staff[p.Persona] = l.reader(p)
		default:
			others[p.Persona] = l.reader(p)
		}
	}
	others["student"] = l.reader(osStudent(l.t))
	if len(staff) < 2 || len(others) < 6 {
		l.t.Fatalf("%d staff, %d others", len(staff), len(others))
	}
	return staff, others
}

// all asks everybody at the same time, each on a socket of her own: they only read, and what one reads changes no answer of another (each comparison sees
// the reads of the others in between anyway).
func (l *leakTest) all(people map[string]reader) map[string]string {
	out := map[string]string{}
	var mu sync.Mutex
	var asking sync.WaitGroup
	for _, m := range authz.RPCs() {
		methodDesc(l.t, m) // an unknown RPC ends the test here; in the goroutines below it, like a lost connection, only turns it red
	}
	for name, person := range people {
		rpc := person()
		asking.Go(func() {
			got := answers(l.t, name, rpc, l.known)
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(out, got)
		})
	}
	asking.Wait()
	return out
}

// plan creates the next year with its epochs, but nothing for the children yet: what staff plan is there.
func (l *leakTest) plan() {
	l.year = prepareYear(l.t, l.harness, l.karin())
	unary(l.t, l.karin(), "/schulkern.epochs.v1.CatalogService/SaveEpoch", &epochsv1.SaveEpochRequest{IdempotencyKey: uuid.New().String(), YearId: l.year, Dates: &epochsv1.EpochDates{
		FirstDay: &commonv1.LocalDate{Year: 2027, Month: 8, Day: 16}, LastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 8},
		EnrolmentFirstDay: &commonv1.LocalDate{Year: 2027, Month: 7, Day: 5}, EnrolmentLastDay: &commonv1.LocalDate{Year: 2027, Month: 7, Day: 9}, EnrolmentClosesAt: "18:00",
		ClosingFirstDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 4}, ClosingLastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 8}}}, &epochsv1.SaveEpochResponse{})
	unary(l.t, l.karin(), "/schulkern.epochs.v1.CatalogService/SetYearPlanningDate", &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: uuid.New().String(), YearId: l.year,
		Date: &commonv1.LocalDate{Year: 2027, Month: 1, Day: 11}}, &epochsv1.SetYearPlanningDateResponse{})
	l.quiesce()
}

// children prepares everything about the children: every group and every child to another class, grade, level and coach, other class teachers, and three who
// enter, with a guardian nobody knows, a mother of today and a teacher.
func (l *leakTest) children() {
	l.exec(`UPDATE year_class_moves m SET to_class_id = (SELECT class_id FROM classes c WHERE c.academic_year_id = $1::uuid AND c.class_id IS DISTINCT FROM m.to_class_id ORDER BY name LIMIT 1)`, l.year)
	l.exec(`UPDATE classes SET class_teacher_user_id = (SELECT user_id FROM users WHERE email = $2), name = name || ' neu' WHERE academic_year_id = $1::uuid`, l.year, seed.Lukas.Email)
	l.exec(`INSERT INTO year_student_choices (academic_year_id, student_id, grade, class_set, class_id, level_id, coach_set, coach_user_id, seen, set_at)
		SELECT $1::uuid, e.student_id, CASE WHEN e.grade > 5 THEN 5 ELSE 11 END, true, (SELECT class_id FROM classes WHERE academic_year_id = $1::uuid ORDER BY name DESC LIMIT 1),
		       (SELECT level_id FROM school_levels ORDER BY name LIMIT 1), true, (SELECT user_id FROM users WHERE email = $2), '', '2027-01-11T08:00:00Z'
		FROM student_enrollments e WHERE e.active_period @> '2027-07-02'::date`, l.year, seed.Lukas.Email)
	karin := l.karin() // one session opens six sockets at most
	for _, c := range [][2]string{{"Noa", "ruth.zimmerli@example.ch"}, {"Ilan", seed.Mirjam.Email}, {"Ava", seed.Lukas.Email}} {
		unary(l.t, karin, "/schulkern.core.v1.SchoolYearService/AddYearStudent", &corev1.AddYearStudentRequest{IdempotencyKey: uuid.New().String(), YearId: l.year, FirstName: c[0], LastName: "Zimmerli",
			BirthDate: &commonv1.LocalDate{Year: 2021, Month: 3, Day: 14}, Grade: 1, Locale: "de-CH", GuardianFirstName: "Ruth", GuardianLastName: "Zimmerli", GuardianEmail: c[1]}, &corev1.AddYearStudentResponse{})
	}
	l.quiesce()
}

// YearAnswers asks before and after a year is planned in one school.
func YearAnswers(t *testing.T) {
	h := newLeakTest(t)
	staff, others := h.people()
	one, known := func(sql string, args ...any) string { return h.text(sql, args...) }, h.known

	// The feed of a mother: the calendar of her family.
	var feed accountv1.CreateCalendarFeedResponse
	unary(t, others[seed.Mirjam.Persona](), calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_FAMILY}, &feed)
	calendar := func() string {
		res, err := http.Get(h.ready.URL + feed.GetPath())
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return fmt.Sprintf("%d %x %d", res.StatusCode, sha256.Sum256(b), len(b))
	}
	// Without a next year.
	h.quiesce()
	first, feedBefore := h.all(others), calendar()
	differ(t, "the same school asked twice", first, h.all(others))
	outside := func() string {
		return one(`SELECT (SELECT count(*) FROM notifications) || ' notices, ' || (SELECT count(*) FROM background_jobs WHERE kind LIKE '%email%') || ' emails'`)
	}
	told := outside()

	h.plan()
	planned := h.all(staff)
	h.children()

	differ(t, "with a preparation", first, h.all(others))
	differ(t, "teachers and care staff, with the children prepared", planned, h.all(staff))
	if got := calendar(); got != feedBefore {
		t.Errorf("the calendar of the family: %s, before %s", got, feedBefore)
	}
	if got := outside(); got != told {
		t.Errorf("%s, before %s", got, told)
	}

	// Every ID of the next year is an ID that does not exist: word for word the same refusal.
	next := ids{
		"year_id": {h.year}, "epoch_id": {one(`SELECT epoch_id::text FROM epochs WHERE academic_year_id = $1::uuid`, h.year)},
		"class_id": {one(`SELECT class_id::text FROM classes WHERE academic_year_id = $1::uuid ORDER BY name LIMIT 1`, h.year)}, "student_id": {one(`SELECT student_id::text FROM student_entries JOIN students USING (student_id) WHERE first_name = 'Ilan'`)},
	}
	asked := 0
	unknown := func(people map[string]reader, fields ...string) {
		for _, name := range slices.Sorted(maps.Keys(people)) {
			rpc := people[name]()
			for _, m := range authz.RPCs() {
				d := methodDesc(t, m)
				if !readers.MatchString(m) {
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
							return strings.ReplaceAll(answerTo(rpc, d, m, req), value, "ID")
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
	for _, id := range []string{h.year, next["epoch_id"][0], next["student_id"][0]} {
		if n := h.count(`SELECT count(*) FROM domain_events WHERE (entity_id::text = $1 OR position(convert_to($1, 'UTF8') IN payload) > 0) AND NOT scopes <@ '{office,teachers}'::text[]`, id); n != 0 {
			t.Errorf("%d live events name %s to others", n, id)
		}
	}

	// The dates of the year are given to the whole team, with a draft that is finished in the same step (UJ-07.S37): the families get the same answers still.
	// They sign in again: one session opens six sockets at most, and the comparisons above took most of them.
	families := map[string]reader{"student": h.reader(osStudent(t))}
	for _, p := range seed.People() {
		if _, ok := others[p.Persona]; ok && p.Roles&authz.StaffRoles == 0 {
			families[p.Persona] = h.reader(p)
		}
	}
	if len(families) < 2 {
		t.Fatalf("%d families", len(families))
	}
	quiet := func() string {
		return one(`SELECT count(*)::text FROM notifications n JOIN users u USING (user_id) WHERE u.roles & $1 = 0`, int32(authz.StaffRoles))
	}
	reach := func() int {
		return h.count(`SELECT count(*) FROM domain_events WHERE NOT scopes <@ (ARRAY['office', 'teachers'] || ARRAY(SELECT 'user:' || user_id FROM users WHERE roles & $1 <> 0))`, int32(authz.StaffRoles))
	}
	before, noticesBefore, eventsBefore := h.all(families), quiet(), reach()
	const datesService = "/schulkern.core.v1.SchoolDatesService/"
	date := &commonv1.LocalDate{Year: 2027, Month: 9, Day: 14}
	karin := h.karin()
	unary(t, karin, datesService+"SaveSchoolDate", &corev1.SaveSchoolDateRequest{IdempotencyKey: uuid.New().String(), YearId: h.year, Date: &corev1.SchoolDate{
		KindId: one(`SELECT kind_id::text FROM date_kinds WHERE name = 'Elternabend'`), Title: "Elternabend im Herbst", FirstDay: date, LastDay: date, Draft: true}}, &corev1.SaveSchoolDateResponse{})
	// A holiday of a calendar file is a draft too: finished, it changes the calendar of the settings.
	file := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:h\r\nSUMMARY:Sportferien\r\nDTSTART;VALUE=DATE:20280214\r\nDTEND;VALUE=DATE:20280226\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	var read corev1.PreviewHolidayFileResponse
	unary(t, karin, datesService+"PreviewHolidayFile", &corev1.PreviewHolidayFileRequest{YearId: h.year, File: file}, &read)
	take := &corev1.ImportHolidayFileRequest{IdempotencyKey: uuid.New().String(), YearId: h.year, File: file}
	for _, e := range read.Entries {
		take.Choices = append(take.Choices, &corev1.HolidayFileChoice{Key: e.Key, State: e.State, RowVersion: e.RowVersion})
	}
	unary(t, karin, datesService+"ImportHolidayFile", take, &corev1.ImportHolidayFileResponse{})
	var given corev1.SaveYearPartResponse
	unary(t, karin, "/schulkern.core.v1.YearPartService/SaveYearPart", &corev1.SaveYearPartRequest{IdempotencyKey: uuid.New().String(), YearId: h.year, Part: corev1.YearPart_YEAR_PART_DATES,
		Audience: corev1.YearPartAudience_YEAR_PART_AUDIENCE_TEAM, FinishDrafts: true}, &given)
	if given.GetFinished() != 2 {
		t.Errorf("%d drafts finished", given.GetFinished())
	}
	// So are the coaches and the classes with their children, and a coach changes afterwards (UJ-07.S41 to S43).
	for _, part := range []corev1.YearPart{corev1.YearPart_YEAR_PART_COACHES, corev1.YearPart_YEAR_PART_CLASSES} {
		unary(t, karin, "/schulkern.core.v1.YearPartService/SaveYearPart", &corev1.SaveYearPartRequest{IdempotencyKey: uuid.New().String(), YearId: h.year, Part: part,
			Audience: corev1.YearPartAudience_YEAR_PART_AUDIENCE_TEAM}, &corev1.SaveYearPartResponse{})
	}
	var children corev1.ListYearStudentsResponse
	unary(t, karin, "/schulkern.core.v1.SchoolYearService/ListYearStudents", &corev1.ListYearStudentsRequest{StudentId: next["student_id"][0]}, &children)
	choice, other := &corev1.YearChoice{}, one(`SELECT user_id::text FROM users WHERE email = 'petra.lang@example.ch'`)
	if c := children.Students[0].Choice; c != nil {
		choice = c
	}
	choice.CoachUserId = &other
	unary(t, karin, "/schulkern.core.v1.SchoolYearService/SaveYearStudents", &corev1.SaveYearStudentsRequest{IdempotencyKey: uuid.New().String(), YearId: h.year,
		Students: []*corev1.YearStudentSave{{StudentId: next["student_id"][0], Version: children.Students[0].Version, Choice: choice}}}, &corev1.SaveYearStudentsResponse{})
	h.quiesce()
	differ(t, "with the dates, the coaches and the classes given to the team", before, h.all(families))
	if got := calendar(); got != feedBefore {
		t.Errorf("the calendar of the family with the dates given to the team: %s, before %s", got, feedBefore)
	}
	if got := quiet(); got != noticesBefore {
		t.Errorf("%s notices of the families, before %s", got, noticesBefore)
	}
	if got := reach(); got != eventsBefore {
		t.Errorf("%d live events reach a family, before %d", got, eventsBefore)
	}
	unknown(families, "year_id", "student_id")
	if n := h.count(`SELECT count(*) FROM domain_events e WHERE (entity_id::text = $1 OR position(convert_to($1, 'UTF8') IN payload) > 0) AND NOT scopes <@ (ARRAY['office', 'teachers']
		|| ARRAY(SELECT 'user:' || user_id FROM users WHERE roles & $2 <> 0))`, h.year, int32(authz.StaffRoles)); n != 0 {
		t.Errorf("%d live events name the year to a family", n)
	}
}

// eachID puts what as says in the place of every ID of an answer: the schools of the walks create their rows themselves. It reads every answer of them once,
// for which a regular expression takes as long as the calls.
func eachID(text string, as func(id string) string) string {
	var out strings.Builder
	from := 0
	for at := 0; at+36 <= len(text); {
		if n := idAt(text[at : at+36]); n < 36 {
			at++
			if c := text[at+n-1]; c != '-' && (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				at += n // no ID holds this character
			}
			continue
		}
		out.WriteString(text[from:at])
		out.WriteString(as(text[at : at+36]))
		at += 36
		from = at
	}
	if from == 0 {
		return text
	}
	return out.String() + text[from:]
}

// idAt is how many characters of s read as an ID, 36 when it is one.
func idAt(s string) int {
	for i := range len(s) {
		c := s[i]
		dash := i == 8 || i == 13 || i == 18 || i == 23
		if dash != (c == '-') || !dash && (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return i
		}
	}
	return len(s)
}

// serverKey is the push key each server makes for itself.
var serverKey = regexp.MustCompile(`"publicKey": *"[^"]*"`)

// YearAnswersAsDaysGoBy is UJ-07.E21 as the days go by: in the last epoch, in the enrolment window of the next year's first epoch, and on the first school day, when still nobody has
// released the year. Nobody reads anything of it. Three schools are compared, because the jobs of half a year run on the way: without a next year, with a
// planned one, and with all its children.
func YearAnswersAsDaysGoBy(t *testing.T) {
	// The three schools live side by side; each has its own server, database and clock.
	type answered struct{ staff, others map[string]string }
	scenes := []struct {
		name    string
		prepare []func(*leakTest)
		got     answered
	}{
		{name: "without a next year"},
		{name: "planned", prepare: []func(*leakTest){(*leakTest).plan}},
		{name: "with its children", prepare: []func(*leakTest){(*leakTest).plan, (*leakTest).children}},
	}
	t.Run("schools", func(t *testing.T) {
		for i := range scenes {
			sc := &scenes[i]
			t.Run(sc.name, func(t *testing.T) {
				t.Parallel()
				l := newLeakTest(t)
				for _, p := range sc.prepare {
					p(l)
				}
				sc.got = answered{staff: map[string]string{}, others: map[string]string{}}
				for _, day := range []time.Time{zurich(2027, 6, 21, 9), zurich(2027, 7, 6, 9), zurich(2027, 8, 16, 9)} {
					l.setClock(day)
					l.quiesce()
					staff, others := l.people() // everybody signs in again on each day
					for out, people := range map[*map[string]string]map[string]reader{&sc.got.staff: staff, &sc.got.others: others} {
						for k, v := range l.all(people) {
							i := strings.LastIndex(k, " ")
							(*out)[k[:i]+" "+day.Format("02.01.")+k[i+1:]] = serverKey.ReplaceAllString(eachID(v, func(string) string { return "ID" }), "")
						}
					}
				}
			})
		}
	})
	if t.Failed() {
		return
	}
	without, planned, prepared := scenes[0].got, scenes[1].got, scenes[2].got
	differ(t, "until the first day, with a preparation", without.others, prepared.others)
	differ(t, "until the first day, teachers and care staff", planned.staff, prepared.staff)
}
