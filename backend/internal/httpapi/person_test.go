package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// Who a request of a feature's route belongs to (slice 8A.1): a full browser session; a staff member without her second factor, an
// API key and a stranger are nobody.
func TestPersonOf(t *testing.T) {
	s := newSite(t)
	person := PersonOf(s.sessions, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ask := func(cookies []*http.Cookie, header string) (session.Principal, bool) {
		r := httptest.NewRequest(http.MethodGet, "/api/comm/attachments/x", nil)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		return person(r)
	}
	if p, ok := ask(s.signIn(seed.Mirjam), ""); !ok || p.Roles != authz.RoleGuardian || p.UserID == "" || p.SessionID == "" || p.ViaAPIKey() {
		t.Errorf("a guardian: %v %v", p, ok)
	}
	half := s.signIn(seed.Lukas)
	if _, ok := ask(half, ""); ok {
		t.Error("a teacher without the second factor is somebody")
	}
	if p, ok := ask(s.fullStaff(seed.Karin).cookies, ""); !ok || !p.Roles.Has(authz.RoleSchoolAdmin) {
		t.Errorf("a school admin: %v %v", p, ok)
	}
	if _, ok := ask(nil, "Bearer sk_x"); ok {
		t.Error("a key is somebody")
	}
	s.pool.Close()
	if _, ok := ask(half, ""); ok {
		t.Error("without a database there is nobody")
	}
}
