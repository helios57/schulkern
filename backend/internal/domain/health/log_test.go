package health_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func (s *site) list(req *healthv1.ListHealthAccessRequest) *healthv1.ListHealthAccessResponse {
	s.t.Helper()
	out, err := s.dpo.ListHealthAccess(s.as("Marc Bühler"), req)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func rows(out *healthv1.ListHealthAccessResponse) string {
	var lines []string
	for _, e := range out.Entries {
		lines = append(lines, strings.TrimSpace(fmt.Sprintf("%d %s %s/%s %q %s %s %s", e.No, strings.TrimPrefix(e.Action.String(), "HEALTH_ACCESS_ACTION_"), e.ActorName,
			strings.Join(e.ActorRoles, "+"), e.StudentName, strings.Join(e.Fields, "+"), e.Purpose, e.Reason)))
	}
	return strings.Join(lines, "\n")
}

// Steps UJ-06.S1 and E20 (Go): the DPO reads who did what and why, with the refusals that authz decided before the service, and her own look is an
// entry; the filters; the check of the chain.
func TestAccessLog(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	if _, err := s.card(s.as("Lukas Meier"), s.leo); err != nil {
		t.Fatal(err)
	}
	thomas, _ := session.PrincipalFrom(s.as("Thomas Frei"))
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/GetHealthProfile", &healthv1.GetHealthProfileRequest{StudentId: s.leo})
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/OpenEmergencyCard", &healthv1.OpenEmergencyCardRequest{StudentId: s.leo})
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/ReadParentsNote", &healthv1.ReadParentsNoteRequest{StudentId: s.leo})
	// No access to a child's data: a list, the allergies, an unknown child, no child at all.
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/ListEmergencyCards", &healthv1.ListEmergencyCardsRequest{})
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/GetHealthSummary", &healthv1.GetHealthSummaryRequest{StudentId: s.leo})
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/GetHealthProfile", &healthv1.GetHealthProfileRequest{StudentId: key()})
	s.svc.Denied(context.Background(), thomas, "/schulkern.health.v1.HealthService/GetHealthProfile", &healthv1.GetHealthProfileRequest{StudentId: "leo"})

	all := s.list(&healthv1.ListHealthAccessRequest{})
	same(t, "the log", rows(all), `6 DENIED Thomas Frei/FINANCE_ADMIN "Leo Keller" parents_note NO_RIGHT
5 DENIED Thomas Frei/FINANCE_ADMIN "Leo Keller" emergency_card NO_RIGHT
4 DENIED Thomas Frei/FINANCE_ADMIN "Leo Keller" health_profile NO_RIGHT
3 READ Lukas Meier/TEACHER "Leo Keller" emergency_card+emergency_hint EMERGENCY_CARD
2 CREATE Mirjam Keller/GUARDIAN "Leo Keller" allergies+emergency_hint+parents_note PROFILE
1 CREATE Mirjam Keller/GUARDIAN "Leo Keller" consent CONSENT`)
	if all.More || all.Check != nil {
		t.Errorf("more: %t, check: %+v", all.More, all.Check)
	}
	same(t, "refused, with the own look before", rows(s.list(&healthv1.ListHealthAccessRequest{Action: healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_DENIED, BeforeNo: 6})),
		`5 DENIED Thomas Frei/FINANCE_ADMIN "Leo Keller" emergency_card NO_RIGHT
4 DENIED Thomas Frei/FINANCE_ADMIN "Leo Keller" health_profile NO_RIGHT`)
	if n := len(s.list(&healthv1.ListHealthAccessRequest{StudentName: " leo k"}).Entries); n != 6 {
		t.Errorf("Leo's entries: %d", n)
	}
	if n := len(s.list(&healthv1.ListHealthAccessRequest{StudentName: "Lia"}).Entries) + len(s.list(&healthv1.ListHealthAccessRequest{StudentName: "%"}).Entries); n != 0 {
		t.Errorf("entries of nobody: %d", n)
	}
	day := func(d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: 2026, Month: 11, Day: d} }
	if n := len(s.list(&healthv1.ListHealthAccessRequest{From: day(18), To: day(18), StudentName: "Leo"}).Entries); n != 6 {
		t.Errorf("of the day: %d", n)
	}
	if n := len(s.list(&healthv1.ListHealthAccessRequest{From: day(19)}).Entries) + len(s.list(&healthv1.ListHealthAccessRequest{To: day(17)}).Entries); n != 0 {
		t.Errorf("of the days around: %d", n)
	}
	marc := s.as("Marc Bühler")
	for field, req := range map[string]*healthv1.ListHealthAccessRequest{"from": {From: &commonv1.LocalDate{Year: 2026, Month: 2, Day: 30}}, "to": {From: day(18), To: day(17)}} {
		_, err := s.dpo.ListHealthAccess(marc, req)
		want(t, "a wrong "+field, err, codes.InvalidArgument, field)
	}
	_, err := s.dpo.ListHealthAccess(context.Background(), &healthv1.ListHealthAccessRequest{})
	want(t, "nobody", err, codes.Unauthenticated, "")

	// The own looks: all of them, without a child.
	looks := s.list(&healthv1.ListHealthAccessRequest{Action: healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_READ})
	if e := looks.Entries[0]; len(looks.Entries) != 9 || e.ActorName != "Marc Bühler" || e.AboutStudent || e.Purpose != "ACCESS_LOG" || strings.Join(e.Fields, "") != "access_log" {
		t.Errorf("the looks: %s", rows(looks))
	}

	check, err := s.dpo.CheckAccessLog(marc, &healthv1.CheckAccessLogRequest{})
	if err != nil || check.Check.BrokenAt != 0 || check.Check.Entries != 15 || !check.Check.At.AsTime().Equal(s.clock.Now()) {
		t.Fatalf("the check: %+v, %v", check, err)
	}
	s.clock.Advance(time.Minute)
	s.exec(`UPDATE audit.entries SET actor_id = NULL WHERE entry_no = 3`)
	if check, err = s.dpo.CheckAccessLog(marc, &healthv1.CheckAccessLogRequest{}); err != nil || check.Check.BrokenAt != 3 || check.Check.Missing || check.Check.Entries != 14 || len(check.Check.BrokenNos) != 1 {
		t.Errorf("the broken chain: %+v, %v", check, err)
	}
	if got := s.list(&healthv1.ListHealthAccessRequest{}).Check; got.GetBrokenAt() != 3 || got.GetOverdue() {
		t.Errorf("the page shows the latest check: %+v", got)
	}
	s.clock.Advance(27 * time.Hour)
	if got := s.list(&healthv1.ListHealthAccessRequest{}).Check; !got.GetOverdue() {
		t.Errorf("a check older than 26 hours says nothing about now: %+v", got)
	}
}

// The log is read in pages of 50.
func TestAccessLog_pages(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.exec(`SELECT audit.append($1, NULL, 'SYSTEM', NULL, 'READ', $2::uuid, '{health_profile}', 'PROFILE', NULL, NULL) FROM generate_series(1, 60)`, s.clock.Now(), s.leo)
	first := s.list(&healthv1.ListHealthAccessRequest{})
	if len(first.Entries) != 50 || !first.More || first.Entries[49].No != 11 {
		t.Fatalf("the first page: %d, more %t", len(first.Entries), first.More)
	}
	if rest := s.list(&healthv1.ListHealthAccessRequest{BeforeNo: 11}); len(rest.Entries) != 10 || rest.More {
		t.Errorf("the second page: %d, more %t", len(rest.Entries), rest.More)
	}
}

// @UJ-06.E1
func TestSealedNoteInAnotherRow(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	mirjam := s.as("Mirjam Keller")
	s.ok(s.give(mirjam, s.nora))
	if _, err := s.save(mirjam, s.nora, 0, "", "Heuschnupfen"); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_health_profiles SET parents_note_sealed = (SELECT parents_note_sealed FROM student_health_profiles WHERE student_id = $1::uuid) WHERE student_id = $2::uuid`, s.leo, s.nora)
	got := s.since(func() {
		if p := s.profile(mirjam, s.nora); p.ParentsNote.Text != "" || !p.ParentsNote.Unreadable || p.EmergencyHint.Unreadable {
			t.Errorf("Nora's page with Leo's note: %+v", p)
		}
	})
	same(t, "the entry", got, "FAILED Mirjam Keller/GUARDIAN Norah parents_note PROFILE")
	// One alarm a day, which names the entry.
	s.profile(mirjam, s.nora)
	same(t, "the alarm", s.text(`SELECT string_agg(split_part(convert_from(payload, 'UTF8'), E'\n', 1) || ' ' || split_part(convert_from(payload, 'UTF8'), E'\n', 2), ',') FROM background_jobs WHERE kind = 'ops.security_alert'`),
		"CiphertextAADFailure "+s.text(`SELECT min(entry_no)::text FROM audit.entries WHERE action = 'FAILED'`))
	// Nothing is written over a value that does not open.
	_, err := s.save(mirjam, s.nora, 1, "", "neu")
	want(t, "saving", err, codes.FailedPrecondition, "unreadable")
}

// Step UJ-06.E62 (Go): a value the operator gave up says so, raises no alarm any more, and the family enters it anew or lets it go.
func TestGivenUp_theFamilyEntersItAnew(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	mirjam := s.as("Mirjam Keller")
	var held []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT parents_note_sealed FROM student_health_profiles WHERE student_id = $1::uuid`, s.leo).Scan(&held); err != nil {
		t.Fatal(err)
	}
	give := func() {
		t.Helper()
		s.exec(`UPDATE student_health_profiles SET parents_note_sealed = $2 WHERE student_id = $1::uuid`, s.leo, crypto.GiveUp(held))
	}
	give()
	if p := s.profile(mirjam, s.leo); !p.ParentsNote.GivenUp || !p.ParentsNote.Unreadable || p.ParentsNote.Text != "" || p.EmergencyHint.GivenUp || p.EmergencyHint.Text != hint {
		t.Errorf("the page: %+v", p)
	}
	same(t, "no alarm", s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = 'ops.security_alert'`), "0")
	var version int64
	same(t, "entered anew", s.since(func() {
		v, err := s.save(mirjam, s.leo, 1, hint, note, peanuts())
		s.ok(err)
		version = v
	}), "UPDATE Mirjam Keller/GUARDIAN Leo parents_note PROFILE")
	if p := s.profile(mirjam, s.leo); p.ParentsNote.GivenUp || p.ParentsNote.Text != note {
		t.Errorf("after it: %+v", p)
	}
	give()
	same(t, "let go", s.since(func() {
		_, err := s.save(mirjam, s.leo, version, hint, "", peanuts())
		s.ok(err)
	}), "DELETE Mirjam Keller/GUARDIAN Leo parents_note PROFILE")
	same(t, "nothing is left of it", s.text(`SELECT (parents_note_sealed IS NULL)::text FROM student_health_profiles WHERE student_id = $1::uuid`, s.leo), "true")
}

// REQ-CUST-GOV-004: the operator withdraws the consent for the family while the feature is off; all it covered goes, the safety flag stays, the log names who did it.
func TestWithdraw(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newSite(t)
	s.filled()
	withdraw := func(student string) (flagged bool, err error) {
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
			flagged, err = health.Withdraw(ctx, tx, s.clock.Now(), student, "Reto Keller")
			return err
		})
		return flagged, err
	}
	same(t, "the entries", s.since(func() {
		if flagged, err := withdraw(s.leo); err != nil || !flagged {
			t.Errorf("Leo: %t, %v", flagged, err)
		}
	}), "DELETE -/SYSTEM Leo consent,allergies,emergency_hint,parents_note CONSENT_REVOKED_FOR Reto Keller\nCREATE -/SYSTEM Leo safety_flag VITAL_INTEREST")
	same(t, "what is left", s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM student_diet_tags), (SELECT count(*) FROM consents WHERE revoked_at IS NULL),
		(SELECT count(*) FROM student_health_profiles WHERE emergency_hint_sealed IS NOT NULL OR parents_note_sealed IS NOT NULL), (SELECT count(*) FROM vital_interest_flags WHERE closed_at IS NULL))`), "0 0 0 1")
	if _, err := withdraw(s.leo); !errors.Is(err, consent.ErrNotGiven) {
		t.Errorf("twice: %v", err)
	}
	// The school admin closes the to-do after the talk; nobody of the family revoked it, so nobody is told.
	karin := s.as("Karin Tobler")
	flags, err := s.svc.ListSafetyFlags(karin, &healthv1.ListSafetyFlagsRequest{})
	if err != nil || len(flags.Flags) != 1 || flags.Flags[0].RevokedByName != "" {
		t.Fatalf("the to-do: %+v, %v", flags, err)
	}
	if _, err := s.svc.CloseSafetyFlag(karin, &healthv1.CloseSafetyFlagRequest{IdempotencyKey: key(), FlagId: flags.Flags[0].Id, Talked: true}); err != nil {
		t.Errorf("closing it: %v", err)
	}
	same(t, "nobody is told", s.text(`SELECT count(*)::text FROM notifications WHERE kind = 'health.flag_closed'`), "0")
	// Nothing life-threatening: no flag. A parent gives the consent again, when the feature is back.
	s.ok(s.give(s.as("Mirjam Keller"), s.nora))
	if flagged, err := withdraw(s.nora); err != nil || flagged {
		t.Errorf("Nora: %t, %v", flagged, err)
	}
	s.ok(s.give(s.as("Mirjam Keller"), s.nora))
	if _, err := withdraw(key()); err == nil {
		t.Error("an unknown child")
	}
}

// Step UJ-06.E7 (Go): without the key of a stored value nothing is shown as empty; the allergy and the contacts still show, on every page.
func TestKeyUnavailable(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	other, err := crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v2:", 1))
	if err != nil {
		t.Fatal(err)
	}
	s.with(other)
	mirjam, lukas := s.as("Mirjam Keller"), s.as("Lukas Meier")
	if p := s.profile(mirjam, s.leo); !p.EmergencyHint.Unreadable || !p.ParentsNote.Unreadable || p.EmergencyHint.Text != "" || allergies(p.Allergies) != "PEANUTS!" {
		t.Errorf("the page: %+v", p)
	}
	out, err := s.card(lukas, s.leo)
	if err != nil || !out.Card.EmergencyHint.Unreadable || allergies(out.Card.Allergies) != "PEANUTS!" || len(out.Card.Contacts) != 1 {
		t.Errorf("the card: %+v, %v", out, err)
	}
	same(t, "the alarm", s.text(`SELECT split_part(split_part(convert_from(payload, 'UTF8'), E'\n', 1) || ' ' || split_part(convert_from(payload, 'UTF8'), E'\n', 2), ' ', 1) FROM background_jobs WHERE kind = 'ops.security_alert'`), "CiphertextKeyUnavailable")
	if !strings.Contains(s.logged.String(), "CiphertextKeyUnavailable") {
		t.Error("the operator's log does not name the class")
	}
	// The consent can be revoked all the same: the values are deleted, not read.
	s.ok(s.revoke(mirjam, s.leo))
	// The key back in place opens what is sealed with it.
	s.with(s.keys)
	if p := s.profile(mirjam, s.leo); p.EmergencyHint.Unreadable || !p.SafetyFlagOpen {
		t.Errorf("after the revocation: %+v", p)
	}
}

// Readers, a parent who saves and one who revokes at the same moment: nobody reads what the consent no longer covers, nothing is lost and the
// chain holds.
func TestAtTheSameMoment(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	sandra, reto, lukas, simon := s.as("Sandra Wyss"), s.as("Reto Wyss"), s.as("Lukas Meier"), s.as("Simon Hunziker")
	s.ok(s.give(sandra, mael))
	if _, err := s.save(sandra, mael, 0, hint, note, peanuts()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	revoked := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			<-start
			for range 5 {
				over := false
				select {
				case <-revoked:
					over = true
				default:
				}
				out, err := s.card(lukas, mael)
				if err != nil {
					t.Error(err)
				} else if over && (out.Card.EmergencyHint.Text != "" || !out.Card.SafetyFlag) {
					t.Errorf("the card after the revocation: %+v", out.Card)
				} else if out.Card.EmergencyHint.Text == "" && !out.Card.SafetyFlag {
					t.Errorf("neither the hint nor the flag: %+v", out.Card)
				}
				if _, err := s.emergency(simon, key(), mael); err != nil {
					t.Error(err)
				}
			}
		})
	}
	saves := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			<-start
			_, err := s.save(sandra, mael, 1, hint+", rechts", note, peanuts())
			saves <- err
		})
	}
	wg.Go(func() {
		<-start
		if err := s.revoke(reto, mael); err != nil {
			t.Error(err)
		}
		close(revoked)
	})
	close(start)
	wg.Wait()
	close(saves)
	saved := 0
	for err := range saves {
		if err == nil {
			saved++
		}
	}
	if saved > 1 {
		t.Error("two saves of the same version both succeeded")
	}
	if n := s.text(`SELECT ((SELECT count(*) FROM student_health_profiles WHERE emergency_hint_sealed IS NOT NULL OR parents_note_sealed IS NOT NULL) + (SELECT count(*) FROM student_diet_tags WHERE student_id = $1::uuid))::text`, mael); n != "0" {
		t.Errorf("%s values are left after the revocation", n)
	}
	s.valid()
}

// services collects the services a feature registers.
type services map[string]bool

func (s services) RegisterService(sd *grpc.ServiceDesc, _ any) { s[sd.ServiceName] = true }

// Switched off, every RPC of the feature answers UNIMPLEMENTED (ADR-24), and its maintenance runs all the same; switched on, it needs a key and the
// access log, else the installation does not start.
func TestFeature(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	start := func(on bool, keys *crypto.Keys) (*feature.Registry, error) {
		t.Helper()
		var enabled []string
		if on {
			enabled = []string{health.Name}
		}
		reg, err := feature.New([]feature.Feature{health.Feature()}, enabled)
		if err != nil {
			t.Fatal(err)
		}
		return reg, reg.Start(feature.Deps{Pool: s.pool, Clock: s.clock, FieldKeys: keys, Notices: notify.NewRegistry()}, services{}, jobs.NewRunner(s.pool, s.clock, nil))
	}
	for _, on := range []bool{true, false} {
		reg, err := start(on, s.keys)
		if err != nil {
			t.Fatal(err)
		}
		for _, sd := range health.Feature().Services {
			for _, m := range sd.Methods {
				if reg.Unimplemented("/"+sd.ServiceName+"/"+m.MethodName) == on {
					t.Errorf("on %t: %s", on, m.MethodName)
				}
			}
		}
		if err := reg.Maintain(context.Background(), s.pool, s.clock.Now()); err != nil {
			t.Errorf("on %t: the maintenance: %v", on, err)
		}
	}
	if _, err := start(true, nil); err == nil || !strings.Contains(err.Error(), "SCHULKERN_FIELD_KEYS") {
		t.Errorf("without a key: %v", err)
	}
	s.exec(`DROP SCHEMA audit CASCADE`)
	if _, err := start(true, s.keys); err == nil || !strings.Contains(err.Error(), "schulkern bootstrap") {
		t.Errorf("without the access log: %v", err)
	}
	if _, err := start(false, nil); err != nil {
		t.Errorf("switched off it needs neither: %v", err)
	}
	// Without its log nothing is read: the profile is not answered.
	s.exec(`INSERT INTO consents (student_id, purpose, given_at) VALUES ($1::uuid, 'HEALTH', $2)`, s.leo, s.clock.Now())
	sealed, _ := s.keys.Seal([]byte("Heuschnupfen"), crypto.AAD(s.leo, health.FieldNote))
	s.exec(`INSERT INTO student_health_profiles (student_id, parents_note_sealed, updated_at) VALUES ($1::uuid, $2, $3)`, s.leo, sealed, s.clock.Now())
	_, err := s.svc.GetHealthProfile(s.as("Mirjam Keller"), &healthv1.GetHealthProfileRequest{StudentId: s.leo})
	want(t, "a read without its entry", err, codes.Internal, "internal")
}

// The notices in the list, in every language: a health detail in none, the child only for her family and the to-do.
func TestRenderers(t *testing.T) {
	t.Parallel()
	health.RegisterTopics()
	view := notify.View{Params: notify.Params{Subject: "10:10"}, Reader: authz.Subject{UserID: key(), Roles: authz.RoleGuardian},
		Student: &notify.Student{ID: "id", FirstName: "Leo", LastName: "Keller"}}
	for kind, want := range map[string][2]string{
		health.KindFlagOpened:      {"Bitte mit den Eltern von Leo Keller sprechen", "/health/flags"},
		health.KindFlagClosed:      {"Der Hinweis zu Leo ist nach dem Gespräch mit der Schulleitung entfernt", "/health?student=id"},
		health.KindEmergency:       {"Um 10:10 wurde im Notfall eine Notfallkarte geöffnet. Bitte nachfragen", "/overview"},
		health.KindEmergencyFamily: {"Für Leo wurde um 10:10 die Notfallkarte geöffnet. Die Schule ruft dich an", "/health?student=id"},
	} {
		r := health.Renderers()[kind]
		if got := r.Render(i18n.DeCH, view); got.What != want[0] || got.Link != want[1] {
			t.Errorf("%s: %+v", kind, got)
		}
		for _, l := range []i18n.Locale{i18n.FrCH, i18n.ItCH, i18n.En} {
			if got := r.Render(l, view); got.What == "" || strings.Contains(got.What, "{") || (kind == health.KindEmergency && strings.Contains(got.What, "Leo")) {
				t.Errorf("%s in %s: %+v", kind, l, got)
			}
		}
		if got := r.Render(i18n.DeCH, notify.View{}); kind != health.KindEmergency && got.What != "" {
			t.Errorf("%s without its student: %+v", kind, got)
		}
	}
}
