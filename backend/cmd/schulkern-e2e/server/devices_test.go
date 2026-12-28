//go:build e2e

package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"uuid"

	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const deviceService = "/schulkern.account.v1.DeviceService/"

// tablet pairs a kitchen tablet as Karin and returns the cookies it holds afterwards.
func (h *harness) tablet(karin *testfx.RPC) []*http.Cookie {
	h.t.Helper()
	res := h.post("/auth/device/code", "{}", nil)
	var shown struct{ Code string }
	if err := json.NewDecoder(res.Body).Decode(&shown); err != nil || res.StatusCode != http.StatusOK || shown.Code == "" {
		h.t.Fatalf("the code: %d, %v", res.StatusCode, err)
	}
	device := res.Cookies()
	h.cookies(device, "__Host-device")
	if res := h.post("/auth/refresh", "", device); res.StatusCode != http.StatusUnauthorized {
		h.t.Errorf("before the pairing: %d", res.StatusCode)
	}
	unary(h.t, karin, deviceService+"PairDevice", &accountv1.PairDeviceRequest{Code: shown.Code, Name: "Küchentablet", Scope: "kitchen"}, &accountv1.PairDeviceResponse{})
	res = h.post("/auth/refresh", "", device)
	if res.StatusCode != http.StatusOK {
		h.t.Fatalf("after the pairing: %d", res.StatusCode)
	}
	// The tablet's page belongs to an account of its own, never to a person's.
	var is struct{ ID, Device string }
	if err := json.NewDecoder(res.Body).Decode(&is); err != nil || !strings.HasPrefix(is.ID, "device:") || len(is.ID) <= len("device:") || is.Device != "kitchen" {
		h.t.Errorf("whose page it is: %+v, %v", is, err)
	}
	var out []*http.Cookie
	for _, c := range res.Cookies() {
		if c.MaxAge > 0 {
			out = append(out, c)
		}
	}
	h.cookies(out, "__Host-session", "__Host-device")
	return out
}

// cookies checks the names and the flags of cookies: this origin only, never readable by a script, never sent from another site.
func (h *harness) cookies(got []*http.Cookie, names ...string) {
	h.t.Helper()
	if len(got) != len(names) {
		h.t.Fatalf("the cookies %v, want %v", got, names)
	}
	for _, c := range got {
		if !strings.Contains(strings.Join(names, " "), c.Name) || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
			h.t.Errorf("the cookie %+v", c)
		}
	}
}

func (h *harness) socket(cookies []*http.Cookie) (*testfx.RPC, *testfx.Socket) {
	h.t.Helper()
	_, ticket := h.ticket(cookies)
	s := h.upgrade(h.ready.URL, ticket)
	if s.Status != http.StatusSwitchingProtocols {
		h.t.Fatalf("upgrade: %d", s.Status)
	}
	return testfx.NewRPC(h.t, s), s
}

// UJ-11.E6 (slice 3A.5; REQ-CUST-GOV-020): the paired kitchen tablet reads its list and nothing else: no finance, no message, no person, no
// staff meal (the tablet's part of UJ-03.E40), no export, no account and no pairing; and none of a person's endpoints takes its cookies.
//
// @UJ-11.E6
func TestTablet_onlyItsView(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "meals,epochs")
	h.setClock(zurich(2026, 11, 17, 7))
	karin := h.rpcAs(seed.Karin)
	cookies := h.tablet(karin)
	tablet, _ := h.socket(cookies)

	var me corev1.WhoAmIResponse
	unary(t, tablet, "/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &me)
	if me.Device != "kitchen" || me.FirstName != "Küchentablet" || me.UserId != "" || len(me.Roles) != 0 || me.Email != "" {
		t.Errorf("who the tablet is: %v", &me)
	}
	unary(t, tablet, "/schulkern.meals.v1.MealService/GetKitchenDay", &mealsv1.GetKitchenDayRequest{}, &mealsv1.GetKitchenDayResponse{})

	day := &commonv1.LocalDate{Year: 2026, Month: 11, Day: 19}
	before := h.count(`SELECT (SELECT count(*) FROM staff_meals) + (SELECT count(*) FROM billable_lines) + (SELECT count(*) FROM export_runs)`)
	for name, call := range map[string]func() int{
		"a person": func() int {
			code, _ := tablet.Unary("/schulkern.core.v1.MasterDataService/ListPeople", &corev1.ListPeopleRequest{}, &corev1.ListPeopleResponse{})
			return code
		},
		"the messages": func() int {
			code, _ := tablet.Unary("/schulkern.account.v1.AccountService/ListNotifications", &accountv1.ListNotificationsRequest{}, &accountv1.ListNotificationsResponse{})
			return code
		},
		"what a child pays": func() int {
			code, _ := tablet.Unary("/schulkern.meals.v1.MealService/ListMealSubscriptions", &mealsv1.ListMealSubscriptionsRequest{}, &mealsv1.ListMealSubscriptionsResponse{})
			return code
		},
		"a staff meal": func() int {
			code, _ := tablet.Unary(staffMealService+"BookStaffMeals", &mealsv1.BookStaffMealsRequest{IdempotencyKey: uuid.New().String(), Day: day,
				OwnMenu: mealsv1.MealMenu_MEAL_MENU_STANDARD}, &mealsv1.BookStaffMealsResponse{})
			return code
		},
		"the menu's form": func() int {
			code, _ := tablet.Unary("/schulkern.meals.v1.MenuService/SaveMenuWeek", &mealsv1.SaveMenuWeekRequest{IdempotencyKey: uuid.New().String()}, &mealsv1.SaveMenuWeekResponse{})
			return code
		},
		"an export": func() int {
			code, _ := tablet.Unary("/schulkern.meals.v1.MealBillingService/ExportMealLines", &mealsv1.ExportMealLinesRequest{IdempotencyKey: uuid.New().String(), Month: day}, &mealsv1.ExportMealLinesResponse{})
			return code
		},
		"another device": func() int {
			code, _ := tablet.Unary(deviceService+"PairDevice", &accountv1.PairDeviceRequest{Code: "K7Q-4MXD", Name: "x", Scope: "kitchen"}, &accountv1.PairDeviceResponse{})
			return code
		},
		"its sessions": func() int {
			code, _ := tablet.Unary("/schulkern.account.v1.AccountService/ListSessions", &accountv1.ListSessionsRequest{}, &accountv1.ListSessionsResponse{})
			return code
		},
	} {
		if code := call(); code != codePermissionDenied {
			t.Errorf("%s: code %d, want PERMISSION_DENIED", name, code)
		}
	}
	if after := h.count(`SELECT (SELECT count(*) FROM staff_meals) + (SELECT count(*) FROM billable_lines) + (SELECT count(*) FROM export_runs)`); after != before {
		t.Errorf("a refused call wrote %d rows", after-before)
	}

	// The endpoints of a person's account take the tablet for nobody: no second factor, no step-up, no password.
	for path, body := range map[string]string{
		"/auth/totp/setup": "{}", "/auth/totp/verify": `{"code":"123456"}`, "/auth/recovery/verify": `{"code":"x"}`, "/auth/password": `{"password":"ein langes Passwort"}`,
	} {
		if res := h.post(path, body, cookies); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("POST %s with the tablet's cookies: %d, want 401", path, res.StatusCode)
		}
	}
	// What an API key opens, the tablet's cookies do not.
	for _, path := range []string{"/api/v1/schulkern.meals.v1.MealService/GetKitchenDay", "/mcp", "/feedback/1/close"} {
		if res := h.post(path, "{}", cookies); res.StatusCode < 400 {
			t.Errorf("POST %s with the tablet's cookies: %d", path, res.StatusCode)
		}
	}
	if code, _, _ := h.docsGet("/api/v1/openapi.json", "", cookies); code != http.StatusUnauthorized {
		t.Errorf("the API documentation: %d, want 401", code)
	}
	// A pairing code from another site is refused like every POST (REQ-TECH-SEC-004).
	if res := h.post("/auth/device/code", "{}", nil, "Sec-Fetch-Site", "cross-site"); res.StatusCode != http.StatusForbidden {
		t.Errorf("a code from another site: %d", res.StatusCode)
	}
}

// Revoking closes the tablet's socket with 1008 and leaves it nothing to come back with (UJ-11.S6).
func TestTablet_revoked(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "meals")
	karin := h.rpcAs(seed.Karin)
	cookies := h.tablet(karin)
	_, socket := h.socket(cookies)
	_, unused := h.ticket(cookies)
	var list accountv1.ListDevicesResponse
	unary(t, karin, deviceService+"ListDevices", &accountv1.ListDevicesRequest{}, &list)
	if len(list.Devices) != 1 {
		t.Fatalf("the devices: %v", &list)
	}
	unary(t, karin, deviceService+"RevokeDevice", &accountv1.RevokeDeviceRequest{Id: list.Devices[0].Id}, &accountv1.RevokeDeviceResponse{})
	if code := socket.CloseCode(t); code != 1008 {
		t.Errorf("the socket closed with %d, want 1008", code)
	}
	if s := h.upgrade(h.ready.URL, unused); s.Status != http.StatusUnauthorized {
		t.Errorf("a ticket from before the revocation: %d", s.Status)
	}
	if code, _ := h.ticket(cookies); code != http.StatusUnauthorized {
		t.Errorf("a new ticket: %d", code)
	}
	res := h.post("/auth/refresh", "", cookies)
	var why struct{ Error string }
	if err := json.NewDecoder(res.Body).Decode(&why); err != nil || res.StatusCode != http.StatusUnauthorized || why.Error != "device_ended" {
		t.Errorf("a refresh: %d %q, %v", res.StatusCode, why.Error, err)
	}
}
