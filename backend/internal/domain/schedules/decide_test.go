package schedules_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func (s *site) reject(ctx context.Context, id, reason string) (*schedulesv1.ScheduleRequest, error) {
	out, err := s.svc.RejectScheduleChange(ctx, &schedulesv1.RejectScheduleChangeRequest{IdempotencyKey: key(), RequestId: id, Reason: reason})
	return out.GetRequest(), err
}

func (s *site) withdraw(ctx context.Context, id string) (*schedulesv1.ScheduleRequest, error) {
	out, err := s.svc.WithdrawScheduleChange(ctx, &schedulesv1.WithdrawScheduleChangeRequest{IdempotencyKey: key(), RequestId: id})
	return out.GetRequest(), err
}

const (
	rejectedState  = schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_REJECTED
	withdrawnState = schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_WITHDRAWN
)

// UJ-02.S4 (Go): a rejection needs a reason, which the guardians read and the staff do not; the timetable stays.
func TestReject(t *testing.T) {
	s := newSite(t)
	mirjam, karin := s.as("Mirjam Keller"), s.as("Karin Tobler")
	leo := s.student("Leo", "Keller")
	rows := s.rows(leo)
	req := s.mustAsk(mirjam, leo, "1111001000", date(2026, 10, 19))
	for _, reason := range []string{"", "  ", strings.Repeat("x", 501)} {
		_, err := s.reject(karin, req.Id, reason)
		want(t, err, codes.InvalidArgument, "reason")
	}
	if s.open(req.Id) == nil {
		t.Fatal("a refused rejection closed the request")
	}
	const reason = "Pflicht-Halbtag für die 3. Klasse"
	done, err := s.reject(karin, req.Id, reason)
	if err != nil || done.State != rejectedState || done.RejectReason != reason || done.DecidedByName != "Karin Tobler" {
		t.Fatalf("the rejection: %+v, %v", done, err)
	}
	got := s.get(mirjam, leo)
	if got.Requests[0].State != rejectedState || got.Requests[0].RejectReason != reason || !got.CanRequest || s.rows(leo) != rows {
		t.Errorf("what the guardian sees: %+v", got)
	}
	if told := s.told(schedules.KindRejected); told != "Lukas Meier, Mirjam Keller" {
		t.Errorf("told: %s", told)
	}
	if with := s.text(`SELECT string_agg(u.first_name, ',') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 AND position($2::bytea IN n.payload) > 0`,
		schedules.KindRejected, []byte(reason)); with != "Mirjam" {
		t.Errorf("the reason went to %s", with)
	}
	_, err = s.reject(karin, req.Id, reason)
	want(t, err, codes.FailedPrecondition, "decided")
	_, err = s.approve(karin, req.Id, 1, "")
	want(t, err, codes.FailedPrecondition, "decided")
	_, err = s.reject(karin, key(), reason)
	want(t, err, codes.NotFound, "request")
	if _, err := s.svc.RejectScheduleChange(context.Background(), nil); status.Code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// The half-days say where a child is planned to be: a guardian whom a pickup restriction names from a later day on is not told of new ones, and the
// school admin reads before she decides who is (REQ-CUST-SAFE-012). That her own request was declined she is told: it changes nothing.
func TestDecision_aRestrictedGuardian(t *testing.T) {
	s := newSite(t)
	mirjam, leo := s.as("Mirjam Keller"), s.student("Leo", "Keller")
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'Entscheid', '[2026-12-01,)', '2026-10-05' FROM guardians WHERE user_id = $2::uuid`, leo, s.user("Mirjam Keller"))
	first := s.mustAsk(mirjam, leo, "1111001000", date(2026, 10, 19))
	if _, err := s.reject(s.as("Karin Tobler"), first.Id, "Pflicht-Halbtag"); err != nil {
		t.Fatal(err)
	}
	if told := s.told(schedules.KindRejected); told != "Lukas Meier, Mirjam Keller" {
		t.Errorf("told of the rejection: %s", told)
	}
	second := s.mustAsk(mirjam, leo, leoPlus, date(2026, 10, 19))
	if open := s.open(second.Id); len(open.FamilyNames) != 0 || strings.Join(open.DeclinedFamilyNames, ",") != "Mirjam Keller" || strings.Join(open.StaffNames, ",") != "Lukas Meier" {
		t.Errorf("the school admin reads that %v and %v are told, %v when she declines", open.FamilyNames, open.StaffNames, open.DeclinedFamilyNames)
	}
	planned := s.get(mirjam, leo)
	preview := s.preview(mirjam, leo, "1111001000", date(2026, 11, 2))
	s.exec(`DELETE FROM domain_events`)
	s.mustApprove(second.Id, "")
	if told := s.told(schedules.KindApproved); told != "Lukas Meier" {
		t.Errorf("told of the approval: %s", told)
	}
	// Until the first day her pages are what they were, and no live event says otherwise.
	if got := s.get(mirjam, leo); !proto.Equal(got, planned) {
		t.Errorf("before the first day she reads\n%v\nwant\n%v", got, planned)
	}
	if got := s.preview(mirjam, leo, "1111001000", date(2026, 11, 2)); !proto.Equal(got, preview) {
		t.Errorf("before the first day the preview says\n%v\nwant\n%v", got, preview)
	}
	if _, err := s.ask(mirjam, leo, "1111001000", date(2026, 11, 2)); status.Convert(err).Message() != "open_request" {
		t.Errorf("another request: %v", err)
	}
	if _, err := s.ask(mirjam, leo, "1111001000", date(2026, 8, 24)); status.Convert(err).Message() != "effective_from" {
		t.Errorf("another request with a day that is over: %v", err)
	}
	if n := s.text(`SELECT count(*)::text FROM domain_events WHERE 'user:' || $1 = ANY(scopes)`, s.user("Mirjam Keller")); n != "0" {
		t.Errorf("%s live events", n)
	}
	// On it the new week is the regular one.
	s.clock.Set(time.Date(2026, 10, 19, 0, 0, 0, 0, clock.Zurich))
	if got := s.get(mirjam, leo); weeks(got) != "2026-10-19..2027-07-02 "+leoPlus || got.Requests[0].State != schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_APPROVED {
		t.Errorf("on the first day she reads %v", got)
	}
}

// UJ-02.S13, S14, E14 (Go): only the guardian who sent a request withdraws it, only while it is open, and nobody gets a notice.
func TestWithdraw(t *testing.T) {
	s := newSite(t)
	reto, sandra, karin := s.as("Reto Wyss"), s.as("Sandra Wyss"), s.as("Karin Tobler")
	mael := s.student("Mael", "Wyss")
	rows := s.rows(mael)
	req := s.mustAsk(reto, mael, "1111101110", date(2026, 10, 19))
	// Sandra sees the request of the other household, and that it is not hers.
	got := s.get(sandra, mael)
	if len(got.Requests) != 1 || got.Requests[0].Own || got.Requests[0].RequestedByName != "Reto Wyss" || !got.CanRequest {
		t.Fatalf("what Sandra sees: %+v", got)
	}
	for _, who := range []context.Context{sandra, s.as("Mirjam Keller")} {
		_, err := s.withdraw(who, req.Id)
		want(t, err, codes.PermissionDenied, "own_request")
	}
	before := s.text(`SELECT count(*)::text FROM notifications`)
	done, err := s.withdraw(reto, req.Id)
	if err != nil || done.State != withdrawnState || done.DecidedByName != "Reto Wyss" || s.rows(mael) != rows {
		t.Fatalf("the withdrawal: %+v, %v", done, err)
	}
	if after := s.text(`SELECT count(*)::text FROM notifications`); after != before {
		t.Errorf("somebody got a notice")
	}
	if s.open(req.Id) != nil || !s.get(reto, mael).CanRequest {
		t.Error("the request is still open")
	}
	_, err = s.approve(karin, req.Id, 1, "")
	want(t, err, codes.FailedPrecondition, "decided")
	// After an approval it is too late.
	late := s.mustAsk(reto, mael, "1111101110", date(2026, 10, 19))
	s.mustApprove(late.Id, "")
	_, err = s.withdraw(reto, late.Id)
	want(t, err, codes.FailedPrecondition, "decided")
	// A guardian who lost custody no longer acts for the child.
	mine := s.mustAsk(sandra, mael, "1111101000", date(2026, 10, 19))
	s.exec(`UPDATE student_guardians SET custody = false, academic_view = true WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`,
		mael, s.user("Sandra Wyss"))
	_, err = s.withdraw(sandra, mine.Id)
	want(t, err, codes.PermissionDenied, "own_request")
	_, err = s.withdraw(sandra, "x")
	want(t, err, codes.InvalidArgument, "request_id")
	if _, err := s.svc.WithdrawScheduleChange(context.Background(), nil); status.Code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// waits reports how many backends of the clone wait for a lock.
func (s *site) waits() string {
	s.t.Helper()
	return s.text(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`)
}

// @UJ-02.E5
func TestTwoDecisionsAtOnce(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	reto, sandra, karin := s.as("Reto Wyss"), s.as("Sandra Wyss"), s.as("Karin Tobler")
	mael := s.student("Mael", "Wyss")
	add := s.mustAsk(reto, mael, "1111101110", date(2026, 10, 19))    // Wednesday afternoon added
	drop := s.mustAsk(sandra, mael, "1111101000", date(2026, 10, 19)) // Thursday afternoon away
	version := s.open(add.Id).Preview.ScheduleVersion
	if v := s.open(drop.Id).Preview.ScheduleVersion; v != version {
		t.Fatalf("both previews are computed on one timetable: %d and %d", version, v)
	}

	// Both admins decide on the same preview while the student's row is held, so both are inside their transactions; then it is let go.
	hold, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR UPDATE`, mael); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	for _, id := range []string{add.Id, drop.Id} {
		go func() {
			_, err := s.approve(karin, id, version, "")
			errs <- err
		}()
	}
	testfx.Eventually(t, "both decisions wait for the student", func() bool { return s.waits() == "2" })
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var aborted int
	for range 2 {
		switch err := <-errs; status.Code(err) {
		case codes.OK:
		case codes.Aborted:
			aborted++
			want(t, err, codes.Aborted, "schedule_changed")
		default:
			t.Errorf("a decision: %v", err)
		}
	}
	if aborted != 1 {
		t.Fatalf("%d of 2 decisions were refused", aborted)
	}
	// Nothing of the second is stored; its preview is computed anew, and approved again both changes hold.
	left := add.Id
	if s.open(left) == nil {
		left = drop.Id
	}
	open := s.open(left)
	if open == nil || open.Preview.ScheduleVersion == version {
		t.Fatalf("the second request: %+v", open)
	}
	if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, schedules.KindApproved, s.user("Reto Wyss")); n != "1" {
		t.Errorf("Reto was told %s times", n)
	}
	s.mustApprove(left, "")
	if got, want := s.rows(mael), "2026-08-17..2026-10-19 1111101010\n2026-10-19..2027-07-03 1111101100"; got != want {
		t.Errorf("both changes hold:\n%s\nwant\n%s", got, want)
	}
}

// A withdrawal and an approval of one request at once: one of them counts, the other is told so.
func TestWithdrawAndApproveAtOnce(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	mirjam, karin, leo := s.as("Mirjam Keller"), s.as("Karin Tobler"), s.student("Leo", "Keller")
	req := s.mustAsk(mirjam, leo, leoPlus, date(2026, 10, 19))
	version := s.open(req.Id).Preview.ScheduleVersion
	hold, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR UPDATE`, leo); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() { _, err := s.withdraw(mirjam, req.Id); errs <- err }()
	go func() { _, err := s.approve(karin, req.Id, version, ""); errs <- err }()
	testfx.Eventually(t, "both wait for the student", func() bool { return s.waits() == "2" })
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	refused := 0
	for range 2 {
		if err := <-errs; err != nil {
			refused++
			want(t, err, codes.FailedPrecondition, "decided")
		}
	}
	state := s.text(`SELECT state FROM schedule_change_requests WHERE request_id = $1::uuid`, req.Id)
	split := strings.Contains(s.rows(leo), leoPlus)
	if refused != 1 || (state == "APPROVED") != split {
		t.Errorf("%d refused, state %s, timetable split %t", refused, state, split)
	}
}

// UJ-02.E39 (Go): an approval after the first day holds from the day asked for; the list says before that days have passed, from the day
// after the first one on.
func TestApproveAfterTheFirstDay(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	r := s.mustAsk(s.as("Mirjam Keller"), leo, leoPlus, date(2026, 10, 19))
	for day, past := range map[int]bool{5: false, 19: false, 20: true} {
		s.clock.Set(time.Date(2026, 10, day, 0, 5, 0, 0, clock.Zurich))
		if got := s.open(r.Id).Preview.InPast; got != past {
			t.Errorf("on the %dth: %t", day, got)
		}
	}
	s.clock.Set(time.Date(2026, 10, 26, 9, 0, 0, 0, clock.Zurich))
	s.mustApprove(r.Id, "")
	if got := s.rows(leo); got != "2026-08-17..2026-10-19 "+leoWeek+"\n2026-10-19..2027-07-03 "+leoPlus {
		t.Errorf("the timetable: %s", got)
	}
}

// follower records what the other features hear of an approved change.
type follower struct {
	got []halfdays.Change
	err error
}

func (f *follower) HalfDaysChanged(_ context.Context, _ pgx.Tx, _ time.Time, _ string, c halfdays.Change) error {
	f.got = append(f.got, c)
	return f.err
}

// The other features hear of an approved change in its transaction, with the half-days before and after; never of a request.
func TestApprove_tellsTheOtherFeatures(t *testing.T) {
	s := newSite(t)
	f := &follower{err: errors.New("broken")}
	s.hooks.AddFollower(f)
	leo := s.student("Leo", "Keller")
	req := s.mustAsk(s.as("Mirjam Keller"), leo, "1111001000", date(2026, 11, 2))
	if len(f.got) != 0 {
		t.Error("a request is told")
	}
	if _, err := s.approve(s.as("Karin Tobler"), req.Id, s.open(req.Id).Preview.ScheduleVersion, "Test"); status.Code(err) != codes.Internal {
		t.Errorf("an error of a feature: %v", err)
	}
	if got := s.open(req.Id).State; got != schedulesv1.ScheduleRequestState_SCHEDULE_REQUEST_STATE_SUBMITTED {
		t.Errorf("the request is %v", got)
	}
	f.err, f.got = nil, nil
	s.mustApprove(req.Id, "Test")
	if len(f.got) != 1 || f.got[0].StudentID != leo || !f.got[0].From().Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)) ||
		f.got[0].Weeks[0].Before == f.got[0].Weeks[0].After {
		t.Errorf("told %+v", f.got)
	}
}
