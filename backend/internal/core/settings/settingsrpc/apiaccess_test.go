package settingsrpc_test

import (
	"context"
	"crypto/sha256"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func apiAccess(a corev1.ApiAccess) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_ApiAccess{ApiAccess: a}}
}

// UJ-17.S86 (Go): the school's API access is off by default; a change is one audit row; narrowing it tells each
// person whose valid key stops working, switching it on tells nobody.
func TestAPIAccess_savedAuditedAndNarrowingTells(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	if got := s.get().GetApiAccess(); got != corev1.ApiAccess_API_ACCESS_OFF {
		t.Fatalf("the default: %v", got)
	}
	if _, err := s.save(karin, apiAccess(corev1.ApiAccess_API_ACCESS_UNSPECIFIED)); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "api_access" {
		t.Fatalf("unspecified: %v", err)
	}
	// Mirjam holds a valid key (made while the access was on).
	sum := sha256.Sum256([]byte("skt_mirjam"))
	if _, err := s.pool.Exec(context.Background(), `
		INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		SELECT user_id, 'Familie', $2, 'READ', 1, $3, $4 FROM users WHERE email = $1`,
		seed.Mirjam.Email, sum[:], s.clock.Now(), s.clock.Now().AddDate(0, 0, 30)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(karin, apiAccess(corev1.ApiAccess_API_ACCESS_ALL)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(karin, apiAccess(corev1.ApiAccess_API_ACCESS_ALL)); err != nil {
		t.Fatal(err)
	}
	out, err := s.save(karin, apiAccess(corev1.ApiAccess_API_ACCESS_STAFF))
	if err != nil || out.GetSettings().GetApiAccess() != corev1.ApiAccess_API_ACCESS_STAFF {
		t.Fatalf("staff: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'api_access'`); n != 2 {
		t.Fatalf("%d audit rows, want 2 (off → all, all → staff)", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'api_access' AND before_value = 'all' AND after_value = 'staff'`); n != 1 {
		t.Fatal("the row all → staff")
	}
	if n := s.count(`SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1 AND n.kind = 'core.api_access_narrowed'`, seed.Mirjam.Email); n != 1 {
		t.Fatalf("%d notices to Mirjam", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.api_access_narrowed'`); n != 1 {
		t.Fatalf("%d notices in all", n)
	}
}

// A call with a personal API key changes neither the API access nor the sign-in (slice 1D.20; UJ-11.E25, Go).
func TestAPIAccess_aKeyChangesNeitherTheAccessNorTheSignIn(t *testing.T) {
	s := newSite(t, "")
	p, _ := session.PrincipalFrom(s.as(seed.Karin.Persona))
	p.SessionID, p.APIKeyID = "", "key"
	viaKey := session.WithPrincipal(context.Background(), p)
	for _, req := range []*corev1.SaveSchoolSettingsRequest{
		apiAccess(corev1.ApiAccess_API_ACCESS_ALL),
		{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_SignIn{SignIn: &corev1.SignInSettings{Google: true, LoginGrade: 9}}},
	} {
		if _, err := s.save(viaKey, req); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "browser_only" {
			t.Errorf("%T through a key: %v", req.GetSection(), err)
		}
	}
	if s.get().GetApiAccess() != corev1.ApiAccess_API_ACCESS_OFF || s.get().GetSignIn().GetGoogle() {
		t.Fatal("a key changed the settings")
	}
}
