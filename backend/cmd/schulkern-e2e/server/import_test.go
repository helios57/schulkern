//go:build e2e

package server

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"uuid"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The limits of the dry run and of the import through the API (slice 1D.23; REQ-TECH-RPC-017).

const (
	dryRunRoster = "schulkern.core.v1.AdapterService/DryRunRoster"
	applyRoster  = "schulkern.core.v1.AdapterService/ApplyRoster"
)

// rosterBody is the JSON of DryRunRoster for two files.
func rosterBody(students, staff string) string {
	enc := base64.StdEncoding.EncodeToString
	return `{"studentsCsv":"` + enc([]byte(students)) + `","staffCsv":"` + enc([]byte(staff)) + `"}`
}

// @UJ-13.E12
func TestImport_limitsOfTheDryRunAndTheImport(t *testing.T) {
	t.Parallel()
	h := apiHarness(t, "")
	karin := h.rpcAs(seed.Karin)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	writeKey := h.apiKey(karin, "Claude Datenübernahme", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	readKey := h.apiKey(karin, "Nur lesen", corev1.ApiKeyMode_API_KEY_MODE_READ)
	lukasKey := h.apiKey(h.rpcAs(seed.Lukas), "Unterrichtsplanung", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	studentsCSV, staffCSV := seed.FirstRosterFiles()
	files := rosterBody(string(studentsCSV), string(staffCSV))
	people := func() int { return h.count(`SELECT count(*) FROM users`) }
	before := people()

	// Lukas may not import: nothing stored.
	runs := func() int { return h.count(`SELECT count(*) FROM sync_runs`) }
	runsBefore := runs()
	if a := h.api(lukasKey, dryRunRoster, files); a.Status != http.StatusForbidden || a.Code != "PERMISSION_DENIED" || a.Reason != "permission_denied" {
		t.Fatalf("a dry run for Lukas: %d %s %s", a.Status, a.Code, a.Reason)
	}
	// The denied dry run is in the trail with the person's key, marked as a dry run.
	trail := `SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND via_api_key = $1 AND field = '/schulkern.core.v1.AdapterService/DryRunRoster' AND after_value = $2`
	if n := h.count(trail, "Unterrichtsplanung", "PERMISSION_DENIED (dry run, api)"); n != 1 {
		t.Fatalf("the trail of the denied dry run: %d rows", n)
	}
	// A file over 120 KiB, and a JSON body over 512 KiB.
	if a := h.api(writeKey, dryRunRoster, rosterBody(strings.Repeat("a", 121<<10), string(staffCSV))); a.Status != 400 || a.Reason != "too_large" {
		t.Fatalf("a file of 121 KiB over the API: %d %s", a.Status, a.Reason)
	}
	if a := h.api(writeKey, dryRunRoster, `{"studentsCsv":"`+strings.Repeat("A", 513<<10)+`"}`); a.Status != http.StatusRequestEntityTooLarge || a.Reason != "body_too_large" {
		t.Fatalf("a body of 513 KiB: %d %s", a.Status, a.Reason)
	}

	// The header on a method without a dry run: refused, nothing written.
	students := h.count(`SELECT count(*) FROM students`)
	if a := h.api(writeKey, "schulkern.core.v1.MasterDataService/CreateStudent",
		`{"firstName":"Mia","lastName":"Beispiel","locale":"de-CH","grade":5}`,
		"Schulkern-Dry-Run", "1", "Idempotency-Key", uuid.New().String()); a.Status != 400 || a.Code != "INVALID_ARGUMENT" || a.Reason != "dry_run_unsupported" {
		t.Fatalf("CreateStudent with the header: %d %s %s", a.Status, a.Code, a.Reason)
	}
	// The same through MCP, and for a read.
	r := h.mcpTool(writeKey, "call", map[string]any{"method": "schulkern.core.v1.MasterDataService/ListPeople", "dry_run": true})
	out, _ := r.Result["structuredContent"].(map[string]any)
	if r.Result["isError"] != true || out["reason"] != "dry_run_unsupported" {
		t.Fatalf("ListPeople as a dry run: %s", r.Raw)
	}
	if n := h.count(`SELECT count(*) FROM students`); n != students {
		t.Fatalf("%d students after the refusal, %d before", n, students)
	}

	// A key Nur lesen makes the dry run; applying it is refused.
	made := h.api(readKey, dryRunRoster, files)
	run, _ := made.Body["run"].(map[string]any)
	runID, _ := run["id"].(string)
	if made.Status != http.StatusOK || runID == "" {
		t.Fatalf("the dry run with a key Nur lesen: %d %s", made.Status, made.Reason)
	}
	if n := h.count(trail, "Nur lesen", "OK (dry run, api)"); n != 1 {
		t.Fatalf("the trail of the dry run: %d rows", n)
	}
	if a := h.api(readKey, applyRoster, `{"runId":"`+runID+`"}`); a.Status != 403 || a.Reason != "read_only_key" {
		t.Fatalf("ApplyRoster with a key Nur lesen: %d %s", a.Status, a.Reason)
	}
	// The write key: step_up_required; the run is stored by the key and applied by nobody.
	if a := h.api(writeKey, applyRoster, `{"runId":"`+runID+`"}`); a.Status != http.StatusPreconditionFailed || a.Reason != "step_up_required" {
		t.Fatalf("ApplyRoster with a key Lesen und ändern: %d %s", a.Status, a.Reason)
	}
	if n := h.count(`SELECT count(*) FROM sync_runs WHERE run_id = $1::uuid AND status = 'DRY_RUN' AND created_via_api_key = 'Nur lesen'`, runID); n != 1 {
		t.Fatalf("the stored run does not name its key")
	}
	if n := h.count(`SELECT count(*) FROM sync_runs WHERE status = 'APPLIED'`); n != 0 {
		t.Fatalf("%d applied runs", n)
	}
	if runs() <= runsBefore {
		t.Fatalf("no run stored")
	}
	// A dry run changes no person.
	if n := people(); n != before {
		t.Fatalf("%d people after the dry run, %d before", n, before)
	}
}
