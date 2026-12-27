package notify

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"image/png"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"
	"sync"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The emails in the school's design (slice 5A.1; REQ-CUST-GOV-022, UJ-11.S7): next to the plain text, which stays as it is,
// every email carries the same text as HTML with the school's logo and main colour. The HTML loads nothing from the network:
// the logo travels with the email, so no server learns when it is read.

// Brand is the school's look in an email.
type Brand struct {
	// School is the short name, shown in the main colour when there is no logo.
	School string
	// Colour is the main colour as "#rrggbb".
	Colour string
	// Logo is the logo as PNG; nil for none.
	Logo []byte
}

// Branded gives every message the school's look as it is when it is sent, and hands it on.
type Branded struct {
	next Mailer
	db   settings.DB

	// The logo as the emails carry it, of the version of the theme it was made for: a letter to every family reads and shrinks it once.
	mu      sync.Mutex
	logo    []byte
	version int64
	known   bool
}

// NewBranded returns the mailer that gives every message of next the look stored in db.
func NewBranded(next Mailer, db settings.DB) *Branded {
	return &Branded{next: next, db: db}
}

// Send reads the theme and sends the message with it.
func (b *Branded) Send(ctx context.Context, msg Message) error {
	school, err := settings.ReadSchool(ctx, b.db)
	if err != nil {
		return jobs.Classify("database", err)
	}
	theme, err := settings.ReadTheme(ctx, b.db)
	if err != nil {
		return jobs.Classify("database", err)
	}
	logo, err := b.logoOf(ctx, theme.GetVersion())
	if err != nil {
		return err
	}
	msg.Brand = &Brand{School: school.ShortName, Colour: settings.PrimaryHex(theme.GetTheme()), Logo: logo}
	return b.next.Send(ctx, msg)
}

// logoOf returns the logo of a version of the theme as an email carries it, nil for none. Every change of the logo is a new version, also
// the reset of the demo.
func (b *Branded) logoOf(ctx context.Context, version int64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.known && b.version == version {
		return b.logo, nil
	}
	logo, err := settings.ReadLogo(ctx, b.db)
	if err != nil {
		return nil, jobs.Classify("database", err)
	}
	// Every copy of the email carries the logo: a large one gets as small as in the printouts.
	if len(logo) > pdf.MaxSmallLogo {
		picture, err := png.Decode(bytes.NewReader(logo))
		if err != nil {
			return nil, jobs.Classify("logo", err)
		}
		logo = pdf.SmallLogo(picture)
	}
	b.logo, b.version, b.known = logo, version, true
	return logo, nil
}

const logoCID = "logo@schulkern"

// brandedBody writes the MIME type and the body of a message with a brand: the plain text, and as its alternative the HTML
// with the logo.
func brandedBody(raw *bytes.Buffer, msg Message) error {
	alt := multipart.NewWriter(raw)
	fmt.Fprintf(raw, "MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n", alt.Boundary())
	if err := textPart(alt, "text/plain; charset=utf-8", msg.Text); err != nil {
		return err
	}
	if len(msg.Brand.Logo) == 0 {
		if err := textPart(alt, "text/html; charset=utf-8", htmlBody(msg)); err != nil {
			return err
		}
		return alt.Close()
	}
	var inner bytes.Buffer
	rel := multipart.NewWriter(&inner)
	if err := textPart(rel, "text/html; charset=utf-8", htmlBody(msg)); err != nil {
		return err
	}
	pic, err := rel.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"image/png"}, "Content-Transfer-Encoding": {"base64"},
		"Content-ID": {"<" + logoCID + ">"}, "Content-Disposition": {`inline; filename="logo.png"`},
	})
	if err != nil {
		return err
	}
	// Lines of at most 76 characters (RFC 2045).
	for b := base64.StdEncoding.EncodeToString(msg.Brand.Logo); b != ""; {
		n := min(76, len(b))
		if _, err := pic.Write([]byte(b[:n] + "\r\n")); err != nil {
			return err
		}
		b = b[n:]
	}
	if err := rel.Close(); err != nil {
		return err
	}
	part, err := alt.CreatePart(textproto.MIMEHeader{"Content-Type": {fmt.Sprintf("multipart/related; type=\"text/html\"; boundary=%q", rel.Boundary())}})
	if err != nil {
		return err
	}
	if _, err := part.Write(inner.Bytes()); err != nil {
		return err
	}
	return alt.Close()
}

func textPart(w *multipart.Writer, contentType, text string) error {
	part, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}, "Content-Transfer-Encoding": {"quoted-printable"}})
	if err != nil {
		return err
	}
	body := quotedprintable.NewWriter(part)
	if _, err := body.Write([]byte(text)); err != nil {
		return err
	}
	return body.Close()
}

// htmlBody is the text of a message as HTML in the school's look: every paragraph as it is, a line that is only an address as
// a button in the main colour. Everything of the text is escaped.
func htmlBody(msg Message) string {
	b := msg.Brand
	head := fmt.Sprintf(`<strong style="font-size:18px;color:%s">%s</strong>`, b.Colour, html.EscapeString(b.School))
	if len(b.Logo) > 0 {
		head = fmt.Sprintf(`<img src="cid:%s" alt="%s" style="display:block;max-height:56px;max-width:200px">`, logoCID, html.EscapeString(b.School))
	}
	var body strings.Builder
	for _, para := range strings.Split(strings.ReplaceAll(strings.TrimSpace(msg.Text), "\r\n", "\n"), "\n\n") {
		lines := strings.Split(strings.Trim(para, "\n"), "\n")
		for i, line := range lines {
			safe := html.EscapeString(line)
			if (strings.HasPrefix(line, "https://") || strings.HasPrefix(line, "http://")) && !strings.ContainsAny(line, " \t") {
				lines[i] = fmt.Sprintf(`<a href="%s" style="display:inline-block;margin:4px 0;padding:12px 16px;border-radius:8px;background:%s;color:#ffffff;text-decoration:none;word-break:break-all">%s</a>`, safe, b.Colour, safe)
				continue
			}
			lines[i] = safe
		}
		fmt.Fprintf(&body, "<p style=\"margin:0 0 16px\">%s</p>\n", strings.Join(lines, "<br>\n"))
	}
	return fmt.Sprintf(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="margin:0;padding:16px;background:#f3f4f5;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;font-size:16px;line-height:1.45;color:#1f2328">
<div style="max-width:560px;margin:0 auto;background:#ffffff;border-top:4px solid %s">
<div style="padding:20px 24px 0">%s</div>
<div style="padding:20px 24px 8px">
%s</div>
</div>
</body></html>
`, b.Colour, head, body.String())
}
