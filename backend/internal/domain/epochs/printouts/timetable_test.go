package printouts_test

import (
	"strconv"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UJ-16.S67, REQ-CUST-ACAD-059: the timetable of all offerings by weekday and window, on as many pages as it needs; a window with
// more offerings than a page holds goes on on the next one, and every offering is in the file.
func TestTimetable(t *testing.T) {
	e, _ := epoch2()
	clay := offer("1", "Töpfern", "Gestalten", 4, 2, "13:30", "15:45")
	clay.RoomName, clay.TeacherNames, clay.Enrolled, clay.Fields.MaxParticipants = "Atelier", []string{"Ruth Ammann"}, 5, 8
	own := offer("2", "Holzwerkstatt III", "Werken", 2, 2, "14:00", "15:00")
	own.Fields.OwnStart, own.Fields.OwnEnd = "14:00", "15:00"
	dance := offer("3", "Tanzen", "", 0, 2, "13:30", "14:30")
	dance.ModuleKind, dance.WorkloadTenths, dance.TypeLabel, dance.TypeColour = epochsv1.ModuleKind_MODULE_KIND_OFFER, 0, "draussen", 5
	late := offer("4", "Theater", "Musik", 1, 4, "18:00", "19:00")
	late.Fields.OwnStart, late.Fields.OwnEnd, late.OtherGrid, late.GridName = "18:00", "19:00", true, "Mittelstufe"
	read := offer("5", "Lesenacht", "", 0, 0, "", "")
	read.Fields.NoFixedTime = true
	v := &epochsv1.GetTimetableResponse{GridId: "a", Grids: []*epochsv1.GridOption{{Id: "a", Name: "Oberstufe"}, {Id: "b", Name: "Mittelstufe"}},
		Offerings: []*epochsv1.Offering{clay, own, dance, late, read},
		Slots: []*epochsv1.TimetableSlot{
			{Weekday: 2, Position: 1, Number: 1, Row: 1, StartsAt: "13:30", EndsAt: "14:30", OfferingIds: []string{clay.Id, own.Id, dance.Id}},
			{Weekday: 2, Position: 2, Number: 2, Row: 2, StartsAt: "14:45", EndsAt: "15:45", OfferingIds: []string{clay.Id, own.Id}},
			{Weekday: 3, Position: 2, Row: 2, StartsAt: "10:00", EndsAt: "11:00", FixedLabel: "Coaching"},
			{Weekday: 4, Row: 3, StartsAt: "18:00", EndsAt: "19:00", OfferingIds: []string{late.Id}},
		},
		UnplacedOfferingIds: []string{read.Id}}
	got := printouts.Timetable(newContext(i18n.DeCH), e, v)
	golden(t, "timetable", got)
	all := lines(got)
	noCut(t, all)
	has(t, all, "Angebote nach Zeitfenstern", "Epoche 2 · 26.10.–18.12.2026", "Zeitraster", "Oberstufe", "Mo", "Fr", "W1", "W2", "13:30–14:30",
		"Töpfern", "Atelier", "Ruth Ammann", "2 WS · Treffpunkt", "14:00–15:00", "draussen", "Coaching", "Ohne Zeitfenster",
		"18:00–19:00", "Theater", "Mittelstufe", "• Lesenacht · 2 WS · Treffpunkt")
	if pageCount(got) != 1 {
		t.Errorf("%d pages, want 1", pageCount(got))
	}

	// Made for a child: her name, and her own enrolments with a sign and a word.
	const confirmed, pending, requested = epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED
	v.Enrolments = []*epochsv1.TimetableEnrolment{{OfferingId: clay.Id, Status: confirmed}, {OfferingId: own.Id, Status: pending},
		{OfferingId: dance.Id, Status: confirmed, Trial: true}, {OfferingId: read.Id, Status: requested}}
	hers := newContext(i18n.DeCH)
	hers.Student = "Nora Keller"
	marked := printouts.Timetable(hers, e, v)
	golden(t, "timetable-child", marked)
	text := lines(marked)
	noCut(t, text)
	has(t, text, "Nora Keller", "eingeschrieben", "wartet", "Schnuppern", "• Lesenacht · 2 WS · Treffpunkt · wartet")
	v.Enrolments = nil

	// Sixty offerings in one window: more than a page holds.
	v.Offerings, v.Slots, v.UnplacedOfferingIds = nil, []*epochsv1.TimetableSlot{{Weekday: 1, Position: 1, Number: 1, Row: 1, StartsAt: "08:30", EndsAt: "09:30"}}, nil
	for i := range 60 {
		o := offer("x"+strconv.Itoa(i), "Kurs "+strconv.Itoa(i+1), "Sport", 1, 1, "08:30", "09:30")
		o.RoomName = "Zimmer " + strconv.Itoa(i)
		v.Offerings, v.Slots[0].OfferingIds = append(v.Offerings, o), append(v.Slots[0].OfferingIds, o.Id)
	}
	many := printouts.Timetable(newContext(i18n.En), e, v)
	if pageCount(many) < 2 {
		t.Errorf("%d pages", pageCount(many))
	}
	text = lines(many)
	for i := range 60 {
		has(t, text, "Kurs "+strconv.Itoa(i+1))
	}
	has(t, text, "Offerings by time window")
	// An epoch without offerings has the header and the weekdays only.
	if doc := printouts.Timetable(newContext(i18n.FrCH), e, &epochsv1.GetTimetableResponse{}); pageCount(doc) != 1 {
		t.Errorf("empty: %d pages", pageCount(doc))
	}
}
