package comm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	classes = commv1.AudienceKind_AUDIENCE_KIND_CLASSES
	inGroup = commv1.AudienceKind_AUDIENCE_KIND_GROUP
	school  = commv1.AudienceKind_AUDIENCE_KIND_SCHOOL
	levels  = commv1.AudienceKind_AUDIENCE_KIND_LEVELS
	coaches = commv1.AudienceKind_AUDIENCE_KIND_COACHEES

	open       = commv1.RegistrationState_REGISTRATION_STATE_OPEN
	registered = commv1.RegistrationState_REGISTRATION_STATE_REGISTERED
	notComing  = commv1.RegistrationState_REGISTRATION_STATE_NOT_COMING
	requested  = commv1.RegistrationState_REGISTRATION_STATE_REQUESTED
)

// excursion is the event of UJ-04.S1 for a class.
func (s *site) excursion() *commv1.AnnouncementContent {
	return &commv1.AnnouncementContent{
		Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_EVENT, Title: "Herbstwaldausflug", Text: "Wir verbringen einen Tag im Wald.",
		Audience: &commv1.Audience{Kind: classes, Ids: []string{s.class("3./4. Klasse")}},
		Event: &commv1.EventDetails{Day: day(2026, 10, 6), StartsAt: "08:30", EndsAt: "15:30", Place: "Haupteingang", Registration: true,
			RegisterUntil: day(2026, 10, 2), Questions: []string{"Braucht Regenstiefel der Schule?"}},
	}
}

func letter(title string, to *commv1.Audience) *commv1.AnnouncementContent {
	return &commv1.AnnouncementContent{Kind: commv1.AnnouncementKind_ANNOUNCEMENT_KIND_LETTER, Title: title, Text: "Text.", Audience: to}
}

func (s *site) save(ctx context.Context, id string, version int64, c *commv1.AnnouncementContent, publish bool, message string) (*commv1.Announcement, error) {
	out, err := s.announcements.SaveAnnouncement(ctx, &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: id, Version: version, Content: c, Publish: publish, Message: message})
	return out.GetAnnouncement(), err
}

func (s *site) publish(email string, c *commv1.AnnouncementContent) *commv1.Announcement {
	s.t.Helper()
	a, err := s.save(s.as(email), "", 0, c, true, "")
	if err != nil {
		s.t.Fatal(err)
	}
	return a
}

func (s *site) register(email, id, student string, coming bool, message string, answers ...bool) (*commv1.ChildRegistration, error) {
	req := &commv1.RegisterChildRequest{IdempotencyKey: key(), AnnouncementId: id, StudentId: student, Coming: coming, Answers: answers, Message: message}
	if coming {
		req.Questions = get[[]string](s, `SELECT questions FROM announcements WHERE announcement_id = $1::uuid`, id)
	}
	out, err := s.announcements.RegisterChild(s.as(email), req)
	return out.GetChild(), err
}

func (s *site) read(email, id string) (*commv1.Announcement, error) {
	out, err := s.announcements.GetAnnouncement(s.as(email), &commv1.GetAnnouncementRequest{AnnouncementId: id})
	return out.GetAnnouncement(), err
}

func (s *site) events(student string) []string {
	s.t.Helper()
	var out []string
	z := s.clock.Now().In(clock.Zurich)
	today := time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC)
	list, err := comm.CalendarSource{}.StudentEvents(context.Background(), s.pool, ical.Asked{From: today, Today: today}, student)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, e := range list {
		out = append(out, e.Start.Format("02.01. 15:04")+"–"+e.End.Format("15:04")+" "+e.Summary+" @ "+e.Location)
	}
	return out
}

// UJ-04.S1: an event for a class with a registration, live for the families, in the calendars, and the list of the registrations.
func TestEvent_isPublishedAndTheFamiliesRegister(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	if a.State != commv1.AnnouncementState_ANNOUNCEMENT_STATE_PUBLISHED || !a.Manages || a.AudienceNames[0] != "3./4. Klasse" || s.woken.Load() == 0 {
		t.Fatalf("published: %v", a)
	}
	s.run()
	for _, who := range []string{mirjam, reto, sandra} {
		s.wantTold(who, "Neuer Anlass am 06.10.2026: «Herbstwaldausflug». Anmelden bis 02.10.2026.")
	}
	if got := s.told(lukas); len(got) != 0 {
		t.Errorf("the author was told: %v", got)
	}
	if got := s.events(leo); !slices.Equal(got, []string{"06.10. 08:30–15:30 Herbstwaldausflug @ Haupteingang"}) || !slices.Equal(got, s.events(mael)) {
		t.Errorf("the calendars: %v, %v", got, s.events(mael))
	}

	list, err := s.announcements.ListAnnouncements(s.as(mirjam), &commv1.ListAnnouncementsRequest{})
	if err != nil || len(list.Received) != 1 || !list.Received[0].ToDo || list.MayWrite || len(list.Written) != 0 {
		t.Fatalf("Mirjam's list: %v %v", list, err)
	}
	child, err := s.register(mirjam, a.Id, leo, true, "", false)
	if err != nil || child.State != registered || child.ByName != "Mirjam Keller" {
		t.Fatalf("registering: %v %v", child, err)
	}
	if list, _ = s.announcements.ListAnnouncements(s.as(mirjam), &commv1.ListAnnouncementsRequest{}); list.Received[0].ToDo {
		t.Error("the answered event is still to do")
	}
	rows, err := s.announcements.ListRegistrations(s.as(lukas), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
	if err != nil || len(rows.Rows) != 9 || rows.Registered != 1 || rows.Requests != 0 {
		t.Fatalf("the registrations: %v %v", rows, err)
	}
	if r := rows.Rows[0]; r.Name != "Leo Keller" || r.State != registered || r.Answers[0] || rows.Rows[1].State != open {
		t.Errorf("Leo's row: %v", rows.Rows[:2])
	}
	// Signed off, he leaves the calendar; and back on it within the deadline.
	if child, err = s.register(mirjam, a.Id, leo, false, ""); err != nil || child.State != notComing || len(s.events(leo)) != 0 {
		t.Errorf("signing off: %v %v, calendar %v", child, err, s.events(leo))
	}
	// The registration in time tells nobody.
	s.run()
	s.wantTold(lukas)

	mine, err := s.announcements.ListAnnouncements(s.as(lukas), &commv1.ListAnnouncementsRequest{})
	if err != nil || len(mine.Written) != 1 || mine.Written[0].Students != 9 || mine.Written[0].Registered != 0 || len(mine.Received) != 0 {
		t.Errorf("Lukas's list: %v %v", mine, err)
	}
	file, err := s.announcements.ExportRegistrations(s.as(lukas), &commv1.ExportRegistrationsRequest{AnnouncementId: a.Id})
	if err != nil || file.FileName != "anmeldungen-2026-09-21.csv" ||
		!strings.Contains(string(file.Data), "Kind,Klasse,Stand,Braucht Regenstiefel der Schule?,Von,Am,Ausnahme nach der Frist\nLeo Keller,3./4. Klasse,Kommt nicht,,Mirjam Keller,21.09.2026 10:12,\n") {
		t.Errorf("the file: %q %v", file.GetData(), err)
	}
}

// UJ-04.E8: the last day of the deadline still counts; a day later the registration is a request to the author.
func TestLateRegistration_goesToTheAuthor(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.run()
	s.clock.Set(time.Date(2026, 10, 2, 23, 30, 0, 0, clock.Zurich))
	if child, err := s.register(mirjam, a.Id, leo, true, "", false); err != nil || child.State != registered {
		t.Fatalf("on the last day: %v %v", child, err)
	}
	s.clock.Set(time.Date(2026, 10, 3, 0, 5, 0, 0, clock.Zurich))
	if got := s.events(mael); len(got) != 0 {
		t.Errorf("Mael, not registered, has the event after the deadline: %v", got)
	}
	child, err := s.register(sandra, a.Id, mael, true, "Wir haben den Brief erst heute gesehen.", true)
	if err != nil || child.State != requested || !child.OwnRequest || !child.AsksToCome || !child.Answers[0] {
		t.Fatalf("after the deadline: %v %v", child, err)
	}
	// Reto asks for the same: one request, and he is told the decision too.
	if child, err = s.register(reto, a.Id, mael, true, "", true); err != nil || child.ByName != "Sandra Wyss, Reto Wyss" || !child.OwnRequest {
		t.Fatalf("Reto: %v %v", child, err)
	}
	s.wantTold(lukas, "Sandra Wyss fragt nach der Anmeldefrist an: Mael Wyss, «Herbstwaldausflug». Nachricht: «Wir haben den Brief erst heute gesehen.»")
	list, err := s.requests.ListOverrideRequests(s.as(lukas), &corev1.ListOverrideRequestsRequest{})
	if err != nil || len(list.Requests) != 1 {
		t.Fatalf("Lukas's requests: %v %v", list, err)
	}
	r := list.Requests[0]
	if r.OwnerRole != corev1.OwnerRole_OWNER_ROLE_AUTHOR || r.OwnerNames[0] != "Lukas Meier" || r.CountBefore != 1 || r.CountAfter != 2 || r.Warnings[0] != comm.WarnDeadline {
		t.Errorf("the request: %v", r)
	}
	decide := func(email, id string, approve bool, reason string) error {
		_, err := s.requests.DecideOverrideRequest(s.as(email), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: id, Approve: approve, Reason: reason})
		return err
	}
	s.want("another teacher decides", decide(hofer, r.Id, true, "Ja"), codes.PermissionDenied, "owner")
	s.want("the secretary decides a teacher's event", decide(andrea, r.Id, true, "Ja"), codes.PermissionDenied, "owner")
	if err := decide(lukas, r.Id, true, "Es hat noch Platz im Bus."); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.announcements.ListRegistrations(s.as(lukas), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
	i := slices.IndexFunc(rows.Rows, func(r *commv1.RegistrationRow) bool { return r.StudentId == mael })
	if x := rows.Rows[i]; x.State != registered || x.ExceptionReason != "Es hat noch Platz im Bus." || x.ByName != "Sandra Wyss" || rows.Requests != 0 {
		t.Errorf("Mael on the list: %v", x)
	}
	if n := get[int](s, `SELECT count(*) FROM admin_audit_log WHERE action = 'REGISTERED_LATE' AND subject_id = $1::uuid AND override AND reason = 'Es hat noch Platz im Bus.'`, mael); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	approved := "Lukas Meier hat die Anfrage für Mael zu «Herbstwaldausflug» angenommen. Begründung: «Es hat noch Platz im Bus.»"
	for _, who := range []string{sandra, reto} {
		if got := s.told(who); len(got) != 2 || got[1] != approved {
			t.Errorf("%s was told %v", who, got)
		}
	}
	// Leo is signed off after the deadline: a request again, declined; the other guardian hears it even when only one asked.
	if child, err = s.register(sandra, a.Id, mael, false, ""); err != nil || child.State != requested || child.AsksToCome {
		t.Fatalf("signing off late: %v %v", child, err)
	}
	list, _ = s.requests.ListOverrideRequests(s.as(lukas), &corev1.ListOverrideRequestsRequest{})
	if err := decide(lukas, list.Requests[0].Id, false, "Der Bus ist bestellt."); err != nil {
		t.Fatal(err)
	}
	declined := "Lukas Meier hat die Anfrage für Mael zu «Herbstwaldausflug» zurückgewiesen. Begründung: «Der Bus ist bestellt.»"
	for _, who := range []string{sandra, reto} {
		if got := s.told(who); len(got) != 3 || got[2] != declined {
			t.Errorf("%s was told %v", who, got)
		}
	}
	got, _ := s.read(sandra, a.Id)
	if got.Children[0].State != registered || !got.AfterDeadline {
		t.Errorf("Mael after the refusal: %v", got.Children)
	}
	// Taken back before it is decided.
	if _, err := s.register(sandra, a.Id, mael, false, ""); err != nil {
		t.Fatal(err)
	}
	back := func(email string) error {
		_, err := s.announcements.WithdrawRequest(s.as(email), &commv1.WithdrawRequestRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael})
		return err
	}
	s.want("Reto takes back Sandra's request", back(reto), codes.FailedPrecondition, "decided")
	if err := back(sandra); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.read(sandra, a.Id); got.Children[0].State != registered {
		t.Errorf("after taking it back: %v", got.Children)
	}
	s.want("a second time", back(sandra), codes.FailedPrecondition, "decided")
	// The same answer again changes nothing and asks nobody.
	if child, err := s.register(sandra, a.Id, mael, true, "", true); err != nil || child.State != registered {
		t.Errorf("the same answer: %v %v", child, err)
	}
	s.clock.Set(time.Date(2026, 10, 7, 8, 0, 0, 0, clock.Zurich))
	_, err = s.register(sandra, a.Id, mael, false, "")
	s.want("after the event", err, codes.FailedPrecondition, "over")
}

// Who reads and who writes (PROFILES §3, *Announcements* and *Register a child for an event*), with the deny rows.
func TestAnnouncements_rights(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	s.graf(mael)
	a := s.publish(lukas, s.excursion())
	s.run()

	// Daniel, information-only: he reads it, is not told, and registers nobody.
	s.wantTold(daniel)
	got, err := s.read(daniel, a.Id)
	if err != nil || got.Children[0].MayAnswer || got.Children[0].State != open || got.Manages {
		t.Errorf("Daniel reads: %v %v", got, err)
	}
	_, err = s.register(daniel, a.Id, mael, true, "", true)
	s.want("Daniel registers", err, codes.PermissionDenied, "student")
	list, _ := s.announcements.ListAnnouncements(s.as(daniel), &commv1.ListAnnouncementsRequest{})
	if len(list.Received) != 1 || list.Received[0].ToDo {
		t.Errorf("Daniel's list: %v", list)
	}

	// A family of another class and another teacher: it does not exist for them.
	for _, who := range []string{"daniela.aeschlimann@example.ch", nora, hofer} {
		_, err := s.read(who, a.Id)
		s.want(who+" reads", err, codes.NotFound, "announcement")
	}
	_, err = s.register("daniela.aeschlimann@example.ch", a.Id, ben, true, "", true)
	s.want("a family outside registers", err, codes.NotFound, "announcement")
	_, err = s.register(mirjam, a.Id, mael, true, "", true)
	s.want("a child of others", err, codes.PermissionDenied, "student")
	_, err = s.register(mirjam, a.Id, "x", true, "", true)
	s.want("no child", err, codes.PermissionDenied, "student")
	_, err = s.register(mirjam, a.Id, leo, true, "")
	s.want("without answers", err, codes.InvalidArgument, "answers")

	// The office reads what others wrote, without the counters; only the author and the school admin have those.
	office, err := s.read(andrea, a.Id)
	if err != nil || office.Manages || len(office.Content.Audience.Ids) != 0 {
		t.Errorf("Andrea reads: %v %v", office, err)
	}
	for _, who := range []string{andrea, hofer} {
		_, err := s.announcements.ListRegistrations(s.as(who), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id})
		s.want(who+" lists", err, codes.PermissionDenied, "announcement")
		_, err = s.announcements.ExportRegistrations(s.as(who), &commv1.ExportRegistrationsRequest{AnnouncementId: a.Id})
		s.want(who+" exports", err, codes.PermissionDenied, "announcement")
		_, err = s.save(s.as(who), a.Id, a.Version, s.excursion(), false, "")
		s.want(who+" changes", err, codes.PermissionDenied, "announcement")
		_, err = s.announcements.CancelAnnouncement(s.as(who), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: a.Version})
		s.want(who+" cancels", err, codes.PermissionDenied, "announcement")
	}
	if rows, err := s.announcements.ListRegistrations(s.as(karin), &commv1.ListRegistrationsRequest{AnnouncementId: a.Id}); err != nil || len(rows.Rows) != 9 {
		t.Errorf("Karin lists: %v %v", rows, err)
	}

	// Whom a teacher writes to: her class, her coachees, a group of these; the office anyone.
	other := s.class("Basisstufe")
	level := get[string](s, `SELECT level_id::text FROM school_levels WHERE 5 BETWEEN grade_from AND grade_to`)
	pupils := get[int32](s, `SELECT count(*) FROM student_enrollments e JOIN school_levels l ON e.grade BETWEEN l.grade_from AND l.grade_to WHERE l.level_id = $1::uuid`, level)
	for _, c := range []struct {
		who  string
		to   *commv1.Audience
		code codes.Code
		msg  string
		n    int32
	}{
		{lukas, &commv1.Audience{Kind: classes, Ids: []string{s.class("3./4. Klasse")}}, codes.OK, "", 9},
		{lukas, &commv1.Audience{Kind: coaches}, codes.OK, "", 10},
		{lukas, &commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: []string{leo, mael, leo}}, codes.OK, "", 2},
		{lukas, &commv1.Audience{Kind: classes, Ids: []string{other}}, codes.PermissionDenied, "audience", 0},
		{lukas, &commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: []string{leo, ben}}, codes.PermissionDenied, "audience", 0},
		{lukas, &commv1.Audience{Kind: school}, codes.PermissionDenied, "audience", 0},
		{lukas, &commv1.Audience{Kind: levels, Ids: []string{level}}, codes.PermissionDenied, "audience", 0},
		{andrea, &commv1.Audience{Kind: school}, codes.OK, "", 55},
		{andrea, &commv1.Audience{Kind: levels, Ids: []string{level}}, codes.OK, "", pupils},
		{andrea, &commv1.Audience{Kind: coaches}, codes.PermissionDenied, "audience", 0},
		{andrea, &commv1.Audience{Kind: classes}, codes.InvalidArgument, "audience", 0},
		{andrea, &commv1.Audience{Kind: classes, Ids: []string{"x"}}, codes.InvalidArgument, "audience", 0},
		{andrea, &commv1.Audience{Kind: classes, Ids: []string{level}}, codes.InvalidArgument, "audience", 0},
		{andrea, &commv1.Audience{Kind: inGroup, Ids: []string{leo}}, codes.InvalidArgument, "group_name", 0},
		{andrea, nil, codes.InvalidArgument, "audience", 0},
	} {
		out, err := s.announcements.CountAudience(s.as(c.who), &commv1.CountAudienceRequest{Audience: c.to})
		s.want(c.who+" to "+c.to.String(), err, c.code, c.msg)
		if err == nil && out.Students != c.n {
			t.Errorf("%s to %v reaches %d, want %d", c.who, c.to, out.Students, c.n)
		}
	}
	// Households: Leo's is one, Mael's parents are one without an address and two with one each.
	waldgruppe := &commv1.CountAudienceRequest{Audience: &commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: []string{leo, mael}}}
	if out, _ := s.announcements.CountAudience(s.as(lukas), waldgruppe); out.Households != 2 {
		t.Errorf("%d households without addresses", out.Households)
	}
	s.apart()
	if out, _ := s.announcements.CountAudience(s.as(lukas), waldgruppe); out.Households != 3 {
		t.Errorf("%d households with separated parents", out.Households)
	}
	form, err := s.announcements.GetAnnouncementForm(s.as(lukas), &commv1.GetAnnouncementFormRequest{})
	if err != nil || !slices.Equal(form.Kinds, []commv1.AudienceKind{classes, coaches, inGroup}) || len(form.Classes) != 1 || len(form.Levels) != 0 || len(form.Students) != 17 || form.AttachmentMaxMb != 10 {
		t.Errorf("Lukas's form: %v %v (%d students)", form.GetKinds(), err, len(form.GetStudents()))
	}
	form, err = s.announcements.GetAnnouncementForm(s.as(andrea), &commv1.GetAnnouncementFormRequest{})
	if err != nil || !slices.Equal(form.Kinds, []commv1.AudienceKind{school, levels, classes, inGroup}) || len(form.Classes) != 5 || len(form.Students) != 55 {
		t.Errorf("Andrea's form: %v %v", form.GetKinds(), err)
	}
	if _, err := s.announcements.ListAnnouncements(context.Background(), &commv1.ListAnnouncementsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// Drafts, the checks of the form, two people who edit the same announcement, and the deletion.
func TestDraft_isCheckedChangedAndDeleted(t *testing.T) {
	s := newSite(t)
	ctx := s.as(lukas)
	c := s.excursion()
	c.Title, c.Text = "  Herbst\u202ewald\tausflug ", "Zeile 1\r\nhttps://example.ch/karte\x00\n"
	a, err := s.save(ctx, "", 0, c, false, "")
	if err != nil || a.Content.Title != "Herbstwald ausflug" || a.Content.Text != "Zeile 1\nhttps://example.ch/karte" || a.State != commv1.AnnouncementState_ANNOUNCEMENT_STATE_DRAFT {
		t.Fatalf("a draft: %v %v", a, err)
	}
	for _, who := range []string{mirjam, andrea, hofer} {
		_, err := s.read(who, a.Id)
		s.want(who+" reads a draft", err, codes.NotFound, "announcement")
	}
	if _, err := s.read(karin, a.Id); err != nil {
		t.Errorf("the school admin reads a draft: %v", err)
	}
	s.run()
	s.wantTold(mirjam)

	bad := func(field string, change func(c *commv1.AnnouncementContent)) {
		t.Helper()
		c := s.excursion()
		change(c)
		_, err := s.save(ctx, a.Id, a.Version, c, true, "")
		s.want(field, err, codes.InvalidArgument, field)
	}
	bad("title", func(c *commv1.AnnouncementContent) { c.Title = " \n" })
	bad("title", func(c *commv1.AnnouncementContent) { c.Title = strings.Repeat("ä", 121) })
	bad("text", func(c *commv1.AnnouncementContent) { c.Text = strings.Repeat("ä", 5001) })
	bad("kind", func(c *commv1.AnnouncementContent) { c.Event = nil })
	bad("day", func(c *commv1.AnnouncementContent) { c.Event.Day = day(2026, 9, 31) })
	bad("day", func(c *commv1.AnnouncementContent) {
		c.Event.Day, c.Event.RegisterUntil = day(2026, 9, 20), day(2026, 9, 20)
	})
	bad("times", func(c *commv1.AnnouncementContent) { c.Event.EndsAt = "08:30" })
	bad("times", func(c *commv1.AnnouncementContent) { c.Event.StartsAt = "8:30" })
	bad("place", func(c *commv1.AnnouncementContent) { c.Event.Place = strings.Repeat("x", 121) })
	bad("register_until", func(c *commv1.AnnouncementContent) { c.Event.RegisterUntil = day(2026, 10, 7) })
	bad("register_until", func(c *commv1.AnnouncementContent) { c.Event.RegisterUntil = day(2026, 9, 20) })
	bad("questions", func(c *commv1.AnnouncementContent) { c.Event.Questions = []string{" "} })
	bad("attachments", func(c *commv1.AnnouncementContent) { c.AttachmentIds = []string{"x"} })
	bad("attachments", func(c *commv1.AnnouncementContent) { c.AttachmentIds = []string{key()} })
	_, err = s.save(ctx, a.Id, a.Version, c, false, strings.Repeat("x", 501))
	s.want("message", err, codes.InvalidArgument, "message")
	_, err = s.announcements.SaveAnnouncement(ctx, &commv1.SaveAnnouncementRequest{IdempotencyKey: "x"})
	s.want("key", err, codes.InvalidArgument, "idempotency_key")

	// Lukas and Karin have the draft open: the first save goes through, the other keeps her text and is told.
	changed := s.excursion()
	b, err := s.save(s.as(karin), a.Id, a.Version, changed, false, "")
	if err != nil || b.Version != a.Version+1 || b.AuthorName != "Lukas Meier" {
		t.Fatalf("Karin's save: %v %v", b, err)
	}
	_, err = s.save(ctx, a.Id, a.Version, c, false, "")
	s.want("the stale save", err, codes.Aborted, "stale")
	del := func(id string, version int64) error {
		_, err := s.announcements.DeleteAnnouncement(ctx, &commv1.DeleteAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: id, Version: version})
		return err
	}
	s.want("the stale deletion", del(a.Id, a.Version), codes.Aborted, "stale")
	if err := del(a.Id, b.Version); err != nil {
		t.Fatal(err)
	}
	s.want("deleting it again", del(a.Id, b.Version), codes.NotFound, "announcement")
	s.want("no ID", del("x", 1), codes.InvalidArgument, "announcement_id")
	p := s.publish(lukas, s.excursion())
	s.want("deleting a published one", del(p.Id, p.Version), codes.FailedPrecondition, "published")

	// The same key runs the command once; another person or command cannot use it.
	req := &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), Content: letter("Einmal", s.excursion().Audience)}
	first, err := s.announcements.SaveAnnouncement(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.announcements.SaveAnnouncement(ctx, req); err != nil || !proto.Equal(first, again) {
		t.Errorf("again: %v %v", again, err)
	}
	_, err = s.announcements.SaveAnnouncement(s.as(karin), req)
	s.want("a foreign key", err, codes.InvalidArgument, "idempotency_key")
}

// UJ-04.S41 in the service: a change tells the registered families before and after, a cancellation too; the calendars follow.
func TestEvent_isChangedThenCancelled(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.run()
	if _, err := s.register(mirjam, a.Id, leo, true, "", false); err != nil {
		t.Fatal(err)
	}
	a, _ = s.read(lukas, a.Id)
	c := s.excursion()
	c.Event.StartsAt = "09:00"
	b, err := s.save(s.as(lukas), a.Id, a.Version, c, false, "Der Bus fährt später.")
	if err != nil || len(b.Changes) != 1 || b.Changes[0].Message != "Der Bus fährt später." || b.Changes[0].ByName != "Lukas Meier" {
		t.Fatalf("the change: %v %v", b, err)
	}
	if f := b.Changes[0].Fields; len(f) != 1 || f[0].Field != "starts_at" || f[0].Before != "08:30" || f[0].After != "09:00" {
		t.Errorf("the fields: %v", f)
	}
	s.run()
	if got := s.told(mirjam); len(got) != 2 || got[1] != "Leo: «Herbstwaldausflug» wurde geändert. Beginn: 08:30 → 09:00 [Der Bus fährt später.]" {
		t.Errorf("Mirjam was told %v", got)
	}
	if got := s.told(sandra); len(got) != 1 {
		t.Errorf("Sandra, not registered, was told %v", got)
	}
	if got := s.events(leo); !slices.Equal(got, []string{"06.10. 09:00–15:30 Herbstwaldausflug @ Haupteingang"}) {
		t.Errorf("Leo's calendar: %v", got)
	}
	// Nothing changed: no version, no notice.
	same, err := s.save(s.as(lukas), a.Id, b.Version, c, false, "")
	if err != nil || same.Version != b.Version || len(same.Changes) != 1 {
		t.Errorf("without a change: %v %v", same, err)
	}
	// The questions are fixed once a family has answered, the kind always.
	c.Event.Questions = append(c.Event.Questions, "Fährt mit dem Bus?")
	_, err = s.save(s.as(lukas), a.Id, b.Version, c, false, "")
	s.want("other questions", err, codes.FailedPrecondition, "answered")
	_, err = s.save(s.as(lukas), a.Id, b.Version, letter("Herbstwaldausflug", nil), false, "")
	s.want("another kind", err, codes.InvalidArgument, "kind")
	c = s.excursion()
	c.Event.Day = day(2026, 9, 20)
	c.Event.RegisterUntil = day(2026, 9, 20)
	_, err = s.save(s.as(lukas), a.Id, b.Version, c, false, "")
	s.want("a day in the past", err, codes.InvalidArgument, "day")
	c = s.excursion()
	c.Event.RegisterUntil = day(2026, 9, 20)
	_, err = s.save(s.as(lukas), a.Id, b.Version, c, false, "")
	s.want("a deadline in the past", err, codes.InvalidArgument, "register_until")

	// Sandra asks after the deadline; the cancellation closes her request and tells her as well.
	s.clock.Set(time.Date(2026, 10, 5, 11, 20, 0, 0, clock.Zurich))
	if _, err := s.register(sandra, a.Id, mael, true, "", true); err != nil {
		t.Fatal(err)
	}
	cancel := func(version int64, message string) (*commv1.Announcement, error) {
		out, err := s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: version, Message: message})
		return out.GetAnnouncement(), err
	}
	_, err = cancel(b.Version-1, "")
	s.want("a stale cancellation", err, codes.Aborted, "stale")
	off, err := cancel(b.Version, "Der Sturm hat Bäume umgeworfen.")
	if err != nil || off.State != commv1.AnnouncementState_ANNOUNCEMENT_STATE_CANCELLED || off.CancelMessage != "Der Sturm hat Bäume umgeworfen." || off.CancelledBy != "Lukas Meier" {
		t.Fatalf("cancelling: %v %v", off, err)
	}
	s.run()
	for who, name := range map[string]string{mirjam: "Leo", sandra: "Mael", reto: "Mael"} {
		if got := s.told(who); got[len(got)-1] != name+": «Herbstwaldausflug» ist abgesagt. [Der Sturm hat Bäume umgeworfen.]" {
			t.Errorf("%s was told %v", who, got)
		}
	}
	if len(s.events(leo)) != 0 {
		t.Errorf("Leo's calendar still has it: %v", s.events(leo))
	}
	if n := get[int](s, `SELECT count(*) FROM override_requests WHERE status = 'PENDING'`); n != 0 {
		t.Errorf("%d requests are still open", n)
	}
	seen, err := s.read(sandra, a.Id)
	if err != nil || seen.Children[0].State != open || seen.Children[0].MayAnswer {
		t.Errorf("Sandra reads it: %v %v", seen, err)
	}
	_, err = s.register(mirjam, a.Id, leo, false, "")
	s.want("registering for it", err, codes.FailedPrecondition, "cancelled")
	_, err = cancel(off.Version, "")
	s.want("cancelling it again", err, codes.FailedPrecondition, "cancelled")
	_, err = s.save(s.as(lukas), a.Id, off.Version, s.excursion(), false, "")
	s.want("changing it", err, codes.FailedPrecondition, "cancelled")
	l := s.publish(lukas, letter("Brief", s.excursion().Audience))
	_, err = s.announcements.CancelAnnouncement(s.as(lukas), &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: l.Id, Version: l.Version})
	s.want("cancelling a letter", err, codes.FailedPrecondition, "not_published")
	_, err = s.register(mirjam, l.Id, leo, true, "")
	s.want("registering for a letter", err, codes.FailedPrecondition, "no_registration")

	// A changed letter says on its page what changed and tells nobody.
	before := len(s.told(mirjam))
	next := letter("Brief an alle", nil)
	next.Text = "Neuer Text."
	l, err = s.save(s.as(lukas), l.Id, l.Version, next, false, "")
	if err != nil || len(l.Changes) != 1 || l.Changes[0].Fields[0].After != "Brief an alle" || l.Changes[0].Fields[1].Field != "text" || l.Changes[0].Fields[1].After != "" {
		t.Errorf("the changed letter: %v %v", l, err)
	}
	s.run()
	if got := s.told(mirjam); len(got) != before+1 { // the publication alone
		t.Errorf("Mirjam was told %v", got[before:])
	}
}

// An event without a registration is changed: every family it reached is told.
func TestEvent_withoutRegistrationTellsEveryone(t *testing.T) {
	s := newSite(t)
	c := s.excursion()
	c.Event.Registration, c.Event.RegisterUntil, c.Event.Questions = false, nil, nil
	a := s.publish(lukas, c)
	if got := s.events(s.student("Mael", "Wyss")); len(got) != 1 {
		t.Errorf("Mael's calendar: %v", got)
	}
	c.Event.Place = ""
	c.Event.Day = day(2026, 10, 13)
	if _, err := s.save(s.as(lukas), a.Id, a.Version, c, false, ""); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.wantTold(sandra, "Neuer Anlass am 06.10.2026: «Herbstwaldausflug»", "Mael: «Herbstwaldausflug» wurde geändert. Datum: 06.10.2026 → 13.10.2026, Treffpunkt: Haupteingang → –")
	entries, err := comm.CalendarSource{}.TeacherEvents(context.Background(), s.pool, ical.Asked{From: time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)}, s.user(lukas))
	if err != nil || len(entries) != 1 {
		t.Errorf("Lukas's calendar: %v %v", entries, err)
	}
}

// A letter to the whole school goes out in the background; a restart in the middle goes on where it stopped and tells nobody twice.
func TestSending_survivesARestart(t *testing.T) {
	s := newSite(t)
	a := s.publish(andrea, letter("Bibliothek: neue Öffnungszeiten", &commv1.Audience{Kind: school}))
	total := get[int](s, `SELECT count(*) FROM comm_sending_recipients`)
	if total < 80 || total != get[int](s, `SELECT count(DISTINCT user_id) FROM comm_sending_recipients`) {
		t.Fatalf("%d recipients, once per person", total)
	}
	// Mirjam has two children it reached, and gets one notice.
	step := comm.SendSome(s.pool, s.clock)
	for range 2 {
		if n, err := step(context.Background()); err != nil || n != 25 {
			t.Fatalf("a step: %d %v", n, err)
		}
	}
	// The process dies while it tells the next ones: that transaction is lost, the marks and the notices with it.
	broken, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := step(broken); err == nil {
		t.Fatal("a cancelled step succeeded")
	}
	// An account that was never invited gets no notice, but counts as done.
	const reached = `SELECT count(*) FROM comm_sending_recipients r JOIN users u USING (user_id) WHERE r.sent_at IS NOT NULL`
	if n, sent := get[int](s, `SELECT count(*) FROM notifications WHERE kind = 'comm.published'`), get[int](s, reached+` AND u.status <> 'NOT_INVITED'`); n != sent || get[int](s, reached) != 50 {
		t.Fatalf("%d notices after two steps, %d people", n, sent)
	}
	// The new process runs the job; the old one, given up as lost, still runs a step at the same time.
	done := make(chan error, 1)
	go func() {
		_, err := step(context.Background())
		done <- err
	}()
	s.run()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	invited := get[int](s, `SELECT count(*) FROM comm_sending_recipients r JOIN users u USING (user_id) WHERE u.status <> 'NOT_INVITED'`)
	if n, once := get[int](s, `SELECT count(*) FROM notifications WHERE kind = 'comm.published'`), get[int](s, `SELECT count(DISTINCT user_id) FROM notifications WHERE kind = 'comm.published'`); n != invited || once != invited {
		t.Errorf("%d notices to %d people, want %d", n, once, invited)
	}
	if n := get[int](s, `SELECT count(*) FROM comm_sending_recipients WHERE sent_at IS NULL`); n != 0 {
		t.Errorf("%d are still open", n)
	}
	if n := get[int](s, `SELECT count(*) FROM background_jobs WHERE kind = 'notify.notice_email'`); n != invited {
		t.Errorf("%d emails for %d people", n, invited)
	}
	s.wantTold(mirjam, "Neue Mitteilung: «Bibliothek: neue Öffnungszeiten»")
	// Every teacher reads what went to the whole school.
	if _, err := s.read(hofer, a.Id); err != nil {
		t.Errorf("a teacher reads it: %v", err)
	}
	if err := comm.SendJob(s.pool, s.clock, []byte("x")); err != nil {
		t.Errorf("a job that cannot be read ends: %v", err)
	}
}

// In the summer between two school years: the classes are those of the coming year once they exist, else of the last one, and what a
// family received stays readable on the first day of the new year.
func TestAudience_inTheSummer(t *testing.T) {
	s := newSite(t)
	a := s.publish(lukas, letter("Zum Schulschluss", s.excursion().Audience))
	s.clock.Set(time.Date(2027, 7, 5, 9, 0, 0, 0, clock.Zurich))
	form, err := s.announcements.GetAnnouncementForm(s.as(lukas), &commv1.GetAnnouncementFormRequest{})
	if err != nil || len(form.Classes) != 1 || form.Classes[0].Id != s.class("3./4. Klasse") {
		t.Fatalf("the form without a new year: %v %v", form, err)
	}
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2026-08-17')`)
	next := get[string](s, `INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, '5./6. Klasse', $1::uuid FROM academic_years WHERE name = '2027/28' RETURNING class_id::text`, s.user(lukas))
	leo := s.student("Leo", "Keller")
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-01)', 6, $2::uuid)`, leo, next)
	form, err = s.announcements.GetAnnouncementForm(s.as(lukas), &commv1.GetAnnouncementFormRequest{})
	if err != nil || len(form.Classes) != 1 || form.Classes[0].Id != next || len(form.Students) != 1 {
		t.Fatalf("the form before the new year: %v %v", form, err)
	}
	b := s.publish(lukas, letter("Willkommen", &commv1.Audience{Kind: classes, Ids: []string{next}}))
	s.clock.Set(time.Date(2027, 8, 16, 8, 0, 0, 0, clock.Zurich))
	list, err := s.announcements.ListAnnouncements(s.as(mirjam), &commv1.ListAnnouncementsRequest{})
	if err != nil || len(list.Received) != 2 || list.Received[0].Id != b.Id || list.Received[1].Id != a.Id {
		t.Errorf("Mirjam's list on the first day: %v %v", list, err)
	}
}

// Two guardians answer for the same child at the same moment, and a cancellation runs next to them: every order is a clean outcome.
func TestRegister_twoAtOnce(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	a := s.publish(lukas, s.excursion())
	s.clock.Set(time.Date(2026, 10, 3, 9, 14, 0, 0, clock.Zurich))
	done := make(chan error, 2)
	for _, who := range []string{sandra, reto} {
		ctx := s.as(who)
		go func() {
			_, err := s.announcements.RegisterChild(ctx, &commv1.RegisterChildRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Coming: true, Answers: []bool{true}, Questions: s.excursion().Event.Questions})
			done <- err
		}()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if n := get[int](s, `SELECT count(*) FROM override_requests`); n != 1 {
		t.Errorf("%d requests for one child", n)
	}
	if n := get[int](s, `SELECT cardinality(also_requested_by) FROM override_requests`); n != 1 {
		t.Errorf("the second guardian is not on the request: %d", n)
	}
}

// The files: UJ-04.E4 in the feature's own route. The allow-list, the magic bytes and the size are checked before anything is stored.
func TestAttachments_areCheckedStreamedAndServed(t *testing.T) {
	s := newSite(t)
	do := func(email, method, target string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		s.person = session.Principal{}
		if email != "" {
			s.person = s.principal(email)
		}
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest(method, target, bytes.NewReader(body)))
		return w
	}
	upload := func(email, name string, body []byte) *httptest.ResponseRecorder {
		return do(email, http.MethodPost, comm.FilesPath+"?name="+url.QueryEscape(name), body)
	}
	pdf := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("Packliste "), 2000)...)
	for _, c := range []struct {
		what, who, name string
		body            []byte
		code            int
		problem         string
	}{
		{"an .exe as .pdf", lukas, "Waldkarte.pdf", append([]byte("MZ\x90\x00"), make([]byte, 1<<20)...), http.StatusUnsupportedMediaType, "type"},
		{"a PNG as .pdf", lukas, "bild.pdf", []byte("\x89PNG\r\n\x1a\nxx"), http.StatusUnsupportedMediaType, "type"},
		{"a type that is not on the list", lukas, "a.docx", pdf, http.StatusUnsupportedMediaType, "type"},
		{"without a name", lukas, "", pdf, http.StatusUnsupportedMediaType, "type"},
		{"too large", lukas, "gross.pdf", append([]byte("%PDF-"), make([]byte, 10<<20)...), http.StatusRequestEntityTooLarge, "size"},
		{"a guardian", mirjam, "a.pdf", pdf, http.StatusForbidden, "forbidden"},
		{"nobody", "", "a.pdf", pdf, http.StatusUnauthorized, "no_session"},
	} {
		w := upload(c.who, c.name, c.body)
		if w.Code != c.code || !strings.Contains(w.Body.String(), `"`+c.problem+`"`) {
			t.Errorf("%s: %d %s", c.what, w.Code, w.Body)
		}
	}
	// A stream without a length that turns out too large is refused while it is read.
	s.person = s.principal(lukas)
	long := httptest.NewRequest(http.MethodPost, comm.FilesPath+"?name=a.pdf", bytes.NewReader(append([]byte("%PDF-"), make([]byte, 11<<20)...)))
	long.ContentLength = -1
	w := httptest.NewRecorder()
	if s.mux.ServeHTTP(w, long); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a long stream: %d", w.Code)
	}
	if n := get[int](s, `SELECT count(*) FROM announcement_attachments`); n != 0 {
		t.Fatalf("%d refused files are stored", n)
	}

	w = upload(lukas, `C:\Briefe\Packliste Herbstwald.PDF`, pdf)
	var got struct {
		ID, Name string
		Size     int64
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusCreated || err != nil || got.Name != "Packliste Herbstwald.PDF" || got.Size != int64(len(pdf)) {
		t.Fatalf("the upload: %d %s", w.Code, w.Body)
	}
	file := comm.FilesPath + "/" + got.ID
	if w := do(karin, http.MethodGet, file, nil); w.Code != http.StatusNotFound {
		t.Errorf("a file that is not saved yet, for another person: %d", w.Code)
	}
	if w := do(lukas, http.MethodGet, file, nil); w.Code != http.StatusOK {
		t.Errorf("for whoever uploaded it: %d", w.Code)
	}
	// Nobody else can put it into an announcement.
	c := s.excursion()
	c.AttachmentIds = []string{got.ID}
	_, err := s.save(s.as(karin), "", 0, c, false, "")
	s.want("a file of another person", err, codes.InvalidArgument, "attachments")
	a := s.publish(lukas, c)
	if len(a.Attachments) != 1 || a.Attachments[0].ContentType != "application/pdf" {
		t.Fatalf("the files: %v", a.Attachments)
	}
	w = do(mirjam, http.MethodGet, file, nil)
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), pdf) || w.Header().Get("Content-Disposition") != `attachment; filename="Packliste Herbstwald.PDF"` ||
		w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("Mirjam's download: %d %v", w.Code, w.Header())
	}
	for _, who := range []string{hofer, "daniela.aeschlimann@example.ch", "elena.rossi@example.ch"} {
		if w := do(who, http.MethodGet, file, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s downloads: %d", who, w.Code)
		}
	}
	if w := do("", http.MethodGet, file, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", w.Code)
	}
	if w := do(mirjam, http.MethodGet, comm.FilesPath+"/x", nil); w.Code != http.StatusNotFound {
		t.Errorf("no ID: %d", w.Code)
	}
	// Taken out of the announcement, it is gone for the families, and the page says that the files changed.
	c.AttachmentIds = nil
	b, err := s.save(s.as(lukas), a.Id, a.Version, c, false, "")
	if err != nil || len(b.Attachments) != 0 || b.Changes[0].Fields[0].Field != "attachments" {
		t.Errorf("without the file: %v %v", b, err)
	}
	if w := do(mirjam, http.MethodGet, file, nil); w.Code != http.StatusNotFound {
		t.Errorf("the removed file: %d", w.Code)
	}
	// Files that no announcement took are limited, and forgotten after a day.
	for range 30 {
		if w := upload(lukas, "a.pdf", pdf); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	if w := upload(lukas, "a.pdf", pdf); w.Code != http.StatusTooManyRequests {
		t.Errorf("the 31st: %d", w.Code)
	}
	s.clock.Advance(25 * time.Hour)
	if w := upload(lukas, "a.pdf", pdf); w.Code != http.StatusCreated {
		t.Errorf("a day later: %d", w.Code)
	}
}

// The settings: what the school allows, two admins at once, and the deny row of the service is the RPC rule (authz matrix).
func TestSettings(t *testing.T) {
	s := newSite(t)
	ctx := s.as(karin)
	got, err := s.settings.GetCommSettings(ctx, &commv1.GetCommSettingsRequest{})
	if err != nil || len(got.Settings.AttachmentTypes) != 3 || got.Settings.AttachmentMaxMb != 10 || !got.Settings.SeparateConferences {
		t.Fatalf("%v %v", got, err)
	}
	save := func(change func(*commv1.CommSettings)) (*commv1.CommSettings, error) {
		next := proto.Clone(got.Settings).(*commv1.CommSettings)
		change(next)
		out, err := s.settings.SaveCommSettings(ctx, &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: next})
		return out.GetSettings(), err
	}
	_, err = save(func(c *commv1.CommSettings) { c.AttachmentTypes = nil })
	s.want("no type", err, codes.InvalidArgument, "attachment_types")
	_, err = save(func(c *commv1.CommSettings) { c.AttachmentTypes = []string{"image/png", "text/html"} })
	s.want("another type", err, codes.InvalidArgument, "attachment_types")
	_, err = save(func(c *commv1.CommSettings) { c.AttachmentMaxMb = 26 })
	s.want("too large", err, codes.InvalidArgument, "attachment_max_mb")
	if same, err := save(func(*commv1.CommSettings) {}); err != nil || same.Version != 1 {
		t.Errorf("without a change: %v %v", same, err)
	}
	next, err := save(func(c *commv1.CommSettings) {
		c.AttachmentTypes, c.AttachmentMaxMb, c.SeparateConferences, c.PhoneList = []string{"application/pdf"}, 5, false, false
	})
	if err != nil || next.Version != 2 || next.AttachmentMaxMb != 5 || next.SeparateConferences {
		t.Fatalf("%v %v", next, err)
	}
	_, err = save(func(c *commv1.CommSettings) { c.AttachmentMaxMb = 7 })
	s.want("the stale save", err, codes.Aborted, "stale")
	const audiences = "Klasse (Familien und Lehrpersonen der eigenen Klasse) true, Schule (Alle Familien und Mitarbeitenden) true, Öffentlich (Website, Flyer und Zeitung) true"
	const hours = "; care_notes=false; quiet=17:30-07:30 weekend"
	if text := get[string](s, `SELECT before_value || ' | ' || after_value FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'comm'`); text != "files=pdf,jpeg,png; mb=10; separate=true; phones=true; phones_per=level; phones_most=3; photos="+audiences+hours+" | files=pdf; mb=5; separate=false; phones=false; phones_per=level; phones_most=3; photos="+audiences+hours {
		t.Errorf("the audit row: %q", text)
	}
}
