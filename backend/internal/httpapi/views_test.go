package httpapi

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

type seenRoles struct {
	epochsv1.UnimplementedTimetableServiceServer
	roles authz.Role
}

func (s *seenRoles) GetTimetable(ctx context.Context, _ *epochsv1.GetTimetableRequest) (*epochsv1.GetTimetableResponse, error) {
	p, _ := session.PrincipalFrom(ctx)
	s.roles = p.Roles
	return &epochsv1.GetTimetableResponse{}, nil
}

type oneService struct{ sd *grpc.ServiceDesc }

func (o *oneService) RegisterService(sd *grpc.ServiceDesc, _ any) { o.sd = sd }

// UJ-11.S5: a method runs in the view its request names, called without an interceptor, as wsgrpc and the API call it.
func TestInViews(t *testing.T) {
	var reg oneService
	srv := &seenRoles{}
	epochsv1.RegisterTimetableServiceServer(&reg, srv)
	sd := inViews(reg.sd)
	both := authz.RoleTeacher | authz.RoleGuardian
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: "a", SessionID: "s", Roles: both})
	call := func(req *epochsv1.GetTimetableRequest) authz.Role {
		t.Helper()
		for _, m := range sd.Methods {
			if m.MethodName != "GetTimetable" {
				continue
			}
			if _, err := m.Handler(srv, ctx, func(in any) error { proto.Merge(in.(proto.Message), req); return nil }, nil); err != nil {
				t.Fatal(err)
			}
			return srv.roles
		}
		t.Fatal("no method")
		return 0
	}
	if got := call(&epochsv1.GetTimetableRequest{View: corev1.Role_ROLE_GUARDIAN.Enum()}); got != authz.RoleGuardian {
		t.Errorf("the guardian's view: %v", got)
	}
	if got := call(&epochsv1.GetTimetableRequest{}); got != both {
		t.Errorf("no view: %v", got)
	}
	if got := call(&epochsv1.GetTimetableRequest{View: corev1.Role_ROLE_SCHOOL_ADMIN.Enum()}); got != both {
		t.Errorf("a role she has not: %v", got)
	}
}
