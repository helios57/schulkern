//go:build e2e

package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"uuid"

	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// lockedBuffer is a log sink that the server and the test use at once.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

const calendarService = "/schulkern.account.v1.CalendarService/"

// @UJ-15.E9. The test swaps the process-wide slog default to read the server's log (run() logs through it), so it must never run in
// parallel with another test (no t.Parallel in this package).
func TestCalendar_aFeedHoldsOnlyConfirmedEntriesAndTheLogHidesTheSecret(t *testing.T) {
	logs := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	lukas := h.rpcAs(seed.Lukas)

	// Lukas offers three modules of Epoch 2 on Monday: Werkstatt in W5 (no maximum), Velo in W5 (the same window), Schrauben in W3 (one place).
	var settings corev1.GetSchoolSettingsResponse
	unary(t, lukas, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &settings)
	var technik, werkraum string
	for _, s := range settings.Settings.Subjects {
		if s.Name == "Technik" {
			technik = s.Id
		}
	}
	for _, r := range settings.Settings.Rooms {
		if r.Name == "Zimmer 2" {
			werkraum = r.Id
		}
	}
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, lukas, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	offer := func(title string, window, max int32) string {
		var module epochsv1.CreateModuleResponse
		unary(t, lukas, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: uuid.New().String(),
			Fields: &epochsv1.ModuleFields{Title: title, SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 10, Description: "Beschreibung."}}, &module)
		var made epochsv1.CreateOfferingResponse
		unary(t, lukas, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module.Module.Id,
			Fields: &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: 1, FirstWindow: window, LastWindow: window, RoomId: werkraum, MaxParticipants: max}}, &made)
		unary(t, lukas, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id, OverrideReason: "Raum doppelt belegt"},
			&epochsv1.ReleaseOfferingResponse{})
		return made.Offering.Id
	}
	confirmed, clash, limited := offer("Werkstatt: Velo", 5, 0), offer("Werkstatt: Schrauben", 5, 0), offer("Werkstatt: Lager", 3, 1)

	nora := h.rpcAs(osStudent(t))
	enrol := func(offering, note string) epochsv1.EnrolmentStatus {
		var got epochsv1.EnrolResponse
		unary(t, nora, "/schulkern.epochs.v1.PlanService/Enrol", &epochsv1.EnrolRequest{IdempotencyKey: uuid.New().String(), OfferingId: offering, StudentNote: note}, &got)
		return got.Enrolment.Status
	}
	if s := enrol(confirmed, ""); s != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("confirmed: %v", s)
	}
	if s := enrol(clash, "Vertraulicher Hinweis der Schülerin"); s != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("clash: %v", s)
	}
	if s := enrol(limited, ""); s != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("limited: %v", s)
	}

	var feed accountv1.CreateCalendarFeedResponse
	unary(t, nora, calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT}, &feed)
	get := func(path string) (*http.Response, string) {
		res, err := http.Get(h.ready.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res, string(body)
	}
	res, body := get(feed.Path)
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "private, no-store" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/calendar") {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	if n := strings.Count(body, "BEGIN:VEVENT"); n != 8 {
		t.Errorf("%d events, want the 8 Mondays of the one confirmed module:\n%s", n, body)
	}
	for _, want := range []string{"SUMMARY:Werkstatt: Velo", "LOCATION:Zimmer 2", "BEGIN:VTIMEZONE", "TZID=Europe/Zurich"} {
		if !strings.Contains(body, want) {
			t.Errorf("the feed lacks %q", want)
		}
	}
	for _, never := range []string{"Schrauben", "Lager", "Vertraulich", "Hinweis", "CLASH", "PENDING", "REQUESTED", "ATTENDEE", "DESCRIPTION", "COMMENT"} {
		if strings.Contains(body, never) {
			t.Errorf("the feed holds %q", never)
		}
	}
	if strings.Contains(body, "\n") && strings.Contains(strings.ReplaceAll(body, "\r\n", ""), "\n") {
		t.Error("a bare LF")
	}

	// The log shows the redacted path and neither the secret nor its file name; an unknown secret is 404 and logged the same way.
	if res, _ := get("/ical/v1/" + strings.Repeat("A", 43) + ".ics"); res.StatusCode != 404 {
		t.Errorf("an unknown secret: %d", res.StatusCode)
	}
	log := logs.String()
	secret := strings.TrimSuffix(strings.TrimPrefix(feed.Path, "/ical/v1/"), ".ics")
	if !strings.Contains(log, `"path":"/ical/v1/[REDACTED].ics"`) || strings.Contains(log, secret) || strings.Contains(log, strings.Repeat("A", 43)) {
		t.Errorf("the log:\n%s", log)
	}

	// The feed of a person who has none, and the family calendar of a student, are refused; the old link dies with the renewal.
	if code, _ := nora.Unary(calendarService+"CreateCalendarFeed", &accountv1.CreateCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_TEACHER}, &accountv1.CreateCalendarFeedResponse{}); code != codePermissionDenied {
		t.Errorf("a student's teacher calendar: %d", code)
	}
	var renewed accountv1.RenewCalendarFeedResponse
	unary(t, nora, calendarService+"RenewCalendarFeed", &accountv1.RenewCalendarFeedRequest{Kind: accountv1.CalendarKind_CALENDAR_KIND_STUDENT}, &renewed)
	if old, _ := get(feed.Path); old.StatusCode != 404 {
		t.Errorf("the old link: %d", old.StatusCode)
	}
	if cur, _ := get(renewed.Path); cur.StatusCode != 200 {
		t.Errorf("the new link: %d", cur.StatusCode)
	}
}
