package notify_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// kept is a mailer that keeps what it is handed, as the wire form an SMTP server gets.
type kept struct{ msg notify.Message }

func (k *kept) Send(_ context.Context, msg notify.Message) error { k.msg = msg; return nil }

// mailerFunc is a mailer of one function.
type mailerFunc func(context.Context, notify.Message) error

func (f mailerFunc) Send(ctx context.Context, msg notify.Message) error { return f(ctx, msg) }

// parts reads the parts of a multipart body in order, those of a nested multipart too.
func parts(t *testing.T, contentType string, body io.Reader) map[string]string {
	t.Helper()
	kind, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(kind, "multipart/") {
		t.Fatalf("not a multipart: %s", contentType)
	}
	out := map[string]string{}
	r := multipart.NewReader(body, params["boundary"])
	for {
		p, err := r.NextPart() // decodes quoted-printable
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		inner := p.Header.Get("Content-Type")
		if strings.HasPrefix(inner, "multipart/") {
			for k, v := range parts(t, inner, p) {
				out[k] = v
			}
			continue
		}
		data, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		name, _, _ := mime.ParseMediaType(inner)
		out[name] = string(data)
		if id := p.Header.Get("Content-ID"); id != "" {
			out["id"] = id
		}
	}
}

// UJ-11.S7: every email carries the text as it is and the same text as HTML in the school's colour, with its logo inside the
// email; nothing is loaded from the network, and what a person typed is escaped.
func TestBranded_theTextAndTheSchoolsLook(t *testing.T) {
	ctx, pool := context.Background(), testfx.NewPool(t)
	text := "Hallo Mirjam & <b>Reto</b>\n\nMelde dich an:\nhttps://schule.example.ch/login/confirm#abc\n\nFreundliche Grüsse"
	var out kept
	branded := notify.NewBranded(&out, pool)
	send := func() map[string]string {
		t.Helper()
		if err := branded.Send(ctx, notify.Message{From: "schule@example.ch", To: []string{"mirjam@example.ch"}, Subject: "Anmelden", Text: text}); err != nil {
			t.Fatal(err)
		}
		raw, err := notify.Build(out.msg, testfx.FixtureStart())
		if err != nil {
			t.Fatal(err)
		}
		m, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		got := parts(t, m.Header.Get("Content-Type"), m.Body)
		if strings.ReplaceAll(got["text/plain"], "\r\n", "\n") != text {
			t.Errorf("the plain text changed: %q", got["text/plain"])
		}
		return got
	}
	// Without a logo: the short name in the colour of Aare.
	got := send()
	page := got["text/html"]
	school, _ := settings.ReadSchool(ctx, pool)
	for _, want := range []string{"#00708e", ">" + school.ShortName + "<", "Mirjam &amp; &lt;b&gt;Reto&lt;/b&gt;",
		`<a href="https://schule.example.ch/login/confirm#abc" style="`, "Freundliche Grüsse"} {
		if !strings.Contains(page, want) {
			t.Errorf("the HTML lacks %q", want)
		}
	}
	if strings.Contains(page, "<img") || got["image/png"] != "" {
		t.Error("a logo without one")
	}

	// With a theme and a logo.
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewNRGBA(image.Rect(0, 0, 200, 200))); err != nil {
		t.Fatal(err)
	}
	logo, err := settings.CleanLogo(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	theme := settings.DefaultTheme()
	theme.Hue = 155
	if _, _, _, err := settings.SaveTheme(ctx, pool, testfx.FixtureStart(), 0, theme, settings.LogoChange{New: logo}); err != nil {
		t.Fatal(err)
	}
	got = send()
	page = got["text/html"]
	if !strings.Contains(page, settings.PrimaryHex(theme)) || strings.Contains(page, "#00708e") {
		t.Error("the email does not carry the new colour")
	}
	if !strings.Contains(page, `src="cid:`+strings.Trim(got["id"], "<>")+`"`) || strings.Contains(page, `src="http`) {
		t.Error("the logo is not the picture inside the email")
	}
	picture, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(got["image/png"], "\r\n", ""))
	if err != nil || !bytes.Equal(picture, logo) {
		t.Errorf("the picture: %d bytes, %v; want %d", len(picture), err, len(logo))
	}

	// A detailed logo of a megabyte does not travel with every email: it is as small as in the printouts, and still the picture.
	dice := rand.New(rand.NewPCG(5, 6))
	noise := image.NewNRGBA(image.Rect(0, 0, 500, 250))
	for i := range noise.Pix {
		noise.Pix[i] = uint8(dice.IntN(256))
	}
	raw.Reset()
	if err := png.Encode(&raw, noise); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := settings.SaveTheme(ctx, pool, testfx.FixtureStart(), 1, theme, settings.LogoChange{New: raw.Bytes()}); err != nil {
		t.Fatal(err)
	}
	picture, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(send()["image/png"], "\r\n", ""))
	if err != nil || raw.Len() < 200<<10 || len(picture) > 64<<10 {
		t.Errorf("a logo of %d bytes travels with %d, %v", raw.Len(), len(picture), err)
	}
	if small, err := png.DecodeConfig(bytes.NewReader(picture)); err != nil || small.Width < 100 || small.Width != 2*small.Height {
		t.Errorf("the small logo: %+v, %v", small, err)
	}

	// The logo is read and shrunk once per version of the theme, also by emails that leave at the same time.
	if _, err := pool.Exec(ctx, `UPDATE school_settings SET logo = NULL`); err != nil {
		t.Fatal(err)
	}
	if again, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(send()["image/png"], "\r\n", "")); err != nil || !bytes.Equal(again, picture) {
		t.Errorf("the logo of the same version: %d bytes, %v; want %d", len(again), err, len(picture))
	}
	if _, _, _, err := settings.SaveTheme(ctx, pool, testfx.FixtureStart(), 2, theme, settings.LogoChange{New: logo}); err != nil {
		t.Fatal(err)
	}
	logos := make([][]byte, 8)
	together := notify.NewBranded(mailerFunc(func(_ context.Context, m notify.Message) error {
		i, err := strconv.Atoi(m.Subject)
		logos[i] = m.Brand.Logo
		return err
	}), pool)
	var wg sync.WaitGroup
	for i := range logos {
		wg.Go(func() {
			if err := together.Send(ctx, notify.Message{Subject: strconv.Itoa(i)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i, l := range logos {
		if !bytes.Equal(l, logo) {
			t.Errorf("email %d carries %d bytes, want the new logo", i, len(l))
		}
	}
	if picture, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(send()["image/png"], "\r\n", "")); err != nil || !bytes.Equal(picture, logo) {
		t.Errorf("the logo of the next version: %d bytes, %v; want %d", len(picture), err, len(logo))
	}

	// Without the database the email waits for the next attempt.
	if _, err := pool.Exec(ctx, `ALTER TABLE school_settings RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if err := branded.Send(ctx, notify.Message{}); jobs.Class(err) != "database" {
		t.Errorf("without the table: %v", err)
	}
}
