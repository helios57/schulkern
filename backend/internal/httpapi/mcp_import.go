package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"

	"google.golang.org/grpc/codes"
)

// The tool import_file (slice 1D.23; REQ-TECH-RPC-017, API-AND-MCP §8): the roster files of the old system as text, a
// dry run through DryRunRoster (a read for a key) and, with dry_run false, the request to apply the run, which only the
// person does in the browser (ApplyRoster asks for a step-up). Both go through API.slotted like every call.

const (
	// importMaxFile is the largest file (adapters.MaxFileBytes, 120 KiB); the service enforces it too.
	importMaxFile = 120 << 10
	// importPath is the page Personen-Import; a stored run opens with ?run=<id>.
	importPath = "/people/import"

	studentsFile = "students.csv"
	staffFile    = "staff.csv"
)

const (
	dryRunRosterMethod = "/schulkern.core.v1.AdapterService/DryRunRoster"
	applyRosterMethod  = "/schulkern.core.v1.AdapterService/ApplyRoster"
)

// importLink is where the person opens the stored run.
func (c *mcpCall) importLink(runID string) string {
	return c.origin + importPath + "?run=" + url.QueryEscape(runID)
}

// failResult is a tool result with the error JSON of the API for the code and the reason (never an RPC-level error).
func (c *mcpCall) failResult(code codes.Code, reason string, extra map[string]any) (int, *rpcResponse) {
	w := &bufferedResponse{header: http.Header{}}
	writeAPIStatus(w, httpStatus(code), code, reason, 0)
	return c.errorWith(w.body.Bytes(), extra)
}

// errorWith is the error JSON body as a tool result with isError, with more keys.
func (c *mcpCall) errorWith(body []byte, extra map[string]any) (int, *rpcResponse) {
	var v map[string]any
	if json.Unmarshal(body, &v) != nil || v == nil {
		v = map[string]any{}
	}
	for k, x := range extra {
		v[k] = x
	}
	return c.toolResult(v, true)
}

// importFile is the tool import_file.
func (c *mcpCall) importFile(args map[string]json.RawMessage) (int, *rpcResponse) {
	var kind, runID string
	dry := true
	if raw, ok := args["kind"]; ok && json.Unmarshal(raw, &kind) != nil {
		return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: kind is a string.", nil)
	}
	if raw, ok := args["run_id"]; ok && string(raw) != "null" && json.Unmarshal(raw, &runID) != nil {
		return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: run_id is a string.", nil)
	}
	if raw, ok := args["dry_run"]; ok && string(raw) != "null" && json.Unmarshal(raw, &dry) != nil {
		return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: dry_run is a boolean.", nil)
	}
	files := map[string]string{}
	if raw, ok := args["files"]; ok && string(raw) != "null" && json.Unmarshal(raw, &files) != nil {
		return c.fail(http.StatusOK, rpcInvalidParams, "Invalid params: files is an object of texts.", nil)
	}
	if kind != "roster" {
		return c.failResult(codes.InvalidArgument, "unknown_kind", map[string]any{"fields": []string{"kind"}})
	}
	if !dry && runID != "" {
		return c.apply(runID)
	}
	students, staff := files[studentsFile], files[staffFile]
	for name := range files {
		if name != studentsFile && name != staffFile {
			return c.failResult(codes.InvalidArgument, "unknown_file", map[string]any{"fields": []string{"files"}})
		}
	}
	if len(files) != 2 || students == "" || staff == "" {
		return c.failResult(codes.InvalidArgument, "files", map[string]any{"fields": []string{"files"}})
	}
	if len(students) > importMaxFile || len(staff) > importMaxFile {
		return c.failResult(codes.InvalidArgument, "too_large", map[string]any{"fields": []string{"files"}})
	}
	body, _ := json.Marshal(map[string]string{
		"studentsCsv": base64.StdEncoding.EncodeToString([]byte(students)),
		"staffCsv":    base64.StdEncoding.EncodeToString([]byte(staff)),
	})
	status, out := c.run(dryRunRosterMethod, body, "", false)
	if status != http.StatusOK {
		return c.apiResult(status, out)
	}
	var resp struct {
		Run struct {
			ID             string `json:"id"`
			StudentsRows   int    `json:"studentsRows"`
			StaffRows      int    `json:"staffRows"`
			NewCount       int    `json:"newCount"`
			ChangedCount   int    `json:"changedCount"`
			UnchangedCount int    `json:"unchangedCount"`
			ErrorCount     int    `json:"errorCount"`
			MissingCount   int    `json:"missingCount"`
			Committable    bool   `json:"committable"`
			Issues         []struct {
				File       string `json:"file"`
				Line       int    `json:"line"`
				Column     string `json:"column"`
				Code       string `json:"code"`
				ExternalID string `json:"externalId"`
			} `json:"issues"`
			IgnoredColumns []string `json:"ignoredColumns"`
		} `json:"run"`
	}
	if err := json.Unmarshal(out, &resp); err != nil || resp.Run.ID == "" {
		return c.apiResult(http.StatusInternalServerError, nil)
	}
	r := resp.Run
	if !dry {
		return c.apply(r.ID)
	}
	issues := make([]map[string]any, 0, len(r.Issues))
	for _, i := range r.Issues {
		issues = append(issues, map[string]any{"file": i.File, "line": i.Line, "column": i.Column, "code": i.Code, "external_id": i.ExternalID})
	}
	ignored := r.IgnoredColumns
	if ignored == nil {
		ignored = []string{}
	}
	return c.toolResult(map[string]any{
		"run_id": r.ID, "students_rows": r.StudentsRows, "staff_rows": r.StaffRows,
		"new": r.NewCount, "changed": r.ChangedCount, "unchanged": r.UnchangedCount, "errors": r.ErrorCount,
		"missing": r.MissingCount, "committable": r.Committable, "issues": issues, "ignored_columns": ignored,
		"link":      c.importLink(r.ID),
		"next_step": "Nothing was changed. Show the person the report; she opens the link and applies the run in the browser with her second factor.",
	}, false)
}

// apply asks ApplyRoster for the run. It needs a step-up that a key never has, so the answer is the error
// step_up_required with the link; the call itself is made, so the rights and the mode of the key decide first.
func (c *mcpCall) apply(runID string) (int, *rpcResponse) {
	body, _ := json.Marshal(map[string]string{"runId": runID})
	status, out := c.run(applyRosterMethod, body, "", false)
	extra := map[string]any{"run_id": runID, "link": c.importLink(runID)}
	if status == http.StatusOK {
		var v map[string]any
		if json.Unmarshal(bytes.TrimSpace(out), &v) != nil {
			v = map[string]any{}
		}
		for k, x := range extra {
			v[k] = x
		}
		return c.toolResult(v, false)
	}
	return c.errorWith(out, extra)
}
