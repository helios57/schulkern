package comm_test

import (
	"cmp"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// every calls each RPC of the feature with a valid request for a person.
func (s *site) every(ctx context.Context, id string) map[string]func() error {
	a, f, c := s.announcements, s.conferences, s.settings
	return map[string]func() error{
		"ListAnnouncements": func() error { _, err := a.ListAnnouncements(ctx, &commv1.ListAnnouncementsRequest{}); return err },
		"GetAnnouncement": func() error {
			_, err := a.GetAnnouncement(ctx, &commv1.GetAnnouncementRequest{AnnouncementId: id})
			return err
		},
		"GetAnnouncementForm": func() error { _, err := a.GetAnnouncementForm(ctx, &commv1.GetAnnouncementFormRequest{}); return err },
		"CountAudience": func() error {
			_, err := a.CountAudience(ctx, &commv1.CountAudienceRequest{Audience: &commv1.Audience{Kind: school}})
			return err
		},
		"SaveAnnouncement": func() error {
			_, err := a.SaveAnnouncement(ctx, &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), Content: letter("x", &commv1.Audience{Kind: school})})
			return err
		},
		"CancelAnnouncement": func() error {
			_, err := a.CancelAnnouncement(ctx, &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: id})
			return err
		},
		"DeleteAnnouncement": func() error {
			_, err := a.DeleteAnnouncement(ctx, &commv1.DeleteAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: id})
			return err
		},
		"RegisterChild": func() error {
			_, err := a.RegisterChild(ctx, &commv1.RegisterChildRequest{IdempotencyKey: key(), AnnouncementId: id, StudentId: id})
			return err
		},
		"WithdrawRequest": func() error {
			_, err := a.WithdrawRequest(ctx, &commv1.WithdrawRequestRequest{IdempotencyKey: key(), AnnouncementId: id, StudentId: id})
			return err
		},
		"ListRegistrations": func() error {
			_, err := a.ListRegistrations(ctx, &commv1.ListRegistrationsRequest{AnnouncementId: id})
			return err
		},
		"ExportRegistrations": func() error {
			_, err := a.ExportRegistrations(ctx, &commv1.ExportRegistrationsRequest{AnnouncementId: id})
			return err
		},
		"MarkAnnouncementRead": func() error {
			_, err := a.MarkAnnouncementRead(ctx, &commv1.MarkAnnouncementReadRequest{AnnouncementId: id})
			return err
		},
		"GetReadReceipts": func() error {
			_, err := a.GetReadReceipts(ctx, &commv1.GetReadReceiptsRequest{AnnouncementId: id})
			return err
		},
		"RemindUnread": func() error {
			_, err := a.RemindUnread(ctx, &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: id})
			return err
		},
		"ListFamilyConferences": func() error {
			_, err := f.ListFamilyConferences(ctx, &commv1.ListFamilyConferencesRequest{})
			return err
		},
		"BookConference": func() error {
			_, err := f.BookConference(ctx, &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: id, StudentId: id})
			return err
		},
		"JoinConference": func() error {
			_, err := f.JoinConference(ctx, &commv1.JoinConferenceRequest{IdempotencyKey: key(), BookingId: id})
			return err
		},
		"CancelConference": func() error {
			_, err := f.CancelConference(ctx, &commv1.CancelConferenceRequest{IdempotencyKey: key(), BookingId: id})
			return err
		},
		"ListTeacherConferences": func() error {
			_, err := f.ListTeacherConferences(ctx, &commv1.ListTeacherConferencesRequest{})
			return err
		},
		"GetConferenceForm": func() error {
			_, err := f.GetConferenceForm(ctx, &commv1.GetConferenceFormRequest{})
			return err
		},
		"PublishConferences": func() error {
			_, err := f.PublishConferences(ctx, &commv1.PublishConferencesRequest{IdempotencyKey: key(), Audience: &commv1.Audience{Kind: coaches}, Day: day(2026, 10, 7), First: "16:00", Count: 1, Minutes: 30})
			return err
		},
		"MoveConference": func() error {
			_, err := f.MoveConference(ctx, &commv1.MoveConferenceRequest{IdempotencyKey: key(), BookingId: id, SlotId: id})
			return err
		},
		"CancelConferenceDay": func() error {
			_, err := f.CancelConferenceDay(ctx, &commv1.CancelConferenceDayRequest{IdempotencyKey: key(), Day: day(2026, 10, 7)})
			return err
		},
		"RemoveConferenceSlot": func() error {
			_, err := f.RemoveConferenceSlot(ctx, &commv1.RemoveConferenceSlotRequest{IdempotencyKey: key(), SlotId: id})
			return err
		},
		"EnterConference": func() error {
			_, err := f.EnterConference(ctx, &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: id})
			return err
		},
		"GetPhoneList": func() error {
			_, err := s.phones.GetPhoneList(ctx, &commv1.GetPhoneListRequest{ListId: id})
			return err
		},
		"GetSchoolPhoneList": func() error {
			_, err := s.phones.GetSchoolPhoneList(ctx, &commv1.GetSchoolPhoneListRequest{})
			return err
		},
		"ExportPhoneListPdf": func() error {
			_, err := s.phones.ExportPhoneListPdf(ctx, &commv1.ExportPhoneListPdfRequest{})
			return err
		},
		"GetPhoneEntries": func() error {
			_, err := s.phones.GetPhoneEntries(ctx, &commv1.GetPhoneEntriesRequest{StudentId: id})
			return err
		},
		"SavePhoneEntry": func() error {
			_, err := s.phones.SavePhoneEntry(ctx, &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: id, Label: "x", Number: mirjamCell})
			return err
		},
		"RemovePhoneEntry": func() error {
			_, err := s.phones.RemovePhoneEntry(ctx, &commv1.RemovePhoneEntryRequest{IdempotencyKey: key(), EntryId: id})
			return err
		},
		"ConfirmPhoneEntries": func() error {
			_, err := s.phones.ConfirmPhoneEntries(ctx, &commv1.ConfirmPhoneEntriesRequest{IdempotencyKey: key()})
			return err
		},
		"ListThreads": func() error { _, err := s.messages.ListThreads(ctx, &commv1.ListThreadsRequest{}); return err },
		"GetThread":   func() error { _, err := s.messages.GetThread(ctx, &commv1.GetThreadRequest{ThreadId: id}); return err },
		"GetThreadForm": func() error {
			_, err := s.messages.GetThreadForm(ctx, &commv1.GetThreadFormRequest{StudentId: id})
			return err
		},
		"StartThread": func() error {
			_, err := s.messages.StartThread(ctx, &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: id, Topic: "x", Text: "x"})
			return err
		},
		"SendMessage": func() error {
			_, err := s.messages.SendMessage(ctx, &commv1.SendMessageRequest{IdempotencyKey: key(), ThreadId: id, Text: "x"})
			return err
		},
		"MarkThreadRead": func() error {
			_, err := s.messages.MarkThreadRead(ctx, &commv1.MarkThreadReadRequest{ThreadId: id, MessageId: id})
			return err
		},
		"GetQuietHours":  func() error { _, err := s.messages.GetQuietHours(ctx, &commv1.GetQuietHoursRequest{}); return err },
		"GetOutOfOffice": func() error { _, err := s.messages.GetOutOfOffice(ctx, &commv1.GetOutOfOfficeRequest{}); return err },
		"SetOutOfOffice": func() error {
			_, err := s.messages.SetOutOfOffice(ctx, &commv1.SetOutOfOfficeRequest{IdempotencyKey: key()})
			return err
		},
		"SetQuietHours": func() error {
			_, err := s.messages.SetQuietHours(ctx, &commv1.SetQuietHoursRequest{IdempotencyKey: key()})
			return err
		},
		"ListConsents": func() error { _, err := s.consents.ListConsents(ctx, &commv1.ListConsentsRequest{}); return err },
		"SetPhotoConsent": func() error {
			_, err := s.consents.SetPhotoConsent(ctx, &commv1.SetPhotoConsentRequest{IdempotencyKey: key(), StudentId: id, Reach: forClass})
			return err
		},
		"AnswerConsent": func() error {
			_, err := s.consents.AnswerConsent(ctx, &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: id, StudentId: id})
			return err
		},
		"GetCommSettings": func() error { _, err := c.GetCommSettings(ctx, &commv1.GetCommSettingsRequest{}); return err },
		"SaveCommSettings": func() error {
			_, err := c.SaveCommSettings(ctx, &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: &commv1.CommSettings{AttachmentTypes: []string{"application/pdf"}, AttachmentMaxMb: 5}})
			return err
		},
	}
}

// Without a session every RPC answers UNAUTHENTICATED; without a database INTERNAL, and never a detail.
func TestFaults(t *testing.T) {
	s := newSite(t)
	for name, call := range s.every(context.Background(), key()) {
		if err := call(); status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, err)
		}
	}
	calls, person := s.every(s.as(karin), key()), s.principal(karin)
	s.pool.Close()
	for name, call := range calls {
		if err := call(); status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal" {
			t.Errorf("%s without a database: %v", name, err)
		}
	}
	s.person = person
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodPost, comm.FilesPath+"?name=a.pdf", strings.NewReader("%PDF-")),
		httptest.NewRequest(http.MethodGet, comm.FilesPath+"/"+key(), nil),
		httptest.NewRequest(http.MethodGet, comm.MessageFilesPath+"/"+key(), nil),
	} {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"internal"`) {
			t.Errorf("%s %s: %d %s", r.Method, r.URL.Path, w.Code, w.Body)
		}
	}
}

// breaker is the database going away in the middle of a command: the query with the number at gets a cancelled context.
type breaker struct{ at, n atomic.Int32 }

func (b *breaker) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if b.n.Add(1) != b.at.Load() {
		return ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func (*breaker) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// state is everything a command may write: nothing of a command that failed is left.
const state = `SELECT concat_ws('|', (SELECT count(*) FROM announcements), (SELECT coalesce(sum(row_version), 0) FROM announcements), (SELECT count(*) FROM announcement_students),
	(SELECT count(*) FROM announcement_responses), (SELECT count(*) FROM announcement_changes), (SELECT count(*) FROM comm_sendings), (SELECT count(*) FROM read_receipts), (SELECT count(*) FROM override_requests WHERE status = 'PENDING'),
	(SELECT count(*) FROM processed_commands), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM notifications), (SELECT count(*) FROM admin_audit_log), (SELECT row_version FROM comm_settings),
	(SELECT count(*) FROM comm_sending_recipients WHERE sent_at IS NOT NULL), (SELECT count(*) FROM conference_series), (SELECT count(*) FROM conference_slots WHERE NOT removed),
	(SELECT count(*) FROM conference_bookings WHERE status = 'CONFIRMED'), (SELECT count(*) FROM conference_booking_attendees), (SELECT count(*) FROM phone_entries), (SELECT count(*) FROM phone_entry_log), (SELECT count(*) FROM phone_entry_seen), (SELECT count(*) FROM photo_consents WHERE granted), (SELECT count(*) FROM photo_tags),
	(SELECT count(*) FROM threads), (SELECT count(*) FROM messages), (SELECT count(*) FROM message_deliveries WHERE told_at IS NOT NULL), (SELECT count(*) FROM thread_reads), (SELECT count(*) FROM quiet_hours), (SELECT count(*) FROM out_of_office), (SELECT coalesce(max(row_version), 0) FROM out_of_office),
	(SELECT count(*) FROM out_of_office WHERE ended_told_at IS NOT NULL),
	(SELECT count(*) FROM background_jobs))`

// Whatever query of a command fails, the caller reads INTERNAL and nothing of the command is stored; the same command then runs.
func TestCommands_areWholeOrNothing(t *testing.T) {
	s := newSite(t)
	config := s.pool.Config().Copy()
	b := &breaker{}
	config.ConnConfig.Tracer = b
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	x := wire(t, pool, s.clock)
	try := func(what string, call func() error) {
		t.Helper()
		for at := int32(1); ; at++ {
			before := get[string](s, state)
			b.n.Store(0)
			b.at.Store(at)
			err := call()
			if b.n.Load() < at {
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				return
			}
			// A failure after the commit has nothing left to undo; every other one is told and leaves no trace.
			if err == nil {
				continue
			}
			if status.Code(err) != codes.Internal && status.Code(err) != codes.Unknown {
				t.Fatalf("%s, query %d: %v", what, at, err)
			}
			if after := get[string](s, state); after != before {
				t.Fatalf("%s, query %d: %s, before %s", what, at, after, before)
			}
			if at > 200 {
				t.Fatalf("%s never succeeds", what)
			}
		}
	}
	teacher, guardian, admin := s.as(lukas), s.as(sandra), s.as(karin)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	var a *commv1.Announcement
	save := func(ctx context.Context, content *commv1.AnnouncementContent, publish bool) func() error {
		return func() error {
			req := &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.GetId(), Version: a.GetVersion(), Content: content, Publish: publish}
			out, err := x.announcements.SaveAnnouncement(ctx, req)
			if err == nil {
				a = out.Announcement
			}
			return err
		}
	}
	wald := s.excursion()
	wald.Audience = &commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: []string{leo, mael}}
	try("a draft", save(teacher, wald, false))
	try("publishing", save(teacher, wald, true))
	try("the sending", func() error {
		_, err := comm.SendSome(pool, s.clock)(context.Background())
		return err
	})
	var thread string
	try("a conversation", func() error {
		out, err := x.messages.StartThread(guardian, &commv1.StartThreadRequest{IdempotencyKey: key(), StudentId: mael, Recipient: s.to(toTeacher, lukas), WithAdmin: true, Topic: "Lesen", Text: "Hallo"})
		thread = out.GetThreadId()
		return err
	})
	try("an answer", func() error {
		_, err := x.messages.SendMessage(teacher, &commv1.SendMessageRequest{IdempotencyKey: key(), ThreadId: thread, Text: "Guten Tag"})
		return err
	})
	try("reading it", func() error {
		_, err := x.messages.MarkThreadRead(teacher, &commv1.MarkThreadReadRequest{ThreadId: thread, MessageId: get[string](s, `SELECT message_id::text FROM messages WHERE from_family`)})
		return err
	})
	try("his quiet hours", func() error {
		_, err := x.messages.SetQuietHours(teacher, &commv1.SetQuietHoursRequest{IdempotencyKey: key(), Own: &commv1.QuietHours{From: "18:00", Until: "07:00"}})
		return err
	})
	stand := func(delegate string, first, last int) func() error {
		return func() error {
			a := &commv1.Absence{FirstDay: day(2026, 9, first), LastDay: day(2026, 9, last), DelegateId: s.user(delegate)}
			if have := s.absent(lukas); len(have) > 0 {
				a.Id, a.Version = have[0].Id, have[0].Version
			}
			_, err := x.messages.SetOutOfOffice(teacher, &commv1.SetOutOfOfficeRequest{IdempotencyKey: key(), Absence: a})
			return err
		}
	}
	try("his absence", stand(ruth, 21, 22))
	try("another colleague", stand(hofer, 21, 21))
	try("a message while he is away", func() error {
		_, err := x.messages.SendMessage(guardian, &commv1.SendMessageRequest{IdempotencyKey: key(), ThreadId: thread, Text: "Noch etwas"})
		return err
	})
	try("the list, the page and the form", func() error {
		_, err := x.messages.ListThreads(teacher, &commv1.ListThreadsRequest{})
		_, err2 := x.messages.GetThread(guardian, &commv1.GetThreadRequest{ThreadId: thread})
		_, err3 := x.messages.GetThreadForm(teacher, &commv1.GetThreadFormRequest{StudentId: mael})
		return cmp.Or(err, err2, err3)
	})
	try("the reminder", func() error {
		_, err := x.announcements.RemindUnread(teacher, &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: a.Id})
		return err
	})
	try("opening it", func() error {
		_, err := x.announcements.MarkAnnouncementRead(guardian, &commv1.MarkAnnouncementReadRequest{AnnouncementId: a.Id})
		return err
	})
	register := func(coming bool, answers ...bool) func() error {
		return func() error {
			_, err := x.announcements.RegisterChild(guardian, &commv1.RegisterChildRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael, Coming: coming, Answers: answers, Questions: s.excursion().Event.Questions[:len(answers)]})
			return err
		}
	}
	try("registering", register(true, false))
	moved := s.excursion()
	moved.Event.StartsAt = "09:00"
	try("a change", save(teacher, moved, false))
	s.clock.Set(time.Date(2026, 10, 3, 9, 0, 0, 0, clock.Zurich))
	absence := &wrapperspb.StringValue{Value: get[string](s, `SELECT absence_id::text FROM out_of_office`)}
	payload, _ := proto.Marshal(absence)
	try("the end of his absence", func() error { return comm.AbsenceJob(pool, s.clock, payload) })
	try("asking", register(true, true))
	try("taking it back", func() error {
		_, err := x.announcements.WithdrawRequest(guardian, &commv1.WithdrawRequestRequest{IdempotencyKey: key(), AnnouncementId: a.Id, StudentId: mael})
		return err
	})
	try("asking again", register(true, true))
	try("the decision", func() error {
		id := get[string](s, `SELECT request_id::text FROM override_requests WHERE status = 'PENDING'`)
		_, err := x.requests.DecideOverrideRequest(teacher, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: id, Approve: true, Reason: "Ja"})
		return err
	})
	for name, call := range map[string]func() error{
		"the list": func() error {
			_, err := x.announcements.ListAnnouncements(admin, &commv1.ListAnnouncementsRequest{})
			return err
		},
		"a teacher's list": func() error {
			_, err := x.announcements.ListAnnouncements(s.as(hofer), &commv1.ListAnnouncementsRequest{})
			return err
		},
		"the page": func() error {
			_, err := x.announcements.GetAnnouncement(guardian, &commv1.GetAnnouncementRequest{AnnouncementId: a.Id})
			return err
		},
		"the form": func() error {
			_, err := x.announcements.GetAnnouncementForm(teacher, &commv1.GetAnnouncementFormRequest{})
			return err
		},
		"the reach": func() error {
			_, err := x.announcements.CountAudience(teacher, &commv1.CountAudienceRequest{Audience: wald.Audience})
			return err
		},
		"the reach of the coachees": func() error {
			_, err := x.announcements.CountAudience(teacher, &commv1.CountAudienceRequest{Audience: &commv1.Audience{Kind: coaches}})
			return err
		},
		"the registrations": func() error {
			_, err := x.announcements.ExportRegistrations(teacher, &commv1.ExportRegistrationsRequest{AnnouncementId: a.Id})
			return err
		},
	} {
		try(name, call)
	}
	try("the cancellation", func() error {
		_, err := x.announcements.CancelAnnouncement(teacher, &commv1.CancelAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: a.Version})
		return err
	})
	a = nil
	try("another draft", save(admin, letter("Brief", wald.Audience), false))
	try("its deletion", func() error {
		_, err := x.announcements.DeleteAnnouncement(admin, &commv1.DeleteAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: a.Id, Version: a.Version})
		return err
	})
	var c *commv1.TeacherConference
	try("offering slots", func() error {
		req := afternoon(wald.Audience)
		req.RoomId, req.SeparateParents = get[string](s, `SELECT room_id::text FROM rooms ORDER BY name LIMIT 1`), false
		out, err := x.conferences.PublishConferences(teacher, req)
		c = out.GetConference()
		return err
	})
	try("the form of the slots", func() error {
		_, err := x.conferences.GetConferenceForm(admin, &commv1.GetConferenceFormRequest{TeacherId: s.user(lukas)})
		return err
	})
	var held *commv1.FamilyBooking
	try("booking", func() error {
		out, err := x.conferences.BookConference(guardian, &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: c.Slots[0].SlotId, StudentId: mael})
		held = out.GetBooking()
		return err
	})
	try("moving", func() error {
		_, err := x.conferences.MoveConference(guardian, &commv1.MoveConferenceRequest{IdempotencyKey: key(), BookingId: held.BookingId, SlotId: c.Slots[4].SlotId})
		return err
	})
	father := s.as(reto)
	try("the question", func() error {
		_, err := x.conferences.BookConference(father, &commv1.BookConferenceRequest{IdempotencyKey: key(), SlotId: c.Slots[1].SlotId, StudentId: mael})
		return err
	})
	try("joining", func() error {
		_, err := x.conferences.JoinConference(father, &commv1.JoinConferenceRequest{IdempotencyKey: key(), BookingId: held.BookingId})
		return err
	})
	try("the family's page", func() error {
		_, err := x.conferences.ListFamilyConferences(father, &commv1.ListFamilyConferencesRequest{})
		return err
	})
	try("the teacher's page", func() error {
		_, err := x.conferences.ListTeacherConferences(teacher, &commv1.ListTeacherConferencesRequest{})
		return err
	})
	try("signing off", func() error {
		_, err := x.conferences.CancelConference(father, &commv1.CancelConferenceRequest{IdempotencyKey: key(), BookingId: held.BookingId, SlotId: c.Slots[4].SlotId})
		return err
	})
	try("cancelling for the family", func() error {
		_, err := x.conferences.CancelConference(teacher, &commv1.CancelConferenceRequest{IdempotencyKey: key(), BookingId: held.BookingId, SlotId: c.Slots[4].SlotId, RemoveSlot: true})
		return err
	})
	try("entering", func() error {
		_, err := x.conferences.EnterConference(teacher, &commv1.EnterConferenceRequest{IdempotencyKey: key(), SlotId: c.Slots[1].SlotId, StudentId: mael, Guardians: []string{s.user(reto)}})
		return err
	})
	try("taking a slot back", func() error {
		_, err := x.conferences.RemoveConferenceSlot(teacher, &commv1.RemoveConferenceSlotRequest{IdempotencyKey: key(), SlotId: c.Slots[2].SlotId})
		return err
	})
	s.infoOnly(reto, mael)
	try("the look in the morning", func() error { return comm.FollowSeriesJob(pool, s.clock, comm.StringPayload(c.SeriesId)) })
	try("cancelling the day", func() error {
		_, err := x.conferences.CancelConferenceDay(admin, &commv1.CancelConferenceDayRequest{IdempotencyKey: key(), TeacherId: s.user(lukas), Day: day(2026, 10, 7)})
		return err
	})
	s.phone(sandra, "MOBILE", sandraCell)
	entry := &commv1.SavePhoneEntryRequest{StudentId: mael, Label: "Mami", Number: sandraCell, TextVersion: 2, Per: byLevel}
	try("releasing a number", func() error {
		entry.IdempotencyKey = key()
		_, err := x.phones.SavePhoneEntry(guardian, entry)
		return err
	})
	held2 := s.entry(mael, "Mami")
	try("changing it", func() error {
		_, err := x.phones.SavePhoneEntry(guardian, &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: mael, EntryId: held2.Id, Version: held2.Version, Label: "Sandra", Number: sandraCell, TextVersion: 2, Per: byLevel})
		return err
	})
	s.exec(`INSERT INTO no_handovers (student_id, person_name, entered_at) VALUES ($1::uuid, 'Karl Hug', '2026-01-01')`, mael)
	try("the phone list", func() error { _, err := x.phones.GetPhoneList(guardian, &commv1.GetPhoneListRequest{}); return err })
	try("every list", func() error {
		_, err := x.phones.GetSchoolPhoneList(teacher, &commv1.GetSchoolPhoneListRequest{})
		return err
	})
	try("the entries", func() error {
		_, err := x.phones.GetPhoneEntries(guardian, &commv1.GetPhoneEntriesRequest{})
		return err
	})
	try("the file", func() error {
		_, err := x.phones.ExportPhoneListPdf(teacher, &commv1.ExportPhoneListPdfRequest{})
		return err
	})
	try("confirming", func() error {
		_, err := x.phones.ConfirmPhoneEntries(guardian, &commv1.ConfirmPhoneEntriesRequest{IdempotencyKey: key()})
		return err
	})
	try("withdrawing it", func() error {
		_, err := x.phones.RemovePhoneEntry(guardian, &commv1.RemovePhoneEntryRequest{IdempotencyKey: key(), EntryId: held2.Id})
		return err
	})
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	try("the end of a link", func() error {
		_, err := x.people.UnlinkGuardian(admin, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra)})
		return err
	})
	try("the look at the entries", func() error { return comm.PhonesJob(pool, s.clock) })
	s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), NULL) WHERE guardian_id = $1::uuid`, s.guardian(sandra)) // her link again
	s.authority()
	agree := func(granted bool) func() error {
		return func() error {
			_, err := x.consents.SetPhotoConsent(guardian, &commv1.SetPhotoConsentRequest{IdempotencyKey: key(), StudentId: mael, Reach: forClass, Granted: granted, TextVersion: 1})
			return err
		}
	}
	try("the photo consent", agree(true))
	s.takeOver()
	pictures := letter("Fotos", s.klasse("3./4. Klasse"))
	pictures.Photos = []*commv1.Photo{s.taken(lukas, mael)}
	var album *commv1.Announcement
	try("publishing photos", func() (err error) {
		out, err := x.announcements.SaveAnnouncement(teacher, &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), Content: pictures, Publish: true})
		album = out.GetAnnouncement()
		return err
	})
	try("reading the photos", func() error {
		_, err := x.announcements.GetAnnouncement(guardian, &commv1.GetAnnouncementRequest{AnnouncementId: album.Id})
		return err
	})
	try("revoking the consent", agree(false))
	s.takeOver()
	trip := s.theatre()
	trip.Audience, trip.Consent.AnswerUntil = s.klasse("3./4. Klasse"), day(2026, 12, 1)
	form := s.publish(lukas, trip)
	try("answering the form", func() error {
		_, err := x.consents.AnswerConsent(guardian, &commv1.AnswerConsentRequest{IdempotencyKey: key(), AnnouncementId: form.Id, StudentId: mael, Agrees: true, Version: 1})
		return err
	})
	try("the consents", func() error { _, err := x.consents.ListConsents(guardian, &commv1.ListConsentsRequest{}); return err })
	try("changing the form", func() error {
		trip.Title = "Theaterbesuch in Bern"
		_, err := x.announcements.SaveAnnouncement(teacher, &commv1.SaveAnnouncementRequest{IdempotencyKey: key(), AnnouncementId: form.Id, Version: form.Version, Content: trip, Publish: true, AskAgain: true})
		return err
	})
	try("reminding of the form", func() error {
		_, err := x.announcements.RemindUnread(teacher, &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: form.Id})
		return err
	})
	paper := s.photoRequest(mael, forPublic, true)
	paper.GuardianUserId, paper.Note = s.user(sandra), "Ordner 3"
	enter := func() error { _, err := x.consents.SetPhotoConsent(admin, paper); return err }
	try("a paper", enter)
	paper = s.photoRequest(mael, forPublic, false)
	paper.GuardianUserId, paper.Note = s.user(sandra), "Telefon"
	try("another paper", enter)
	var open []*commv1.PhotoTakedown
	try("the public photos", func() error {
		out, err := x.consents.ListTakedowns(admin, &commv1.ListTakedownsRequest{})
		open = out.GetTakedowns()
		return err
	})
	try("one is checked", func() error {
		_, err := x.consents.SettleTakedown(admin, &commv1.SettleTakedownRequest{IdempotencyKey: key(), TakedownId: open[0].TakedownId})
		return err
	})
	s.mustConsent(sandra, mael, forSchool, true)
	config2, err := s.settings.GetCommSettings(admin, &commv1.GetCommSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	version := int64(1)
	config2.Settings.PhotoAudiences[1].Description = "Alle"
	try("the settings", func() error {
		_, err := x.settings.SaveCommSettings(admin, &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: &commv1.CommSettings{Version: version, AttachmentTypes: []string{"image/png"}, AttachmentMaxMb: 5,
			PhotoAudiences: config2.Settings.PhotoAudiences}, EndConsents: true})
		return err
	})
}
