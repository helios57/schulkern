package testfx

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Socket is the result of a WebSocket handshake made by hand (RFC 6455 §4.1): the tests of the
// upgrade judge the HTTP status a refused handshake gets, which no browser shows its page. Only
// a handshake that was accepted (101) has a connection; the test closes it.
type Socket struct {
	Status   int
	Protocol string // the subprotocol the server selected
	conn     net.Conn
	reader   *bufio.Reader
}

// Handshake opens a TCP connection to target (http://host:port/path) and asks for a WebSocket
// upgrade with the given Origin ("" sends none) and offered subprotocols (none: no header).
func Handshake(t testing.TB, target, origin string, protocols ...string) *Socket {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	// One time limit for the whole handshake, as a context (no system clock in this repository's code).
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	var key [16]byte
	_, _ = rand.Read(key[:])
	req, _ := http.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", base64.StdEncoding.EncodeToString(key[:]))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if len(protocols) > 0 {
		req.Header.Set("Sec-WebSocket-Protocol", strings.Join(protocols, ", "))
	}
	_ = conn.SetDeadline(deadline)
	if err := req.Write(conn); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	res, err := http.ReadResponse(reader, req)
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	s := &Socket{Status: res.StatusCode, Protocol: res.Header.Get("Sec-WebSocket-Protocol")}
	if res.StatusCode != http.StatusSwitchingProtocols {
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		conn.Close()
		return s
	}
	s.conn, s.reader = conn, reader
	t.Cleanup(s.Close)
	return s
}

// Close closes the connection of an accepted socket; it does nothing for a refused one.
func (s *Socket) Close() {
	if s.conn != nil {
		_ = s.conn.Close()
	}
}

// CloseCode reads the server's frames until its close frame and returns the close code (0 when
// the connection ended without one).
func (s *Socket) CloseCode(t testing.TB) int {
	t.Helper()
	if s.conn == nil {
		t.Fatal("testfx: the handshake was refused; there is no socket to read")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	_ = s.conn.SetDeadline(deadline)
	for {
		var head [2]byte
		if _, err := io.ReadFull(s.reader, head[:]); err != nil {
			return 0
		}
		length := uint64(head[1] & 0x7f)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(s.reader, ext[:]); err != nil {
				return 0
			}
			length = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(s.reader, ext[:]); err != nil {
				return 0
			}
			length = binary.BigEndian.Uint64(ext[:])
		}
		payload := make([]byte, length) // server frames are not masked
		if _, err := io.ReadFull(s.reader, payload); err != nil {
			return 0
		}
		if head[0]&0x0f == 0x8 { // close
			if len(payload) < 2 {
				return 0
			}
			return int(binary.BigEndian.Uint16(payload[:2]))
		}
	}
}
