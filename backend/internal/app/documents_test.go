package app

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E200 through the whole wiring: a call about the documents of a child that never reaches their service, because the roles or a pickup restriction refuse it, stands in
// the access log, whether it answers once or with a stream, over the socket and through a personal key.
func TestDocuments_refusedBeforeTheServiceIsLogged(t *testing.T) {
	const rpc = "/schulkern.core.v1.DocumentService/"
	ctx := context.Background()
	pool := testfx.NewPool(t)
	text := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	leo, mael := text(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`), text(`SELECT student_id::text FROM students WHERE first_name = 'Mael'`)
	in := startInstallation(t, pool, nil, nil)
	ask := func(who *testfx.RPC, student string, card bool, entries ...string) {
		t.Helper()
		before := text(`SELECT count(*)::text FROM audit.entries`)
		code, message := who.Unary(rpc+"GetDocuments", &corev1.GetDocumentsRequest{StudentId: student, Card: card}, &corev1.GetDocumentsResponse{})
		if code != int(codes.PermissionDenied) {
			t.Errorf("reading: %d %s", code, message)
		}
		if !card {
			refusedStream(t, who, rpc+"OpenDocument", &corev1.OpenDocumentRequest{StudentId: student, DocumentId: newKey()})
		}
		if got := text(`SELECT coalesce(string_agg(e.action || ' ' || u.first_name || ' ' || st.first_name || ' ' || e.purpose, ', ' ORDER BY e.entry_no), '')
			FROM audit.entries e JOIN users u ON u.user_id = e.actor_id JOIN students st USING (student_id) WHERE e.entry_no > (SELECT coalesce(max(entry_no), 0) FROM (SELECT entry_no FROM audit.entries ORDER BY entry_no LIMIT $1::int) x)`,
			before); got != strings.Join(entries, ", ") {
			t.Errorf("the log: %q, want %q", got, entries)
		}
	}

	// By her roles: a student.
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'ACTIVE' WHERE email = $1`, seed.Nora.Email); err != nil {
		t.Fatal(err)
	}
	nora := in.socketOf(seed.Nora, false)
	ask(nora, leo, true)
	ask(nora, leo, false, "DENIED Nora Leo SCHOOL_DOCUMENTS", "DENIED Nora Leo DOCUMENT_OPENED")

	// By a pickup restriction: she leads the school, and an authority keeps this child from her.
	if _, err := pool.Exec(ctx, `
		WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) SELECT user_id, $2, $2 FROM users WHERE email = $3 RETURNING guardian_id),
		     l AS (INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		           SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-17,)' FROM g)
		INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT $1::uuid, guardian_id, 'KESB 1', '[2026-11-01,)', $2 FROM g`,
		mael, testfx.FixtureStart(), seed.Karin.Email); err != nil {
		t.Fatal(err)
	}
	karin := in.staffSocket(seed.Karin)
	ask(karin, mael, true)
	ask(karin, mael, false, "DENIED Karin Mael SCHOOL_DOCUMENTS", "DENIED Karin Mael DOCUMENT_OPENED")

	// Through a personal key, by the roles.
	secret := personalKey(t, pool, seed.Mirjam.Email)
	req, _ := http.NewRequest(http.MethodPost, in.base+"/api/v1"+rpc+"CheckDocument", strings.NewReader(`{"studentId":"`+leo+`"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if last := text(`SELECT u.first_name || ' ' || e.purpose FROM audit.entries e JOIN users u ON u.user_id = e.actor_id ORDER BY entry_no DESC LIMIT 1`); res.StatusCode != http.StatusForbidden || last != "Mirjam DOCUMENT_CHECKED" {
		t.Errorf("through a key: %d, %q", res.StatusCode, last)
	}
}

// refusedStream calls a method that answers with a stream and wants PERMISSION_DENIED without a message.
func refusedStream(t *testing.T, who *testfx.RPC, method string, req proto.Message) {
	t.Helper()
	if r, ok := who.Recv(who.Open(method, req), &corev1.OpenDocumentResponse{}); ok || r.Code != int(codes.PermissionDenied) {
		t.Errorf("%s: %+v", method, r)
	}
}
