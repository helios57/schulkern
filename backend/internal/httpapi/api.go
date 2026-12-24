package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"uuid"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// The JSON API (slice 1D.20; REQ-TECH-RPC-014, REQ-TECH-SEC-014, ADR-29, API-AND-MCP): every unary RPC is also
// POST /api/v1/{package.Service}/{Method} with a personal key, protojson in and out. The registered service runs
// through the same chain as over the socket (feature switch, authz, the service); there is no handler per RPC.

const (
	// APIPrefix is where the JSON API answers.
	APIPrefix = "/api/v1/"
	// APIMaxBody is the largest JSON body; APIMaxMessage the largest request as Protobuf (MaxPayloadSize of wsgrpc).
	APIMaxBody    = 512 << 10
	APIMaxMessage = 256 << 10
	// APIRate and APIBurst are the rate limit per key: calls per second, and the calls at once.
	APIRate  = 20
	APIBurst = 40
	// apiChannel is what the last use of a key names for this transport.
	apiChannel = "api"
)

// APIKeys is what the API needs from the session engine (internal/core/auth).
type APIKeys interface {
	AuthenticateAPIKey(ctx context.Context, key, channel string) (auth.APIIdentity, error)
	RecordAPICall(ctx context.Context, userID string, roles authz.Role, method, code string) error
	APIAccessSetting(ctx context.Context) (string, error)
	// ForgetCommand removes the stored answer of a command key: the throwaway key of a dry run.
	ForgetCommand(ctx context.Context, key string) error
}

// accessCache keeps the school's API access in memory for accessFor; AccessChanged forgets it.
type accessCache struct {
	mu     sync.Mutex
	value  string
	readAt time.Time
	fresh  bool
}

// AccessChanged forgets the kept API access: the settings call it after a change commits.
func (a *API) AccessChanged() {
	a.access.mu.Lock()
	a.access.fresh = false
	a.access.mu.Unlock()
}

// accessOff reports whether the school's API access is off, from memory or the database.
func (a *API) accessOff(ctx context.Context, now time.Time) (bool, error) {
	a.access.mu.Lock()
	defer a.access.mu.Unlock()
	if !a.access.fresh || now.Sub(a.access.readAt) >= accessFor || now.Before(a.access.readAt) {
		v, err := a.keys.APIAccessSetting(ctx)
		if err != nil {
			return false, err
		}
		a.access.value, a.access.readAt, a.access.fresh = v, now, true
	}
	return a.access.value == auth.APIAccessOff, nil
}

type apiMethod struct {
	desc *grpc.MethodDesc
	srv  any
}

// API serves the JSON API. It is a grpc.ServiceRegistrar: Registrar hands every service to it and to wsgrpc.
type API struct {
	keys    APIKeys
	clock   clock.Clock
	log     *slog.Logger
	off     func(fullMethod string) bool
	denied  []feature.DeniedHandler
	limiter keyBuckets
	// people is the rate per person, inFlight the calls under way per key and in all.
	people   keyBuckets
	inFlight callsInFlight
	// timeout is the time limit of a call (APICallTimeout; a test sets a shorter one).
	timeout time.Duration
	// bodyReads counts the bodies read at once (by person), lookups the keys looked up at once; access keeps the
	// school's setting.
	bodyReads, lookups callsInFlight
	access             accessCache
	// unknownKeys limits the authentications of keys the API has not seen succeed lately (known); rows collapses
	// the fallback rows of the trail.
	unknownKeys keyBuckets
	known       knownKeys
	rows        refusalRows

	mu      sync.RWMutex
	methods map[string]apiMethod
	streams map[string]bool
	// build is what the MCP server reports as its version (SetBuild).
	build string
}

// NewAPI returns the API. off reports the methods of a disabled feature (feature.Registry.Unimplemented), as for
// NewRPCServer; nil means none. denied learn of every call that a key may not make, like those of NewRPCServer.
func NewAPI(keys APIKeys, c clock.Clock, log *slog.Logger, off func(fullMethod string) bool, denied ...feature.DeniedHandler) *API {
	if off == nil {
		off = func(string) bool { return false }
	}
	return &API{keys: keys, clock: c, log: log, off: off, denied: denied, methods: map[string]apiMethod{}, streams: map[string]bool{},
		unknownKeys: keyBuckets{rate: unknownRate, burst: unknownBurst}, timeout: APICallTimeout,
		bodyReads: callsInFlight{maxTotal: APIBodyReads, maxKey: APIPersonBodyReads},
		lookups:   callsInFlight{maxTotal: APILookups, maxKey: APILookups}}
}

// RegisterService records the unary methods of a service (a streaming one is not in the API).
func (a *API) RegisterService(sd *grpc.ServiceDesc, ss any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range sd.Methods {
		m := &sd.Methods[i]
		a.methods["/"+sd.ServiceName+"/"+m.MethodName] = apiMethod{desc: m, srv: ss}
	}
	for i := range sd.Streams {
		a.streams["/"+sd.ServiceName+"/"+sd.Streams[i].StreamName] = true
	}
}

// Guard is asked before a unary method runs, once its request is decoded and the caller's roles allow the RPC: it returns the context the method
// runs in, or the refusal.
type Guard func(ctx context.Context, fullMethod string, req any) (context.Context, error)

// Ran reports whether a command of the caller is kept under a key as she sent it, from before the keys were bound to the content (bindKey).
type Ran func(ctx context.Context, key string) (bool, error)

// Registrar registers every service with the socket's server and with the API, so a new RPC is in both, behind the guard (nil: none).
func Registrar(ws *wsgrpc.Server, api *API, guard Guard, ran Ran) grpc.ServiceRegistrar {
	if guard == nil {
		guard = unguarded
	}
	if ran == nil {
		ran = neverRan
	}
	return both{ws, api, guard, ran}
}

func unguarded(ctx context.Context, _ string, _ any) (context.Context, error) { return ctx, nil }

func neverRan(context.Context, string) (bool, error) { return false, nil }

type both struct {
	ws    *wsgrpc.Server
	api   *API
	guard Guard
	ran   Ran
}

func (b both) RegisterService(sd *grpc.ServiceDesc, ss any) {
	told := sd
	if r := refusalsOf(b.ws); r != nil && len(r.tell) > 0 {
		told = r.wrap(sd)
	}
	sd = inViews(sd, b.guard, b.ran)
	b.ws.RegisterService(inViews(told, b.guard, b.ran), ss)
	b.api.RegisterService(sd, ss)
}

// inViews is sd with every unary method run in the view its request names (session.WithView) and behind the guard. The interceptors of wsgrpc run before the
// request is decoded, so the method's own one does it. An interceptor the caller passes runs first and decides whether the method runs at
// all, so it does not matter which wrapper of a service is the outer one.
func inViews(sd *grpc.ServiceDesc, guard Guard, ran Ran) *grpc.ServiceDesc {
	out := *sd
	out.Methods = slices.Clone(sd.Methods)
	for i, m := range sd.Methods {
		out.Methods[i].Handler = func(srv any, ctx context.Context, dec func(any) error, outer grpc.UnaryServerInterceptor) (any, error) {
			return m.Handler(srv, ctx, dec, func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
				inView := func(ctx context.Context, req any) (any, error) {
					ctx, err := session.WithView(ctx, req)
					if err != nil {
						return nil, err
					}
					if ctx, err = guard(ctx, info.FullMethod, req); err != nil {
						return nil, err
					}
					if err := bindKey(req, func(key string) (bool, error) { return ran(ctx, key) }); err != nil {
						return nil, status.Error(codes.Internal, "internal")
					}
					return handler(ctx, req)
				}
				if outer == nil {
					return inView(ctx, req)
				}
				return outer(ctx, req, info, inView)
			})
		}
	}
	out.Streams = slices.Clone(sd.Streams)
	for i, st := range sd.Streams {
		out.Streams[i].Handler = func(srv any, stream grpc.ServerStream) error {
			return st.Handler(srv, &guardedStream{ServerStream: stream, ctx: stream.Context(), method: "/" + sd.ServiceName + "/" + st.StreamName, guard: guard})
		}
	}
	return &out
}

// bindKey binds the idempotency key of a command to everything else the command says (PROTO-CONTRACTS §4): the same request again is the same command,
// and one with the same key and another content is another one. So a form that keeps its key after a change is never answered with what it said
// before. A key that is no UUID stays as it is, for the method to refuse, and so does one under which a command ran before the keys were bound: a repeat
// of it across that roll-out gets its answer and does nothing twice. While nobody can say whether one ran, the command is refused: it might run twice.
func bindKey(req any, ran func(key string) (bool, error)) error {
	m, ok := req.(proto.Message)
	if !ok {
		return nil
	}
	r := m.ProtoReflect()
	fd := r.Descriptor().Fields().ByName("idempotency_key")
	if fd == nil || fd.Kind() != protoreflect.StringKind {
		return nil
	}
	if _, err := uuid.Parse(r.Get(fd).String()); err != nil {
		return nil
	}
	if before, err := ran(r.Get(fd).String()); err != nil || before {
		return err
	}
	content, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(content)
	id := uuid.UUID(sum[:16])
	id[6], id[8] = id[6]&0x0f|0x80, id[8]&0x3f|0x80 // version 8: made from a hash
	r.Set(fd, protoreflect.ValueOfString(id.String()))
	return nil
}

// guardedStream asks the guard about the request of a stream, as inViews does for a unary call; the method takes its context after it.
type guardedStream struct {
	grpc.ServerStream
	ctx    context.Context
	method string
	guard  Guard
}

func (s *guardedStream) Context() context.Context { return s.ctx }

func (s *guardedStream) RecvMsg(m any) error {
	if err := s.ServerStream.RecvMsg(m); err != nil {
		return err
	}
	ctx, err := s.guard(s.ctx, s.method, m)
	if err == nil {
		s.ctx = ctx
	}
	return err
}

// apiError is the JSON form of an error (API-AND-MCP §2).
type apiError struct {
	Code       string   `json:"code"`
	Reason     string   `json:"reason"`
	Message    string   `json:"message"`
	NextStep   string   `json:"next_step,omitempty"`
	Fields     []string `json:"fields"`
	RetryAfter int      `json:"retry_after,omitempty"`
}

// httpStatus maps a gRPC code to the HTTP status of the API (API-AND-MCP §2).
func httpStatus(c codes.Code) int {
	switch c {
	case codes.OK:
		return http.StatusOK
	case codes.InvalidArgument, codes.OutOfRange:
		return http.StatusBadRequest
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	case codes.PermissionDenied:
		return http.StatusForbidden
	case codes.NotFound:
		return http.StatusNotFound
	case codes.AlreadyExists, codes.Aborted:
		return http.StatusConflict
	case codes.FailedPrecondition:
		return http.StatusPreconditionFailed
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests
	case codes.Canceled:
		return 499
	case codes.Unimplemented:
		return http.StatusNotImplemented
	case codes.Unavailable:
		return http.StatusServiceUnavailable
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout
	}
	return http.StatusInternalServerError
}

// codeName is the name of a gRPC code as the API writes it: PERMISSION_DENIED.
func codeName(c codes.Code) string {
	switch c {
	case codes.Canceled:
		return "CANCELLED"
	case codes.OK:
		return "OK"
	}
	var b strings.Builder
	for i, r := range c.String() {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

// messages are the English sentences per code; nextSteps the way forward of the API's own reasons.
var messages = map[codes.Code]string{
	codes.InvalidArgument:    "The request has a value to correct.",
	codes.OutOfRange:         "A value is out of range.",
	codes.Unauthenticated:    "The API key is missing or not valid (unknown, revoked or expired, or its account is locked).",
	codes.PermissionDenied:   "The key's person may not do this.",
	codes.NotFound:           "Not found.",
	codes.AlreadyExists:      "It exists already.",
	codes.Aborted:            "Something changed meanwhile: read it again and retry.",
	codes.FailedPrecondition: "A precondition does not hold.",
	codes.ResourceExhausted:  "Too many calls or too large a request.",
	codes.Unimplemented:      "The feature is not enabled in this installation.",
	codes.Unavailable:        "The server is not available; retry later.",
	codes.DeadlineExceeded:   "The call took too long.",
	codes.Internal:           "Internal error.",
	codes.Canceled:           "The call was cancelled.",
}

var nextSteps = map[string]string{
	"step_up_required": "Do this in the browser: Schulkern asks for the second factor there.",
	"browser_only":     "Do this in the browser: it never goes through an API key.",
	"read_only_key":    "Use a key with the mode \"read and change\" (Konto > API-Zugang).",
	"api_disabled":     "The school admin switches the API access on under Einstellungen > API-Zugang.",
	"idempotency_key":  "Send a UUID as the header Idempotency-Key or as idempotency_key in the body.",
	"rate_limited":     "Wait retry_after seconds, then retry.",
	"body_too_large":   "Send a smaller request: at most 512 KiB of JSON and 256 KiB as Protobuf.",
	"answer_too_large": "The call has run. Ask for less next time: narrow the request (a shorter period, one class or one student, a smaller page). A call that changes something has made its change: check it with a read, and do not repeat it.",
}

// reasonPattern is the form of a reason the API answers: a key and at most a count ("plan_confirmed",
// "grid_in_use:3").
var reasonPattern = regexp.MustCompile(`^[a-z0-9_]+(:[0-9]+)?$`)

// reasonOf is the key of a status message in lower case ("STEP_UP_REQUIRED" → "step_up_required"); "" for
// anything else: a sentence, or a key that carries a name ("grid_overlap:<name>"), which the message keeps.
func reasonOf(msg string) string {
	if r := strings.ToLower(msg); reasonPattern.MatchString(r) {
		return r
	}
	return ""
}

// fieldOf names the field of an INVALID_ARGUMENT reason ("name", "level_name:2" → "level_name").
func fieldOf(reason string) []string {
	head, _, _ := strings.Cut(reason, ":")
	for _, r := range head {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return []string{}
		}
	}
	if head == "" {
		return []string{}
	}
	return []string{head}
}

// writeAPIError writes err as the JSON of the API.
func writeAPIError(w http.ResponseWriter, err error) {
	st, _ := status.FromError(err)
	writeAPIStatus(w, httpStatus(st.Code()), st.Code(), st.Message(), 0)
}

func writeAPIStatus(w http.ResponseWriter, httpCode int, c codes.Code, msg string, retryAfter int) {
	reason := reasonOf(msg)
	if c == codes.Internal || c == codes.Unknown || c == codes.DataLoss {
		// Never the text of an internal error: it may come from the database or a library.
		reason, msg = "internal", ""
	}
	e := apiError{Code: codeName(c), Reason: reason, Message: messages[c], NextStep: nextSteps[reason], Fields: []string{}, RetryAfter: retryAfter}
	if e.Message == "" {
		e.Message = "Error."
	}
	if reason == "" {
		e.Message = msg // a sentence of the service (never a body, a name or a reason of a person)
		if msg == "" {
			e.Message = messages[c]
		}
	}
	if c == codes.InvalidArgument {
		e.Fields = fieldOf(reason)
	}
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	if httpCode == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer") // RFC 9110 §11.6.1; MCP clients read it
	}
	writeJSON(w, httpCode, e)
}

// writeAnswerTooLarge answers a call whose answer is larger than APIMaxAnswer: not INTERNAL (the call went through and
// may have changed something), but RESOURCE_EXHAUSTED "answer_too_large" with the way forward.
func writeAnswerTooLarge(w http.ResponseWriter) {
	writeAPIStatus(w, http.StatusUnprocessableEntity, codes.ResourceExhausted, "answer_too_large", 0)
}

// errDecode is the error of a body that is not the request as JSON.
var errDecode = status.Error(codes.InvalidArgument, "body")

// serve is POST /api/v1/{service}/{method}.
func (a *API) serve(w http.ResponseWriter, r *http.Request) {
	fullMethod := "/" + r.PathValue("service") + "/" + r.PathValue("method")
	a.begin(w, r, apiChannel, func(ctx context.Context, id auth.APIIdentity, hash [32]byte, body []byte) {
		// 8. The call inside its slots (per key, per person, in all), its answer buffered; 9. the answer is written after
		// the slots are left, so a client that does not read it holds none.
		out := &bufferedResponse{header: http.Header{}}
		a.slotted(ctx, out, hash, id, fullMethod, body)
		if out.status == 0 || out.overflow {
			// Nothing written, or an answer larger than APIMaxAnswer: never a half answer.
			if out.overflow {
				a.log.Error("api: an answer is too large", "method", fullMethod, "class", "size")
				writeAnswerTooLarge(w)
				return
			}
			writeAPIStatus(w, http.StatusInternalServerError, codes.Internal, "internal", 0)
			return
		}
		for k, v := range out.header {
			w.Header()[k] = v
		}
		w.WriteHeader(out.status)
		_, _ = w.Write(out.body.Bytes())
	})
}

// begin is what every call with a key does before its own work (POST /api/v1 and POST /mcp): the time limit, the key
// (authenticateKey, which writes the last use with the channel), the body and the person's rate. It writes the answer
// and returns when the call stops there; else it runs handle within the time limit.
func (a *API) begin(w http.ResponseWriter, r *http.Request, channel string, handle func(ctx context.Context, id auth.APIIdentity, hash [32]byte, body []byte)) {
	w.Header().Set("Cache-Control", "no-store")
	// The whole call has one time limit for its I/O (AGENTS.md §5), set before any answer: the connection reads the
	// body and writes the answer within it, and the service runs within it. The deadlines are cleared at the end,
	// so a kept-alive connection serves its next request.
	ctx, cancel := context.WithTimeout(r.Context(), a.timeout)
	defer cancel()
	ctx = context.WithValue(ctx, channelKey{}, channel)
	rc := http.NewResponseController(w)
	if deadline, ok := ctx.Deadline(); ok {
		_ = rc.SetReadDeadline(deadline) // ErrNotSupported only where no connection is underneath (tests)
		_ = rc.SetWriteDeadline(deadline)
	}
	// An answer before the body was read in full closes the connection (the server would otherwise read the rest to
	// keep it alive, past the time limit); once the body is read, the connection is kept and its deadlines are cleared
	// at the end, so it serves its next request.
	w.Header().Set("Connection", "close")
	bodyRead := false
	defer func() {
		if bodyRead {
			_ = rc.SetReadDeadline(time.Time{})
			_ = rc.SetWriteDeadline(time.Time{})
		}
	}()
	now := a.clock.Now()

	id, hash, ok := a.authenticateKey(ctx, w, r, now, true, channel)
	if !ok {
		return
	}
	// 6. The body, read within the time limit by an authenticated person only, at most APIPersonBodyReads of hers and
	// APIBodyReads in all at once: slow bodies never fill the memory, and nobody without a key holds a read.
	person := sha256.Sum256([]byte(id.UserID))
	if !a.bodyReads.enter(person) {
		writeAPIStatus(w, http.StatusTooManyRequests, codes.ResourceExhausted, "busy", 1)
		return
	}
	body, err := a.readBody(w, r, person)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeAPIStatus(w, http.StatusRequestEntityTooLarge, codes.ResourceExhausted, "body_too_large", 0)
		return
	case errors.Is(err, os.ErrDeadlineExceeded) || ctx.Err() != nil:
		writeAPIStatus(w, http.StatusRequestTimeout, codes.DeadlineExceeded, "body_timeout", 0)
		return
	case err != nil:
		writeAPIStatus(w, http.StatusBadRequest, codes.InvalidArgument, "body", 0)
		return
	}
	bodyRead = true
	w.Header().Del("Connection")
	// 7. The person's rate, whatever key she uses (she may hold up to ten).
	if wait := a.people.take(id.UserID, now); wait > 0 {
		writeAPIStatus(w, http.StatusTooManyRequests, codes.ResourceExhausted, "rate_limited", wait)
		return
	}
	handle(ctx, id, hash, body)
}

// readBody reads the body within a slot of the person, which is left when the function returns, a panic included.
func (a *API) readBody(w http.ResponseWriter, r *http.Request, person [32]byte) ([]byte, error) {
	defer a.bodyReads.leave(person)
	return io.ReadAll(http.MaxBytesReader(w, r.Body, APIMaxBody))
}

// lookupKey looks the key up within a lookup slot, which is left when the function returns, a panic included.
func (a *API) lookupKey(ctx context.Context, secret, channel string) (auth.APIIdentity, error) {
	defer a.lookups.leave(lookupSlot)
	return a.keys.AuthenticateAPIKey(ctx, secret, channel)
}

// authenticateKey is what every call with a key does before it reads anything: the access off, the length announced (a
// call with a body only), the shape of the header and of the key, the buckets of unknown keys and of the key, and the
// lookup. It writes the answer and reports false when the call stops here.
func (a *API) authenticateKey(ctx context.Context, w http.ResponseWriter, r *http.Request, now time.Time, body bool, channel string) (auth.APIIdentity, [32]byte, bool) {
	// 1. The access off (kept in memory): the default installation answers every call without reading anything.
	off, err := a.accessOff(ctx, now)
	if err != nil {
		dbfail.Log(a.log, "api", "reading the API access", err)
		writeAPIStatus(w, http.StatusInternalServerError, codes.Internal, "internal", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	if off {
		writeAPIStatus(w, http.StatusForbidden, codes.PermissionDenied, "api_disabled", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	// 2. A body announced too large is refused unread; one without a length is cut at the same limit.
	if body && r.ContentLength > APIMaxBody {
		writeAPIStatus(w, http.StatusRequestEntityTooLarge, codes.ResourceExhausted, "body_too_large", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	// 3. "Bearer <key>", the scheme in any case (RFC 9110 §11.1), and a key of the right form.
	scheme, secret, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	secret = strings.TrimSpace(secret)
	if !ok || !strings.EqualFold(scheme, "Bearer") || !auth.WellFormedAPIKey(secret) {
		writeAPIStatus(w, http.StatusUnauthorized, codes.Unauthenticated, "invalid_key", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	// 4. A key that has not authenticated lately spends a token of the bucket of unknown keys and gets it back when it
	// is real (guessed keys never hold back a key in use); every key has its rate by its hash.
	hash := sha256.Sum256([]byte(secret))
	known := a.known.has(hash, now)
	if !known {
		if wait := a.unknownKeys.take(unknownBucket, now); wait > 0 {
			writeAPIStatus(w, http.StatusTooManyRequests, codes.ResourceExhausted, "rate_limited", wait)
			return auth.APIIdentity{}, [32]byte{}, false
		}
	}
	if wait := a.limiter.take(string(hash[:]), now); wait > 0 {
		writeAPIStatus(w, http.StatusTooManyRequests, codes.ResourceExhausted, "rate_limited", wait)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	// 5. The lookup of the key, at most APILookups at once: before it, nothing of the request is held.
	if !a.lookups.enter(lookupSlot) {
		writeAPIStatus(w, http.StatusTooManyRequests, codes.ResourceExhausted, "busy", 1)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	id, err := a.lookupKey(ctx, secret, channel)
	if !known && !errors.Is(err, auth.ErrAPIKeyInvalid) {
		a.unknownKeys.refund(unknownBucket, now)
	}
	var disabled *auth.APIDisabledError
	switch {
	case errors.Is(err, auth.ErrAPIKeyInvalid):
		a.known.drop(hash)
		writeAPIStatus(w, http.StatusUnauthorized, codes.Unauthenticated, "invalid_key", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	case errors.As(err, &disabled):
		writeAPIStatus(w, http.StatusForbidden, codes.PermissionDenied, "api_disabled", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	case err != nil:
		dbfail.Log(a.log, "api", "reading a key", err)
		writeAPIStatus(w, http.StatusInternalServerError, codes.Internal, "internal", 0)
		return auth.APIIdentity{}, [32]byte{}, false
	}
	a.known.add(hash, now)
	return id, hash, true
}

// slotted runs the call inside the slots of calls in flight (per key, per person, in all) and writes the answer into
// out; it returns the code of the answer.
func (a *API) slotted(ctx context.Context, w *bufferedResponse, hash [32]byte, id auth.APIIdentity, fullMethod string, body []byte) codes.Code {
	busy := func() codes.Code {
		writeAPIStatus(w, http.StatusTooManyRequests, codes.ResourceExhausted, "busy", 1)
		return codes.ResourceExhausted
	}
	if !a.inFlight.enter(hash) {
		return busy()
	}
	defer a.inFlight.leave(hash)
	if !a.inFlight.enterPerson(id.UserID) {
		return busy()
	}
	defer a.inFlight.leavePerson(id.UserID)
	a.mu.RLock()
	m, unary := a.methods[fullMethod]
	stream := a.streams[fullMethod]
	a.mu.RUnlock()
	if !unary && !stream {
		writeAPIStatus(w, http.StatusNotFound, codes.NotFound, "no_such_method", 0)
		return codes.NotFound
	}
	code := a.call(ctx, w, id, fullMethod, m, stream, body)
	a.log.Info("api: call", "method", fullMethod, "key", id.KeyID, "code", codeName(code))
	return code
}

// bufferedResponse holds an answer until the call left its slots.
type bufferedResponse struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (b *bufferedResponse) Header() http.Header { return b.header }

func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	if b.overflow || b.body.Len()+len(p) > APIMaxAnswer {
		b.overflow = true
		return 0, errAnswerTooLarge
	}
	return b.body.Write(p)
}

var errAnswerTooLarge = errors.New("httpapi: the answer is too large")

// recordedCodes are the failures of a command made with a key that leave a row of the trail: a refusal of the rights,
// a hard stop or a precondition (API-AND-MCP §5); with a success whose service wrote no row of its own, at most one
// row a minute per key, method and code (refusalRows). A
// malformed request (INVALID_ARGUMENT, NOT_FOUND), a disabled feature or a limit (RESOURCE_EXHAUSTED) leaves none, so a
// tool that loops on a request cannot flood the trail.
var recordedCodes = map[codes.Code]bool{codes.PermissionDenied: true, codes.FailedPrecondition: true}

// call runs one method for the key's person and writes the answer; it returns the code of the answer.
func (a *API) call(ctx context.Context, w http.ResponseWriter, id auth.APIIdentity, fullMethod string, m apiMethod, stream bool, body []byte) codes.Code {
	read := authz.ReadOnlyRPC(fullMethod)
	// A dry run (REQ-TECH-RPC-017) sets preview on a request that has it and writes nothing, so it counts as a read.
	dry := dryRunOf(ctx)
	quiet := read || dry
	// A dry run leaves a row of the trail like any call with a key (person, channel, key name), marked as a dry run; the
	// stored dry run of the roster files (DryRunRoster, a read) too. Other reads leave none.
	marked := dry || dryRunRPC[fullMethod]
	logged := !read || marked
	trace := &audit.Trace{Via: id.Name}
	ctx = audit.WithTrace(session.WithPrincipal(ctx, session.Principal{UserID: id.UserID, Roles: id.Roles, APIKeyID: id.KeyID, APIKeyName: id.Name}), trace)
	// record leaves the row of a command: a failure that matters always (a row the service wrote before it failed
	// went with its rollback), a success only when its service wrote none.
	record := func(code codes.Code) {
		if !logged || (code == codes.OK && trace.Appended()) || (code != codes.OK && !recordedCodes[code]) {
			return
		}
		label := codeName(code)
		if marked {
			label += " (dry run, " + channelOf(ctx) + ")"
		}
		if !a.rows.due(id.UserID, fullMethod+" "+label, a.clock.Now()) {
			return
		}
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		if err := a.keys.RecordAPICall(rctx, id.UserID, id.Roles, fullMethod, label); err != nil {
			a.log.Error("api: recording a call failed", "class", "database")
		}
	}
	fail := func(err error) codes.Code {
		writeAPIError(w, err)
		record(status.Code(err))
		return status.Code(err)
	}
	// The chain of NewRPCServer: a disabled feature first, for everyone; then authz, deny by default.
	if a.off(fullMethod) {
		return fail(status.Error(codes.Unimplemented, "the feature is not enabled"))
	}
	// tellDenied reads the request of a refused call and tells the features whom it was about; one that cannot be read names nobody.
	tellDenied := func() {
		if len(a.denied) == 0 || m.desc == nil {
			return
		}
		p, _ := session.PrincipalFrom(ctx)
		_, _ = readRequest(ctx, *m.desc, m.srv, func(msg any) error { return readBody(body, msg) }, func(req any) {
			for _, h := range a.denied {
				h(ctx, p, fullMethod, req)
			}
		}, errDecode)
	}
	if !authz.AllowRPC(authz.Subject{UserID: id.UserID, Roles: id.Roles}, fullMethod) {
		tellDenied()
		return fail(status.Error(codes.PermissionDenied, "permission_denied"))
	}
	// The hard stops of a key (REQ-TECH-SEC-014).
	if stream || authz.BrowserOnlyRPC(fullMethod) {
		tellDenied()
		return fail(status.Error(codes.PermissionDenied, "browser_only"))
	}
	if !quiet && id.Mode != auth.APIModeWrite {
		return fail(status.Error(codes.PermissionDenied, "read_only_key"))
	}
	throwaway := ""
	dec := func(msg any) error {
		if err := readBody(body, msg); err != nil {
			return err
		}
		pm := msg.(proto.Message)
		if proto.Size(pm) > APIMaxMessage {
			return errTooLarge
		}
		if dry {
			f := previewField(pm.ProtoReflect().Descriptor())
			if f == nil {
				return errDryRunUnsupported
			}
			pm.ProtoReflect().Set(f, protoreflect.ValueOfBool(true))
			// A service stores the answer of a command under its key even for a preview: the dry run gets a key of its own,
			// which no real command can meet, and the row is removed after the call.
			if kf := idempotencyField(pm); kf != nil {
				throwaway = uuid.New().String()
				pm.ProtoReflect().Set(kf, protoreflect.ValueOfString(throwaway))
			}
		}
		// The key of a command, from the body or the header Idempotency-Key, is a UUID (PROTO-CONTRACTS §2).
		key := idempotency(pm, keyFromHeader(ctx))
		if _, err := uuid.Parse(key); err != nil && (key != "" || (!quiet && hasIdempotencyKey(pm))) {
			return status.Error(codes.InvalidArgument, "idempotency_key")
		}
		return nil
	}
	resp, err := func() (any, error) {
		// The throwaway key of a dry run is removed in every case, a panic of the service included, and before the
		// answer is written.
		defer func() {
			if throwaway == "" {
				return
			}
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
			defer cancel()
			if ferr := a.keys.ForgetCommand(fctx, throwaway); ferr != nil {
				a.log.Error("api: removing the key of a dry run failed", "class", "database")
			}
		}()
		return m.desc.Handler(m.srv, ctx, dec, nil)
	}()
	switch {
	case errors.Is(err, errTooLarge):
		writeAPIStatus(w, http.StatusRequestEntityTooLarge, codes.ResourceExhausted, "body_too_large", 0)
		return codes.ResourceExhausted
	case err != nil:
		return fail(err)
	}
	out, err := protojson.Marshal(resp.(proto.Message))
	if err != nil {
		return fail(status.Error(codes.Internal, "internal"))
	}
	record(codes.OK)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
	return codes.OK
}

// readBody decodes the JSON of a call; no body is the empty request.
func readBody(body []byte, msg any) error {
	pm, ok := msg.(proto.Message)
	if !ok {
		return status.Error(codes.Internal, "internal")
	}
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := protojson.Unmarshal(body, pm); err != nil {
			return errDecode
		}
	}
	return nil
}

// errTooLarge is the error of a request above APIMaxMessage.
var errTooLarge = status.Error(codes.ResourceExhausted, "body_too_large")

type headerKey struct{}

// dryKey carries the dry run of a call (the header Schulkern-Dry-Run: 1 or the MCP argument dry_run).
type dryKey struct{}

// channelKey carries the transport of the call (api or mcp) for the trail.
type channelKey struct{}

func channelOf(ctx context.Context) string {
	c, _ := ctx.Value(channelKey{}).(string)
	return c
}

// dryRunRPC are the RPCs that are a stored dry run of their own.
var dryRunRPC = map[string]bool{"/schulkern.core.v1.AdapterService/DryRunRoster": true}

// DryRunHeader asks for a dry run of the call: preview is set on a request that has it, else dry_run_unsupported.
const DryRunHeader = "Schulkern-Dry-Run"

// errDryRunUnsupported is the answer for a method without a preview.
var errDryRunUnsupported = status.Error(codes.InvalidArgument, "dry_run_unsupported")

func dryRunOf(ctx context.Context) bool {
	d, _ := ctx.Value(dryKey{}).(bool)
	return d
}

// previewField is the field preview (bool) of a request, nil when the request has none: the method knows a dry run.
func previewField(d protoreflect.MessageDescriptor) protoreflect.FieldDescriptor {
	f := d.Fields().ByName("preview")
	if f == nil || f.Kind() != protoreflect.BoolKind || f.IsList() {
		return nil
	}
	return f
}

// supportsDryRun reports whether the request of the method "/package.Service/Method" has a preview.
func supportsDryRun(fullMethod string) bool {
	svc, method, ok := strings.Cut(strings.TrimPrefix(fullMethod, "/"), "/")
	if !ok {
		return false
	}
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(svc))
	if err != nil {
		return false
	}
	sd, ok := d.(protoreflect.ServiceDescriptor)
	if !ok {
		return false
	}
	md := sd.Methods().ByName(protoreflect.Name(method))
	return md != nil && previewField(md.Input()) != nil
}

// keyFromHeader is the Idempotency-Key header of the call (put into the context by the route).
func keyFromHeader(ctx context.Context) string {
	k, _ := ctx.Value(headerKey{}).(string)
	return k
}

// hasIdempotencyKey reports whether the request has the field idempotency_key (a command, PROTO-CONTRACTS §2).
func hasIdempotencyKey(m proto.Message) bool {
	return idempotencyField(m) != nil
}

func idempotencyField(m proto.Message) protoreflect.FieldDescriptor {
	f := m.ProtoReflect().Descriptor().Fields().ByName("idempotency_key")
	if f == nil || f.Kind() != protoreflect.StringKind || f.IsList() {
		return nil
	}
	return f
}

// idempotency fills the request's idempotency_key from the header when the body has none, and returns it.
func idempotency(m proto.Message, header string) string {
	f := idempotencyField(m)
	if f == nil {
		return ""
	}
	r := m.ProtoReflect()
	if v := r.Get(f).String(); v != "" {
		return v
	}
	if header != "" {
		r.Set(f, protoreflect.ValueOfString(header))
	}
	return header
}

// route registers the API and the MCP server (mcp.go) on the mux; origin is the installation's (SCHULKERN_BASE_URL).
func (a *API) route(mux *http.ServeMux, origin string) {
	a.mcpRoute(mux, origin)
	mux.HandleFunc("POST "+APIPrefix+"{service}/{method}", func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), headerKey{}, strings.TrimSpace(r.Header.Get("Idempotency-Key")))
		ctx = context.WithValue(ctx, dryKey{}, strings.TrimSpace(r.Header.Get(DryRunHeader)) == "1")
		a.serve(w, r.WithContext(ctx))
	})
}

// keyBuckets is a token bucket per key, in memory (like the Limiter, per process): burst tokens that fill with rate
// per second; the zero value is the rate limit per API key (APIRate, APIBurst). The instant is the injected clock's.
type keyBuckets struct {
	rate, burst float64
	mu          sync.Mutex
	buckets     map[string]*bucket
	lastSweep   time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

// bucketIdle is how long an unused bucket is kept; a bucket left alone that long is full again.
const bucketIdle = time.Minute

// bucketLocked returns the key's bucket filled up to now, sweeping the idle ones at most once a minute.
func (k *keyBuckets) bucketLocked(key string, now time.Time) *bucket {
	if k.rate == 0 {
		k.rate, k.burst = APIRate, APIBurst
	}
	if k.buckets == nil {
		k.buckets = map[string]*bucket{}
	}
	if now.Sub(k.lastSweep) >= bucketIdle || now.Before(k.lastSweep) {
		k.lastSweep = now
		for id, b := range k.buckets {
			if now.Sub(b.at) >= bucketIdle {
				delete(k.buckets, id)
			}
		}
	}
	b, ok := k.buckets[key]
	if !ok {
		b = &bucket{tokens: k.burst, at: now}
		k.buckets[key] = b
	}
	if now.After(b.at) {
		b.tokens = math.Min(k.burst, b.tokens+now.Sub(b.at).Seconds()*k.rate)
		b.at = now
	}
	return b
}

// wait is the seconds until the bucket holds a token again.
func (k *keyBuckets) wait(b *bucket) int {
	return max(1, int(math.Ceil((1-b.tokens)/k.rate)))
}

// take spends a token of the key at now; it returns 0 when the call may go, else the seconds to wait.
func (k *keyBuckets) take(key string, now time.Time) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	b := k.bucketLocked(key, now)
	if b.tokens >= 1 {
		b.tokens--
		return 0
	}
	return k.wait(b)
}

// refund gives a spent token back (a key that turned out to be real), never above the burst.
func (k *keyBuckets) refund(key string, now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	b := k.bucketLocked(key, now)
	b.tokens = math.Min(k.burst, b.tokens+1)
}

// The authentications of keys that have not succeeded lately, for the whole installation, before the API answers 429
// without asking the database: 200 at once and 20 a second. A key that authenticated within knownFor skips it, so
// guessed keys never lock out the keys in use (also behind a TLS proxy, where every call has one address).
const (
	unknownRate, unknownBurst = 20, 200
	unknownBucket             = "*"
	knownFor                  = 5 * time.Minute
	knownMax                  = 10_000
)

// knownKeys are the SHA-256 of the keys that authenticated within knownFor (in memory, per process, at most knownMax).
type knownKeys struct {
	mu   sync.Mutex
	seen map[[32]byte]time.Time
}

func (k *knownKeys) has(hash [32]byte, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	at, ok := k.seen[hash]
	return ok && now.Sub(at) < knownFor && !now.Before(at)
}

// drop forgets a key the database refused (revoked, expired, unknown).
func (k *knownKeys) drop(hash [32]byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.seen, hash)
}

func (k *knownKeys) add(hash [32]byte, now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.seen == nil {
		k.seen = map[[32]byte]time.Time{}
	}
	if _, ok := k.seen[hash]; !ok && len(k.seen) >= knownMax {
		for h, at := range k.seen {
			if now.Sub(at) >= knownFor {
				delete(k.seen, h)
			}
		}
		if len(k.seen) >= knownMax {
			return // full of keys in use: this one is checked like an unknown one
		}
	}
	k.seen[hash] = now
}

// rowWindow is how long a fallback row of the same key, method and code leaves no further row of the trail.
const rowWindow = time.Minute

// APIKeyInFlight is how many calls of one key run at once, APIMaxInFlight how many API calls run at once in all: well
// below the pool of 16 database connections (OPERATIONS-AND-DEPLOYMENT §1), so the browser keeps its connections.
const (
	APIKeyInFlight    = 4
	APIPersonInFlight = 4
	APIMaxInFlight    = 6
	// APICallTimeout is the time limit of a whole call: reading the body, the service and writing the answer.
	APICallTimeout = 30 * time.Second
	// APIBodyReads and APIPersonBodyReads bound the bodies read at once, in all and per person: at most 8 × 512 KiB.
	APIBodyReads       = 8
	APIPersonBodyReads = 2
	// APILookups is how many keys are looked up in the database at once (with the 6 calls, at most 10 of 16 connections).
	APILookups = 4
	// APIMaxAnswer is the largest answer the API buffers; a larger one is RESOURCE_EXHAUSTED `answer_too_large` (logged).
	APIMaxAnswer = 1 << 20
	// recordTimeout is the time limit of writing the row of a call into the trail.
	recordTimeout = 5 * time.Second
	// accessFor is how long the school's API access is kept in memory (a change forgets it at once).
	accessFor = time.Minute
)

// callsInFlight counts the calls under way per key (by its hash) and in all.
type callsInFlight struct {
	// maxTotal and maxKey are the caps in all and per key; zero means APIMaxInFlight and APIKeyInFlight.
	maxTotal, maxKey int
	mu               sync.Mutex
	total            int
	byKey            map[[32]byte]int
	// byPerson counts the calls of a person, her keys together (after the lookup).
	byPerson map[string]int
}

// enter admits a call when its key and the installation have room; leave must follow an admitted call.
func (c *callsInFlight) enter(hash [32]byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byKey == nil {
		c.byKey = map[[32]byte]int{}
	}
	if c.maxTotal == 0 {
		c.maxTotal, c.maxKey = APIMaxInFlight, APIKeyInFlight
	}
	if c.total >= c.maxTotal || c.byKey[hash] >= c.maxKey {
		return false
	}
	c.total++
	c.byKey[hash]++
	return true
}

// enterPerson admits a call of a person while she has fewer than APIPersonInFlight under way (her keys together).
func (c *callsInFlight) enterPerson(user string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byPerson == nil {
		c.byPerson = map[string]int{}
	}
	if c.byPerson[user] >= APIPersonInFlight {
		return false
	}
	c.byPerson[user]++
	return true
}

func (c *callsInFlight) leavePerson(user string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byPerson[user]--; c.byPerson[user] <= 0 {
		delete(c.byPerson, user)
	}
}

func (c *callsInFlight) leave(hash [32]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total--
	if c.byKey[hash]--; c.byKey[hash] <= 0 {
		delete(c.byKey, hash)
	}
}

// lookupSlot is the one key of the lookup slots (they are counted in all only).
var lookupSlot = [32]byte{}

// rowsPerPerson is how many fallback rows of the trail one person's keys write in a minute at most.
const rowsPerPerson = 10

// refusalRows remembers when a fallback row of a key, method and code (a refusal, or a success whose service wrote
// no row) was last written (in memory, per process, bounded): a tool that repeats a command leaves one row a minute.
type refusalRows struct {
	mu   sync.Mutex
	last map[string]time.Time
	// minute counts each person's rows in the minute that began at its start.
	minute map[string]*personRows
}

type personRows struct {
	start time.Time
	n     int
}

// due reports whether a fallback row of the person (method and code in what) is written at now, and remembers it
// when it is: one row a minute per person, method and code, at most rowsPerPerson rows a minute per person.
func (r *refusalRows) due(person, what string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil {
		r.last, r.minute = map[string]time.Time{}, map[string]*personRows{}
	}
	key := person + " " + what
	if at, ok := r.last[key]; ok && now.Sub(at) < rowWindow && !now.Before(at) {
		return false
	}
	p := r.minute[person]
	if p == nil || now.Sub(p.start) >= rowWindow || now.Before(p.start) {
		p = &personRows{start: now}
		r.minute[person] = p
	}
	if p.n >= rowsPerPerson {
		return false
	}
	if len(r.last) > 10_000 {
		for k, at := range r.last {
			if now.Sub(at) >= rowWindow {
				delete(r.last, k)
			}
		}
		for k, m := range r.minute {
			if now.Sub(m.start) >= rowWindow {
				delete(r.minute, k)
			}
		}
	}
	p.n++
	r.last[key] = now
	return true
}
