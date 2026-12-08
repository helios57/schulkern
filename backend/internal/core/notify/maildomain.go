package notify

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
)

// MailDomain is the one domain every address of the public demo has (SCHULKERN_DEMO_MAIL_DOMAIN,
// REQ-TECH-QA-012, owner 2026-12-08): the personas' role addresses, the roster, and every address a
// visitor enters. "" allows every address (a school's installation and a test instance). It is the
// single check of every write path that stores an address and of the mail transport (notify).
type MailDomain string

// ErrOutsideMailDomain refuses an address of another domain on the demo.
var ErrOutsideMailDomain = errors.New("notify: on the demo only addresses of the demo's mail domain are allowed")

// ParseMailDomain reads a domain ("schulkern.ch"): lower case, a valid address domain.
func ParseMailDomain(raw string) (MailDomain, error) {
	d := strings.ToLower(strings.TrimSpace(raw))
	if d == "" {
		return "", nil
	}
	if strings.ContainsAny(d, "@ ") || !strings.Contains(d, ".") {
		return "", errors.New("not a mail domain")
	}
	if a, err := mail.ParseAddress("demo@" + d); err != nil || a.Address != "demo@"+d || !plainAddress(a.Address) {
		return "", errors.New("not a mail domain")
	}
	return MailDomain(d), nil
}

// Allows reports whether the address may be stored or mailed to: always without a domain, else
// only an address of exactly that domain.
func (d MailDomain) Allows(email string) bool {
	if d == "" {
		return true
	}
	i := strings.LastIndexByte(email, '@')
	return i > 0 && strings.EqualFold(strings.TrimSpace(email[i+1:]), string(d))
}

// Check is Allows as an error: ErrOutsideMailDomain for an address of another domain.
func (d MailDomain) Check(email string) error {
	if !d.Allows(email) {
		return ErrOutsideMailDomain
	}
	return nil
}

// Guard is the last check before the transport (REQ-TECH-QA-012): on the demo, a recipient outside
// Domain is dropped and never sent to; the drop is logged without the address. A message left
// without a recipient is not sent at all.
type Guard struct {
	Next   Mailer
	Domain MailDomain
	Log    *slog.Logger
}

// Send passes msg on with only the recipients the domain allows.
func (g Guard) Send(ctx context.Context, msg Message) error {
	kept := make([]string, 0, len(msg.To))
	for _, to := range msg.To {
		if g.Domain.Allows(to) {
			kept = append(kept, to)
		}
	}
	if dropped := len(msg.To) - len(kept); dropped > 0 {
		g.Log.Warn("mail: recipients outside the demo mail domain are not sent to", "dropped", dropped)
	}
	if len(kept) == 0 && len(msg.To) > 0 {
		return nil
	}
	msg.To = kept
	return g.Next.Send(ctx, msg)
}
