package auditrpc_test

import (
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Every key of the school (slice 1D.20; UJ-17.S86, Go): the school admin lists them without their values and revokes
// one; the person is told. A call with a key is refused.
func TestSchoolAPIKeys_listAndRevoke(t *testing.T) {
	s := newSite(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s.svc.WithKeys(auth.New(auth.Options{Pool: s.pool, Clock: clk, Log: log}), clk)
	ctx := context.Background()
	now := clk.Now()
	var keyID string
	sum := sha256.Sum256([]byte("skt_example"))
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		VALUES ($1::uuid, 'Unterrichtsplanung', $2, 'READ', 4, $3, $4) RETURNING key_id::text`,
		s.ids[seed.Lukas.Persona], sum[:], now.Add(-time.Hour), now.AddDate(0, 0, 30)).Scan(&keyID); err != nil {
		t.Fatal(err)
	}
	karin := s.as(seed.Karin.Persona)
	list, err := s.svc.ListSchoolApiKeys(karin, &corev1.ListSchoolApiKeysRequest{})
	if err != nil || len(list.GetKeys()) != 1 || list.GetKeys()[0].GetOwnerName() != "Lukas Meier" || list.GetKeys()[0].GetName() != "Unterrichtsplanung" {
		t.Fatalf("ListSchoolApiKeys: %v %v", list, err)
	}
	for name, req := range map[string]*corev1.RevokeSchoolApiKeyRequest{
		"no idempotency key": {KeyId: keyID},
		"an unknown key":     {IdempotencyKey: "0194a000-0000-7000-8000-0000000000b1", KeyId: "0194a000-0000-7000-8000-0000000000ff"},
	} {
		want := codes.InvalidArgument
		if name == "an unknown key" {
			want = codes.NotFound
		}
		if _, err := s.svc.RevokeSchoolApiKey(karin, req); status.Code(err) != want {
			t.Errorf("%s: %v, want %s", name, err, want)
		}
	}
	if _, err := s.svc.RevokeSchoolApiKey(karin, &corev1.RevokeSchoolApiKeyRequest{IdempotencyKey: "0194a000-0000-7000-8000-0000000000b2", KeyId: keyID}); err != nil {
		t.Fatal(err)
	}
	var notices int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = 'core.api_key_revoked'`, s.ids[seed.Lukas.Persona]).Scan(&notices); err != nil || notices != 1 {
		t.Fatalf("%d notices, %v", notices, err)
	}
	list, _ = s.svc.ListSchoolApiKeys(karin, &corev1.ListSchoolApiKeysRequest{})
	if len(list.GetKeys()) != 1 || list.GetKeys()[0].GetValid() {
		t.Fatalf("after the revocation: %v", list)
	}

	viaKey := session.WithPrincipal(ctx, session.Principal{UserID: s.ids[seed.Karin.Persona], APIKeyID: "k"})
	for _, c := range []context.Context{viaKey, ctx} {
		want := codes.PermissionDenied
		if c == ctx {
			want = codes.Unauthenticated
		}
		if _, err := s.svc.ListSchoolApiKeys(c, &corev1.ListSchoolApiKeysRequest{}); status.Code(err) != want {
			t.Errorf("list: %v, want %s", err, want)
		}
		if _, err := s.svc.RevokeSchoolApiKey(c, &corev1.RevokeSchoolApiKeyRequest{}); status.Code(err) != want {
			t.Errorf("revoke: %v, want %s", err, want)
		}
	}
}

// The trail names the key a change was made with (slice 1D.20; UJ-13.S13, Go).
func TestListAuditEntries_namesTheKey(t *testing.T) {
	s := newSite(t)
	trace := &audit.Trace{Via: "Claude Datenübernahme"}
	ctx := audit.WithTrace(context.Background(), trace)
	if err := audit.Append(ctx, s.pool, zurich(2027, 1, 11, 8, 0), audit.Entry{ActorUserID: s.ids[seed.Karin.Persona], Action: audit.PersonCreated,
		SubjectKind: audit.KindStaff, SubjectID: s.ids[seed.Lukas.Persona]}); err != nil {
		t.Fatal(err)
	}
	if !trace.Appended() {
		t.Fatal("the trace does not know of the row")
	}
	out, err := s.svc.ListAuditEntries(s.as(seed.Karin.Persona), &corev1.ListAuditEntriesRequest{})
	if err != nil || len(out.GetEntries()) == 0 || out.GetEntries()[0].GetViaApiKey() != "Claude Datenübernahme" {
		t.Fatalf("the entry: %v %v", out, err)
	}
}
