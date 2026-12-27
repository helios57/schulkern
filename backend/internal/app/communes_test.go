package app

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The confirmations for the communes through the whole wiring (issue #539): the office alone works with them, the rules are the school leadership's, a personal key reaches none of it, and no email
// goes to a commune.
//
// @UJ-19.E53
func TestCommunes_whoDoesWhat(t *testing.T) {
	const rpc = "/schulkern.core.v1.CommuneService/"
	ctx := context.Background()
	pool := testfx.NewPool(t)
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'ACTIVE' WHERE status <> 'ACTIVE'`); err != nil {
		t.Fatal(err)
	}
	var leo string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = 'Leo'`).Scan(&leo); err != nil {
		t.Fatal(err)
	}
	in := startInstallation(t, pool, nil, nil)
	andrea, karin := in.staffSocket(seed.Andrea), in.staffSocket(seed.Karin)
	must := func(who *testfx.RPC, method string, req, out proto.Message) {
		t.Helper()
		if code, msg := who.Unary(rpc+method, req, out); code != 0 {
			t.Fatalf("%s: %d %s", method, code, msg)
		}
	}
	var talwil corev1.SaveCommuneResponse
	must(andrea, "SaveCommune", &corev1.SaveCommuneRequest{IdempotencyKey: newKey(), Commune: &corev1.Commune{Name: "Gemeinde Talwil", Email: "schule@talwil.example.ch"}}, &talwil)
	must(andrea, "SetStudentCommune", &corev1.SetStudentCommuneRequest{IdempotencyKey: newKey(), StudentId: leo, CommuneId: talwil.Id}, &corev1.SetStudentCommuneResponse{})
	var list corev1.ListCommunesResponse
	must(karin, "ListCommunes", &corev1.ListCommunesRequest{}, &list)
	if len(list.Communes) != 1 {
		t.Errorf("the communes: %v", &list)
	}
	list.Rules.Month, list.Rules.Day = 9, 1
	must(karin, "SaveCommuneRules", &corev1.SaveCommuneRulesRequest{IdempotencyKey: newKey(), Rules: list.Rules, Version: list.Version}, &corev1.SaveCommuneRulesResponse{})

	// The confirmation about Leo goes from being ready to being sent, and the program writes to his parents, never to the commune.
	if _, err := pool.Exec(ctx, `WITH p AS (INSERT INTO commune_preparations (academic_year_id, prepared_on) SELECT academic_year_id, '2026-09-01' FROM released_years WHERE period @> '2027-01-11'::date)
		INSERT INTO letter_signers (user_id) SELECT user_id FROM users WHERE email = $1`, seed.Karin.Email); err != nil {
		t.Fatal(err)
	}
	var all corev1.ListConfirmationsResponse
	must(andrea, "ListConfirmations", &corev1.ListConfirmationsRequest{}, &all)
	at := slices.IndexFunc(all.Communes, func(g *corev1.CommuneConfirmations) bool { return g.CommuneId == talwil.Id })
	if at < 0 || len(all.Communes[at].Due) != 1 {
		t.Fatalf("what is due for the commune: %v", all.Communes)
	}
	var finished corev1.FinishConfirmationsResponse
	must(andrea, "FinishConfirmations", &corev1.FinishConfirmationsRequest{IdempotencyKey: newKey(), CommuneId: talwil.Id, Items: all.Communes[at].Due}, &finished)
	must(andrea, "MarkConfirmationsSent", &corev1.MarkConfirmationsSentRequest{IdempotencyKey: newKey(), SendingId: finished.SendingId}, &corev1.MarkConfirmationsSentResponse{})
	if err := in.app.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	if toMother, toCommune := len(in.box.To(t, seed.Mirjam.Email)), len(in.box.To(t, "schule@talwil.example.ch")); toMother == 0 || toCommune != 0 {
		t.Errorf("emails: %d to the mother, %d to the commune", toMother, toCommune)
	}

	rules := &corev1.SaveCommuneRulesRequest{IdempotencyKey: newKey(), Rules: &corev1.CommuneRules{}, Version: 2}
	if code, _ := andrea.Unary(rpc+"SaveCommuneRules", rules, &corev1.SaveCommuneRulesResponse{}); code != int(codes.PermissionDenied) {
		t.Errorf("the secretary sets the rules: %d", code)
	}
	calls := map[string]proto.Message{"ListCommunes": &corev1.ListCommunesRequest{}, "SaveCommune": &corev1.SaveCommuneRequest{}, "RemoveCommune": &corev1.RemoveCommuneRequest{Id: talwil.Id}, "SaveCommuneRules": rules,
		"GetStudentCommune": &corev1.GetStudentCommuneRequest{StudentId: leo}, "SetStudentCommune": &corev1.SetStudentCommuneRequest{StudentId: leo}, "ListConfirmations": &corev1.ListConfirmationsRequest{},
		"FinishConfirmations": &corev1.FinishConfirmationsRequest{CommuneId: talwil.Id}, "MarkConfirmationsSent": &corev1.MarkConfirmationsSentRequest{}, "SettleConfirmation": &corev1.SettleConfirmationRequest{}}
	for name, who := range map[string]*testfx.RPC{"her mother": in.socketOf(seed.Mirjam, false), "her teacher": in.staffSocket(seed.Lukas), "a student": in.socketOf(seed.Nora, false)} {
		for method, req := range calls {
			if code, _ := who.Unary(rpc+method, req, &corev1.SaveCommuneResponse{}); code != int(codes.PermissionDenied) {
				t.Errorf("%s, %s: %d", name, method, code)
			}
		}
		stream := who.Open(rpc+"OpenConfirmations", &corev1.OpenConfirmationsRequest{What: &corev1.OpenConfirmationsRequest_SendingId{SendingId: newKey()}})
		if r, ok := who.Recv(stream, &corev1.OpenConfirmationsResponse{}); ok || codes.Code(r.Code) != codes.PermissionDenied {
			t.Errorf("%s opens a file: %d", name, r.Code)
		}
	}

	secret := personalKey(t, pool, seed.Karin.Email)
	for _, method := range []string{"ListCommunes", "ListConfirmations", "OpenConfirmations"} {
		req, _ := http.NewRequest(http.MethodPost, in.base+"/api/v1"+rpc+method, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden || !strings.Contains(string(body), `"browser_only"`) {
			t.Errorf("%s through a key: %d %s", method, res.StatusCode, body)
		}
	}
	http.DefaultClient.CloseIdleConnections()
}
