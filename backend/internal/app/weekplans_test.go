package app

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const weekPlansRPC = "/schulkern.weekplans.v1.WeekPlanService/"

// The feature weekplans through the whole wiring (issue #518): off, every call is UNIMPLEMENTED and nobody has the entry in the menu; on, a guardian without
// a plan has an empty page, and a personal API key of the school admin reaches none of the calls.
//
// @UJ-16.E103
func TestWeekPlans_offAndNeverThroughAKey(t *testing.T) {
	pool := testfx.NewPool(t)
	who := func(socket *testfx.RPC) *corev1.WhoAmIResponse {
		var me corev1.WhoAmIResponse
		if code, msg := socket.Unary("/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &me); code != 0 {
			t.Fatalf("WhoAmI: %d %s", code, msg)
		}
		return &me
	}
	off := startInstallation(t, pool, nil, nil)
	before := off.socket()
	for _, method := range []string{"ListWeekPlans", "GetWeekPlans"} {
		if code, _ := before.Unary(weekPlansRPC+method, &weekplansv1.GetWeekPlansRequest{}, &weekplansv1.GetWeekPlansResponse{}); code != int(codes.Unimplemented) {
			t.Fatalf("weekplans is off and %s answers %d, want UNIMPLEMENTED", method, code)
		}
	}
	if who(before).WeekPlans {
		t.Error("weekplans is off and stands in a menu")
	}
	off.stop()
	on := startInstallation(t, pool, []string{weekplans.Name}, nil)
	mirjam := on.socket()
	var mine weekplansv1.GetWeekPlansResponse
	if code, msg := mirjam.Unary(weekPlansRPC+"GetWeekPlans", &weekplansv1.GetWeekPlansRequest{}, &mine); code != 0 || len(mine.Children) != 2 || mine.Plan != nil {
		t.Fatalf("Mirjam's page: %d %s %v", code, msg, &mine)
	}
	if who(mirjam).WeekPlans {
		t.Error("no level works with week plans, and a guardian has the entry")
	}
	secret := personalKey(t, pool, seed.Karin.Email)
	for _, method := range []string{"ListWeekPlans", "GetWeekPlans", "SaveWeekPlan"} {
		req, _ := http.NewRequest(http.MethodPost, on.base+"/api/v1"+weekPlansRPC+method, strings.NewReader(`{}`))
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
	http.DefaultClient.CloseIdleConnections()
}
