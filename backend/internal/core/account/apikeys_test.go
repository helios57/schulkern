package account_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The own personal API keys (slice 1D.20; UJ-11.S22, E23, Go): the wire of CreateApiKey, ListApiKeys and RevokeApiKey.
func TestAPIKeyRPCs_createListRevoke(t *testing.T) {
	f := setup(t)
	f.svc.WithSessions(f.auth)
	ctx, me := f.signIn(t, seed.Mirjam)
	write := corev1.ApiKeyMode_API_KEY_MODE_WRITE
	create := func(key string, req *accountv1.CreateApiKeyRequest) (*accountv1.CreateApiKeyResponse, error) {
		req.IdempotencyKey = key
		return f.svc.CreateApiKey(ctx, req)
	}

	if _, err := create(keyA, &accountv1.CreateApiKeyRequest{Name: "Familie", Mode: write}); status.Code(err) != codes.PermissionDenied || status.Convert(err).Message() != "api_disabled" {
		t.Fatalf("with the access off: %v", err)
	}
	list, err := f.svc.ListApiKeys(ctx, &accountv1.ListApiKeysRequest{})
	if err != nil || list.GetAllowed() || list.GetReason() != "off" || len(list.GetRoles()) != 1 || list.GetRoles()[0] != corev1.Role_ROLE_GUARDIAN {
		t.Fatalf("the list with the access off: %v %v", list, err)
	}
	if err := settings.SaveAPIAccess(context.Background(), f.pool, f.clock.Now(), auth.APIAccessAll); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		key  string
		req  *accountv1.CreateApiKeyRequest
		want string
	}{
		"no idempotency key": {"", &accountv1.CreateApiKeyRequest{Name: "x", Mode: write}, "idempotency_key"},
		"no mode":            {keyA, &accountv1.CreateApiKeyRequest{Name: "x"}, "mode"},
		"a role not hers":    {keyA, &accountv1.CreateApiKeyRequest{Name: "x", Mode: write, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}, "roles"},
		"no role at all":     {keyA, &accountv1.CreateApiKeyRequest{Name: "x", Mode: write, Roles: []corev1.Role{corev1.Role_ROLE_UNSPECIFIED}}, "roles"},
		"an unknown role":    {keyA, &accountv1.CreateApiKeyRequest{Name: "x", Mode: write, Roles: []corev1.Role{corev1.Role(99)}}, "roles"},
		"91 days":            {keyA, &accountv1.CreateApiKeyRequest{Name: "x", Mode: write, ExpiresInDays: 91}, "expires_in_days"},
		"an empty name":      {keyA, &accountv1.CreateApiKeyRequest{Name: " ", Mode: write}, "name"},
	} {
		if _, err := create(tc.key, tc.req); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
	made, err := create(keyA, &accountv1.CreateApiKeyRequest{Name: "Familie", Mode: corev1.ApiKeyMode_API_KEY_MODE_READ, ExpiresInDays: 7,
		Roles: []corev1.Role{corev1.Role_ROLE_GUARDIAN}})
	if err != nil || len(made.GetSecret()) != auth.APIKeyLength || made.GetKey().GetName() != "Familie" || made.GetKey().GetMode() != corev1.ApiKeyMode_API_KEY_MODE_READ ||
		!made.GetKey().GetAllRoles() || !made.GetKey().GetValid() || made.GetKey().GetOwnerName() != "" ||
		!made.GetKey().GetExpiresAt().AsTime().Equal(f.clock.Now().AddDate(0, 0, 7)) {
		t.Fatalf("CreateApiKey: %v %v", made, err)
	}
	if _, err := create(keyA, &accountv1.CreateApiKeyRequest{Name: "Familie", Mode: write}); err != nil {
		t.Fatalf("the repeat: %v", err)
	}
	list, err = f.svc.ListApiKeys(ctx, &accountv1.ListApiKeysRequest{})
	if err != nil || !list.GetAllowed() || len(list.GetKeys()) != 1 || list.GetKeys()[0].GetId() != made.GetKey().GetId() {
		t.Fatalf("ListApiKeys: %v %v", list, err)
	}
	for name, req := range map[string]*accountv1.RevokeApiKeyRequest{
		"no idempotency key": {KeyId: made.GetKey().GetId()},
		"a key of another":   {IdempotencyKey: keyA, KeyId: made.GetKey().GetId()},
		"an unknown key":     {IdempotencyKey: keyB, KeyId: "0194a000-0000-7000-8000-0000000000ff"},
	} {
		want := codes.InvalidArgument
		if name == "an unknown key" {
			want = codes.NotFound
		}
		if _, err := f.svc.RevokeApiKey(ctx, req); status.Code(err) != want {
			t.Errorf("%s: %v, want %s", name, err, want)
		}
	}
	if _, err := f.svc.RevokeApiKey(ctx, &accountv1.RevokeApiKeyRequest{IdempotencyKey: "0194a000-0000-7000-8000-00000000000c", KeyId: made.GetKey().GetId()}); err != nil {
		t.Fatal(err)
	}
	list, _ = f.svc.ListApiKeys(ctx, &accountv1.ListApiKeysRequest{})
	if len(list.GetKeys()) != 1 || list.GetKeys()[0].GetValid() || list.GetKeys()[0].GetRevokedAt() == nil {
		t.Fatalf("after the revocation: %v", list)
	}

	// A call with a key, and a call without a principal.
	viaKey := session.WithPrincipal(context.Background(), session.Principal{UserID: me.UserID, Roles: me.Roles, APIKeyID: made.GetKey().GetId()})
	for _, c := range []context.Context{viaKey, context.Background()} {
		want := codes.PermissionDenied
		if c == context.Background() {
			want = codes.Unauthenticated
		}
		if _, err := f.svc.CreateApiKey(c, &accountv1.CreateApiKeyRequest{IdempotencyKey: keyB, Name: "x", Mode: write}); status.Code(err) != want {
			t.Errorf("create: %v, want %s", err, want)
		}
		if _, err := f.svc.ListApiKeys(c, &accountv1.ListApiKeysRequest{}); status.Code(err) != want {
			t.Errorf("list: %v, want %s", err, want)
		}
		if _, err := f.svc.RevokeApiKey(c, &accountv1.RevokeApiKeyRequest{IdempotencyKey: keyB}); status.Code(err) != want {
			t.Errorf("revoke: %v, want %s", err, want)
		}
	}
}

func TestAPIKeyProto_withOwnerAndUse(t *testing.T) {
	now := time.Date(2027, 1, 11, 7, 0, 0, 0, time.UTC)
	used, revoked := now.Add(time.Hour), now.Add(2*time.Hour)
	k := auth.APIKey{ID: "k", Name: "Unterrichtsplanung", Mode: auth.APIModeWrite, Roles: authz.RoleTeacher, CreatedAt: now, ExpiresAt: now.AddDate(0, 0, 30),
		LastUsedAt: &used, RevokedAt: &revoked, OwnerFirstName: "Lukas", OwnerLastName: "Meier", OwnerRoles: authz.RoleTeacher | authz.RoleGuardian}
	p := account.APIKeyProto(k, now, true)
	if p.GetMode() != corev1.ApiKeyMode_API_KEY_MODE_WRITE || p.GetAllRoles() || p.GetValid() || p.GetOwnerName() != "Lukas Meier" ||
		len(p.GetOwnerRoles()) != 2 || !p.GetLastUsedAt().AsTime().Equal(used) || !p.GetRevokedAt().AsTime().Equal(revoked) {
		t.Fatalf("APIKeyProto: %v", p)
	}
}
