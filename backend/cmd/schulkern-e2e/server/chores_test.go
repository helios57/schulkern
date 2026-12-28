//go:build e2e

package server

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The chore lists of UJ-19 (slice 1D.1), on the test build with its own clone: the class teacher
// Lukas keeps the chores of 3./4. Klasse, assigns Leo Keller and Mael Wyss and checks them; the
// families and the office read. The steps are Go tests over the app's socket.

const choreService = "/schulkern.core.v1.ChoreService/"

// The status codes the steps assert.
const (
	codePermissionDenied   = 7
	codeInternal           = 13
	codeUnauthenticated    = 16
	codeFailedPrecondition = 9
)

// guardian is a roster pupil's guardian as a seeded person.
func guardian(first, last string, i int) seed.Person {
	p := seed.PupilNamed(first, last)
	g := p.Parents[i]
	return seed.Person{Email: g.Address(p), FirstName: g.FirstName, LastName: p.LastName, Roles: seed.Mirjam.Roles}
}

// choreNotices counts the chore notices to an address.
func (h *harness) choreNotices(email string) int {
	return h.count(`SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'core.chore_assigned' AND u.email = $1`, email)
}

// one is a single text of the database.
func (h *harness) one(sql string, args ...any) (v string) {
	h.t.Helper()
	if err := h.onClone(func(ctx context.Context, conn *pgx.Conn) error { return conn.QueryRow(ctx, sql, args...).Scan(&v) }); err != nil {
		h.t.Fatal(err)
	}
	return v
}

func week(y int, m time.Month, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

// chores is the class of UJ-19.S1 after its action: three chores, Leo on Tafel putzen (weeks 39–40),
// Mael on Pflanzen giessen (weeks 39–41).
type chores struct {
	class, leo, mael       string
	tafel, pflanzen, znuni string
	leoTafel, maelPflanzen string
}

// keepChores is UJ-19.S1's action by Lukas over his socket.
func keepChores(t *testing.T, lukas *testfx.RPC) chores {
	t.Helper()
	var classes corev1.ListChoreClassesResponse
	unary(t, lukas, choreService+"ListChoreClasses", &corev1.ListChoreClassesRequest{}, &classes)
	// Every teacher reads every class (ADR-27, slice 1D.15); only his own is editable.
	var own []*corev1.ChoreClass
	for _, cl := range classes.Classes {
		if cl.Editable {
			own = append(own, cl)
		}
	}
	if len(classes.Classes) != len(seed.Classes) || len(own) != 1 || own[0].Name != seed.Classes[1].Name {
		t.Fatalf("Lukas's classes: %v", &classes)
	}
	c := chores{class: own[0].ClassId}
	add := func(name, note string) string {
		var out corev1.AddChoreResponse
		unary(t, lukas, choreService+"AddChore", &corev1.AddChoreRequest{IdempotencyKey: uuid.New().String(), ClassId: c.class, Name: name, Note: note}, &out)
		return out.Chore.Id
	}
	c.tafel = add("Tafel putzen", "Freitag nach der letzten Lektion")
	c.pflanzen = add("Pflanzen giessen", "")
	c.znuni = add("Znüni-Tisch abräumen", "")
	var view corev1.GetClassChoresResponse
	unary(t, lukas, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: c.class}, &view)
	for _, st := range view.Students {
		switch st.FirstName + " " + st.LastName {
		case "Leo Keller":
			c.leo = st.StudentId
		case "Mael Wyss":
			c.mael = st.StudentId
		}
	}
	assign := func(chore, student string, first, last *commonv1.LocalDate) string {
		var out corev1.AssignChoreResponse
		unary(t, lukas, choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: chore, StudentId: student,
			FirstWeek: first, LastWeek: last}, &out)
		return out.AssignmentId
	}
	c.leoTafel = assign(c.tafel, c.leo, week(2026, 9, 21), week(2026, 9, 28))
	c.maelPflanzen = assign(c.pflanzen, c.mael, week(2026, 9, 21), week(2026, 10, 5))
	return c
}

// check is UJ-19.S2's weekly check; it returns the status code.
func check(t *testing.T, rpc *testfx.RPC, assignment string, w *commonv1.LocalDate, done bool) (int, string) {
	t.Helper()
	return rpc.Unary(choreService+"SetChoreCheck", &corev1.SetChoreCheckRequest{IdempotencyKey: uuid.New().String(), AssignmentId: assignment,
		WeekStart: w, Done: done}, &corev1.SetChoreCheckResponse{})
}

func familyChores(t *testing.T, rpc *testfx.RPC) map[string][]*corev1.ChoreAssignment {
	t.Helper()
	var out corev1.ListFamilyChoresResponse
	unary(t, rpc, choreService+"ListFamilyChores", &corev1.ListFamilyChoresRequest{}, &out)
	m := map[string][]*corev1.ChoreAssignment{}
	for _, st := range out.Students {
		m[st.FirstName] = st.Assignments
	}
	return m
}

// @UJ-19.S1
func TestChores_aClassTeacherKeepsAndAssignsChores(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 9, 21, 8))
	lukas, mirjam, sandra := h.rpcAs(seed.Lukas), h.rpcAs(seed.Mirjam), h.rpcAs(guardian("Mael", "Wyss", 1))
	c := keepChores(t, lukas)

	// Both assignments are saved with their weeks; each chore shows its students; only Tafel putzen has a note.
	var view corev1.GetClassChoresResponse
	unary(t, lukas, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: c.class}, &view)
	notes := map[string]string{}
	for _, ch := range view.Chores {
		notes[ch.Name] = ch.Note
	}
	if len(notes) != 3 || notes["Tafel putzen"] != "Freitag nach der letzten Lektion" || notes["Pflanzen giessen"] != "" || notes["Znüni-Tisch abräumen"] != "" {
		t.Fatalf("the chores: %v", notes)
	}
	students := map[string][]string{}
	for _, st := range view.Students {
		for _, a := range st.Assignments {
			students[a.ChoreName] = append(students[a.ChoreName], st.FirstName)
			if st.FirstName == "Leo" && (!proto.Equal(a.FirstWeek, week(2026, 9, 21)) || !proto.Equal(a.LastWeek, week(2026, 9, 28))) ||
				st.FirstName == "Mael" && (!proto.Equal(a.FirstWeek, week(2026, 9, 21)) || !proto.Equal(a.LastWeek, week(2026, 10, 5))) {
				t.Fatalf("the weeks of %s: %v", st.FirstName, a)
			}
		}
	}
	if !slices.Equal(students["Tafel putzen"], []string{"Leo"}) || !slices.Equal(students["Pflanzen giessen"], []string{"Mael"}) || len(students) != 2 {
		t.Fatalf("the chores' students: %v", students)
	}

	// Mirjam's notice and the neutral email; Reto and Sandra each get the notice for Mael; nobody else.
	h.quiesce()
	var list accountv1.ListNotificationsResponse
	unary(t, mirjam, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &list)
	if len(list.Notifications) != 1 || list.Notifications[0].What != "Leo hat ein Ämtli: Tafel putzen (Wochen 39–40)" {
		t.Fatalf("Mirjam's notices: %v", &list)
	}
	if mail := h.newestMail(seed.Mirjam.Email); !strings.Contains(mail, "Ämtli") || strings.Contains(mail, "Leo") || strings.Contains(mail, "Tafel") {
		t.Fatalf("Mirjam's email is not the neutral one:\n%s", mail)
	}
	for _, p := range []seed.Person{guardian("Mael", "Wyss", 0), guardian("Mael", "Wyss", 1)} {
		if n := h.choreNotices(p.Email); n != 1 {
			t.Errorf("%s: %d notices, want 1", p.FirstName, n)
		}
	}
	if n := h.count(`SELECT count(*) FROM notifications WHERE kind = 'core.chore_assigned'`); n != 3 {
		t.Fatalf("%d chore notices, want 3 (Mirjam, Reto, Sandra)", n)
	}

	// The families' views: Mirjam sees only Leo's Tafel putzen with its note, Sandra only Mael's Pflanzen giessen.
	if fam := familyChores(t, mirjam); len(fam["Leo"]) != 1 || fam["Leo"][0].ChoreName != "Tafel putzen" ||
		fam["Leo"][0].Note != "Freitag nach der letzten Lektion" || fam["Mael"] != nil {
		t.Fatalf("Mirjam's view: %v", fam)
	}
	if fam := familyChores(t, sandra); len(fam) != 1 || len(fam["Mael"]) != 1 || fam["Mael"][0].ChoreName != "Pflanzen giessen" {
		t.Fatalf("Sandra's view: %v", fam)
	}
}

// @UJ-19.S2
func TestChores_theWeeklyCheck(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 9, 28, 8))
	lukas, mirjam := h.rpcAs(seed.Lukas), h.rpcAs(seed.Mirjam)
	c := keepChores(t, lukas)
	h.quiesce()
	notices := h.count(`SELECT count(*) FROM notifications`)

	// Mirjam's open event stream.
	stream := mirjam.Open("/schulkern.events.v1.EventService/Subscribe", &eventsv1.SubscribeRequest{})
	var batch eventsv1.SubscribeResponse
	if _, ok := mirjam.Recv(stream, &batch); !ok {
		t.Fatal("no first batch")
	}

	if code, msg := check(t, lukas, c.leoTafel, week(2026, 9, 21), true); code != 0 {
		t.Fatalf("Leo's check: %d %s", code, msg)
	}
	if code, msg := check(t, lukas, c.maelPflanzen, week(2026, 9, 21), false); code != 0 {
		t.Fatalf("Mael's check: %d %s", code, msg)
	}
	h.quiesce()
	for {
		var next eventsv1.SubscribeResponse
		if _, ok := mirjam.Recv(stream, &next); !ok {
			t.Fatal("Mirjam's stream ended")
		}
		if len(next.Events) == 0 {
			continue // a heartbeat
		}
		if len(next.Events) != 1 || next.Events[0].Type != "schulkern.core.v1.ChoresChanged" || next.Events[0].EntityId != c.leoTafel {
			t.Fatalf("Mirjam's stream: %v; want Leo's check only", &next)
		}
		break
	}
	if n := h.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("the checks wrote %d notices", n-notices)
	}

	// The class view: erledigt for Leo, nicht erledigt for Mael, with the count of the school year.
	var view corev1.GetClassChoresResponse
	unary(t, lukas, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: c.class}, &view)
	for _, st := range view.Students {
		switch st.FirstName {
		case "Leo":
			if st.NotDone != 0 || len(st.Assignments[0].Checks) != 1 || !st.Assignments[0].Checks[0].Done {
				t.Fatalf("Leo: %v", st)
			}
		case "Mael":
			if st.NotDone != 1 || len(st.Assignments[0].Checks) != 1 || st.Assignments[0].Checks[0].Done {
				t.Fatalf("Mael: %v", st)
			}
		}
	}

	// Week 41 has not begun; week 38 lies outside Leo's weeks. Nothing is saved.
	if code, msg := check(t, lukas, c.maelPflanzen, week(2026, 10, 5), true); code != codeFailedPrecondition || msg != "week_not_started" {
		t.Fatalf("week 41 for Mael: %d %s", code, msg)
	}
	if code, msg := check(t, lukas, c.leoTafel, week(2026, 9, 14), true); code != codeFailedPrecondition || msg != "outside_assignment" {
		t.Fatalf("week 38 for Leo: %d %s", code, msg)
	}
	if n := h.count(`SELECT count(*) FROM chore_checks`); n != 2 {
		t.Fatalf("%d checks stored, want 2", n)
	}
}

// @UJ-19.S3
func TestChores_printoutAndFamilyView(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 10, 6, 8))
	lukas, mirjam, sandra, andrea := h.rpcAs(seed.Lukas), h.rpcAs(seed.Mirjam), h.rpcAs(guardian("Mael", "Wyss", 1)), h.rpcAs(seed.Andrea)
	c := keepChores(t, lukas)
	check(t, lukas, c.leoTafel, week(2026, 9, 21), true)
	check(t, lukas, c.maelPflanzen, week(2026, 9, 21), false)

	// The A4 portrait weekly grid of weeks 39–41: one page for the 9 students.
	var grid corev1.ExportChoreGridResponse
	unary(t, lukas, choreService+"ExportChoreGrid", &corev1.ExportChoreGridRequest{ClassId: c.class, FirstWeek: week(2026, 9, 21), LastWeek: week(2026, 10, 5)}, &grid)
	doc := pdftest.Plain(grid.Pdf)
	if !bytes.HasPrefix(doc, []byte("%PDF-1.4")) || bytes.Count(doc, []byte("/Type /Page ")) != 1 || !bytes.Contains(doc, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Fatalf("the grid is no one-page A4 portrait PDF (%d bytes)", len(doc))
	}
	for _, want := range []string{"(Woche 39)", "(Woche 40)", "(Woche 41)", "(Leo K.)", "(Mael W.)", "(Tafel putzen)", "(Pflanzen giessen)",
		"(erledigt)", "(nicht erledigt)", "(offen)"} {
		if !bytes.Contains(doc, []byte(want)) {
			t.Errorf("the grid lacks %s", want)
		}
	}
	var view corev1.GetClassChoresResponse
	unary(t, lukas, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: c.class}, &view)
	if len(view.Students) != 9 {
		t.Fatalf("%d students in the class, want 9", len(view.Students))
	}
	for _, st := range view.Students {
		if !bytes.Contains(doc, pdf.Literal(st.FirstName+" "+string([]rune(st.LastName)[:1])+".")) {
			t.Errorf("the grid lacks %s %s", st.FirstName, st.LastName)
		}
	}

	// Mirjam sees only Leo's chores and checks, Sandra only Mael's.
	if fam := familyChores(t, mirjam); len(fam["Leo"]) != 1 || len(fam["Leo"][0].Checks) != 1 || !fam["Leo"][0].Checks[0].Done || fam["Mael"] != nil {
		t.Fatalf("Mirjam's view: %v", fam)
	}
	if fam := familyChores(t, sandra); len(fam) != 1 || len(fam["Mael"]) != 1 || len(fam["Mael"][0].Checks) != 1 || fam["Mael"][0].Checks[0].Done {
		t.Fatalf("Sandra's view: %v", fam)
	}

	// The secretary reads 3./4. and 5./6. Klasse read-only, without any edit action.
	var classes corev1.ListChoreClassesResponse
	unary(t, andrea, choreService+"ListChoreClasses", &corev1.ListChoreClassesRequest{}, &classes)
	read := 0
	for _, cl := range classes.Classes {
		if cl.Editable {
			t.Fatalf("Andrea may edit %s", cl.Name)
		}
		if cl.Name != seed.Classes[1].Name && cl.Name != seed.Classes[2].Name {
			continue
		}
		var v corev1.GetClassChoresResponse
		unary(t, andrea, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: cl.ClassId}, &v)
		if v.Editable || len(v.Students) != 9 {
			t.Fatalf("Andrea's view of %s: editable %v, %d students", cl.Name, v.Editable, len(v.Students))
		}
		read++
	}
	if read != 2 {
		t.Fatalf("Andrea read %d of the two classes", read)
	}
	if code, _ := andrea.Unary(choreService+"AddChore", &corev1.AddChoreRequest{IdempotencyKey: uuid.New().String(), ClassId: c.class, Name: "Fenster"},
		&corev1.AddChoreResponse{}); code != codePermissionDenied {
		t.Fatalf("Andrea adds a chore: %d", code)
	}
	if code, _ := andrea.Unary(choreService+"SetChoreCheck", &corev1.SetChoreCheckRequest{IdempotencyKey: uuid.New().String(), AssignmentId: c.leoTafel,
		WeekStart: week(2026, 9, 28), Done: true}, &corev1.SetChoreCheckResponse{}); code != codePermissionDenied {
		t.Fatalf("Andrea checks: %d", code)
	}
}

// @UJ-19.S20
func TestChores_aChoreWithChecksIsArchived(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 10, 6, 8))
	lukas := h.rpcAs(seed.Lukas)
	c := keepChores(t, lukas)
	check(t, lukas, c.maelPflanzen, week(2026, 9, 21), false)
	h.quiesce()
	notices := h.count(`SELECT count(*) FROM notifications`)

	var removed corev1.RemoveChoreResponse
	unary(t, lukas, choreService+"RemoveChore", &corev1.RemoveChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: c.pflanzen}, &removed)
	if !removed.Archived || h.count(`SELECT count(*) FROM chores WHERE chore_id = $1::uuid AND archived_at IS NOT NULL`, c.pflanzen) != 1 {
		t.Fatalf("Pflanzen giessen is not archived: %v", &removed)
	}

	// It leaves the active list and stays in the past weeks and in the PDF of that period.
	var view corev1.GetClassChoresResponse
	unary(t, lukas, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: c.class}, &view)
	for _, ch := range view.Chores {
		if ch.Id == c.pflanzen {
			t.Fatal("the archived chore is still in the active list")
		}
	}
	if len(view.Chores) != 2 {
		t.Fatalf("%d active chores, want 2", len(view.Chores))
	}
	found := false
	for _, st := range view.Students {
		for _, a := range st.Assignments {
			if a.Id == c.maelPflanzen && a.ChoreArchived && len(a.Checks) == 1 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("Mael's past weeks lost the archived chore")
	}
	var grid corev1.ExportChoreGridResponse
	unary(t, lukas, choreService+"ExportChoreGrid", &corev1.ExportChoreGridRequest{ClassId: c.class, FirstWeek: week(2026, 9, 21), LastWeek: week(2026, 10, 5)}, &grid)
	if doc := pdftest.Plain(grid.Pdf); !bytes.Contains(doc, []byte("(Pflanzen giessen)")) || !bytes.Contains(doc, []byte("(nicht erledigt)")) {
		t.Fatal("the PDF of the period lost the archived chore")
	}

	// Nobody is told.
	h.quiesce()
	if n := h.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("the archiving wrote %d notices", n-notices)
	}
}

// @UJ-19.E1
func TestChores_onlyTheOwnClassAndTheSchoolAdminForEveryClass(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 9, 21, 8))
	ryser := seed.TeacherNamed("Ryser").Person()
	lukas, daniel, karin := h.rpcAs(seed.Lukas), h.rpcAs(ryser), h.rpcAs(seed.Karin)
	c := keepChores(t, lukas)
	h.quiesce()
	before := h.count(`SELECT count(*) FROM chore_assignments`)
	leoNotices := h.choreNotices(seed.Mirjam.Email)

	// Daniel Ryser, class teacher of 5./6. Klasse, assigns and checks in 3./4. Klasse: refused.
	if code, _ := daniel.Unary(choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: c.znuni, StudentId: c.leo,
		FirstWeek: week(2026, 9, 21), LastWeek: week(2026, 9, 21)}, &corev1.AssignChoreResponse{}); code != codePermissionDenied {
		t.Fatalf("Daniel assigns: %d, want PERMISSION_DENIED", code)
	}
	if code, _ := check(t, daniel, c.leoTafel, week(2026, 9, 21), true); code != codePermissionDenied {
		t.Fatalf("Daniel checks: %d, want PERMISSION_DENIED", code)
	}

	// Lukas assigns Simon Eggenberger of 5./6. Klasse to Tafel putzen: not in the class.
	var simon string
	var classes corev1.ListChoreClassesResponse
	unary(t, karin, choreService+"ListChoreClasses", &corev1.ListChoreClassesRequest{}, &classes)
	var class56 string
	for _, cl := range classes.Classes {
		if cl.Name == seed.Classes[2].Name {
			class56 = cl.ClassId
		}
	}
	var view56 corev1.GetClassChoresResponse
	unary(t, karin, choreService+"GetClassChores", &corev1.GetClassChoresRequest{ClassId: class56}, &view56)
	for _, st := range view56.Students {
		if st.FirstName == "Simon" && st.LastName == "Eggenberger" {
			simon = st.StudentId
		}
	}
	if code, msg := lukas.Unary(choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: c.tafel, StudentId: simon,
		FirstWeek: week(2026, 9, 21), LastWeek: week(2026, 9, 21)}, &corev1.AssignChoreResponse{}); code != codeFailedPrecondition || msg != "not_in_class" {
		t.Fatalf("Lukas assigns Simon: %d %s, want FAILED_PRECONDITION not_in_class", code, msg)
	}
	if n := h.count(`SELECT count(*) FROM chore_assignments`); n != before {
		t.Fatalf("the refused assignments saved %d rows", n-before)
	}

	// The school admin assigns Leo in 3./4. Klasse and Simon in 5./6. Klasse: the family and the class teacher are told.
	unary(t, karin, choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: c.znuni, StudentId: c.leo,
		FirstWeek: week(2026, 9, 21), LastWeek: week(2026, 9, 21)}, &corev1.AssignChoreResponse{})
	var dienst corev1.AddChoreResponse
	unary(t, karin, choreService+"AddChore", &corev1.AddChoreRequest{IdempotencyKey: uuid.New().String(), ClassId: class56, Name: "Tafel putzen"}, &dienst)
	unary(t, karin, choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: dienst.Chore.Id, StudentId: simon,
		FirstWeek: week(2026, 9, 21), LastWeek: week(2026, 9, 21)}, &corev1.AssignChoreResponse{})
	if n := h.choreNotices(seed.Mirjam.Email); n != leoNotices+1 {
		t.Fatalf("Mirjam: %d new notices, want 1", n-leoNotices)
	}
	if n := h.choreNotices(seed.Lukas.Email); n != 1 {
		t.Fatalf("Lukas: %d notices, want 1", n)
	}
	for _, p := range []seed.Person{guardian("Simon", "Eggenberger", 0), guardian("Simon", "Eggenberger", 1), ryser} {
		if n := h.choreNotices(p.Email); n != 1 {
			t.Errorf("%s: %d notices, want 1", p.Email, n)
		}
	}
	if n := h.choreNotices(seed.Karin.Email); n != 0 {
		t.Fatalf("Karin, who made the change, got %d notices", n)
	}
	var list accountv1.ListNotificationsResponse
	unary(t, lukas, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &list)
	if len(list.Notifications) != 1 || list.Notifications[0].What != "Leo Keller hat ein Ämtli: Znüni-Tisch abräumen (Woche 39)" {
		t.Fatalf("Lukas's notices: %v", &list)
	}
}

// @UJ-19.E2
func TestChores_overlappingWeeksNeedAReason(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 9, 21, 8))
	lukas := h.rpcAs(seed.Lukas)
	c := keepChores(t, lukas)
	assign := func(reason string) *corev1.AssignChoreResponse {
		var out corev1.AssignChoreResponse
		unary(t, lukas, choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: c.tafel, StudentId: c.leo,
			FirstWeek: week(2026, 9, 28), LastWeek: week(2026, 10, 5), OverrideReason: reason}, &out)
		return &out
	}
	if out := assign(""); !out.Overlap || out.AssignmentId != "" || h.count(`SELECT count(*) FROM chore_assignments`) != 2 {
		t.Fatalf("the overlap was saved without a reason: %v", out)
	}
	if out := assign("Leo möchte nochmals"); out.Overlap || out.AssignmentId == "" {
		t.Fatalf("the overlap was not saved with a reason: %v", out)
	}
	if n := h.count(`SELECT count(*) FROM chore_assignments WHERE override_reason = 'Leo möchte nochmals'`); n != 1 {
		t.Errorf("%d assignments keep the reason", n)
	}
	if n := h.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'CHORE_OVERLAP' AND reason = 'Leo möchte nochmals'`); n != 1 {
		t.Errorf("%d entries in the audit trail", n)
	}
}

// newest are the texts of the notices of a person, the newest first.
func newest(t *testing.T, rpc *testfx.RPC) []string {
	t.Helper()
	var list accountv1.ListNotificationsResponse
	unary(t, rpc, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &list)
	var out []string
	for _, n := range list.Notifications {
		out = append(out, n.What)
	}
	return out
}

// @UJ-19.E28
func TestChores_whoeverWasToldHearsOfTheEnd(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 9, 21, 8))
	lukas, karin := h.rpcAs(seed.Lukas), h.rpcAs(seed.Karin)
	sandra := h.rpcAs(guardian("Mael", "Wyss", 1))
	c := keepChores(t, lukas)
	h.quiesce()
	before := h.count(`SELECT count(*) FROM notifications`)
	var made corev1.AssignChoreResponse
	unary(t, karin, choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: c.znuni, StudentId: c.mael,
		FirstWeek: week(2026, 10, 5), LastWeek: week(2026, 10, 5)}, &made)
	unary(t, karin, choreService+"RemoveChoreAssignment", &corev1.RemoveChoreAssignmentRequest{IdempotencyKey: uuid.New().String(), AssignmentId: made.AssignmentId},
		&corev1.RemoveChoreAssignmentResponse{})
	h.quiesce()
	for name, x := range map[string]struct {
		rpc *testfx.RPC
		who string
	}{"Sandra": {sandra, "Mael"}, "Lukas": {lukas, "Mael Wyss"}} {
		got := newest(t, x.rpc)
		if len(got) < 2 || got[0] != x.who+": Ämtli Znüni-Tisch abräumen entfernt" || got[1] != x.who+" hat ein Ämtli: Znüni-Tisch abräumen (Woche 41)" {
			t.Errorf("%s reads %q", name, got)
		}
	}
	// Reto is invited and has no login yet: his notices wait for him.
	if n := h.count(`SELECT count(DISTINCT kind) FROM notifications n JOIN users u USING (user_id)
		WHERE n.kind IN ('core.chore_assigned', 'core.chore_removed') AND u.email = $1`, guardian("Mael", "Wyss", 0).Email); n != 2 {
		t.Errorf("%d kinds of notices for Reto, want 2", n)
	}
	if n := h.count(`SELECT count(*) FROM notifications`) - before; n != 6 {
		t.Errorf("%d notices, want two for each of the three", n)
	}
}

// @UJ-19.E29
func TestChores_aStudentWithALoginReadsHerOwn(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	h.setClock(zurich(2026, 9, 21, 8))
	lang := seed.TeacherNamed("Lang").Person()
	petra := h.rpcAs(lang)
	finn := h.rpcAs(seed.Person{Email: seed.PupilNamed("Finn", "Gerber").Email(), FirstName: "Finn", LastName: "Gerber", Roles: authz.RoleStudentOS})
	stream := finn.Open("/schulkern.events.v1.EventService/Subscribe", &eventsv1.SubscribeRequest{})
	if _, ok := finn.Recv(stream, &eventsv1.SubscribeResponse{}); !ok {
		t.Fatal("no first batch")
	}
	class := h.one(`SELECT class_id::text FROM classes WHERE name = 'OS 7/8'`)
	if code, msg := petra.Unary(choreService+"AddChore", &corev1.AddChoreRequest{IdempotencyKey: uuid.New().String(), ClassId: class, Name: strings.Repeat("a", 61)},
		&corev1.AddChoreResponse{}); code != 3 || msg != "name" {
		t.Fatalf("61 characters: %d %s", code, msg)
	}
	var made corev1.AddChoreResponse
	unary(t, petra, choreService+"AddChore", &corev1.AddChoreRequest{IdempotencyKey: uuid.New().String(), ClassId: class, Name: "Tafel putzen"}, &made)
	for _, who := range []string{"Finn", "Lara"} {
		id := h.one(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name IN ('Gerber', 'Wenger')`, who)
		unary(t, petra, choreService+"AssignChore", &corev1.AssignChoreRequest{IdempotencyKey: uuid.New().String(), ChoreId: made.Chore.Id, StudentId: id,
			FirstWeek: week(2026, 10, 5), LastWeek: week(2026, 10, 5)}, &corev1.AssignChoreResponse{})
	}
	h.quiesce()
	for live := false; !live; {
		var batch eventsv1.SubscribeResponse
		if _, ok := finn.Recv(stream, &batch); !ok {
			t.Fatal("Finn's stream ended")
		}
		for _, e := range batch.Events {
			live = live || e.Type == "schulkern.core.v1.ChoresChanged"
		}
	}
	if got := newest(t, finn); len(got) != 1 || got[0] != "Du hast ein Ämtli: Tafel putzen (Woche 41)" {
		t.Errorf("Finn's notices: %q", got)
	}
	if n := h.choreNotices(seed.PupilNamed("Finn", "Gerber").Parents[0].Address(seed.PupilNamed("Finn", "Gerber"))); n != 1 {
		t.Errorf("his guardian has %d notices", n)
	}
	if n := h.choreNotices(lang.Email); n != 0 {
		t.Errorf("Petra, who assigned it, has %d notices", n)
	}
	if fam := familyChores(t, finn); len(fam) != 1 || len(fam["Finn"]) != 1 || fam["Finn"][0].ChoreName != "Tafel putzen" {
		t.Errorf("Finn reads %v", fam)
	}
}
