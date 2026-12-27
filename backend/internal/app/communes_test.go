package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The confirmations for the communes through the whole wiring (issue #539): the office alone works with them, the rules are the school leadership's, a personal key reaches none of it, and a server whose
// operator did not switch the emails on refuses to send one.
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
	if list.MailOn || len(list.Communes) != 1 {
		t.Errorf("the communes: %v", &list)
	}
	list.Rules.Month, list.Rules.Day = 9, 1
	must(karin, "SaveCommuneRules", &corev1.SaveCommuneRulesRequest{IdempotencyKey: newKey(), Rules: list.Rules, Version: list.Version}, &corev1.SaveCommuneRulesResponse{})
	if code, msg := andrea.Unary(rpc+"SendConfirmations", &corev1.SendConfirmationsRequest{IdempotencyKey: newKey(), SendingId: newKey()}, &corev1.SendConfirmationsResponse{}); code != int(codes.NotFound) {
		t.Errorf("sending nothing: %d %s", code, msg)
	}

	rules := &corev1.SaveCommuneRulesRequest{IdempotencyKey: newKey(), Rules: &corev1.CommuneRules{}, Version: 2}
	if code, _ := andrea.Unary(rpc+"SaveCommuneRules", rules, &corev1.SaveCommuneRulesResponse{}); code != int(codes.PermissionDenied) {
		t.Errorf("the secretary sets the rules: %d", code)
	}
	calls := map[string]proto.Message{"ListCommunes": &corev1.ListCommunesRequest{}, "SaveCommune": &corev1.SaveCommuneRequest{}, "RemoveCommune": &corev1.RemoveCommuneRequest{Id: talwil.Id}, "SaveCommuneRules": rules,
		"GetStudentCommune": &corev1.GetStudentCommuneRequest{StudentId: leo}, "SetStudentCommune": &corev1.SetStudentCommuneRequest{StudentId: leo}, "ListConfirmations": &corev1.ListConfirmationsRequest{},
		"FinishConfirmations": &corev1.FinishConfirmationsRequest{CommuneId: talwil.Id}, "SendConfirmations": &corev1.SendConfirmationsRequest{ByHand: true}, "SettleConfirmation": &corev1.SettleConfirmationRequest{}}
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
