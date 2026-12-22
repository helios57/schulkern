package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Every changing route of every feature asks whose page sends the request, as the ones under /auth/ do (httpapi.OwnPage): a feature that
// adds one tomorrow needs nothing for it. The routes come from the registry, the requests go through the whole wiring.
func TestOwner_everyChangingRouteOfTheFeatures(t *testing.T) {
	var names []string
	for _, f := range Catalog() {
		names = append(names, f.Name)
	}
	in := startInstallation(t, testfx.NewPool(t), names, nil)
	cookies := in.signIn()
	send := func(method, path, account string) (int, string) {
		req, _ := http.NewRequest(method, in.base+path, strings.NewReader("{}"))
		for _, c := range cookies {
			req.AddCookie(c)
		}
		if account != "" {
			req.Header.Set(httpapi.AccountHeader, account)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var p struct{ Error string }
		_ = json.NewDecoder(res.Body).Decode(&p)
		return res.StatusCode, p.Error
	}
	changing := map[string]bool{}
	in.app.features.Routes(func(pattern string, _ http.Handler) {
		method, path, found := strings.Cut(pattern, " ")
		if !found {
			t.Fatalf("the route %q names no method", pattern)
		}
		path = strings.NewReplacer("{", "", "}", "").Replace(path)
		if status, code := send(method, path, "00000000-0000-0000-0000-000000000001"); status != http.StatusConflict || code != "other_account" {
			t.Errorf("%s from the page of another person: %d %s", pattern, status, code)
		}
		if method == http.MethodGet {
			return
		}
		changing[pattern] = true
		if status, code := send(method, path, ""); status != http.StatusBadRequest || code != "account_required" {
			t.Errorf("%s without a word whose page it is: %d %s", pattern, status, code)
		}
	})
	if !changing["POST /api/comm/attachments"] {
		t.Errorf("the uploads of comm are not among the routes: %v", changing)
	}
}
