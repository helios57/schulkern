//go:build e2e

package main

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/smtp"
	"strings"
	"time"
)

// message is one plain-text mail.
type message struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}

// taggedMailer is the mail transport of the test build, and its only one.
//
// Every test server runs on a clone of one fixture template, so the seeded
// personas have the same addresses in every clone, and all servers of a run
// hand their mail to one shared Mailpit (AGENTS.md §6.8). To keep the tests
// apart, this transport adds the name of the server's database to the local
// part of every recipient, in the envelope and in the To header:
//
//	nora.keller@demo.schulkern.test  ->  nora.keller+schulkern_t_3f9c…@demo.schulkern.test
//
// e2e/fixtures/mail.ts computes the same address from the seed address and
// reads only that mail. From slice K2 the app's mailer sends through this
// transport in the test build; until then POST /mail of the control listener
// is its only caller. The release binary has nothing of it.
type taggedMailer struct {
	addr     string // host:port of the SMTP server (SCHULKERN_TEST_SMTP_ADDR)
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

// send hands msg to the SMTP server with every recipient tagged. now is the
// instant of the server's clock; it becomes the Date header.
func (m taggedMailer) send(msg message, now time.Time) error {
	if m.addr == "" {
		return errors.New("SCHULKERN_TEST_SMTP_ADDR is not set")
	}
	if len(msg.To) == 0 {
		return errors.New("a message needs a recipient")
	}
	if msg.From == "" || strings.ContainsAny(msg.From, " \t\r\n<>,;\"") {
		return fmt.Errorf("%q is not a plain sender address", msg.From)
	}
	to := make([]string, len(msg.To))
	for i, address := range msg.To {
		tagged, err := tagRecipient(address, m.database)
		if err != nil {
			return err
		}
		to[i] = tagged
	}

	var raw bytes.Buffer
	fmt.Fprintf(&raw, "From: <%s>\r\n", msg.From)
	fmt.Fprintf(&raw, "To: <%s>\r\n", strings.Join(to, ">, <"))
	fmt.Fprintf(&raw, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&raw, "Date: %s\r\n", now.Format(time.RFC1123Z))
	raw.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	body := quotedprintable.NewWriter(&raw)
	if _, err := body.Write([]byte(msg.Text)); err != nil {
		return err
	}
	if err := body.Close(); err != nil {
		return err
	}
	return smtp.SendMail(m.addr, nil, msg.From, to, raw.Bytes())
}
