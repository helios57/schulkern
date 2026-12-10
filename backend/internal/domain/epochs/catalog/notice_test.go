package catalog_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Changing the dates of an epoch with released offerings (slice 2D.2; UJ-17.S55): students with a login,
// guardians and teachers are told once each, with the old and the new window and the message; an epoch
// without a released offering tells nobody.

func (s *site) epoch(number int) *epochsv1.Epoch {
	s.t.Helper()
	for _, e := range s.list() {
		if int(e.Number) == number {
			return e
		}
	}
	s.t.Fatalf("no epoch %d", number)
	return nil
}

func (s *site) told() map[string]int {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text, count(*)::integer FROM notifications WHERE kind = $1 GROUP BY user_id`, catalog.KindEpochChanged)
	if err != nil {
		s.t.Fatal(err)
	}
	type count struct {
		id string
		n  int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c count, err error) { return c, r.Scan(&c.id, &c.n) })
	if err != nil {
		s.t.Fatal(err)
	}
	out := map[string]int{}
	for _, c := range list {
		out[c.id] = c.n
	}
	return out
}

func TestSaveEpoch_tellsTheReleasedEpoch(t *testing.T) {
	s := newSite(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	off := offerings.NewService(s.pool, s.clock, log)
	var module, teacher, third string
	if err := s.pool.QueryRow(context.Background(), `SELECT module_id::text, owner_user_id::text, (SELECT epoch_id::text FROM epochs WHERE number = 3)
		FROM modules WHERE title = 'Holzwerkstatt I'`).Scan(&module, &teacher, &third); err != nil {
		t.Fatal(err)
	}
	made, err := off.CreateOffering(s.admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher,
		Fields: &epochsv1.OfferingFields{EpochId: third, NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	// Epoch 3 has a draft only: nobody is told yet.
	e3 := s.epoch(3)
	if e3.OfferingCount != 1 || e3.ReleasedCount != 0 {
		t.Fatalf("the counts: %d %d", e3.OfferingCount, e3.ReleasedCount)
	}
	earlier := proto.Clone(e3.Dates).(*epochsv1.EpochDates)
	earlier.EnrolmentFirstDay = d(2026, 10, 5)
	save := func(id string, dates *epochsv1.EpochDates, message string) error {
		_, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: id, Dates: dates, Message: message})
		return err
	}
	if err := save(e3.Id, earlier, ""); err != nil {
		t.Fatal(err)
	}
	if len(s.told()) != 0 {
		t.Fatal("a draft epoch told people")
	}
	if _, err := off.ReleaseOffering(s.admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
		t.Fatal(err)
	}
	if got := s.epoch(3); got.ReleasedCount != 1 {
		t.Fatalf("released: %d", got.ReleasedCount)
	}

	// Epoch 5 has nothing released: its change tells nobody.
	e5 := s.epoch(5)
	later := proto.Clone(e5.Dates).(*epochsv1.EpochDates)
	later.EnrolmentClosesAt = "17:00"
	if err := save(e5.Id, later, "ohne Wirkung"); err != nil {
		t.Fatal(err)
	}
	if len(s.told()) != 0 {
		t.Fatal("an epoch without a released offering told people")
	}

	// A message that is too long is refused.
	if err := save(e3.Id, e3.Dates, strings.Repeat("x", 201)); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a long message: %v", err)
	}

	// Epoch 3: back to the earlier dates is a change again, now told.
	if err := save(e3.Id, e3.Dates, "Die Einschreibung beginnt später."); err != nil {
		t.Fatal(err)
	}
	got := s.told()
	rows, err := s.pool.Query(context.Background(), `
		SELECT DISTINCT x.u FROM (
		    SELECT st.user_id::text AS u FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> $1::date
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            JOIN student_enrollments se ON se.student_id = sg.student_id AND se.active_period @> $1::date
		            WHERE sg.valid_period @> $1::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		    UNION ALL SELECT $2::text) x
		JOIN users ON users.user_id::text = x.u WHERE users.status <> 'NOT_INVITED' AND x.u <> $3`, "2026-10-06", teacher, adminID(s))
	if err != nil {
		t.Fatal(err)
	}
	want, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(want) < 3 || len(got) != len(want) {
		t.Fatalf("told %d people, want %d", len(got), len(want))
	}
	for _, u := range want {
		if got[u] != 1 {
			t.Errorf("%s got %d notices", u, got[u])
		}
	}
	if got[adminID(s)] != 0 {
		t.Error("the school admin who saved it is told")
	}
	// Saving the same dates again tells nobody.
	if err := save(e3.Id, e3.Dates, ""); err != nil {
		t.Fatal(err)
	}
	if len(s.told()) != len(want) {
		t.Fatal("the same dates told people")
	}
	for _, n := range s.told() {
		if n != 1 {
			t.Fatal("somebody was told twice")
		}
	}
	// The text: epoch, old and new window, message.
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, catalog.KindEpochChanged, teacher).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	params, err := notify.ParseParams(payload)
	if err != nil {
		t.Fatal(err)
	}
	text := catalog.Renderer().Render(i18n.DeCH, notify.View{Kind: catalog.KindEpochChanged, Params: params})
	if text.What != "Epoche 3: Einschreibung 05.10.2026–18.12.2026 18:00 → 07.12.2026–18.12.2026 18:00 «Die Einschreibung beginnt später.»" {
		t.Errorf("the text: %q", text.What)
	}
}

func adminID(s *site) string {
	p, _ := session.PrincipalFrom(s.admin)
	return p.UserID
}
