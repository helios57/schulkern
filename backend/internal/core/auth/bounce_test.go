package auth_test

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/smtp"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// refusing is a mailer for the corner of Mailpit of box whose mail goes through a local SMTP server
// of the test: it answers 550 to RCPT TO for these seed addresses, as a mail server does for an
// address that does not exist (a hard bounce, UJ-17.S16), and hands every other message on to the
// shared Mailpit. No transport is faked: the app's SMTP client talks to a real server. The server
// stops with the test.
func refusing(t *testing.T, box *testfx.Mailbox, c clock.Clock, seedAddresses ...string) notify.Mailer {
	t.Helper()
	return refusingWith(t, box, c, "550 5.1.1 no such user", seedAddresses...)
}

// busy is refusing with a temporary answer (450): the mailbox cannot take mail now.
func busy(t *testing.T, box *testfx.Mailbox, c clock.Clock, seedAddresses ...string) notify.Mailer {
	t.Helper()
	return refusingWith(t, box, c, "450 4.2.1 mailbox busy", seedAddresses...)
}

func refusingWith(t *testing.T, box *testfx.Mailbox, c clock.Clock, answer string, seedAddresses ...string) notify.Mailer {
	t.Helper()
	refused := map[string]bool{}
	for _, a := range seedAddresses {
		refused[strings.ToLower(box.Address(a))] = true
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &bouncer{relay: os.Getenv(testfx.EnvSMTPAddr), refused: refused, answer: answer, conns: map[net.Conn]bool{}}
	b.wg.Add(1)
	go b.serve(ln)
	t.Cleanup(func() {
		_ = ln.Close()
		b.mu.Lock()
		for c := range b.conns {
			_ = c.Close()
		}
		b.mu.Unlock()
		b.wg.Wait()
	})
	return taggedVia{box: box, smtp: &notify.SMTP{Addr: ln.Addr().String(), From: testfx.Sender, Clock: c, DeliverReserved: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
}

// taggedVia tags every recipient as box does and sends through smtp.
type taggedVia struct {
	box  *testfx.Mailbox
	smtp *notify.SMTP
}

func (m taggedVia) Send(ctx context.Context, msg notify.Message) error {
	to := make([]string, len(msg.To))
	for i, a := range msg.To {
		to[i] = m.box.Address(a)
	}
	msg.To = to
	return m.smtp.Send(ctx, msg)
}

type bouncer struct {
	relay   string
	refused map[string]bool
	answer  string // the reply to RCPT TO of a refused address
	wg      sync.WaitGroup
	mu      sync.Mutex
	conns   map[net.Conn]bool
}

func (b *bouncer) serve(ln net.Listener) {
	defer b.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		b.mu.Lock()
		b.conns[conn] = true
		b.mu.Unlock()
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer func() {
				b.mu.Lock()
				delete(b.conns, conn)
				b.mu.Unlock()
				_ = conn.Close()
			}()
			b.session(conn)
		}()
	}
}

// session speaks the part of SMTP the app's client uses: EHLO, MAIL, RCPT, DATA, RSET, QUIT.
func (b *bouncer) session(conn net.Conn) {
	r := bufio.NewReader(conn)
	say := func(line string) bool {
		_, err := conn.Write([]byte(line + "\r\n"))
		return err == nil
	}
	if !say("220 localhost ESMTP test") {
		return
	}
	var from string
	var to []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		answer := "250 ok"
		switch verb {
		case "EHLO", "HELO":
			answer = "250 localhost"
		case "MAIL":
			from, to = addressOf(line), nil
		case "RCPT":
			address := addressOf(line)
			if b.refused[strings.ToLower(address)] {
				answer = b.answer
				break
			}
			to = append(to, address)
		case "DATA":
			if !say("354 end with a dot") {
				return
			}
			var data strings.Builder
			for {
				part, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if part == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(part, "."))
			}
			if err := smtp.SendMail(b.relay, nil, from, to, []byte(data.String())); err != nil {
				answer = "451 relay failed"
			}
		case "RSET", "NOOP":
		case "QUIT":
			say("221 bye")
			return
		default:
			answer = "502 unknown command"
		}
		if !say(answer) {
			return
		}
	}
}

// addressOf is the address of "MAIL FROM:<a> …" or "RCPT TO:<a>".
func addressOf(line string) string {
	_, rest, _ := strings.Cut(line, ":")
	rest = strings.TrimSpace(rest)
	if i := strings.Index(rest, ">"); i >= 0 {
		rest = rest[:i]
	}
	return strings.TrimPrefix(rest, "<")
}
