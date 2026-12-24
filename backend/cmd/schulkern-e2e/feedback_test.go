//go:build e2e

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/app"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"google.golang.org/protobuf/proto"
)

// The feedback steps of UJ-13 that a script drives (slice K4), on the test build with its own
// clone: a tester signs in for real and sends an item over the app's socket, then the AI session's
// routes and the CLI fetch and close it.

// A PNG as the browser sends it after scaling (the server sniffs its signature).
var screenshot = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), bytes.Repeat([]byte{42}, 256)...)

// rpcAs opens the app's socket as a signed-in person, the way the browser does (staff with their
// second factor).
func (h *harness) rpcAs(p seed.Person) *testfx.RPC {
	h.t.Helper()
	cookies := h.fullSession(p)
	_, ticket := h.ticket(cookies)
	socket := h.upgrade(h.ready.URL, ticket)
	if socket.Status != http.StatusSwitchingProtocols {
		h.t.Fatalf("upgrade: %d", socket.Status)
	}
	h.sockets = append(h.sockets, socket)
	return testfx.NewRPC(h.t, socket)
}

// feedback calls a feedback route with the given Authorization header ("" sends none).
func (h *harness) feedback(method, path, auth string) (int, string) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.ready.URL+path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// cloneDSN is the connection string of the server's database clone, as an operator's Job has it.
func (h *harness) cloneDSN() string {
	h.t.Helper()
	admin, err := testfx.AdminConfig()
	if err != nil {
		h.t.Fatal(err)
	}
	dsn := url.URL{Scheme: "postgres", Host: net.JoinHostPort(admin.Host, strconv.Itoa(int(admin.Port))), Path: "/" + h.ready.Database}
	if admin.Password != "" {
		dsn.User = url.UserPassword(admin.User, admin.Password)
	} else {
		dsn.User = url.User(admin.User)
	}
	if admin.TLSConfig == nil {
		dsn.RawQuery = "sslmode=disable"
	}
	return dsn.String()
}

func send(t *testing.T, rpc *testfx.RPC, req *corev1.FeedbackServiceSendRequest) *corev1.FeedbackItem {
	t.Helper()
	var res corev1.FeedbackServiceSendResponse
	if code, msg := rpc.Unary("/schulkern.core.v1.FeedbackService/Send", req, &res); code != 0 {
		t.Fatalf("Send: %d %s", code, msg)
	}
	return res.Item
}

// @UJ-13.S5
func TestFeedback_anAISessionFetchesAndClosesFeedbackOverHTTPAndTheCLI(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	rpc := h.rpcAs(seed.Karin)
	bearer := "Bearer " + h.ready.FeedbackToken

	// The item of UJ-13.S4, sent from the start page with a photo of the screen.
	item := send(t, rpc, &corev1.FeedbackServiceSendRequest{
		Note: "Bitte den Schulnamen grösser anzeigen.", Route: "/", Locale: "de-CH", Viewport: "390 × 844",
		Image: &corev1.FeedbackImage{Data: screenshot, Name: "bildschirm.png"},
	})
	n := strconv.FormatInt(item.Number, 10)
	// The tester's own list is live: her stream, opened once the item is published, sees the
	// close that follows.
	if code, _ := h.call("POST", "/quiesce", ""); code != http.StatusNoContent {
		t.Fatalf("/quiesce: %d", code)
	}
	stream := rpc.Open("/schulkern.events.v1.EventService/Subscribe", &eventsv1.SubscribeRequest{})
	var batch eventsv1.SubscribeResponse
	if _, ok := rpc.Recv(stream, &batch); !ok {
		t.Fatal("no first batch")
	}

	// The export lists the open item with every stored field and a link to the image.
	code, export := h.feedback("GET", "/feedback/export", bearer)
	if code != http.StatusOK {
		t.Fatalf("GET /feedback/export: %d", code)
	}
	for _, want := range []string{
		"## Feedback " + n, "- Page: `/`", "- Build: `" + item.Build + "`", "- Language: de-CH", "- Screen: 390 × 844",
		"- Image: " + h.ready.URL + "/feedback/" + n + "/image (image/png)", "> Bitte den Schulnamen grösser anzeigen.",
	} {
		if !strings.Contains(export, want) {
			t.Fatalf("the export lacks %q:\n%s", want, export)
		}
	}
	if code, image := h.feedback("GET", "/feedback/"+n+"/image", bearer); code != http.StatusOK || image != string(screenshot) {
		t.Fatalf("the image link: %d, %d bytes", code, len(image))
	}

	// Closed with the commit: it carries the reference and leaves the export of open items.
	if code, body := h.feedback("POST", "/feedback/"+n+"/close?ref=3f2a91c", bearer); code != http.StatusOK || !strings.Contains(body, `"ref":"3f2a91c"`) {
		t.Fatalf("POST close: %d %s", code, body)
	}
	if _, export := h.feedback("GET", "/feedback/export", bearer); strings.Contains(export, "## Feedback "+n+"\n") {
		t.Fatalf("the closed item is still in the export:\n%s", export)
	}
	var list corev1.FeedbackServiceListMineResponse
	if code, _ := rpc.Unary("/schulkern.core.v1.FeedbackService/ListMine", &corev1.FeedbackServiceListMineRequest{}, &list); code != 0 ||
		len(list.Items) != 1 || list.Items[0].ClosedRef != "3f2a91c" || list.Items[0].Status != corev1.FeedbackStatus_FEEDBACK_STATUS_CLOSED {
		t.Fatalf("her list after the close: %v", &list)
	}

	// The same with `schulkern feedback`, as a one-off Job against the installation's database.
	second := send(t, rpc, &corev1.FeedbackServiceSendRequest{Note: "Zweiter Punkt", Route: "/", Locale: "de-CH", Viewport: "1280 × 800"})
	m := strconv.FormatInt(second.Number, 10)
	env := map[string]string{"SCHULKERN_ENV": "development", "SCHULKERN_DB_URL": h.cloneDSN(), "SCHULKERN_BASE_URL": h.ready.URL}
	cli := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := app.FeedbackCommand(context.Background(), func(k string) string { return env[k] }, clocktest.NewFakeClock(testfx.FixtureStart()), args, &out); err != nil {
			t.Fatalf("schulkern feedback %s: %v", strings.Join(args, " "), err)
		}
		return out.String()
	}
	if out := cli("export"); !strings.Contains(out, "## Feedback "+m) || !strings.Contains(out, "> Zweiter Punkt") || strings.Contains(out, "## Feedback "+n+"\n") {
		t.Fatalf("schulkern feedback export:\n%s", out)
	}
	if out := cli("close", m, "--ref", "3f2a91c"); out != "feedback "+m+" closed with 3f2a91c\n" {
		t.Fatalf("schulkern feedback close: %q", out)
	}
	if out := cli("export"); !strings.Contains(out, "No open items.") {
		t.Fatalf("after closing both:\n%s", out)
	}

	// The tester's stream got every change of her items, the CLI's close included, in order.
	if code, _ := h.call("POST", "/quiesce", ""); code != http.StatusNoContent {
		t.Fatalf("/quiesce: %d", code)
	}
	want := []struct {
		number int64
		status corev1.FeedbackStatus
	}{{item.Number, corev1.FeedbackStatus_FEEDBACK_STATUS_CLOSED}, {second.Number, corev1.FeedbackStatus_FEEDBACK_STATUS_OPEN}, {second.Number, corev1.FeedbackStatus_FEEDBACK_STATUS_CLOSED}}
	var got []*eventsv1.Event
	for len(got) < len(want) {
		batch.Reset()
		if r, ok := rpc.Recv(stream, &batch); !ok {
			t.Fatalf("the stream ended: %+v", r)
		}
		got = append(got, batch.Events...)
	}
	for i, e := range got {
		var it corev1.FeedbackItem
		if err := proto.Unmarshal(e.Payload, &it); err != nil || e.Type != "schulkern.core.v1.FeedbackItem" ||
			it.Number != want[i].number || it.Status != want[i].status || (i > 0 && e.PublishedSeq <= got[i-1].PublishedSeq) {
			t.Fatalf("event %d: %v %v", i, e, &it)
		}
	}
	if err := app.FeedbackCommand(context.Background(), func(k string) string { return env[k] }, nil, []string{"close", "x"}, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "usage") {
		t.Fatalf("a wrong command line: %v", err)
	}
	env["SCHULKERN_ENV"] = "production"
	if err := app.FeedbackCommand(context.Background(), func(k string) string { return env[k] }, nil, []string{"export"}, io.Discard); err == nil {
		t.Fatal("production has no feedback")
	}
}

// @UJ-13.E5
func TestFeedback_theRoutesNeedTheTokenAndAnUnknownItemIs404(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	rpc := h.rpcAs(seed.Karin)
	item := send(t, rpc, &corev1.FeedbackServiceSendRequest{Note: "Vertraulicher Hinweis", Route: "/", Locale: "de-CH", Viewport: "1280 × 800"})
	n := strconv.FormatInt(item.Number, 10)

	for _, auth := range []string{"", "Bearer wrong-token", "Bearer " + h.ready.FeedbackToken + "x", h.ready.FeedbackToken} {
		for _, call := range [][2]string{{"GET", "/feedback/export"}, {"POST", "/feedback/" + n + "/close?ref=3f2a91c"}} {
			code, body := h.feedback(call[0], call[1], auth)
			if code != http.StatusUnauthorized || strings.Contains(body, "Vertraulich") || strings.Contains(body, "Feedback "+n) {
				t.Fatalf("%s %s with %q: %d %q; want 401 without any item data", call[0], call[1], auth, code, body)
			}
		}
	}
	if code, _ := h.feedback("POST", "/feedback/999/close?ref=3f2a91c", "Bearer "+h.ready.FeedbackToken); code != http.StatusNotFound {
		t.Fatalf("POST /feedback/999/close: %d, want 404", code)
	}
	// Nothing was closed by the refused calls.
	if _, export := h.feedback("GET", "/feedback/export", "Bearer "+h.ready.FeedbackToken); !strings.Contains(export, "> Vertraulicher Hinweis") {
		t.Fatalf("the item is no longer open:\n%s", export)
	}
}
