//go:build e2e

package server

import (
	"testing"

	"uuid"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The dry run of the epochs requests that have a preview (slice 1D.23; REQ-TECH-RPC-017), in the project alone-epochs.

func TestDryRun_previewOfAnOfferingThroughTheAPI(t *testing.T) {
	t.Parallel()
	h := epochsHarness(t)
	h.setClock(zurich(2026, 10, 6, 9))
	karin, lukas := h.rpcAs(seed.Karin), h.rpcAs(seed.Lukas)
	h.setAccess(karin, corev1.ApiAccess_API_ACCESS_ALL)
	writeKey := h.apiKey(lukas, "Unterrichtsplanung", corev1.ApiKeyMode_API_KEY_MODE_WRITE)
	readKey := h.apiKey(lukas, "Nur lesen", corev1.ApiKeyMode_API_KEY_MODE_READ)

	var settings corev1.GetSchoolSettingsResponse
	unary(t, lukas, "/schulkern.core.v1.SettingsService/GetSchoolSettings", &corev1.GetSchoolSettingsRequest{}, &settings)
	var technik string
	for _, s := range settings.Settings.Subjects {
		if s.Name == "Technik" {
			technik = s.Id
		}
	}
	var module epochsv1.CreateModuleResponse
	unary(t, lukas, "/schulkern.epochs.v1.ModuleService/CreateModule", &epochsv1.CreateModuleRequest{IdempotencyKey: uuid.New().String(),
		Fields: &epochsv1.ModuleFields{Title: "Werkstatt: Velo flicken", SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
			WorkloadTenths: 10, Description: "Platten flicken."}}, &module)
	var mine epochsv1.ListMyOfferingsResponse
	unary(t, lukas, catalogService+"ListMyOfferings", &epochsv1.ListMyOfferingsRequest{}, &mine)
	var made epochsv1.CreateOfferingResponse
	unary(t, lukas, catalogService+"CreateOffering", &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module.Module.Id,
		Fields: &epochsv1.OfferingFields{EpochId: mine.Epochs[1].Id, Weekday: 1, FirstWindow: 5, LastWindow: 5, MaxParticipants: 8}}, &made)
	id := made.Offering.Id
	unary(t, lukas, catalogService+"ReleaseOffering", &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: id}, &epochsv1.ReleaseOfferingResponse{})
	status := func() epochsv1.OfferingStatus {
		var got epochsv1.GetOfferingResponse
		unary(t, lukas, catalogService+"GetOffering", &epochsv1.GetOfferingRequest{OfferingId: id}, &got)
		return got.Offering.Status
	}
	released := epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED
	body := `{"offeringId":"` + id + `"}`
	rows := h.count(`SELECT count(*) FROM admin_audit_log`)
	notices := h.count(`SELECT count(*) FROM notifications`)
	commands := h.count(`SELECT count(*) FROM processed_commands`)
	jobs := h.count(`SELECT count(*) FROM background_jobs`)

	// The dry run of a cancel answers 200 and cancels nothing, with a key that may change and with a key Nur lesen;
	// it needs no idempotency key.
	for _, c := range [][2]string{{"write", writeKey}, {"read", readKey}} { // in this order: the first leaves the row
		name, key := c[0], c[1]
		if a := h.api(key, catalogService+"CancelOffering", body, "Schulkern-Dry-Run", "1"); a.Status != 200 {
			t.Fatalf("%s key, the dry run of CancelOffering: %d %s", name, a.Status, a.Reason)
		}
		if s := status(); s != released {
			t.Fatalf("%s key: the offering is %v after a dry run", name, s)
		}
	}
	// The same through MCP, and describe_method says which methods have a dry run.
	r := h.mcpTool(readKey, "call", map[string]any{"method": "schulkern.epochs.v1.CatalogService/CancelOffering", "input": map[string]any{"offeringId": id}, "dry_run": true})
	if r.Result["isError"] != false || status() != released {
		t.Fatalf("MCP dry run: %s", r.Raw)
	}
	for method, want := range map[string]bool{
		"CatalogService/CancelOffering": true, "CatalogService/UpdateOffering": true, "EnrolmentAdminService/EnrolStudents": true,
		"MasterDataService/CreateStudent": false, "MasterDataService/ListPeople": false,
	} {
		d := h.mcpTool(writeKey, "describe_method", map[string]any{"name": method})
		out, _ := d.Result["structuredContent"].(map[string]any)
		if out["dryRun"] != want {
			t.Errorf("describe_method %s: dryRun %v, want %v", method, out["dryRun"], want)
		}
	}
	// Nothing was written by the dry runs; a key Nur lesen without the header cannot cancel.
	// The trail shows the dry run (person, key and channel, marked), once a minute per person, method, result and channel.
	if n := h.count(`SELECT count(*) FROM admin_audit_log`); n != rows+2 {
		t.Fatalf("%d audit rows after the dry runs, %d before: want one row of the dry run per channel", n, rows)
	}
	if n := h.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'API_CALL' AND via_api_key = 'Unterrichtsplanung'
		AND field = '/schulkern.epochs.v1.CatalogService/CancelOffering' AND after_value = 'OK (dry run, api)'`); n != 1 {
		t.Fatalf("the row of the dry run: %d", n)
	}
	if n := h.count(`SELECT count(*) FROM processed_commands`); n != commands {
		t.Fatalf("%d stored commands after the dry runs, %d before", n, commands)
	}
	if n := h.count(`SELECT count(*) FROM background_jobs`); n != jobs {
		t.Fatalf("%d jobs after the dry runs, %d before", n, jobs)
	}
	if n := h.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Fatalf("%d notices after the dry runs, %d before", n, notices)
	}
	if a := h.api(readKey, catalogService+"CancelOffering", body, "Idempotency-Key", uuid.New().String()); a.Status != 403 || a.Reason != "read_only_key" {
		t.Fatalf("a cancel with a key Nur lesen: %d %s", a.Status, a.Reason)
	}
}
