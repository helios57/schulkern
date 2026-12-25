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
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The messages between a family and the school (slice 8A.3; REQ-CUST-COMM-003, -004, -014) on a clone of the fixtures.

const (
	ruth    = "ruth.ammann@example.ch"
	thomas  = "thomas.frei@example.ch"
	claudia = "claudia.schmid@example.ch"
	lang    = "petra.lang@example.ch"
	kitchen = "elena.rossi@example.ch"
)

const (
	toTeacher = commv1.RecipientKind_RECIPIENT_KIND_TEACHER
	toOffice  = commv1.RecipientKind_RECIPIENT_KIND_OFFICE
	toFinance = commv1.RecipientKind_RECIPIENT_KIND_FINANCE
	toDuty    = commv1.RecipientKind_RECIPIENT_KIND_DUTY
	toFamily  = commv1.RecipientKind_RECIPIENT_KIND_FAMILY
)

func zurich(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, clock.Zurich)
}

// to is whom a message goes to; an address names an account.
func (s *site) to(kind commv1.RecipientKind, email string) *commv1.Recipient {
	if email == "" {
		return &commv1.Recipient{Kind: kind}
	}
	return &commv1.Recipient{Kind: kind, UserId: s.user(email)}
}

// begin starts a conversation about a student and returns its ID.
func (s *site) begin(from, student string, to *commv1.Recipient, text string) string {
	s.t.Helper()
	out, err := s.messages.StartThread(s.as(from), &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: student, Recipient: to, Topic: "Lesen zu Hause", Text: text})
	if err != nil {
		s.t.Fatalf("%s begins: %v", from, err)
	}
	return out.ThreadId
}

func (s *site) reply(from, thread, text string) error {
	_, err := s.messages.SendMessage(s.as(from), &commv1.SendMessageRequest{IdempotencyKey: key(), ThreadId: thread, Text: text})
	return err
}

func (s *site) thread(who, id string) (*commv1.GetThreadResponse, error) {
	return s.messages.GetThread(s.as(who), &commv1.GetThreadRequest{ThreadId: id})
}

// reads is what a person reads in a conversation: "Du: text" or "name: text" per message, or why not.
func (s *site) reads(who, id string) string {
	s.t.Helper()
	got, err := s.thread(who, id)
	if err != nil {
		return strings.TrimPrefix(err.Error(), "rpc error: ")
	}
	var out []string
	for _, m := range got.Messages {
		by := m.AuthorName
		if m.Own {
			by = "Du"
		}
		out = append(out, by+": "+m.Text)
	}
	return strings.Join(out, "\n")
}

const noThread = "code = PermissionDenied desc = thread"

func (s *site) wantReads(what, who, id, want string) {
	s.t.Helper()
	if got := s.reads(who, id); got != want {
		s.t.Errorf("%s: %s reads %q, want %q", what, who, got, want)
	}
}

// topics lists a person's conversations as "child with: last", an unread one with a star.
func (s *site) topics(who string, view corev1.Role) []string {
	s.t.Helper()
	got, err := s.messages.ListThreads(s.as(who), &commv1.ListThreadsRequest{View: view})
	if err != nil {
		s.t.Fatal(err)
	}
	out := []string{}
	for _, r := range got.Threads {
		star := ""
		if r.Unread {
			star = "*"
		}
		out = append(out, star+r.Child+" with "+r.With+": "+r.Last)
	}
	return out
}

// alongOf are the names of the teachers who read along.
func alongOf(t *commv1.GetThreadResponse) []string {
	var out []string
	for _, r := range t.ReadsAlong {
		out = append(out, r.Name)
	}
	return out
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	return get[int](s, `SELECT count(*)::int FROM `+sql, args...)
}

// UJ-04.S2: a message in the evening waits for the morning, the sender knows, and the teacher learns nothing before.
func TestMessages_waitForTheEndOfTheQuietHours(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(zurich(2026, 9, 22, 20, 15))
	morning := zurich(2026, 9, 23, 7, 30)

	form, err := s.messages.GetThreadForm(s.as(mirjam), &commv1.GetThreadFormRequest{StudentId: leo})
	if err != nil {
		t.Fatal(err)
	}
	r := form.Recipients[0]
	if r.Name != "Lukas Meier" || !r.QuietUntil.AsTime().Equal(morning) || !slices.Equal(r.Parts, []commv1.TeacherPart{commv1.TeacherPart_TEACHER_PART_CLASS, commv1.TeacherPart_TEACHER_PART_COACH}) {
		t.Errorf("the form names the quiet hours: %v", r)
	}
	if len(form.Recipients) != 3 || form.Recipients[1].Kind != toOffice || form.Recipients[2].Kind != toFinance {
		t.Errorf("whom Mirjam writes to: %v", form.Recipients)
	}

	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Leo liest kaum noch.‮\nWas hilft?")
	got, err := s.thread(mirjam, id)
	if err != nil {
		t.Fatal(err)
	}
	if m := got.Messages[0]; !m.Waiting[0].Until.AsTime().Equal(morning) || m.Waiting[0].Name != "Lukas Meier" || !m.Own || m.Text != "Leo liest kaum noch.\nWas hilft?" {
		t.Errorf("the sender reads when it arrives: %v", m)
	}
	live := `domain_events WHERE type = 'schulkern.comm.v1.MessagesChanged' AND 'user:' || $1 = ANY(scopes)`
	s.run()
	s.wantReads("in the evening", lukas, id, noThread)
	s.wantTold(lukas)
	if n := s.count(live, s.user(lukas)); n != 0 || len(s.topics(lukas, corev1.Role_ROLE_UNSPECIFIED)) != 0 {
		t.Errorf("in the evening he hears of it: %d events", n)
	}
	s.clock.Set(morning.Add(-time.Second))
	s.run()
	s.wantTold(lukas)

	s.clock.Set(morning)
	if got := s.topics(lukas, corev1.Role_ROLE_UNSPECIFIED); !slices.Equal(got, []string{"*Leo Keller with Mirjam Keller: Leo liest kaum noch. Was hilft?"}) {
		t.Errorf("in the morning, before any job: %v", got)
	}
	s.run()
	s.run()
	s.wantTold(lukas, "Neue Nachricht zu Leo.")
	if n := s.count(live, s.user(lukas)); n != 1 {
		t.Errorf("%d live events in the morning", n)
	}
	if got, _ := s.thread(mirjam, id); len(got.Messages[0].Waiting) != 0 {
		t.Error("it still waits for the sender")
	}
	at := func(who string) time.Time { got, _ := s.thread(who, id); return got.Messages[0].At.AsTime() }
	if !at(lukas).Equal(morning) || !at(mirjam).Equal(zurich(2026, 9, 22, 20, 15)) {
		t.Errorf("when: %v for him, %v for her", at(lukas), at(mirjam))
	}
	// The answer reaches the family at once, whatever the hour.
	s.clock.Set(zurich(2026, 9, 23, 22, 0))
	if err := s.reply(lukas, id, "Bücher, die er selbst wählt."); err != nil {
		t.Fatal(err)
	}
	s.wantTold(mirjam, "Neue Nachricht zu Leo.")
	s.wantReads("the answer", mirjam, id, "Du: Leo liest kaum noch.\nWas hilft?\nLukas Meier: Bücher, die er selbst wählt.")
	// The other parent knows of a conversation nothing (UP-02), nor does a colleague or the office.
	for _, who := range []string{sandra, ruth, karin, andrea, nora} {
		s.wantReads("a stranger", who, id, noThread)
		if err := s.reply(who, id, "x"); err == nil {
			t.Errorf("%s writes in it", who)
		}
	}
	s.wantReads("no such conversation", mirjam, key(), "code = NotFound desc = thread")
	s.wantReads("no ID", mirjam, "x", "code = NotFound desc = thread")
}

// UJ-04.E5: over the weekends when the clocks change a message arrives once, on Monday at 07:30 of the wall clock.
//
// @UJ-04.E5
func TestMessages_overTheWeekendsOfTheClockChange(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	for i, c := range []struct{ sent, before, at time.Time }{
		{zurich(2026, 10, 23, 18, 0), zurich(2026, 10, 26, 7, 29), time.Date(2026, 10, 26, 6, 30, 0, 0, time.UTC)},
		{zurich(2027, 3, 27, 10, 0), zurich(2027, 3, 29, 7, 29), time.Date(2027, 3, 29, 5, 30, 0, 0, time.UTC)},
	} {
		s.clock.Set(c.sent)
		id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Bis Montag")
		if got, _ := s.thread(mirjam, id); !got.Messages[0].Waiting[0].Until.AsTime().Equal(c.at) {
			t.Errorf("%v arrives at %v", c.sent, got.Messages[0].Waiting)
		}
		for _, at := range []time.Time{c.before.Add(-24 * time.Hour), c.before} {
			s.clock.Set(at)
			s.run()
			if n := len(s.told(lukas)); n != i {
				t.Errorf("%v: %d notices", at, n)
			}
		}
		for range 3 {
			s.clock.Set(c.at)
			s.run()
			if err := comm.DeliverJob(s.pool, s.clock, comm.StringPayload(get[string](s, `SELECT message_id::text FROM messages WHERE thread_id = $1::uuid`, id))); err != nil {
				t.Fatal(err)
			}
		}
		if n := len(s.told(lukas)); n != i+1 {
			t.Errorf("on Monday: %d notices, want %d", n, i+1)
		}
	}
}

// The quiet hours the school or a teacher sets decide when a message arrives.
func TestQuietHours_ends(t *testing.T) {
	school := &commv1.QuietHours{From: "17:30", Until: "07:30", Weekend: true}
	for what, c := range map[string]struct {
		q        *commv1.QuietHours
		at, want time.Time
	}{
		"in the afternoon":                    {school, zurich(2026, 9, 22, 17, 29), zurich(2026, 9, 22, 17, 29)},
		"the first quiet minute":              {school, zurich(2026, 9, 22, 17, 30), zurich(2026, 9, 23, 7, 30)},
		"before midnight at the month's end":  {school, zurich(2028, 2, 28, 23, 59), zurich(2028, 2, 29, 7, 30)},
		"at midnight":                         {school, zurich(2026, 9, 23, 0, 0), zurich(2026, 9, 23, 7, 30)},
		"the last quiet minute":               {school, zurich(2026, 9, 23, 7, 29), zurich(2026, 9, 23, 7, 30)},
		"when they end":                       {school, zurich(2026, 9, 23, 7, 30), zurich(2026, 9, 23, 7, 30)},
		"on Friday evening":                   {school, zurich(2026, 9, 25, 18, 0), zurich(2026, 9, 28, 7, 30)},
		"on Saturday at noon":                 {school, zurich(2026, 9, 26, 12, 0), zurich(2026, 9, 28, 7, 30)},
		"on Sunday night":                     {school, zurich(2026, 9, 27, 23, 0), zurich(2026, 9, 28, 7, 30)},
		"only the weekend, on Friday evening": {&commv1.QuietHours{Weekend: true}, zurich(2026, 9, 25, 18, 0), zurich(2026, 9, 25, 18, 0)},
		"only the weekend, on Sunday":         {&commv1.QuietHours{Weekend: true}, zurich(2026, 9, 27, 18, 0), zurich(2026, 9, 28, 0, 0)},
		"no weekend, on Saturday at noon":     {&commv1.QuietHours{From: "17:30", Until: "07:30"}, zurich(2026, 9, 26, 12, 0), zurich(2026, 9, 26, 12, 0)},
		"no weekend, on Saturday evening":     {&commv1.QuietHours{From: "17:30", Until: "07:30"}, zurich(2026, 9, 26, 20, 0), zurich(2026, 9, 27, 7, 30)},
		"within one day":                      {&commv1.QuietHours{From: "12:00", Until: "13:30"}, zurich(2026, 9, 22, 12, 15), zurich(2026, 9, 22, 13, 30)},
		"within one day, before":              {&commv1.QuietHours{From: "12:00", Until: "13:30"}, zurich(2026, 9, 22, 11, 0), zurich(2026, 9, 22, 11, 0)},
		"until midnight":                      {&commv1.QuietHours{From: "18:00", Until: "00:00"}, zurich(2026, 9, 22, 19, 0), zurich(2026, 9, 23, 0, 0)},
		"none":                                {&commv1.QuietHours{}, zurich(2026, 9, 26, 23, 0), zurich(2026, 9, 26, 23, 0)},
	} {
		if got := comm.QuietUntil(c.q, c.at); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", what, got, c.want)
		}
	}
}

// UJ-04.S40: a teacher chooses her own quiet hours, the school changes its, and only whoever has none of her own is told.
func TestQuietHours_ofTheSchoolAndOfATeacher(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	own := &commv1.QuietHours{From: "18:30", Until: "07:00", Weekend: true}
	set := func(who string, version int64, q *commv1.QuietHours) (*commv1.GetQuietHoursResponse, error) {
		out, err := s.messages.SetQuietHours(s.as(who), &commv1.SetQuietHoursRequest{IdempotencyKey: key(), Version: version, Own: q})
		return out.GetQuietHours(), err
	}
	first, err := s.messages.GetQuietHours(s.as(lukas), &commv1.GetQuietHoursRequest{})
	if err != nil || first.Own != nil || first.School.From != "17:30" || first.School.Until != "07:30" || !first.School.Weekend || first.Version != 0 {
		t.Fatalf("at first: %v %v", first, err)
	}
	mine, err := set(lukas, 0, own)
	if err != nil || mine.Own.From != "18:30" || mine.Version == 0 {
		t.Fatalf("his own: %v %v", mine, err)
	}
	_, err = set(lukas, 0, nil)
	s.want("an older tab", err, codes.Aborted, "stale")
	for what, q := range map[string]*commv1.QuietHours{
		"half": {From: "18:00"}, "no time": {From: "25:00", Until: "07:00"}, "nothing between": {From: "18:00", Until: "18:00"}} {
		_, err := set(lukas, mine.Version, q)
		s.want(what, err, codes.InvalidArgument, "quiet_hours")
	}

	settings, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	next := settings.Settings
	next.QuietHours = &commv1.QuietHours{From: "18:00", Until: "07:15"}
	saved, err := s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: next})
	if err != nil || saved.Settings.QuietHours.From != "18:00" || saved.Settings.QuietHours.Weekend {
		t.Fatalf("the school's: %v %v", saved, err)
	}
	s.wantTold(lukas)
	s.wantTold(ruth, "Die Schule hat die Ruhezeit geändert: Mo–Fr 17:30–07:30 und das ganze Wochenende → jeden Tag 18:00–07:15. Sie gilt für dich, solange du im Konto keine eigene wählst.")
	s.wantTold(andrea)
	// A page of the settings from before the quiet hours changes nothing about them.
	older := saved.Settings
	older.QuietHours, older.AttachmentMaxMb = nil, 9
	if saved, err = s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: older}); err != nil || saved.Settings.QuietHours.From != "18:00" {
		t.Errorf("an older page: %v %v", saved, err)
	}
	bad := saved.Settings
	bad.QuietHours = &commv1.QuietHours{Until: "07:15"}
	_, err = s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: bad})
	s.want("half quiet hours of the school", err, codes.InvalidArgument, "quiet_hours")

	held := func(at time.Time) time.Time {
		s.clock.Set(at)
		got, err := s.thread(mirjam, s.begin(mirjam, leo, s.to(toTeacher, lukas), "Hallo"))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Messages[0].Waiting) == 0 {
			return time.Unix(0, 0)
		}
		return got.Messages[0].Waiting[0].Until.AsTime()
	}
	if got := held(zurich(2026, 9, 22, 18, 0)); got.Unix() != 0 {
		t.Errorf("his own hours count at 18:00: %v", got)
	}
	if got := held(zurich(2026, 9, 22, 18, 30)); !got.Equal(zurich(2026, 9, 23, 7, 0)) {
		t.Errorf("and at 18:30: %v", got)
	}
	// Those of the school hold again; the message that waits already keeps its time.
	back, err := set(lukas, mine.Version, nil)
	if err != nil || back.Own != nil || back.Version != 0 {
		t.Fatalf("those of the school: %v %v", back, err)
	}
	if got := held(zurich(2026, 9, 22, 18, 10)); !got.Equal(zurich(2026, 9, 23, 7, 15)) {
		t.Errorf("those of the school: %v", got)
	}
	if n := s.count(`message_deliveries WHERE deliver_at = $1`, zurich(2026, 9, 23, 7, 0)); n != 1 {
		t.Errorf("%d messages keep their time", n)
	}
	if n := s.count(`admin_audit_log WHERE subject_kind = 'STAFF' AND subject_id = $1::uuid AND field = 'quiet_hours'`, s.user(lukas)); n != 2 {
		t.Errorf("%d audit rows of his", n)
	}
	if got := get[string](s, `SELECT after_value FROM admin_audit_log WHERE field = 'comm' ORDER BY entry_id LIMIT 1`); !strings.HasSuffix(got, "quiet=18:00-07:15") {
		t.Errorf("the audit row of the school: %s", got)
	}
}

// UJ-04.S2: a message to a duty that is running passes the quiet hours, only whoever is on duty reads it, and nobody mutes it.
func TestMessages_aDutyIsReachedAtOnce(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(zurich(2026, 9, 23, 17, 45))
	hort := func(who string, until time.Time) {
		s.onDuty = []people.Duty{{Key: "care:1", Name: "Hort", Until: until, People: []string{s.user(who)}}}
	}
	to := &commv1.Recipient{Kind: toDuty, Duty: "care:1"}
	start := func() error {
		_, err := s.messages.StartThread(s.as(mirjam), &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: leo, Recipient: to, Topic: "Abholung", Text: "Ich komme erst um 18:15."})
		return err
	}
	s.want("no duty is running", start(), codes.FailedPrecondition, "duty_over")
	hort(claudia, zurich(2026, 9, 23, 18, 30))
	s.exec(`INSERT INTO notification_preferences (user_id, category, choice, updated_at) SELECT $1::uuid, c, 'PORTAL', $2 FROM unnest(ARRAY['comm', 'comm.messages']) c`, s.user(claudia), s.clock.Now())
	form, err := s.messages.GetThreadForm(s.as(mirjam), &commv1.GetThreadFormRequest{StudentId: leo})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(form.Recipients, func(r *commv1.Recipient) bool { return r.Kind == toDuty })
	if i < 0 || form.Recipients[i].Name != "Hort" || !form.Recipients[i].DutyUntil.AsTime().Equal(zurich(2026, 9, 23, 18, 30)) || !slices.Equal(form.Recipients[i].OnDuty, []string{"Claudia Schmid"}) {
		t.Fatalf("the form offers the duty: %v", form.Recipients)
	}
	if err := start(); err != nil {
		t.Fatal(err)
	}
	id := get[string](s, `SELECT thread_id::text FROM threads`)
	s.wantReads("on duty", claudia, id, "Mirjam Keller: Ich komme erst um 18:15.")
	s.wantTold(claudia, "Eine dringende Nachricht an deinen Dienst.")
	if state := get[string](s, `SELECT mail_state FROM notifications WHERE user_id = $1::uuid`, s.user(claudia)); state != "IMMEDIATE" {
		t.Errorf("her email: %s", state)
	}
	list, err := s.messages.ListThreads(s.as(claudia), &commv1.ListThreadsRequest{})
	if err != nil || len(list.Duties) != 1 || list.Duties[0].Name != "Hort" || !list.Threads[0].Urgent || !list.Threads[0].Unread {
		t.Errorf("her inbox: %v %v", list, err)
	}
	if row := func() *commv1.ThreadRow { got, _ := s.thread(mirjam, id); return got.Thread }(); row.With != "Hort" || row.WithKind != toDuty {
		t.Errorf("for the family: %v", row)
	}
	if err := s.reply(claudia, id, "Alles gut."); err != nil {
		t.Fatal(err)
	}
	// Somebody else takes over: Claudia reads nothing more. When the duty is over nobody would read another message.
	hort(ruth, zurich(2026, 9, 23, 18, 30))
	s.wantReads("after her duty", claudia, id, noThread)
	s.wantReads("who takes over", ruth, id, "Mirjam Keller: Ich komme erst um 18:15.\nClaudia Schmid: Alles gut.")
	s.clock.Set(zurich(2026, 9, 23, 18, 30))
	s.want("after the duty", s.reply(mirjam, id, "Danke"), codes.FailedPrecondition, "duty_over")
	if got, _ := s.thread(mirjam, id); got.Closed != commv1.ThreadClosed_THREAD_CLOSED_DUTY || len(got.Messages) != 2 {
		t.Errorf("the family still reads it: %v", got)
	}
}

// Whom the messages of a family go to: her teachers, the office and finance; the staff write to the family of their children.
func TestMessages_whoWritesToWhom(t *testing.T) {
	s := newSite(t)
	leo, anna, mael := s.student("Leo", "Keller"), s.student("Anna", "Nussbaum"), s.student("Mael", "Wyss")
	names := func(who, student string, view corev1.Role) string {
		t.Helper()
		form, err := s.messages.GetThreadForm(s.as(who), &commv1.GetThreadFormRequest{StudentId: student, View: view})
		if err != nil {
			return strings.TrimPrefix(err.Error(), "rpc error: ")
		}
		var out []string
		for _, r := range form.Recipients {
			out = append(out, strings.TrimPrefix(r.Kind.String(), "RECIPIENT_KIND_")+" "+r.Name)
		}
		return strings.Join(append(out, form.WithoutAccess...), ", ")
	}
	esther := get[string](s, `SELECT email::text FROM users WHERE first_name = 'Esther' AND last_name = 'Nussbaum'`)
	bruno := get[string](s, `SELECT email::text FROM users WHERE first_name = 'Bruno' AND last_name = 'Nussbaum'`)
	everyone := corev1.Role_ROLE_UNSPECIFIED
	for _, c := range []struct{ what, who, student, want string }{
		{"a mother", esther, anna, "TEACHER Lukas Meier, TEACHER Ruth Ammann, OFFICE , FINANCE "},
		{"a coach", ruth, anna, "FAMILY Bruno Nussbaum, FAMILY Esther Nussbaum, TEACHER Lukas Meier"},
		{"a colleague who does not teach him", ruth, leo, "code = PermissionDenied desc = student"},
		{"the class teacher, one parent has not signed in yet", lukas, mael, "FAMILY Sandra Wyss, Reto Wyss"},
		{"the office", andrea, leo, "FAMILY Mirjam Keller"},
		{"finance", thomas, leo, "FAMILY Mirjam Keller"},
		{"a mother about another child", esther, leo, "code = PermissionDenied desc = student"},
	} {
		if got := names(c.who, c.student, everyone); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	// A student writes to her teachers, for herself, and they to her.
	norah := s.student("Norah", "Keller")
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, s.user(nora))
	if got := names(nora, "", everyone); got != "TEACHER Petra Lang, TEACHER Lukas Meier" {
		t.Errorf("a student: %s", got)
	}
	if got := names(lang, norah, everyone); got != "FAMILY Mirjam Keller, FAMILY Nora Keller, TEACHER Lukas Meier" {
		t.Errorf("her class teacher: %s", got)
	}
	own := s.begin(nora, norah, s.to(toTeacher, lang), "Darf ich früher gehen?")
	s.wantReads("her teacher", lang, own, "Nora Keller: Darf ich früher gehen?")
	s.wantReads("not her mother", mirjam, own, noThread)
	if err := s.reply(lang, own, "Ja."); err != nil {
		t.Fatal(err)
	}
	s.wantTold(nora, "Du hast eine neue Nachricht.")

	// A second teacher and the school admin read along when the mother says so.
	req := &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: anna, Recipient: s.to(toTeacher, ruth), CoTeacherId: s.user(lukas), WithAdmin: true, Topic: "Pausen", Text: "Anna ist oft allein."}
	out, err := s.messages.StartThread(s.as(esther), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{ruth, lukas, karin} {
		s.wantReads("reads along", who, out.ThreadId, "Esther Nussbaum: Anna ist oft allein.")
	}
	got, err := s.thread(esther, out.ThreadId)
	if err != nil || !slices.Equal(alongOf(got), []string{"Lukas Meier"}) || !got.WithAdmin || got.Thread.With != "Ruth Ammann" {
		t.Errorf("what the mother reads: %v %v", got, err)
	}
	s.wantReads("not the secretary", andrea, out.ThreadId, noThread)
	s.wantReads("not the father", bruno, out.ThreadId, noThread)
	if err := s.reply(lukas, out.ThreadId, "Ich schaue hin."); err != nil {
		t.Fatal(err)
	}
	s.wantTold(ruth, "Neue Nachricht zu Anna.", "Neue Nachricht zu Anna.")
	if got, _ = s.thread(lukas, out.ThreadId); (len(got.ReadsAlong) != 1 || got.ReadsAlong[0].Name != "Ruth Ammann") || got.Recipient.Name != "Esther Nussbaum" {
		t.Errorf("what the co-teacher reads: %v", got)
	}

	// The office and finance answer together; the other side of the house reads nothing.
	office, money := s.begin(mirjam, leo, s.to(toOffice, ""), "Neue Adresse"), s.begin(mirjam, leo, s.to(toFinance, ""), "Zur Rechnung")
	s.wantReads("the secretary", andrea, office, "Mirjam Keller: Neue Adresse")
	s.wantReads("the school admin", karin, office, "Mirjam Keller: Neue Adresse")
	s.wantReads("finance", thomas, office, noThread)
	s.wantReads("finance", thomas, money, "Mirjam Keller: Zur Rechnung")
	s.wantReads("the secretary", andrea, money, noThread)
	s.wantTold(andrea, "Neue Nachricht zu Leo.")
	s.wantTold(thomas, "Du hast eine neue Nachricht.")
	if err := s.reply(andrea, office, "Ist geändert."); err != nil {
		t.Fatal(err)
	}
	if got := s.topics(karin, corev1.Role_ROLE_SCHOOL_ADMIN); !slices.Contains(got, "Leo Keller with Mirjam Keller: Ist geändert.") {
		t.Errorf("her colleague answered, so nothing waits: %v", got)
	}

	for _, c := range []struct {
		what, who, why string
		code           codes.Code
		change         func(r *commv1.StartThreadRequest)
	}{
		{"no topic", mirjam, "topic", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.Topic = " " }},
		{"a long topic", mirjam, "topic", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.Topic = strings.Repeat("x", 81) }},
		{"no text", mirjam, "text", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.Text = "\n" }},
		{"a long text", mirjam, "text", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.Text = strings.Repeat("x", 4001) }},
		{"a teacher of another child", mirjam, "recipient", codes.PermissionDenied, func(r *commv1.StartThreadRequest) { r.Recipient = s.to(toTeacher, ruth) }},
		{"another family", mirjam, "recipient", codes.PermissionDenied, func(r *commv1.StartThreadRequest) { r.Recipient = s.to(toFamily, sandra) }},
		{"a colleague", ruth, "recipient", codes.PermissionDenied, func(r *commv1.StartThreadRequest) { r.StudentId, r.Recipient = anna, s.to(toTeacher, lukas) }},
		{"a co-teacher who does not teach him", mirjam, "co_teacher_id", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.CoTeacherId = s.user(ruth) }},
		{"the same teacher twice", mirjam, "co_teacher_id", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.CoTeacherId = s.user(lukas) }},
		{"the admin with the office", mirjam, "recipient", codes.InvalidArgument, func(r *commv1.StartThreadRequest) { r.Recipient, r.WithAdmin = s.to(toOffice, ""), true }},
		{"another child", mirjam, "student", codes.PermissionDenied, func(r *commv1.StartThreadRequest) { r.StudentId = anna }},
		{"no child", mirjam, "student", codes.PermissionDenied, func(r *commv1.StartThreadRequest) { r.StudentId = "x" }},
		{"six files", mirjam, "attachments", codes.InvalidArgument, func(r *commv1.StartThreadRequest) {
			r.AttachmentIds = []string{key(), key(), key(), key(), key(), key()}
		}},
	} {
		r := &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: leo, Recipient: s.to(toTeacher, lukas), Topic: "x", Text: "x"}
		c.change(r)
		_, err := s.messages.StartThread(s.as(c.who), r)
		s.want(c.what, err, c.code, c.why)
	}
}

// A right that ends ends the reading at once: the coach, the custody, the account; and a message nobody can read any more is not lost silently.
func TestMessages_aRightEnds(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	id := s.begin(sandra, mael, s.to(toTeacher, lukas), "Turnzeug")
	s.wantReads("the teacher", lukas, id, "Sandra Wyss: Turnzeug")
	link := `student_guardians sg SET %s FROM guardians g WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`
	flags := func(change string) { s.exec(`UPDATE `+strings.Replace(link, "%s", change, 1), s.user(sandra)) }
	flags(`custody = false, academic_view = false, billing = false, pickup = false, consent_authority = false, info_only = true`)
	s.wantReads("information-only", sandra, id, noThread)
	if n := len(s.topics(sandra, corev1.Role_ROLE_UNSPECIFIED)); n != 0 {
		t.Errorf("%d in her list", n)
	}
	s.want("to her", s.reply(lukas, id, "Es liegt im Fundbüro."), codes.FailedPrecondition, "family_gone")
	if got, _ := s.thread(lukas, id); got.Closed != commv1.ThreadClosed_THREAD_CLOSED_FAMILY {
		t.Errorf("what he reads: %v", got)
	}
	_, err := s.messages.GetThreadForm(s.as(sandra), &commv1.GetThreadFormRequest{StudentId: mael})
	s.want("a new one", err, codes.PermissionDenied, "student")
	// Whoever only pays asks finance, and nobody else.
	flags(`billing = true, info_only = false`)
	form, err := s.messages.GetThreadForm(s.as(sandra), &commv1.GetThreadFormRequest{})
	if err != nil || len(form.Recipients) != 1 || form.Recipients[0].Kind != toFinance {
		t.Errorf("who pays: %v %v", form, err)
	}
	money := s.begin(sandra, mael, s.to(toFinance, ""), "Rechnung")
	s.wantReads("who pays", sandra, money, "Du: Rechnung")
	s.wantReads("not the old one", sandra, id, noThread)
}

// taughtBy gives a student another coach and class teacher.
func (s *site) taughtBy(student, teacher string) {
	s.t.Helper()
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, student, s.user(teacher))
	s.exec(`UPDATE classes SET class_teacher_user_id = $2::uuid WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid ORDER BY active_period DESC LIMIT 1)`, student, s.user(teacher))
}

// A held message whose teacher does not teach the child any more in the morning: he is told nothing, she learns it.
func TestMessages_theTeacherIsGoneByMorning(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.clock.Set(zurich(2026, 9, 22, 20, 0))
	id := s.begin(sandra, mael, s.to(toTeacher, lukas), "Noch etwas.")
	s.taughtBy(mael, ruth)
	s.clock.Set(zurich(2026, 9, 23, 7, 30))
	s.run()
	s.wantTold(lukas)
	s.wantReads("the former teacher", lukas, id, noThread)
	s.wantTold(sandra, "Deine Nachricht zu Mael ist nicht angekommen: Lukas Meier ist nicht mehr zuständig. Bitte schreib jemand anderem.")
	s.want("another one to him", s.reply(sandra, id, "Hallo?"), codes.FailedPrecondition, "teacher_gone")
	if got, _ := s.thread(sandra, id); got.Closed != commv1.ThreadClosed_THREAD_CLOSED_TEACHER || len(got.Messages) != 1 {
		t.Errorf("she still reads what she wrote: %v", got)
	}
	// A locked account reads nothing either.
	other := s.begin(sandra, mael, s.to(toTeacher, ruth), "An die neue Lehrperson")
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(ruth))
	s.want("a locked teacher", s.reply(sandra, other, "Hallo?"), codes.FailedPrecondition, "teacher_gone")
}

// Each person a message has not reached yet is named with her own time: a teacher writes in the quiet hours of her colleague, and the mother has it
// at once. When the teacher it was written to stops, the colleague who stays reads on: the author is told, and the page says so.
func TestMessages_twoTeachers(t *testing.T) {
	s := newSite(t)
	anna := s.student("Anna", "Nussbaum")
	esther := get[string](s, `SELECT email::text FROM users WHERE first_name = 'Esther' AND last_name = 'Nussbaum'`)
	own := &commv1.QuietHours{From: "21:00", Until: "06:00"}
	if _, err := s.messages.SetQuietHours(s.as(lukas), &commv1.SetQuietHoursRequest{IdempotencyKey: key(), Own: own}); err != nil {
		t.Fatal(err)
	}
	out, err := s.messages.StartThread(s.as(esther), &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: anna, Recipient: s.to(toTeacher, ruth), CoTeacherId: s.user(lukas), Topic: "Pausen", Text: "Anna ist oft allein."})
	if err != nil {
		t.Fatal(err)
	}
	id := out.ThreadId
	waiting := func(who string) string {
		t.Helper()
		got, err := s.thread(who, id)
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, w := range got.Messages[len(got.Messages)-1].Waiting {
			list = append(list, w.Name+" "+w.Until.AsTime().In(clock.Zurich).Format("02.01. 15:04"))
		}
		return strings.Join(list, ", ")
	}
	s.clock.Set(zurich(2026, 9, 22, 20, 0))
	if err := s.reply(lukas, id, "Ich schaue morgen."); err != nil {
		t.Fatal(err)
	}
	if got := waiting(lukas); got != "Ruth Ammann 23.09. 07:30" {
		t.Errorf("Lukas writes in Ruth's quiet hours: %q waits", got)
	}
	s.wantReads("the mother has it", esther, id, "Du: Anna ist oft allein.\nLukas Meier: Ich schaue morgen.")
	if got := waiting(esther); got != "" {
		t.Errorf("the mother reads who waits for a message that is not hers: %q", got)
	}
	s.clock.Set(zurich(2026, 9, 22, 21, 30))
	if err := s.reply(esther, id, "Danke."); err != nil {
		t.Fatal(err)
	}
	if got := waiting(esther); got != "Lukas Meier 23.09. 06:00, Ruth Ammann 23.09. 07:30" {
		t.Errorf("the mother writes in both quiet hours: %q", got)
	}
	read, err := s.thread(esther, id)
	if err != nil {
		t.Fatal(err)
	}
	newest := read.Messages[len(read.Messages)-1].Id
	opens := func() {
		t.Helper()
		if _, err := s.messages.MarkThreadRead(s.as(esther), &commv1.MarkThreadReadRequest{ThreadId: id, MessageId: newest}); err != nil {
			t.Fatal(err)
		}
	}
	opens()

	// Before the morning Anna gets another coach: Ruth reads nothing more, Lukas, her class teacher, does.
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, anna, s.user(petra))
	if got := waiting(esther); got != "Lukas Meier 23.09. 06:00" {
		t.Errorf("Ruth does not get it any more: %q", got)
	}
	s.clock.Set(zurich(2026, 9, 23, 7, 30))
	s.run()
	s.wantReads("the former coach", ruth, id, noThread)
	told := s.told(esther)
	if told[len(told)-1] != "Deine Nachricht zu Anna: Ruth Ammann ist nicht mehr zuständig. Lukas Meier liest das Gespräch weiterhin." || len(told) != 2 {
		t.Errorf("the mother is told: %v", told)
	}
	s.clock.Set(zurich(2026, 9, 23, 22, 0))
	got, err := s.thread(esther, id)
	if err != nil || got.FormerTeacher != "Ruth Ammann" || got.Recipient.Name != "Lukas Meier" || !got.Recipient.QuietUntil.AsTime().Equal(zurich(2026, 9, 24, 6, 0)) || len(got.ReadsAlong) != 0 || got.Closed != 0 {
		t.Errorf("what the page says: %v %v", got, err)
	}
	if got := s.topics(esther, 0); len(got) != 1 || !strings.HasPrefix(strings.TrimPrefix(got[0], "*"), "Anna with Lukas Meier:") {
		t.Errorf("the list names who reads it now: %v", got)
	}
	if err := s.reply(esther, id, "Gute Nacht."); err != nil {
		t.Errorf("she writes on: %v", err)
	}
	if got := waiting(esther); got != "Lukas Meier 24.09. 06:00" {
		t.Errorf("to whoever still reads it: %q", got)
	}
	// Opening it settles the notice of the morning, although she had read every message before it came.
	if n := s.count(`notifications WHERE user_id = $1::uuid AND read_at IS NULL`, s.user(esther)); n != 1 {
		t.Errorf("%d notices wait before she opens it", n)
	}
	opens()
	if n := s.count(`notifications WHERE user_id = $1::uuid AND read_at IS NULL`, s.user(esther)); n != 0 {
		t.Errorf("%d notices of a conversation she opened still wait", n)
	}
}

// In the summer nothing ends by itself, also when the new school year has no classes yet; with its first day the new coach reads what is new.
func TestMessages_inTheSummer(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Danke für das Jahr")
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17') ON CONFLICT DO NOTHING`)
	s.clock.Set(zurich(2027, 7, 20, 10, 0))
	s.wantReads("in July", lukas, id, "Mirjam Keller: Danke für das Jahr")
	if err := s.reply(mirjam, id, "Schöne Ferien"); err != nil {
		t.Errorf("she writes in July: %v", err)
	}
	if err := s.reply(lukas, id, "Gleichfalls"); err != nil {
		t.Errorf("he answers in July: %v", err)
	}
	s.clock.Set(zurich(2027, 8, 16, 8, 0))
	s.wantReads("on the first day of a year in which he does not teach Leo", lukas, id, noThread)
	s.wantReads("she still reads it", mirjam, id, "Du: Danke für das Jahr\nDu: Schöne Ferien\nLukas Meier: Gleichfalls")
}

// Who teaches the child in a lesson is a teacher of hers as well, for the whole school year (people.TaughtGroups).
func TestMessages_aTeacherOfALesson(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.groups = map[string][]people.TaughtGroup{s.user(ruth): {{ID: "w", Name: "Werken", Students: []string{leo}}}}
	form, err := s.messages.GetThreadForm(s.as(mirjam), &commv1.GetThreadFormRequest{StudentId: leo})
	if err != nil || form.Recipients[1].Name != "Ruth Ammann" || form.Recipients[1].Parts[0] != commv1.TeacherPart_TEACHER_PART_SUBJECT {
		t.Fatalf("the form: %v %v", form, err)
	}
	id := s.begin(mirjam, leo, s.to(toTeacher, ruth), "Zum Werken")
	s.wantReads("the teacher of the lesson", ruth, id, "Mirjam Keller: Zum Werken")
	s.groups = nil
	s.wantReads("after he left the lesson", ruth, id, noThread)
}

// A teacher who is a father reads each side in its own view.
func TestMessages_twoRoles(t *testing.T) {
	s := newSite(t)
	mael, anna := s.student("Mael", "Wyss"), s.student("Anna", "Nussbaum")
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, s.user(lukas), s.clock.Now())
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, true, true, true, false, '[2026-08-17,)' FROM guardians WHERE user_id = $2::uuid`, anna, s.user(lukas))
	s.exec(`UPDATE users SET roles = roles | 1 WHERE user_id = $1::uuid`, s.user(lukas))
	s.begin(sandra, mael, s.to(toTeacher, lukas), "An den Lehrer")
	s.begin(lukas, anna, s.to(toTeacher, ruth), "Vom Vater")
	if got := s.topics(lukas, corev1.Role_ROLE_TEACHER); !slices.Equal(got, []string{"*Mael Wyss with Sandra Wyss: An den Lehrer"}) {
		t.Errorf("as a teacher: %v", got)
	}
	if got := s.topics(lukas, corev1.Role_ROLE_GUARDIAN); !slices.Equal(got, []string{"Anna with Ruth Ammann: Vom Vater"}) {
		t.Errorf("as a father: %v", got)
	}
	form, err := s.messages.GetThreadForm(s.as(lukas), &commv1.GetThreadFormRequest{View: corev1.Role_ROLE_GUARDIAN, StudentId: anna})
	if err != nil || form.Recipients[0].Name != "Ruth Ammann" || form.Recipients[1].Kind != toOffice {
		t.Errorf("he does not write to himself: %v %v", form, err)
	}
}

// What was read stays read, an older answer that comes late changes nothing, and long lists come in parts.
func TestMessages_readAndPages(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	id := s.begin(mirjam, leo, s.to(toTeacher, lukas), "Nachricht 0")
	for i := 1; i < 4; i++ {
		if err := s.reply(mirjam, id, "Nachricht "+string(rune('0'+i))); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.thread(lukas, id)
	mark := func(who, message string) error {
		_, err := s.messages.MarkThreadRead(s.as(who), &commv1.MarkThreadReadRequest{ThreadId: id, MessageId: message})
		return err
	}
	unread := func() bool { return strings.HasPrefix(s.topics(lukas, corev1.Role_ROLE_UNSPECIFIED)[0], "*") }
	if err := mark(lukas, got.Messages[2].Id); err != nil || !unread() {
		t.Errorf("one is left: %v", err)
	}
	bell := func() int {
		return s.count(`notifications WHERE user_id = $1::uuid AND read_at IS NULL`, s.user(lukas))
	}
	if bell() != 0 {
		t.Error("the notices of a conversation he looked at still wait")
	}
	if err := s.reply(mirjam, id, "Nachricht 4"); err != nil || bell() != 1 {
		t.Errorf("a new one is told: %v", err)
	}
	got, _ = s.thread(lukas, id)
	if err := mark(lukas, got.Messages[4].Id); err != nil || unread() || bell() != 0 {
		t.Errorf("all read: %v", err)
	}
	if err := mark(lukas, got.Messages[0].Id); err != nil || unread() {
		t.Errorf("an older one comes late: %v", err)
	}
	s.want("no message", mark(lukas, "x"), codes.InvalidArgument, "message_id")
	s.want("a stranger", mark(ruth, got.Messages[0].Id), codes.PermissionDenied, "thread")
	part, err := s.messages.GetThread(s.as(mirjam), &commv1.GetThreadRequest{ThreadId: id, Limit: 2})
	if err != nil || !part.Earlier || len(part.Messages) != 2 || part.Messages[0].Text != "Nachricht 3" {
		t.Errorf("the newest two: %v %v", part, err)
	}
	s.begin(mirjam, leo, s.to(toOffice, ""), strings.Repeat("Adresse ", 40))
	list, err := s.messages.ListThreads(s.as(mirjam), &commv1.ListThreadsRequest{Limit: 1})
	if err != nil || !list.More || len(list.Threads) != 1 || !strings.HasSuffix(list.Threads[0].Last, "…") {
		t.Errorf("the newest conversation: %v %v", list, err)
	}
}

// Two runs of the delivery at once tell the teacher once, and a double click sends one message.
func TestMessages_onceHoweverOftenItIsAsked(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.clock.Set(zurich(2026, 9, 22, 20, 0))
	req := &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: leo, Recipient: s.to(toTeacher, lukas), Topic: "Zahnarzt am Donnerstag", Text: "Leo muss um 10 Uhr gehen."}
	var wg sync.WaitGroup
	ids := make([]string, 4)
	for i := range ids {
		wg.Go(func() {
			if out, err := s.messages.StartThread(s.as(mirjam), req); err == nil {
				ids[i] = out.ThreadId
			}
		})
	}
	wg.Wait()
	if len(slices.Compact(ids)) != 1 || ids[0] == "" || s.count(`messages`) != 1 {
		t.Fatalf("four clicks: %v", ids)
	}
	for _, word := range []string{"Zahnarzt", "Leo", "10 Uhr"} {
		for _, table := range []string{`processed_commands WHERE position(convert_to($1, 'UTF8') in response) > 0`, `domain_events WHERE position(convert_to($1, 'UTF8') in payload) > 0`,
			`background_jobs WHERE position(convert_to($1, 'UTF8') in payload) > 0`, `notifications WHERE position(convert_to($1, 'UTF8') in payload) > 0`} {
			if n := s.count(table, word); n != 0 {
				t.Errorf("%q stands in %s", word, table)
			}
		}
	}
	s.clock.Set(zurich(2026, 9, 23, 7, 30))
	message := comm.StringPayload(get[string](s, `SELECT message_id::text FROM messages`))
	for range 4 {
		wg.Go(func() { _ = comm.DeliverJob(s.pool, s.clock, message) })
	}
	wg.Wait()
	s.wantTold(lukas, "Neue Nachricht zu Leo.")
	if err := comm.DeliverJob(s.pool, s.clock, []byte("x")); err != nil {
		t.Errorf("a job that cannot be read ends: %v", err)
	}
	s.exec(`DELETE FROM threads`)
	if err := comm.DeliverJob(s.pool, s.clock, message); err != nil {
		t.Errorf("a message that is gone: %v", err)
	}
}

// changed tells the feature that something about these people changed, as core does.
func (s *site) changed(ids ...string) {
	s.t.Helper()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		return s.hooks.PeopleChanged(context.Background(), tx, s.clock.Now(), ids...)
	}); err != nil {
		s.t.Fatal(err)
	}
}

// Whoever has a page open hears that a link, a right, an account or a coach changed.
func TestMessages_openPagesFollow(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.begin(sandra, mael, s.to(toTeacher, lukas), "Turnzeug")
	last := func(email string) bool {
		return get[bool](s, `SELECT 'user:' || $1 = ANY(scopes) FROM domain_events WHERE type = 'schulkern.comm.v1.MessagesChanged' ORDER BY event_id DESC LIMIT 1`, s.user(email))
	}
	for what, id := range map[string]string{"the child": mael, "her account": s.user(sandra), "the teacher": s.user(lukas),
		"the guardian": get[string](s, `SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, s.user(sandra))} {
		s.exec(`DELETE FROM domain_events`)
		s.changed(id)
		if !last(sandra) || !last(lukas) || last(mirjam) {
			t.Errorf("%s changed: not told to the two", what)
		}
	}
}

// UJ-04.E4: a program named .pdf never reaches the store, and a file is read by whoever reads its message, when it has arrived.
//
// @UJ-04.E4
func TestMessages_files(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	do := func(who, method, target string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		s.person = s.principal(who)
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest(method, target, bytes.NewReader(body)))
		return w
	}
	upload := func(who, name string, body []byte) *httptest.ResponseRecorder {
		return do(who, http.MethodPost, comm.MessageFilesPath+"?name="+url.QueryEscape(name), body)
	}
	program := append([]byte("MZ\x90\x00"), make([]byte, 25<<20)...)
	if w := upload(mirjam, "Lesetagebuch.pdf", program); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 25 MB .exe as .pdf: %d %s", w.Code, w.Body)
	}
	if w := upload(mirjam, "Lesetagebuch.pdf", program[:1<<20]); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a small one: %d %s", w.Code, w.Body)
	}
	if w := upload(kitchen, "a.pdf", []byte("%PDF-")); w.Code != http.StatusForbidden {
		t.Errorf("the kitchen: %d", w.Code)
	}
	if n := s.count(`message_attachments`); n != 0 {
		t.Fatalf("%d refused files are stored", n)
	}
	pdf := []byte("%PDF-1.4 Lesetagebuch")
	var stored struct{ ID string }
	if w := upload(mirjam, "Lesetagebuch.pdf", pdf); w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &stored) != nil {
		t.Fatalf("a PDF: %d %s", w.Code, w.Body)
	}
	file := comm.MessageFilesPath + "/" + stored.ID
	code := func(what, who string, want int) {
		t.Helper()
		if w := do(who, http.MethodGet, file, nil); w.Code != want || (want == http.StatusOK && !bytes.Equal(w.Body.Bytes(), pdf)) {
			t.Errorf("%s: %s gets %d", what, who, w.Code)
		}
	}
	code("before it is sent", mirjam, http.StatusOK)
	code("before it is sent", lukas, http.StatusNotFound)
	req := &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: s.student("Mael", "Wyss"), Recipient: s.to(toTeacher, lukas), Topic: "x", Text: "x", AttachmentIds: []string{stored.ID}}
	_, err := s.messages.StartThread(s.as(sandra), req)
	s.want("a file of another person", err, codes.InvalidArgument, "attachments")

	s.clock.Set(zurich(2026, 9, 22, 20, 0))
	req = &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: leo, Recipient: s.to(toTeacher, lukas), Topic: "Lesen", Text: "Hier", AttachmentIds: []string{stored.ID}}
	out, err := s.messages.StartThread(s.as(mirjam), req)
	if err != nil {
		t.Fatal(err)
	}
	code("while it waits", lukas, http.StatusNotFound)
	code("her own", mirjam, http.StatusOK)
	s.clock.Set(zurich(2026, 9, 23, 7, 30))
	code("in the morning", lukas, http.StatusOK)
	code("a stranger", sandra, http.StatusNotFound)
	if got, _ := s.thread(lukas, out.ThreadId); len(got.Messages[0].Attachments) != 1 || got.Messages[0].Attachments[0].Name != "Lesetagebuch.pdf" {
		t.Errorf("what he reads: %v", got)
	}
	s.taughtBy(leo, ruth)
	code("after he stopped teaching Leo", lukas, http.StatusNotFound)
}

// The announcements and the messages are two topics, each with a way of its own (UJ-04.S7).
func TestMessages_topicOfTheirOwn(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	now := s.clock.Now()
	for category, choice := range map[string]notify.Choice{comm.Name: notify.ChoiceDaily, comm.CategoryMessages: notify.ChoiceImmediate} {
		if err := notify.SetChoice(context.Background(), s.pool, now, s.user(mirjam), category, choice); err != nil {
			t.Fatal(err)
		}
	}
	s.publish(lukas, letter("Elternabend", s.klasse("3./4. Klasse")))
	s.run()
	s.begin(lukas, leo, s.to(toFamily, mirjam), "Leo hat das Turnzeug vergessen.")
	got := get[string](s, `SELECT string_agg(category || ' ' || mail_state, ', ' ORDER BY category) FROM notifications WHERE user_id = $1::uuid`, s.user(mirjam))
	if got != "comm DAILY, comm.messages IMMEDIATE" {
		t.Errorf("the emails: %s", got)
	}
}

// REQ-CUST-COMM-012: a push follows the quiet hours like the email: none in the evening, one in the morning.
func TestMessages_aPushWaitsForTheMorning(t *testing.T) {
	s := newSite(t)
	s.clock.Set(zurich(2026, 9, 22, 20, 15))
	s.exec(`WITH a AS (INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at)
			VALUES ($1::uuid, 'a', $2, 'b', $2, 1, 'MAGIC_LINK', $2, $2) RETURNING session_id)
		INSERT INTO push_subscriptions (session_id, endpoint, p256dh, auth, created_at, seen_at)
		SELECT session_id, 'https://fcm.googleapis.com/x', decode(repeat('04', 65), 'hex'), decode(repeat('00', 16), 'hex'), $2, $2 FROM a`, s.user(lukas), s.clock.Now())
	s.begin(mirjam, s.student("Leo", "Keller"), s.to(toTeacher, lukas), "Darf Leo danach direkt nach Hause?")
	for _, c := range []struct {
		at   time.Time
		want int
	}{{s.clock.Now(), 0}, {zurich(2026, 9, 23, 7, 29), 0}, {zurich(2026, 9, 23, 7, 30), 1}, {zurich(2026, 9, 23, 9, 0), 1}} {
		s.clock.Set(c.at)
		s.run()
		if n := s.count(`background_jobs WHERE kind = 'notify.push'`); n != c.want {
			t.Errorf("at %s: %d pushes, want %d", c.at.In(clock.Zurich).Format("15:04"), n, c.want)
		}
	}
}

// REQ-CUST-SAFE-012: a running duty says where the child is. Whom a pickup restriction names is offered none and finds none, also in a conversation
// from before: for her it reads like a duty that is over. The other guardian writes to it as before.
func TestMessages_aRestrictionHidesTheDuty(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	s.clock.Set(zurich(2026, 9, 23, 17, 45))
	s.onDuty = []people.Duty{{Key: "care:1", Name: "Hort", Until: zurich(2026, 9, 23, 18, 30), People: []string{s.user(claudia)}}}
	to := &commv1.Recipient{Kind: toDuty, Duty: "care:1"}
	start := func(who string) (string, error) {
		out, err := s.messages.StartThread(s.as(who), &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: mael, Recipient: to, Topic: "Abholung", Text: "Bis gleich."})
		return out.GetThreadId(), err
	}
	before, err := start(reto)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT $1::uuid, guardian_id, 'KESB 1', '[2026-09-23,)', $3 FROM guardians WHERE user_id = $2::uuid`,
		mael, s.user(reto), s.clock.Now())
	for who, want := range map[string]bool{reto: false, sandra: true} {
		form, err := s.messages.GetThreadForm(s.as(who), &commv1.GetThreadFormRequest{StudentId: mael})
		if err != nil || slices.ContainsFunc(form.Recipients, func(r *commv1.Recipient) bool { return r.Kind == toDuty }) != want {
			t.Errorf("%s is offered %v, %v", who, form.GetRecipients(), err)
		}
	}
	_, err = start(reto)
	s.want("a new conversation", err, codes.FailedPrecondition, "duty_over")
	s.want("another message", s.reply(reto, before, "Wo ist er?"), codes.FailedPrecondition, "duty_over")
	if got, err := s.thread(reto, before); err != nil || got.Closed != commv1.ThreadClosed_THREAD_CLOSED_DUTY || got.Recipient.GetDutyUntil() != nil || len(got.Recipient.GetOnDuty()) != 0 {
		t.Errorf("the page of the conversation: %v %v", got, err)
	}
	if _, err := start(sandra); err != nil {
		t.Errorf("the other guardian: %v", err)
	}
}
