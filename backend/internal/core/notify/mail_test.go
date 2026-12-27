package notify_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var instant = testfx.FixtureStart()

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// Through the real transport into the shared Mailpit, and read back.
func TestSMTP_deliversToMailpit(t *testing.T) {
	box := testfx.NewMailbox(t, clocktest.NewFakeClock(instant))
	const nora, lukas = "nora.keller@example.ch", "lukas.meier@example.ch"
	long := strings.Repeat("Ein langer Satz mit Umlauten: äöü, und einem Link https://schule.example.ch/login/confirm#abc. ", 4)
	err := box.Send(context.Background(), notify.Message{
		To:      []string{nora, lukas},
		Subject: "Grüezi: dein Anmeldelink für Spiel-Schule",
		Text:    "Hallo Nora\n\n" + long + "\n\n.eine Zeile, die mit einem Punkt beginnt\nEnde = hier\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{nora, lukas} {
		mails := box.To(t, address)
		if len(mails) != 1 {
			t.Fatalf("%d mails to %s", len(mails), address)
		}
		m := mails[0]
		if m.Subject != "Grüezi: dein Anmeldelink für Spiel-Schule" || m.From != testfx.Sender || len(m.To) != 2 {
			t.Errorf("subject %q, from %q, to %v", m.Subject, m.From, m.To)
		}
		// The body arrives as it was written: umlauts, a long line, a leading dot, an equals sign.
		for _, want := range []string{"Hallo Nora", strings.TrimSpace(long), ".eine Zeile, die mit einem Punkt beginnt", "Ende = hier"} {
			if !strings.Contains(m.Text, want) {
				t.Errorf("the body lacks %q:\n%s", want, m.Text)
			}
		}
		if !m.Date.Equal(instant) {
			t.Errorf("Date %s, want the clock's instant %s", m.Date, instant)
		}
	}
}

// A message with files, also one with the look of the school: the text stays what it is, and each file arrives with its name and its bytes.
func TestSMTP_filesArrive(t *testing.T) {
	box := testfx.NewMailbox(t, clocktest.NewFakeClock(instant))
	const nora = "nora.keller@example.ch"
	data := bytes.Repeat([]byte{0, 1, 2, 250, '\n', '.', '\r'}, 100)
	for i, brand := range []*notify.Brand{nil, {Colour: "#336699"}} {
		msg := notify.Message{To: []string{nora}, Subject: fmt.Sprint("Dateien ", i), Text: "Im Anhang.\n", Brand: brand,
			Attachments: []notify.Attachment{{Name: "Bestätigung-Žofia.pdf", Type: "application/pdf", Data: data}, {Name: "b.pdf", Type: "application/pdf"}}}
		if err := box.Send(context.Background(), msg); err != nil {
			t.Fatal(err)
		}
		mails := box.To(t, nora)
		if len(mails) != i+1 || strings.Join(mails[0].Files, "|") != "Bestätigung-Žofia.pdf|b.pdf" || !strings.Contains(mails[0].Text, "Im Anhang.") {
			t.Fatalf("message %d: %+v", i, mails)
		}
		msg.From = "schule@example.ch"
		raw, err := notify.Build(msg, instant)
		if err != nil {
			t.Fatal(err)
		}
		m, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}
		parts := multipart.NewReader(m.Body, params["boundary"])
		if _, err := parts.NextPart(); err != nil {
			t.Fatal(err)
		}
		file, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file))
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("the file has %d bytes, %v", len(got), err)
		}
	}
}

func TestBuild_headersAndRefusals(t *testing.T) {
	raw, err := notify.Build(notify.Message{From: "schule@example.ch", To: []string{"a@example.ch", "b@example.ch"}, Subject: "Für dich", Text: "Grüezi"}, instant)
	if err != nil {
		t.Fatal(err)
	}
	head, body, _ := strings.Cut(string(raw), "\r\n\r\n")
	for _, want := range []string{
		"From: <schule@example.ch>\r\n", "To: <a@example.ch>, <b@example.ch>\r\n", "Subject: =?utf-8?q?F=C3=BCr_dich?=\r\n",
		"Date: Mon, 11 Jan 2027 08:00:00 +0100\r\n", "Auto-Submitted: auto-generated\r\n", "MIME-Version: 1.0\r\n",
		"Content-Type: text/plain; charset=utf-8\r\n", "Content-Transfer-Encoding: quoted-printable",
	} {
		if !strings.Contains(head+"\r\n", want) {
			t.Errorf("the headers lack %q:\n%s", want, head)
		}
	}
	if !strings.Contains(head, "Message-ID: <") || !strings.Contains(head, "@example.ch>") || body != "Gr=C3=BCezi" {
		t.Errorf("Message-ID or body: %q / %q", head, body)
	}
	// Two messages never share an ID.
	again, _ := notify.Build(notify.Message{From: "schule@example.ch", To: []string{"a@example.ch"}, Subject: "x", Text: "y"}, instant)
	id := func(raw []byte) string {
		_, rest, _ := strings.Cut(string(raw), "Message-ID: ")
		line, _, _ := strings.Cut(rest, "\r\n")
		return line
	}
	if id(raw) == id(again) || id(raw) == "" {
		t.Errorf("Message-IDs %q and %q", id(raw), id(again))
	}

	valid := notify.Message{From: "schule@example.ch", To: []string{"a@example.ch"}, Subject: "x", Text: "y"}
	for name, change := range map[string]func(*notify.Message){
		"no recipient":                 func(m *notify.Message) { m.To = nil },
		"no sender":                    func(m *notify.Message) { m.From = "" },
		"a sender with a name":         func(m *notify.Message) { m.From = "Schule <schule@example.ch>" },
		"a recipient with a header":    func(m *notify.Message) { m.To = []string{"a@example.ch\r\nBcc: x@example.ch"} },
		"two recipients in one":        func(m *notify.Message) { m.To = []string{"a@example.ch,b@example.ch"} },
		"a recipient without a domain": func(m *notify.Message) { m.To = []string{"a"} },
		"a recipient with an umlaut":   func(m *notify.Message) { m.To = []string{"ä@example.ch"} },
		"two at signs":                 func(m *notify.Message) { m.To = []string{"a@b@example.ch"} },
		"a subject of two lines":       func(m *notify.Message) { m.Subject = "x\r\nBcc: x@example.ch" },
		"no subject":                   func(m *notify.Message) { m.Subject = "" },
	} {
		m := valid
		change(&m)
		if _, err := notify.Build(m, instant); err == nil {
			t.Errorf("Build with %s must be refused", name)
		}
	}
}

func TestReserved(t *testing.T) {
	for address, want := range map[string]bool{
		"mirjam@example.ch": true, "nora@DEMO.schulkern.test": true, "admin@demo.schulkern.test": true,
		"mirjam@schule.ch": false, "mirjam@example.ch.evil.org": false, "example.ch": false, "": false,
	} {
		if notify.Reserved(address) != want {
			t.Errorf("Reserved(%q) = %t", address, !want)
		}
	}
}

// Outside development nothing leaves for the demo domains (REQ-TECH-DB-007).
func TestSMTP_doesNotSendToTheDemoDomainsOutsideDevelopment(t *testing.T) {
	server := startSMTP(t, serverOptions{})
	production := &notify.SMTP{Addr: server.addr, From: "schule@schule.example.org", Clock: clocktest.NewFakeClock(instant), Log: quiet()}
	ctx := context.Background()

	if err := production.Send(ctx, notify.Message{To: []string{"mirjam@example.ch", "nora@demo.schulkern.test"}, Subject: "x", Text: "y"}); err != nil {
		t.Fatal(err)
	}
	if got := server.messages(); len(got) != 0 {
		t.Fatalf("%d messages left for the demo domains", len(got))
	}
	// A real address next to a demo address: only the real one is a recipient.
	if err := production.Send(ctx, notify.Message{To: []string{"mirjam@example.ch", "eltern@schule.example.org"}, Subject: "x", Text: "y"}); err != nil {
		t.Fatal(err)
	}
	got := server.messages()
	if len(got) != 1 || strings.Join(got[0].to, ",") != "eltern@schule.example.org" || got[0].from != "schule@schule.example.org" ||
		strings.Contains(got[0].data, "mirjam@example.ch") {
		t.Fatalf("messages: %+v", got)
	}
	// A message without any recipient is refused, not dropped.
	if err := production.Send(ctx, notify.Message{Subject: "x", Text: "y"}); jobs.Class(err) != notify.ClassInvalid {
		t.Fatalf("no recipient: %v", err)
	}
}

// On the public demo the guard before the transport drops every recipient outside the demo's mail
// domain, and logs the drop without the address (REQ-TECH-QA-012).
func TestGuard_dropsRecipientsOutsideTheDemoDomain(t *testing.T) {
	server := startSMTP(t, serverOptions{})
	var log strings.Builder
	smtp := &notify.SMTP{Addr: server.addr, From: "demo@demo.schulkern.test", Clock: clocktest.NewFakeClock(instant), Log: quiet(), DeliverReserved: true}
	guard := notify.Guard{Next: smtp, Domain: "demo.schulkern.test", Log: slog.New(slog.NewTextHandler(&log, nil))}
	ctx := context.Background()
	if err := guard.Send(ctx, notify.Message{To: []string{"mirjam@example.ch", "x@demo.schulkern.test.evil.org"}, Subject: "x", Text: "y"}); err != nil {
		t.Fatal(err)
	}
	if got := server.messages(); len(got) != 0 {
		t.Fatalf("%d messages left for other domains", len(got))
	}
	if err := guard.Send(ctx, notify.Message{To: []string{"mirjam@example.ch", "eltern@Demo.Schulkern.test"}, Subject: "x", Text: "y"}); err != nil {
		t.Fatal(err)
	}
	got := server.messages()
	if len(got) != 1 || strings.Join(got[0].to, ",") != "eltern@Demo.Schulkern.test" || strings.Contains(got[0].data, "mirjam") {
		t.Fatalf("messages: %+v", got)
	}
	if !strings.Contains(log.String(), "dropped=2") || strings.Contains(log.String(), "mirjam") || strings.Contains(log.String(), "evil") {
		t.Fatalf("the log: %s", log.String())
	}
	// A message without a recipient goes on to the transport, which refuses it.
	if err := guard.Send(ctx, notify.Message{Subject: "x", Text: "y"}); jobs.Class(err) != notify.ClassInvalid {
		t.Fatalf("no recipient: %v", err)
	}
}

func TestParseMailDomain(t *testing.T) {
	for raw, want := range map[string]notify.MailDomain{"": "", " Schulkern.CH ": "schulkern.ch", "demo.schulkern.test": "demo.schulkern.test"} {
		if got, err := notify.ParseMailDomain(raw); err != nil || got != want {
			t.Errorf("%q: %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"a@schulkern.ch", "schulkern", "schul kern.ch", "schulkern.ch>"} {
		if _, err := notify.ParseMailDomain(raw); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
	if notify.MailDomain("").Check("x@example.ch") != nil || notify.MailDomain("schulkern.ch").Check("x@example.ch") == nil {
		t.Error("Check")
	}
}

func TestSMTP_authenticatesOverTLS(t *testing.T) {
	server := startSMTP(t, serverOptions{tls: true, user: "schule", password: "geheim"})
	mailer := func(password string, roots *x509.CertPool) *notify.SMTP {
		s := &notify.SMTP{Addr: server.addr, User: "schule", Password: password, From: "schule@schule.example.org",
			Clock: clocktest.NewFakeClock(instant), Log: quiet(), DeliverReserved: true}
		if roots != nil {
			s.TLS = &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
		}
		return s
	}
	msg := notify.Message{To: []string{"mirjam@example.ch"}, Subject: "Anmeldelink", Text: "Hallo Mirjam"}
	ctx := context.Background()

	if err := mailer("geheim", server.roots).Send(ctx, msg); err != nil {
		t.Fatal(err)
	}
	got := server.messages()
	if len(got) != 1 || !got[0].encrypted || got[0].auth != "\x00schule\x00geheim" || !strings.Contains(got[0].data, "Hallo Mirjam") {
		t.Fatalf("the server got: %+v", got)
	}
	// A wrong password is a rejection, not an outage.
	if err := mailer("falsch", server.roots).Send(ctx, msg); jobs.Class(err) != notify.ClassRejected {
		t.Fatalf("wrong password: %v", err)
	}
	// A certificate nobody vouches for: no password is sent, nothing is delivered.
	if err := mailer("geheim", nil).Send(ctx, msg); jobs.Class(err) != notify.ClassUnavailable {
		t.Fatalf("unknown certificate: %v", err)
	}
	if got := server.messages(); len(got) != 1 {
		t.Fatalf("%d messages, want only the first", len(got))
	}
}

func TestSMTP_refusalsOfTheServerAreRejections(t *testing.T) {
	ctx := context.Background()
	msg := notify.Message{To: []string{"mirjam@example.ch"}, Subject: "x", Text: "y"}
	for name, c := range map[string]struct {
		opts  serverOptions
		class string
	}{
		"the sender": {serverOptions{refuse: "MAIL"}, notify.ClassRejected},
		// A 550 to RCPT TO is a hard bounce (UJ-17.S16): the address is wrong, not the server.
		"the recipient":             {serverOptions{refuse: "RCPT"}, notify.ClassRecipientRejected},
		"the recipient for a while": {serverOptions{refuse: "RCPT", temporary: true}, notify.ClassRejected},
		"the data":                  {serverOptions{refuse: "DATA"}, notify.ClassRejected},
		"the message":               {serverOptions{refuse: "."}, notify.ClassRejected},
	} {
		server := startSMTP(t, c.opts)
		s := &notify.SMTP{Addr: server.addr, From: testfx.Sender, Clock: clocktest.NewFakeClock(instant), Log: quiet(), DeliverReserved: true}
		err := s.Send(ctx, msg)
		if jobs.Class(err) != c.class {
			t.Errorf("the server refuses %s: %v, want class %s", name, err, c.class)
		}
		if notify.RecipientRejected(err) != (c.class == notify.ClassRecipientRejected) {
			t.Errorf("the server refuses %s: RecipientRejected is %v", name, notify.RecipientRejected(err))
		}
		if got := server.messages(); len(got) != 0 {
			t.Errorf("the server refuses %s, yet %d messages were delivered", name, len(got))
		}
	}
	// A server that greets with an error.
	server := startSMTP(t, serverOptions{refuse: "GREETING"})
	s := &notify.SMTP{Addr: server.addr, From: testfx.Sender, Clock: clocktest.NewFakeClock(instant), Log: quiet(), DeliverReserved: true}
	if err := s.Send(ctx, msg); jobs.Class(err) != notify.ClassUnavailable {
		t.Errorf("a server that is not ready: %v", err)
	}
}

func TestSMTP_noServerAndASilentServer(t *testing.T) {
	msg := notify.Message{To: []string{"mirjam@example.ch"}, Subject: "x", Text: "y"}
	s := func(addr string) *notify.SMTP {
		return &notify.SMTP{Addr: addr, From: testfx.Sender, Clock: clocktest.NewFakeClock(instant), Log: quiet(), DeliverReserved: true}
	}
	// Nothing listens.
	if err := s("127.0.0.1:1").Send(context.Background(), msg); jobs.Class(err) != notify.ClassUnavailable {
		t.Fatalf("no server: %v", err)
	}
	// A context that is done: no dial.
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s("127.0.0.1:1").Send(done, msg); jobs.Class(err) != notify.ClassUnavailable {
		t.Fatalf("cancelled: %v", err)
	}

	// A server that greets and then never says a word: the context ends the wait. That it has heard the client proves that the client waits for an answer:
	// an accepted connection alone may still be on its way out of the client's dial.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := silent.Accept()
		if err != nil {
			return
		}
		if _, err := io.WriteString(conn, "220 ready\r\n"); err == nil {
			_, _ = bufio.NewReader(conn).ReadString('\n') // EHLO
		}
		accepted <- conn
	}()
	ctx, stop := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- s(silent.Addr().String()).Send(ctx, msg) }()
	conn := <-accepted // the client is connected and waits for the answer
	defer conn.Close()
	stop() // a shutdown
	select {
	case err := <-result:
		if jobs.Class(err) != notify.ClassUnavailable || !errors.Is(err, context.Canceled) {
			t.Fatalf("silent server: %v, want the context's error as %s", err, notify.ClassUnavailable)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Send did not end with its context")
	}
}

// ---- a local SMTP server -------------------------------------------------------------------------
//
// Mailpit, which the other tests use, offers neither STARTTLS nor authentication and refuses
// nothing. This is a local server in the sense of AGENTS.md §6.1 (like an httptest server for an
// OAuth provider): it speaks the protocol on a loopback port and records what it was given.

type serverOptions struct {
	tls      bool   // offer STARTTLS
	user     string // offer AUTH PLAIN and accept only this user and password
	password string
	refuse   string // "GREETING", "MAIL", "RCPT", "DATA" or "." (the end of the message)
	// temporary refuses RCPT with a 4xx answer instead of 550.
	temporary bool
}

type received struct {
	from      string
	to        []string
	data      string
	auth      string // the decoded AUTH PLAIN answer
	encrypted bool
}

type smtpServer struct {
	addr  string
	roots *x509.CertPool
	mu    sync.Mutex
	got   []received
}

func (s *smtpServer) messages() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]received(nil), s.got...)
}

func startSMTP(t *testing.T, opts serverOptions) *smtpServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &smtpServer{addr: listener.Addr().String()}
	var config *tls.Config
	if opts.tls {
		config, s.roots = selfSigned(t)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		listener.Close()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				s.serve(conn, config, opts)
			}()
		}
	}()
	return s
}

func (s *smtpServer) serve(conn net.Conn, config *tls.Config, opts serverOptions) {
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	if opts.refuse == "GREETING" {
		say("421 not ready")
		return
	}
	say("220 localhost ESMTP")
	var msg received
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		refused := opts.refuse == verb
		switch verb {
		case "EHLO", "HELO":
			extensions := []string{"localhost"}
			if config != nil && !msg.encrypted {
				extensions = append(extensions, "STARTTLS")
			}
			if opts.user != "" {
				extensions = append(extensions, "AUTH PLAIN")
			}
			for i, extension := range extensions {
				separator := "-"
				if i == len(extensions)-1 {
					separator = " "
				}
				say("250" + separator + extension)
			}
		case "STARTTLS":
			say("220 go ahead")
			secure := tls.Server(conn, config)
			if err := secure.Handshake(); err != nil {
				return
			}
			conn, r, msg.encrypted = secure, bufio.NewReader(secure), true
		case "AUTH":
			answer, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, "AUTH PLAIN "))
			if string(answer) != "\x00"+opts.user+"\x00"+opts.password {
				say("535 authentication failed")
				continue
			}
			msg.auth = string(answer)
			say("235 ok")
		case "MAIL":
			if refused {
				say("550 sender refused")
				continue
			}
			msg.from = strings.Trim(strings.TrimPrefix(line, "MAIL FROM:"), "<>")
			if cut := strings.Index(msg.from, ">"); cut >= 0 {
				msg.from = msg.from[:cut]
			}
			say("250 ok")
		case "RCPT":
			if refused && opts.temporary {
				say("450 mailbox busy")
				continue
			}
			if refused {
				say("550 no such user")
				continue
			}
			msg.to = append(msg.to, strings.Trim(strings.TrimPrefix(line, "RCPT TO:"), "<>"))
			say("250 ok")
		case "DATA":
			if refused {
				say("554 no data")
				continue
			}
			say("354 end with a dot")
			var data strings.Builder
			for {
				part, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if part == ".\r\n" {
					break
				}
				data.WriteString(part)
			}
			if opts.refuse == "." {
				say("552 too large")
				continue
			}
			msg.data = data.String()
			s.mu.Lock()
			s.got = append(s.got, msg)
			s.mu.Unlock()
			say("250 queued")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("502 unknown command")
		}
	}
}

// selfSigned returns a certificate for 127.0.0.1 and the pool that trusts it.
func selfSigned(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}, roots
}
