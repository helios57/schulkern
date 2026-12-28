//go:build e2e

package server

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The measurement of #563 (ci/speed.sh): every reading RPC at a school of about 550 children (speed_school_test.go), as the school admin, a teacher, a
// guardian and a student, or as the one member of the staff who may ask; then the night, and twenty people in the same minute of the morning. It is a
// benchmark, so no run of the tests carries it out, and it judges nothing: it writes tables.

// statement is a statement a call sent.
type statement struct {
	sql  string
	took time.Duration
}

// speedTrace collects the statements of the server: those of a person's call, or with all everything.
type speedTrace struct {
	mu   sync.Mutex
	all  bool
	seen []statement
}

type speedStart struct {
	sql string
	at  time.Time
}

type speedKey struct{}

func (s *speedTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, speedKey{}, speedStart{d.SQL, time.Now()})
}

func (s *speedTrace) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	b, ok := ctx.Value(speedKey{}).(speedStart)
	if !ok {
		return
	}
	_, person := session.PrincipalFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if person || s.all {
		s.seen = append(s.seen, statement{b.sql, time.Since(b.at)})
	}
}

func (s *speedTrace) take(all bool) []statement {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.seen
	s.seen, s.all = nil, all
	return out
}

// speedIDs are the records the calls ask for: SQL that finds an ID for a field, with $1 the child and $2 the teacher. Where a school has several, the one
// with the most to show. A field without a line asks for nothing that exists.
var speedIDs = map[string]string{
	"student_id":      `SELECT $1::text`,
	"guardian_id":     `SELECT guardian_id::text FROM student_guardians WHERE student_id = $1::uuid ORDER BY 1 LIMIT 1`,
	"user_id":         `SELECT $2::text`,
	"class_id":        `SELECT class_id::text FROM student_enrollments JOIN classes USING (class_id) JOIN academic_years y USING (academic_year_id) WHERE y.period @> date '2027-01-11' GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`,
	"epoch_id":        `SELECT epoch_id::text FROM module_offerings JOIN epochs USING (epoch_id) GROUP BY 1 ORDER BY bool_or(active_period @> date '2027-01-11') DESC, count(*) DESC LIMIT 1`,
	"offering_id":     `SELECT offering_id::text FROM enrolments JOIN module_offering_teachers t USING (offering_id) WHERE t.user_id = $2::uuid GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`,
	"module_id":       `SELECT module_id::text FROM module_offerings GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`,
	"level_id":        `SELECT student_level_id($1::uuid, '2027-01-11', '2027-01-11')::text`,
	"year_id":         `SELECT academic_year_id::text FROM academic_years WHERE period @> date '2027-01-11'`,
	"room_id":         `SELECT room_id::text FROM module_offerings WHERE room_id IS NOT NULL GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`,
	"subject_id":      `SELECT subject_id::text FROM modules GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`,
	"window_id":       `SELECT w.time_window_id::text FROM time_windows w JOIN time_grids g ON g.time_grid_id = w.grid_id WHERE g.is_default AND w.weekday = 1 ORDER BY w.position LIMIT 1`,
	"route_id":        `SELECT route_id::text FROM bus_routes ORDER BY 1 LIMIT 1`,
	"service_id":      `SELECT service_id::text FROM login_services ORDER BY 1 LIMIT 1`,
	"thread_id":       `SELECT thread_id::text FROM thread_participants WHERE user_id = $2::uuid LIMIT 1`,
	"round_id":        `SELECT round_id::text FROM conference_rounds ORDER BY 1 LIMIT 1`,
	"template_id":     `SELECT template_id::text FROM year_report_templates ORDER BY 1 LIMIT 1`,
	"visit_id":        `SELECT visit_id::text FROM visits LIMIT 1`,
	"commune_id":      `SELECT commune_id::text FROM communes ORDER BY 1 LIMIT 1`,
	"evacuation_id":   `SELECT event_id::text FROM evacuation_events ORDER BY expected DESC LIMIT 1`,
	"date_id":         `SELECT date_id::text FROM school_dates ORDER BY first_day DESC LIMIT 1`,
	"kind_id":         `SELECT kind_id::text FROM document_kinds LIMIT 1`,
	"child_list":      `SELECT list_id::text FROM child_lists ORDER BY 1 LIMIT 1`,
	"list_id":         `SELECT list_id::text FROM child_lists ORDER BY 1 LIMIT 1`,
	"grid_id":         `SELECT ''`,
	"site_id":         `SELECT ''`,
	"week_plan":       `SELECT plan_id::text FROM week_plans LIMIT 1`,
	"plan_id":         `SELECT plan_id::text FROM week_plans LIMIT 1`,
	"letter_id":       `SELECT letter_id::text FROM letters LIMIT 1`,
	"document_id":     `SELECT document_id::text FROM student_documents WHERE student_id = $1::uuid LIMIT 1`,
	"announcement_id": `SELECT announcement_id::text FROM announcement_audiences JOIN announcements USING (announcement_id) ORDER BY 1 LIMIT 1`,
}

// speedSame are fields that hold the ID of another one.
var speedSame = map[string]string{"student_ids": "student_id", "teacher_id": "user_id", "coach_user_id": "user_id", "teacher_user_id": "user_id", "person_id": "student_id", "academic_year_id": "year_id",
	"level_ids": "level_id", "driver_user_id": "user_id", "target_id": "student_id"}

// speedID are what an RPC with the field "id" asks for.
var speedID = []struct{ part, field string }{{"Class", "class_id"}, {"Guardian", "guardian_id"}, {"Staff", "user_id"}, {"Student", "student_id"}, {"Person", "student_id"}, {"Offering", "offering_id"}, {"Module", "module_id"}, {"Letter", "letter_id"}}

const nobodysID = "00000000-0000-7000-8000-000000000000"

// speedCall is what was measured of an RPC as one person: its slowest request.
type speedCall struct {
	name, who     string
	median, worst time.Duration
	inDB          time.Duration
	bytes         int
	statements    []statement
	req           string
}

func (c speedCall) row() string {
	return fmt.Sprintf("| %s | %s | %.1f | %.1f | %d | %.1f | %.1f |", strings.TrimPrefix(c.name, "/schulkern."), c.who, ms(c.median), ms(c.worst), len(c.statements), ms(c.inDB), float64(c.bytes)/1024)
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

var spaces = regexp.MustCompile(`\s+`)

// heaviest are the statements of a list by what they took together.
func heaviest(list []statement, most int) string {
	took, times := map[string]time.Duration{}, map[string]int{}
	for _, s := range list {
		took[s.sql] += s.took
		times[s.sql]++
	}
	var out strings.Builder
	for i, sql := range slices.SortedFunc(maps.Keys(took), func(a, b string) int { return cmp.Compare(took[b], took[a]) }) {
		if i == most {
			break
		}
		short := spaces.ReplaceAllString(strings.TrimSpace(sql), " ")
		fmt.Fprintf(&out, "    %8.1f ms %5d x  %s\n", ms(took[sql]), times[sql], short[:min(len(short), 260)])
	}
	return out.String()
}

func inDB(list []statement) (sum time.Duration) {
	for _, s := range list {
		sum += s.took
	}
	return sum
}

// BenchmarkSchool writes calls.md (one line for each RPC, the slowest first), statements.txt (what the slow ones ask the database), night.txt and
// morning.txt into the directory SCHULKERN_SPEED_OUT, and with SCHULKERN_SPEED_ANSWERS every answer into answers.txt, so that two versions can be compared. SCHULKERN_SPEED_ONLY takes the RPCs whose name matches it.
func BenchmarkSchool(b *testing.B) {
	out := os.Getenv("SCHULKERN_SPEED_OUT")
	if out == "" {
		b.Fatal("run it by ci/speed.sh")
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(out, name), []byte(text), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	ctx := context.Background()
	admin, err := testfx.AdminConfig()
	if err != nil {
		b.Fatal(err)
	}
	start := testfx.FixtureStart()
	began := time.Now()
	school := speedSchool(start)
	if _, err := school.Ensure(ctx, admin); err != nil {
		b.Fatal(err)
	}
	b.Logf("the school: %.1f s", time.Since(began).Seconds())
	trace := &speedTrace{}
	measured = &struct {
		school testfx.DerivedTemplate
		tracer pgx.QueryTracer
	}{school, trace}
	defer func() { measured = nil }()
	w := &walkWorld{harness: startHarness(b, map[string]string{"SCHULKERN_TEST_SMTP_ADDR": os.Getenv(testfx.EnvSMTPAddr), "SCHULKERN_FEATURES": walkFeatures, "SCHULKERN_E2E_BUILT": "1",
		"SCHULKERN_E2E_FIELD_KEYS": speedKeys})}
	defer w.stop()
	b.Logf("children %d, enrolments %d, offerings %d, teachers %d", w.count(`SELECT count(*) FROM students`), w.count(`SELECT count(*) FROM enrolments`), w.count(`SELECT count(*) FROM module_offerings`),
		w.count(`SELECT count(*) FROM users WHERE roles & 4 <> 0`))

	only := regexp.MustCompile(os.Getenv("SCHULKERN_SPEED_ONLY"))
	methods := walkedMethods(b)
	child := w.text(`SELECT s.student_id::text FROM students s JOIN student_guardians g USING (student_id) JOIN guardians x USING (guardian_id) JOIN users u ON u.user_id = x.user_id
		WHERE u.email = $1 ORDER BY (SELECT max(e.grade) FROM student_enrollments e WHERE e.student_id = s.student_id) DESC LIMIT 1`, seed.Mirjam.Email)
	lukas := w.userID(seed.Lukas)
	w.ids = map[string][]string{}
	for field, sql := range speedIDs {
		var args []any
		if strings.Contains(sql, "$1") {
			args = append(args, child)
		}
		if strings.Contains(sql, "$2") {
			sql, args = strings.ReplaceAll(sql, "$2", "$"+fmt.Sprint(len(args)+1)), append(args, lukas)
		}
		w.ids[field] = []string{w.text(`SELECT coalesce((`+sql+`), $`+fmt.Sprint(len(args)+1)+`)`, append(args, nobodysID)...)}
	}
	for field, of := range speedSame {
		w.ids[field] = w.ids[of]
	}
	who := []seed.Person{seed.Karin, seed.Lukas, seed.Mirjam, seed.Nora, seed.Andrea, seed.Claudia, seed.Elena, seed.Beat, seed.Thomas, seed.Marc}
	w.exec(`UPDATE users SET status = 'ACTIVE' WHERE email = $1`, seed.Nora.Email)
	var calls []speedCall
	progress, err := os.Create(filepath.Join(out, "progress.txt")) // the last line is the call that broke the run
	if err != nil {
		b.Fatal(err)
	}
	defer progress.Close()
	var answers *bufio.Writer
	if os.Getenv("SCHULKERN_SPEED_ANSWERS") != "" {
		f, err := os.Create(filepath.Join(out, "answers.txt"))
		if err != nil {
			b.Fatal(err)
		}
		defer f.Close()
		answers = bufio.NewWriter(f)
		defer answers.Flush()
	}
	answered, silent := map[string]bool{}, map[string]string{}
	// One person after the other: the server closes a socket that is silent for long.
	for i, p := range who {
		var rpc *testfx.RPC
		for _, name := range slices.Sorted(maps.Keys(methods)) {
			if !authz.Reads(name) || notWalked[name] != "" || !only.MatchString(name) || i >= 4 && answered[name] || !authz.AllowRPC(authz.Subject{UserID: "x", Roles: p.Roles}, name) {
				continue
			}
			if rpc == nil {
				rpc = w.rpcAs(p)
			}
			fmt.Fprintf(progress, "%s %s %s\n", time.Now().Format("15:04:05"), p.FirstName, name)
			best, refused := w.measure(rpc, trace, name, methods[name], p, answers)
			if best.name == "" {
				silent[name] += fmt.Sprintf(" %s: %s;", p.FirstName, refused)
				continue
			}
			answered[name], best.who = true, p.FirstName
			calls = append(calls, best)
		}
	}
	slices.SortFunc(calls, func(a, b speedCall) int { return cmp.Compare(b.median, a.median) })
	var table, detail strings.Builder
	table.WriteString("| Call | as | median ms | worst ms | statements | in the database ms | KB |\n| :--- | :--- | ---: | ---: | ---: | ---: | ---: |\n")
	for _, c := range calls {
		table.WriteString(c.row() + "\n")
		if c.median > 20*time.Millisecond || len(c.statements) > 25 {
			fmt.Fprintf(&detail, "%s\n    %s\n%s\n", c.row(), c.req, heaviest(c.statements, 6))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(silent)) {
		if answered[name] {
			continue
		}
		fmt.Fprintf(&table, "\nnot answered: %s%s", name, silent[name])
	}
	write("calls.md", table.String())
	write("statements.txt", detail.String())
	if os.Getenv("SCHULKERN_SPEED_ONLY") != "" {
		return
	}
	write("morning.txt", w.morning(trace))
	write("night.txt", w.night(trace, start))
}

// measure sends every request the walk makes for the RPC once, and the slowest that is answered five times more.
func (w *walkWorld) measure(rpc *testfx.RPC, trace *speedTrace, name string, m walkedMethod, who seed.Person, answers *bufio.Writer) (best speedCall, refused string) {
	ids := w.ids
	w.ids = maps.Clone(ids)
	w.ids["id"] = []string{nobodysID}
	for _, x := range speedID {
		if strings.Contains(name, x.part) {
			w.ids["id"] = ids[x.field]
		}
	}
	defer func() { w.ids = ids }()
	reqs, unknown := w.requests(m.input, who.Roles)
	for _, field := range unknown {
		w.ids[field] = []string{nobodysID}
	}
	if len(unknown) > 0 {
		reqs, _ = w.requests(m.input, who.Roles)
	}
	first := answers != nil
	once := func(req proto.Message) (took time.Duration, size int, refused string) {
		if fd := req.ProtoReflect().Descriptor().Fields().ByName("idempotency_key"); fd != nil {
			req.ProtoReflect().Clear(fd)
		}
		began := time.Now()
		code, msg, res := ask(rpc, name, req, m.output)
		took = time.Since(began)
		for _, r := range res {
			size += proto.Size(r)
		}
		if first {
			var text bytes.Buffer
			for _, r := range res {
				raw, err := protojson.Marshal(r)
				if err == nil {
					err = json.Compact(&text, raw) // protojson varies its spaces on purpose
				}
				if err != nil {
					w.t.Fatal(err)
				}
			}
			fmt.Fprintf(answers, "%s\t%s\t%s\t%d %s\t%s\n", who.FirstName, name, shortRequest(req), code, msg, text.String())
		}
		if code != 0 {
			return took, size, fmt.Sprintf("%d %s", code, msg)
		}
		return took, size, ""
	}
	var slowest proto.Message
	var most time.Duration
	for _, req := range reqs {
		today(req.ProtoReflect())
		took, _, no := once(req)
		if no != "" {
			refused = no
		} else if took > most {
			slowest, most = req, took
		}
	}
	first = false
	if slowest == nil {
		return speedCall{}, refused
	}
	var times []time.Duration
	for range 5 {
		trace.take(false)
		took, bytes, _ := once(slowest)
		seen := trace.take(false)
		times = append(times, took)
		best = speedCall{name: name, statements: seen, inDB: inDB(seen), bytes: bytes, req: shortRequest(slowest)}
	}
	slices.Sort(times)
	best.median, best.worst = times[2], max(most, times[4])
	return best, ""
}

// today puts the day of the school in the place of the day of the walk.
func today(m protoreflect.Message) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() == protoreflect.MessageKind && !fd.IsList() && !fd.IsMap() {
			if d, ok := v.Message().Interface().(*commonv1.LocalDate); ok {
				d.Year, d.Month, d.Day = 2027, 1, 11
			}
		}
		return true
	})
}

// morning is what twenty people wait for who open their start page in the same moment, three times in a row: ten teachers and ten parents.
func (w *walkWorld) morning(trace *speedTrace) string {
	w.t.Helper()
	methods := walkedMethods(w.t)
	type person struct {
		seed.Person
		rpc *testfx.RPC
	}
	var people []person
	for _, roles := range []authz.Role{authz.RoleTeacher, authz.RoleGuardian} {
		mails := strings.Fields(w.text(`SELECT string_agg(email::text, ' ') FROM (SELECT email FROM users WHERE roles = $1 AND status = 'ACTIVE' AND email LIKE 'k%.%' ORDER BY email LIMIT 10) x`, int32(roles)))
		for _, mail := range mails {
			p := person{Person: seed.Person{Email: mail, Roles: roles}}
			p.rpc = w.rpcAs(p.Person)
			people = append(people, p)
		}
	}
	start := []string{"/schulkern.account.v1.AccountService/WhoAmI", "/schulkern.account.v1.AccountService/ListNotifications", "/schulkern.epochs.v1.TeacherService/GetTeacherWeek", "/schulkern.epochs.v1.PlanService/GetWeek",
		"/schulkern.core.v1.FamilyService/ListMyChildren", "/schulkern.core.v1.SettingsService/GetSchoolSettings", "/schulkern.epochs.v1.CatalogService/ListEpochOfferings",
		"/schulkern.core.v1.OnsiteService/ListOnsite", "/schulkern.comm.v1.AnnouncementService/ListAnnouncements", "/schulkern.comm.v1.MessageService/ListThreads"}
	var mu sync.Mutex
	took := map[string][]time.Duration{}
	trace.take(true)
	began := time.Now()
	var all sync.WaitGroup
	for _, p := range people {
		all.Go(func() {
			for range 3 {
				whole := time.Now()
				for _, name := range start {
					m, ok := methods[name]
					if !ok || !authz.AllowRPC(authz.Subject{UserID: "x", Roles: p.Roles}, name) {
						continue
					}
					reqs, _ := w.requests(m.input, p.Roles)
					today(reqs[0].ProtoReflect())
					at := time.Now()
					code, _, _ := ask(p.rpc, name, reqs[0], m.output)
					mu.Lock()
					took[fmt.Sprintf("%s (%d)", name, code)] = append(took[fmt.Sprintf("%s (%d)", name, code)], time.Since(at))
					mu.Unlock()
				}
				mu.Lock()
				took["the start page, one call after the other"] = append(took["the start page, one call after the other"], time.Since(whole))
				mu.Unlock()
			}
		})
	}
	all.Wait()
	var out strings.Builder
	fmt.Fprintf(&out, "%d people, three times each: %.1f s\n", len(people), time.Since(began).Seconds())
	for _, name := range slices.Sorted(maps.Keys(took)) {
		t := took[name]
		slices.Sort(t)
		fmt.Fprintf(&out, "%-80s %4d x  median %7.1f ms  95 %% %7.1f ms  worst %7.1f ms\n", name, len(t), ms(t[len(t)/2]), ms(t[len(t)*95/100]), ms(t[len(t)-1]))
	}
	seen := trace.take(false)
	fmt.Fprintf(&out, "%d statements, %.0f ms in the database\n%s", len(seen), ms(inDB(seen)), heaviest(seen, 12))
	return out.String()
}

// night is what the jobs of a day and a night take, hour by hour.
func (w *walkWorld) night(trace *speedTrace, start time.Time) string {
	w.t.Helper()
	var out strings.Builder
	for hour := range 25 {
		w.setClock(start.Add(time.Duration(hour) * time.Hour))
		trace.take(true)
		began := time.Now()
		w.quiesce()
		took, seen := time.Since(began), trace.take(true)
		fmt.Fprintf(&out, "%s  %8.1f ms  %6d statements  %8.1f ms in the database\n", start.Add(time.Duration(hour)*time.Hour).Format("Mon 15:04"), ms(took), len(seen), ms(inDB(seen)))
		if took > 200*time.Millisecond {
			out.WriteString(heaviest(seen, 8))
		}
	}
	trace.take(false)
	return out.String()
}
