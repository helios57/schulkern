package app

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const loginsRPC = "/schulkern.logins.v1.LoginsService/"

// The feature logins through the whole wiring (issue #398): off, every RPC is UNIMPLEMENTED; on, a guardian lists her children and a personal API key of
// the school admin reaches none of the calls, so no program ever reads a password.
//
// @UJ-17.E137
func TestLogins_offAndNeverThroughAKey(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return logins.WriteExample(ctx, tx, keys, testfx.FixtureStart()) }); err != nil {
		t.Fatal(err)
	}
	off := startInstallation(t, pool, nil, nil)
	if code, _ := off.socket().Unary(loginsRPC+"ListLogins", &loginsv1.ListLoginsRequest{}, &loginsv1.ListLoginsResponse{}); code != int(codes.Unimplemented) {
		t.Fatalf("logins is off and answers %d, want UNIMPLEMENTED", code)
	}
	off.stop()
	on := startInstallation(t, pool, []string{logins.Name}, nil)
	var list loginsv1.ListLoginsResponse
	mirjam := on.socket()
	if code, msg := mirjam.Unary(loginsRPC+"ListLogins", &loginsv1.ListLoginsRequest{}, &list); code != 0 || len(list.Students) != 2 {
		t.Fatalf("Mirjam lists %d children: %d %s", len(list.Students), code, msg)
	}
	// Its notices have a topic of their own, so a person chooses how the email about them comes (REQ-CUST-COMM-011).
	var prefs accountv1.GetNotificationPreferencesResponse
	if code, msg := mirjam.Unary("/schulkern.account.v1.AccountService/GetNotificationPreferences", &accountv1.GetNotificationPreferencesRequest{}, &prefs); code != 0 ||
		!slices.ContainsFunc(prefs.Topics, func(x *accountv1.NotificationTopic) bool { return x.Topic == logins.Name }) {
		t.Errorf("the topics to choose a way for: %v, %d %s", prefs.Topics, code, msg)
	}
	secret := personalKey(t, pool, seed.Karin.Email)
	for _, method := range []string{"ListLogins", "GetStudentLogins", "RevealLogin"} {
		req, _ := http.NewRequest(http.MethodPost, on.base+"/api/v1"+loginsRPC+method, strings.NewReader(`{"studentId":"`+list.Students[0].Id+`","serviceId":"`+list.Services[0].Id+`"}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden || !strings.Contains(string(text), `"browser_only"`) {
			t.Errorf("%s: %d %s", method, res.StatusCode, text)
		}
	}
	var entries int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM login_log`).Scan(&entries); err != nil || entries != 0 {
		t.Errorf("%d entries, %v", entries, err)
	}
	http.DefaultClient.CloseIdleConnections()
}
