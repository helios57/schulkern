package comm_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// link makes a guardian also one of another child, with custody.
func (s *site) link(email, student string) {
	s.t.Helper()
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM guardians WHERE user_id = $1::uuid`, s.user(email), student)
}

func (s *site) receipts(id string) *commv1.ReadReceipts {
	s.t.Helper()
	out, err := s.announcements.GetReadReceipts(s.as(lukas), &commv1.GetReadReceiptsRequest{AnnouncementId: id})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.Receipts
}

func (s *site) open(email, id string) {
	s.t.Helper()
	if _, err := s.announcements.MarkAnnouncementRead(s.as(email), &commv1.MarkAnnouncementReadRequest{AnnouncementId: id}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) remind(id string) (*commv1.RemindUnreadResponse, error) {
	return s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: id})
}

func (s *site) decide(email, request string, approve bool, reason string) {
	s.t.Helper()
	if _, err := s.requests.DecideOverrideRequest(s.as(email), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: request, Approve: approve, Reason: reason}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) asked(email string) []*corev1.OverrideRequest {
	s.t.Helper()
	out, err := s.requests.ListOverrideRequests(s.as(email), &corev1.ListOverrideRequestsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.Requests
}

// uploaded is the ID of a file a person uploaded.
func (s *site) uploaded(email, name, body string) string {
	s.t.Helper()
	s.person = s.principal(email)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, comm.FilesPath+"?name="+name, strings.NewReader(body)))
	var out struct{ ID string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.ID == "" {
		s.t.Fatalf("uploading %s: %d %s", name, w.Code, w.Body)
	}
	return out.ID
}

func groupOf(ids ...string) *commv1.Audience {
	return &commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: ids}
}

// UJ-04.E8: two guardians who want different things after the deadline have a request each; the author reads the answers that hold and
// those asked for, and each decision answers the one it belongs to.
func TestLateRegistration_twoGuardiansWantDifferentThings(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	if _, err := s.register(reto, a.Id, mael, true, "", true); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich))
	child, err := s.register(sandra, a.Id, mael, true, "Die Stiefel passen wieder.", false)
	if err != nil || child.State != requested || child.Holds != registered || !child.HoldingAnswers[0] || child.Answers[0] {
		t.Fatalf("Sandra: %v %v", child, err)
	}
	child, err = s.register(reto, a.Id, mael, false, "Er hat Fieber.")
	if err != nil || child.State != requested || child.AsksToCome || len(child.OtherRequests) != 1 || child.OtherRequests[0].ByName != "Sandra Wyss" || !child.OtherRequests[0].AsksToCome {
		t.Fatalf("Reto: %v %v", child, err)
	}
	list := s.asked(lukas)
	if len(list) != 2 || list[0].RequestReason != "Die Stiefel passen wieder." || list[1].RequestReason != "Er hat Fieber." || list[0].CountAfter != 1 || list[1].CountAfter != 0 {
		t.Fatalf("Lukas's requests: %v", list)
	}
	yes, no, none := corev1.AnswerValue_ANSWER_VALUE_YES, corev1.AnswerValue_ANSWER_VALUE_NO, corev1.AnswerValue_ANSWER_VALUE_UNSPECIFIED
	if q := list[0].Answers; len(q) != 1 || q[0].Question != "Braucht Regenstiefel der Schule?" || q[0].Before != yes || q[0].After != no || list[1].Answers[0].After != none {
		t.Errorf("the answers before and after: %v", list)
	}
	rows, _ := s.announcements.ListRegistrations(s.as(lukas), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
	i := slices.IndexFunc(rows.Rows, func(r *commv1.RegistrationRow) bool { return r.StudentId == mael })
	if len(rows.Rows[i].Requests) != 2 || rows.Registered != 1 {
		t.Errorf("Mael's row: %v", rows.Rows[i])
	}

	s.decide(lukas, list[0].Id, true, "Gut.")
	s.last(sandra, "Lukas Meier hat die Anfrage für Mael zu «Herbstwaldausflug» angenommen. Begründung: «Gut.»")
	if got := s.told(reto); slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, "«Gut.»") }) {
		t.Errorf("Reto takes the answer to Sandra for his: %v", got)
	}
	if got, _ := s.read(reto, a.Id); got.Children[0].State != requested || got.Children[0].HoldingAnswers[0] || len(got.Children[0].OtherRequests) != 0 {
		t.Errorf("Reto still waits: %v", got.Children)
	}
	if text := get[string](s, `SELECT before_value || ' → ' || after_value FROM admin_audit_log WHERE action = 'REGISTERED_LATE'`); text != "registered → registered" {
		t.Errorf("the audit row: %s", text)
	}
	s.decide(lukas, list[1].Id, false, "Schade.")
	s.last(reto, "Lukas Meier hat die Anfrage für Mael zu «Herbstwaldausflug» zurückgewiesen. Begründung: «Schade.»")

	// Whoever asks again for something else replaces her request; what holds already needs none.
	if _, err := s.register(sandra, a.Id, mael, false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.register(sandra, a.Id, mael, true, "", true); err != nil {
		t.Fatal(err)
	}
	if list = s.asked(lukas); len(list) != 1 || list[0].CountAfter != 1 {
		t.Errorf("Sandra's last word: %v", list)
	}
	if child, err = s.register(sandra, a.Id, mael, true, "", false); err != nil || child.State != registered || len(s.asked(lukas)) != 0 {
		t.Errorf("what holds: %v %v", child, err)
	}
}

// The author moves the deadline while a request waits: the family answers at once again, and the request is gone.
func TestLateRegistration_theDeadlineIsMoved(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.clock.Set(time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.register(sandra, a.Id, mael, true, "", true); err != nil {
		t.Fatal(err)
	}
	c := s.excursion()
	c.Event.RegisterUntil = day(2026, 10, 5)
	if _, err := s.save(s.as(lukas), a.Id, a.Version, c, false, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.read(sandra, a.Id); got.AfterDeadline || got.Children[0].State != requested || !got.Children[0].MayAnswer {
		t.Fatalf("she may answer: %v", got)
	}
	child, err := s.register(sandra, a.Id, mael, true, "", false)
	if err != nil || child.State != registered || child.Answers[0] || len(s.asked(lukas)) != 0 {
		t.Errorf("%v %v", child, err)
	}
}

// The questions change while a family fills in the form: the answers to the old ones are not taken.
func TestRegister_theQuestionsChanged(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	c := s.excursion()
	c.Event.Questions = []string{"Isst dein Kind Fleisch?"}
	if _, err := s.save(s.as(lukas), a.Id, a.Version, c, false, ""); err != nil {
		t.Fatal(err)
	}
	req := &commv1.RegisterChildRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Coming: true, Answers: []bool{true}, Questions: s.excursion().Event.Questions}
	_, err := s.announcements.RegisterChild(s.as(sandra), req)
	s.want("the old questions", err, codes.Aborted, "stale")
	req.Coming, req.Answers, req.Questions = false, nil, nil
	if _, err := s.announcements.RegisterChild(s.as(sandra), req); err != nil {
		t.Errorf("not coming needs no answers: %v", err)
	}
}

// UJ-11.S5: whoever has two roles sees in each view what belongs to it. Lukas is also the father of Leo.
func TestAnnouncements_theViewOfTheFamily(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, s.user(lukas), s.clock.Now())
	s.link(lukas, leo)
	s.exec(`UPDATE users SET roles = roles | 1 WHERE user_id = $1::uuid`, s.user(lukas))
	staff, parent := corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_GUARDIAN
	a := s.publish(lukas, s.excursion())
	list := func(view corev1.Role) *commv1.ListAnnouncementsResponse {
		t.Helper()
		out, err := s.announcements.ListAnnouncements(s.as(lukas), &commv1.ListAnnouncementsRequest{View: view})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if l := list(staff); !l.MayWrite || len(l.Written) != 1 || len(l.Received) != 0 || len(l.ToDo) != 0 {
		t.Errorf("the view of the teacher: %v", l)
	}
	l := list(parent)
	if l.MayWrite || len(l.Written) != 0 || len(l.Received) != 1 || !l.Received[0].ToDo || l.Received[0].RegisterUntil == nil || len(l.ToDo) != 1 || l.ToDo[0].Children[0].FirstName != "Leo" {
		t.Errorf("the view of the father: %v", l)
	}
	page := func(view corev1.Role) *commv1.Announcement {
		t.Helper()
		out, err := s.announcements.GetAnnouncement(s.as(lukas), &commv1.GetAnnouncementRequest{AnnouncementId: a.Id, View: view})
		if err != nil {
			t.Fatal(err)
		}
		return out.Announcement
	}
	if !page(staff).Manages || page(parent).Manages || !page(parent).Children[0].MayAnswer {
		t.Error("the page follows the view")
	}
	// A role he does not have changes nothing: the office is not his.
	if l := list(corev1.Role_ROLE_SCHOOL_ADMIN); len(l.Written) != 1 || !l.MayWrite {
		t.Errorf("the view of an admin he is not: %v", l)
	}
	// Karin teaches too: in that view she sees and offers what a teacher does, not what the office does.
	s.exec(`UPDATE users SET roles = roles | 4 WHERE user_id = $1::uuid`, s.user(karin))
	admin, err := s.announcements.ListAnnouncements(s.as(karin), &commv1.ListAnnouncementsRequest{View: staff})
	if err != nil || len(admin.Written) != 0 {
		t.Errorf("Karin as a teacher: %v %v", admin, err)
	}
	form, err := s.announcements.GetAnnouncementForm(s.as(karin), &commv1.GetAnnouncementFormRequest{View: staff})
	if err != nil || slices.Contains(form.Kinds, school) {
		t.Errorf("her form as a teacher: %v %v", form, err)
	}
	// A letter to another class is none of the father's, and the school admin's list is empty as a guardian who is none.
	s.publish(karin, letter("Basisstufe", s.klasse("Basisstufe")))
	if l := list(parent); len(l.Received) != 1 {
		t.Errorf("as a father he reads: %v", l.Received)
	}
}

// Zu erledigen is complete however long the list is, and the list says that there is more.
func TestAnnouncements_moreThanAPage(t *testing.T) {
	s := newSite(t)
	s.publish(lukas, s.excursion())
	for i := range 3 {
		s.clock.Advance(time.Minute)
		s.publish(lukas, letter(fmt.Sprintf("Brief %d", i), s.klasse("3./4. Klasse")))
	}
	list := func(email string, limit int32) *commv1.ListAnnouncementsResponse {
		t.Helper()
		out, err := s.announcements.ListAnnouncements(s.as(email), &commv1.ListAnnouncementsRequest{Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	l := list(mirjam, 2)
	if len(l.Received) != 2 || !l.MoreReceived || len(l.ToDo) != 1 || l.ToDo[0].Title != "Herbstwaldausflug" {
		t.Errorf("two of four: %v", l)
	}
	if l := list(mirjam, 4); len(l.Received) != 4 || l.MoreReceived {
		t.Errorf("all four: %v", l)
	}
	if l := list(lukas, 3); len(l.Written) != 3 || !l.MoreWritten {
		t.Errorf("the author's: %v", l)
	}
	if l := list(lukas, 0); len(l.Written) != 4 || l.MoreWritten {
		t.Errorf("without a limit: %v", l)
	}
	// On the last day it is to do, the day after not any more.
	s.clock.Set(time.Date(2026, 10, 2, 23, 0, 0, 0, clock.Zurich))
	if n := len(list(mirjam, 0).ToDo); n != 1 {
		t.Errorf("%d to do on the last day", n)
	}
	s.clock.Set(time.Date(2026, 10, 3, 0, 1, 0, 0, clock.Zurich))
	if n := len(list(mirjam, 0).ToDo); n != 0 {
		t.Errorf("%d to do after the deadline", n)
	}
}

// Half-siblings: Sandra is the mother of Mael with Reto and of Leo with Mirjam (here the other parent). The two others are never one
// household through her, and each is reminded about the own child.
func TestReceipts_halfSiblings(t *testing.T) {
	for _, records := range []bool{false, true} {
		t.Run(fmt.Sprintf("records %v", records), func(t *testing.T) {
			s := newSite(t)
			leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
			s.link(sandra, leo)
			if records {
				s.apart()
				s.exec(`WITH h AS (INSERT INTO households (postal_code, town, country_code) VALUES ('3000', 'Bern', 'CH') RETURNING household_id)
					UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = $1::uuid`, s.user(mirjam))
			}
			a := s.publish(lukas, letter("Brief", groupOf(leo, mael)))
			s.run()
			var rows []string
			for _, h := range s.receipts(a.Id).Households {
				rows = append(rows, strings.Join(h.Guardians, "+")+":"+strings.Join(h.Children, "+"))
			}
			want := "Mirjam Keller+Sandra Wyss:Leo Reto Wyss+Sandra Wyss:Mael"
			if records {
				want = "Mirjam Keller:Leo Sandra Wyss:Leo+Mael Reto Wyss:Mael"
			}
			s.eq("the households", strings.Join(rows, " "), want)
			// Reto opens it: Mirjam's household has still not read it.
			s.open(reto, a.Id)
			out, err := s.remind(a.Id)
			if err != nil || out.Receipts.Read != 1 {
				t.Fatalf("%v %v", out, err)
			}
			s.run()
			reminder := "Erinnerung: «Brief» ist noch nicht gelesen."
			s.last(mirjam, reminder)
			s.last(sandra, reminder)
			s.wantTold(reto, "Neue Mitteilung: «Brief»")
			// Every notice is about a child of the person who gets it.
			if n := get[int](s, `SELECT count(*)::int FROM notifications n WHERE kind = 'comm.reminder' AND NOT EXISTS (
				SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE g.user_id = n.user_id AND sg.student_id = n.subject_id)`); n != 0 {
				t.Errorf("%d reminders about a child of somebody else", n)
			}
			// Once the shared mother has read it, both households have.
			s.open(sandra, a.Id)
			if r := s.receipts(a.Id); !records && r.Read != 2 {
				t.Errorf("after Sandra: %d of %d", r.Read, r.Reachable)
			}
		})
	}
}

// Guardians who were never invited read nothing: they are named without access, not counted and not reminded.
func TestReceipts_withoutAccess(t *testing.T) {
	s := newSite(t)
	s.apart()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE user_id = ANY($1::uuid[])`, []string{s.user(reto)})
	a := s.publish(lukas, letter("Brief", groupOf(leo, mael)))
	s.run()
	r := s.receipts(a.Id)
	i := slices.IndexFunc(r.Households, func(h *commv1.HouseholdReceipt) bool { return slices.Equal(h.WithoutAccess, []string{"Reto Wyss"}) })
	if len(r.Households) != 3 || r.Reachable != 2 || i < 0 || len(r.Households[i].Guardians) != 0 {
		t.Fatalf("the households: %v", r)
	}
	l, _ := s.announcements.ListAnnouncements(s.as(lukas), &commv1.ListAnnouncementsRequest{})
	if l.Written[0].Households != 2 {
		t.Errorf("the list counts %d", l.Written[0].Households)
	}
	out, err := s.remind(a.Id)
	if err != nil || out.Reminded != 2 {
		t.Errorf("reminded: %v %v", out, err)
	}
	s.open(mirjam, a.Id)
	s.open(sandra, a.Id)
	_, err = s.remind(a.Id)
	s.want("only the one without access is left", err, codes.FailedPrecondition, "all_read")
}

// Whom nobody reminds: an event that has passed or was cancelled. The same key twice is one reminder, and whoever opens it at the same
// moment is either reminded or counted, never both lost.
func TestReminder_whenNot(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	c := s.excursion()
	c.Audience, c.Event.Registration, c.Event.RegisterUntil, c.Event.Questions = groupOf(leo, mael), false, nil, nil
	a := s.publish(lukas, c)
	s.run()
	req := &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: a.Id}
	for range 2 {
		if out, err := s.announcements.RemindUnread(s.as(lukas), req); err != nil || out.Reminded != 2 {
			t.Fatalf("%v %v", out, err)
		}
	}
	s.run()
	reminders := `SELECT count(*)::int FROM notifications WHERE kind = 'comm.reminder' AND user_id = $1::uuid`
	if n := get[int](s, reminders, s.user(mirjam)); n != 1 {
		t.Errorf("the same key twice: %d reminders", n)
	}
	// Mirjam opens it while Lukas reminds, and before the job runs: she is not reminded any more.
	var wg sync.WaitGroup
	wg.Go(func() { s.open(mirjam, a.Id) })
	wg.Go(func() {
		if _, err := s.remind(a.Id); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	s.run()
	if n := get[int](s, reminders, s.user(mirjam)); n != 1 || s.receipts(a.Id).Read != 1 {
		t.Errorf("reading and reminding at once: %d reminders, %d read", n, s.receipts(a.Id).Read)
	}
	if n := get[int](s, reminders, s.user(sandra)); n != 2 {
		t.Errorf("Sandra has %d reminders", n)
	}
	// The event is cancelled before the job of a reminder runs: only the cancellation goes out.
	if _, err := s.remind(a.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: a.Version}); err != nil {
		t.Fatal(err)
	}
	s.run()
	if n := get[int](s, reminders, s.user(sandra)); n != 2 {
		t.Errorf("Sandra is reminded of a cancelled event: %d", n)
	}
	s.last(sandra, "Mael: «Herbstwaldausflug» ist abgesagt.")
	_, err := s.remind(a.Id)
	s.want("a cancelled event", err, codes.FailedPrecondition, "not_published")
	b := s.publish(lukas, c)
	s.clock.Set(time.Date(2026, 10, 7, 0, 0, 0, 0, clock.Zurich))
	_, err = s.remind(b.Id)
	s.want("the day after", err, codes.FailedPrecondition, "over")
}

// REQ-CUST-COMM-001: an event that is still to come reaches a child who joins the group later, with a notice; a letter does not. The
// family of a child who has left is told nothing any more, unless the child is registered.
func TestFollow_theGroupChanges(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	const father = "marco.aeschlimann@example.ch"
	move := func(student, class string) {
		s.t.Helper()
		s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid AND active_period @> $3::date`, student, s.class(class), s.clock.Now().In(clock.Zurich).Format(time.DateOnly))
	}
	event, brief := s.publish(lukas, s.excursion()), s.publish(lukas, letter("Brief", s.klasse("3./4. Klasse")))
	if _, err := s.register(mirjam, event.Id, leo, true, "", false); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.wantTold(father)
	// Ben comes to the class; Leo, registered, and Mael leave it.
	move(ben, "3./4. Klasse")
	move(leo, "Basisstufe")
	move(mael, "Basisstufe")
	s.run()
	s.wantTold(father) // not at once, in the morning
	s.clock.Set(time.Date(2026, 9, 22, 5, 0, 0, 0, clock.Zurich))
	s.run()
	s.wantTold(father, "Neuer Anlass am 06.10.2026: «Herbstwaldausflug». Anmelden bis 02.10.2026.")
	if got, err := s.read(father, event.Id); err != nil || !got.Children[0].MayAnswer || got.AfterDeadline {
		t.Errorf("Ben's father: %v %v", got, err)
	}
	_, err := s.read(father, brief.Id)
	s.want("the letter", err, codes.NotFound, "announcement")
	if got, err := s.read(sandra, event.Id); err != nil || got.Children[0].MayAnswer {
		t.Errorf("Mael's family still reads it and answers no more: %v %v", got, err)
	}
	_, err = s.register(sandra, event.Id, mael, true, "", true)
	s.want("Mael is registered", err, codes.PermissionDenied, "student")
	rows, _ := s.announcements.ListRegistrations(s.as(lukas), &commv1.ListRegistrationsRequest{AnnouncementId: event.Id})
	if len(rows.Rows) != 9 { // nine before, with Ben and without Mael
		t.Errorf("%d rows", len(rows.Rows))
	}
	s.clock.Advance(24 * time.Hour)
	s.run() // the next morning tells nobody again
	c := s.excursion()
	c.Event.StartsAt = "09:00"
	event, _ = s.read(lukas, event.Id)
	if event, err = s.save(s.as(lukas), event.Id, event.Version, c, false, ""); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.last(mirjam, "Leo: «Herbstwaldausflug» wurde geändert. Beginn: 08:30 → 09:00")
	if n := len(s.told(father)); n != 1 {
		t.Errorf("Ben's father has %d notices", n)
	}
	// Leo leaves the school: his family hears nothing of the cancellation, and of no reminder of the letter.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-23') WHERE student_id = $1::uuid`, leo)
	before := s.told(mirjam)
	if _, err := s.remind(brief.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: event.Id, Version: event.Version}); err != nil {
		t.Fatal(err)
	}
	s.run()
	if after := s.told(mirjam); !slices.Equal(after, before) {
		t.Errorf("Leo's family was told %v", after[len(before):])
	}
	// A letter follows the school, not the class: Mael is still reminded.
	s.last(sandra, "Erinnerung: «Brief» ist noch nicht gelesen.")
	// The morning after its day the event is not looked at any more.
	s.clock.Set(time.Date(2026, 10, 9, 6, 0, 0, 0, clock.Zurich))
	s.run()
	if n := get[int](s, `SELECT count(*)::int FROM background_jobs WHERE kind = 'comm.follow' AND status = 'QUEUED'`); n != 0 {
		t.Errorf("%d looks are left", n)
	}
}

// Between two school years nobody has left, and an event with a passed day that gets a new one tells everybody.
func TestFollow_theSummerAndANewDay(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 6, 1, 9, 0, 0, 0, clock.Zurich))
	s.exec(`UPDATE academic_years SET period = daterange('2025-08-18', '2026-07-04') WHERE period @> '2026-09-21'::date`)
	s.exec(`UPDATE student_enrollments SET active_period = '[2025-08-18,2026-07-04)' WHERE active_period @> '2026-09-21'::date`)
	s.exec(`UPDATE student_guardians SET valid_period = '[2025-08-18,)'`)
	c := s.excursion()
	c.Event.Day, c.Event.RegisterUntil = day(2026, 6, 20), day(2026, 6, 15)
	a := s.publish(lukas, c)
	s.run()
	told := len(s.told(mirjam))
	s.clock.Set(time.Date(2026, 7, 5, 9, 0, 0, 0, clock.Zurich))
	s.run()
	c.Event.Day, c.Event.RegisterUntil = day(2026, 7, 10), day(2026, 7, 8)
	if _, err := s.save(s.as(lukas), a.Id, a.Version, c, false, "Wir holen ihn nach."); err != nil {
		t.Fatal(err)
	}
	s.run()
	// Nobody had registered: a change of a day that has not passed would tell nobody, this one tells everybody.
	if got := s.told(mirjam); len(got) != told+1 || !strings.Contains(got[len(got)-1], "20.06.2026 → 10.07.2026") {
		t.Errorf("Mirjam was told %v", got)
	}
}

// A draft of a teacher, opened by the school admin: the coachees are the teacher's, and a child who can no longer be chosen is named.
func TestDraft_ofATeacherForTheAdmin(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a, err := s.save(s.as(lukas), "", 0, letter("Coachees", &commv1.Audience{Kind: coaches}), false, "")
	if err != nil {
		t.Fatal(err)
	}
	count := func(email, id string, to *commv1.Audience) (*commv1.CountAudienceResponse, error) {
		return s.announcements.CountAudience(s.as(email), &commv1.CountAudienceRequest{Audience: to, AnnouncementId: id})
	}
	own, err := count(lukas, "", &commv1.Audience{Kind: coaches})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := count(karin, a.Id, &commv1.Audience{Kind: coaches}); err != nil || got.Students != own.Students {
		t.Errorf("the admin counts %v %v, the teacher %v", got, err, own)
	}
	_, err = count(hofer, a.Id, &commv1.Audience{Kind: coaches})
	s.want("another teacher", err, codes.PermissionDenied, "announcement")
	_, err = count(karin, key(), &commv1.Audience{Kind: coaches})
	s.want("no draft", err, codes.NotFound, "announcement")
	if a, err = s.save(s.as(karin), a.Id, a.Version, letter("Coachees", &commv1.Audience{Kind: coaches}), true, ""); err != nil || a.AuthorName != "Lukas Meier" {
		t.Errorf("the admin publishes it: %v %v", a, err)
	}

	g, err := s.save(s.as(lukas), "", 0, letter("Gruppe", groupOf(leo, mael)), false, "")
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-20') WHERE student_id = $1::uuid`, leo)
	got, err := s.read(lukas, g.Id)
	if err != nil || len(got.Group) != 2 || got.Group[0].Name != "Leo Keller" || got.Group[0].ClassName != "" || got.Group[1].ClassName != "3./4. Klasse" {
		t.Errorf("the group: %v %v", got, err)
	}
}

// A removed file goes from the store once nothing shows it any more; the same file on another announcement keeps it.
func TestAttachments_theFileGoesWithTheLastRecord(t *testing.T) {
	s := newSite(t)
	const pdf = "%PDF-1.4 Packliste"
	id := func() string { t.Helper(); return s.uploaded(lukas, "Packliste.pdf", pdf) }
	sha := func() string { return get[string](s, `SELECT DISTINCT sha256 FROM announcement_attachments`) }
	stored := func(key string) bool { _, err := s.blobs.Get(key); return err == nil }
	one, two := letter("Eins", s.klasse("3./4. Klasse")), letter("Zwei", s.klasse("3./4. Klasse"))
	one.AttachmentIds, two.AttachmentIds = []string{id()}, []string{id()}
	a, b := s.publish(lukas, one), s.publish(lukas, two)
	file := sha()
	one.AttachmentIds = nil
	if _, err := s.save(s.as(lukas), a.Id, a.Version, one, false, ""); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(blob.Grace)
	s.run()
	if !stored(file) {
		t.Fatal("the other announcement still shows it")
	}
	two.AttachmentIds = nil
	if _, err := s.save(s.as(lukas), b.Id, b.Version, two, false, ""); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(blob.Grace)
	s.run()
	if stored(file) {
		t.Error("nothing shows it any more")
	}
	// A deleted draft and a file nobody saved for a day take theirs along.
	three := letter("Drei", s.klasse("3./4. Klasse"))
	three.AttachmentIds = []string{id()}
	d, err := s.save(s.as(lukas), "", 0, three, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.announcements.DeleteAnnouncement(s.as(lukas), &commv1.DeleteAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: d.Id, Version: d.Version}); err != nil {
		t.Fatal(err)
	}
	s.clock.Advance(blob.Grace)
	s.run()
	if stored(file) {
		t.Error("the file of a deleted draft")
	}
	id()
	s.clock.Advance(25 * time.Hour)
	s.uploaded(lukas, "Andere.pdf", "%PDF-1.4 Andere")
	s.clock.Advance(blob.Grace)
	s.run()
	if stored(file) {
		t.Error("the file nobody saved")
	}
	if err := comm.FileJob(s.pool, s.clock, nil); err != nil {
		t.Errorf("without a store there is nothing to clean up: %v", err)
	}
	if err := comm.FollowJob(s.pool, s.clock, []byte{0xff}); err != nil {
		t.Errorf("a payload that cannot be read ends the job: %v", err)
	}
	s.pool.Close()
	if err := comm.FollowJob(s.pool, s.clock, comm.StringPayload(a.Id)); err == nil {
		t.Error("without a database the look runs again")
	}
	if err := comm.FileJob(s.pool, s.clock, s.blobs); err == nil {
		t.Error("without a database the clean-up runs again")
	}
}
