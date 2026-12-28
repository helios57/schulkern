package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The offerings of slice 2A.4 against a clone of the fixtures (UJ-14.S15, E5, E7): a teacher offers a
// module as a draft, changes it and releases it; a draft exists only for its teachers and the office;
// another teacher may not change it; nobody is notified, the live event reaches the right scopes.

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *offerings.Service
	clk  *clocktest.FakeClock
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	// UJ-14 preconditions: 2026-10-06, the Epoch 2 enrolment window is open.
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	return &site{t: t, pool: pool, clk: clk, svc: offerings.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// as is the context of a call by an account, with its roles.
func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

// only is the first account (by ID) that holds the role and no role of not.
func (s *site) only(role, not authz.Role) string {
	return s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(role), int32(not))
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

func message(err error) string { return status.Convert(err).Message() }

func TestOfferings(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	simon := s.as(simonID)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	andrea := s.as(s.only(authz.RoleSecretary, authz.RoleSchoolAdmin))
	student := s.as(s.only(authz.RoleStudentOS, 0))
	guardian := s.as(s.only(authz.RoleGuardian, authz.StaffRoles))
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	werkraum := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Werkraum'`)
	zimmer4 := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Zimmer 4'`)

	// The epochs of the year; Epoch 2 is the one whose window is open.
	list, err := s.svc.ListMyOfferings(lukas, &epochsv1.ListMyOfferingsRequest{})
	if err != nil || len(list.Offerings) != 0 || len(list.Epochs) != 5 {
		t.Fatalf("Lukas's offerings before: %v %v", list, err)
	}
	// What a new offering proposes for its completion: 60 per cent until the school says otherwise (UJ-14.S44).
	if list.ProposedPassPercent != 60 {
		t.Errorf("it proposes %d", list.ProposedPassPercent)
	}
	s.exec(`INSERT INTO overview_settings (pass_percent, updated_at) VALUES (70, $1)`, s.clk.Now())
	if list, err = s.svc.ListMyOfferings(lukas, &epochsv1.ListMyOfferingsRequest{}); err != nil || list.ProposedPassPercent != 70 {
		t.Errorf("the school asks for 70: %v %v", list.GetProposedPassPercent(), err)
	}
	epoch2 := list.Epochs[1]
	if epoch2.Number != 2 || epoch2.State != epochsv1.EpochState_EPOCH_STATE_ENROLMENT_OPEN {
		t.Fatalf("Epoch 2: %v", epoch2)
	}

	// A draft on Mon W5 in the Werkraum with at most 8 (UJ-14.S6's action).
	monday := &epochsv1.OfferingFields{EpochId: epoch2.Id, Weekday: 1, FirstWindow: 5, LastWindow: 5, RoomId: werkraum, MaxParticipants: 8}
	created, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: monday})
	if err != nil {
		t.Fatal(err)
	}
	o := created.Offering
	if o.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT || o.StartsAt != "14:45" || o.EndsAt != "15:45" || o.RoomName != "Werkraum" ||
		o.Fields.MaxParticipants != 8 || o.ModuleCode != "WER-003" || o.EpochNumber != 2 || o.WorkloadTenths != 20 || !o.Editable ||
		!slices.Equal(o.TeacherNames, []string{"Lukas Meier"}) || o.Fields.NoFixedTime {
		t.Fatalf("the draft: %v", o)
	}
	notices := s.count(`SELECT count(*) FROM notifications`)

	// E7: a draft exists only for its teachers and the office; for the families and other teachers
	// it does not exist.
	for name, ctx := range map[string]context.Context{"student": student, "guardian": guardian, "Simon": simon} {
		if _, err := s.svc.GetOffering(ctx, &epochsv1.GetOfferingRequest{OfferingId: o.Id}); code(err) != codes.NotFound {
			t.Errorf("%s reads the draft: %v", name, err)
		}
	}
	if _, err := s.svc.UpdateOffering(simon, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: monday}); code(err) != codes.NotFound {
		t.Errorf("Simon changes the draft: %v", err)
	}
	if _, err := s.svc.ReleaseOffering(student, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); code(err) != codes.NotFound {
		t.Errorf("a student releases the draft: %v", err)
	}
	for name, ctx := range map[string]context.Context{"Lukas": lukas, "Andrea": andrea, "Karin": karin} {
		got, err := s.svc.GetOffering(ctx, &epochsv1.GetOfferingRequest{OfferingId: o.Id})
		if err != nil || got.Offering.Id != o.Id {
			t.Errorf("%s reads the draft: %v %v", name, got, err)
		}
		if name == "Andrea" && got.GetOffering().GetEditable() {
			t.Error("the secretary may change it")
		}
	}

	// S15: the draft moves to Thu W5, room Zimmer 4, at most 6; nobody is notified, the live event goes
	// to its teacher and the office only.
	thursday := &epochsv1.OfferingFields{EpochId: epoch2.Id, Weekday: 4, FirstWindow: 5, LastWindow: 5, RoomId: zimmer4, MaxParticipants: 6}
	updateKey := key()
	updated, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: updateKey, OfferingId: o.Id, Fields: thursday})
	if err != nil || updated.Offering.Fields.Weekday != 4 || updated.Offering.StartsAt != "14:45" || updated.Offering.RoomName != "Zimmer 4" ||
		updated.Offering.Fields.MaxParticipants != 6 || updated.Offering.RowVersion != 2 {
		t.Fatalf("the change: %v %v", updated, err)
	}
	// The same key again: the first answer, nothing changed twice.
	again, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: updateKey, OfferingId: o.Id, Fields: monday})
	if err != nil || !proto.Equal(again.Offering, updated.Offering) {
		t.Fatalf("the repeated change: %v %v", again, err)
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: updateKey, OfferingId: o.Id}); code(err) != codes.InvalidArgument || message(err) != "idempotency_key" {
		t.Errorf("a key of another command: %v", err)
	}
	var scopes []string
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT scopes, payload FROM domain_events WHERE type = $1 AND row_version = 2`, offerings.EventType).
		Scan(&scopes, &payload); err != nil {
		t.Fatal(err)
	}
	var ev epochsv1.OfferingChanged
	if err := proto.Unmarshal(payload, &ev); err != nil || ev.OfferingId != o.Id || ev.ModuleId != module || ev.EpochId != epoch2.Id ||
		!slices.Equal(scopes, []string{events.ScopeOffice, events.UserScope(lukasID)}) {
		t.Fatalf("the draft's event: %v %v %v", scopes, &ev, err)
	}

	// Release: visible to everyone, the event reaches the school; still nobody notified.
	released, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id})
	if err != nil || released.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("release: %v %v", released, err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND row_version = 3 AND 'office' = ANY(scopes) AND 'teachers' = ANY(scopes) AND scopes::text LIKE '%grid:%' AND NOT 'school' = ANY(scopes)`, offerings.EventType); n != 1 {
		t.Errorf("%d grid events of the release", n)
	}
	// Only a released offering makes somebody a student's teacher: the draft and its changes told no other feature.
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = 'schulkern.core.v1.TeachingChanged' AND 'teachers' = ANY(scopes)`); n != 1 {
		t.Errorf("%d events of who teaches whom", n)
	}
	for name, ctx := range map[string]context.Context{"student": student, "guardian": guardian, "Simon": simon} {
		got, err := s.svc.GetOffering(ctx, &epochsv1.GetOfferingRequest{OfferingId: o.Id})
		if err != nil || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED || got.Offering.Editable {
			t.Errorf("%s reads the released offering: %v %v", name, got, err)
		}
	}
	// The catalog counts the epoch it is offered in.
	catalogue := modules.NewService(s.pool, clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if m, err := catalogue.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: module}); err != nil || m.Module.TimesOffered != 1 {
		t.Errorf("the module once released: %v %v", m, err)
	}
	// Released again: as it is, no further event.
	before := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, offerings.EventType)
	if again, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); err != nil || again.Offering.RowVersion != 3 {
		t.Errorf("released twice: %v %v", again, err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, offerings.EventType); n != before {
		t.Errorf("a second release wrote an event")
	}

	// Another teacher may read but not change it (UJ-14.E3); the school admin may; the epoch is fixed
	// once released.
	if _, err := s.svc.UpdateOffering(simon, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: thursday}); code(err) != codes.PermissionDenied {
		t.Errorf("Simon changes it: %v", err)
	}
	if _, err := s.svc.ReleaseOffering(simon, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); code(err) != codes.PermissionDenied {
		t.Errorf("Simon releases it: %v", err)
	}
	if got, err := s.svc.UpdateOffering(karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: monday}); err != nil || got.Offering.Fields.Weekday != 1 {
		t.Errorf("Karin changes it: %v %v", got, err)
	}
	other := proto.Clone(monday).(*epochsv1.OfferingFields)
	other.EpochId = list.Epochs[2].Id
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: other}); code(err) != codes.FailedPrecondition || message(err) != "epoch_fixed" {
		t.Errorf("another epoch once released: %v", err)
	}
	// Karin moved the released offering: its teacher is told once, nobody else (no enrolments).
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices+1 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingChanged, lukasID) != 1 {
		t.Errorf("%d notices were written, want one for Lukas", n-notices)
	}

	// His list holds it; a draft without a fixed time and without a room in Epoch 3 is listed too.
	none := &epochsv1.OfferingFields{EpochId: list.Epochs[2].Id, NoFixedTime: true}
	free, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: none})
	if err != nil || !free.Offering.Fields.NoFixedTime || free.Offering.StartsAt != "" || free.Offering.RoomName != "" || free.Offering.Fields.MaxParticipants != 0 {
		t.Fatalf("without a fixed time: %v %v", free, err)
	}
	mine, err := s.svc.ListMyOfferings(lukas, &epochsv1.ListMyOfferingsRequest{})
	if err != nil || len(mine.Offerings) != 2 || mine.Offerings[0].Id != o.Id || mine.Offerings[1].Id != free.Offering.Id {
		t.Fatalf("Lukas's offerings: %v %v", mine, err)
	}
	if got, _ := s.svc.ListMyOfferings(simon, &epochsv1.ListMyOfferingsRequest{}); len(got.GetOfferings()) != 0 {
		t.Errorf("Simon's offerings: %v", got)
	}

	// A cancelled offering (slice 2A.6) is not changed or released.
	if _, err := s.pool.Exec(context.Background(), `UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, o.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, Fields: monday}); code(err) != codes.FailedPrecondition || message(err) != "cancelled" {
		t.Errorf("changing a cancelled one: %v", err)
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id}); code(err) != codes.FailedPrecondition {
		t.Errorf("releasing a cancelled one: %v", err)
	}
}

// The fields are checked against the school's epochs, time windows and rooms; nothing is saved.
func TestOfferings_invalidFields(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	ok := func() *epochsv1.OfferingFields {
		return &epochsv1.OfferingFields{EpochId: epoch, Weekday: 2, FirstWindow: 4, LastWindow: 5}
	}
	with := func(change func(f *epochsv1.OfferingFields)) *epochsv1.OfferingFields {
		f := ok()
		change(f)
		return f
	}
	cases := map[string]struct {
		module string
		fields *epochsv1.OfferingFields
		code   codes.Code
		msg    string
	}{
		"no epoch":            {module, with(func(f *epochsv1.OfferingFields) { f.EpochId = "" }), codes.InvalidArgument, "epoch"},
		"unknown epoch":       {module, with(func(f *epochsv1.OfferingFields) { f.EpochId = uuid.New().String() }), codes.InvalidArgument, "epoch"},
		"no time chosen":      {module, with(func(f *epochsv1.OfferingFields) { f.Weekday, f.FirstWindow, f.LastWindow = 0, 0, 0 }), codes.InvalidArgument, "time"},
		"Saturday":            {module, with(func(f *epochsv1.OfferingFields) { f.Weekday = 6 }), codes.InvalidArgument, "time"},
		"last before first":   {module, with(func(f *epochsv1.OfferingFields) { f.FirstWindow, f.LastWindow = 5, 4 }), codes.InvalidArgument, "time"},
		"three windows":       {module, with(func(f *epochsv1.OfferingFields) { f.FirstWindow, f.LastWindow = 3, 5 }), codes.InvalidArgument, "time"},
		"the Coaching block":  {module, with(func(f *epochsv1.OfferingFields) { f.Weekday, f.FirstWindow, f.LastWindow = 3, 3, 3 }), codes.InvalidArgument, "time"},
		"no such window":      {module, with(func(f *epochsv1.OfferingFields) { f.FirstWindow, f.LastWindow = 6, 6 }), codes.InvalidArgument, "time"},
		"no time and windows": {module, with(func(f *epochsv1.OfferingFields) { f.NoFixedTime = true }), codes.InvalidArgument, "time"},
		"room not an ID":      {module, with(func(f *epochsv1.OfferingFields) { f.RoomId = "Werkraum" }), codes.InvalidArgument, "room"},
		"unknown room":        {module, with(func(f *epochsv1.OfferingFields) { f.RoomId = uuid.New().String() }), codes.InvalidArgument, "room"},
		"negative maximum":    {module, with(func(f *epochsv1.OfferingFields) { f.MaxParticipants = -1 }), codes.InvalidArgument, "max_participants"},
		"maximum 1000":        {module, with(func(f *epochsv1.OfferingFields) { f.MaxParticipants = 1000 }), codes.InvalidArgument, "max_participants"},
		"minimum above max":   {module, with(func(f *epochsv1.OfferingFields) { f.MinParticipants, f.MaxParticipants = 12, 8 }), codes.InvalidArgument, "min_participants"},
		"negative minimum":    {module, with(func(f *epochsv1.OfferingFields) { f.MinParticipants = -1 }), codes.InvalidArgument, "min_participants"},
		"minimum 1000":        {module, with(func(f *epochsv1.OfferingFields) { f.MinParticipants = 1000 }), codes.InvalidArgument, "min_participants"},
		"module not an ID":    {"WER-003", ok(), codes.InvalidArgument, "module_id"},
		"unknown module":      {uuid.New().String(), ok(), codes.NotFound, "module"},
	}
	for name, c := range cases {
		_, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: c.module, Fields: c.fields})
		if code(err) != c.code || message(err) != c.msg {
			t.Errorf("%s: %v, want %v %q", name, err, c.code, c.msg)
		}
	}
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: "1", ModuleId: module, Fields: ok()}); code(err) != codes.InvalidArgument || message(err) != "idempotency_key" {
		t.Errorf("a key that is no UUID: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings`); n != 0 {
		t.Fatalf("%d offerings were saved", n)
	}
	// Two windows, Tue W4–W5: 13:30–15:45.
	got, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: ok()})
	if err != nil || got.Offering.StartsAt != "13:30" || got.Offering.EndsAt != "15:45" {
		t.Fatalf("Tue W4–W5: %v %v", got, err)
	}
	// A minimum of 4 with a maximum of 8 is kept; the same number for both is allowed.
	for _, c := range [][2]int32{{4, 8}, {8, 8}} {
		if o, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: got.Offering.Id,
			Fields: with(func(f *epochsv1.OfferingFields) { f.MinParticipants, f.MaxParticipants = c[0], c[1] })}); err != nil ||
			o.Offering.Fields.MinParticipants != c[0] || o.Offering.Fields.MaxParticipants != c[1] {
			t.Errorf("minimum %d, maximum %d: %v %v", c[0], c[1], o, err)
		}
	}
	// Lernzeit has no weekly hours: none given takes none, any given is refused.
	study := s.id(`INSERT INTO modules (code, title, kind, description, created_at, updated_at)
		VALUES ('MOD-900', 'Lernzeit', 'STUDY_TIME', 'Betreute Lernzeit.', $1, $1) RETURNING module_id::text`, time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: study,
		Fields: with(func(f *epochsv1.OfferingFields) { f.WorkloadTenths = 10 })}); code(err) != codes.InvalidArgument || message(err) != "workload" {
		t.Errorf("weekly hours for Lernzeit: %v", err)
	}
	if o, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: study, Fields: ok()}); err != nil || o.Offering.WorkloadTenths != 0 {
		t.Errorf("Lernzeit: %v %v", o, err)
	}
	// The same checks on a change; an offering ID that is no UUID; no session.
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: got.Offering.Id,
		Fields: with(func(f *epochsv1.OfferingFields) { f.Weekday = 0 })}); code(err) != codes.InvalidArgument || message(err) != "time" {
		t.Errorf("a change without a time: %v", err)
	}
	if _, err := s.svc.GetOffering(lukas, &epochsv1.GetOfferingRequest{OfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("an ID that is no UUID: %v", err)
	}
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: "x", Fields: ok()}); code(err) != codes.InvalidArgument {
		t.Errorf("a change of an ID that is no UUID: %v", err)
	}
	if _, err := s.svc.GetOffering(lukas, &epochsv1.GetOfferingRequest{OfferingId: uuid.New().String()}); code(err) != codes.NotFound {
		t.Errorf("an unknown offering: %v", err)
	}
	bg := context.Background()
	for name, call := range map[string]func() error{
		"ListMyOfferings": func() error { _, err := s.svc.ListMyOfferings(bg, &epochsv1.ListMyOfferingsRequest{}); return err },
		"GetOffering":     func() error { _, err := s.svc.GetOffering(bg, &epochsv1.GetOfferingRequest{}); return err },
		"CreateOffering":  func() error { _, err := s.svc.CreateOffering(bg, &epochsv1.CreateOfferingRequest{}); return err },
		"UpdateOffering":  func() error { _, err := s.svc.UpdateOffering(bg, &epochsv1.UpdateOfferingRequest{}); return err },
		"ReleaseOffering": func() error { _, err := s.svc.ReleaseOffering(bg, &epochsv1.ReleaseOfferingRequest{}); return err },
		"CopyOffering":    func() error { _, err := s.svc.CopyOffering(bg, &epochsv1.CopyOfferingRequest{}); return err },
		"CancelOffering":  func() error { _, err := s.svc.CancelOffering(bg, &epochsv1.CancelOfferingRequest{}); return err },
	} {
		if err := call(); code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, err)
		}
	}
}

// A closed pool: the error is INTERNAL, without detail.
func TestOfferings_databaseDown(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	s.pool.Close()
	if _, err := s.svc.ListMyOfferings(lukas, &epochsv1.ListMyOfferingsRequest{}); code(err) != codes.Internal || message(err) != "internal" {
		t.Errorf("list: %v", err)
	}
	if _, err := s.svc.GetOffering(lukas, &epochsv1.GetOfferingRequest{OfferingId: uuid.New().String()}); code(err) != codes.Internal {
		t.Errorf("get: %v", err)
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: uuid.New().String()}); code(err) != codes.Internal {
		t.Errorf("release: %v", err)
	}
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: uuid.New().String()}); code(err) != codes.Internal {
		t.Errorf("create: %v", err)
	}
	if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: uuid.New().String()}); code(err) != codes.Internal {
		t.Errorf("update: %v", err)
	}
	if _, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: uuid.New().String(), EpochId: uuid.New().String()}); code(err) != codes.Internal {
		t.Errorf("copy: %v", err)
	}
	if _, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: uuid.New().String()}); code(err) != codes.Internal {
		t.Errorf("cancel: %v", err)
	}
}

// The further fields, copy and cancel (slice 2A.6; UJ-14.S10): a second teacher is told when added or
// removed, a copy is a draft without the topic, a cancel tells the other teachers.
func TestOfferings_detailsCopyCancel(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	simon := s.as(simonID)
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	studentID := s.only(authz.RoleStudentOS, 0)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	werkraum := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Werkraum'`)
	epoch1 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 1`)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	notices := func(kind, userID string) int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, userID)
	}

	// Epoch 1: Thu W4–W5, Werkraum, G1, topic Vogelhaus, 1.5 WS, 60 %, 6–12, with Simon.
	thursday := &epochsv1.OfferingFields{EpochId: epoch1, Weekday: 4, FirstWindow: 4, LastWindow: 5, RoomId: werkraum, MaxParticipants: 12,
		MinParticipants: 6, GroupLabel: " G1 ", Topic: "Vogelhaus", PassPercent: 60, WorkloadTenths: 15, SecondTeacherId: simonID}
	created, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, Fields: thursday})
	if err != nil {
		t.Fatal(err)
	}
	o := created.Offering
	if f := o.Fields; f.GroupLabel != "G1" || f.Topic != "Vogelhaus" || f.PassPercent != 60 || f.WorkloadTenths != 15 || o.WorkloadTenths != 15 ||
		f.SecondTeacherId != simonID || len(o.TeacherNames) != 2 || o.Overridden {
		t.Fatalf("the offering: %v", o)
	}
	if notices(offerings.KindTeacherAdded, simonID) != 1 || notices(offerings.KindTeacherAdded, lukasID) != 0 {
		t.Errorf("the notice of the second teacher")
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = 'notify.notice_email'`); n != 1 {
		t.Errorf("%d notice emails", n)
	}
	// The second teacher sees the draft and may change it.
	if got, err := s.svc.GetOffering(simon, &epochsv1.GetOfferingRequest{OfferingId: o.Id}); err != nil || !got.Offering.Editable {
		t.Errorf("Simon reads the draft: %v %v", got, err)
	}
	released, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id})
	if err != nil || released.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED || len(released.Warnings) != 0 {
		t.Fatalf("release: %v %v", released, err)
	}

	// Copied into Epoch 2: a draft with everything but the topic; Simon is told once more.
	copied, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: epoch2})
	if err != nil {
		t.Fatal(err)
	}
	c := copied.Offering
	want := proto.Clone(thursday).(*epochsv1.OfferingFields)
	want.EpochId, want.GroupLabel, want.Topic, want.GridId = epoch2, "G1", "", c.Fields.GridId
	want.Priority = &epochsv1.PlacePriority{Rule: epochsv1.PriorityRule_PRIORITY_RULE_SCHOOL}
	if c.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT || c.Id == o.Id || !proto.Equal(c.Fields, want) || c.EpochNumber != 2 {
		t.Fatalf("the copy: %v", c)
	}
	if notices(offerings.KindTeacherAdded, simonID) != 2 {
		t.Errorf("Simon was not told of the copy")
	}
	for name, call := range map[string]struct {
		ctx  context.Context
		req  *epochsv1.CopyOfferingRequest
		code codes.Code
	}{
		"not his":       {s.as(ruthID), &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: epoch2}, codes.PermissionDenied},
		"unknown epoch": {lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: uuid.New().String()}, codes.InvalidArgument},
		"no epoch":      {lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: o.Id, EpochId: "x"}, codes.InvalidArgument},
		"no offering":   {lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: uuid.New().String(), EpochId: epoch2}, codes.NotFound},
	} {
		if _, err := s.svc.CopyOffering(call.ctx, call.req); code(err) != call.code {
			t.Errorf("copy, %s: %v", name, err)
		}
	}

	// The further fields are checked.
	with := func(change func(f *epochsv1.OfferingFields)) *epochsv1.OfferingFields {
		f := proto.Clone(c.Fields).(*epochsv1.OfferingFields)
		change(f)
		return f
	}
	for name, cs := range map[string]struct {
		fields *epochsv1.OfferingFields
		msg    string
	}{
		"long group":           {with(func(f *epochsv1.OfferingFields) { f.GroupLabel = strings.Repeat("G", 21) }), "group_label"},
		"long topic":           {with(func(f *epochsv1.OfferingFields) { f.Topic = strings.Repeat("t", 121) }), "topic"},
		"pass 101":             {with(func(f *epochsv1.OfferingFields) { f.PassPercent = 101 }), "pass_percent"},
		"0.7 WS":               {with(func(f *epochsv1.OfferingFields) { f.WorkloadTenths = 7 }), "workload"},
		"second not an ID":     {with(func(f *epochsv1.OfferingFields) { f.SecondTeacherId = "Simon" }), "second_teacher"},
		"a student as teacher": {with(func(f *epochsv1.OfferingFields) { f.SecondTeacherId = studentID }), "second_teacher"},
		"himself as second":    {with(func(f *epochsv1.OfferingFields) { f.SecondTeacherId = lukasID }), "second_teacher"},
	} {
		if _, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id, Fields: cs.fields}); code(err) != codes.InvalidArgument || message(err) != cs.msg {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		Fields: with(func(f *epochsv1.OfferingFields) { f.SecondTeacherId = lukasID })}); code(err) != codes.InvalidArgument {
		t.Errorf("himself as the second teacher of a new one: %v", err)
	}
	// Ruth instead of Simon: Simon is told he was removed, Ruth that she was added; no WS keeps the module's.
	changed, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id,
		Fields: with(func(f *epochsv1.OfferingFields) { f.SecondTeacherId, f.WorkloadTenths, f.PassPercent = ruthID, 0, 0 })})
	if err != nil || changed.Offering.Fields.SecondTeacherId != ruthID || changed.Offering.WorkloadTenths != 20 || changed.Offering.Fields.PassPercent != 0 {
		t.Fatalf("Ruth instead of Simon: %v %v", changed, err)
	}
	if notices(offerings.KindTeacherRemoved, simonID) != 1 || notices(offerings.KindTeacherAdded, ruthID) != 1 {
		t.Errorf("the notices of the change of teachers")
	}

	// A draft is not cancelled; a released one is, Ruth is told, and it stays cancelled.
	if _, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id}); code(err) != codes.FailedPrecondition || message(err) != "draft" {
		t.Errorf("cancelling a draft: %v", err)
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.CancelOffering(simon, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id}); code(err) != codes.PermissionDenied {
		t.Errorf("Simon cancels it: %v", err)
	}
	cancelled, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id})
	if err != nil || cancelled.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED {
		t.Fatalf("cancel: %v %v", cancelled, err)
	}
	if notices(offerings.KindOfferingCancelled, ruthID) != 1 || notices(offerings.KindOfferingCancelled, lukasID) != 0 {
		t.Errorf("the notices of the cancel")
	}
	if _, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: c.Id}); code(err) != codes.FailedPrecondition || message(err) != "cancelled" {
		t.Errorf("cancelling twice: %v", err)
	}

	// The teachers to choose from: every teacher but the caller.
	list, err := s.svc.ListMyOfferings(lukas, &epochsv1.ListMyOfferingsRequest{})
	if err != nil || len(list.Teachers) == 0 || slices.ContainsFunc(list.Teachers, func(t *epochsv1.TeacherOption) bool { return t.UserId == lukasID }) ||
		!slices.ContainsFunc(list.Teachers, func(t *epochsv1.TeacherOption) bool { return t.UserId == simonID && t.Name == "Simon Hunziker" }) {
		t.Errorf("the teachers: %v %v", list.GetTeachers(), err)
	}

}

// A release while a teacher already teaches then (TEACHER_BUSY, UJ-14.E2): held back without a reason,
// released with one, marked and audited; nobody is told.
func TestOfferings_teacherBusy(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	holz2 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	tuesday := func(first, last int32) *epochsv1.OfferingFields {
		return &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: first, LastWindow: last}
	}
	busy, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz2, Fields: tuesday(4, 5)})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3, Fields: tuesday(4, 4)})
	if err != nil {
		t.Fatal(err)
	}
	// While Holzwerkstatt II is a draft, it is no clash.
	if got, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: busy.Offering.Id}); err != nil || len(got.Warnings) != 0 {
		t.Fatalf("Holzwerkstatt II: %v %v", got, err)
	}
	notices := s.count(`SELECT count(*) FROM notifications`)
	held, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: draft.Offering.Id})
	if err != nil || !slices.Equal(held.Warnings, []string{offerings.WarningTeacherBusy}) || len(held.Busy) != 1 ||
		held.Busy[0].ModuleTitle != "Holzwerkstatt II" || held.Busy[0].Weekday != 2 || held.Busy[0].StartsAt != "13:30" || held.Busy[0].EndsAt != "14:30" ||
		held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		t.Fatalf("held back: %v %v", held, err)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND status = 'DRAFT'`, draft.Offering.Id); n != 1 {
		t.Fatalf("released without a reason")
	}
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: draft.Offering.Id,
		OverrideReason: strings.Repeat("a", 501)}); code(err) != codes.InvalidArgument || message(err) != "override_reason" {
		t.Errorf("a long reason: %v", err)
	}
	released, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: draft.Offering.Id,
		OverrideReason: " Halbklassen im Wechsel "})
	if err != nil || released.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED || !released.Offering.Overridden || len(released.Warnings) != 0 {
		t.Fatalf("released with a reason: %v %v", released, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_RELEASED' AND related_id = $1::uuid AND override
		AND reason = 'Halbklassen im Wechsel' AND after_value = 'Holzwerkstatt III'`, draft.Offering.Id); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE override_reason = 'Halbklassen im Wechsel' AND override_by IS NOT NULL AND override_at IS NOT NULL`); n != 1 {
		t.Errorf("the override is not stored")
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Errorf("a release told someone")
	}
	// Without a fixed time, nothing is busy.
	free, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3,
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: free.Offering.Id}); err != nil || len(got.Warnings) != 0 {
		t.Errorf("without a fixed time: %v %v", got, err)
	}
}

// The texts of the notices in the notification list.
func TestOfferings_renderers(t *testing.T) {
	r := offerings.Renderers()
	for kind, want := range map[string]string{
		offerings.KindTeacherAdded:      "Du unterrichtest jetzt auch «Holzwerkstatt I».",
		offerings.KindTeacherRemoved:    "Du unterrichtest «Holzwerkstatt I» nicht mehr.",
		offerings.KindOfferingCancelled: "Das Angebot «Holzwerkstatt I» ist abgesagt.",
	} {
		got := r[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: notify.Params{After: "Holzwerkstatt I"}})
		if got.What != want || got.Topic != "Module" || got.Link != "/modules" {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	// The office's message reaches the teachers too.
	got := r[offerings.KindOfferingCancelled].Render(i18n.DeCH, notify.View{Kind: offerings.KindOfferingCancelled,
		Params: notify.Params{After: "Holzwerkstatt I", Message: "Zu wenige Anmeldungen."}})
	if got.What != "Das Angebot «Holzwerkstatt I» ist abgesagt. «Zu wenige Anmeldungen.»" {
		t.Errorf("with a message: %q", got.What)
	}
}

// plant makes every op on table (with a WHEN condition, or "") fail until the returned func runs.
func (s *site) plant(table, op, when string) func() {
	s.t.Helper()
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		s.t.Fatal(err)
	}
	if when != "" {
		when = " WHEN (" + when + ")"
	}
	if _, err := s.pool.Exec(ctx, `CREATE TRIGGER planted BEFORE `+op+` ON `+table+` FOR EACH ROW`+when+` EXECUTE FUNCTION planted_failure()`); err != nil {
		s.t.Fatal(err)
	}
	return func() {
		if _, err := s.pool.Exec(ctx, `DROP TRIGGER planted ON `+table); err != nil {
			s.t.Fatal(err)
		}
	}
}

// A write that fails in the middle of a change is INTERNAL, and the whole change is rolled back.
func TestOfferings_plantedFailures(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	holz2 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	holz3 := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	tuesday := func(second string) *epochsv1.OfferingFields {
		return &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: 4, LastWindow: 4, SecondTeacherId: second}
	}
	created, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz2, Fields: tuesday(simonID)})
	if err != nil {
		t.Fatal(err)
	}
	withSimon := created.Offering.Id
	if _, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: withSimon}); err != nil {
		t.Fatal(err)
	}
	draft, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3, Fields: tuesday("")})
	if err != nil {
		t.Fatal(err)
	}
	alone := draft.Offering.Id
	update := func(id, second string) func() error {
		return func() error {
			_, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: tuesday(second)})
			return err
		}
	}
	create := func(second string) func() error {
		return func() error {
			_, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz3, Fields: tuesday(second)})
			return err
		}
	}
	release := func() error {
		_, err := s.svc.ReleaseOffering(lukas, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: alone, OverrideReason: "Halbklassen"})
		return err
	}
	copyIt := func() error {
		_, err := s.svc.CopyOffering(lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: withSimon, EpochId: epoch3})
		return err
	}
	cancel := func() error {
		_, err := s.svc.CancelOffering(lukas, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: withSimon})
		return err
	}
	// A move of the released offering tells its second teacher and writes the audit row (slice 2D.2).
	move := func() error {
		f := tuesday(simonID)
		f.Weekday = 4
		_, err := s.svc.UpdateOffering(lukas, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: withSimon, Fields: f})
		return err
	}
	cases := []struct {
		table, op, when string
		calls           map[string]func() error
	}{
		{"notifications", "INSERT", "", map[string]func() error{"removed": update(withSimon, ruthID), "added": update(alone, ruthID), "copy": copyIt, "cancel": cancel, "move": move}},
		{"background_jobs", "INSERT", "", map[string]func() error{"added": update(alone, ruthID)}},
		{"module_offering_teachers", "DELETE", "", map[string]func() error{"removed": update(withSimon, "")}},
		{"module_offering_teachers", "INSERT", "NOT NEW.lead", map[string]func() error{"added": update(alone, ruthID), "created": create(ruthID)}},
		{"module_offering_teachers", "INSERT", "", map[string]func() error{"copy": copyIt}},
		{"domain_events", "INSERT", "", map[string]func() error{"create": create(""), "update": update(alone, ""), "release": release, "copy": copyIt, "cancel": cancel}},
		{"admin_audit_log", "INSERT", "", map[string]func() error{"release": release, "cancel": cancel, "move": move}},
		{"module_offerings", "UPDATE", "", map[string]func() error{"update": update(alone, ""), "release": release, "cancel": cancel}},
		{"module_offerings", "INSERT", "", map[string]func() error{"create": create(""), "copy": copyIt}},
		{"processed_commands", "INSERT", "", map[string]func() error{"create": create("")}},
	}
	before := s.count(`SELECT count(*) FROM module_offerings`)
	for _, c := range cases {
		unplant := s.plant(c.table, c.op, c.when)
		for name, call := range c.calls {
			if err := call(); code(err) != codes.Internal || message(err) != "internal" {
				t.Errorf("%s %s failing, %s: %v", c.op, c.table, name, err)
			}
		}
		unplant()
	}
	if n := s.count(`SELECT count(*) FROM module_offerings`); n != before {
		t.Errorf("%d offerings after the failures, want %d", n, before)
	}
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE status = 'RELEASED'`); n != 1 {
		t.Errorf("%d released, want 1", n)
	}
}
