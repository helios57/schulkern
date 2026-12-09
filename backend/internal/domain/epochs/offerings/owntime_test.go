package offerings_test

import (
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// An offering with its own start and end time (slice 2A.12; UJ-14.S25, E17, E18; DATA-MODEL §4):
// windows or an own time, never both; the clash, busy-teacher and room checks compare real intervals.

func TestOfferings_ownTimeFields(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	own := func(day int32, start, end string) *epochsv1.OfferingFields {
		return &epochsv1.OfferingFields{EpochId: epoch3, Weekday: day, OwnStart: start, OwnEnd: end}
	}

	// UJ-14.E17: windows and an own time together, an end before the start (or equal), a time that is
	// not "HH:MM", one time only, no weekday, or no fixed time with an own time: INVALID_ARGUMENT, and
	// no draft is made.
	for name, f := range map[string]*epochsv1.OfferingFields{
		"windows and own time": {EpochId: epoch3, Weekday: 4, FirstWindow: 4, LastWindow: 5, OwnStart: "13:45", OwnEnd: "15:15"},
		"first window only":    {EpochId: epoch3, Weekday: 4, FirstWindow: 4, OwnStart: "13:45", OwnEnd: "15:15"},
		"end before start":     own(4, "15:15", "13:45"),
		"end is start":         own(4, "13:45", "13:45"),
		"not a time":           own(4, "13:45", "25:00"),
		"not two digits":       own(4, "9:00", "10:00"),
		"seconds":              own(4, "13:45:00", "15:15:00"),
		"start only":           own(4, "13:45", ""),
		"end only":             own(4, "", "15:15"),
		"no weekday":           own(0, "13:45", "15:15"),
		"weekend":              own(6, "13:45", "15:15"),
		"no fixed time":        {EpochId: epoch3, NoFixedTime: true, OwnStart: "13:45", OwnEnd: "15:15"},
	} {
		if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3, Fields: f}); code(err) != codes.InvalidArgument || message(err) != "time" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE module_id = $1::uuid`, holz3); n != 0 {
		t.Fatalf("%d offerings were made", n)
	}

	// UJ-14.S25: Thursday 13:45 to 15:15; it reads back with its real times and no windows.
	created, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3, Fields: own(4, "13:45", "15:15")})
	if err != nil {
		t.Fatal(err)
	}
	o := created.Offering
	if o.StartsAt != "13:45" || o.EndsAt != "15:15" || o.Fields.OwnStart != "13:45" || o.Fields.OwnEnd != "15:15" ||
		o.Fields.Weekday != 4 || o.Fields.FirstWindow != 0 || o.Fields.LastWindow != 0 || o.Fields.NoFixedTime {
		t.Fatalf("own time: %v", o)
	}
	// Released like any offering, without a notice.
	if got, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); err != nil ||
		len(got.Warnings) != 0 || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("release: %v %v", got, err)
	}
	// Changing it to windows drops the own time; back again drops the windows.
	changed, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id,
		Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 4, LastWindow: 5}})
	if err != nil || changed.Offering.Fields.OwnStart != "" || changed.Offering.StartsAt != "13:30" || changed.Offering.EndsAt != "15:45" {
		t.Fatalf("to windows: %v %v", changed, err)
	}
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id,
		Fields: &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 4, LastWindow: 5, OwnStart: "14:00", OwnEnd: "15:00"}}); code(err) != codes.InvalidArgument {
		t.Fatalf("an update with both: %v", err)
	}
	back, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: own(4, "14:00", "15:00")})
	if err != nil || back.Offering.Fields.FirstWindow != 0 || back.Offering.StartsAt != "14:00" || back.Offering.EndsAt != "15:00" {
		t.Fatalf("to own time: %v %v", back, err)
	}
	// A copy into another epoch keeps the own time.
	epoch4 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 4`)
	copied, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: epoch4})
	if err != nil || copied.Offering.StartsAt != "14:00" || copied.Offering.EndsAt != "15:00" || copied.Offering.Fields.FirstWindow != 0 {
		t.Fatalf("copy: %v %v", copied, err)
	}
}

// UJ-14.E18: the teacher and room checks compare real intervals; an end that meets a start is no
// clash, and an own time is named with its own times, a window offering with the windows it takes.
func TestOfferings_ownTimeClashes(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	mod := func(title string) string { return s.id(`SELECT module_id::text FROM modules WHERE title = $1`, title) }
	werkraum := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Werkraum'`)
	zimmer4 := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Zimmer 4'`)

	create := func(as string, module string, f *epochsv1.OfferingFields) *epochsv1.Offering {
		t.Helper()
		ctx := s.as(as)
		c, err := s.svc.CreateOffering(ctx, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: f})
		if err != nil {
			t.Fatal(err)
		}
		return c.Offering
	}
	released := func(as string, module string, f *epochsv1.OfferingFields) {
		t.Helper()
		o := create(as, module, f)
		got, err := s.svc.ReleaseOffering(s.as(as), &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, OverrideReason: "set-up"})
		if err != nil || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
			t.Fatalf("release of %s: %v %v", module, got, err)
		}
	}
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)

	// Lukas teaches Holzwerkstatt I on Thu W5 (14:45-15:45) and Holzwerkstatt II on Thu 15:15-15:45
	// (own time, no room); Simon's Naturlehre is in the Werkraum on Thu 14:00-14:30 (own time).
	released(lukasID, mod("Holzwerkstatt I"), &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 5, LastWindow: 5, RoomId: zimmer4})
	released(lukasID, mod("Holzwerkstatt II"), &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, OwnStart: "15:15", OwnEnd: "15:45"})
	released(simonID, mod("Naturlehre: Wasser"), &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, OwnStart: "14:00", OwnEnd: "14:30", RoomId: werkraum})

	mine := create(lukasID, mod("Holzwerkstatt III"), &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, OwnStart: "13:45", OwnEnd: "15:15", RoomId: werkraum})
	held, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: mine.Id})
	if err != nil || !slices.Equal(held.Warnings, []string{offerings.WarningTeacherBusy, offerings.WarningRoomBusy}) {
		t.Fatalf("held: %v %v", held, err)
	}
	// Geometrie-like: Holzwerkstatt I in its window W5 only; Holzwerkstatt II meets at 15:15 and is no clash.
	if len(held.Busy) != 1 || held.Busy[0].ModuleTitle != "Holzwerkstatt I" || held.Busy[0].Weekday != 4 ||
		held.Busy[0].StartsAt != "14:45" || held.Busy[0].EndsAt != "15:45" {
		t.Errorf("busy: %v", held.Busy)
	}
	if len(held.RoomBusy) != 1 || held.RoomBusy[0].ModuleTitle != "Naturlehre: Wasser" || held.RoomBusy[0].StartsAt != "14:00" || held.RoomBusy[0].EndsAt != "14:30" {
		t.Errorf("room busy: %v", held.RoomBusy)
	}

	// An own time that touches only: 15:15-15:45 against 13:45-15:15 and W4 (13:30-14:30) against
	// Simon's 14:30-15:00 are no clash; a window offering is checked against an own time too.
	touch := create(lukasID, mod("Holzwerkstatt III"), &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, OwnStart: "12:45", OwnEnd: "14:00", RoomId: werkraum})
	if got, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: touch.Id}); err != nil || len(got.Warnings) != 0 {
		t.Errorf("12:45-14:00 meets 14:00: %v %v", got, err)
	}
	w4 := create(lukasID, mod("Holzwerkstatt III"), &epochsv1.OfferingFields{EpochId: epoch3, Weekday: 4, FirstWindow: 4, LastWindow: 4, RoomId: werkraum})
	got, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: w4.Id})
	if err != nil || len(got.RoomBusy) != 2 || got.RoomBusy[1].ModuleTitle != "Naturlehre: Wasser" || got.RoomBusy[1].StartsAt != "14:00" {
		t.Errorf("W4 13:30-14:30 against 12:45-14:00 (the released touch) and 14:00-14:30: %v %v", got, err)
	}
	// A reason releases it over both rules.
	if r, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: mine.Id, OverrideReason: "Werkraum ist gross"}); err != nil ||
		!r.Offering.Overridden || r.Offering.StartsAt != "13:45" {
		t.Errorf("override: %v %v", r, err)
	}
}
