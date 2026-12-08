package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sync"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
)

const (
	// MaxSocketsPerSession and MaxSockets cap the open sockets of one session and of the
	// installation: a browser needs one (the tabs share it), a few more cover reconnects and other
	// browsers of a demo persona's visitor. Checked when a ticket is issued and when it is redeemed.
	MaxSocketsPerSession = 6
	MaxSockets           = 1000
)

// errTooManySockets refuses a handshake over a cap (401 like every refused ticket).
var errTooManySockets = errors.New("too many sockets")

// sockets counts the open sockets per session. A handshake reserves a place when its ticket is
// redeemed (admit) and gives it back when the socket ends (rpcHandler).
type sockets struct {
	mu         sync.Mutex
	perSession map[string]int
	total      int
}

// socketsByServer finds the counter of an NgGoRPC server built by NewRPCServer.
var socketsByServer sync.Map // *wsgrpc.Server → *sockets

func socketsOf(srv *wsgrpc.Server) *sockets {
	if srv == nil {
		return nil
	}
	sk, _ := socketsByServer.Load(srv)
	s, _ := sk.(*sockets)
	return s
}

// full reports whether the session or the installation has no room for another socket.
func (s *sockets) full(sessionID string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total >= MaxSockets || s.perSession[sessionID] >= MaxSocketsPerSession
}

// acquire takes a place for the session when there is one.
func (s *sockets) acquire(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.total >= MaxSockets || s.perSession[sessionID] >= MaxSocketsPerSession {
		return false
	}
	if s.perSession == nil {
		s.perSession = map[string]int{}
	}
	s.perSession[sessionID]++
	s.total++
	return true
}

func (s *sockets) release(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.perSession[sessionID] <= 1 {
		delete(s.perSession, sessionID)
	} else {
		s.perSession[sessionID]--
	}
	s.total--
}

// socketSlot carries the session whose place a handshake took, from admit back to rpcHandler.
type socketSlot struct{ session string }

type slotKey struct{}

// admit wraps the ticket authenticator: a redeemed ticket takes a place of its session, or the
// handshake is refused. Outside rpcHandler (no slot) nothing is counted.
func (s *sockets) admit(inner func(*http.Request) (any, error)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		principal, err := inner(r)
		if err != nil {
			return nil, err
		}
		slot, _ := r.Context().Value(slotKey{}).(*socketSlot)
		claims, ok := principal.(*wsgrpc.TicketClaims)
		if slot == nil || !ok || claims == nil {
			return principal, nil
		}
		if !s.acquire(claims.SessionID) {
			return nil, errTooManySockets
		}
		slot.session = claims.SessionID
		return principal, nil
	}
}

// serve runs one handshake and its socket, and gives the place back when it ends.
func (s *sockets) serve(srv *wsgrpc.Server, w http.ResponseWriter, r *http.Request) {
	if s == nil {
		srv.HandleWebSocket(w, r)
		return
	}
	slot := &socketSlot{}
	srv.HandleWebSocket(w, r.WithContext(context.WithValue(r.Context(), slotKey{}, slot)))
	if slot.session != "" {
		s.release(slot.session)
	}
}
