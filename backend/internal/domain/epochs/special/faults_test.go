package special_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Whichever statement of a call fails, the answer is an error and nothing is half stored: no part of a change, no notice of a change that is not there.
func TestSpecialDay_everyFailedStatement(t *testing.T) {
	s := newSite(t)
	pool, cut := testfx.Faulty(t, s.pool)
	broken := special.NewService(command.Runner{Feature: "epochs", Pool: pool, Clock: s.clock, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	const state = `SELECT concat_ws('/', (SELECT string_agg(d::text, ',' ORDER BY d.special_day_id) FROM special_days d), (SELECT string_agg(o::text, ',' ORDER BY o.offering_id) FROM special_offerings o),
		(SELECT string_agg(x::text, ',' ORDER BY x.offering_id, x.day) FROM special_offering_days x), (SELECT string_agg(en::text, ',' ORDER BY en.offering_id, en.student_id) FROM special_enrolments en),
		(SELECT string_agg(c::text, ',' ORDER BY c.offering_id, c.day) FROM offering_covers c), (SELECT count(*) FROM notifications), (SELECT count(*) FROM background_jobs), (SELECT count(*) FROM domain_events))`
	every := func(what string, do func() error) { t.Helper(); cut.EveryStatement(t, s.pool, what, state, do) }
	admin := s.staff(authz.RoleSchoolAdmin)
	emma, anna, ben := s.student("Emma Vogel"), s.student("Anna Nussbaum"), s.student("Ben Kaufmann")
	usual, teacher, _ := s.normal(emma, anna)
	mother, annas := s.as(s.parent(emma)), s.as(s.parent(ben))

	var d *epochsv1.SpecialDay
	every("SaveSpecialDay", func() error {
		out, err := broken.SaveSpecialDay(admin, &epochsv1.SaveSpecialDayRequest{IdempotencyKey: key(), Fields: s.week(middle)})
		d = out.GetDay()
		return err
	})
	var o *epochsv1.SpecialOffering
	f := offer("Hütte bauen", 1, date(11, 9))
	f.TeacherIds, f.RoomId = []string{teacher}, s.id(`SELECT room_id::text FROM rooms ORDER BY name LIMIT 1`)
	every("SaveSpecialOffering", func() error {
		out, err := broken.SaveSpecialOffering(admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, Fields: f})
		o = out.GetOffering()
		return err
	})
	every("ReleaseSpecialOffering", func() error {
		out, err := broken.ReleaseSpecialOffering(admin, &epochsv1.ReleaseSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, RowVersion: o.RowVersion})
		if err == nil {
			o = out.Offering
		}
		return err
	})
	every("ReleaseSpecialDay", func() error {
		out, err := broken.ReleaseSpecialDay(admin, &epochsv1.ReleaseSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion})
		if err == nil {
			d = out.Day
		}
		return err
	})
	cover := func(dropped bool, substitute string) func() error {
		return func() error {
			_, err := broken.SetOfferingCover(admin, &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: usual, Date: date(11, 9), Dropped: dropped, SubstituteId: substitute})
			return err
		}
	}
	every("SetOfferingCover", cover(true, ""))
	s.at(10, 12, 9)
	put := func(ctx context.Context, student string, in bool) func() error {
		return func() error {
			_, err := broken.SetSpecialEnrolment(ctx, &epochsv1.SetSpecialEnrolmentRequest{IdempotencyKey: key(), OfferingId: o.Id, StudentId: student, Enrolled: in})
			return err
		}
	}
	every("SetSpecialEnrolment", put(mother, emma, true))
	every("SetSpecialEnrolment, another", put(annas, ben, true))
	read := map[string]func() error{
		"GetSpecialDay": func() error {
			_, err := broken.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})
			return err
		},
		"ListSpecialDays": func() error {
			_, err := broken.ListSpecialDays(admin, &epochsv1.ListSpecialDaysRequest{EpochId: s.epoch})
			return err
		},
		"ListSpecialParticipants": func() error {
			_, err := broken.ListSpecialParticipants(admin, &epochsv1.ListSpecialParticipantsRequest{OfferingId: o.Id})
			return err
		},
		"GetSpecialWeek": func() error {
			_, err := broken.GetSpecialWeek(mother, &epochsv1.GetSpecialWeekRequest{EpochId: s.epoch, StudentId: emma})
			return err
		},
		"GetSpecialWeek of a teacher": func() error {
			_, err := broken.GetSpecialWeek(s.as(teacher), &epochsv1.GetSpecialWeekRequest{EpochId: s.epoch})
			return err
		},
	}
	for what, do := range read {
		every(what, do)
	}
	s.at(10, 16, 18)
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM background_jobs WHERE kind = $1 LIMIT 1`, special.JobDraw).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	before := s.id(state)
	for n := int64(1); ; n++ { // a job answers with the error of the database itself
		if err := cut.At(n, func() error { return broken.Jobs()[special.JobDraw](context.Background(), jobs.Job{Payload: payload}) }); err == nil {
			break
		}
		if after := s.id(state); after != before {
			t.Fatalf("the draw: statement %d failed and left %s, before %s", n, after, before)
		}
	}
	if got := s.id(`SELECT string_agg(status, ' ' ORDER BY status) FROM special_enrolments`); got != "CONFIRMED WAITLISTED" {
		t.Fatalf("after the draw: %s", got)
	}
	// Whoever has the place gives it back: the first of the waitlist has it.
	every("a place gets free", put(admin, s.id(`SELECT student_id::text FROM special_enrolments WHERE status = 'CONFIRMED'`), false))
	f.Days = append(f.Days, date(11, 10))
	every("an offering moves", func() error {
		out, err := broken.SaveSpecialOffering(admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: o.Id, RowVersion: o.RowVersion, Fields: f})
		if err == nil {
			o = out.Offering
		}
		return err
	})
	fields := proto.Clone(d.Fields).(*epochsv1.SpecialDayFields)
	fields.ClassIds, fields.LastDay = []string{s.class(primary)}, date(11, 14)
	d = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Day
	every("a released special day changes", func() error {
		out, err := broken.SaveSpecialDay(admin, &epochsv1.SaveSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion, Fields: fields})
		if err == nil {
			d = out.Day
		}
		return err
	})
	every("DeleteSpecialOffering", func() error {
		_, err := broken.DeleteSpecialOffering(admin, &epochsv1.DeleteSpecialOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, RowVersion: o.RowVersion})
		return err
	})
	every("DeleteSpecialDay", func() error {
		_, err := broken.DeleteSpecialDay(admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion})
		return err
	})
}

// Nobody without a session gets anything, and a job that cannot be read, of a special day that is gone or of a window that moved does nothing.
func TestSpecialDay_nobodyAndNothing(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	for what, do := range map[string]func() error{
		"list":          func() error { _, err := s.svc.ListSpecialDays(ctx, nil); return err },
		"get":           func() error { _, err := s.svc.GetSpecialDay(ctx, nil); return err },
		"save":          func() error { _, err := s.svc.SaveSpecialDay(ctx, nil); return err },
		"release":       func() error { _, err := s.svc.ReleaseSpecialDay(ctx, nil); return err },
		"delete":        func() error { _, err := s.svc.DeleteSpecialDay(ctx, nil); return err },
		"offer":         func() error { _, err := s.svc.SaveSpecialOffering(ctx, nil); return err },
		"release offer": func() error { _, err := s.svc.ReleaseSpecialOffering(ctx, nil); return err },
		"delete offer":  func() error { _, err := s.svc.DeleteSpecialOffering(ctx, nil); return err },
		"children":      func() error { _, err := s.svc.ListSpecialParticipants(ctx, nil); return err },
		"enrol":         func() error { _, err := s.svc.SetSpecialEnrolment(ctx, nil); return err },
		"cover":         func() error { _, err := s.svc.SetOfferingCover(ctx, nil); return err },
		"the own week":  func() error { _, err := s.svc.GetSpecialWeek(ctx, nil); return err },
	} {
		if err := do(); code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", what, err)
		}
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	d := must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))
	f := s.week(middle)
	f.WindowCloses = timestamppb.New(time.Date(2026, 10, 19, 18, 0, 0, 0, clock.Zurich))
	d = must[*epochsv1.SpecialDay](t)(s.save(admin, d, f))
	s.at(10, 17, 8)
	s.draw() // the end that was moved
	if err := s.svc.Jobs()[special.JobDraw](ctx, jobs.Job{Payload: []byte{0xff}}); err != nil {
		t.Error(err)
	}
	if n := s.id(`SELECT count(*)::text FROM special_days WHERE drawn_at IS NOT NULL`); n != "0" {
		t.Error("drawn before the end of the window")
	}
	must[*epochsv1.DeleteSpecialDayResponse](t)(s.svc.DeleteSpecialDay(admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
	s.at(10, 19, 18)
	s.draw()
}

// Every notice has its text in every language and leads to a page of whoever reads it; without the child it names nobody.
func TestRenderers(t *testing.T) {
	special.RegisterTopics()
	child := &notify.Student{ID: "s", FirstName: "Mia", LastName: "Roth"}
	child.Sight.Guardian = true
	seen := map[string]bool{}
	for kind, r := range special.Renderers() {
		for _, after := range []string{"", "x", "gone", "on", "kept", "unkept", "CONFIRMED", "WAITLISTED"} {
			for _, before := range []string{"", "12.10.2026"} {
				for _, l := range i18n.Locales {
					v := notify.View{Kind: kind, RelatedID: "d", Student: child, Params: notify.Params{Subject: "Hütte", Before: before, After: after, From: "von", Until: "bis", Message: "Ruth"}}
					got := r.Render(l, v)
					if got.Topic == "" || got.What == "" || strings.Contains(got.What, "{") || !strings.HasPrefix(got.Link, "/") {
						t.Errorf("%s %s after %q: %+v", l, kind, after, got)
					}
					seen[got.What] = true
				}
			}
		}
		if got := r.Render(i18n.DeCH, notify.View{Kind: kind, Params: notify.Params{Subject: "Hütte"}}); r.AboutStudent && got.What != "" {
			t.Errorf("%s without the child: %q", kind, got.What)
		}
	}
	if len(seen) < 70 {
		t.Errorf("%d different texts", len(seen))
	}
}
