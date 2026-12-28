//go:build e2e

package server

import (
	"time"
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	specialService = "/schulkern.epochs.v1.SpecialDayService/"
	// markSpecial is the offering that only the child is in, on a special day that names her.
	markSpecial = "Zmarkwoche"
)

// special writes a special day of one day that names the child and Leo, with an offering both are in; the teacher holds it from seven to six.
func (w *walkWorld) special(day, title, teacher string, released bool) (special, offering string) {
	w.t.Helper()
	special = w.text(`INSERT INTO special_days (epoch_id, name, first_day, last_day, window_opens, window_closes, in_year_report, draw_seed, released_at)
		SELECT epoch_id, 'Rundgang', $1::date, $1::date, '2026-11-01', '2026-11-25', true, 1, CASE WHEN $2::boolean THEN timestamptz '2026-11-01' END
		FROM epochs WHERE active_period @> $1::date RETURNING special_day_id::text`, day, released)
	offering = w.text(`INSERT INTO special_offerings (special_day_id, title, starts_at, ends_at, released) VALUES ($1::uuid, $2, '07:00', '18:00', $3) RETURNING offering_id::text`, special, title, released)
	w.exec(`INSERT INTO special_day_times VALUES ($1::uuid, 0, '07:00', '18:00')`, special)
	w.exec(`INSERT INTO special_offering_days VALUES ($1::uuid, $2::date)`, offering, day)
	w.exec(`INSERT INTO special_offering_teachers SELECT $1::uuid, t FROM unnest(ARRAY[$2::uuid, $3::uuid]) t`, offering, teacher, w.reto)
	for _, child := range []string{w.mael, w.neutral["student_id"]} {
		w.exec(`INSERT INTO special_day_students VALUES ($1::uuid, $2::uuid)`, special, child)
		w.exec(`INSERT INTO special_enrolments (offering_id, student_id, status, entered_at) VALUES ($1::uuid, $2::uuid, 'CONFIRMED', '2026-11-02')`, offering, child)
	}
	return special, offering
}

func walkKey() string { return uuid.New().String() }

func init() {
	day := &commonv1.LocalDate{Year: 2026, Month: 11, Day: 30}
	const on = "2026-11-30"
	add := func(name string, req func(w *walkWorld) proto.Message) {
		realRequests[specialService+name] = func(w *walkWorld, _ *testfx.RPC) []proto.Message { return []proto.Message{req(w)} }
	}
	made := func(w *walkWorld, released bool) (string, string) {
		return w.special(on, "Rundgang", w.neutral["teacher_id"], released)
	}
	add("SaveSpecialDay", func(w *walkWorld) proto.Message { // a released one that moves: everybody concerned hears of it
		id, _ := made(w, true)
		return &epochsv1.SaveSpecialDayRequest{IdempotencyKey: walkKey(), SpecialDayId: id, RowVersion: 1, Fields: &epochsv1.SpecialDayFields{
			EpochId: w.text(`SELECT epoch_id::text FROM special_days WHERE special_day_id = $1::uuid`, id), Name: "Rundgang neu", FirstDay: day, LastDay: day, StudentIds: []string{w.neutral["student_id"]},
			Times:       []*epochsv1.SpecialDayTime{{StartsAt: "07:00", EndsAt: "18:00"}},
			WindowOpens: timestamppb.New(time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)), WindowCloses: timestamppb.New(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC))}}
	})
	add("ReleaseSpecialDay", func(w *walkWorld) proto.Message {
		id, _ := made(w, false)
		return &epochsv1.ReleaseSpecialDayRequest{IdempotencyKey: walkKey(), SpecialDayId: id, RowVersion: 1}
	})
	add("DeleteSpecialDay", func(w *walkWorld) proto.Message {
		id, _ := made(w, true)
		return &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: walkKey(), SpecialDayId: id, RowVersion: 1}
	})
	add("GetSpecialDay", func(w *walkWorld) proto.Message {
		id, _ := made(w, true)
		return &epochsv1.GetSpecialDayRequest{SpecialDayId: id}
	})
	add("SaveSpecialOffering", func(w *walkWorld) proto.Message {
		id, offering := made(w, true)
		return &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: walkKey(), SpecialDayId: id, OfferingId: offering, RowVersion: 1, Fields: &epochsv1.SpecialOfferingFields{
			Title: "Rundgang neu", Days: []*commonv1.LocalDate{day}, StartsAt: "08:00", EndsAt: "12:00", TeacherIds: []string{w.neutral["teacher_id"], w.reto}}}
	})
	add("ReleaseSpecialOffering", func(w *walkWorld) proto.Message {
		_, offering := made(w, false)
		return &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: walkKey(), OfferingId: offering, RowVersion: 1}
	})
	add("DeleteSpecialOffering", func(w *walkWorld) proto.Message {
		_, offering := made(w, true)
		return &epochsv1.DeleteSpecialOfferingRequest{IdempotencyKey: walkKey(), OfferingId: offering, RowVersion: 1}
	})
	add("ListSpecialParticipants", func(w *walkWorld) proto.Message {
		_, offering := made(w, true)
		return &epochsv1.ListSpecialParticipantsRequest{OfferingId: offering}
	})
	add("SetSpecialEnrolment", func(w *walkWorld) proto.Message {
		_, offering := made(w, true)
		return &epochsv1.SetSpecialEnrolmentRequest{IdempotencyKey: walkKey(), OfferingId: offering, StudentId: w.neutral["student_id"]}
	})
	add("SetOfferingCover", func(w *walkWorld) proto.Message { // the usual offering of her teacher goes on for Leo, whom the special day does not name
		leo, usual := w.neutral["student_id"], w.neutral["offering_id"]
		w.again(seed.Karin).Unary(planService+"Enrol", &epochsv1.EnrolRequest{IdempotencyKey: walkKey(), StudentId: leo, OfferingId: usual}, &epochsv1.EnrolResponse{})
		w.exec(`UPDATE enrolments SET status = 'CONFIRMED', cancelled_at = NULL, cancel_reason = NULL WHERE offering_id = $1::uuid AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, usual, leo)
		id, offering := made(w, true)
		w.exec(`DELETE FROM special_enrolments WHERE offering_id = $1::uuid AND student_id = $2::uuid`, offering, leo)
		w.exec(`DELETE FROM special_day_students WHERE special_day_id = $1::uuid AND student_id = $2::uuid`, id, leo)
		return &epochsv1.SetOfferingCoverRequest{IdempotencyKey: walkKey(), SpecialDayId: id, OfferingId: usual, Date: day, Dropped: true}
	})
	realRequests["/schulkern.epochs.v1.DaySheetService/GetDaySheet"] = func(w *walkWorld, _ *testfx.RPC) []proto.Message {
		return []proto.Message{&epochsv1.GetDaySheetRequest{Date: &commonv1.LocalDate{Year: 2026, Month: 11, Day: 27}}}
	}
}
