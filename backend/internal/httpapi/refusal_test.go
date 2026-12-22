package httpapi

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// profiles counts the calls that reach the service.
type profiles struct {
	healthv1.UnimplementedHealthServiceServer
	ran []string
}

func (s *profiles) GetHealthProfile(ctx context.Context, req *healthv1.GetHealthProfileRequest) (*healthv1.GetHealthProfileResponse, error) {
	p, _ := session.PrincipalFrom(ctx)
	s.ran = append(s.ran, p.UserID+" "+req.GetStudentId())
	return &healthv1.GetHealthProfileResponse{}, nil
}

// Step UJ-06.E20 (Go): a call that authz refuses never runs, and the feature learns who asked for what about whom, once, also with everything else
// that Registrar puts around the handlers; a call that is allowed runs once and tells nobody.
func TestRegistrar_aRefusedCallNeverRunsAndIsTold(t *testing.T) {
	t.Parallel()
	const method, leo = "/schulkern.health.v1.HealthService/GetHealthProfile", "0190a000-0000-7000-8000-000000000001"
	var told []string
	srv := NewRPCServer(nil, nil, nil, func(_ context.Context, p session.Principal, m string, req any) {
		told = append(told, p.UserID+" "+m+" "+req.(*healthv1.GetHealthProfileRequest).GetStudentId())
	})
	svc := &profiles{}
	healthv1.RegisterHealthServiceServer(Registrar(srv, NewAPI(nil, clocktest.NewFakeClock(testfx.FixtureStart()), slog.New(slog.DiscardHandler), nil)), svc)
	for _, tc := range []struct {
		role      string
		code      codes.Code
		ran, told []string
	}{
		{"FINANCE_ADMIN", codes.PermissionDenied, nil, []string{"u " + method + " " + leo}},
		{"GUARDIAN", codes.OK, []string{"u " + leo}, nil},
	} {
		svc.ran, told = nil, nil
		rpc, disconnect := testfx.ServePipe(t, srv, &wsgrpc.TicketClaims{Subject: "u", SessionID: "s", Roles: []string{tc.role}})
		code, msg := rpc.Unary(method, &healthv1.GetHealthProfileRequest{StudentId: leo}, &healthv1.GetHealthProfileResponse{})
		disconnect()
		if codes.Code(code) != tc.code {
			t.Errorf("%s: %d %s, want %s", tc.role, code, msg, tc.code)
		}
		if !slices.Equal(svc.ran, tc.ran) {
			t.Errorf("%s: the service ran %q, want %q", tc.role, svc.ran, tc.ran)
		}
		if !slices.Equal(told, tc.told) {
			t.Errorf("%s: told %q, want %q", tc.role, told, tc.told)
		}
	}
}
