package onsite_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The announced visits (slice 7B.8, REQ-CUST-GOV-056): Petra Lang is planned at Lernwil with the level Primarschule, Ruth Ammann for the whole of
// Spielhausen, every day.

type visits struct {
	*site
	svc    *onsite.Visits
	runner *jobs.Runner
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newVisits(t *testing.T) *visits {
	s := newSite(t)
	v := &visits{site: s, svc: onsite.NewVisits(s.pool, s.clock, quiet(), nil), runner: jobs.NewRunner(s.pool, s.clock, quiet())}
	v.runner.Register(onsite.JobVisitRemind, v.svc.Remind)
	week := "1 am, 2 am, 3 am, 4 am, 5 am"
	for who, at := range map[string][2]string{"Petra Lang": {s.lernwil, s.primary}, "Ruth Ammann": {s.spielhausen, ""}} {
		if _, err := s.svc.SaveStaffPlan(s.as("Andrea Brunner"), &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: s.user(who), From: on(1, 11), Slots: slots(at[0], at[1], week)}); err != nil {
			t.Fatal(err)
		}
	}
	s.exec(`DELETE FROM notifications`)
	return v
}

func (v *visits) sara(m, d int) *corev1.Visit {
	return &corev1.Visit{Day: on(m, d), SiteId: v.lernwil, LevelId: v.primary, Parts: []corev1.DayPart{am, mid}, FirstName: " Sara ", LastName: "Wenger", KindId: v.text(`SELECT kind_id::text FROM visit_kinds WHERE name = 'Schnuppern'`), Eats: true}
}

func (v *visits) save(ctx context.Context, x *corev1.Visit) (*corev1.SaveVisitResponse, error) {
	return v.svc.SaveVisit(ctx, &corev1.SaveVisitRequest{IdempotencyKey: key(), Visit: x})
}

func (v *visits) at(m time.Month, d, h, min int) {
	v.t.Helper()
	v.clock.Set(time.Date(2027, m, d, h, min, 0, 0, clock.Zurich))
	if _, err := v.runner.RunDue(context.Background()); err != nil {
		v.t.Fatal(err)
	}
}

// told is what was told since the last call: "Petra Lang: Morgen Besuch, …", by name.
func (v *visits) told() string {
	v.t.Helper()
	rows, err := v.pool.Query(context.Background(), `SELECT u.first_name || ' ' || u.last_name, u.user_id::text FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'core.visit' ORDER BY 1, n.notification_id`)
	if err != nil {
		v.t.Fatal(err)
	}
	var name, id string
	var people [][2]string
	for rows.Next() {
		if err := rows.Scan(&name, &id); err != nil {
			v.t.Fatal(err)
		}
		people = append(people, [2]string{name, id})
	}
	rows.Close()
	var out []string
	seen := map[string]bool{}
	for _, p := range people {
		if seen[p[1]] {
			continue
		}
		seen[p[1]] = true
		list, _, err := notify.NewReader(notify.NewRegistry()).List(context.Background(), v.pool, authz.Subject{UserID: p[1], Roles: authz.RoleTeacher}, v.clock.Now().In(clock.Zurich), i18n.DeCH, 0)
		if err != nil {
			v.t.Fatal(err)
		}
		for _, e := range list {
			out = append(out, p[0]+": "+e.Text.What)
		}
	}
	return strings.Join(out, "\n")
}

func (v *visits) heard() string { s := v.told(); v.exec(`DELETE FROM notifications`); return s }

// @UJ-09.E85
func TestVisits(t *testing.T) {
	v := newVisits(t)
	lukas := v.as("Lukas Meier")
	got, err := v.save(lukas, v.sara(1, 14))
	if err != nil || got.Version != 1 {
		t.Fatal(got, err)
	}
	const sara = "Morgen Besuch, Primarschule Lernwil: Sara W., Vormittag und Mittag"
	v.at(time.January, 13, 14, 59)
	if s := v.heard(); s != "" {
		t.Errorf("too early: %s", s)
	}
	v.at(time.January, 13, 15, 0)
	if s := v.told(); s != "Lukas Meier: "+sara+"\nPetra Lang: "+sara {
		t.Errorf("the reminder:\n%s", s)
	}
	v.at(time.January, 13, 15, 30)
	if s := v.heard(); strings.Count(s, "\n") != 1 {
		t.Errorf("reminded again:\n%s", s)
	}

	// Another level and site after the reminder: whoever was told hears of the change, the new team its own reminder at once.
	x := v.sara(1, 14)
	x.Id, x.Version, x.SiteId, x.LevelId = got.Id, 1, v.spielhausen, ""
	if got, err = v.save(v.as("Petra Lang"), x); err != nil || got.Version != 2 {
		t.Fatal(got, err)
	}
	if s := v.heard(); s != "Lukas Meier: Besuch geändert: Sara W., 14.01.2027, Vormittag und Mittag, Spielhausen (vorher 14.01.2027, Vormittag und Mittag, Primarschule Lernwil)\n"+
		"Ruth Ammann: Morgen Besuch, Spielhausen: Sara W., Vormittag und Mittag" {
		t.Errorf("moved to the other site:\n%s", s)
	}
	_, err = v.save(lukas, x)
	want(t, err, codes.Aborted, "stale")
	// To another day: told at once, and reminded again on the day before it.
	x.Version, x.Day = 2, on(1, 20)
	if got, err = v.save(lukas, x); err != nil {
		t.Fatal(err)
	}
	if s := v.heard(); strings.Count(s, "Besuch geändert: Sara W., 20.01.2027") != 2 {
		t.Errorf("moved to another day:\n%s", s)
	}
	// Nobody hears of what her notice would not show.
	x.Version, x.Eats = 3, false
	if got, err = v.save(lukas, x); err != nil {
		t.Fatal(err)
	}
	if s := v.heard(); s != "" {
		t.Errorf("a change the notice does not show: %s", s)
	}
	v.at(time.January, 19, 15, 0)
	if s := v.heard(); s != "Lukas Meier: Morgen Besuch, Spielhausen: Sara W., Vormittag und Mittag\nRuth Ammann: Morgen Besuch, Spielhausen: Sara W., Vormittag und Mittag" {
		t.Errorf("reminded of the new day:\n%s", s)
	}
	// Moved once more and cancelled before the reminder: whoever has heard of the visit hears that too.
	x.Version, x.Day = 4, on(1, 27)
	if got, err = v.save(lukas, x); err != nil {
		t.Fatal(err)
	}
	v.heard()
	if _, err := v.svc.CancelVisit(v.as("Ruth Ammann"), &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: got.Id, ExpectedVersion: 5}); err != nil {
		t.Fatal(err)
	}
	if s := v.heard(); !strings.Contains(s, "Lukas Meier: Besuch abgesagt: Sara W., 27.01.2027") || !strings.Contains(s, "Petra Lang: Besuch abgesagt") || strings.Contains(s, "Ruth") {
		t.Errorf("cancelled before the reminder of its new day:\n%s", s)
	}
	_, err = v.svc.CancelVisit(lukas, &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: got.Id, ExpectedVersion: 6})
	want(t, err, codes.NotFound, "visit")

	// A visit on Monday, entered on the Friday before at four, is told at once with its day; one in the holidays is saved and reminded before them.
	v.at(time.January, 22, 16, 0)
	if got, err = v.save(v.as("Petra Lang"), v.sara(1, 25)); err != nil {
		t.Fatal(err)
	}
	if s := v.told(); s != "Petra Lang: Am Montag, 25.01.2027: Besuch, Primarschule Lernwil: Sara W., Vormittag und Mittag" {
		t.Errorf("on Friday for Monday:\n%s", s)
	}
	if _, err := v.svc.CancelVisit(lukas, &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: got.Id, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if s := v.heard(); !strings.Contains(s, "Petra Lang: Besuch abgesagt: Sara W., 25.01.2027, Vormittag und Mittag, Primarschule Lernwil") {
		t.Errorf("cancelled:\n%s", s)
	}
	if list, err := v.svc.ListVisits(lukas, &corev1.ListVisitsRequest{Day: on(2, 23)}); err != nil || !list.NoSchool || len(list.Visits) != 0 {
		t.Errorf("a day in the holidays: %v, %v", list, err)
	}
	holiday := v.sara(2, 23)
	holiday.LevelId = ""
	if _, err := v.save(lukas, holiday); err != nil {
		t.Fatal(err)
	}
	v.at(time.February, 19, 15, 0) // Friday, the last school day before
	if s := v.heard(); !strings.Contains(s, "Lukas Meier: Am Dienstag, 23.02.2027: Besuch, Lernwil: Sara W., Vormittag und Mittag Für diesen Tag ist dort niemand eingeteilt.") ||
		!strings.Contains(s, "Karin Tobler: Am Dienstag") || !strings.Contains(s, "Andrea Brunner: Am Dienstag") || strings.Contains(s, "Petra Lang") {
		t.Errorf("in the holidays the office hears:\n%s", s)
	}
	// One of today is told to nobody.
	today := v.sara(2, 19)
	today.KindId, today.Remark = "", "Handwerker"
	if _, err := v.save(lukas, today); err != nil {
		t.Fatal(err)
	}
	if s := v.heard(); s != "" {
		t.Errorf("a visit of today: %s", s)
	}

	for want_, change := range map[string]func(*corev1.Visit){
		"day": func(x *corev1.Visit) { x.Day = on(2, 18) }, "site_id": func(x *corev1.Visit) { x.SiteId = key() }, "level_id": func(x *corev1.Visit) { x.LevelId = key() },
		"parts": func(x *corev1.Visit) { x.Parts = nil }, "first_name": func(x *corev1.Visit) { x.FirstName = " " }, "last_name": func(x *corev1.Visit) { x.LastName = strings.Repeat("a", 61) },
		"kind_id": func(x *corev1.Visit) { x.KindId = key() }, "remark": func(x *corev1.Visit) { x.Remark = "auch" }, "visit_id": func(x *corev1.Visit) { x.Id = "x" },
	} {
		x := v.sara(3, 4)
		change(x)
		_, err := v.save(lukas, x)
		want(t, err, codes.InvalidArgument, want_)
	}
	_, err = v.svc.ListVisits(lukas, &corev1.ListVisitsRequest{Day: on(2, 30)})
	want(t, err, codes.InvalidArgument, "day")
	_, err = v.svc.CancelVisit(lukas, &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: "x"})
	want(t, err, codes.InvalidArgument, "visit_id")
	for _, who := range []string{"Elena Rossi", "Beat Frei", "Thomas Graf", "Mirjam Keller"} {
		if v.text(`SELECT count(*)::text FROM users WHERE first_name || ' ' || last_name = $1`, who) == "0" {
			continue
		}
		_, err := v.save(v.as(who), v.sara(3, 4))
		want(t, err, codes.PermissionDenied, "visits")
		_, err = v.svc.ListVisits(v.as(who), &corev1.ListVisitsRequest{})
		want(t, err, codes.PermissionDenied, "visits")
		_, err = v.svc.CancelVisit(v.as(who), &corev1.CancelVisitRequest{})
		want(t, err, codes.PermissionDenied, "visits")
	}
	// The name stands in the row of the visit alone.
	for _, sql := range []string{`SELECT count(*)::text FROM notifications WHERE position('Wenger'::bytea IN payload) > 0`, `SELECT count(*)::text FROM admin_audit_log WHERE concat(before_value, after_value) LIKE '%Wenger%'`,
		`SELECT count(*)::text FROM processed_commands WHERE position('Wenger'::bytea IN response) > 0`, `SELECT count(*)::text FROM background_jobs WHERE position('Wenger'::bytea IN payload) > 0`,
		`SELECT count(*)::text FROM domain_events WHERE position('Wenger'::bytea IN payload) > 0`} {
		if n := v.text(sql); n != "0" {
			t.Errorf("the name stands somewhere else: %s %s", n, sql)
		}
	}
}

// On its day a visit stands on the lists with its times; from the end of the day nobody reads it, and the night deletes it.
func TestVisits_onTheirDay(t *testing.T) {
	v := newVisits(t)
	ctx := context.Background()
	if _, err := v.save(v.as("Claudia Schmid"), v.sara(1, 14)); err != nil {
		t.Fatal(err)
	}
	h, thursday := onsite.NewHooks(&presence.Hooks{}), date(1, 14)
	d, err := h.On(ctx, v.pool, v.clock.Now(), thursday)
	if err != nil {
		t.Fatal(err)
	}
	last := d.People[len(d.People)-1]
	if last.Kind != onsite.Visitor || last.First != "Sara" || last.Remark != "Schnuppern" || !last.Eats || v.timesOf(d, "Sara Wenger") != "07:30-12:00 Lernwil, 12:00-13:30 Lernwil" {
		t.Errorf("the visitor: %+v", last)
	}
	if usual, err := h.Usual(ctx, v.pool, thursday); err != nil || v.timesOf(usual, "Sara Wenger") != "" {
		t.Errorf("a visit stands in the usual week: %v", err)
	}
	// The site and the level stay in use, and a removed kind stays on the visit that has it.
	uses, err := onsite.Uses{}.ListUses(ctx, v.pool, v.clock.Now())
	if err != nil || uses.Sites[v.lernwil] == 0 {
		t.Errorf("the uses: %v, %v", uses, err)
	}
	v.at(time.January, 13, 15, 0)
	v.at(time.January, 15, 0, 1)
	if s := v.told(); !strings.Contains(s, "Petra Lang: Besuch vom 14.01.2027") || strings.Contains(s, "Sara") {
		t.Errorf("after the day:\n%s", s)
	}
	if d, err := h.On(ctx, v.pool, v.clock.Now(), thursday); err != nil || v.timesOf(d, "Sara Wenger") != "" {
		t.Errorf("after the day she stands on a list: %v", err)
	}
	if list, err := v.svc.ListVisits(v.as("Claudia Schmid"), &corev1.ListVisitsRequest{}); err != nil || len(list.Visits) != 0 {
		t.Errorf("after the day: %v, %v", list, err)
	}
	if err := onsite.ForgetVisits(ctx, v.pool, v.clock.Now()); err != nil || v.text(`SELECT count(*)::text FROM visits`) != "0" {
		t.Errorf("the night: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if onsite.ForgetVisits(gone, v.pool, v.clock.Now()) == nil {
		t.Error("deleted without a database")
	}
	if err := v.svc.Remind(gone, jobs.Job{Payload: []byte(key())}); err == nil {
		t.Error("reminded without a database")
	}
}

// Whoever may not open the visits any more hears of none: neither whoever entered it nor whoever was told; a cook at the site is no team for it.
func TestVisits_onlyToldToWhoMayReadThem(t *testing.T) {
	v := newVisits(t)
	if _, err := v.site.svc.SaveStaffPlan(v.as("Andrea Brunner"), &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: v.user("Elena Rossi"), From: on(1, 11), Slots: slots(v.lernwil, "", "1 am, 2 am, 3 am, 4 am, 5 am")}); err != nil {
		t.Fatal(err)
	}
	v.exec(`DELETE FROM notifications`)
	visit, err := v.save(v.as("Lukas Meier"), v.sara(1, 14))
	if err != nil {
		t.Fatal(err)
	}
	v.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, v.user("Lukas Meier"), int32(authz.RoleGuardian))
	const heard = `SELECT coalesce(string_agg(u.last_name, ',' ORDER BY u.last_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'core.visit'`
	v.at(time.January, 13, 15, 0)
	if s := v.text(heard); s != "Lang" {
		t.Errorf("reminded: %s", s)
	}
	v.exec(`DELETE FROM notifications`)
	v.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, v.user("Petra Lang"), int32(authz.RoleGuardian))
	if _, err := v.svc.CancelVisit(v.as("Karin Tobler"), &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: visit.Id, ExpectedVersion: visit.Version}); err != nil {
		t.Fatal(err)
	}
	if s := v.text(heard); s != "" {
		t.Errorf("told of the cancelled visit: %s", s)
	}
	// Without a teacher at the site the office hears that nobody is planned, although the cook is there.
	if _, err := v.save(v.as("Karin Tobler"), v.sara(1, 14)); err != nil {
		t.Fatal(err)
	}
	if s := v.text(heard); s != "Brunner,Tobler" {
		t.Errorf("with a cook alone: %s", s)
	}
}

// The kinds of the school and the time of the reminder (UJ-09.S95).
func TestVisitSettings(t *testing.T) {
	v := newVisits(t)
	karin := v.as("Karin Tobler")
	if _, err := v.save(karin, v.sara(1, 14)); err != nil {
		t.Fatal(err)
	}
	read := func() *corev1.ListVisitsResponse {
		t.Helper()
		out, err := v.svc.ListVisits(karin, &corev1.ListVisitsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	save := func(version int64, at string, kinds ...*corev1.VisitKind) error {
		_, err := v.svc.SaveVisitSettings(karin, &corev1.SaveVisitSettingsRequest{IdempotencyKey: key(), ExpectedVersion: version, RemindAt: at, Kinds: kinds})
		return err
	}
	was := read()
	k := was.Kinds
	named := func(x *corev1.VisitKind, name string) *corev1.VisitKind {
		return &corev1.VisitKind{Id: x.Id, Name: name}
	}
	if was.RemindAt != "15:00" || len(k) != 3 {
		t.Fatalf("at first: %v", was)
	}
	want(t, save(1, "25:00", k...), codes.InvalidArgument, "remind_at")
	want(t, save(1, "14:30", k[0], named(k[1], " ")), codes.InvalidArgument, "kind:1")
	want(t, save(1, "14:30", k[0], named(k[1], "schnuppern")), codes.InvalidArgument, "kind:1")
	want(t, save(1, "14:30", &corev1.VisitKind{Id: key(), Name: "Neu"}), codes.InvalidArgument, "kind_id")
	want(t, save(2, "14:30", k...), codes.Aborted, "stale")
	if err := save(1, "15:00", k...); err != nil || read().SettingsVersion != 1 {
		t.Errorf("nothing changed: %v", err)
	}
	// Two kinds change their names, the first goes and stays on its visit, a new one comes; the reminder follows the new time.
	if err := save(1, "14:30", named(k[2], "Handwerk"), named(k[1], "Elternbesuch"), &corev1.VisitKind{Name: "Zahnprophylaxe"}); err != nil {
		t.Fatal(err)
	}
	is := read()
	var names []string
	for _, x := range is.Kinds {
		names = append(names, x.Name)
	}
	if strings.Join(names, ", ") != "Handwerk, Elternbesuch, Zahnprophylaxe, Schnuppern" || !is.Kinds[3].Removed || is.RemindAt != "14:30" || is.SettingsVersion != 2 {
		t.Errorf("saved: %v", is)
	}
	x := proto.Clone(is.Visits[0]).(*corev1.Visit)
	x.Eats = false
	if _, err := v.save(karin, x); err != nil {
		t.Errorf("the visit keeps its removed kind: %v", err)
	}
	_, err := v.save(karin, v.sara(1, 14))
	want(t, err, codes.InvalidArgument, "kind_id")
	if n := v.text(`SELECT count(*)::text FROM admin_audit_log WHERE field = 'visits' AND before_value = '{"remind_at":"15:00","kinds":["Schnuppern","Handwerk","Elternbesuch"]}'`); n != "1" {
		t.Errorf("%s audit rows", n)
	}
	v.at(time.January, 13, 14, 30)
	if s := v.heard(); !strings.Contains(s, "Petra Lang: Morgen Besuch") {
		t.Errorf("at the new time: %s", s)
	}
	_, err = v.svc.SaveVisitSettings(v.as("Andrea Brunner"), &corev1.SaveVisitSettingsRequest{})
	want(t, err, codes.PermissionDenied, "visits")
}

// A statement that fails leaves nothing half done, in every command of the plan and of the visits.
func TestCommands_databaseFails(t *testing.T) {
	v := newVisits(t)
	pool, cut := testfx.Faulty(t, v.pool)
	broken, plans := onsite.NewVisits(pool, v.clock, quiet(), nil), onsite.NewService(pool, v.clock, quiet(), nil)
	karin, lukas := v.as("Karin Tobler"), v.as("Lukas Meier")
	made, err := v.save(lukas, v.sara(1, 14))
	if err != nil {
		t.Fatal(err)
	}
	v.at(time.January, 13, 15, 0)
	away, err := v.site.svc.SaveStaffAbsence(lukas, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), FirstDay: on(1, 13), LastDay: on(1, 20), Parts: []corev1.DayPart{am}})
	if err != nil {
		t.Fatal(err)
	}
	state := `SELECT concat((SELECT string_agg(v::text, '') FROM visits v), (SELECT string_agg(k::text, '' ORDER BY kind_id) FROM visit_kinds k), (SELECT s::text FROM visit_settings s), (SELECT count(*) FROM visit_told),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM staff_plan_parts), (SELECT string_agg(a::text, '') FROM staff_absences a),
		(SELECT count(*) FROM staff_days), (SELECT string_agg(m::text, '' ORDER BY member_id) FROM staff_members m))`
	moved := v.sara(1, 14)
	moved.Id, moved.Version, moved.SiteId, moved.LevelId = made.Id, made.Version, v.spielhausen, ""
	kinds := &corev1.SaveVisitSettingsRequest{ExpectedVersion: 1, RemindAt: "14:00", Kinds: []*corev1.VisitKind{{Name: "Neu"}}}
	for _, c := range []struct {
		name string
		do   func() error
	}{
		{"the visits", func() error {
			_, err := broken.ListVisits(karin, &corev1.ListVisitsRequest{Day: on(1, 14)})
			return err
		}},
		{"the kinds", func() error {
			kinds.IdempotencyKey = key()
			_, err := broken.SaveVisitSettings(karin, kinds)
			return err
		}},
		{"a changed visit", func() error {
			_, err := broken.SaveVisit(karin, &corev1.SaveVisitRequest{IdempotencyKey: key(), Visit: moved})
			return err
		}},
		{"a cancelled visit", func() error {
			_, err := broken.CancelVisit(karin, &corev1.CancelVisitRequest{IdempotencyKey: key(), VisitId: made.Id, ExpectedVersion: 2})
			return err
		}},
		{"the plans", func() error {
			_, err := plans.ListStaffPlans(karin, &corev1.ListStaffPlansRequest{Week: on(1, 11)})
			return err
		}},
		{"the own week", func() error {
			_, err := plans.GetMyStaffWeek(v.as("Petra Lang"), &corev1.GetMyStaffWeekRequest{Week: on(1, 11)})
			return err
		}},
		{"a plan", func() error {
			_, err := plans.SaveStaffPlan(karin, &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: v.user("Daniel Ryser"), From: on(1, 18), Slots: slots(v.lernwil, v.primary, "1 am")})
			return err
		}},
		{"a member", func() error {
			_, err := plans.SaveStaffMember(karin, &corev1.SaveStaffMemberRequest{IdempotencyKey: key(), FirstName: "Nina", LastName: "Baumgartner", SiteId: v.lernwil, LastDay: on(1, 29)})
			return err
		}},
		{"a day", func() error {
			_, err := plans.SaveStaffDay(lukas, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), Day: on(1, 19), Part: pm, What: &corev1.SaveStaffDayRequest_Place{Place: &corev1.StaffPlace{SiteId: v.lernwil}}})
			return err
		}},
		{"an absence that is over", func() error {
			_, err := plans.RemoveStaffAbsence(lukas, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: away.Id, ExpectedVersion: away.Version})
			return err
		}},
	} {
		cut.EveryStatement(t, v.pool, c.name, state, c.do)
	}
}

// A new day off brings the reminder forward, at once when its time is over; a day off that goes lets it wait again (UJ-09.E85).
func TestVisits_aDayOffMovesTheReminder(t *testing.T) {
	v := newVisits(t)
	off := func(sql string) {
		t.Helper()
		if err := pgx.BeginFunc(context.Background(), v.pool, func(tx pgx.Tx) error {
			if err := (onsite.Uses{}).LockCalendar(context.Background(), tx); err != nil {
				return err
			}
			if _, err := tx.Exec(context.Background(), sql); err != nil {
				return err
			}
			return onsite.Uses{}.CalendarChanged(context.Background(), tx, settings.CalendarChange{ActorUserID: v.user("Karin Tobler")}, v.clock.Now())
		}); err != nil {
			t.Fatal(err)
		}
	}
	const holiday = `INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Frei', '%[1]s', '%[1]s' FROM academic_years WHERE period @> '2027-01-12'::date`
	if _, err := v.save(v.as("Lukas Meier"), v.sara(1, 21)); err != nil { // a Thursday
		t.Fatal(err)
	}
	off(fmt.Sprintf(holiday, "2027-01-20"))
	v.at(time.January, 19, 14, 59)
	if s := v.heard(); s != "" {
		t.Errorf("before the new time: %s", s)
	}
	v.at(time.January, 19, 15, 0)
	if s := v.heard(); !strings.Contains(s, "Petra Lang: Am Donnerstag, 21.01.2027") {
		t.Errorf("at the new time: %s", s)
	}
	v.at(time.January, 20, 15, 0)
	if s := v.heard(); s != "" {
		t.Errorf("reminded twice: %s", s)
	}
	// On the 26th at four the 27th becomes a day off: the time of the visit of the 28th is over, so its team hears of it now.
	if _, err := v.save(v.as("Lukas Meier"), v.sara(1, 28)); err != nil {
		t.Fatal(err)
	}
	v.at(time.January, 26, 16, 0)
	off(fmt.Sprintf(holiday, "2027-01-27"))
	if s := v.heard(); !strings.Contains(s, "Petra Lang: Am Donnerstag, 28.01.2027") {
		t.Errorf("at once: %s", s)
	}
	// The day off goes: the reminder waits for the day before again.
	if _, err := v.save(v.as("Lukas Meier"), v.sara(2, 4)); err != nil {
		t.Fatal(err)
	}
	off(fmt.Sprintf(holiday, "2027-02-03"))
	off(`DELETE FROM school_holidays WHERE first_day = '2027-02-03'`)
	v.at(time.February, 2, 15, 0)
	if s := v.heard(); s != "" {
		t.Errorf("two days before: %s", s)
	}
	v.at(time.February, 3, 15, 0)
	if s := v.heard(); !strings.Contains(s, "Petra Lang: Morgen Besuch") {
		t.Errorf("the day before: %s", s)
	}
}

// Who may not open the visits any more reads no name of a visitor in what she was told before.
func TestVisits_theNameGoesWithTheRight(t *testing.T) {
	v := newVisits(t)
	if _, err := v.save(v.as("Lukas Meier"), v.sara(1, 14)); err != nil {
		t.Fatal(err)
	}
	v.at(time.January, 13, 15, 0)
	petra := v.user("Petra Lang")
	for roles, want := range map[authz.Role]string{authz.RoleTeacher: "Morgen Besuch, Primarschule Lernwil: Sara W., Vormittag und Mittag", authz.RoleKitchenStaff: "Besuch vom 14.01.2027", authz.RoleGuardian: "Besuch vom 14.01.2027"} {
		list, _, err := notify.NewReader(notify.NewRegistry()).List(context.Background(), v.pool, authz.Subject{UserID: petra, Roles: roles}, v.clock.Now().In(clock.Zurich), i18n.DeCH, 0)
		if err != nil || len(list) != 1 || list[0].Text.What != want {
			t.Errorf("with the role %d: %+v, %v, want %q", roles, list, err, want)
		}
	}
}
