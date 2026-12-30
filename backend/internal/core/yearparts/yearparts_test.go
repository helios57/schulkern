package yearparts_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear/yearrpc"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var (
	karin, office, lukas, elena = seed.Karin.Email, seed.Andrea.Email, seed.Lukas.Email, seed.Elena.Email
	mirjam                      = seed.Mirjam.Email
	petra                       = "petra.lang@example.ch"
)

const (
	team    = corev1.YearPartAudience_YEAR_PART_AUDIENCE_TEAM
	places  = corev1.YearPartAudience_YEAR_PART_AUDIENCE_PLACES
	persons = corev1.YearPartAudience_YEAR_PART_AUDIENCE_PERSONS
	part    = corev1.YearPart_YEAR_PART_DATES
)

// plan is the school on Monday 2027-01-11 with the year 2027/28 in preparation. Two dates of it are finished, the *Startfest* for everybody and the
// *Elternabend* in Lernwil, one is a draft. Of the staff only Karin (school admin), Andrea (secretary), Lukas, Petra (Spielhausen) and Elena (Lernwil) are there.
type plan struct {
	t                                *testing.T
	pool                             *pgxpool.Pool
	clock                            *clocktest.FakeClock
	dates                            *dates.Service
	svc                              *yearparts.Service
	next, lernwil, spielhausen, kind string
	party, evening                   string
}

func newPlan(t *testing.T) *plan {
	t.Helper()
	p := &plan{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich))}
	p.with(p.pool)
	p.exec(`INSERT INTO sites (name) VALUES ('Lernwil'), ('Spielhausen')`)
	p.lernwil, p.spielhausen = p.text(`SELECT site_id::text FROM sites WHERE name = 'Lernwil'`), p.text(`SELECT site_id::text FROM sites WHERE name = 'Spielhausen'`)
	p.exec(`UPDATE users SET status = 'LOCKED' WHERE roles & $1 <> 0 AND email::text <> ALL ($2::text[])`, int32(authz.StaffRoles), []string{karin, office, lukas, petra, elena})
	p.exec(`INSERT INTO staff_places (user_id, site_id) SELECT user_id, CASE WHEN email = $1 THEN $2::uuid ELSE $3::uuid END FROM users WHERE email IN ($1, $4)`, petra, p.spielhausen, p.lernwil, elena)
	p.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', NULL)`)
	p.next, p.kind = p.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2027/28'`), p.text(`SELECT kind_id::text FROM date_kinds WHERE name = 'Elternabend'`)
	p.party = p.date(&corev1.SchoolDate{Title: "Startfest", FirstDay: day("2027-08-20")})
	p.evening = p.date(&corev1.SchoolDate{Title: "Elternabend", FirstDay: day("2027-09-02"), Places: []*corev1.SchoolPlace{{SiteId: p.lernwil}}})
	p.date(&corev1.SchoolDate{Title: "Lager", FirstDay: day("2027-09-13"), Draft: true})
	p.forget()
	return p
}

func (p *plan) with(pool *pgxpool.Pool) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	calendar := settingsrpc.NewService(pool, p.clock, log, "").OnDaysOffChanged(func(ctx context.Context, tx pgx.Tx, now time.Time, by session.Principal, year string, before, after []settings.DayOff) error {
		return p.dates.DaysOffChanged(ctx, tx, now, by, year, before, after)
	})
	p.dates = dates.NewService(pool, p.clock, log, calendar, func() {})
	p.svc = yearparts.NewService(pool, p.clock, log, func() {}, map[yearparts.Part]yearparts.Content{yearparts.Dates: p.dates.EarlyPart()})
}

func (p *plan) text(sql string, args ...any) (v string) {
	p.t.Helper()
	if err := p.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		p.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (p *plan) exec(sql string, args ...any) {
	p.t.Helper()
	if _, err := p.pool.Exec(context.Background(), sql, args...); err != nil {
		p.t.Fatalf("%s: %v", sql, err)
	}
}

func (p *plan) as(address string) context.Context { return testfx.As(p.t, p.pool, address) }

func (p *plan) user(address string) string {
	return p.text(`SELECT user_id::text FROM users WHERE email = $1`, address)
}

func (p *plan) forget() { p.exec(`DELETE FROM notifications`) }

// told are the people who got a notice about the part, by address.
func (p *plan) told(kind string) string {
	p.t.Helper()
	return p.text(`SELECT coalesce(string_agg(u.email::text, ' ' ORDER BY u.email), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, dates.Category+kind)
}

func (p *plan) notices() string { return p.text(`SELECT count(*)::text FROM notifications`) }

func (p *plan) refused(what string, err error, code codes.Code, why string) {
	p.t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != why {
		p.t.Errorf("%s: %v, want %s %q", what, err, code, why)
	}
}

func key() string { return uuid.NewV7().String() }

func day(text string) *commonv1.LocalDate {
	d, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

// date saves a date of the next year as the school admin and returns its ID.
func (p *plan) date(d *corev1.SchoolDate) string {
	p.t.Helper()
	d.KindId = p.kind
	out, err := p.dates.SaveSchoolDate(p.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: p.next, Date: d})
	if err != nil {
		p.t.Fatalf("%s: %v", d.Title, err)
	}
	return out.GetId()
}

func (p *plan) read(address string) (*corev1.ListSchoolDatesResponse, error) {
	return p.dates.ListSchoolDates(p.as(address), &corev1.ListSchoolDatesRequest{YearId: p.next})
}

// titles are the dates of the next year somebody reads.
func (p *plan) titles(address string) string {
	p.t.Helper()
	list, err := p.read(address)
	if err != nil {
		return status.Convert(err).Message()
	}
	var out []string
	for _, d := range list.GetDates() {
		out = append(out, d.Title)
	}
	return strings.Join(out, " ")
}

// change moves, or with an empty day removes, a date.
func (p *plan) change(id, first string) {
	p.t.Helper()
	list, err := p.read(karin)
	if err != nil {
		p.t.Fatal(err)
	}
	d := list.Dates[slices.IndexFunc(list.Dates, func(d *corev1.SchoolDate) bool { return d.Id == id })]
	if first == "" {
		if _, err := p.dates.RemoveSchoolDate(p.as(karin), &corev1.RemoveSchoolDateRequest{IdempotencyKey: key(), Id: id, RowVersion: d.RowVersion}); err != nil {
			p.t.Fatal(err)
		}
		return
	}
	d.FirstDay, d.LastDay = day(first), day(first)
	p.date(d)
}

func (p *plan) kept() *corev1.KeptYearPart {
	p.t.Helper()
	out, err := p.svc.GetYearPart(p.as(karin), &corev1.GetYearPartRequest{YearId: p.next, Part: part})
	if err != nil || out.GetKept() == nil || out.GetMine() != nil {
		p.t.Fatal(out, err)
	}
	return out.Kept
}

func (p *plan) mine(address string) *corev1.MyYearPart {
	p.t.Helper()
	out, err := p.svc.GetYearPart(p.as(address), &corev1.GetYearPartRequest{YearId: p.next, Part: part})
	if err != nil {
		p.t.Fatal(address, err)
	}
	return out.GetMine()
}

func (p *plan) save(req *corev1.SaveYearPartRequest) (*corev1.SaveYearPartResponse, error) {
	req.IdempotencyKey, req.YearId, req.Part = key(), p.next, part
	return p.svc.SaveYearPart(p.as(karin), req)
}

// release gives the part as it is now to an audience.
func (p *plan) release(req *corev1.SaveYearPartRequest) *corev1.SaveYearPartResponse {
	p.t.Helper()
	req.RowVersion = p.kept().RowVersion
	out, err := p.save(req)
	if err != nil {
		p.t.Fatal(err)
	}
	return out
}

func (p *plan) send(message string, changes []*corev1.YearPartChange) (int32, error) {
	req := &corev1.SendYearPartNewsRequest{IdempotencyKey: key(), YearId: p.next, Part: part, Message: message}
	for _, c := range changes {
		title := c.GetDateAfter().GetTitle()
		if c.DateAfter == nil {
			title = "ohne " + c.GetDateBefore().GetTitle()
		}
		req.Lines = append(req.Lines, &corev1.YearPartLine{State: c.State, Text: title})
	}
	out, err := p.svc.SendYearPartNews(p.as(karin), req)
	return out.GetTold(), err
}

func (p *plan) confirm(address string, round int32) {
	p.t.Helper()
	if _, err := p.svc.ConfirmYearPart(p.as(address), &corev1.ConfirmYearPartRequest{IdempotencyKey: key(), YearId: p.next, Part: part, Round: round}); err != nil {
		p.t.Fatal(address, err)
	}
}

// open is who owes what, as the school admin reads it: "Lukas Meier" for all of it, "Petra Lang 1" for one changed date.
func (p *plan) open() string {
	p.t.Helper()
	var out []string
	for _, r := range p.kept().Readers {
		if r.Open {
			out = append(out, r.Name)
		} else if r.Changed > 0 {
			out = append(out, r.Name+" "+string(rune('0'+r.Changed)))
		}
	}
	return strings.Join(out, ", ")
}

// Step UJ-07.E38 (Go): who reads the dates of the next school year before its release, and when no longer. It is asked at every read.
//
// @UJ-07.E38
func TestWhoHasAPart(t *testing.T) {
	p := newPlan(t)
	for _, who := range []string{lukas, petra, elena, mirjam} {
		if got := p.titles(who); got != "year" {
			t.Errorf("before the release %s reads %q", who, got)
		}
	}
	if got := p.kept(); got.Released || got.RowVersion != 0 || got.Drafts != 1 || got.Finishable != 1 || len(got.Changes)+len(got.Readers) != 0 {
		t.Errorf("before the release: %v", got)
	}
	if p.mine(office) != nil {
		t.Error("the secretary prepares the year and owes nothing before the release")
	}

	// The whole team: each reads the dates of her places, nobody a draft, a family nothing.
	out := p.release(&corev1.SaveYearPartRequest{Audience: team})
	if out.Told != 4 || out.Finished != 0 || p.told(yearparts.KindOpen) != strings.Join([]string{office, elena, lukas, petra}, " ") {
		t.Errorf("released: %v, %s", out, p.told(yearparts.KindOpen))
	}
	for who, want := range map[string]string{lukas: "Startfest Elternabend", elena: "Startfest Elternabend", petra: "Startfest", mirjam: "year"} {
		if got := p.titles(who); got != want {
			t.Errorf("%s reads %q, want %q", who, got, want)
		}
	}
	// Lukas is a father too: in his view as a guardian, the year does not exist.
	both := session.WithPrincipal(context.Background(), session.Principal{UserID: p.user(lukas), SessionID: "s", Roles: authz.RoleTeacher | authz.RoleGuardian})
	_, err := p.dates.ListSchoolDates(both, &corev1.ListSchoolDatesRequest{YearId: p.next, View: corev1.Role_ROLE_GUARDIAN.Enum()})
	p.refused("as a guardian", err, codes.NotFound, "year")
	_, err = p.svc.GetYearPart(both, &corev1.GetYearPartRequest{YearId: p.next, Part: part, View: corev1.Role_ROLE_GUARDIAN.Enum()})
	p.refused("the part as a guardian", err, codes.NotFound, "year")
	if list, err := p.dates.ListSchoolDates(both, &corev1.ListSchoolDatesRequest{View: corev1.Role_ROLE_GUARDIAN.Enum()}); err != nil || len(list.Years) != 1 {
		t.Errorf("as a guardian he reads of the next year: %v %v", list.GetYears(), err)
	}

	// One site: Petra has it no more, Lukas, who is entered nowhere and has his children there, keeps it, and the secretary, who works nowhere, is only
	// reached with the whole team or by name. A level alone and both together go the same way.
	p.forget()
	if p.release(&corev1.SaveYearPartRequest{Audience: places, Places: []*corev1.SchoolPlace{{SiteId: p.lernwil}, {SiteId: p.lernwil}}}); p.told(yearparts.KindWithdrawn) != office+" "+petra || p.notices() != "2" {
		t.Errorf("one site: %s", p.told(yearparts.KindWithdrawn))
	}
	if p.titles(petra) != "year" || p.titles(lukas) == "year" || len(p.kept().Places) != 1 {
		t.Error("one site: who reads it")
	}
	// She moves to Lernwil: she has it at once, without anybody releasing it again.
	p.exec(`UPDATE staff_places SET site_id = $1::uuid WHERE user_id = $2::uuid`, p.lernwil, p.user(petra))
	if got := p.titles(petra); got != "Startfest Elternabend" {
		t.Errorf("at the new site she reads %q", got)
	}
	// Two persons, one of them entered on a date elsewhere; whoever leaves the school has it no more.
	p.exec(`UPDATE staff_places SET site_id = $1::uuid WHERE user_id = $2::uuid`, p.spielhausen, p.user(petra))
	if _, err := p.dates.ChangeDateTeam(p.as(office), &corev1.ChangeDateTeamRequest{IdempotencyKey: key(), DateId: p.evening, AddUserIds: []string{p.user(petra)}}); err != nil {
		t.Fatal(err)
	}
	p.forget()
	p.release(&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{p.user(petra), p.user(lukas), p.user(petra)}})
	if p.told(yearparts.KindOpen) != petra || p.told(yearparts.KindWithdrawn) != elena || p.told(".entered") != petra || p.titles(petra) != "Startfest Elternabend" || p.titles(elena) != "year" {
		t.Errorf("two persons: open %s, withdrawn %s, entered %s", p.told(yearparts.KindOpen), p.told(yearparts.KindWithdrawn), p.told(".entered"))
	}
	p.exec(`UPDATE users SET roles = $2 WHERE email = $1`, lukas, int32(authz.RoleGuardian))
	if got := p.titles(lukas); got != "year" || p.open() != "Petra Lang" {
		t.Errorf("without a role of the staff he reads %q; open are %s", got, p.open())
	}
	// The form opens without him and is saved; an open one that still names him is saved without him too.
	hers, his := p.user(petra), p.user(lukas)
	if got := p.kept().UserIds; len(got) != 1 || got[0] != hers {
		t.Errorf("who is chosen after he left: %v", got)
	}
	p.forget()
	p.release(&corev1.SaveYearPartRequest{Audience: persons, UserIds: p.kept().UserIds, Deadline: day("2027-02-01")})
	p.release(&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{hers, his}, Deadline: day("2027-02-02")})
	if p.told(yearparts.KindDeadline) != petra+" "+petra || p.text(`SELECT string_agg(user_id::text, ' ') FROM year_part_people`) != hers {
		t.Errorf("saved after he left: told %s", p.told(yearparts.KindDeadline))
	}
	_, err = p.save(&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{his}, RowVersion: p.kept().RowVersion})
	p.refused("nobody is left of the chosen", err, codes.Aborted, "stale")

	// Taken back, it is gone for everybody; released with the year, everybody reads it and the part changes no more.
	p.forget()
	if out, err := p.svc.WithdrawYearPart(p.as(karin), &corev1.WithdrawYearPartRequest{IdempotencyKey: key(), YearId: p.next, Part: part, RowVersion: p.kept().RowVersion}); err != nil || out.Told != 1 || p.told(yearparts.KindWithdrawn) != petra || p.titles(petra) != "year" {
		t.Errorf("taken back: %v %v", out, err)
	}
	if got := p.text(`SELECT string_agg(coalesce(before_value, '') || '>' || coalesce(after_value, ''), ' ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'YEAR_PART_CHANGED'`); !strings.HasPrefix(got, ">2027/28|TEAM|0| 2027/28|TEAM|0|>2027/28|PLACES|1|") || !strings.HasSuffix(got, "2027/28|PERSONS|1|02.02.2027>") {
		t.Errorf("the trail: %s", got)
	}
	p.release(&corev1.SaveYearPartRequest{Audience: team})
	version := p.kept().RowVersion
	p.exec(`UPDATE academic_years SET released_at = '2027-01-11' WHERE academic_year_id = $1::uuid`, p.next)
	_, err = p.save(&corev1.SaveYearPartRequest{Audience: team, RowVersion: version})
	p.refused("a released year", err, codes.FailedPrecondition, "year_released")
	_, err = p.send("", nil)
	p.refused("news of a released year", err, codes.FailedPrecondition, "year_released")
	if got := p.kept(); !got.Released || len(got.Changes)+len(got.Readers) != 0 {
		t.Errorf("after the release of the year: %v", got)
	}
}

// A year in preparation that is removed takes its released part from everybody: they are told in the same transaction, and nobody when the year stays or no
// part was released.
func TestRemovedYear(t *testing.T) {
	p := newPlan(t)
	p.exec(`DELETE FROM school_dates WHERE academic_year_id = $1::uuid`, p.next)
	years := yearrpc.NewService(p.pool, p.clock, slog.New(slog.NewTextHandler(io.Discard, nil))).KeptBy(dates.HasDates).BeforeRemoval(p.svc.YearLeaves, func() {})
	remove := func(state string) error {
		_, err := years.RemoveSchoolYear(p.as(karin), &corev1.RemoveSchoolYearRequest{IdempotencyKey: key(), YearId: p.next, State: state})
		return err
	}
	seen := func() string {
		t.Helper()
		out, err := years.PreviewYearRemoval(p.as(karin), &corev1.PreviewYearRemovalRequest{YearId: p.next})
		if err != nil {
			t.Fatal(err)
		}
		return out.GetState()
	}
	events := func() string {
		return p.text(`SELECT count(*)::text FROM domain_events WHERE type = $1 AND scopes = ARRAY['user:' || $2]`, yearparts.EventType, p.user(petra))
	}
	unseen := seen()
	p.release(&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{p.user(petra), p.user(lukas)}})
	if out, err := years.PreviewYearRemoval(p.as(karin), &corev1.PreviewYearRemovalRequest{YearId: p.next}); err != nil || !out.TeamHasParts {
		t.Errorf("the question does not say that the team has the dates: %v %v", out, err)
	}
	p.refused("the team got the dates after she read the question", remove(unseen), codes.Aborted, "stale")
	p.forget()
	before := events()
	p.refused("a year that is another one than she saw", remove("old"), codes.Aborted, "stale")
	if p.notices() != "0" || events() != before {
		t.Errorf("the year stays: %s notices", p.notices())
	}
	if err := remove(seen()); err != nil {
		t.Fatal(err)
	}
	if got := p.told(yearparts.KindWithdrawn); got != lukas+" "+petra || p.notices() != "2" || events() == before || p.text(`SELECT count(*)::text FROM year_parts`) != "0" {
		t.Errorf("told %q, %s notices, events %s after %s", got, p.notices(), events(), before)
	}
	p.forget()
	p.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', NULL)`)
	p.next = p.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2027/28'`)
	if err := remove(seen()); err != nil || p.notices() != "0" {
		t.Errorf("a year without a part: %v, %s notices", err, p.notices())
	}
}

// The dates are taken back and their year is removed at the same moment: whoever had them is told once.
func TestRemovedWhileTakenBack(t *testing.T) {
	p := newPlan(t)
	ctx := context.Background()
	p.exec(`DELETE FROM school_dates WHERE academic_year_id = $1::uuid`, p.next)
	years := yearrpc.NewService(p.pool, p.clock, slog.New(slog.NewTextHandler(io.Discard, nil))).KeptBy(dates.HasDates).BeforeRemoval(p.svc.YearLeaves, func() {})
	p.release(&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{p.user(petra)}})
	seen, err := years.PreviewYearRemoval(p.as(karin), &corev1.PreviewYearRemovalRequest{YearId: p.next})
	if err != nil {
		t.Fatal(err)
	}
	version, admin := p.kept().RowVersion, p.as(karin)
	p.forget()
	// Both wait for the same row, so that they run right after each other.
	hold, err := p.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM school_settings FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	var both sync.WaitGroup
	both.Go(func() {
		_, _ = p.svc.WithdrawYearPart(admin, &corev1.WithdrawYearPartRequest{IdempotencyKey: key(), YearId: p.next, Part: part, RowVersion: version})
	})
	both.Go(func() {
		_, _ = years.RemoveSchoolYear(admin, &corev1.RemoveSchoolYearRequest{IdempotencyKey: key(), YearId: p.next, State: seen.State})
	})
	testfx.Eventually(t, "both wait", func() bool {
		return p.text(`SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == "2"
	})
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	both.Wait()
	if got := p.told(yearparts.KindWithdrawn); got != petra || p.notices() != "1" {
		t.Errorf("told %q, %s notices", got, p.notices())
	}
}

// The drafts can be finished with the release (UJ-07.S37): the ones after the first release are changes like others, and no family hears of any.
func TestDrafts(t *testing.T) {
	p := newPlan(t)
	out := p.release(&corev1.SaveYearPartRequest{Audience: team, FinishDrafts: true})
	if out.Finished != 1 || out.Told != 4 || p.notices() != "4" || p.titles(lukas) != "Startfest Elternabend Lager" || len(p.kept().Changes) != 0 {
		t.Fatalf("finished: %v, %s notices, %s", out, p.notices(), p.titles(lukas))
	}
	id := p.date(&corev1.SchoolDate{Title: "Adventsfeier", FirstDay: day("2027-12-10"), Draft: true})
	if got := p.kept(); got.Drafts != 1 || len(got.Changes) != 0 || strings.Contains(p.titles(lukas), "Advents") {
		t.Errorf("a draft is no change: %v", got)
	}
	p.forget()
	if out := p.release(&corev1.SaveYearPartRequest{Audience: team, FinishDrafts: true}); out.Finished != 1 || p.notices() != "0" {
		t.Errorf("finished later: %v", out)
	}
	if c := p.kept().Changes; len(c) != 1 || c[0].EntryId != id || c[0].DateBefore != nil || !strings.Contains(p.titles(lukas), "Advents") {
		t.Errorf("a finished draft is a change: %v", c)
	}
}

// Steps UJ-07.S38 and S39: what changed is collected as old and new, one notice tells it, and only that is to be confirmed again.
func TestChanges(t *testing.T) {
	p := newPlan(t)
	p.release(&corev1.SaveYearPartRequest{Audience: team})
	if got := p.open(); got != "Andrea Brunner, Petra Lang, Lukas Meier, Elena Rossi" {
		t.Errorf("open at the start: %s", got)
	}
	for _, who := range []string{lukas, petra, office} {
		if m := p.mine(who); !m.Open || m.Round != 1 {
			t.Errorf("%s: %v", who, m)
		}
		p.confirm(who, 1)
	}
	if p.mine(lukas).Open || p.open() != "Elena Rossi" || p.kept() == nil {
		t.Errorf("confirmed: %s", p.open())
	}

	// A move and back again is no change; two moves are one; nobody hears of any before it is sent, and everybody sees the new day at once.
	p.forget()
	p.change(p.party, "2027-08-27")
	p.change(p.party, "2027-08-20")
	if c := p.kept().Changes; len(c) != 0 {
		t.Errorf("back again: %v", c)
	}
	_, err := p.send("", nil)
	p.refused("nothing changed", err, codes.FailedPrecondition, "nothing_changed")
	p.change(p.party, "2027-08-27")
	p.change(p.party, "2027-08-28")
	gone := p.date(&corev1.SchoolDate{Title: "Sporttag", FirstDay: day("2027-09-20")})
	p.change(gone, "")
	fresh := p.date(&corev1.SchoolDate{Title: "Herbstmarkt", FirstDay: day("2027-10-01"), Places: []*corev1.SchoolPlace{{SiteId: p.spielhausen}}})
	p.change(p.evening, "")
	c := p.kept().Changes
	if len(c) != 3 || c[0].EntryId != p.party || c[0].DateBefore.FirstDay.Day != 20 || c[0].DateAfter.FirstDay.Day != 28 || c[1].EntryId != fresh || c[1].DateBefore != nil || c[2].DateAfter != nil || c[2].DateBefore.Title != "Elternabend" {
		t.Fatalf("collected: %v", c)
	}
	if p.notices() != "0" || p.titles(lukas) != "Startfest Herbstmarkt" || len(p.mine(lukas).ChangedIds) != 0 {
		t.Errorf("before it is sent: %s notices, %s", p.notices(), p.titles(lukas))
	}

	// Somebody changes a date while the school admin writes: she sends nothing she has not seen.
	p.change(p.party, "2027-08-29")
	_, err = p.send("", c)
	p.refused("changed meanwhile", err, codes.Aborted, "stale")
	_, err = p.send("", p.kept().Changes[:2])
	p.refused("one left out", err, codes.Aborted, "stale")
	told, err := p.send("Bitte beachtet das neue Datum.", p.kept().Changes)
	if err != nil || told != 4 || p.notices() != "4" {
		t.Fatalf("sent: %d %v", told, err)
	}
	// Everybody here has a new or moved date to confirm.
	if got := p.told(yearparts.KindNews) + "; " + p.told(yearparts.KindTold); got != strings.Join([]string{office, elena, lukas, petra}, " ")+"; " {
		t.Errorf("asked to confirm; told alone: %s", got)
	}
	// Each reads the lines about the dates she sees or saw.
	for who, want := range map[string]string{lukas: "Startfest\nHerbstmarkt\nohne Elternabend", petra: "Startfest\nHerbstmarkt", elena: "Startfest\nohne Elternabend"} {
		if got := p.lines(who); got != want {
			t.Errorf("%s hears %q, want %q", who, got, want)
		}
	}
	if len(p.kept().Changes) != 0 || p.open() != "Andrea Brunner 2, Petra Lang 2, Lukas Meier 2, Elena Rossi" {
		t.Errorf("after it: %s", p.open())
	}
	if m := p.mine(petra); m.Open || m.Round != 2 || len(m.ChangedIds) != 2 {
		t.Errorf("Petra: %v", m)
	}
	p.confirm(lukas, 2)
	p.confirm(petra, 1) // an old page: it knew nothing of the news
	p.confirm(office, 99)
	if got := p.open(); got != "Petra Lang 2, Elena Rossi" {
		t.Errorf("confirmed again: %s", got)
	}

	// Of a date that goes there is nothing to confirm: the notice says so to whoever reads only that, and to a second school admin always.
	p.exec(`UPDATE users SET roles = roles | $2 WHERE email = $1`, office, int32(authz.RoleSchoolAdmin))
	p.change(fresh, "") // in Spielhausen: Elena does not read it
	p.change(p.party, "2027-08-30")
	p.forget()
	if _, err := p.send("", p.kept().Changes); err != nil || p.told(yearparts.KindTold) != office || p.told(yearparts.KindNews) != strings.Join([]string{elena, lukas, petra}, " ") {
		t.Errorf("one goes, one moves: %v; asked %s, told %s", err, p.told(yearparts.KindNews), p.told(yearparts.KindTold))
	}
	p.change(p.party, "")
	p.forget()
	if _, err := p.send("", p.kept().Changes); err != nil || p.told(yearparts.KindNews) != "" || p.told(yearparts.KindTold) != strings.Join([]string{office, elena, lukas, petra}, " ") {
		t.Errorf("only one that goes: %v; asked %s, told %s", err, p.told(yearparts.KindNews), p.told(yearparts.KindTold))
	}
}

func (p *plan) lines(address string) string {
	p.t.Helper()
	var payload []byte
	if err := p.pool.QueryRow(context.Background(), `SELECT payload FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1 AND n.kind IN ('dates.part_news', 'dates.part_told')`, address).Scan(&payload); err != nil {
		p.t.Fatal(err)
	}
	return paramsOf(p.t, payload)
}

// The reminder comes once, on the morning after the deadline, to whoever has not confirmed; another deadline moves it.
func TestReminder(t *testing.T) {
	p := newPlan(t)
	runner := jobs.NewRunner(p.pool, p.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	runner.Register(yearparts.JobRemind, p.svc.Remind)
	at := func(day, hour int) string {
		p.t.Helper()
		p.clock.Set(time.Date(2027, 1, day, hour, 0, 0, 0, clock.Zurich))
		if _, err := runner.RunDue(context.Background()); err != nil {
			t.Fatal(err)
		}
		return p.told(yearparts.KindReminder)
	}
	p.release(&corev1.SaveYearPartRequest{Audience: team, Deadline: day("2027-01-15")})
	p.confirm(lukas, 1)
	p.forget()
	p.release(&corev1.SaveYearPartRequest{Audience: team, Deadline: day("2027-01-20")})
	if got := p.told(yearparts.KindDeadline); got != strings.Join([]string{office, elena, petra}, " ") || p.mine(petra).Deadline.Day != 20 {
		t.Errorf("of the new deadline hear %s", got)
	}
	if got := at(16, 8); got != "" {
		t.Errorf("after the old deadline: %s", got)
	}
	if got := at(21, 6); got != "" {
		t.Errorf("before the morning: %s", got)
	}
	if got := at(21, 7); got != strings.Join([]string{office, elena, petra}, " ") {
		t.Errorf("reminded: %s", got)
	}
	if got := at(25, 8); got != strings.Join([]string{office, elena, petra}, " ") {
		t.Errorf("a second time: %s", got)
	}
	// The deadline is over: it stays as it is with another audience.
	p.release(&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{p.user(petra)}, Deadline: day("2027-01-20")})
	for _, bad := range []string{"", "x|DATES|2027-01-20", p.next + "|CLASSES|2027-01-20"} {
		if err := p.svc.Remind(context.Background(), jobs.Job{Payload: []byte(bad)}); err == nil {
			t.Errorf("%q names no part", bad)
		}
	}
	if _, err := p.svc.WithdrawYearPart(p.as(karin), &corev1.WithdrawYearPartRequest{IdempotencyKey: key(), YearId: p.next, Part: part, RowVersion: p.kept().RowVersion}); err != nil {
		t.Fatal(err)
	}
	if err := p.svc.Remind(context.Background(), jobs.Job{Payload: []byte(p.next + "|DATES|2027-01-20")}); err != nil {
		t.Errorf("a part that was taken back: %v", err)
	}
}

// Step UJ-07.S40: what somebody writes back is read by the school admin and by herself alone.
func TestFeedback(t *testing.T) {
	p := newPlan(t)
	p.release(&corev1.SaveYearPartRequest{Audience: team})
	p.forget()
	write := func(who, entry, text string) error {
		_, err := p.svc.AddYearPartFeedback(p.as(who), &corev1.AddYearPartFeedbackRequest{IdempotencyKey: key(), YearId: p.next, Part: part, EntryId: entry, Text: text})
		return err
	}
	if err := write(petra, p.party, "Da bin ich an einer Weiterbildung."); err != nil || p.told(yearparts.KindFeedback) != karin || p.notices() != "1" {
		t.Fatalf("%v, told %s", err, p.told(yearparts.KindFeedback))
	}
	if err := write(petra, "", "Sonst passt alles."); err != nil {
		t.Fatal(err)
	}
	p.refused("a date she does not see", write(petra, p.evening, "x"), codes.NotFound, "entry")
	p.refused("no date", write(petra, key(), "x"), codes.NotFound, "entry")
	p.refused("no text", write(petra, "", " "), codes.InvalidArgument, "text")
	p.refused("a guardian", write(mirjam, "", "x"), codes.NotFound, "year")
	p.refused("the school admin", write(karin, "", "x"), codes.NotFound, "year")
	got := p.kept().Feedback
	if len(got) != 2 || got[1].About != "Startfest, 20.08.2027" || got[1].EntryId != p.party || got[1].Name != "Petra Lang" || got[0].Text != "Sonst passt alles." {
		t.Fatalf("the school admin reads %v", got)
	}
	if len(p.mine(petra).Feedback) != 2 || len(p.mine(lukas).Feedback) != 0 || len(p.mine(office).Feedback) != 0 {
		t.Error("others read it")
	}
	settle := func(id string) error {
		_, err := p.svc.SettleYearPartFeedback(p.as(karin), &corev1.SettleYearPartFeedbackRequest{IdempotencyKey: key(), Id: id, Settled: true})
		return err
	}
	if err := settle(got[0].Id); err != nil || !p.mine(petra).Feedback[0].Settled || p.kept().Feedback[0].Settled {
		t.Errorf("settled: %v", err)
	}
	p.refused("none", settle(key()), codes.NotFound, "feedback")
	p.refused("no ID", settle("x"), codes.NotFound, "feedback")
	// Nothing of it is kept in the answer of the command or in the event.
	if n := p.text(`SELECT count(*)::text FROM processed_commands WHERE encode(response, 'escape') LIKE '%Weiterbildung%'`); n != "0" {
		t.Error("the stored answer has the text")
	}
}

func TestRefusals(t *testing.T) {
	p := newPlan(t)
	for _, c := range []struct {
		req  *corev1.SaveYearPartRequest
		code codes.Code
		why  string
	}{
		{&corev1.SaveYearPartRequest{}, codes.InvalidArgument, "audience"},
		{&corev1.SaveYearPartRequest{Audience: places}, codes.InvalidArgument, "audience"},
		{&corev1.SaveYearPartRequest{Audience: places, Places: []*corev1.SchoolPlace{{}}}, codes.InvalidArgument, "audience"},
		{&corev1.SaveYearPartRequest{Audience: places, Places: []*corev1.SchoolPlace{{SiteId: key()}}}, codes.Aborted, "stale"},
		{&corev1.SaveYearPartRequest{Audience: persons}, codes.InvalidArgument, "audience"},
		{&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{"x"}}, codes.InvalidArgument, "audience"},
		{&corev1.SaveYearPartRequest{Audience: persons, UserIds: []string{p.user(mirjam)}}, codes.Aborted, "stale"},
		{&corev1.SaveYearPartRequest{Audience: team, Deadline: day("2027-01-10")}, codes.InvalidArgument, "deadline"},
		{&corev1.SaveYearPartRequest{Audience: team, RowVersion: 1}, codes.Aborted, "stale"},
	} {
		_, err := p.save(c.req)
		p.refused(c.why, err, c.code, c.why)
	}
	admin := p.as(karin)
	for _, c := range []struct {
		year string
		part corev1.YearPart
		code codes.Code
		why  string
	}{{"x", part, codes.InvalidArgument, "year_id"}, {key(), part, codes.NotFound, "year"}, {p.next, corev1.YearPart_YEAR_PART_CLASSES, codes.InvalidArgument, "part"}, {p.next, 0, codes.InvalidArgument, "part"}} {
		_, err := p.svc.GetYearPart(admin, &corev1.GetYearPartRequest{YearId: c.year, Part: c.part})
		p.refused("reading", err, c.code, c.why)
		_, err = p.svc.SaveYearPart(admin, &corev1.SaveYearPartRequest{IdempotencyKey: key(), YearId: c.year, Part: c.part, Audience: team})
		p.refused("saving", err, c.code, c.why)
		_, err = p.svc.WithdrawYearPart(admin, &corev1.WithdrawYearPartRequest{IdempotencyKey: key(), YearId: c.year, Part: c.part})
		p.refused("taking back", err, c.code, c.why)
		_, err = p.svc.SendYearPartNews(admin, &corev1.SendYearPartNewsRequest{IdempotencyKey: key(), YearId: c.year, Part: c.part})
		p.refused("sending", err, c.code, c.why)
		_, err = p.svc.ConfirmYearPart(p.as(lukas), &corev1.ConfirmYearPartRequest{IdempotencyKey: key(), YearId: c.year, Part: c.part})
		p.refused("confirming", err, c.code, c.why)
		_, err = p.svc.AddYearPartFeedback(p.as(lukas), &corev1.AddYearPartFeedbackRequest{IdempotencyKey: key(), YearId: c.year, Part: c.part, Text: "x"})
		p.refused("writing", err, c.code, c.why)
	}
	_, err := p.svc.WithdrawYearPart(admin, &corev1.WithdrawYearPartRequest{IdempotencyKey: key(), YearId: p.next, Part: part})
	p.refused("nothing to take back", err, codes.Aborted, "stale")
	_, err = p.send("", nil)
	p.refused("nobody has it", err, codes.Aborted, "stale")
	_, err = p.svc.SendYearPartNews(admin, &corev1.SendYearPartNewsRequest{IdempotencyKey: key(), YearId: p.next, Part: part, Lines: []*corev1.YearPartLine{{State: "x"}}})
	p.refused("an empty line", err, codes.InvalidArgument, "lines")
	_, err = p.svc.SendYearPartNews(admin, &corev1.SendYearPartNewsRequest{IdempotencyKey: key(), YearId: p.next, Part: part, Message: strings.Repeat("a", yearparts.MaxMessage+1)})
	p.refused("a long word", err, codes.InvalidArgument, "message")
	nobody := context.Background()
	_, err = p.svc.GetYearPart(nobody, &corev1.GetYearPartRequest{})
	p.refused("nobody signed in", err, codes.Unauthenticated, "no session")
	_, err = p.svc.ConfirmYearPart(nobody, &corev1.ConfirmYearPartRequest{Part: part})
	p.refused("nobody signed in", err, codes.Unauthenticated, "no session")
}

// A database that goes away in the middle of a call leaves nothing half stored.
func TestEveryStatement(t *testing.T) {
	p := newPlan(t)
	p.release(&corev1.SaveYearPartRequest{Audience: team})
	p.confirm(lukas, 1)
	p.change(p.party, "2027-08-27")
	lines := []*corev1.YearPartLine{{State: p.kept().Changes[0].State, Text: "Startfest"}}
	admin, teacher, petraID := p.as(karin), p.as(petra), p.user(petra)
	version := p.kept().RowVersion
	second, cut := testfx.Faulty(t, p.pool)
	p.with(second)
	const state = `SELECT concat((SELECT string_agg(audience || round || row_version || reminded || coalesce(deadline::text, ''), ',') FROM year_parts), (SELECT count(*) FROM year_part_people), (SELECT count(*) FROM year_part_places),
		(SELECT string_agg(round::text || length(state), ',' ORDER BY entry_id) FROM year_part_told), (SELECT count(*) FROM year_part_confirmations), (SELECT count(*) FROM year_part_feedback), (SELECT count(*) FROM school_dates WHERE draft),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM processed_commands), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM background_jobs))`
	for _, c := range []struct {
		what string
		do   func(key string) error
	}{
		{"reading as the school admin", func(string) error {
			_, err := p.svc.GetYearPart(admin, &corev1.GetYearPartRequest{YearId: p.next, Part: part})
			return err
		}},
		{"reading as a teacher", func(string) error {
			_, err := p.svc.GetYearPart(teacher, &corev1.GetYearPartRequest{YearId: p.next, Part: part})
			return err
		}},
		{"what somebody writes back", func(key string) error {
			_, err := p.svc.AddYearPartFeedback(teacher, &corev1.AddYearPartFeedbackRequest{IdempotencyKey: key, YearId: p.next, Part: part, EntryId: p.party, Text: "x"})
			return err
		}},
		{"the news", func(key string) error {
			_, err := p.svc.SendYearPartNews(admin, &corev1.SendYearPartNewsRequest{IdempotencyKey: key, YearId: p.next, Part: part, Lines: lines})
			return err
		}},
		{"another audience", func(key string) error {
			_, err := p.svc.SaveYearPart(admin, &corev1.SaveYearPartRequest{IdempotencyKey: key, YearId: p.next, Part: part, RowVersion: version, Audience: persons, UserIds: []string{petraID}, Deadline: day("2027-01-15"), FinishDrafts: true})
			return err
		}},
		{"the reminder", func(string) error {
			// A job answers with a plain error, a call with a code.
			if err := p.svc.Remind(context.Background(), jobs.Job{Payload: []byte(p.next + "|DATES|2027-01-15")}); err != nil {
				return status.Error(codes.Internal, err.Error())
			}
			return nil
		}},
		{"a confirmation", func(key string) error {
			_, err := p.svc.ConfirmYearPart(teacher, &corev1.ConfirmYearPartRequest{IdempotencyKey: key, YearId: p.next, Part: part, Round: 1})
			return err
		}},
		{"taken back", func(key string) error {
			_, err := p.svc.WithdrawYearPart(admin, &corev1.WithdrawYearPartRequest{IdempotencyKey: key, YearId: p.next, Part: part, RowVersion: version + 1})
			return err
		}},
	} {
		once := key()
		cut.EveryStatement(t, p.pool, c.what, state, func() error { return c.do(once) })
	}
}

func paramsOf(t *testing.T, payload []byte) string {
	t.Helper()
	params, err := notify.ParseParams(payload)
	if err != nil {
		t.Fatal(err)
	}
	return params.After
}
