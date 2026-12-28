//go:build e2e

package server

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The documentation of the JSON API on the real binary (slice 1D.21; REQ-TECH-RPC-015).

// docsGet calls GET path with a key (Authorization) or cookies and returns the status and the body.
func (h *harness) docsGet(path, key string, cookies []*http.Cookie) (int, []byte, http.Header) {
	h.t.Helper()
	req, _ := http.NewRequest("GET", h.ready.URL+path, nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, body, res.Header
}

// @UJ-13.E10
func TestDocs_filesNeedASessionOrAKeyAndAreTheCheckedInOnes(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "")
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	live := h.apiKey(karin, "Claude Datenübernahme", corev1.ApiKeyMode_API_KEY_MODE_READ)
	dead := h.apiKey(karin, "Alter Schlüssel", corev1.ApiKeyMode_API_KEY_MODE_READ)
	var keys accountv1.ListApiKeysResponse
	unary(t, karin, "/schulkern.account.v1.AccountService/ListApiKeys", &accountv1.ListApiKeysRequest{}, &keys)
	for _, k := range keys.GetKeys() {
		if k.GetName() == "Alter Schlüssel" {
			var out accountv1.RevokeApiKeyResponse
			unary(t, karin, "/schulkern.account.v1.AccountService/RevokeApiKey", &accountv1.RevokeApiKeyRequest{IdempotencyKey: uuid.New().String(), KeyId: k.GetId()}, &out)
		}
	}
	files := map[string][]byte{
		"/api/v1/openapi.json": apidocs.OpenAPI.Bytes(),
		"/api/v1/methods.json": apidocs.Methods.Bytes(),
		"/llms.txt":            apidocs.LLMS.Bytes(),
	}
	cookies := h.fullSession(seed.Andrea)
	for path, want := range files {
		// Without a session and without a key: 401, and nothing of the file.
		if code, body, _ := h.docsGet(path, "", nil); code != http.StatusUnauthorized || bytes.Contains(body, []byte("openapi")) {
			t.Errorf("%s without a session or a key: %d", path, code)
		}
		// A revoked key and a made-up key: 401.
		if code, _, _ := h.docsGet(path, dead, nil); code != http.StatusUnauthorized {
			t.Errorf("%s with a revoked key: %d", path, code)
		}
		if code, _, _ := h.docsGet(path, "skt_"+strings.Repeat("A", 52), nil); code != http.StatusUnauthorized {
			t.Errorf("%s with an unknown key: %d", path, code)
		}
		// A valid key: the checked-in file, byte for byte.
		code, body, header := h.docsGet(path, live, nil)
		if code != http.StatusOK || !bytes.Equal(body, want) {
			t.Errorf("%s with a valid key: %d, %d bytes (the checked-in file has %d)", path, code, len(body), len(want))
		}
		if header.Get("Cache-Control") != "private, no-cache" {
			t.Errorf("%s Cache-Control = %q", path, header.Get("Cache-Control"))
		}
		// A session answers the same file.
		if code, body, _ := h.docsGet(path, "", cookies); code != http.StatusOK || !bytes.Equal(body, want) {
			t.Errorf("%s with a session: %d", path, code)
		}
		// The answer can be revalidated.
		if _, _, hd := h.docsGet(path, live, nil); hd.Get("ETag") == "" {
			t.Errorf("%s has no ETag", path)
		}
	}
	// The page belongs to the app: the server hands out the app for a person with a session or without; the app leads
	// to the sign-in page itself.
	if code, _, _ := h.docsGet("/api/docs", "", nil); code == http.StatusNotFound {
		t.Errorf("/api/docs is the app's route, not a missing path: %d", code)
	}
}
