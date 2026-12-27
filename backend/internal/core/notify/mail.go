// Package notify sends what the school tells people. Slice K2 holds the email
// transport (stdlib net/smtp); the notification list, preferences and push
// follow in their slices.
//
// Emails are plain text, with the same text in the school's design next to it (brand.go), and are sent by a job (internal/core/jobs), never in a
// request: a request answers the same whether an address exists or not. They
// never hold health or absence details (AGENTS.md §5), and nothing of a
// message is logged.
package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
)

// Message is one email.
type Message struct {
	// From is the sender address; empty means the installation's sender (SMTP_FROM).
	From    string
	To      []string
	Subject string
	Text    string
	// Brand adds the text as HTML in the school's design (Branded sets it); nil sends plain text alone.
	Brand *Brand
	// Attachments are the files that go with it.
	Attachments []Attachment
}

// Attachment is a file of an email.
type Attachment struct {
	Name, Type string // the MIME type
	Data       []byte
}

// Mailer sends a message. The test build wraps the SMTP mailer to tag every
// recipient with its database (cmd/schulkern-e2e); nothing else implements it.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// SendTimeout limits one delivery, from the dial to the server's last answer.
const SendTimeout = 30 * time.Second

// The classes of a delivery error (jobs.Class), stored with the job and logged.
const (
	ClassUnavailable = "smtp_unavailable" // no connection, a timeout, a temporary answer: try again
	ClassRejected    = "smtp_rejected"    // the server refused the sender, a recipient or the message
	ClassInvalid     = "mail_invalid"     // the message itself cannot be sent
	// ClassRecipientRejected: the server refused a recipient for good (a 5xx answer to RCPT TO, a
	// hard bounce): sending again cannot help until the address changes (UJ-17.S16).
	ClassRecipientRejected = "smtp_recipient_rejected"
)

// RecipientRejected reports whether err is a hard bounce: the server refused the address for good.
func RecipientRejected(err error) bool { return jobs.Class(err) == ClassRecipientRejected }

// SMTP is the mailer of the release binary.
type SMTP struct {
	Addr     string // host:port
	User     string // empty: no authentication (Mailpit, a relay that trusts the network)
	Password string
	From     string
	Clock    clock.Clock // the Date header
	Log      *slog.Logger
	// DeliverReserved sends mail to the reserved demo domains too. It is set only in development,
	// where the SMTP server is Mailpit (REQ-TECH-DB-007).
	DeliverReserved bool
	// TLS is the configuration for STARTTLS; nil verifies the server's name against the system roots.
	TLS *tls.Config
}

// reservedDomains never receive real mail: the personas and the demo data live there.
var reservedDomains = []string{"example.ch", "demo.schulkern.test"}

// Reserved reports whether address belongs to a domain of the demo data.
func Reserved(address string) bool {
	_, domain, _ := strings.Cut(address, "@")
	for _, reserved := range reservedDomains {
		if strings.EqualFold(domain, reserved) {
			return true
		}
	}
	return false
}

// plainAddress reports whether address is "local@domain" without anything that could end a
// header line or an SMTP command.
func plainAddress(address string) bool {
	local, domain, found := strings.Cut(address, "@")
	return found && local != "" && domain != "" && !strings.Contains(domain, "@") &&
		!strings.ContainsAny(address, " \t\r\n<>,;\"") && isASCII(address)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 || s[i] < 0x20 {
			return false
		}
	}
	return true
}

// Build returns the message as it goes over the wire. now becomes the Date header.
func Build(msg Message, now time.Time) ([]byte, error) {
	if len(msg.To) == 0 {
		return nil, errors.New("notify: a message needs a recipient")
	}
	if !plainAddress(msg.From) {
		return nil, errors.New("notify: the sender is not a plain address (name@domain)")
	}
	for _, to := range msg.To {
		if !plainAddress(to) {
			return nil, errors.New("notify: a recipient is not a plain address (name@domain)")
		}
	}
	if strings.ContainsAny(msg.Subject, "\r\n") || msg.Subject == "" {
		return nil, errors.New("notify: a message needs a subject of one line")
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, fmt.Errorf("notify: %w", err)
	}
	_, domain, _ := strings.Cut(msg.From, "@")

	var raw bytes.Buffer
	fmt.Fprintf(&raw, "From: <%s>\r\n", msg.From)
	fmt.Fprintf(&raw, "To: <%s>\r\n", strings.Join(msg.To, ">, <"))
	fmt.Fprintf(&raw, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&raw, "Date: %s\r\n", now.Format(time.RFC1123Z))
	fmt.Fprintf(&raw, "Message-ID: <%x@%s>\r\n", id, domain)
	// A login link or a notice is not what an out-of-office reply should answer.
	raw.WriteString("Auto-Submitted: auto-generated\r\n")
	raw.WriteString("MIME-Version: 1.0\r\n")
	if len(msg.Attachments) > 0 {
		if err := mixedBody(&raw, msg); err != nil {
			return nil, fmt.Errorf("notify: %w", err)
		}
		return raw.Bytes(), nil
	}
	if err := textBody(&raw, msg); err != nil {
		return nil, fmt.Errorf("notify: %w", err)
	}
	return raw.Bytes(), nil
}

// textBody writes the type and the body of the text alone.
func textBody(raw *bytes.Buffer, msg Message) error {
	if msg.Brand != nil {
		return brandedBody(raw, msg)
	}
	raw.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	body := quotedprintable.NewWriter(raw)
	_, _ = body.Write([]byte(msg.Text)) // a bytes.Buffer never fails
	return body.Close()
}

// mixedBody writes the type and the body of a message with files: the text first, then each file.
func mixedBody(raw *bytes.Buffer, msg Message) error {
	mixed := multipart.NewWriter(raw)
	fmt.Fprintf(raw, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n--%s\r\n", mixed.Boundary(), mixed.Boundary())
	if err := textBody(raw, msg); err != nil {
		return err
	}
	for _, a := range msg.Attachments {
		// The writer knows of no part before the first file, so the line that ends the text is written here.
		raw.WriteString("\r\n")
		fmt.Fprintf(raw, "--%s\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: %s\r\n\r\n",
			mixed.Boundary(), a.Type, mime.FormatMediaType("attachment", map[string]string{"filename": a.Name}))
		base64Lines(raw, a.Data)
	}
	fmt.Fprintf(raw, "\r\n--%s--\r\n", mixed.Boundary())
	return nil
}

// base64Lines writes data in lines of at most 76 characters (RFC 2045).
func base64Lines(w io.Writer, data []byte) {
	for line := range slices.Chunk(data, 57) {
		_, _ = io.WriteString(w, base64.StdEncoding.EncodeToString(line)+"\r\n") // a buffer never fails
	}
}

// Send delivers msg. Its I/O is limited by ctx and by SendTimeout: the
// connection's deadline is the context's, and a cancelled context cuts the
// connection. The error carries its class (jobs.Class).
func (s *SMTP) Send(ctx context.Context, msg Message) error {
	if msg.From == "" {
		msg.From = s.From
	}
	if !s.DeliverReserved {
		kept := make([]string, 0, len(msg.To))
		for _, to := range msg.To {
			if !Reserved(to) {
				kept = append(kept, to)
			}
		}
		if len(kept) == 0 && len(msg.To) > 0 {
			s.Log.Info("mail to a reserved demo address is not sent in this environment")
			return nil
		}
		msg.To = kept
	}
	raw, err := Build(msg, s.Clock.Now())
	if err != nil {
		return jobs.Classify(ClassInvalid, err)
	}

	ctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return jobs.Classify(ClassUnavailable, err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	// A shutdown must not wait for a slow server: the cancelled context closes the connection.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	host, _, _ := net.SplitHostPort(s.Addr)
	if err := s.deliver(conn, host, msg, raw); err != nil {
		if ctx.Err() != nil {
			return jobs.Classify(ClassUnavailable, ctx.Err())
		}
		return err
	}
	return nil
}

func (s *SMTP) deliver(conn net.Conn, host string, msg Message, raw []byte) error {
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return jobs.Classify(ClassUnavailable, err)
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		config := s.TLS
		if config == nil {
			config = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		}
		if err := client.StartTLS(config); err != nil {
			return jobs.Classify(ClassUnavailable, err)
		}
	}
	if s.User != "" {
		// PlainAuth refuses to send the password over a connection without TLS (except to localhost).
		if err := client.Auth(smtp.PlainAuth("", s.User, s.Password, host)); err != nil {
			return jobs.Classify(ClassRejected, err)
		}
	}
	if err := client.Mail(msg.From); err != nil {
		return jobs.Classify(ClassRejected, err)
	}
	for _, to := range msg.To {
		if err := client.Rcpt(to); err != nil {
			var answer *textproto.Error
			if errors.As(err, &answer) && answer.Code >= 500 {
				return jobs.Classify(ClassRecipientRejected, err)
			}
			return jobs.Classify(ClassRejected, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return jobs.Classify(ClassRejected, err)
	}
	if _, err := w.Write(raw); err != nil {
		return jobs.Classify(ClassUnavailable, err)
	}
	if err := w.Close(); err != nil {
		return jobs.Classify(ClassRejected, err)
	}
	// The message is accepted; a failing QUIT changes nothing about that.
	_ = client.Quit()
	return nil
}
