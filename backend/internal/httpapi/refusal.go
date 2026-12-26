package httpapi

import (
	"context"
	"sync"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// refusals tell a feature which call authz refused and whom it was about (feature.DeniedHandler: the health tier logs a refused access,
// REQ-CUST-GOV-005). NgGoRPC decodes a request only inside the handler of its method, after the interceptors, so a refused call is handed to
// the handler with a mark, and the handler reads the request and stops there: the service never sees the call. Only a method that was registered
// through Registrar does so; a refused call to any other one goes nowhere.
type refusals struct {
	tell    []feature.DeniedHandler
	methods sync.Map // full method names of the wrapped handlers
}

// refusalsByServer finds the refusals of an NgGoRPC server built by NewRPCServer.
var refusalsByServer sync.Map // *wsgrpc.Server → *refusals

type refusedKey struct{}

// refusedCall is the mark of a call that authz refused.
type refusedCall struct {
	principal session.Principal
	method    string
	err       error
}

// refuse reads the request of a refused call through handler and tells the features. The answer stays the refusal.
func (r *refusals) refuse(ctx context.Context, p session.Principal, method string, err error, handler grpc.UnaryHandler) {
	if _, wrapped := r.methods.Load(method); !wrapped || p.Roles == 0 {
		return
	}
	_, _ = handler(context.WithValue(ctx, refusedKey{}, &refusedCall{principal: p, method: method, err: err}), nil)
}

// refuseStream is refuse for a call that answers with a stream: the handler reads the request first and ends with the refusal.
func (r *refusals) refuseStream(srv any, ss grpc.ServerStream, p session.Principal, method string, err error, handler grpc.StreamHandler) {
	if len(r.tell) == 0 || p.Roles == 0 {
		return
	}
	_ = handler(srv, &refusedStream{ServerStream: ss, got: func(req any) {
		for _, h := range r.tell {
			h(ss.Context(), p, method, req)
		}
	}, err: err})
}

type refusedStream struct {
	grpc.ServerStream
	got func(req any)
	err error
}

// RecvMsg reads the request, tells whom it was about and refuses it, so the service never sees the call.
func (s *refusedStream) RecvMsg(m any) error {
	if err := s.ServerStream.RecvMsg(m); err != nil {
		return err
	}
	s.got(m)
	return s.err
}

// wrap returns sd with handlers that stop after the request of a refused call.
func (r *refusals) wrap(sd *grpc.ServiceDesc) *grpc.ServiceDesc {
	out := *sd
	out.Methods = make([]grpc.MethodDesc, len(sd.Methods))
	for i, m := range sd.Methods {
		r.methods.Store("/"+sd.ServiceName+"/"+m.MethodName, true)
		out.Methods[i] = grpc.MethodDesc{MethodName: m.MethodName, Handler: func(srv any, ctx context.Context, dec func(any) error, next grpc.UnaryServerInterceptor) (any, error) {
			if c, ok := ctx.Value(refusedKey{}).(*refusedCall); ok {
				return readRequest(ctx, m, srv, dec, func(req any) {
					for _, h := range r.tell {
						h(ctx, c.principal, c.method, req)
					}
				}, c.err)
			}
			return m.Handler(srv, ctx, dec, next)
		}}
	}
	return &out
}

// readRequest runs the generated handler of a method only as far as the decoded request: its interceptor gets it and answers err.
func readRequest(ctx context.Context, m grpc.MethodDesc, srv any, dec func(any) error, got func(req any), err error) (any, error) {
	return m.Handler(srv, ctx, dec, func(_ context.Context, req any, _ *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		got(req)
		return nil, err
	})
}

func refusalsOf(srv *wsgrpc.Server) *refusals {
	r, _ := refusalsByServer.Load(srv)
	if r == nil {
		return nil
	}
	return r.(*refusals)
}
