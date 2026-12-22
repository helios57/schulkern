package comm_test

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// UJ-04.S9: the counter per household, and the reminder to the households that have not opened the announcement.
func TestReceipts_countHouseholdsAndRemindTheOthers(t *testing.T) {
	s := newSite(t)
	s.apart()
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.graf(mael)
	a := s.publish(lukas, letter("Treffpunkt", &commv1.Audience{Kind: inGroup, GroupName: "Waldgruppe", Ids: []string{leo, mael}}))
	s.run()
	read := func(who string) {
		t.Helper()
		if _, err := s.announcements.MarkAnnouncementRead(s.as(who), &commv1.MarkAnnouncementReadRequest{AnnouncementId: a.Id}); err != nil {
			t.Fatal(err)
		}
	}
	counter := func() (read, all int32, homes string) {
		t.Helper()
		out, err := s.announcements.GetReadReceipts(s.as(lukas), &commv1.GetReadReceiptsRequest{AnnouncementId: a.Id})
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, h := range out.Receipts.Households {
			rows = append(rows, strings.Join(h.Guardians, "+")+":"+strings.Join(h.Children, "+"))
		}
		return out.Receipts.Read, int32(len(out.Receipts.Households)), strings.Join(rows, " ")
	}
	remind := func() (*commv1.RemindUnreadResponse, error) {
		return s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: a.Id})
	}
	if n, of, homes := counter(); n != 0 || of != 3 || homes != "Mirjam Keller:Leo Reto Wyss:Mael Sandra Wyss:Mael" {
		t.Fatalf("%d / %d: %s", n, of, homes)
	}
	unread := func(who string) bool {
		t.Helper()
		list, err := s.announcements.ListAnnouncements(s.as(who), &commv1.ListAnnouncementsRequest{})
		if err != nil || len(list.Received) != 1 {
			t.Fatalf("%v %v", list, err)
		}
		return list.Received[0].Unread
	}
	if !unread(mirjam) {
		t.Error("it is new for Mirjam")
	}
	read(mirjam)
	first := get[time.Time](s, `SELECT first_read_at FROM read_receipts`)
	s.clock.Advance(time.Hour)
	read(mirjam) // opened again: the first time counts
	read(daniel) // information-only: his own list knows it, the counter does not
	if n, of, _ := counter(); n != 1 || of != 3 || unread(mirjam) || unread(daniel) {
		t.Errorf("after Mirjam: %d / %d", n, of)
	}
	if again := get[time.Time](s, `SELECT min(first_read_at) FROM read_receipts`); !again.Equal(first) {
		t.Errorf("the first time moved from %v to %v", first, again)
	}
	mine, _ := s.announcements.ListAnnouncements(s.as(lukas), &commv1.ListAnnouncementsRequest{})
	if r := mine.Written[0]; r.Households != 3 || r.HouseholdsRead != 1 {
		t.Errorf("Lukas's list: %v", r)
	}

	out, err := remind()
	if err != nil || out.Reminded != 2 || out.Receipts.RemindedAt == nil {
		t.Fatalf("the reminder: %v %v", out, err)
	}
	s.run()
	news, reminder := "Neue Mitteilung: «Treffpunkt»", "Erinnerung: «Treffpunkt» ist noch nicht gelesen."
	s.wantTold(mirjam, news)
	s.wantTold(reto, news, reminder)
	s.wantTold(sandra, news, reminder)
	s.wantTold(daniel)
	read(reto)
	if out, err := remind(); err != nil || out.Reminded != 1 { // a second click reminds the household that is left
		t.Errorf("the second reminder: %v %v", out, err)
	}
	s.run()
	s.wantTold(reto, news, reminder)
	s.wantTold(sandra, news, reminder, reminder)
	read(sandra)
	_, err = remind()
	s.want("everybody has read it", err, codes.FailedPrecondition, "all_read")

	// Whom it does not concern.
	for _, who := range []string{hofer, andrea} {
		_, err := s.announcements.GetReadReceipts(s.as(who), &commv1.GetReadReceiptsRequest{AnnouncementId: a.Id})
		s.want(who+" counts", err, codes.PermissionDenied, "announcement")
		_, err = s.announcements.RemindUnread(s.as(who), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: a.Id})
		s.want(who+" reminds", err, codes.PermissionDenied, "announcement")
	}
	_, err = s.announcements.MarkAnnouncementRead(s.as(hofer), &commv1.MarkAnnouncementReadRequest{AnnouncementId: a.Id})
	s.want("another teacher opens it", err, codes.NotFound, "announcement")
	d, err := s.save(s.as(lukas), "", 0, s.excursion(), false, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.announcements.RemindUnread(s.as(lukas), &commv1.RemindUnreadRequest{IdempotencyKey: key(), AnnouncementId: d.Id})
	s.want("a draft reminds nobody", err, codes.FailedPrecondition, "not_published")
}

// Guardians without a household record: those of the same child are one household; one without a record next to one with a record is
// a household of its own.
func TestReceipts_householdsWithoutARecord(t *testing.T) {
	s := newSite(t)
	a := s.publish(lukas, letter("Brief", &commv1.Audience{Kind: inGroup, GroupName: "G", Ids: []string{s.student("Mael", "Wyss"), s.student("Anna", "Nussbaum")}}))
	homes := func() (out []string) {
		t.Helper()
		got, err := s.announcements.GetReadReceipts(s.as(karin), &commv1.GetReadReceiptsRequest{AnnouncementId: a.Id})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range got.Receipts.Households {
			out = append(out, strings.Join(h.Guardians, "+"))
		}
		return out
	}
	if got := strings.Join(homes(), " "); got != "Bruno Nussbaum+Esther Nussbaum Reto Wyss+Sandra Wyss" {
		t.Errorf("without records: %s", got)
	}
	s.exec(`WITH h AS (INSERT INTO households (postal_code, town, country_code) VALUES ('3000', 'Bern', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = $1::uuid`, s.user(reto))
	if got := homes(); len(got) != 3 {
		t.Errorf("with one record: %v", got)
	}
}
