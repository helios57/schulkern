package offerings_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The office catalog of slice 2A.7 against a clone of the fixtures (UJ-17.S30, S31, UJ-14.S17, S6):
// the offerings of an epoch as each person may see them, the school admin's offering for a teacher
// with its notice, and the copy of a whole epoch with one notice per teacher.

// params reads the parameters of the one notice of a kind to an account.
func (s *site) params(kind, userID string) (notify.Params, int) {
	s.t.Helper()
	var payload []byte
	n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, userID)
	if n != 1 {
		return notify.Params{}, n
	}
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, userID).
		Scan(&payload); err != nil {
		s.t.Fatal(err)
	}
	p, err := notify.ParseParams(payload)
	if err != nil {
		s.t.Fatal(err)
	}
	return p, n
}

func titles(list []*epochsv1.Offering) []string {
	out := make([]string, 0, len(list))
	for _, o := range list {
		out = append(out, o.ModuleTitle)
	}
	return out
}

func TestOfferings_officeCatalog(t *testing.T) {
	s := newSite(t)
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	simon := s.as(simonID)
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	ruth := s.as(ruthID)
	karinID := s.only(authz.RoleSchoolAdmin, 0)
	karin := s.as(karinID)
	andreaID := s.only(authz.RoleSecretary, authz.RoleSchoolAdmin)
	andrea := s.as(andreaID)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	epoch4 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 4`)
	epoch5 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 5`)
	module := func(title string) string { return s.id(`SELECT module_id::text FROM modules WHERE title = $1`, title) }
	werkraum := s.id(`SELECT room_id::text FROM rooms WHERE name = 'Werkraum'`)

	// UJ-14.S6: Lukas's draft on Mon W5. Simon's released offering on Tue W4 with a topic and a group,
	// and his cancelled one; Ruth's released offering without a fixed time.
	draft, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module("Holzwerkstatt III"),
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 1, FirstWindow: 5, LastWindow: 5, RoomId: werkraum, MaxParticipants: 8}})
	if err != nil {
		t.Fatal(err)
	}
	release := func(ctx context.Context, title string, f *epochsv1.OfferingFields) string {
		t.Helper()
		c, err := s.svc.CreateOffering(ctx, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module(title), Fields: f})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.ReleaseOffering(ctx, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: c.Offering.Id}); err != nil {
			t.Fatal(err)
		}
		return c.Offering.Id
	}
	release(simon, "Naturlehre: Wasser", &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: 4, LastWindow: 4, Topic: "Kreislauf", GroupLabel: "G1"})
	cancelled := release(simon, "Theater", &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 4, FirstWindow: 5, LastWindow: 5})
	if _, err := s.svc.CancelOffering(simon, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: cancelled}); err != nil {
		t.Fatal(err)
	}
	release(ruth, "Deutsch: Lesetagebuch", &epochsv1.OfferingFields{EpochId: epoch2, NoFixedTime: true})

	// UJ-14.S17: Karin creates Töpfern for Ruth on Tue W4 with a minimum of 6 and releases it; Ruth is
	// its teacher and is told once.
	for_, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module("Töpfern"), TeacherId: ruthID,
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: 4, LastWindow: 4, MinParticipants: 6}})
	if err != nil {
		t.Fatal(err)
	}
	if o := for_.Offering; !slices.Equal(o.TeacherNames, []string{"Ruth Ammann"}) || !o.Editable || o.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT {
		t.Fatalf("Karin's offering for Ruth: %v", o)
	}
	if p, n := s.params(offerings.KindOfferingsCreated, ruthID); n != 1 || p.After != "1" {
		t.Errorf("Ruth's notice: %d %+v", n, p)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingsCreated, karinID); n != 0 {
		t.Errorf("Karin told herself: %d", n)
	}
	if _, err := s.svc.ReleaseOffering(karin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: for_.Offering.Id}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.svc.GetOffering(ruth, &epochsv1.GetOfferingRequest{OfferingId: for_.Offering.Id}); err != nil || !got.Offering.Editable {
		t.Errorf("Ruth reads her offering: %v %v", got, err)
	}
	// Karin's offering for herself names nobody; a teacher may name only herself.
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module("Töpfern"), TeacherId: lukasID,
		Fields: &epochsv1.OfferingFields{EpochId: epoch5, NoFixedTime: true}}); err != nil {
		t.Errorf("Lukas names himself: %v", err)
	}
	for name, c := range map[string]struct {
		ctx     context.Context
		teacher string
		second  string
		want    codes.Code
		msg     string
	}{
		"a teacher for another":          {lukas, simonID, "", codes.PermissionDenied, "not_teacher"},
		"the secretary for a teacher":    {andrea, simonID, "", codes.PermissionDenied, "not_teacher"},
		"for no UUID":                    {karin, "nobody", "", codes.InvalidArgument, "teacher"},
		"for the secretary":              {karin, andreaID, "", codes.InvalidArgument, "teacher"},
		"with the teacher as the second": {karin, ruthID, ruthID, codes.InvalidArgument, "second_teacher"},
	} {
		_, err := s.svc.CreateOffering(c.ctx, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module("Töpfern"), TeacherId: c.teacher,
			Fields: &epochsv1.OfferingFields{EpochId: epoch4, NoFixedTime: true, SecondTeacherId: c.second}})
		if code(err) != c.want || message(err) != c.msg {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A locked account cannot be named as the teacher: refused with the reason, nothing is created.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, ruthID)
	drafts := s.count(`SELECT count(*) FROM module_offerings`)
	if _, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module("Töpfern"), TeacherId: ruthID,
		Fields: &epochsv1.OfferingFields{EpochId: epoch4, NoFixedTime: true}}); code(err) != codes.FailedPrecondition || message(err) != "teacher_locked" {
		t.Errorf("a locked teacher: %v", err)
	}
	if s.count(`SELECT count(*) FROM module_offerings`) != drafts {
		t.Error("the refused offering was created")
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, ruthID)

	// UJ-17.S31: the office sees every offering of Epoch 2 (the epoch whose window is open), drafts and
	// the cancelled one too, by weekday and window, without a fixed time last.
	want := []string{"Holzwerkstatt III", "Naturlehre: Wasser", "Töpfern", "Theater", "Deutsch: Lesetagebuch"}
	for name, ctx := range map[string]context.Context{"Andrea": andrea, "Karin": karin} {
		got, err := s.svc.ListEpochOfferings(ctx, &epochsv1.ListEpochOfferingsRequest{})
		if err != nil || got.EpochId != epoch2 || len(got.Epochs) != 5 || !slices.Equal(titles(got.Offerings), want) {
			t.Fatalf("%s's catalog: %v %v", name, got, err)
		}
		if n := got.Epochs[1].OfferingCount; n != 4 {
			t.Errorf("%s: Epoch 2 counts %d offerings, want 4 (the cancelled one not)", name, n)
		}
		if got.Epochs[2].OfferingCount != 0 {
			t.Errorf("%s: Epoch 3 counts %d", name, got.Epochs[2].OfferingCount)
		}
		o := got.Offerings[1]
		if o.SubjectName != "Naturlehre" || o.ModuleKind != epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS || o.Fields.GroupLabel != "G1" ||
			o.Enrolled != 0 || o.Requested != 0 {
			t.Errorf("%s: the row of Naturlehre: %v", name, o)
		}
		if got.Offerings[0].Id != draft.Offering.Id || got.Offerings[0].Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT ||
			got.Offerings[3].Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED {
			t.Errorf("%s: the states: %v", name, got.Offerings)
		}
	}
	// Another teacher reads the catalog without Lukas's draft.
	if got, err := s.svc.ListEpochOfferings(simon, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch2}); err != nil ||
		!slices.Equal(titles(got.Offerings), want[1:]) {
		t.Errorf("Simon's catalog: %v %v", got, err)
	}
	// An epoch without offerings, and one that does not exist.
	if got, err := s.svc.ListEpochOfferings(andrea, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch3}); err != nil || got.EpochId != epoch3 ||
		len(got.Offerings) != 0 {
		t.Errorf("Epoch 3: %v %v", got, err)
	}
	if got, err := s.svc.ListEpochOfferings(andrea, &epochsv1.ListEpochOfferingsRequest{EpochId: key()}); err != nil || len(got.Offerings) != 0 {
		t.Errorf("no such epoch: %v %v", got, err)
	}
	if _, err := s.svc.ListEpochOfferings(andrea, &epochsv1.ListEpochOfferingsRequest{EpochId: "zwei"}); code(err) != codes.InvalidArgument ||
		message(err) != "epoch_id" {
		t.Errorf("an epoch that is no UUID: %v", err)
	}

	// UJ-17.S30: Karin copies Epoch 2 into Epoch 3: four drafts (not the cancelled one) without the
	// topic; Simon, Lukas and Ruth (twice) are told once each.
	notices := s.count(`SELECT count(*) FROM notifications`)
	req := &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: epoch2, TargetEpochId: epoch3}
	copied, err := s.svc.CopyEpochOfferings(karin, req)
	if err != nil || copied.Copied != 4 {
		t.Fatalf("the copy: %v %v", copied, err)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices+3 {
		t.Errorf("%d notices, want 3", n-notices)
	}
	for teacher, n := range map[string]string{lukasID: "1", simonID: "1", ruthID: "2"} {
		if p, count := s.params(offerings.KindOfferingsCopied, teacher); count != 1 || p.After != n || p.Before != "2" {
			t.Errorf("the notice of %s: %d %+v", teacher, count, p)
		}
	}
	again, err := s.svc.CopyEpochOfferings(karin, req)
	if err != nil || again.Copied != 4 || s.count(`SELECT count(*) FROM module_offerings WHERE epoch_id = $1::uuid`, epoch3) != 4 {
		t.Errorf("a repeated copy: %v %v", again, err)
	}
	got, err := s.svc.ListEpochOfferings(karin, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch3})
	if err != nil || !slices.Equal(titles(got.Offerings), []string{"Holzwerkstatt III", "Naturlehre: Wasser", "Töpfern", "Deutsch: Lesetagebuch"}) ||
		got.Epochs[2].OfferingCount != 4 {
		t.Fatalf("Epoch 3 after the copy: %v %v", got, err)
	}
	for _, o := range got.Offerings {
		if o.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT || o.Fields.Topic != "" {
			t.Errorf("a copy: %v", o)
		}
	}
	if f := got.Offerings[1].Fields; f.GroupLabel != "G1" || f.Weekday != 2 || f.FirstWindow != 4 {
		t.Errorf("the copy of Naturlehre: %v", f)
	}
	if f := got.Offerings[0].Fields; f.RoomId != werkraum || f.MaxParticipants != 8 {
		t.Errorf("the copy of Holzwerkstatt III: %v", f)
	}
	// The teachers find their drafts; a student none.
	if mine, err := s.svc.ListMyOfferings(ruth, &epochsv1.ListMyOfferingsRequest{}); err != nil || len(mine.Offerings) != 4 {
		t.Errorf("Ruth's offerings: %v %v", mine, err)
	}

	// The refusals of a copy.
	for name, c := range map[string]struct {
		source, target string
		want           codes.Code
		msg            string
	}{
		"a source that is no UUID":   {"zwei", epoch3, codes.InvalidArgument, "source_epoch_id"},
		"a target that is no UUID":   {epoch2, "drei", codes.InvalidArgument, "target_epoch_id"},
		"into itself":                {epoch2, epoch2, codes.InvalidArgument, "target_epoch_id"},
		"from no such epoch":         {key(), epoch3, codes.InvalidArgument, "source_epoch_id"},
		"into no such epoch":         {epoch2, key(), codes.InvalidArgument, "target_epoch_id"},
		"from an epoch without any":  {epoch4, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 5`), codes.FailedPrecondition, "no_offerings"},
		"without an idempotency key": {epoch2, epoch3, codes.InvalidArgument, "idempotency_key"},
	} {
		k := key()
		if name == "without an idempotency key" {
			k = ""
		}
		_, err := s.svc.CopyEpochOfferings(karin, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: k, SourceEpochId: c.source, TargetEpochId: c.target})
		if code(err) != c.want || message(err) != c.msg {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The refused offerings and copies left nothing behind.
	if n := s.count(`SELECT count(*) FROM module_offerings WHERE epoch_id = $1::uuid`, epoch4); n != 0 {
		t.Errorf("%d offerings in Epoch 4", n)
	}
}

// The epoch the catalog opens on is the epoch being planned (catalog.Planning), the one the enrolment
// overview and the dashboard take: Epoch 2 from the opening of its window until it starts, even when the
// window of Epoch 3 is the next one to come; then Epoch 3 once its window opens.
func TestOfferings_catalogOpensOnThePlanningEpoch(t *testing.T) {
	s := newSite(t)
	andrea := s.as(s.only(authz.RoleSecretary, authz.RoleSchoolAdmin))
	for at, want := range map[time.Time]int32{
		time.Date(2026, 10, 12, 10, 0, 0, 0, clock.Zurich): 2, // window closed, not started
		time.Date(2026, 11, 2, 10, 0, 0, 0, clock.Zurich):  3, // Epoch 2 runs, the window of Epoch 3 is open
	} {
		s.clk.Set(at)
		got, err := s.svc.ListEpochOfferings(andrea, &epochsv1.ListEpochOfferingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		var number int32
		for _, e := range got.Epochs {
			if e.Id == got.EpochId {
				number = e.Number
			}
		}
		if number != want {
			t.Errorf("%v: the catalog opens on Epoch %d, want %d", at, number, want)
		}
	}
}

func TestOfferings_officeRenderers(t *testing.T) {
	r := offerings.Renderers()
	for _, c := range []struct {
		kind   string
		params notify.Params
		want   string
	}{
		{offerings.KindOfferingsCreated, notify.Params{After: "1"}, "1 Angebot für dich erstellt."},
		{offerings.KindOfferingsCreated, notify.Params{After: "3"}, "3 Angebote für dich erstellt."},
		{offerings.KindOfferingsCopied, notify.Params{Before: "2", After: "1"}, "1 Angebot aus Epoche 2 für dich kopiert."},
		{offerings.KindOfferingsCopied, notify.Params{Before: "2", After: "12"}, "12 Angebote aus Epoche 2 für dich kopiert."},
	} {
		got := r[c.kind].Render(i18n.DeCH, notify.View{Kind: c.kind, Params: c.params})
		if got.What != c.want || got.Topic != "Module" || got.Link != "/modules" {
			t.Errorf("%s %+v: %+v", c.kind, c.params, got)
		}
	}
}

// A failure in the middle of a copy or an offering for a teacher is INTERNAL and rolls back.
func TestOfferings_officePlantedFailures(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	toepfern := s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`)
	if _, err := s.svc.CreateOffering(lukas, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: holz,
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: 4, LastWindow: 4}}); err != nil {
		t.Fatal(err)
	}
	copyAll := func() error {
		_, err := s.svc.CopyEpochOfferings(karin, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: epoch2, TargetEpochId: epoch3})
		return err
	}
	forRuth := func() error {
		_, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: toepfern, TeacherId: ruthID,
			Fields: &epochsv1.OfferingFields{EpochId: epoch2, NoFixedTime: true}})
		return err
	}
	before := s.count(`SELECT count(*) FROM module_offerings`)
	for _, c := range []struct {
		table, op string
		calls     map[string]func() error
	}{
		{"notifications", "INSERT", map[string]func() error{"copy": copyAll, "for Ruth": forRuth}},
		{"background_jobs", "INSERT", map[string]func() error{"copy": copyAll, "for Ruth": forRuth}},
		{"module_offering_teachers", "INSERT", map[string]func() error{"copy": copyAll}},
		{"module_offerings", "INSERT", map[string]func() error{"copy": copyAll}},
		{"domain_events", "INSERT", map[string]func() error{"copy": copyAll}},
		{"processed_commands", "INSERT", map[string]func() error{"copy": copyAll}},
	} {
		unplant := s.plant(c.table, c.op, "")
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
	s.pool.Close()
	if _, err := s.svc.ListEpochOfferings(karin, &epochsv1.ListEpochOfferingsRequest{}); code(err) != codes.Internal {
		t.Errorf("list: %v", err)
	}
	if err := copyAll(); code(err) != codes.Internal {
		t.Errorf("copy: %v", err)
	}
}

// UJ-17.S85 (Go side): epochs prepared for the next school year change nothing the catalog reads on 2026-10-06 (the
// year that holds today).
func TestListEpochOfferings_ignoresTheNextYear(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	var next string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)', tstzrange('2027-06-14T00:00+02', '2027-06-25T12:00+02'), '[2027-09-27,2027-10-02)', 1)`, next); err != nil {
		t.Fatal(err)
	}
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	got, err := s.svc.ListEpochOfferings(karin, &epochsv1.ListEpochOfferingsRequest{})
	if err != nil || len(got.Epochs) != 5 {
		t.Fatalf("the catalog lists %d epochs: %v", len(got.GetEpochs()), err)
	}
	if mine, err := s.svc.ListMyOfferings(karin, &epochsv1.ListMyOfferingsRequest{}); err != nil || len(mine.Epochs) != 5 {
		t.Errorf("the offering form lists %d epochs: %v", len(mine.GetEpochs()), err)
	}
}

// failNth fails its nth query of any kind (counted from 1) and lets the rest through.
type failNth struct {
	offerings.Conn
	n, at int
}

func (f *failNth) hit() bool { f.n++; return f.n == f.at }

type failRow struct{}

func (failRow) Scan(...any) error { return errors.New("the database failed") }

func (f *failNth) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if f.hit() {
		return failRow{}
	}
	return f.Conn.QueryRow(ctx, sql, args...)
}

func (f *failNth) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if f.hit() {
		return nil, errors.New("the database failed")
	}
	return f.Conn.Query(ctx, sql, args...)
}

// Whichever read of the catalog fails, the answer is INTERNAL, not a partial list: every read of each call is failed in turn,
// and a call that is not told of the failure is an error of the test.
func TestListEpochOfferings_everyReadMayFail(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	calls := map[string]func(svc *offerings.Service) error{
		"the catalog": func(svc *offerings.Service) error {
			_, err := svc.ListEpochOfferings(karin, &epochsv1.ListEpochOfferingsRequest{})
			return err
		},
		"epoch 3": func(svc *offerings.Service) error {
			_, err := svc.ListEpochOfferings(karin, &epochsv1.ListEpochOfferingsRequest{EpochId: epoch3})
			return err
		},
		"my offerings": func(svc *offerings.Service) error {
			_, err := svc.ListMyOfferings(karin, &epochsv1.ListMyOfferingsRequest{})
			return err
		},
	}
	for name, call := range calls {
		// A run that fails nothing counts the reads the call makes.
		counter := &failNth{Conn: s.pool}
		if err := call(offerings.NewServiceOn(counter, s.clk, log)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if counter.n == 0 {
			t.Fatalf("%s reads nothing", name)
		}
		for at := 1; at <= counter.n; at++ {
			if err := call(offerings.NewServiceOn(&failNth{Conn: s.pool, at: at}, s.clk, log)); code(err) != codes.Internal {
				t.Errorf("%s, read %d of %d: %v", name, at, counter.n, err)
			}
		}
	}
}

// Every notice of the offerings renders in each locale for the variants of its parameters (the sole teacher, a
// message, one or several offerings) and names the module.
func TestRenderers_everyKindRenders(t *testing.T) {
	variants := []notify.Params{
		{Before: offerings.SoleTeacher, After: "1", Message: "Raumwechsel"},
		{Before: "Töpfern", After: "3", Message: ""},
		{Before: "2", After: "Töpfern", Message: "Raumwechsel"},
	}
	for kind, r := range offerings.Renderers() {
		for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
			for _, p := range variants {
				if text := r.Render(l, notify.View{Params: p}); text.What == "" && kind != "" {
					t.Errorf("%s in %s with %v renders nothing", kind, l, p)
				}
			}
		}
	}
}
