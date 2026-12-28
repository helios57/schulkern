//go:build e2e

package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// taggedMailer is the mail transport of the test build, and its only one.
//
// Every test server runs on a clone of one fixture template, so the seeded
// personas have the same addresses in every clone, and all servers of a run
// hand their mail to one shared Mailpit (AGENTS.md §6.8). To keep the tests
// apart, this transport adds the name of the server's database to the local
// part of every recipient, in the envelope and in the To header:
//
//	nora.keller@example.ch  ->  nora.keller+schulkern_t_3f9c…@example.ch
//
// and hands the message to the mailer of the release wiring (notify.SMTP), so
// a journey sends its mail through the code an installation sends it with.
// e2e/fixtures/mail.ts computes the same address from the seed address and
// reads only that mail. The app's mailer is this transport (app.Options.Mailer),
// and POST /mail of the control listener uses it for tests of the mail fixture
// itself. The release binary has nothing of it.
type taggedMailer struct {
	next     notify.Mailer // nil without SCHULKERN_TEST_SMTP_ADDR: sending fails
	database string
}

// tagRecipient adds "+<database>" to the local part of address.
func tagRecipient(address, database string) (string, error) {
	local, domain, found := strings.Cut(address, "@")
	if !found || local == "" || domain == "" || strings.ContainsAny(address, " \t\r\n<>,;\"+") || strings.Contains(domain, "@") {
		return "", fmt.Errorf("%q is not a plain address without a tag (name@domain)", address)
	}
	return local + "+" + database + "@" + domain, nil
}

// Send hands msg to the SMTP server with every recipient tagged.
func (m taggedMailer) Send(ctx context.Context, msg notify.Message) error {
	if m.next == nil {
		return errors.New("SCHULKERN_TEST_SMTP_ADDR is not set")
	}
	if len(msg.To) == 0 {
		return errors.New("a message needs a recipient")
	}
	to := make([]string, len(msg.To))
	for i, address := range msg.To {
		tagged, err := tagRecipient(address, m.database)
		if err != nil {
			return err
		}
		to[i] = tagged
	}
	msg.To = to
	return m.next.Send(ctx, msg)
}
