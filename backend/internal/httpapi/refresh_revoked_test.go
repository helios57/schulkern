package httpapi

import (
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// A refresh cookie that was copied from a teacher's browser is worth nothing once her sessions are revoked: at the end of
// her last day (people.EndStaffAccess) or by a lock. The answer names no reason, sets no new cookie and takes both away,
// and neither copy opens a socket.
//
// @UJ-11.E1
func TestAuth_aStolenRefreshCookieAfterTheRevocation(t *testing.T) {
	for name, revoke := range map[string]func(s *site, tx pgx.Tx, admin people.Actor, user string) error{
		"her last day is over": func(s *site, tx pgx.Tx, admin people.Actor, user string) error {
			_, err := people.EndStaffAccess(t.Context(), tx, s.clock.Now(), admin.UserID, user)
			return err
		},
		"her account is locked": func(s *site, tx pgx.Tx, admin people.Actor, user string) error {
			_, _, err := people.Lock(t.Context(), tx, s.clock.Now(), admin, user)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			hers := s.fullStaff(seed.Lukas).cookies
			stolen := []*http.Cookie{cookieNamed(hers, RefreshCookie)}
			if res := s.do("POST", "/auth/refresh", "", stolen); res.StatusCode != http.StatusOK || cookieNamed(res.Cookies(), SessionCookie) == nil {
				t.Fatalf("before the revocation the copy works: %d", res.StatusCode)
			}
			var admin, user string
			if err := s.pool.QueryRow(t.Context(), `SELECT (SELECT user_id::text FROM users WHERE email = $1), (SELECT user_id::text FROM users WHERE email = $2)`,
				seed.Karin.Email, seed.Lukas.Email).Scan(&admin, &user); err != nil {
				t.Fatal(err)
			}
			if err := pgx.BeginFunc(t.Context(), s.pool, func(tx pgx.Tx) error {
				return revoke(s, tx, people.Actor{UserID: admin, Roles: authz.RoleSchoolAdmin}, user)
			}); err != nil {
				t.Fatal(err)
			}
			for who, cookies := range map[string][]*http.Cookie{"the thief": stolen, "her own browser": hers} {
				res := s.do("POST", "/auth/refresh", "", cookies)
				if res.StatusCode != http.StatusUnauthorized {
					t.Errorf("%s: %d, want 401", who, res.StatusCode)
				}
				for _, c := range res.Cookies() {
					if c.Value != "" {
						t.Errorf("%s gets a new cookie %s", who, c.Name)
					}
				}
				if status, _ := s.ticket(cookies); status != http.StatusUnauthorized {
					t.Errorf("%s: a ticket %d, want 401", who, status)
				}
			}
			if n := s.count(`SELECT count(*) FROM auth_sessions WHERE user_id = $1::uuid`, user); n != 0 {
				t.Errorf("%d sessions left", n)
			}
		})
	}
}
