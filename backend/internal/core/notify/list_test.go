package notify_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The notification list of slice 1A.9: own entries only, rendered in the reader's language, newest
// first, listed only while the reader may still see the subject; marking read refuses another
// person's entry.

var today = time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)

func studentID(t *testing.T, pool *pgxpool.Pool, first, last string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`,
		first, last).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func roles(t *testing.T, pool *pgxpool.Pool, userID string) authz.Subject {
	t.Helper()
	var r int32
	if err := pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&r); err != nil {
		t.Fatal(err)
	}
	return authz.Subject{UserID: userID, Roles: authz.Role(r)}
}

// write commits one notice by actor at "at" for the recipients.
func write(t *testing.T, pool *pgxpool.Pool, actor string, at time.Time, n notify.Notice, recipients ...string) {
	t.Helper()
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := notify.NewBatch(actor, at).Add(ctx, tx, n, recipients...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// downPool is a pool on the test's database that is already closed: a database that is down.
func downPool(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	down, err := pgxpool.NewWithConfig(context.Background(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	down.Close()
	return down
}

func whats(entries []notify.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.What
	}
	return out
}

func TestList(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	karin := userID(t, pool, `email = 'karin.tobler@example.ch'`)
	andreaID := userID(t, pool, `email = 'andrea.brunner@example.ch'`)
	lukasID := userID(t, pool, `email = 'lukas.meier@example.ch'`)
	mirjamID := userID(t, pool, `email = 'mirjam@example.ch'`)
	noraID := userID(t, pool, `email = 'nora.keller@example.ch'`)
	elenaID := userID(t, pool, `email = 'elena.rossi@example.ch'`)
	norah := studentID(t, pool, "Norah", "Keller")
	elin := studentID(t, pool, "Elin", "Bucher")
	mirjam, lukas, andrea, nora, elena := roles(t, pool, mirjamID), roles(t, pool, lukasID), roles(t, pool, andreaID),
		roles(t, pool, noraID), roles(t, pool, elenaID)

	coach := notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: norah,
		Params: notify.Params{Before: "Lukas Meier", After: "Petra Lang", Message: "Lukas Meier übernimmt die Basisstufe."}}
	write(t, pool, karin, instant, coach, mirjamID, lukasID, andreaID, noraID, elenaID)
	// Later: a link to Elin by mistake, its removal, a role change by the school, and rows nobody renders.
	write(t, pool, karin, instant.Add(time.Minute), notify.Notice{Kind: notify.KindGuardianLinked, SubjectKind: notify.SubjectAccount,
		SubjectID: mirjamID, RelatedID: elin, Params: notify.Params{After: "custody,academic_view"}}, mirjamID)
	write(t, pool, karin, instant.Add(2*time.Minute), notify.Notice{Kind: notify.KindGuardianUnlinked, SubjectKind: notify.SubjectAccount,
		SubjectID: mirjamID, RelatedID: elin, Params: notify.Params{Before: "custody,academic_view"}}, mirjamID)
	write(t, pool, "", instant.Add(3*time.Minute), notify.Notice{Kind: notify.KindRolesChanged, SubjectKind: notify.SubjectAccount,
		SubjectID: lukasID, Params: notify.Params{Before: "TEACHER", After: "TEACHER,SECRETARY"}}, lukasID)
	write(t, pool, karin, instant.Add(4*time.Minute), notify.Notice{Kind: "later.kind", SubjectKind: notify.SubjectStudent, SubjectID: norah}, mirjamID)
	write(t, pool, karin, instant.Add(5*time.Minute), notify.Notice{Kind: notify.KindRolesChanged, SubjectKind: notify.SubjectAccount,
		SubjectID: lukasID}, mirjamID)
	write(t, pool, karin, instant.Add(6*time.Minute), notify.Notice{Kind: notify.KindGuardianFlags, SubjectKind: notify.SubjectAccount,
		SubjectID: mirjamID, RelatedID: norah, Params: notify.Params{Before: "custody", After: ""}}, mirjamID)
	if _, err := pool.Exec(ctx, `UPDATE notifications SET payload = '\xff' WHERE kind = $1 AND user_id = $2::uuid`,
		notify.KindGuardianFlags, mirjamID); err != nil {
		t.Fatal(err)
	}
	// Every write announced itself to the recipients' own scopes.
	if got := count(t, pool, `SELECT count(*) FROM domain_events WHERE type = $1`, notify.EventChanged); got != 11 {
		t.Fatalf("%d events", got)
	}
	if got := count(t, pool, `SELECT count(*) FROM domain_events WHERE type = $1 AND $2 = ANY(scopes)`,
		notify.EventChanged, "user:"+lukasID); got != 2 {
		t.Fatalf("%d events for Lukas", got)
	}
	// One event per recipient: her own scope alone, her own ID as the entity.
	if got := count(t, pool, `SELECT count(*) FROM domain_events WHERE type = $1 AND scopes <> ARRAY['user:' || entity_id::text]`,
		notify.EventChanged); got != 0 {
		t.Fatalf("%d events name another recipient", got)
	}

	rd := notify.NewReader(notify.NewRegistry())
	// Mirjam: newest first; the link to Elin is gone (she is not linked to Elin), its removal stays;
	// another account's subject, a kind nobody renders and a broken row are not listed.
	got, unread, err := rd.List(ctx, pool, mirjam, today, i18n.DeCH, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Elin Bucher ist nicht mehr mit deinem Konto verknüpft.", "Coach von Norah: Lukas Meier → Petra Lang"}
	if !slices.Equal(whats(got), want) || unread != 2 {
		t.Fatalf("Mirjam: %q, %d unread", whats(got), unread)
	}
	if e := got[1]; e.Topic != "Coach-Wechsel" || e.By != "Karin Tobler (Schulleitung)" || e.Message != coach.Params.Message ||
		e.Link != "/" || !e.CreatedAt.Equal(instant) || e.Read {
		t.Fatalf("Mirjam's coach entry: %+v", e)
	}
	// In French; with a limit the count still covers every unread entry.
	got, unread, err = rd.List(ctx, pool, mirjam, today, i18n.FrCH, 1)
	if err != nil || len(got) != 1 || unread != 2 || got[0].What != "Elin Bucher n’est plus lié·e à ton compte." || got[0].Topic != "Lien et droits de parent" {
		t.Fatalf("French: %+v, %d, %v", got, unread, err)
	}
	// Nora reads her own coach; Lukas the full name and his roles from the school; the office the person page.
	if got, _, err := rd.List(ctx, pool, nora, today, i18n.DeCH, 0); err != nil || !slices.Equal(whats(got), []string{"Dein Coach: Lukas Meier → Petra Lang"}) {
		t.Fatalf("Nora: %q, %v", whats(got), err)
	}
	got, _, err = rd.List(ctx, pool, lukas, today, i18n.En, 500)
	if err != nil || !slices.Equal(whats(got), []string{"Your roles: Teacher → Teacher, Office", "Coach of Norah Keller: Lukas Meier → Petra Lang"}) ||
		got[0].By != "The school" || got[1].Link != "/" {
		t.Fatalf("Lukas: %+v, %v", got, err)
	}
	if got, _, err := rd.List(ctx, pool, andrea, today, i18n.ItCH, 0); err != nil || len(got) != 1 || got[0].Link != "/people/"+norah ||
		got[0].What != "Coach di Norah Keller: Lukas Meier → Petra Lang" {
		t.Fatalf("Andrea: %+v, %v", got, err)
	}
	// The kitchen does not see students: the entry is not listed.
	if got, unread, err := rd.List(ctx, pool, elena, today, i18n.DeCH, 0); err != nil || len(got) != 0 || unread != 0 {
		t.Fatalf("Elena: %+v, %d, %v", got, unread, err)
	}

	mark := func(reader authz.Subject, ids []string, all bool) ([]notify.Entry, int, error) {
		var marked []notify.Entry
		var unread int
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var err error
			marked, unread, err = rd.MarkRead(ctx, tx, reader, instant.Add(time.Hour), today, i18n.DeCH, ids, all)
			return err
		})
		return marked, unread, err
	}
	idOf := func(reader authz.Subject, kind string) string {
		var id string
		if err := pool.QueryRow(ctx, `SELECT notification_id::text FROM notifications WHERE user_id = $1::uuid AND kind = $2 ORDER BY created_at LIMIT 1`,
			reader.UserID, kind).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mirjamCoach := idOf(mirjam, notify.KindCoachChanged)
	// Another person's entry: refused, nothing marked (UJ-11.E15).
	if _, _, err := mark(nora, []string{idOf(nora, notify.KindCoachChanged), mirjamCoach}, false); !errors.Is(err, notify.ErrForeign) {
		t.Fatalf("Nora marks Mirjam's entry: %v", err)
	}
	// An entry she may no longer see, and one that does not exist: not found (UJ-11.E14).
	for _, ids := range [][]string{{idOf(mirjam, notify.KindGuardianLinked)}, {jobKey(9)}, {mirjamCoach, jobKey(9)}} {
		if _, _, err := mark(mirjam, ids, false); !errors.Is(err, notify.ErrNotFound) {
			t.Fatalf("%v: %v", ids, err)
		}
	}
	for _, ids := range [][]string{nil, {"x"}} {
		if _, _, err := mark(mirjam, ids, false); !errors.Is(err, notify.ErrInvalid) {
			t.Fatalf("%v: %v", ids, err)
		}
	}
	if got := count(t, pool, `SELECT count(*) FROM notifications WHERE read_at IS NOT NULL`); got != 0 {
		t.Fatalf("%d marked", got)
	}
	events := count(t, pool, `SELECT count(*) FROM domain_events WHERE type = $1`, notify.EventChanged)
	marked, unread, err := mark(mirjam, []string{mirjamCoach}, false)
	if err != nil || len(marked) != 1 || !marked[0].Read || marked[0].Link != "/" || unread != 1 {
		t.Fatalf("marked %+v, %d unread, %v", marked, unread, err)
	}
	// Marking it again changes nothing and announces nothing.
	if _, unread, err := mark(mirjam, []string{mirjamCoach}, false); err != nil || unread != 1 {
		t.Fatalf("again: %d, %v", unread, err)
	}
	if got := count(t, pool, `SELECT count(*) FROM domain_events WHERE type = $1`, notify.EventChanged); got != events+1 {
		t.Fatalf("%d events after marking, want %d", got, events+1)
	}
	// All: every listed entry; the hidden ones stay as they are. Read entries stay listed.
	if marked, unread, err := mark(mirjam, nil, true); err != nil || len(marked) != 0 || unread != 0 {
		t.Fatalf("all: %+v, %d, %v", marked, unread, err)
	}
	got, unread, err = rd.List(ctx, pool, mirjam, today, i18n.DeCH, 0)
	if err != nil || len(got) != 2 || unread != 0 || !got[0].Read || !got[1].Read {
		t.Fatalf("after all: %+v, %d, %v", got, unread, err)
	}
	if got := count(t, pool, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND read_at IS NULL`, mirjamID); got != 4 {
		t.Fatalf("%d hidden entries of Mirjam unread, want 4", got)
	}

	// A broken database fails the list.
	broken := downPool(t, pool)
	if _, _, err := rd.List(ctx, broken, mirjam, today, i18n.DeCH, 0); err == nil {
		t.Fatal("a closed pool listed")
	}
}

// A feature registers the renderer of its kind; until then its entries are not listed.
func TestRegistry_aFeatureRegistersItsKind(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	karin := userID(t, pool, `email = 'karin.tobler@example.ch'`)
	mirjamID := userID(t, pool, `email = 'mirjam@example.ch'`)
	mirjam := roles(t, pool, mirjamID)
	norah := studentID(t, pool, "Norah", "Keller")
	write(t, pool, karin, instant, notify.Notice{Kind: "epochs.time_changed", SubjectKind: notify.SubjectStudent, SubjectID: norah,
		Params: notify.Params{Before: "Di", After: "Do"}}, mirjamID)
	registry := notify.NewRegistry()
	rd := notify.NewReader(registry)
	if got, _, err := rd.List(ctx, pool, mirjam, today, i18n.DeCH, 0); err != nil || len(got) != 0 {
		t.Fatalf("before: %+v, %v", got, err)
	}
	registry.Register("epochs.time_changed", notify.Renderer{AboutStudent: true})
	if got, _, _ := rd.List(ctx, pool, mirjam, today, i18n.DeCH, 0); len(got) != 0 {
		t.Fatal("a renderer without Render listed an entry")
	}
	registry.Register("epochs.time_changed", notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: v.Student.Name(), What: v.Params.Before + " → " + v.Params.After}
	}})
	if got, _, err := rd.List(ctx, pool, mirjam, today, i18n.DeCH, 0); err != nil || len(got) != 1 || got[0].What != "Di → Do" ||
		got[0].Topic != "Norah Keller" {
		t.Fatalf("after: %+v, %v", got, err)
	}
	// A coach that is not there and a removed right read "niemand" and "keine".
	write(t, pool, karin, instant.Add(time.Minute), notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent,
		SubjectID: norah, Params: notify.Params{After: "Petra Lang"}}, mirjamID)
	write(t, pool, karin, instant.Add(2*time.Minute), notify.Notice{Kind: notify.KindGuardianFlags, SubjectKind: notify.SubjectAccount,
		SubjectID: mirjamID, RelatedID: norah, Params: notify.Params{Before: "custody,info_only"}}, mirjamID)
	got, _, err := rd.List(ctx, pool, mirjam, today, i18n.DeCH, 2)
	if err != nil || !slices.Equal(whats(got), []string{"Deine Rechte für Norah Keller: Sorgerecht, Nur Information → keine",
		"Coach von Norah: niemand → Petra Lang"}) {
		t.Fatalf("%q, %v", whats(got), err)
	}
}

func canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// In the summer and until the new school year is settled: staff still find a notice about a student who was there at the end of the school year, but not one about a
// student who left in spring.
func TestTheListInTheSummer(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	id := func(sql string, args ...any) (id string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	teacher, admin := id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`), id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 LIMIT 1`, int32(authz.RoleSchoolAdmin))
	stayed, left := studentID(t, pool, "Tim", "Aebi"), studentID(t, pool, "Finn", "Gerber")
	if _, err := pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-04-01') WHERE student_id = $1::uuid`, left); err != nil {
		t.Fatal(err)
	}
	july := time.Date(2027, 7, 5, 0, 0, 0, 0, time.UTC)
	for _, student := range []string{stayed, left} {
		write(t, pool, admin, july, notify.Notice{Kind: notify.KindCoachChanged, SubjectKind: notify.SubjectStudent, SubjectID: student}, teacher)
	}
	list := func(day time.Time) (n int) {
		t.Helper()
		entries, _, err := notify.NewReader(notify.NewRegistry()).List(ctx, pool, roles(t, pool, teacher), day, i18n.DeCH, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}
	if n := list(july); n != 1 {
		t.Errorf("in July: %d entries, want only the student who was there at the end", n)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`); err != nil {
		t.Fatal(err)
	}
	// The new school year has no classes yet, then the first of them: nobody has left, but for whoever had left before (#499).
	if n := list(time.Date(2027, 8, 30, 0, 0, 0, 0, time.UTC)); n != 1 {
		t.Errorf("in the new school year before the import: %d entries", n)
	}
	if _, err := pool.Exec(ctx, `WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-30,2028-07-08)', 5, class_id FROM c`, studentID(t, pool, "Leo", "Keller")); err != nil {
		t.Fatal(err)
	}
	if n := list(time.Date(2027, 9, 10, 0, 0, 0, 0, time.UTC)); n != 1 {
		t.Errorf("half imported: %d entries", n)
	}
	if n := list(time.Date(2027, 9, 29, 0, 0, 0, 0, time.UTC)); n != 0 {
		t.Errorf("once the year is settled without them: %d entries", n)
	}
}

// Whoever has just seen a record has seen her notices about it: they are read, and her devices are told once. Other kinds, other records and other
// people's entries stay.
func TestMarkSeen(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	at := time.Date(2027, 1, 11, 8, 0, 0, 0, time.UTC)
	account := func(email string) (id string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT user_id::text FROM users WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mirjam, sandra, karin := account("mirjam@example.ch"), account("sandra@example.ch"), account("karin.tobler@example.ch")
	leo, tim := studentID(t, pool, "Leo", "Keller"), studentID(t, pool, "Tim", "Aebi")
	for _, n := range []notify.Notice{{Kind: notify.KindGuardianFlags, RelatedID: leo}, {Kind: notify.KindGuardianFlags, RelatedID: tim}, {Kind: notify.KindGuardianLinked, RelatedID: leo}} {
		n.SubjectKind = notify.SubjectAccount
		for _, who := range []string{mirjam, sandra} {
			n.SubjectID = who
			write(t, pool, karin, at, n, who)
		}
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	events := func() int {
		return count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2::uuid`, notify.EventChanged, mirjam)
	}
	before := events()
	for range 2 {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return notify.MarkSeen(ctx, tx, at.Add(time.Minute), mirjam, leo, notify.KindGuardianFlags)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(`SELECT count(*) FROM notifications WHERE read_at IS NOT NULL`); n != 1 {
		t.Errorf("%d entries are read, want 1", n)
	}
	if n := count(`SELECT count(*) FROM notifications WHERE read_at IS NOT NULL AND user_id = $1::uuid AND related_id = $2::uuid AND kind = $3`, mirjam, leo, notify.KindGuardianFlags); n != 1 {
		t.Error("it is another entry")
	}
	if n := events() - before; n != 1 {
		t.Errorf("her devices were told %d times, want once", n)
	}
}
