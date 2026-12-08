package testfx

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"google.golang.org/protobuf/proto"
)

// The NgGoRPC frame protocol as a client speaks it (PROTOCOL.md of NgGoRPC): a 9-byte header
// (flags, stream ID, payload length, big endian) and the payload. The Go tests call RPCs with it
// the way the browser does: over a real WebSocket of the test build (Socket), or over an in-memory
// pipe straight into a wsgrpc server (ServePipe), which runs under testing/synctest.
const (
	flagHEADERS  = 0x01
	flagDATA     = 0x02
	flagTRAILERS = 0x04
	flagRST      = 0x08
	flagEOS      = 0x10
	flagPING     = 0x20
	flagPONG     = 0x40
	frameHeader  = 9
)

// FrameIO carries whole NgGoRPC frames.
type FrameIO interface {
	WriteFrame(frame []byte) error
	ReadFrame() ([]byte, error)
}

// RPC is a client of one NgGoRPC connection. It is not safe for concurrent use.
type RPC struct {
	t    testing.TB
	io   FrameIO
	next uint32
	// held keeps the frames that arrived for a stream while another one was read.
	held map[uint32][][]byte
}

// NewRPC returns a client over io.
func NewRPC(t testing.TB, io FrameIO) *RPC {
	return &RPC{t: t, io: io, next: 1, held: map[uint32][][]byte{}}
}

// Reply is what a stream delivered next: a message, or its end.
type Reply struct {
	Data    []byte // a message (Done false)
	Done    bool   // the stream ended: with TRAILERS (Code, Message) or a reset (Reset)
	Code    int
	Message string
	Reset   bool
	// RSTCode is the error code of a reset (PROTOCOL.md §5.1 of NgGoRPC): 9 is UNAVAILABLE, which
	// a server sends to every stream when it shuts down and the client answers by resuming.
	RSTCode uint32
}

// RSTUnavailable is the reset code of a stream the server ended by shutting down.
const RSTUnavailable = 9

func encodeFrame(stream uint32, flags byte, payload []byte) []byte {
	f := make([]byte, frameHeader+len(payload))
	f[0] = flags
	binary.BigEndian.PutUint32(f[1:5], stream)
	binary.BigEndian.PutUint32(f[5:9], uint32(len(payload)))
	copy(f[frameHeader:], payload)
	return f
}

// Open starts a call with one request message (unary or server streaming) and returns its stream.
func (c *RPC) Open(method string, req proto.Message) uint32 {
	c.t.Helper()
	stream := c.next
	c.next += 2
	data, err := proto.Marshal(req)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.io.WriteFrame(encodeFrame(stream, flagHEADERS, []byte("path: "+method))); err != nil {
		c.t.Fatalf("rpc: writing HEADERS: %v", err)
	}
	if err := c.io.WriteFrame(encodeFrame(stream, flagDATA|flagEOS, data)); err != nil {
		c.t.Fatalf("rpc: writing DATA: %v", err)
	}
	return stream
}

// Next reads frames until the stream delivers a message or ends; it answers the server's PINGs
// and keeps what belongs to other streams for their own Next. A connection that ends is a failure of the test.
func (c *RPC) Next(stream uint32) Reply {
	c.t.Helper()
	for {
		var f []byte
		if held := c.held[stream]; len(held) > 0 {
			f, c.held[stream] = held[0], held[1:]
		} else {
			var err error
			if f, err = c.io.ReadFrame(); err != nil {
				c.t.Fatalf("rpc: the connection ended: %v", err)
			}
		}
		flags, id, payload := f[0], binary.BigEndian.Uint32(f[1:5]), f[frameHeader:]
		switch {
		case flags&flagPING != 0:
			if err := c.io.WriteFrame(encodeFrame(0, flagPONG, nil)); err != nil {
				c.t.Fatalf("rpc: writing PONG: %v", err)
			}
		case id != stream:
			if id != 0 {
				c.held[id] = append(c.held[id], f)
			}
		case flags&flagRST != 0:
			r := Reply{Done: true, Reset: true}
			if len(payload) == 4 {
				r.RSTCode = binary.BigEndian.Uint32(payload)
			}
			return r
		case flags&flagTRAILERS != 0:
			r := Reply{Done: true, Code: -1}
			for line := range strings.SplitSeq(string(payload), "\n") {
				key, value, _ := strings.Cut(line, ":")
				switch strings.TrimSpace(key) {
				case "grpc-status":
					r.Code, _ = strconv.Atoi(strings.TrimSpace(value))
				case "grpc-message":
					r.Message = strings.TrimSpace(value)
				}
			}
			return r
		case flags&flagDATA != 0:
			return Reply{Data: payload}
		}
	}
}

// Unary calls a unary RPC and returns its status code (0 = OK); on OK resp holds the answer.
func (c *RPC) Unary(method string, req, resp proto.Message) (code int, message string) {
	c.t.Helper()
	stream := c.Open(method, req)
	r := c.Next(stream)
	if r.Done {
		return r.Code, r.Message
	}
	if err := proto.Unmarshal(r.Data, resp); err != nil {
		c.t.Fatal(err)
	}
	if end := c.Next(stream); !end.Done {
		c.t.Fatal("rpc: a unary call sent a second message")
	} else {
		return end.Code, end.Message
	}
	return 0, ""
}

// Recv reads the next message of a stream into msg; ok is false when the stream ended (r says how).
func (c *RPC) Recv(stream uint32, msg proto.Message) (r Reply, ok bool) {
	c.t.Helper()
	r = c.Next(stream)
	if r.Done {
		return r, false
	}
	if err := proto.Unmarshal(r.Data, msg); err != nil {
		c.t.Fatal(err)
	}
	return r, true
}

// pipeIO is the client end of an in-memory connection: frames back to back.
type pipeIO struct{ conn net.Conn }

func (p pipeIO) WriteFrame(frame []byte) error { _, err := p.conn.Write(frame); return err }

func (p pipeIO) ReadFrame() ([]byte, error) {
	head := make([]byte, frameHeader)
	if _, err := io.ReadFull(p.conn, head); err != nil {
		return nil, err
	}
	f := make([]byte, frameHeader+int(binary.BigEndian.Uint32(head[5:9])))
	copy(f, head)
	_, err := io.ReadFull(p.conn, f[frameHeader:])
	return f, err
}

// keepOpen is the server side's close of a pipe: nothing to do, the client closes its end, which
// ends both. (Generic, so this package names no type of the WebSocket library, which is no direct
// dependency: the type of the close code is inferred.)
func keepOpen[C any](C, string) error { return nil }

// ServePipe connects a client to srv over an in-memory pipe, as an admitted connection of
// principal (what the ticket check hands over: a *wsgrpc.TicketClaims). Closing the client ends
// the connection; the cleanup waits until the server has let go of it.
func ServePipe(t testing.TB, srv *wsgrpc.Server, principal any) (client *RPC, disconnect func()) {
	t.Helper()
	server, end := net.Pipe()
	conn := wsgrpc.NewStreamFrameConn(server, 256<<10, keepOpen)
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.ServeConn(context.Background(), conn, wsgrpc.ConnectionInfo{Principal: principal, Subprotocol: "nggorpc.v1"}, []string{"nggorpc.v1"})
	}()
	closed := false
	stop := func() {
		if !closed {
			closed = true
			_ = end.Close()
			<-done
		}
	}
	t.Cleanup(stop)
	return NewRPC(t, pipeIO{end}), stop
}

// WriteFrame sends one NgGoRPC frame as a binary WebSocket message (masked, as a client must).
func (s *Socket) WriteFrame(frame []byte) error {
	if s.conn == nil {
		return errors.New("testfx: no socket")
	}
	head := []byte{0x82} // FIN, binary
	switch n := len(frame); {
	case n < 126:
		head = append(head, 0x80|byte(n))
	case n < 1<<16:
		head = append(head, 0x80|126, byte(n>>8), byte(n))
	default:
		head = binary.BigEndian.AppendUint64(append(head, 0x80|127), uint64(n))
	}
	s.extendDeadline()
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	head = append(head, mask[:]...)
	masked := make([]byte, len(frame))
	for i, b := range frame {
		masked[i] = b ^ mask[i%4]
	}
	_, err := s.conn.Write(append(head, masked...))
	return err
}

// extendDeadline gives the next read or write 10 s (a time limit as a context: no clock here).
func (s *Socket) extendDeadline() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	_ = s.conn.SetDeadline(deadline)
}

// ReadFrame reads the next binary WebSocket message: one NgGoRPC frame. It answers a WebSocket
// ping and fails on a close.
func (s *Socket) ReadFrame() ([]byte, error) {
	if s.conn == nil {
		return nil, errors.New("testfx: no socket")
	}
	s.extendDeadline()
	for {
		var head [2]byte
		if _, err := io.ReadFull(s.reader, head[:]); err != nil {
			return nil, err
		}
		length := uint64(head[1] & 0x7f)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(s.reader, ext[:]); err != nil {
				return nil, err
			}
			length = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(s.reader, ext[:]); err != nil {
				return nil, err
			}
			length = binary.BigEndian.Uint64(ext[:])
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(s.reader, payload); err != nil {
			return nil, err
		}
		switch head[0] & 0x0f {
		case 0x2:
			return payload, nil
		case 0x8:
			return nil, errors.New("testfx: the server closed the socket")
		}
	}
}
