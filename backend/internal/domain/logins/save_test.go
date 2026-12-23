package logins_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
)

func (s *site) entry(ctx context.Context, service string) []*loginsv1.LoginEntryRow {
	s.t.Helper()
	out, err := s.svc.GetLoginEntry(ctx, &loginsv1.GetLoginEntryRequest{ServiceId: service})
	s.ok(err)
	return out.Rows
}

// UJ-17.S131, S132: a class is entered in one save; a change of a stored login is told to the family, a first entry and a value that is stored
// already are not.
func TestSave_oneSaveForAClass(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	rows := s.entry(lukas, s.account)
	for _, r := range rows {
		if strings.Contains(texts(r.Values), logins.Example.Nora.Covered) {
			t.Error("the table holds a password")
		}
	}
	// His ten coachees, eight of them in the level the second service holds for.
	if upper := len(s.entry(lukas, s.typing)); len(rows) != 10 || upper != 8 {
		t.Errorf("%d rows, %d for the second service", len(rows), upper)
	}
	req := &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: s.account, Rows: []*loginsv1.NewLogin{
		{StudentId: s.mael, Values: []*loginsv1.NewLoginValue{set(s.user2, " neuer.name "), set(s.covered2, "Neu-1")}},
		{StudentId: s.nora, RowVersion: 1, Values: []*loginsv1.NewLoginValue{set(s.covered2, "Neu-2")}},
		{StudentId: strings.ToUpper(s.leo), RowVersion: 1, Values: []*loginsv1.NewLoginValue{set(s.covered2, logins.Example.Leo.Covered), set(s.user2, "")}},
	}}
	out, err := s.svc.SaveLogins(lukas, req)
	s.ok(err)
	versions := map[string]int64{}
	for _, r := range out.Rows {
		versions[r.StudentId] = r.RowVersion
	}
	// Leo's password was stored already. The answer and the log do not say so: else anybody could try what a password is.
	if versions[s.mael] != 1 || versions[s.nora] != 2 || versions[s.leo] != 2 {
		t.Errorf("the versions: %v", versions)
	}
	same(t, "told", s.told(), "Mirjam Keller, Nora Keller")
	if got := strings.Split(s.entries(), "\n"); len(got) != 3 || !strings.HasPrefix(got[0], "CHANGED Lukas Meier/TEACHER ") {
		t.Errorf("the log: %q", got)
	}
	same(t, "the live events", s.text(`SELECT count(*)::text FROM domain_events WHERE type = 'schulkern.logins.v1.LoginsChanged'`), "3")
	// A user name that is stored already, a space and nothing are no change.
	before := s.counts()
	s.ok(s.save(s.since("Lukas Meier", time.Hour), s.nora, s.account, set(s.user2, logins.Example.Nora.User), set(s.covered2, " ")))
	if after := s.counts(); after[:len(after)-3] != before[:len(before)-3] {
		t.Errorf("nothing changed: %s, before %s", after, before)
	}
	// The answer got lost: the same call again changes nothing and answers the same.
	again, err := s.svc.SaveLogins(lukas, req)
	if s.ok(err); len(again.Rows) != 3 || s.version(s.nora, s.account) != 2 {
		t.Errorf("again: %v", again)
	}
	got, err := s.reveal(lukas, s.mael, s.account)
	s.ok(err)
	same(t, "Mael's password", got, "Passwort=Neu-1")
	// Emptying is a change too; what is empty already is none.
	clear := &loginsv1.NewLoginValue{FieldId: s.covered2, Clear: true}
	s.ok(s.save(lukas, s.mael, s.account, clear))
	s.ok(s.save(lukas, s.mael, s.account, clear))
	if v := s.version(s.mael, s.account); v != 2 {
		t.Errorf("version %d", v)
	}
	same(t, "told", s.told(), "Mirjam Keller, Nora Keller, Reto Wyss, Sandra Wyss")
}

// The family that is told is the one that may read: never a guardian whom a restriction names or who is only informed.
func TestSave_tellsNobodyElse(t *testing.T) {
	s := newSite(t)
	ctx := s.as("Andrea Brunner")
	s.ok(s.save(ctx, s.mael, s.account, set(s.covered2, "Neu-1")))
	s.restrict("Reto Wyss", "[2026-11-01,)")
	s.exec(`UPDATE student_guardians sg SET info_only = true FROM guardians g WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`, s.person("Sandra Wyss"))
	s.ok(s.save(ctx, s.mael, s.account, set(s.covered2, "Neu-2")))
	same(t, "told", s.told(), "")
	s.ok(s.save(ctx, s.jonas, s.account, set(s.covered2, "Neu-3")))
	same(t, "told", s.told(), "Cornelia Flury, Jonas Flury, Roger Flury")
}

func TestSave_refusals(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	one := func(student string, version int64, v ...*loginsv1.NewLoginValue) []*loginsv1.NewLogin {
		return []*loginsv1.NewLogin{{StudentId: student, RowVersion: version, Values: v}}
	}
	req := func(service string, rows []*loginsv1.NewLogin) *loginsv1.SaveLoginsRequest {
		return &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: service, Rows: rows}
	}
	petra := s.as("Petra Lang")
	before := s.counts()
	for name, c := range map[string]struct {
		ctx     context.Context
		req     *loginsv1.SaveLoginsRequest
		code    codes.Code
		message string
	}{
		"no key":                 {lukas, &loginsv1.SaveLoginsRequest{ServiceId: s.account, Rows: one(s.nora, 1)}, codes.InvalidArgument, "idempotency_key"},
		"no service":             {lukas, req("", one(s.nora, 1)), codes.InvalidArgument, "service_id"},
		"an unknown service":     {lukas, req(key(), one(s.nora, 1)), codes.NotFound, "service"},
		"no rows":                {lukas, req(s.account, nil), codes.InvalidArgument, "rows"},
		"no child":               {lukas, req(s.account, one("x", 1)), codes.InvalidArgument, "student_id"},
		"a child twice":          {lukas, req(s.account, append(one(s.nora, 1), one(s.nora, 1)...)), codes.InvalidArgument, "rows"},
		"no field":               {lukas, req(s.account, one(s.nora, 1, set("x", "a"))), codes.InvalidArgument, "field_id"},
		"a field twice":          {lukas, req(s.account, one(s.nora, 1, set(s.user2, "a"), set(s.user2, "b"))), codes.InvalidArgument, "field_id"},
		"a field of another":     {lukas, req(s.account, one(s.nora, 1, set(s.plain, "a"))), codes.Aborted, "stale"},
		"too long":               {lukas, req(s.account, one(s.nora, 1, set(s.user2, strings.Repeat("a", 201)))), codes.InvalidArgument, "value"},
		"a text to empty":        {lukas, req(s.account, one(s.nora, 1, &loginsv1.NewLoginValue{FieldId: s.user2, Text: "a", Clear: true})), codes.InvalidArgument, "value"},
		"not to be printed":      {lukas, req(s.account, one(s.nora, 1, set(s.user2, "Łukasz"))), codes.InvalidArgument, "characters"},
		"another level":          {lukas, req(s.typing, one(s.leo, 0, set(s.user, "a"))), codes.Aborted, "stale"},
		"an older version":       {lukas, req(s.account, one(s.nora, 0, set(s.user2, "a"))), codes.Aborted, "stale"},
		"only taught":            {petra, req(s.account, one(s.jonas, 1, set(s.user2, "a"))), codes.PermissionDenied, "student"},
		"her own":                {s.as("Nora Keller"), req(s.account, one(s.nora, 1, set(s.user2, "a"))), codes.PermissionDenied, "student"},
		"one of two is not hers": {petra, req(s.account, append(one(s.student("Noah Stucki"), 0, set(s.user2, "a")), one(s.jonas, 1)...)), codes.PermissionDenied, "student"},
		"nobody signed in":       {context.Background(), nil, codes.Unauthenticated, ""},
	} {
		_, err := s.svc.SaveLogins(c.ctx, c.req)
		want(t, name, err, c.code, c.message)
	}
	same(t, "nothing was saved", s.counts(), before)
	_, err := s.svc.GetLoginEntry(lukas, &loginsv1.GetLoginEntryRequest{ServiceId: "x"})
	want(t, "no service", err, codes.InvalidArgument, "service_id")
	_, err = s.svc.GetLoginEntry(lukas, &loginsv1.GetLoginEntryRequest{ServiceId: key()})
	want(t, "an unknown service", err, codes.NotFound, "service")
	_, err = s.svc.GetLoginEntry(context.Background(), nil)
	want(t, "nobody", err, codes.Unauthenticated, "")
}

// Saving a password needs the second factor of the last ten minutes, whatever stands there and whether it is the same; a user name does not. The
// family hears only of one that is another.
func TestSave_aPasswordNeedsTheSecondFactor(t *testing.T) {
	s := newSite(t)
	for what, v := range map[string]*loginsv1.NewLoginValue{"another": set(s.covered2, "Neu-1"), "the stored one": set(s.covered2, logins.Example.Nora.Covered), "none": {FieldId: s.covered2, Clear: true}} {
		want(t, what, s.save(s.since("Lukas Meier", 11*time.Minute), s.nora, s.account, v), codes.FailedPrecondition, auth.StepUpRequired)
	}
	same(t, "nothing was logged", s.entries(), "")
	s.ok(s.save(s.since("Lukas Meier", 11*time.Minute), s.nora, s.account, set(s.user2, "neuer.name")))
	s.exec(`DELETE FROM notifications`)
	s.ok(s.save(s.as("Lukas Meier"), s.nora, s.account, set(s.covered2, logins.Example.Nora.Covered)))
	same(t, "told of the same password", s.told(), "")
	s.ok(s.save(s.as("Lukas Meier"), s.nora, s.account, set(s.covered2, "Neu-1")))
	same(t, "told of another", s.told(), "Mirjam Keller, Nora Keller")
	same(t, "the log", s.entries(), strings.TrimSuffix(strings.Repeat("CHANGED Lukas Meier/TEACHER Norah Lernplattform\n", 3), "\n"))
}

// REQ-CUST-GOV-050: the site and the level somebody narrowed the list to are kept for her alone; a level that is removed is all of them.
func TestScope_keptPerPerson(t *testing.T) {
	s := newSite(t)
	level := s.text(`SELECT level_id::text FROM school_levels WHERE name = $1`, logins.Example.UpperLevel)
	scope := func(name string) string {
		t.Helper()
		out, err := s.svc.ListLogins(s.as(name), &loginsv1.ListLoginsRequest{})
		if s.ok(err); out.Scope == nil {
			return "-"
		}
		return out.Scope.SiteId + "/" + out.Scope.LevelId
	}
	choose := func(site, level string) error {
		_, err := s.svc.SetLoginScope(s.as("Lukas Meier"), &loginsv1.SetLoginScopeRequest{IdempotencyKey: key(), Scope: &loginsv1.LoginScope{SiteId: site, LevelId: level}})
		return err
	}
	same(t, "before the first choice", scope("Lukas Meier"), "-")
	s.ok(choose("", level))
	same(t, "his", scope("Lukas Meier"), "/"+level)
	same(t, "somebody else's", scope("Karin Tobler"), "-")
	want(t, "no ID", choose("x", ""), codes.InvalidArgument, "site_id")
	want(t, "a site that is gone", choose(key(), ""), codes.NotFound, "site")
	want(t, "a level that is gone", choose("", key()), codes.NotFound, "level")
	_, err := s.svc.SetLoginScope(context.Background(), nil)
	want(t, "nobody", err, codes.Unauthenticated, "")
	s.exec(`DELETE FROM school_levels WHERE level_id = $1::uuid`, level)
	same(t, "after the level was removed", scope("Lukas Meier"), "/")
	s.ok(choose("", ""))
	same(t, "all", scope("Lukas Meier"), "/")
}

// A lost answer that is asked for again after the coach changed is refused: the right is of the moment.
func TestSave_againWithoutTheRight(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	req := &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: s.account,
		Rows: []*loginsv1.NewLogin{{StudentId: s.leo, RowVersion: 1, Values: []*loginsv1.NewLoginValue{set(s.covered2, "Neu-1")}}}}
	_, err := s.svc.SaveLogins(lukas, req)
	s.ok(err)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.leo, s.person("Daniel Ryser"))
	_, err = s.svc.SaveLogins(lukas, req)
	want(t, "again", err, codes.PermissionDenied, "student")
}

// UJ-17.E132: of several people who save the same login at the same moment one wins, also when all enter the first one, and whoever saves the same two
// children in another order never waits for the others in a circle.
func TestSave_atTheSameMoment(t *testing.T) {
	s := newSite(t)
	who := []context.Context{s.as("Karin Tobler"), s.as("Andrea Brunner"), s.as("Lukas Meier")}
	for _, c := range []struct {
		name     string
		children []string
	}{{"a first login", []string{s.mael}}, {"a stored one", []string{s.nora}}, {"two children", []string{s.leo, s.jonas}}} {
		errs := make([]error, len(who))
		versions := map[string]int64{}
		for _, id := range c.children {
			versions[id] = s.version(id, s.account)
		}
		var wg sync.WaitGroup
		for i, ctx := range who {
			var rows []*loginsv1.NewLogin
			for j := range c.children {
				id := c.children[(i+j)%len(c.children)]
				rows = append(rows, &loginsv1.NewLogin{StudentId: id, RowVersion: versions[id], Values: []*loginsv1.NewLoginValue{set(s.covered2, "Neu-"+string(rune('a'+i)))}})
			}
			wg.Go(func() {
				_, errs[i] = s.svc.SaveLogins(ctx, &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: s.account, Rows: rows})
			})
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
			} else if status.Code(err) != codes.Aborted {
				t.Errorf("%s: %v", c.name, err)
			}
		}
		for _, id := range c.children {
			if v := s.version(id, s.account); won != 1 || v != versions[id]+1 {
				t.Errorf("%s: %d of three were saved, version %d after %d", c.name, won, v, versions[id])
			}
		}
	}
}
