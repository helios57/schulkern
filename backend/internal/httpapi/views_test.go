package httpapi

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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
	sd := inViews(reg.sd, unguarded, neverRan)
	both := authz.RoleTeacher | authz.RoleGuardian
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: "a", SessionID: "s", Roles: both})
	var refused error
	call := func(req *epochsv1.GetTimetableRequest) authz.Role {
		t.Helper()
		srv.roles = 0
		for _, m := range sd.Methods {
			if m.MethodName != "GetTimetable" {
				continue
			}
			if _, err := m.Handler(srv, ctx, func(in any) error { proto.Merge(in.(proto.Message), req); return nil }, nil); err != nil {
				refused = err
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
	if got := call(&epochsv1.GetTimetableRequest{View: corev1.Role_ROLE_SCHOOL_ADMIN.Enum()}); got != 0 || status.Code(refused) != codes.PermissionDenied {
		t.Errorf("a role she has not: %v, %v", got, refused)
	}
}

// refusing wraps every method of sd with an interceptor of its own, as a wrapper that stops refused calls does: it sees the decoded request
// and answers without the method, or, when it lets the call pass, hands it on.
func refusing(sd *grpc.ServiceDesc, refuse *bool, saw *[]proto.Message) *grpc.ServiceDesc {
	out := *sd
	out.Methods = nil
	for _, m := range sd.Methods {
		out.Methods = append(out.Methods, grpc.MethodDesc{MethodName: m.MethodName, Handler: func(srv any, ctx context.Context, dec func(any) error, outer grpc.UnaryServerInterceptor) (any, error) {
			if !*refuse {
				return m.Handler(srv, ctx, dec, outer)
			}
			return m.Handler(srv, ctx, dec, func(_ context.Context, req any, _ *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
				*saw = append(*saw, req.(proto.Message))
				return nil, status.Error(codes.PermissionDenied, "refused")
			})
		}})
	}
	return &out
}

// A call that another wrapper of the service refuses never runs, whichever of the two is the outer one, and a call it lets pass runs in its
// view: the interceptor inViews is given is not dropped.
func TestInViews_anInterceptorThatRefuses(t *testing.T) {
	var reg oneService
	epochsv1.RegisterTimetableServiceServer(&reg, &seenRoles{})
	both := authz.RoleTeacher | authz.RoleGuardian
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: "a", SessionID: "s", Roles: both})
	req := &epochsv1.GetTimetableRequest{EpochId: "e", View: corev1.Role_ROLE_GUARDIAN.Enum()}
	for name, wrap := range map[string]func(refuse *bool, saw *[]proto.Message) *grpc.ServiceDesc{
		"the refusal outside": func(refuse *bool, saw *[]proto.Message) *grpc.ServiceDesc {
			return refusing(inViews(reg.sd, unguarded, neverRan), refuse, saw)
		},
		"the view outside": func(refuse *bool, saw *[]proto.Message) *grpc.ServiceDesc {
			return inViews(refusing(reg.sd, refuse, saw), unguarded, neverRan)
		},
	} {
		refuse, saw := true, []proto.Message{}
		sd := wrap(&refuse, &saw)
		i := slices.IndexFunc(sd.Methods, func(m grpc.MethodDesc) bool { return m.MethodName == "GetTimetable" })
		call := func() (authz.Role, error) {
			srv := &seenRoles{}
			_, err := sd.Methods[i].Handler(srv, ctx, func(in any) error { proto.Merge(in.(proto.Message), req); return nil }, nil)
			return srv.roles, err
		}
		if ran, err := call(); ran != 0 || status.Convert(err).Message() != "refused" {
			t.Errorf("%s: the method ran as %v, %v", name, ran, err)
		}
		if len(saw) != 1 || !proto.Equal(saw[0], req) {
			t.Errorf("%s: the refusal saw %v", name, saw)
		}
		refuse = false
		if ran, err := call(); ran != authz.RoleGuardian || err != nil {
			t.Errorf("%s: a call that passes ran as %v, %v", name, ran, err)
		}
	}
	// The interceptor of a caller is asked too, and first: also for a view she does not hold.
	asked := 0
	sd := inViews(reg.sd, unguarded, neverRan)
	srv := &seenRoles{}
	i := slices.IndexFunc(sd.Methods, func(m grpc.MethodDesc) bool { return m.MethodName == "GetTimetable" })
	_, err := sd.Methods[i].Handler(srv, ctx, func(in any) error {
		proto.Merge(in.(proto.Message), &epochsv1.GetTimetableRequest{View: corev1.Role_ROLE_SCHOOL_ADMIN.Enum()})
		return nil
	}, func(context.Context, any, *grpc.UnaryServerInfo, grpc.UnaryHandler) (any, error) {
		asked++
		return nil, status.Error(codes.PermissionDenied, "refused")
	})
	if asked != 1 || srv.roles != 0 || status.Convert(err).Message() != "refused" {
		t.Errorf("asked %d times, ran as %v, %v", asked, srv.roles, err)
	}
}

// PROTO-CONTRACTS §4: the key of a command goes with what the command says. The same request again keeps its key, another content has another one, and a
// key that is none is left for the method to refuse.
func TestBindKey(t *testing.T) {
	const key, old = "0198a7c2-1111-7000-8000-000000000001", "0198a7c2-1111-7000-8000-000000000002"
	bound := func(name, key string) string {
		req := &corev1.SaveClassRequest{IdempotencyKey: key, Name: name}
		if err := bindKey(req, func(k string) (bool, error) { return k == old, nil }); err != nil {
			t.Fatal(err)
		}
		return req.IdempotencyKey
	}
	first := bound("3./4. Klasse", key)
	if _, err := uuid.Parse(first); err != nil || first == key {
		t.Fatalf("the key %q: %v", first, err)
	}
	if again := bound("3./4. Klasse", key); again != first {
		t.Errorf("the same request again is another command: %s, %s", first, again)
	}
	if other := bound("5./6. Klasse", key); other == first {
		t.Error("a changed name is answered with the first one")
	}
	if got := bound("3./4. Klasse", "x"); got != "x" {
		t.Errorf("a key that is none became %q", got)
	}
	// A command that ran before the keys were bound is found again under the key as it was sent.
	if got := bound("3./4. Klasse", old); got != old {
		t.Errorf("a repeat across the roll-out runs as %q", got)
	}
	// While nobody can say whether it ran, it does not run: it might be the second time.
	unknown := errors.New("no database")
	if err := bindKey(&corev1.SaveClassRequest{IdempotencyKey: key}, func(string) (bool, error) { return false, unknown }); !errors.Is(err, unknown) {
		t.Errorf("without an answer: %v", err)
	}
	if err := errors.Join(bindKey(&corev1.GetPersonRequest{Id: key}, nil), bindKey("no message", nil)); err != nil {
		t.Error(err)
	}
}
