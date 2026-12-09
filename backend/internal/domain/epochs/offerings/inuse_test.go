package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The tests of slice 2A.8. A room another released offering of the epoch has at that time holds the
// release back (ROOM_BUSY, UJ-02.E7): a draft always saves, a reason releases it marked and audited.
// The rooms, subjects and time windows the offerings and modules use are kept (UJ-17.E13, E28), and
// a cancel is audited (UJ-14.S16).

func TestOfferings_roomBusy(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simon := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	wasser := s.id(`SELECT module_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	zimmer5 := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Zimmer 5'`)
	zimmer4 := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Zimmer 4'`)
	at := func(epoch, room string, first, last int32) *epochsv1.OfferingFields {
		return &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: first, LastWindow: last, RoomId: room}
	}

	// Simon's offering in Zimmer 5 on Tue W4, first a draft: a draft books no room.
	lab, err := s.svc.CreateOffering(simon, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: wasser, Fields: at(epoch2, zimmer5, 4, 4)})
	if err != nil {
		t.Fatal(err)
	}
	mine, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3, Fields: at(epoch2, zimmer5, 4, 5)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ReleaseOffering(simon, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: lab.Offering.Id}); err != nil {
		t.Fatal(err)
	}

	// Released, it holds Lukas's release back: the warning names it, nothing is written.
	held, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: mine.Offering.Id})
	if err != nil || !slices.Equal(held.Warnings, []string{offerings.WarningRoomBusy}) || len(held.Busy) != 0 || len(held.RoomBusy) != 1 ||
		held.RoomBusy[0].ModuleTitle != "Naturlehre: Wasser" || held.RoomBusy[0].Weekday != 2 || held.RoomBusy[0].StartsAt != "13:30" ||
		held.RoomBusy[0].EndsAt != "14:30" || held.Offering.RoomName != "Zimmer 5" || held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		t.Fatalf("held back: %v %v", held, err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND status = 'DRAFT'`, mine.Offering.Id); n != 1 {
		t.Fatal("released without a reason")
	}
	// Saving the draft is never held back, also in the booked room.
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: mine.Offering.Id,
		Fields: at(epoch2, zimmer5, 4, 5)}); err != nil {
		t.Fatalf("saving the draft: %v", err)
	}

	// Another room, another epoch, no room or no fixed time: nothing is booked (Ruth's and Petra's
	// offerings, so no teacher teaches twice).
	ruth := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	toepfern := s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`)
	petra := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Geografie: Alpen'`))
	alpen := s.id(`SELECT module_id::text FROM modules WHERE title = 'Geografie: Alpen'`)
	zimmer3 := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Zimmer 3'`)
	for _, c := range []struct {
		name   string
		as     context.Context
		module string
		fields *epochsv1.OfferingFields
	}{
		{"another room", ruth, toepfern, at(epoch2, zimmer4, 4, 5)},
		{"another epoch", ruth, toepfern, at(epoch3, zimmer5, 4, 5)},
		{"no room", petra, alpen, at(epoch2, "", 4, 5)},
		{"no fixed time", ruth, toepfern, &epochsv1.OfferingFields{EpochId: epoch2, NoFixedTime: true, RoomId: zimmer5}},
	} {
		o, err := s.svc.CreateOffering(c.as, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: c.module, Fields: c.fields})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.svc.ReleaseOffering(c.as, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Offering.Id})
		if err != nil || len(got.Warnings) != 0 || got.Offering.Overridden {
			t.Errorf("%s: %v %v", c.name, got, err)
		}
	}

	// Both rules at once: Lukas teaches Holzwerkstatt I on Tue W4 in Zimmer 3, so his offering in
	// Zimmer 5 meets TEACHER_BUSY and ROOM_BUSY; one reason releases it over both.
	holz1, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`), Fields: at(epoch2, zimmer3, 4, 4)})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: holz1.Offering.Id}); err != nil || len(got.Warnings) != 0 {
		t.Fatalf("Holzwerkstatt I: %v %v", got, err)
	}
	both, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: mine.Offering.Id})
	if err != nil || !slices.Equal(both.Warnings, []string{offerings.WarningTeacherBusy, offerings.WarningRoomBusy}) || len(both.Busy) == 0 || len(both.RoomBusy) != 1 {
		t.Fatalf("both rules: %v %v", both, err)
	}
	notices := s.count(`SELECT count(*) FROM notifications`)
	released, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: mine.Offering.Id,
		OverrideReason: "Experimente im Werkraum"})
	if err != nil || released.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED || !released.Offering.Overridden {
		t.Fatalf("released with a reason: %v %v", released, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_RELEASED' AND related_id = $1::uuid AND override
		AND reason = 'Experimente im Werkraum' AND actor_user_id = $2::uuid`, mine.Offering.Id, lukasID); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Error("a release told someone")
	}
}

// settingsService is the settings service with the feature's Usage, as the app wires it.
func (s *site) settingsService() *settingsrpc.Service {
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	usages := &settings.Usages{}
	usages.Add(offerings.Usage{})
	usages.AddEffects(offerings.Effects{})
	return settingsrpc.NewService(s.pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.MailDomain("")).WithUsages(usages)
}

func TestOfferings_listsInUse(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	werkraum := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Werkraum'`)
	svc := s.settingsService()

	// Three offerings in the Werkraum on Monday's fourth window; one spans the fifth too. One is
	// cancelled: it still shows its room and time.
	var ids []string
	for i, title := range []string{"Holzwerkstatt I", "Holzwerkstatt II", "Holzwerkstatt III"} {
		last := int32(4)
		if i == 2 {
			last = 5
		}
		o, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
			ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = $1`, title),
			Fields:   &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 1, FirstWindow: 4, LastWindow: last, RoomId: werkraum}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, o.Offering.Id)
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: ids[0]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: ids[0]}); err != nil {
		t.Fatal(err)
	}

	got, err := svc.GetSchoolSettings(karin, &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	a := got.Settings
	find := func(name string) *corev1.Room {
		for _, r := range a.Rooms {
			if r.Name == name {
				return r
			}
		}
		t.Fatalf("no room %s", name)
		return nil
	}
	if r := find("Werkraum"); r.Uses != 3 || !r.InUse {
		t.Errorf("the Werkraum: %v", r)
	}
	if r := find("Zimmer 5"); r.Uses != 0 || r.InUse {
		t.Errorf("Zimmer 5: %v", r)
	}
	for _, x := range a.Subjects {
		want := map[string]int32{"Werken": 3, "Mathematik": 2}[x.Name]
		if x.Name == "Werken" || x.Name == "Mathematik" {
			if x.Uses != want || !x.InUse {
				t.Errorf("%s: %v", x.Name, x)
			}
		}
	}
	monday := map[int32]int32{}
	for _, w := range a.TimeWindows {
		if w.Weekday == 1 {
			monday[w.Position] = w.Uses
			if w.Position == 4 && w.OpenUses != 2 {
				t.Errorf("the offerings a change concerns (not cancelled): %d", w.OpenUses)
			}
			if w.InUse != (w.Uses > 0) {
				t.Errorf("window %v", w)
			}
		}
	}
	if monday[4] != 3 || monday[5] != 1 || monday[3] != 0 {
		t.Errorf("Monday's windows: %v", monday)
	}

	// The Werkraum is kept and renamed; the Werken subject is kept.
	others := func(skip string) []*corev1.Room {
		var out []*corev1.Room
		for _, r := range a.Rooms {
			if r.Name != skip {
				out = append(out, r)
			}
		}
		return out
	}
	save := func(req *corev1.SaveSchoolSettingsRequest) error {
		req.IdempotencyKey = key()
		cur, err := svc.GetSchoolSettings(karin, &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		req.ExpectedVersion = cur.Settings.Version
		_, err = svc.SaveSchoolSettings(karin, req)
		return err
	}
	roomsReq := func(list []*corev1.Room) *corev1.SaveSchoolSettingsRequest {
		return &corev1.SaveSchoolSettingsRequest{Section: &corev1.SaveSchoolSettingsRequest_Rooms{Rooms: &corev1.RoomList{Rooms: list}}}
	}
	if err := save(roomsReq(others("Werkraum"))); code(err) != codes.InvalidArgument || message(err) != "room_in_use:Werkraum" {
		t.Errorf("removing the Werkraum: %v", err)
	}
	var subjects []*corev1.Subject
	for _, x := range a.Subjects {
		if x.Name != "Werken" {
			subjects = append(subjects, x)
		}
	}
	err = save(&corev1.SaveSchoolSettingsRequest{Section: &corev1.SaveSchoolSettingsRequest_Subjects{Subjects: &corev1.SubjectList{Subjects: subjects}}})
	if code(err) != codes.InvalidArgument || message(err) != "subject_in_use:Werken" {
		t.Errorf("removing Werken: %v", err)
	}
	renamed := others("Werkraum")
	renamed = append(renamed, &corev1.Room{Id: werkraum, Name: "Holzwerkstatt"})
	if err := save(roomsReq(renamed)); err != nil {
		t.Fatalf("renaming the Werkraum: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings o JOIN rooms r USING (room_id) WHERE r.name = 'Holzwerkstatt'`); n != 3 {
		t.Errorf("%d offerings in the renamed room", n)
	}
	// An unused room goes.
	if err := save(roomsReq(others("Zimmer 5"))); err != nil {
		t.Errorf("removing Zimmer 5: %v", err)
	}

	// The weekly grid: a used window is neither removed nor renumbered; its time may change; an
	// unused window after it goes.
	var last *corev1.SaveTimeWindowsResponse
	reason := ""
	grid := func(keep func(w *corev1.TimeWindow) bool, change func(w *corev1.TimeWindow)) error {
		cur, err := svc.GetSchoolSettings(karin, &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		var list []*corev1.TimeWindow
		for _, w := range cur.Settings.TimeWindows {
			if keep(w) {
				w := windowOf(w)
				if change != nil {
					change(w)
				}
				list = append(list, w)
			}
		}
		last, err = svc.SaveTimeWindows(karin, &corev1.SaveTimeWindowsRequest{IdempotencyKey: key(), ExpectedVersion: cur.Settings.Version, TimeWindows: list, OverrideReason: reason})
		return err
	}
	all := func(*corev1.TimeWindow) bool { return true }
	mon := func(p int32) func(w *corev1.TimeWindow) bool {
		return func(w *corev1.TimeWindow) bool { return w.Weekday != 1 || w.Position != p }
	}
	if err := grid(mon(4), nil); code(err) != codes.InvalidArgument || message(err) != "time_window_in_use:1.4" {
		t.Errorf("removing Monday's fourth window: %v", err)
	}
	if err := grid(mon(1), nil); code(err) != codes.InvalidArgument || message(err) != "time_window_in_use:1.4" {
		t.Errorf("removing Monday's first window renumbers the fourth: %v", err)
	}
	if err := grid(all, func(w *corev1.TimeWindow) {
		if w.Weekday == 1 && w.Position == 4 {
			w.Kind, w.Label = corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED, "Coaching"
		}
	}); code(err) != codes.InvalidArgument || message(err) != "time_window_in_use:1.4" {
		t.Errorf("fixing Monday's fourth window: %v", err)
	}
	move := func(w *corev1.TimeWindow) {
		if w.Weekday == 1 && w.Position == 4 {
			w.StartsAt, w.EndsAt = "13:45", "14:30"
		}
	}
	// A new time of a window in use is a warning: without a reason nothing is written and nobody is told.
	notices := s.count(`SELECT count(*) FROM notifications`)
	if err := grid(all, move); err != nil || len(last.Warnings) != 1 || last.Warnings[0] != settingsrpc.WarningTimeWindowInUse ||
		len(last.InUse) != 1 || last.InUse[0].Offerings != 2 || last.InUse[0].StartsAt != "13:45" || last.InUse[0].OldStartsAt != "13:30" || last.Settings != nil {
		t.Errorf("moving Monday's fourth window in time without a reason: %v %v", last, err)
	}
	if n := s.count(`SELECT count(*) FROM time_windows WHERE weekday = 1 AND position = 4 AND starts_at = '13:45'`); n != 0 {
		t.Error("the warning wrote the new time")
	}
	if s.count(`SELECT count(*) FROM notifications`) != notices {
		t.Error("the warning told someone")
	}
	reason = "Längere Mittagspause"
	if err := grid(all, move); err != nil || len(last.Warnings) != 0 || last.Settings == nil {
		t.Errorf("moving Monday's fourth window in time with a reason: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'time_windows' AND reason = $1 AND override`, reason); n != 1 {
		t.Errorf("%d audit rows with the reason", n)
	}
	reason = ""
	if err := grid(func(w *corev1.TimeWindow) bool { return w.Weekday != 2 || w.Position != 5 }, nil); err != nil {
		t.Errorf("removing Tuesday's unused fifth window: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM time_windows WHERE weekday = 1 AND position = 4 AND starts_at = '13:45'`); n != 1 {
		t.Error("the new time of Monday's fourth window")
	}
}

// windowOf copies a window for the save request.
func windowOf(w *corev1.TimeWindow) *corev1.TimeWindow {
	return &corev1.TimeWindow{Id: w.Id, Weekday: w.Weekday, Position: w.Position, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Kind: w.Kind, Label: w.Label}
}

// A cancel is one audit row: who, which offering (UJ-14.S16).
func TestOfferings_cancelAudited(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	o, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`),
		Fields:   &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: true, GroupLabel: "G2"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Offering.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: o.Offering.Id}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CANCELLED' AND related_id = $1::uuid
		AND actor_user_id = $2::uuid AND before_value = 'RELEASED' AND after_value = 'Holzwerkstatt I' AND NOT override`, o.Offering.Id, lukasID); n != 1 {
		t.Errorf("%d audit rows of the cancel", n)
	}
}
