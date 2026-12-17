package settingsrpc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The tests of slice 1B.2 (UJ-17.S24, S50, S51, S62, E10): the lists of the settings and the weekly
// grid, saved whole by the school admin, audited one row per change, live, and nobody notified.

func rooms(list ...*corev1.Room) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Rooms{
		Rooms: &corev1.RoomList{Rooms: list}}}
}

func subjects(list ...*corev1.Subject) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Subjects{
		Subjects: &corev1.SubjectList{Subjects: list}}}
}

func sites(list []*corev1.Site, classes, rooms []*corev1.SiteAssignment) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Sites{
		Sites: &corev1.SiteList{Sites: list, Classes: classes, Rooms: rooms}}}
}

// listAudit is the newest settings audit rows (field, before, after), oldest first.
func (s *site) listAudit() [][3]string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `
		SELECT field, coalesce(before_value, ''), coalesce(after_value, '') FROM admin_audit_log
		WHERE action = 'SETTINGS_CHANGED' ORDER BY at, entry_id`)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out [][3]string
	for rows.Next() {
		var r [3]string
		if err := rows.Scan(&r[0], &r[1], &r[2]); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// quiet is what a list change must not add to: the jobs (emails) and the events that are not the
// school-wide settings change.
func (s *site) quiet() [2]int {
	s.t.Helper()
	return [2]int{
		s.count(`SELECT count(*) FROM background_jobs`),
		s.count(`SELECT count(*) FROM domain_events WHERE type <> $1 OR scopes <> ARRAY['school']`, settingsrpc.EventType),
	}
}

// noNotices asserts that a list change notified nobody: nothing added since before.
func (s *site) noNotices(before [2]int) {
	s.t.Helper()
	if got := s.quiet(); got != before {
		s.t.Fatalf("jobs and other events %v, before %v: a settings list notifies nobody", got, before)
	}
	if s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, settingsrpc.EventType) == 0 {
		s.t.Fatal("no live settings change")
	}
}

// fixtureDay is the school's today at the fixture instant.
var fixtureDay = time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)

func roomNames(list []*corev1.Room) []string {
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, r.GetName())
	}
	return out
}

func equal(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

// UJ-17.S50: add, rename, remove; sorted by name; one audit row per change; a duplicate is refused at
// its name.
func TestSaveRooms_addRenameRemoveAndDuplicate(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	got := s.get().GetRooms()
	if !equal(roomNames(got), seed.Rooms) {
		t.Fatalf("seeded rooms %v", roomNames(got))
	}
	var list []*corev1.Room
	for _, r := range got {
		switch r.GetName() {
		case "Zimmer 9":
			continue
		case "Zimmer 5":
			list = append(list, &corev1.Room{Id: r.GetId(), Name: " Zimmer 5  (Labor) "})
		default:
			list = append(list, &corev1.Room{Id: r.GetId(), Name: r.GetName()})
		}
	}
	list = append(list, &corev1.Room{Name: "Atelier"})
	out, err := s.save(ctx, rooms(list...))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Atelier", "Aula", "Küche", "Labor", "Lernraum", "Werkraum", "Zimmer 2", "Zimmer 3", "Zimmer 4", "Zimmer 5 (Labor)"}
	if !equal(roomNames(out.GetSettings().GetRooms()), want) {
		t.Fatalf("rooms %v", roomNames(out.GetSettings().GetRooms()))
	}
	if a := s.listAudit(); len(a) != 3 || a[0] != [3]string{"room", "Zimmer 9", ""} ||
		a[1] != [3]string{"room", "Zimmer 5", "Zimmer 5 (Labor)"} || a[2] != [3]string{"room", "", "Atelier"} {
		t.Fatalf("audit %v", a)
	}
	s.noNotices(quiet)

	// Atelier again, also in another case: refused at its name, nothing saved.
	again := append(append([]*corev1.Room{}, out.GetSettings().GetRooms()...), &corev1.Room{Name: "atelier"})
	if _, err := s.save(ctx, rooms(again...)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "room_duplicate:atelier" {
		t.Fatalf("duplicate: %v", err)
	}
	// Two saved rooms swapping their names collide in the table: refused, not an internal error.
	cur := s.get().GetRooms()
	swap := []*corev1.Room{{Id: cur[0].GetId(), Name: cur[1].GetName()}, {Id: cur[1].GetId(), Name: cur[0].GetName()}}
	if _, err := s.save(ctx, rooms(swap...)); code(err) != codes.InvalidArgument || !strings.HasPrefix(status.Convert(err).Message(), "room_duplicate:") {
		t.Fatalf("swap: %v", err)
	}
	for name, bad := range map[string]*corev1.SaveSchoolSettingsRequest{
		"empty name": rooms(&corev1.Room{Name: "  "}),
		"long name":  rooms(&corev1.Room{Name: strings.Repeat("x", 61)}),
		"bad id":     rooms(&corev1.Room{Id: "x", Name: "A"}),
	} {
		if _, err := s.save(ctx, bad); code(err) != codes.InvalidArgument {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// A room another admin removed meanwhile: the form is stale.
	if _, err := s.save(ctx, rooms(&corev1.Room{Id: "00000000-0000-4000-8000-00000000abcd", Name: "Weg"})); code(err) != codes.Aborted {
		t.Fatalf("unknown id: %v", err)
	}
	if n := len(s.listAudit()); n != 3 {
		t.Fatalf("%d audit rows after the refusals", n)
	}
}

// UJ-17.S51: a new subject with its prefix, a rename; a duplicate prefix is refused; a saved prefix
// never changes, also not in the table.
func TestSaveSubjects_prefixUniqueAndFixed(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	var list []*corev1.Subject
	for _, x := range s.get().GetSubjects() {
		if x.GetName() == "Naturlehre" {
			x = &corev1.Subject{Id: x.GetId(), Name: "Natur und Technik", Prefix: x.GetPrefix()}
		}
		list = append(list, x)
	}
	if len(list) != len(seed.Subjects) {
		t.Fatalf("%d seeded subjects", len(list))
	}
	out, err := s.save(ctx, subjects(append(list, &corev1.Subject{Name: "Robotik", Prefix: " rob"})...))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, x := range out.GetSettings().GetSubjects() {
		found = append(found, x.GetName()+"="+x.GetPrefix())
	}
	if !strings.Contains(strings.Join(found, ","), "Natur und Technik=NAT") || !strings.Contains(strings.Join(found, ","), "Robotik=ROB") {
		t.Fatalf("subjects %v", found)
	}
	if a := s.listAudit(); len(a) != 2 || a[0] != [3]string{"subject", "Naturlehre (NAT)", "Natur und Technik (NAT)"} ||
		a[1] != [3]string{"subject", "", "Robotik (ROB)"} {
		t.Fatalf("audit %v", a)
	}
	s.noNotices(quiet)

	saved := out.GetSettings().GetSubjects()
	with := func(x *corev1.Subject) []*corev1.Subject { return append(append([]*corev1.Subject{}, saved...), x) }
	for want, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"subject_prefix_duplicate:MAT": subjects(with(&corev1.Subject{Name: "Musik", Prefix: "MAT"})...),
		"subject_duplicate:robotik":    subjects(with(&corev1.Subject{Name: "robotik", Prefix: "RBK"})...),
		"subject_prefix:Musik":         subjects(with(&corev1.Subject{Name: "Musik", Prefix: "M1"})...),
		"subject_name":                 subjects(&corev1.Subject{Name: "", Prefix: "ABC"}),
	} {
		if _, err := s.save(ctx, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Fatalf("%s: %v", want, err)
		}
	}
	changed := make([]*corev1.Subject, 0, len(saved))
	for _, x := range saved {
		if x.GetPrefix() == "ROB" {
			x = &corev1.Subject{Id: x.GetId(), Name: x.GetName(), Prefix: "RBT"}
		}
		changed = append(changed, x)
	}
	if _, err := s.save(ctx, subjects(changed...)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "subject_prefix_fixed:Robotik" {
		t.Fatalf("changed prefix: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE subjects SET prefix = 'RBT' WHERE prefix = 'ROB'`); err == nil {
		t.Fatal("the table changed a prefix")
	}
	// Removing an unused subject is one row; a removed subject's ID is then stale.
	removed := saved[0]
	if _, err := s.save(ctx, subjects(saved[1:]...)); err != nil {
		t.Fatal(err)
	}
	if a := s.listAudit(); len(a) != 3 || a[2][0] != "subject" || a[2][2] != "" || !strings.HasPrefix(a[2][1], removed.GetName()+" (") {
		t.Fatalf("audit %v", a)
	}
	if _, err := s.save(ctx, subjects(removed)); code(err) != codes.Aborted {
		t.Fatalf("removed id: %v", err)
	}
	if got := settings.ProposePrefix("Ölbild"); got != "OLB" {
		t.Fatalf("proposal %q", got)
	}
	if got := settings.ProposePrefix("Natur und Technik"); got != "NAT" {
		t.Fatalf("proposal %q", got)
	}
}

// UJ-17.S62: two sites; every class and room starts at the first; a class and a room move; the
// people list filters by the class's site; a site in use cannot be removed.
func TestSaveSites_classesRoomsAndTheFilter(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	out, err := s.save(ctx, sites([]*corev1.Site{{Name: "Lernwil"}, {Name: "Spielhausen"}}, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	got := out.GetSettings().GetSites()
	if len(got) != 2 || got[0].GetName() != "Lernwil" || got[1].GetName() != "Spielhausen" || !got[0].GetInUse() || got[1].GetInUse() {
		t.Fatalf("sites %v", got)
	}
	main, spielhausen := got[0].GetId(), got[1].GetId()
	if n := s.count(`SELECT count(*) FROM classes WHERE site_id IS DISTINCT FROM $1::uuid`, main); n != 0 {
		t.Fatalf("%d classes not at the first site", n)
	}
	for _, r := range out.GetSettings().GetRooms() {
		if r.GetSiteId() != main {
			t.Fatalf("room %s at %q", r.GetName(), r.GetSiteId())
		}
	}
	var basis, werkraum string
	if err := s.pool.QueryRow(context.Background(), `SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`).Scan(&basis); err != nil {
		t.Fatal(err)
	}
	for _, r := range out.GetSettings().GetRooms() {
		if r.GetName() == "Werkraum" {
			werkraum = r.GetId()
		}
	}
	move := sites(got, []*corev1.SiteAssignment{{Id: basis, SiteId: spielhausen}}, []*corev1.SiteAssignment{{Id: werkraum, SiteId: spielhausen}})
	out, err = s.save(ctx, move)
	if err != nil {
		t.Fatal(err)
	}
	a := s.listAudit()
	if len(a) != 4 || a[0] != [3]string{"site", "", "Lernwil"} || a[1] != [3]string{"site", "", "Spielhausen"} ||
		a[2] != [3]string{"class_site", `{"name":"Basisstufe","site":"Lernwil"}`, `{"name":"Basisstufe","site":"Spielhausen"}`} ||
		a[3] != [3]string{"room_site", `{"name":"Werkraum","site":"Lernwil"}`, `{"name":"Werkraum","site":"Spielhausen"}`} {
		t.Fatalf("audit %v", a)
	}
	s.noNotices(quiet)

	// The people list: Spielhausen shows only the students of Basisstufe.
	rows, matched, err := people.List(context.Background(), s.pool, fixtureDay, people.Filter{Kind: people.KindStudent, SiteID: spielhausen, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	want := s.count(`SELECT count(*) FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.name = 'Basisstufe'`)
	if matched != want || len(rows) != want || want == 0 {
		t.Fatalf("Spielhausen: %d of %d, want %d", len(rows), matched, want)
	}
	for _, r := range rows {
		if r.ClassName != "Basisstufe" {
			t.Fatalf("Spielhausen lists %s of %s", r.LastName, r.ClassName)
		}
	}
	classes, _, _, err := people.Classes(context.Background(), s.pool, fixtureDay)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range classes {
		if (c.Name == "Basisstufe") != (c.SiteID == spielhausen) {
			t.Fatalf("class %s at %s", c.Name, c.SiteID)
		}
	}

	// Removing a site in use is refused with its name; an unknown site is refused; a stale ID aborts.
	if _, err := s.save(ctx, sites(got[:1], nil, nil)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "site_in_use:Spielhausen" {
		t.Fatalf("in use: %v", err)
	}
	if _, err := s.save(ctx, sites(got, []*corev1.SiteAssignment{{Id: basis, SiteId: "00000000-0000-4000-8000-00000000abcd"}}, nil)); code(err) != codes.InvalidArgument ||
		status.Convert(err).Message() != "site_unknown" {
		t.Fatalf("unknown site: %v", err)
	}
	if _, err := s.save(ctx, sites(got, []*corev1.SiteAssignment{{Id: "00000000-0000-4000-8000-00000000abcd", SiteId: main}}, nil)); code(err) != codes.Aborted {
		t.Fatalf("unknown class: %v", err)
	}
	for name, bad := range map[string]*corev1.SaveSchoolSettingsRequest{
		"site_duplicate:spielhausen": sites(append(got, &corev1.Site{Name: "spielhausen"}), nil, nil),
		"site_name":                  sites([]*corev1.Site{{Name: ""}}, nil, nil),
		"site_unknown":               sites(got, []*corev1.SiteAssignment{{Id: "x", SiteId: main}}, nil),
		"id":                         sites([]*corev1.Site{{Id: "x", Name: "A"}}, nil, nil),
	} {
		if _, err := s.save(ctx, bad); code(err) != codes.InvalidArgument || status.Convert(err).Message() != name {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// Back to one site: Basisstufe and Werkraum return, then Spielhausen goes; renaming is one row.
	back := sites([]*corev1.Site{{Id: main, Name: "Schulhaus"}},
		[]*corev1.SiteAssignment{{Id: basis, SiteId: main}}, []*corev1.SiteAssignment{{Id: werkraum, SiteId: main}})
	out, err = s.save(ctx, back)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.GetSettings().GetSites()) != 1 || out.GetSettings().GetSites()[0].GetName() != "Schulhaus" {
		t.Fatalf("sites %v", out.GetSettings().GetSites())
	}
	a = s.listAudit()
	if len(a) != 8 || a[4] != [3]string{"site", "Lernwil", "Schulhaus"} || a[7] != [3]string{"site", "Spielhausen", ""} {
		t.Fatalf("audit %v", a)
	}
}

func grid(ws ...*corev1.TimeWindow) *corev1.SaveTimeWindowsRequest {
	return &corev1.SaveTimeWindowsRequest{IdempotencyKey: keys(), TimeWindows: ws}
}

func module(day int32, start, end string) *corev1.TimeWindow {
	return &corev1.TimeWindow{Weekday: day, StartsAt: start, EndsAt: end, Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE}
}

func (s *site) saveGrid(ctx context.Context, req *corev1.SaveTimeWindowsRequest) (*corev1.SaveTimeWindowsResponse, error) {
	s.t.Helper()
	req.ExpectedVersion = int64(s.count(`SELECT version FROM school_settings`))
	return s.svc.SaveTimeWindows(ctx, req)
}

// UJ-17.S24: a sixth window on Monday, a changed fifth, Monday copied to Tuesday and Thursday, a new
// fixed block: saved sorted and numbered per day, one audit row, live; the same request again saves once.
func TestSaveTimeWindows_editCopyFixedBlock(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	seeded := s.get().GetTimeWindows()
	if len(seeded) != len(seed.Windows()) {
		t.Fatalf("%d seeded windows", len(seeded))
	}
	var mon []*corev1.TimeWindow
	var list []*corev1.TimeWindow
	for _, w := range seeded {
		if w.GetWeekday() == 1 {
			if w.GetPosition() == 5 {
				w = &corev1.TimeWindow{Id: w.GetId(), Weekday: 1, StartsAt: "14:45", EndsAt: "15:50", Kind: w.GetKind()}
			}
			mon = append(mon, w)
		}
	}
	mon = append([]*corev1.TimeWindow{module(1, "16:00", "17:00")}, mon...) // unsorted on purpose
	list = append(list, mon...)
	for _, day := range []int32{2, 4} {
		for _, w := range mon {
			c := proto.Clone(w).(*corev1.TimeWindow)
			c.Id, c.Weekday = "", day
			list = append(list, c)
		}
	}
	for _, w := range seeded {
		if w.GetWeekday() == 3 || w.GetWeekday() == 5 {
			list = append(list, w)
		}
	}
	list = append(list,
		&corev1.TimeWindow{Weekday: 3, StartsAt: "08:00", EndsAt: "08:30", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, Label: " Morgenkreis "},
		&corev1.TimeWindow{Weekday: 5, StartsAt: "08:00", EndsAt: "08:30", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, Label: "Morgenkreis"})
	req := grid(list...)
	out, err := s.saveGrid(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	ws := out.GetSettings().GetTimeWindows()
	if len(ws) != 26 {
		t.Fatalf("%d windows", len(ws))
	}
	perDay := map[int32][]string{}
	for _, w := range ws {
		perDay[w.GetWeekday()] = append(perDay[w.GetWeekday()], w.GetStartsAt()+"-"+w.GetEndsAt()+w.GetLabel())
		if int(w.GetPosition()) != len(perDay[w.GetWeekday()]) {
			t.Fatalf("position %v", w)
		}
	}
	monday := "08:30-09:30|09:45-10:45|11:00-12:00|13:30-14:30|14:45-15:50|16:00-17:00"
	for _, day := range []int32{1, 2, 4} {
		if strings.Join(perDay[day], "|") != monday {
			t.Fatalf("day %d: %v", day, perDay[day])
		}
	}
	if strings.Join(perDay[3], "|") != "08:00-08:30Morgenkreis|08:45-09:45|10:00-11:00|11:00-11:45Coaching" {
		t.Fatalf("Wednesday %v", perDay[3])
	}
	if a := s.listAudit(); len(a) != 1 || a[0][0] != "time_windows" || !strings.Contains(a[0][2], `"label":"Morgenkreis"`) {
		t.Fatalf("audit %v", a)
	}
	s.noNotices(quiet)
	again, err := s.svc.SaveTimeWindows(ctx, req)
	if err != nil || !proto.Equal(again, out) || len(s.listAudit()) != 1 {
		t.Fatalf("retry %v %v", again, err)
	}
	// The same grid again with a new form: no row, no new version.
	if _, err := s.saveGrid(ctx, grid(ws...)); err != nil || len(s.listAudit()) != 1 {
		t.Fatalf("unchanged: %v, %d rows", err, len(s.listAudit()))
	}
	// A form opened before this save is stale.
	stale := grid(ws...)
	stale.ExpectedVersion = out.GetSettings().GetVersion() - 1
	if _, err := s.svc.SaveTimeWindows(ctx, stale); code(err) != codes.Aborted {
		t.Fatalf("stale: %v", err)
	}
	// The key of another command is refused.
	if _, err := s.save(ctx, &corev1.SaveSchoolSettingsRequest{IdempotencyKey: req.GetIdempotencyKey(),
		Section: &corev1.SaveSchoolSettingsRequest_Rooms{Rooms: &corev1.RoomList{}}}); code(err) != codes.InvalidArgument {
		t.Fatalf("key reused: %v", err)
	}
	// Removing Wednesday's Morgenkreis deletes its row.
	var less []*corev1.TimeWindow
	for _, w := range ws {
		if !(w.GetWeekday() == 3 && w.GetLabel() == "Morgenkreis") {
			less = append(less, w)
		}
	}
	out, err = s.saveGrid(ctx, grid(less...))
	if err != nil || len(out.GetSettings().GetTimeWindows()) != 25 {
		t.Fatalf("removed: %v", err)
	}
}

// UJ-17.E10: an end before the start and two overlapping windows name the days to correct; nothing is
// saved. A fixed block needs a label; a module window has none.
func TestSaveTimeWindows_refusedDays(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	version := s.get().GetVersion()
	fixed := func(day int32, start, end, label string) *corev1.TimeWindow {
		return &corev1.TimeWindow{Weekday: day, StartsAt: start, EndsAt: end, Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, Label: label}
	}
	for want, req := range map[string]*corev1.SaveTimeWindowsRequest{
		"time_windows:1,2": grid(module(1, "10:00", "09:00"), module(2, "08:00", "09:00"), module(2, "08:30", "09:30"), module(3, "08:00", "09:00")),
		"time_windows:4":   grid(fixed(4, "08:00", "09:00", " ")),
		"time_windows:5":   grid(&corev1.TimeWindow{Weekday: 5, StartsAt: "08:00", EndsAt: "09:00", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE, Label: "X"}),
		"time_windows:3":   grid(module(3, "8:00", "09:00")),
		"time_windows":     grid(module(6, "08:00", "09:00")),
		"id":               grid(&corev1.TimeWindow{Id: "x", Weekday: 1, StartsAt: "08:00", EndsAt: "09:00", Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE}),
	} {
		if _, err := s.saveGrid(ctx, req); code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Fatalf("%s: %v", want, err)
		}
	}
	if _, err := s.saveGrid(ctx, grid(&corev1.TimeWindow{Weekday: 1, StartsAt: "08:00", EndsAt: "09:00"})); code(err) != codes.InvalidArgument {
		t.Fatalf("no kind: %v", err)
	}
	var many []*corev1.TimeWindow
	for i := 0; i <= settings.MaxWindowsPerDay; i++ {
		h := 10 + i/2
		m := "00"
		if i%2 == 1 {
			m = "30"
		}
		start := itoa(h) + ":" + m
		end := itoa(h) + ":" + map[string]string{"00": "20", "30": "50"}[m]
		many = append(many, module(1, start, end))
	}
	if _, err := s.saveGrid(ctx, grid(many...)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "time_windows:1" {
		t.Fatalf("too many: %v", err)
	}
	// Windows that touch are fine; an unknown or doubled ID is stale.
	if _, err := s.saveGrid(ctx, grid(module(1, "08:00", "09:00"), module(1, "09:00", "10:00"))); err != nil {
		t.Fatalf("touching: %v", err)
	}
	ws := s.get().GetTimeWindows()
	moved := proto.Clone(ws[0]).(*corev1.TimeWindow)
	moved.StartsAt, moved.EndsAt = "12:00", "13:00"
	if _, err := s.saveGrid(ctx, grid(ws[0], moved)); code(err) != codes.Aborted {
		t.Fatalf("doubled id: %v", err)
	}
	if s.get().GetVersion() != version+1 || len(s.listAudit()) != 1 {
		t.Fatalf("version %d, %d rows", s.get().GetVersion(), len(s.listAudit()))
	}
	if _, err := s.svc.SaveTimeWindows(context.Background(), grid()); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if _, err := s.svc.SaveTimeWindows(ctx, &corev1.SaveTimeWindowsRequest{IdempotencyKey: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("bad key: %v", err)
	}
}
