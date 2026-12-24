//go:build e2e

package main

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"

	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The notification list over the app's socket (slice 1A.9): UP-03 Nora asks for the entries of
// UP-01 Mirjam by raw RPC.

var inviteToken = regexp.MustCompile(`/invite#([A-Za-z0-9_-]{43})(\s|$)`)

// newestMail is the text of the newest mail to a seed address (tagged with the server's database).
func (h *harness) newestMail(email string) string {
	h.t.Helper()
	local, domain, _ := strings.Cut(email, "@")
	tagged := local + "+" + h.ready.Database + "@" + domain
	var found struct{ Messages []struct{ ID string } }
	getJSON(h.t, os.Getenv(testfx.EnvMailpitURL)+"/api/v1/search?query="+url.QueryEscape(`to:"`+tagged+`"`), &found)
	if len(found.Messages) == 0 {
		h.t.Fatalf("no mail to %s", tagged)
	}
	var mail struct{ Text string }
	getJSON(h.t, os.Getenv(testfx.EnvMailpitURL)+"/api/v1/message/"+found.Messages[0].ID, &mail)
	return mail.Text
}

// unary calls an RPC and fails the test on an error status.
func unary(t *testing.T, rpc *testfx.RPC, method string, req, res proto.Message) {
	t.Helper()
	if code, msg := rpc.Unary(method, req, res); code != 0 {
		t.Fatalf("%s: %d %s", method, code, msg)
	}
}

// @UJ-11.E15
func TestNotifications_aStudentGetsOnlyHerOwnEntriesAndCannotMarkAParentsEntry(t *testing.T) {
	t.Parallel()
	h := socketHarness(t)
	karin := h.rpcAs(seed.Karin)

	// Nora accepts her invitation, so she signs in for real.
	var people corev1.ListPeopleResponse
	unary(t, karin, "/schulkern.core.v1.MasterDataService/ListPeople",
		&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Query: seed.Nora.LastName}, &people)
	var nora *corev1.PersonRow
	for _, r := range people.Rows {
		if r.LastName == seed.Nora.LastName && r.Status == corev1.PersonStatus_PERSON_STATUS_INVITED {
			nora = r
		}
	}
	if nora == nil {
		t.Fatalf("Nora is not in the list: %v", &people)
	}
	var invited corev1.InvitePeopleResponse
	unary(t, karin, "/schulkern.core.v1.MasterDataService/InvitePeople",
		&corev1.InvitePeopleRequest{IdempotencyKey: uuid.New().String(), Ids: []string{nora.Id}}, &invited)
	if code, _ := h.call("POST", "/quiesce", ""); code != http.StatusNoContent {
		t.Fatalf("/quiesce: %d", code)
	}
	m := inviteToken.FindStringSubmatch(h.newestMail(seed.Nora.Email))
	if invited.Sent != 1 || m == nil {
		t.Fatalf("the invitation: %v", &invited)
	}
	accepted := h.post("/auth/invite/accept", `{"token":"`+m[1]+`","locale":"de-CH"}`, nil)
	if accepted.StatusCode != http.StatusOK {
		t.Fatalf("accepting the invitation: %d", accepted.StatusCode)
	}
	_, ticket := h.ticket(accepted.Cookies())
	socket := h.upgrade(h.ready.URL, ticket)
	if socket.Status != http.StatusSwitchingProtocols {
		t.Fatalf("Nora's socket: %d", socket.Status)
	}
	noraRPC := testfx.NewRPC(t, socket)
	mirjam := h.rpcAs(seed.Mirjam)

	// The school admin moves Nora to Petra Lang: Nora and Mirjam each get an entry.
	var coaching corev1.GetCoachingResponse
	unary(t, karin, "/schulkern.core.v1.MasterDataService/GetCoaching", &corev1.GetCoachingRequest{}, &coaching)
	petra := slices.IndexFunc(coaching.Coaches, func(c *corev1.CoachSummary) bool { return c.Name == "Petra Lang" })
	student := slices.IndexFunc(coaching.Coachees, func(c *corev1.Coachee) bool { return c.LastName == seed.Nora.LastName && c.Grade == 10 })
	if petra < 0 || student < 0 {
		t.Fatalf("Petra Lang %d, Nora %d", petra, student)
	}
	unary(t, karin, "/schulkern.core.v1.MasterDataService/MoveCoachees", &corev1.MoveCoacheesRequest{
		IdempotencyKey: uuid.New().String(), StudentIds: []string{coaching.Coachees[student].StudentId},
		CoachUserId: coaching.Coaches[petra].UserId}, &corev1.MoveCoacheesResponse{})

	var hers, own accountv1.ListNotificationsResponse
	unary(t, mirjam, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &hers)
	unary(t, noraRPC, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &own)
	if len(hers.Notifications) != 1 || hers.Unread != 1 {
		t.Fatalf("Mirjam's list: %v", &hers)
	}
	// Nora gets only her own entries: none of Mirjam's.
	if len(own.Notifications) != 1 || own.Notifications[0].What != "Dein Coach: Lukas Meier → Petra Lang" ||
		own.Notifications[0].Id == hers.Notifications[0].Id {
		t.Fatalf("Nora's list: %v", &own)
	}

	// Marking Mirjam's entry answers PERMISSION_DENIED; it stays unread.
	if code, _ := noraRPC.Unary("/schulkern.account.v1.AccountService/MarkNotificationsRead",
		&accountv1.MarkNotificationsReadRequest{Ids: []string{hers.Notifications[0].Id}}, &accountv1.MarkNotificationsReadResponse{}); code != 7 {
		t.Fatalf("Nora marks Mirjam's entry: code %d, want 7 (PERMISSION_DENIED)", code)
	}
	unary(t, mirjam, "/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &hers)
	if hers.Unread != 1 || hers.Notifications[0].Read {
		t.Fatalf("Mirjam's entry after Nora's try: %v", &hers)
	}
	// Her own entry she marks.
	var marked accountv1.MarkNotificationsReadResponse
	unary(t, noraRPC, "/schulkern.account.v1.AccountService/MarkNotificationsRead",
		&accountv1.MarkNotificationsReadRequest{Ids: []string{own.Notifications[0].Id}}, &marked)
	if marked.Unread != 0 || len(marked.Marked) != 1 {
		t.Fatalf("Nora marks her own: %v", &marked)
	}
}
