package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

const (
	// RPCPath is where the NgGoRPC socket upgrades, on the shared mux (REALTIME-AND-TRANSPORT §1).
	RPCPath = "/rpc"
	// Subprotocol is the constant the client offers and the server echoes; without the echo
	// Chromium fails the handshake.
	Subprotocol = "nggorpc.v1"
	// TicketPrefix marks the subprotocol that carries the ticket: nggorpc.ticket.<ticket>.
	TicketPrefix = "nggorpc.ticket."
	// PolicyViolation is the close code of a revoked session (1008): the client goes to
	// auth_failed instead of reconnecting (REQ-TECH-SEC-003).
	PolicyViolation = 1008

	// TicketLimit and TicketWindow: at most this many WebSocket tickets per session and minute. A
	// browser needs one per connection attempt.
	TicketLimit  = 30
	TicketWindow = time.Minute
)

// NewRPCServer returns the NgGoRPC server with the full option list of AGENTS.md §5. base is the
// installation's origin: the only one whose pages may open a socket (nil: the request's own host).
// Every call passes the authorization of internal/core/authz first (deny by default). Only a
// call that off reports (a method of a disabled feature, feature.Registry.Unimplemented) is
// answered UNIMPLEMENTED before that, for everyone, as if the service did not exist (ADR-24);
// off may be nil. denied learn of every unary call that authz refuses to a signed-in person, with its request (feature.Registry.Denied); it takes a service registered through Registrar.
func NewRPCServer(base *url.URL, tickets wsgrpc.TicketStore, off func(fullMethod string) bool, denied ...feature.DeniedHandler) *wsgrpc.Server {
	var origins []string
	if base != nil && base.Host != "" {
		origins = []string{base.Scheme + "://" + base.Host}
	}
	if off == nil {
		off = func(string) bool { return false }
	}
	unaryOff := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if off(info.FullMethod) {
			return nil, status.Error(codes.Unimplemented, "the feature is not enabled")
		}
		return handler(ctx, req)
	}
	streamOff := func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if off(info.FullMethod) {
			return status.Error(codes.Unimplemented, "the feature is not enabled")
		}
		return handler(srv, ss)
	}
	// The ticket authenticator of AGENTS.md §5, behind the socket caps (sockets.go).
	sk := &sockets{}
	refused := &refusals{tell: denied}
	srv := wsgrpc.NewServer(wsgrpc.ServerOption{
		AllowedOrigins:       origins,
		Subprotocols:         []string{Subprotocol},
		Authenticate:         sk.admit(wsgrpc.TicketAuthenticator(tickets, TicketPrefix)),
		MaxSendQueueBytes:    512 << 10,
		MaxRecvQueueBytes:    512 << 10,
		MaxPayloadSize:       256 << 10,
		MaxConcurrentStreams: 8,
		StreamWindowBytes:    64 << 10, // = MaxRecvQueueBytes / MaxConcurrentStreams
		WriteTimeout:         30 * time.Second,
		SlowConsumerPolicy:   wsgrpc.SlowConsumerResetStream,
		EnableCompression:    false,
		UnaryInterceptors:    []grpc.UnaryServerInterceptor{unaryOff, authorizeUnary(refused)},
		StreamInterceptors:   []grpc.StreamServerInterceptor{streamOff, authorizeStream(refused)},
	})
	socketsByServer.Store(srv, sk)
	refusalsByServer.Store(srv, refused)
	return srv
}

// rpcHandler is the upgrade route. A handshake that does not offer nggorpc.v1 is refused before
// its ticket is looked at: the server could not echo the constant, and the browser would fail
// the handshake after the ticket was used up.
func rpcHandler(srv *wsgrpc.Server) http.HandlerFunc {
	sk := socketsOf(srv)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !slices.Contains(wsgrpc.OfferedSubprotocols(r.Header), Subprotocol) {
			writeText(w, http.StatusBadRequest, "the subprotocol "+Subprotocol+" must be offered")
			return
		}
		sk.serve(srv, w, r)
	}
}

// principalOf is who the socket of a call belongs to: the claims of its redeemed ticket
// (wsgrpc.PrincipalFromContext).
func principalOf(raw any) (session.Principal, bool) {
	claims, ok := raw.(*wsgrpc.TicketClaims)
	if !ok || claims == nil || claims.SessionID == "" {
		return session.Principal{}, false
	}
	if view, ok := auth.DeviceScope(claims); ok {
		return session.Principal{SessionID: claims.SessionID, Device: view}, true
	}
	return session.Principal{UserID: claims.Subject, SessionID: claims.SessionID, Roles: authz.ParseRoles(claims.Roles)}, true
}

// authorize decides a call: UNAUTHENTICATED without a principal, PERMISSION_DENIED when authz
// does not allow it, also for an RPC without a rule.
func authorize(ctx context.Context, fullMethod string) (context.Context, error) {
	raw, _ := wsgrpc.PrincipalFromContext(ctx)
	return decide(ctx, raw, fullMethod)
}

// decide is authorize for a given principal.
func decide(ctx context.Context, raw any, fullMethod string) (context.Context, error) {
	p, ok := principalOf(raw)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if !authz.AllowRPC(authz.Subject{UserID: p.UserID, Roles: p.Roles, Device: p.Device}, fullMethod) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	return session.WithPrincipal(ctx, p), nil
}

func authorizeUnary(refused *refusals) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		allowed, err := authorize(ctx, info.FullMethod)
		if err != nil {
			raw, _ := wsgrpc.PrincipalFromContext(ctx)
			if p, ok := principalOf(raw); ok {
				refused.refuse(ctx, p, info.FullMethod, err, handler)
			}
			return nil, err
		}
		return handler(allowed, req)
	}
}

func authorizeStream(refused *refusals) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx, err := authorize(ss.Context(), info.FullMethod)
		if err != nil {
			raw, _ := wsgrpc.PrincipalFromContext(ss.Context())
			if p, ok := principalOf(raw); ok {
				refused.refuseStream(srv, ss, p, info.FullMethod, err, handler)
			}
			return err
		}
		return handler(srv, authorizedStream{ServerStream: ss, ctx: ctx})
	}
}

type authorizedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s authorizedStream) Context() context.Context { return s.ctx }

// wsTicket is POST /auth/ws-ticket: a single-use ticket (30 s) for the socket, bound to the
// session of the cookie and its roles (REQ-TECH-SEC-003). It is wrapped in
// http.CrossOriginProtection like every POST (REQ-TECH-SEC-004): a cross-site or same-site
// request gets 403 and no ticket.
func (a *authAPI) wsTicket(w http.ResponseWriter, r *http.Request) {
	id, err := a.authenticate(r.Context(), r)
	switch {
	case errors.Is(err, auth.ErrNoSession):
		a.deviceTicket(w, r)
		return
	case err != nil:
		a.internalError(w, r, "ws-ticket")
		return
	case !authz.Allow(id.Subject(), authz.ActionOwnSession):
		writeJSON(w, http.StatusForbidden, problem{Error: "forbidden"})
		return
	}
	// At most TicketLimit tickets per session and TicketWindow, and none while the session or the
	// installation has no room for another socket: 429, which the client retries with its backoff.
	if d := a.tickets.Take(id.SessionID, TicketLimit, TicketWindow, a.clock.Now()); !d.Allowed {
		writeJSON(w, http.StatusTooManyRequests, struct {
			Error  string `json:"error"`
			NextAt string `json:"next_at"`
		}{"limited", d.FreeAt.Format(time.RFC3339)})
		return
	}
	if a.sockets.full(id.SessionID) {
		writeJSON(w, http.StatusTooManyRequests, problem{Error: "too_many_sockets"})
		return
	}
	ticket, err := a.auth.IssueTicket(r.Context(), id)
	if errors.Is(err, auth.ErrSecondFactorRequired) {
		// A staff session that has not set up or entered its second factor: no socket, no RPC
		// (UJ-01.S3, S9). The page goes to the set-up or the code prompt.
		writeJSON(w, http.StatusForbidden, problem{Error: "second_factor_required"})
		return
	}
	if errors.Is(err, auth.ErrNoSession) {
		// The session ended, ran out or its account was locked since the request was authenticated.
		writeJSON(w, http.StatusUnauthorized, problem{Error: "no_session"})
		return
	}
	if err != nil {
		a.internalError(w, r, "ws-ticket")
		return
	}
	// The ticket says whose it is: a page of another account does not use it.
	writeJSON(w, http.StatusOK, struct {
		Ticket string `json:"ticket"`
		User   string `json:"user"`
	}{ticket, id.UserID})
}

// CloseSession closes the sockets of a session with 1008 (sign-out; later role changes).
func CloseSession(srv *wsgrpc.Server, sessionID string) int {
	return srv.CloseConnectionsWhere(func(info wsgrpc.ConnectionInfo) bool {
		claims, ok := info.Principal.(*wsgrpc.TicketClaims)
		return ok && claims.SessionID == sessionID
	}, PolicyViolation, "session ended")
}
