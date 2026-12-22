package testfx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/notify"
)

const (
	// EnvSMTPAddr names the shared Mailpit's SMTP port (host:port).
	EnvSMTPAddr = "SCHULKERN_TEST_SMTP_ADDR"
	// EnvMailpitURL names the shared Mailpit's API.
	EnvMailpitURL = "SCHULKERN_TEST_MAILPIT_URL"
)

// Mailbox is a test's own corner of the one shared Mailpit (AGENTS.md §6.8):
// a mailer that sends through the real SMTP transport (notify.SMTP) with every
// recipient tagged by a name unique to this test, and a reader for exactly
// that mail. Mailpit is never cleared and never read as a whole, so parallel
// tests do not see each other's mail. The journey harness does the same with
// the database name (cmd/schulkern-e2e/mail.go).
type Mailbox struct {
	tag  string
	smtp *notify.SMTP
	api  string
	// refused is the seed address of Refuse.
	refused atomic.Pointer[string]
}

var _ notify.Mailer = (*Mailbox)(nil)

// Sender is the sender address of every mail a Mailbox sends.
const Sender = "schule@demo.schulkern.test"

// NewMailbox returns a mailbox whose Date headers come from c. It fails the
// test when the environment names no Mailpit (the gates and ci/dev.sh do).
func NewMailbox(t testing.TB, c clock.Clock) *Mailbox {
	t.Helper()
	addr, api := os.Getenv(EnvSMTPAddr), os.Getenv(EnvMailpitURL)
	if addr == "" || api == "" {
		t.Fatalf("testfx: %s and %s are not set; run the tests through ci/gates.sh or ci/dev.sh", EnvSMTPAddr, EnvMailpitURL)
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("testfx: %v", err)
	}
	return &Mailbox{
		tag: "t" + hex.EncodeToString(b[:]),
		api: api,
		smtp: &notify.SMTP{
			Addr: addr, From: Sender, Clock: c, DeliverReserved: true,
			Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
	}
}

// Address is where Mailpit holds this test's mail to a seed address: "<local>+<tag>@<domain>".
func (m *Mailbox) Address(seedAddress string) string {
	local, domain, _ := strings.Cut(seedAddress, "@")
	return local + "+" + m.tag + "@" + domain
}

// Refuse makes the mailbox refuse every message to a seed address, as a mail server does with an address it does not know; "" ends it.
func (m *Mailbox) Refuse(seedAddress string) { m.refused.Store(&seedAddress) }

// Send tags every recipient and hands the message to the SMTP transport.
func (m *Mailbox) Send(ctx context.Context, msg notify.Message) error {
	to := make([]string, len(msg.To))
	for i, address := range msg.To {
		if strings.Contains(address, "+") || !strings.Contains(address, "@") {
			return fmt.Errorf("testfx: %q is not a seed address (name@domain without a tag)", address)
		}
		if refused := m.refused.Load(); refused != nil && *refused == address {
			return errors.New("testfx: 550 no such mailbox")
		}
		to[i] = m.Address(address)
	}
	msg.To = to
	return m.smtp.Send(ctx, msg)
}

// Mail is one message as Mailpit holds it.
type Mail struct {
	From    string
	To      []string
	Subject string
	Text    string
	Date    time.Time
}

// To returns the mail this test sent to a seed address, newest first. Mailpit
// stores a message before its SMTP server accepts it, so what was sent is
// there when Send has returned.
func (m *Mailbox) To(t testing.TB, seedAddress string) []Mail {
	t.Helper()
	tagged := m.Address(seedAddress)
	var found struct{ Messages []struct{ ID string } }
	m.get(t, "/api/v1/search?limit=200&query="+url.QueryEscape(`to:"`+tagged+`"`), &found)
	var out []Mail
	for _, summary := range found.Messages {
		var d struct {
			From    struct{ Address string }
			To      []struct{ Address string }
			Subject string
			Text    string
			Date    time.Time
		}
		m.get(t, "/api/v1/message/"+summary.ID, &d)
		mail := Mail{From: d.From.Address, Subject: d.Subject, Text: d.Text, Date: d.Date}
		mine := false
		for _, to := range d.To {
			mail.To = append(mail.To, to.Address)
			mine = mine || to.Address == tagged // the search also matches parts of an address
		}
		if mine {
			out = append(out, mail)
		}
	}
	return out
}

func (m *Mailbox) get(t testing.TB, path string, into any) {
	t.Helper()
	res, err := http.Get(m.api + path)
	if err != nil {
		t.Fatalf("testfx: Mailpit: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("testfx: Mailpit GET %s: %s", path, res.Status)
	}
	if err := json.NewDecoder(res.Body).Decode(into); err != nil {
		t.Fatalf("testfx: Mailpit GET %s: %v", path, err)
	}
}
