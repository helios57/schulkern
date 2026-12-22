package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
)

// Whose page sends a request is asked of every changing route, also of one that is added tomorrow: without the header it is refused unless
// withoutOwner names it with a reason, and with the account of another person nothing runs.
func TestOwner_everyChangingRoute(t *testing.T) {
	s := newSite(t)
	mirjam := s.signIn(seed.Mirjam)
	var lukas string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, seed.Lukas.Email).Scan(&lukas); err != nil {
		t.Fatal(err)
	}
	a := &authAPI{auth: s.sessions, clock: s.clock}
	a.register(http.NewServeMux(), &Demo{})
	registered := map[string]bool{}
	send := func(path, account string) (int, string) {
		res := s.do("POST", path, "{}", mirjam, AccountHeader, account)
		defer res.Body.Close()
		var p problem
		if res.StatusCode >= 400 {
			p = decode[problem](t, res)
		}
		return res.StatusCode, p.Error
	}
	// First as another person's page: no route runs that would change the session.
	for _, path := range a.changing {
		registered[path] = true
		rule, named := withoutOwner[path]
		if named && rule.reason == "" {
			t.Errorf("%s needs no header, but says no reason", path)
		}
		if path == "/auth/demo/sign-in" {
			continue // only a demo instance has it; it signs in
		}
		if status, code := send(path, lukas); (status == http.StatusConflict && code == "other_account") != (!named || rule.compare) {
			t.Errorf("%s from the page of another person: %d %s", path, status, code)
		}
	}
	// Signing out comes last: it ends the session the others are asked with.
	const out = "/auth/logout"
	a.changing = append(slices.DeleteFunc(a.changing, func(path string) bool { return path == out }), out)
	for _, path := range a.changing {
		if path == "/auth/demo/sign-in" {
			continue
		}
		_, named := withoutOwner[path]
		if status, code := send(path, ""); (status == http.StatusBadRequest && code == "account_required") != !named {
			t.Errorf("%s without a word whose page it is: %d %s", path, status, code)
		}
	}
	for path := range withoutOwner {
		if !registered[path] {
			t.Errorf("withoutOwner names %s, which is no route", path)
		}
	}
	if len(registered) < 20 {
		t.Fatalf("%d routes", len(registered))
	}
}

// The case it is for: she stops at the password of her invitation, somebody else signs in beside her, and she saves.
func TestOwner_aPasswordNeverGoesToTheAccountOfTheCookies(t *testing.T) {
	s := newSite(t)
	mirjam := s.signIn(seed.Mirjam)
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, seed.Mirjam.Email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	lukas := s.signInWith(seed.Lukas, mirjam)
	res := s.do("POST", "/auth/password", `{"password":"vierzehn-zeichen-und-mehr"}`, lukas, AccountHeader, id)
	if res.StatusCode != http.StatusConflict {
		t.Errorf("%d, want 409", res.StatusCode)
	}
	if n := s.count(`SELECT count(*) FROM auth_passwords`); n != 0 {
		t.Errorf("%d passwords were set", n)
	}
}
