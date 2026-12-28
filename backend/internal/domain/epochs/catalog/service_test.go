package catalog_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *catalog.Service
	admin context.Context
}

// at is an instant in Zurich.
func at(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, clock.Zurich)
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(at(2026, time.October, 6, 9, 0))
	s := &site{t: t, pool: pool, clock: clk, svc: catalog.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))}
	// The seeded school admin (the fixture has exactly one).
	var id string
	if err := pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`,
		int32(authz.RoleSchoolAdmin)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	s.admin = session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.RoleSchoolAdmin})
	return s
}

func (s *site) list() []*epochsv1.Epoch {
	s.t.Helper()
	out, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.GetEpochs()
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

var keyN atomic.Int64

func key() string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", keyN.Add(1)) }

func d(y int, m time.Month, day int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(day)}
}

// epoch3 are the seeded dates of Epoch 3 of 2026/27 with another end.
func epoch3(endMonth time.Month, endDay int) *epochsv1.EpochDates {
	return &epochsv1.EpochDates{
		FirstDay: d(2027, 1, 4), LastDay: d(2027, endMonth, endDay),
		EnrolmentFirstDay: d(2026, 12, 7), EnrolmentLastDay: d(2026, 12, 18), EnrolmentClosesAt: "18:00",
		ClosingFirstDay: d(2027, 2, 15), ClosingLastDay: d(2027, 2, 19),
	}
}

func code(err error) codes.Code { return status.Code(err) }

func msg(err error) string { return status.Convert(err).Message() }

// UJ-17.S29 (Go side): the state follows the dates and the clock alone.
func TestListEpochs_stateFollowsTheDates(t *testing.T) {
	s := newSite(t)
	got := s.list()
	if len(got) != 5 {
		t.Fatalf("%d epochs, want the 5 of the seed", len(got))
	}
	want := []epochsv1.EpochState{epochsv1.EpochState_EPOCH_STATE_RUNNING, epochsv1.EpochState_EPOCH_STATE_ENROLMENT_OPEN,
		epochsv1.EpochState_EPOCH_STATE_PLANNED, epochsv1.EpochState_EPOCH_STATE_PLANNED, epochsv1.EpochState_EPOCH_STATE_PLANNED}
	for i, e := range got {
		if e.GetState() != want[i] || e.GetNumber() != int32(i+1) {
			t.Errorf("epoch %d on 2026-10-06: %v, want %v", e.GetNumber(), e.GetState(), want[i])
		}
	}
	if !got[0].GetClosingWeekNow() || got[1].GetClosingWeekNow() || got[1].GetEnrolmentClosed() {
		t.Errorf("marks on 2026-10-06: %v", got[:2])
	}
	// The window of Epoch 2 closes on 2026-10-09 at 18:00.
	s.clock.Set(at(2026, time.October, 9, 17, 59))
	if e := s.list()[1]; e.GetState() != epochsv1.EpochState_EPOCH_STATE_ENROLMENT_OPEN {
		t.Errorf("a minute before the close: %v", e.GetState())
	}
	s.clock.Set(at(2026, time.October, 12, 8, 0))
	got = s.list()
	if got[0].GetState() != epochsv1.EpochState_EPOCH_STATE_DONE {
		t.Errorf("epoch 1 on 2026-10-12: %v", got[0].GetState())
	}
	if got[1].GetState() != epochsv1.EpochState_EPOCH_STATE_PLANNED || !got[1].GetEnrolmentClosed() {
		t.Errorf("epoch 2 on 2026-10-12: %v closed %v", got[1].GetState(), got[1].GetEnrolmentClosed())
	}
	// Outside the closing week a running epoch has no mark.
	s.clock.Set(at(2026, time.November, 2, 8, 0))
	if e := s.list()[1]; e.GetState() != epochsv1.EpochState_EPOCH_STATE_RUNNING || e.GetClosingWeekNow() {
		t.Errorf("epoch 2 on 2026-11-02: %v", e)
	}
	// After every school year: none.
	s.clock.Set(at(2031, time.January, 1, 8, 0))
	if got := s.list(); len(got) != 0 {
		t.Errorf("without a school year: %d epochs", len(got))
	}
	if _, err := s.svc.ListEpochs(context.Background(), &epochsv1.ListEpochsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// UJ-17.E14 (Go side): an overlap holds the save back until the school admin gives a reason; then it
// is saved, marked and audited.
func TestSaveEpoch_overlapNeedsAReason(t *testing.T) {
	s := newSite(t)
	id := s.list()[2].GetId()
	req := &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: epoch3(time.March, 5)}
	out, err := s.svc.SaveEpoch(s.admin, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.GetWarnings()) != 1 || out.GetWarnings()[0] != catalog.WarningOverlap || out.GetEpoch() != nil {
		t.Fatalf("without a reason: %v", out)
	}
	o := out.GetOverlap()
	if o.GetNumber() != 4 || o.GetFirstDay().GetDay() != 1 || o.GetFirstDay().GetMonth() != 3 || o.GetLastDay().GetDay() != 5 {
		t.Errorf("the overlap: %v", o)
	}
	if n := s.count(`SELECT count(*) FROM epochs WHERE upper(active_period) = '2027-03-06'`); n != 0 {
		t.Errorf("saved without a reason")
	}
	if n := s.count(`SELECT count(*) FROM processed_commands WHERE idempotency_key = $1::uuid`, req.IdempotencyKey); n != 0 {
		t.Errorf("a held-back save stored its key")
	}
	// The retry with the same key and a reason saves.
	req.OverrideReason = "  Beschluss der Teamsitzung "
	out, err = s.svc.SaveEpoch(s.admin, req)
	if err != nil || len(out.GetWarnings()) != 0 || !out.GetEpoch().GetOverridden() || out.GetSavedAt() == nil {
		t.Fatalf("with a reason: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch' AND related_id = $1::uuid AND override AND reason = 'Beschluss der Teamsitzung'`, id); n != 1 {
		t.Errorf("%d audit rows with the override", n)
	}
	// A repeated click answers the same, once.
	again, err := s.svc.SaveEpoch(s.admin, req)
	if err != nil || again.GetEpoch().GetId() != id {
		t.Fatalf("repeated: %v %v", again, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch'`); n != 1 {
		t.Errorf("%d audit rows after a repeat", n)
	}
	// Moving the end back clears the mark, also that of an overlap the installation had before the program refused one; saving the same again writes no audit row.
	s.exec(`UPDATE epochs SET overlap_kept = true WHERE epoch_id = $1::uuid`, id)
	back := &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: epoch3(time.February, 19)}
	if out, err := s.svc.SaveEpoch(s.admin, back); err != nil || out.GetEpoch().GetOverridden() {
		t.Fatalf("back: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM epochs WHERE overlap_kept`); n != 0 {
		t.Errorf("the mark of the old overlap stays")
	}
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: epoch3(time.February, 19)}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch'`); n != 2 {
		t.Errorf("%d audit rows, want 2 (the unchanged save adds none)", n)
	}
	// The key belongs to SaveEpoch of this admin: another person's use of it is refused.
	other := session.WithPrincipal(context.Background(), session.Principal{UserID: "00000000-0000-4000-8000-ffffffffffff", SessionID: "s2", Roles: authz.RoleSchoolAdmin})
	if _, err := s.svc.SaveEpoch(other, back); code(err) != codes.InvalidArgument || msg(err) != "idempotency_key" {
		t.Errorf("a reused key: %v", err)
	}
}

// New dates that leave a released special day outside its epoch are held back with its name until there is a reason; a draft is nobody's concern.
func TestSaveEpoch_namesTheSpecialDaysOutside(t *testing.T) {
	s := newSite(t)
	id := s.list()[2].GetId()
	add := func(name, first, last, released string) {
		s.exec(`INSERT INTO special_days (epoch_id, name, first_day, last_day, window_opens, window_closes, in_year_report, draw_seed, released_at)
			VALUES ($1::uuid, $2, $3::date, $4::date, '2027-01-04', '2027-01-08', true, 1, NULLIF($5, '')::timestamptz)`, id, name, first, last, released)
	}
	add("Projektwoche", "2027-02-15", "2027-02-19", "2027-01-04")
	add("Entwurf", "2027-02-18", "2027-02-18", "")
	dates := epoch3(time.February, 17)
	dates.ClosingFirstDay, dates.ClosingLastDay = d(2027, 2, 8), d(2027, 2, 12)
	req := &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: dates}
	out, err := s.svc.SaveEpoch(s.admin, req)
	if err != nil || out.Epoch != nil || !slices.Equal(out.Warnings, []string{catalog.WarningSpecialDays}) || !slices.Equal(out.SpecialDays, []string{"Projektwoche (15.02.2027–19.02.2027)"}) {
		t.Fatalf("without a reason: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM epochs WHERE upper(active_period) = '2027-02-18'`); n != 0 {
		t.Error("saved without a reason")
	}
	req.OverrideReason = "Beschluss der Teamsitzung"
	if out, err = s.svc.SaveEpoch(s.admin, req); err != nil || len(out.Warnings) != 0 || out.Epoch == nil || out.Epoch.Overridden {
		t.Fatalf("with a reason: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch' AND related_id = $1::uuid AND override AND reason = 'Beschluss der Teamsitzung'`, id); n != 1 {
		t.Errorf("%d audit rows with the reason", n)
	}
}

// UJ-17.E15 (Go side): an end before the start and a closing week outside the epoch are refused.
func TestSaveEpoch_refusesImpossibleDates(t *testing.T) {
	s := newSite(t)
	id := s.list()[2].GetId()
	cases := map[string]func(*epochsv1.EpochDates){
		"end":              func(x *epochsv1.EpochDates) { x.LastDay = d(2027, 1, 1) },
		"closing_week":     func(x *epochsv1.EpochDates) { x.ClosingFirstDay, x.ClosingLastDay = d(2027, 2, 22), d(2027, 2, 26) },
		"enrolment_window": func(x *epochsv1.EpochDates) { x.EnrolmentLastDay = d(2026, 12, 1) },
		"dates":            func(x *epochsv1.EpochDates) { x.EnrolmentClosesAt = "18h" },
	}
	for field, change := range cases {
		dates := epoch3(time.February, 19)
		change(dates)
		_, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: dates})
		if code(err) != codes.InvalidArgument || msg(err) != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	missing := epoch3(time.February, 19)
	missing.ClosingLastDay = nil
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: missing}); msg(err) != "dates" {
		t.Errorf("a missing day: %v", err)
	}
	impossible := epoch3(time.February, 19)
	impossible.FirstDay = d(2027, 2, 30)
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: impossible}); msg(err) != "dates" {
		t.Errorf("an impossible day: %v", err)
	}
	for name, req := range map[string]*epochsv1.SaveEpochRequest{
		"idempotency_key": {IdempotencyKey: "x", Dates: epoch3(time.February, 19)},
		"id":              {IdempotencyKey: key(), Id: "x", Dates: epoch3(time.February, 19)},
		"override_reason": {IdempotencyKey: key(), Id: id, Dates: epoch3(time.February, 19), OverrideReason: strings.Repeat("a", 501)},
	} {
		if _, err := s.svc.SaveEpoch(s.admin, req); code(err) != codes.InvalidArgument || msg(err) != name {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: "00000000-0000-4000-8000-000000000999", Dates: epoch3(time.February, 19)}); code(err) != codes.NotFound {
		t.Errorf("an unknown epoch: %v", err)
	}
	if _, err := s.svc.SaveEpoch(context.Background(), &epochsv1.SaveEpochRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch'`); n != 0 {
		t.Errorf("%d audit rows after refusals", n)
	}
}

// A new epoch gets the next number of the year; without a school year there is none to put it in.
func TestSaveEpoch_createsTheNextNumber(t *testing.T) {
	s := newSite(t)
	dates := &epochsv1.EpochDates{
		FirstDay: d(2027, 2, 22), LastDay: d(2027, 2, 26), EnrolmentFirstDay: d(2027, 2, 1), EnrolmentLastDay: d(2027, 2, 4),
		EnrolmentClosesAt: "12:30", ClosingFirstDay: d(2027, 2, 22), ClosingLastDay: d(2027, 2, 26),
	}
	out, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Dates: dates})
	if err != nil || out.GetEpoch().GetNumber() != 6 || out.GetEpoch().GetDates().GetEnrolmentClosesAt() != "12:30" {
		t.Fatalf("a new epoch: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'epoch' AND before_value IS NULL AND NOT override`); n != 1 {
		t.Errorf("%d audit rows of the new epoch", n)
	}
	if got := len(s.list()); got != 6 {
		t.Errorf("%d epochs", got)
	}
	s.clock.Set(at(2031, time.January, 1, 8, 0))
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Dates: dates}); code(err) != codes.FailedPrecondition || msg(err) != "no_year" {
		t.Errorf("without a school year: %v", err)
	}
}

// Two saves at once of epochs that would overlap: the year's lock makes the second see the first.
func TestSaveEpoch_concurrentSavesSeeEachOther(t *testing.T) {
	s := newSite(t)
	dates := func(day int) *epochsv1.EpochDates {
		return &epochsv1.EpochDates{
			FirstDay: d(2027, 2, day), LastDay: d(2027, 2, day+2), EnrolmentFirstDay: d(2027, 2, 1), EnrolmentLastDay: d(2027, 2, 4),
			EnrolmentClosesAt: "18:00", ClosingFirstDay: d(2027, 2, day), ClosingLastDay: d(2027, 2, day+2),
		}
	}
	results := make(chan *epochsv1.SaveEpochResponse, 2)
	for _, day := range []int{22, 23} {
		go func() {
			out, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Dates: dates(day)})
			if err != nil {
				t.Error(err)
			}
			results <- out
		}()
	}
	saved, held := 0, 0
	for range 2 {
		if out := <-results; out.GetEpoch() != nil {
			saved++
		} else if len(out.GetWarnings()) == 1 {
			held++
		}
	}
	if saved != 1 || held != 1 {
		t.Errorf("saved %d, held back %d; want one each", saved, held)
	}
}

// The state of every phase of an epoch, at the boundaries of its dates.
func TestDates_StatusAt(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	e := catalog.Dates{
		First: day(time.October, 26), Last: day(time.December, 18), EnrolFirst: day(time.September, 28), EnrolLast: day(time.October, 9),
		ClosesAt: "18:00", ClosingFirst: day(time.December, 14), ClosingLast: day(time.December, 18),
	}
	for _, c := range []struct {
		now  time.Time
		want catalog.Status
	}{
		{at(2026, time.September, 27, 23, 59), catalog.Status{State: catalog.Planned}},
		{at(2026, time.September, 28, 0, 0), catalog.Status{State: catalog.EnrolmentOpen}},
		{at(2026, time.October, 9, 18, 0), catalog.Status{State: catalog.Planned, EnrolmentClosed: true}},
		{at(2026, time.October, 26, 0, 0), catalog.Status{State: catalog.Running}},
		{at(2026, time.December, 14, 7, 0), catalog.Status{State: catalog.Running, ClosingWeekNow: true}},
		{at(2026, time.December, 18, 23, 0), catalog.Status{State: catalog.Running, ClosingWeekNow: true}},
		{at(2026, time.December, 19, 0, 0), catalog.Status{State: catalog.Done}},
	} {
		if got := e.StatusAt(c.now); got != c.want {
			t.Errorf("%v: %+v, want %+v", c.now, got, c.want)
		}
	}
}

// The epoch being planned in each phase of two epochs: epoch 2 runs 26.10.-18.12. (window 28.9.-9.10. 18:00),
// epoch 3 runs 11.1.-26.3. (window 7.12.-18.12. 18:00).
func TestPlanning(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	two := catalog.Epoch{ID: "two", Number: 2, Dates: catalog.Dates{
		First: day(2026, time.October, 26), Last: day(2026, time.December, 18), EnrolFirst: day(2026, time.September, 28),
		EnrolLast: day(2026, time.October, 9), ClosesAt: "18:00", ClosingFirst: day(2026, time.December, 14), ClosingLast: day(2026, time.December, 18)}}
	three := catalog.Epoch{ID: "three", Number: 3, Dates: catalog.Dates{
		First: day(2027, time.January, 11), Last: day(2027, time.March, 26), EnrolFirst: day(2026, time.December, 7),
		EnrolLast: day(2026, time.December, 18), ClosesAt: "18:00", ClosingFirst: day(2027, time.March, 22), ClosingLast: day(2027, time.March, 26)}}
	list := []catalog.Epoch{two, three}
	for _, c := range []struct {
		name string
		now  time.Time
		want string
	}{
		{"window of 2 open", at(2026, time.October, 1, 9, 0), "two"},
		{"2 closed, not started", at(2026, time.October, 12, 9, 0), "two"},
		{"first day of 2: it runs, 3 is still to come", at(2026, time.October, 26, 8, 0), "three"},
		{"running, the next window still to come", at(2026, time.November, 16, 8, 0), "three"},
		{"window of 3 open in the closing weeks of 2", at(2026, time.December, 8, 8, 0), "three"},
		{"3 closed before its start", at(2026, time.December, 21, 8, 0), "three"},
		{"between the epochs", at(2026, time.December, 19, 8, 0), "three"},
		{"first day of 3", at(2027, time.January, 11, 8, 0), "three"},
		{"3 running", at(2027, time.February, 1, 8, 0), "three"},
		{"all over: the last", at(2027, time.April, 1, 8, 0), "three"},
	} {
		got, ok := catalog.Planning(list, c.now)
		if !ok || got.ID != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got.ID, ok, c.want)
		}
	}
	// Before 3's window opens, the one still to come wins over the running one; the window of 3 is open
	// while 2 runs, and 2's own window is open while nothing runs.
	if got, _ := catalog.Planning(list, at(2026, time.December, 3, 8, 0)); got.ID != "three" {
		t.Errorf("window of 3 not open yet: %q", got.ID)
	}
	if got, _ := catalog.Planning([]catalog.Epoch{two}, at(2026, time.November, 16, 8, 0)); got.ID != "two" {
		t.Errorf("only the running epoch: %q", got.ID)
	}
	if _, ok := catalog.Planning(nil, at(2026, time.December, 3, 8, 0)); ok {
		t.Error("no epochs, no default")
	}
}

// A database that does not answer is INTERNAL, without details; Insert refuses impossible dates.
func TestService_databaseFailures(t *testing.T) {
	s := newSite(t)
	var yearID string
	if err := s.pool.QueryRow(context.Background(), `SELECT academic_year_id::text FROM epochs LIMIT 1`).Scan(&yearID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Insert(context.Background(), s.pool, yearID, catalog.Dates{}, 1, catalog.Override{}); !errors.Is(err, catalog.ErrInvalid) {
		t.Errorf("Insert without dates: %v", err)
	}
	s.pool.Close()
	if _, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{}); code(err) != codes.Internal || msg(err) != "internal" {
		t.Errorf("ListEpochs: %v", err)
	}
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Dates: epoch3(time.February, 19)}); code(err) != codes.Internal {
		t.Errorf("SaveEpoch: %v", err)
	}
	if _, err := catalog.List(context.Background(), s.pool, yearID); err == nil {
		t.Error("List on a closed pool")
	}
	if _, _, err := catalog.YearOf(context.Background(), s.pool, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("YearOf on a closed pool")
	}
	// The readers of the years of slice 2D.26.
	cur := catalog.Year{Last: time.Date(2027, 7, 2, 0, 0, 0, 0, time.UTC)}
	if _, _, err := catalog.YearByID(context.Background(), s.pool, yearID); err == nil {
		t.Error("YearByID on a closed pool")
	}
	if _, _, _, err := catalog.NextYear(context.Background(), s.pool, cur); err == nil {
		t.Error("NextYear on a closed pool")
	}
	if _, _, err := catalog.ChooseYear(context.Background(), s.pool, cur.Last, ""); err == nil {
		t.Error("ChooseYear on a closed pool")
	}
}

// UJ-17.S84: a next school year next to the running one changes nothing for the year of today.
func TestYearOf_aYearAheadDoesNotMoveTheRunningYear(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	was, ok, err := catalog.YearOf(ctx, s.pool, today)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17')`); err != nil {
		t.Fatal(err)
	}
	now, ok, err := catalog.YearOf(ctx, s.pool, today)
	if err != nil || !ok || now != was {
		t.Fatalf("with a year ahead: %+v %v, was %+v", now, err, was)
	}
	later, _, err := catalog.YearOf(ctx, s.pool, time.Date(2027, 8, 16, 0, 0, 0, 0, time.UTC))
	if err != nil || later.First.Year() != 2027 || later.Last.Format(time.DateOnly) != "2028-07-31" {
		t.Fatalf("on its first day: %+v %v", later, err)
	}
}
