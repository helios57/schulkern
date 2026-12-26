package httpapi

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// reached notes the calls that reach a service: who, in which roles, about whom.
type reached struct{ ran []string }

func (x *reached) note(ctx context.Context, student string) {
	p, _ := session.PrincipalFrom(ctx)
	x.ran = append(x.ran, p.UserID+" "+strings.Join(p.Roles.Names(), "+")+" "+student)
}

type profiles struct {
	healthv1.UnimplementedHealthServiceServer
	*reached
}

func (s profiles) GetHealthProfile(ctx context.Context, req *healthv1.GetHealthProfileRequest) (*healthv1.GetHealthProfileResponse, error) {
	s.note(ctx, req.GetStudentId())
	return &healthv1.GetHealthProfileResponse{}, nil
}

type contactLists struct {
	corev1.UnimplementedEmergencyContactServiceServer
	*reached
}

func (s contactLists) ListEmergencyContacts(ctx context.Context, req *corev1.ListEmergencyContactsRequest) (*corev1.ListEmergencyContactsResponse, error) {
	s.note(ctx, req.GetStudentId())
	return &corev1.ListEmergencyContactsResponse{}, nil
}

type files struct {
	corev1.UnimplementedDocumentServiceServer
	*reached
}

func (s files) OpenDocument(req *corev1.OpenDocumentRequest, stream grpc.ServerStreamingServer[corev1.OpenDocumentResponse]) error {
	s.note(stream.Context(), req.GetStudentId())
	return nil
}

// wrapped registers a service with the handlers that do makes of its own.
type wrapped struct {
	grpc.ServiceRegistrar
	do func(*grpc.ServiceDesc) *grpc.ServiceDesc
}

func (w wrapped) RegisterService(sd *grpc.ServiceDesc, ss any) {
	w.ServiceRegistrar.RegisterService(w.do(sd), ss)
}

// Step UJ-06.E20 (Go): a call that authz refuses never runs, and the feature learns who asked for what about whom, once; a call that is allowed runs once, in the view it names,
// and tells nobody. The handlers are wrapped twice, for the refusals and for the view: it holds as the installation registers them and in either order.
func TestRegistrar_aRefusedCallNeverRunsAndIsTold(t *testing.T) {
	t.Parallel()
	const (
		profile  = "/schulkern.health.v1.HealthService/GetHealthProfile"
		contacts = "/schulkern.core.v1.EmergencyContactService/ListEmergencyContacts"
		file     = "/schulkern.core.v1.DocumentService/OpenDocument"
		leo      = "0190a000-0000-7000-8000-000000000001"
	)
	for name, registrar := range map[string]func(srv *wsgrpc.Server) grpc.ServiceRegistrar{
		"Registrar": func(srv *wsgrpc.Server) grpc.ServiceRegistrar {
			return Registrar(srv, NewAPI(nil, clocktest.NewFakeClock(testfx.FixtureStart()), slog.New(slog.DiscardHandler), nil), nil, nil)
		},
		"the view outside": func(srv *wsgrpc.Server) grpc.ServiceRegistrar {
			return wrapped{srv, func(sd *grpc.ServiceDesc) *grpc.ServiceDesc {
				return inViews(refusalsOf(srv).wrap(sd), unguarded, neverRan)
			}}
		},
		"the refusals outside": func(srv *wsgrpc.Server) grpc.ServiceRegistrar {
			return wrapped{srv, func(sd *grpc.ServiceDesc) *grpc.ServiceDesc {
				return refusalsOf(srv).wrap(inViews(sd, unguarded, neverRan))
			}}
		},
	} {
		var told []string
		srv := NewRPCServer(nil, nil, nil, func(_ context.Context, p session.Principal, m string, req any) {
			told = append(told, p.UserID+" "+m+" "+req.(interface{ GetStudentId() string }).GetStudentId())
		})
		got := &reached{}
		healthv1.RegisterHealthServiceServer(registrar(srv), profiles{reached: got})
		corev1.RegisterEmergencyContactServiceServer(registrar(srv), contactLists{reached: got})
		corev1.RegisterDocumentServiceServer(registrar(srv), files{reached: got})
		for _, tc := range []struct {
			roles, method string
			req, res      proto.Message
			code          codes.Code
			ran, told     []string
		}{
			{"FINANCE_ADMIN", profile, &healthv1.GetHealthProfileRequest{StudentId: leo}, &healthv1.GetHealthProfileResponse{}, codes.PermissionDenied, nil, []string{"u " + profile + " " + leo}},
			{"GUARDIAN", profile, &healthv1.GetHealthProfileRequest{StudentId: leo}, &healthv1.GetHealthProfileResponse{}, codes.OK, []string{"u GUARDIAN " + leo}, nil},
			{"KITCHEN_STAFF", contacts, &corev1.ListEmergencyContactsRequest{StudentId: leo, View: corev1.Role_ROLE_GUARDIAN.Enum()}, &corev1.ListEmergencyContactsResponse{}, codes.PermissionDenied, nil, []string{"u " + contacts + " " + leo}},
			{"GUARDIAN TEACHER", contacts, &corev1.ListEmergencyContactsRequest{StudentId: leo, View: corev1.Role_ROLE_TEACHER.Enum()}, &corev1.ListEmergencyContactsResponse{}, codes.OK, []string{"u TEACHER " + leo}, nil},
			{"TEACHER", contacts, &corev1.ListEmergencyContactsRequest{StudentId: leo, View: corev1.Role_ROLE_GUARDIAN.Enum()}, &corev1.ListEmergencyContactsResponse{}, codes.PermissionDenied, nil, nil},
			// A call that answers with a stream is refused and told in the same way.
			{"STUDENT_OS", file, &corev1.OpenDocumentRequest{StudentId: leo}, &corev1.OpenDocumentResponse{}, codes.PermissionDenied, nil, []string{"u " + file + " " + leo}},
			{"GUARDIAN", file, &corev1.OpenDocumentRequest{StudentId: leo}, &corev1.OpenDocumentResponse{}, codes.OK, []string{"u GUARDIAN " + leo}, nil},
		} {
			got.ran, told = nil, nil
			rpc, disconnect := testfx.ServePipe(t, srv, &wsgrpc.TicketClaims{Subject: "u", SessionID: "s", Roles: strings.Fields(tc.roles)})
			code, msg := rpc.Unary(tc.method, tc.req, tc.res)
			disconnect()
			if codes.Code(code) != tc.code || !slices.Equal(got.ran, tc.ran) || !slices.Equal(told, tc.told) {
				t.Errorf("%s: %s: %d %s, ran %q, told %q; want %s, %q, %q", name, tc.roles, code, msg, got.ran, told, tc.code, tc.ran, tc.told)
			}
		}
	}
}
