package testfx

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
)

// Client is a person's browser as a script plays it against a running release binary or the
// rehearsal's cluster: real sign-in links from Mailpit, real second-factor codes from the real
// clock, a real socket. Unlike the journey harness it has no control listener: it waits for what
// the installation does by itself (testfx.Eventually).
type Client struct {
	T testing.TB
	// Base is where the requests go (http://127.0.0.1:port, or a node port of the rehearsal).
	Base string
	// Origin is the installation's SCHULKERN_BASE_URL: the socket's Origin header.
	Origin string
	// Mailpit is the Mailpit API (http://host:8025).
	Mailpit string
	HTTP    *http.Client
	Clock   clock.Clock
}

// NewClient returns a client with a plain HTTP client and the system clock.
func NewClient(t testing.TB, base, origin, mailpit string) *Client {
	return &Client{T: t, Base: strings.TrimSuffix(base, "/"), Origin: origin, Mailpit: strings.TrimSuffix(mailpit, "/"),
		HTTP: &http.Client{Timeout: 15 * time.Second}, Clock: clock.SystemClock{}}
}

// Post sends a POST with a JSON body and the cookies; the caller closes the body.
func (c *Client) Post(path, body string, cookies []*http.Cookie) *http.Response {
	c.T.Helper()
	req, _ := http.NewRequest(http.MethodPost, c.Base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	req.Header.Set("X-Schulkern-Account", AccountOf(c.HTTP, c.Base, cookies))
	res, err := c.HTTP.Do(req)
	if err != nil {
		c.T.Fatalf("POST %s: %v", path, err)
	}
	return res
}

// AccountOf is the account the cookies belong to, as a page of that person names it with its requests (httpapi.AccountHeader); "" for none.
func AccountOf(client *http.Client, base string, cookies []*http.Cookie) string {
	if len(cookies) == 0 {
		return ""
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/auth/session", nil)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var who struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(res.Body).Decode(&who)
	return who.ID
}

// Status is the status of a GET (0 when the request failed).
func (c *Client) Status(path string) int {
	res, err := c.HTTP.Get(c.Base + path)
	if err != nil {
		return 0
	}
	res.Body.Close()
	return res.StatusCode
}

// MailpitMessage is a message as the Mailpit API lists it.
type MailpitMessage struct {
	ID      string
	Subject string
	To      []struct{ Address string }
}

// MailTo lists the messages Mailpit holds for exactly this address, newest first.
func (c *Client) MailTo(address string) []MailpitMessage {
	c.T.Helper()
	var found struct{ Messages []MailpitMessage }
	c.getJSON(c.Mailpit+"/api/v1/search?limit=200&query="+url.QueryEscape(`to:"`+address+`"`), &found)
	var out []MailpitMessage
	for _, m := range found.Messages {
		if slices.ContainsFunc(m.To, func(to struct{ Address string }) bool { return strings.EqualFold(to.Address, address) }) {
			out = append(out, m)
		}
	}
	return out
}

// MailText is the plain text of a message.
func (c *Client) MailText(id string) string {
	c.T.Helper()
	var m struct{ Text string }
	c.getJSON(c.Mailpit+"/api/v1/message/"+id, &m)
	return m.Text
}

func (c *Client) getJSON(u string, into any) {
	c.T.Helper()
	res, err := c.HTTP.Get(u)
	if err != nil {
		c.T.Fatalf("GET %s: %v", u, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		c.T.Fatalf("GET %s: %s", u, res.Status)
	}
	if err := json.NewDecoder(res.Body).Decode(into); err != nil {
		c.T.Fatalf("GET %s: %v", u, err)
	}
}

var signInLink = regexp.MustCompile(`/login/(?:confirm|recovery)#([A-Za-z0-9_-]{43})(\s|$)`)

// SignIn asks for a sign-in link, waits until the installation has mailed it, and confirms it:
// the session's cookies.
func (c *Client) SignIn(email string) []*http.Cookie {
	c.T.Helper()
	before := len(c.MailTo(email))
	res := c.Post("/auth/magic-link", `{"email":"`+email+`"}`, nil)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		c.T.Fatalf("POST /auth/magic-link: %d", res.StatusCode)
	}
	var mails []MailpitMessage
	Eventually(c.T, "the sign-in link is mailed", func() bool {
		mails = c.MailTo(email)
		return len(mails) > before
	})
	return c.Confirm(c.MailText(mails[0].ID))
}

// Confirm confirms the sign-in link in a mail's text.
func (c *Client) Confirm(text string) []*http.Cookie {
	c.T.Helper()
	m := signInLink.FindStringSubmatch(text)
	if m == nil {
		c.T.Fatal("the mail holds no sign-in link")
	}
	res := c.Post("/auth/magic-link/confirm", `{"token":"`+m[1]+`"}`, nil)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		c.T.Fatalf("confirm: %d", res.StatusCode)
	}
	return res.Cookies()
}

// SessionState is what GET /auth/session says (FULL, MFA_SETUP_REQUIRED, MFA_REQUIRED …).
func (c *Client) SessionState(cookies []*http.Cookie) string {
	c.T.Helper()
	req, _ := http.NewRequest(http.MethodGet, c.Base+"/auth/session", nil)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		c.T.Fatal(err)
	}
	defer res.Body.Close()
	var who struct{ State string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&who) != nil {
		c.T.Fatalf("GET /auth/session: %d", res.StatusCode)
	}
	return who.State
}

// SetUpSecondFactor sets up the second factor of a session in MFA_SETUP_REQUIRED with a code
// from the real clock, and returns the secret.
func (c *Client) SetUpSecondFactor(cookies []*http.Cookie) string {
	c.T.Helper()
	res := c.Post("/auth/totp/setup", "", cookies)
	var setup struct{ Secret string }
	err := json.NewDecoder(res.Body).Decode(&setup)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || err != nil {
		c.T.Fatalf("POST /auth/totp/setup: %d", res.StatusCode)
	}
	code, err := auth.TOTPCode(setup.Secret, c.Clock.Now())
	if err != nil {
		c.T.Fatal(err)
	}
	if res := c.Post("/auth/totp/activate", `{"code":"`+code+`"}`, cookies); res.StatusCode != http.StatusOK {
		res.Body.Close()
		c.T.Fatalf("POST /auth/totp/activate: %d", res.StatusCode)
	} else {
		res.Body.Close()
	}
	return setup.Secret
}

// FullSession signs in; a staff member sets up the second factor first.
func (c *Client) FullSession(email string) []*http.Cookie {
	c.T.Helper()
	cookies := c.SignIn(email)
	switch state := c.SessionState(cookies); state {
	case "FULL":
	case "MFA_SETUP_REQUIRED":
		c.SetUpSecondFactor(cookies)
		if state := c.SessionState(cookies); state != "FULL" {
			c.T.Fatalf("after the set-up of the second factor: %s", state)
		}
	default:
		c.T.Fatalf("signed in to the state %q", state)
	}
	return cookies
}

// Socket fetches a ticket and opens the app's socket as the browser does.
func (c *Client) Socket(cookies []*http.Cookie) *RPC {
	c.T.Helper()
	res := c.Post("/auth/ws-ticket", "", cookies)
	var answer struct{ Ticket string }
	err := json.NewDecoder(res.Body).Decode(&answer)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || err != nil {
		c.T.Fatalf("POST /auth/ws-ticket: %d", res.StatusCode)
	}
	socket := Handshake(c.T, c.Base+"/rpc", c.Origin, "nggorpc.v1", "nggorpc.ticket."+answer.Ticket)
	if socket.Status != http.StatusSwitchingProtocols {
		c.T.Fatalf("upgrade: %d", socket.Status)
	}
	c.T.Cleanup(socket.Close)
	return NewRPC(c.T, socket)
}

// Subscribe opens EventService.Subscribe and reads its first batch; it returns the stream.
func Subscribe(t testing.TB, rpc *RPC) uint32 {
	t.Helper()
	stream := rpc.Open("/schulkern.events.v1.EventService/Subscribe", &eventsv1.SubscribeRequest{})
	var first eventsv1.SubscribeResponse
	if r, ok := rpc.Recv(stream, &first); !ok {
		t.Fatalf("Subscribe ended at once: %+v", r)
	}
	return stream
}

// NextEvents reads batches of the stream until one holds events (heartbeats hold none).
func NextEvents(t testing.TB, rpc *RPC, stream uint32) []*eventsv1.Event {
	t.Helper()
	for {
		var batch eventsv1.SubscribeResponse
		if r, ok := rpc.Recv(stream, &batch); !ok {
			t.Fatalf("the event stream ended: %+v", r)
		}
		if len(batch.Events) > 0 {
			return batch.Events
		}
	}
}

// SendFeedback calls FeedbackService.Send and returns its status code (0 = OK).
func SendFeedback(t testing.TB, rpc *RPC, note string) (int, string, *corev1.FeedbackItem) {
	t.Helper()
	var res corev1.FeedbackServiceSendResponse
	code, msg := rpc.Unary("/schulkern.core.v1.FeedbackService/Send",
		&corev1.FeedbackServiceSendRequest{Note: note, Route: "/", Locale: "de-CH", Viewport: "1280 × 800"}, &res)
	return code, msg, res.Item
}

// WaitReady waits until /readyz answers 200.
func (c *Client) WaitReady() {
	c.T.Helper()
	Eventually(c.T, "/readyz answers 200", func() bool { return c.Status("/readyz") == http.StatusOK })
}
