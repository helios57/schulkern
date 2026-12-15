package main

import (
	"fmt"
	"strings"
)

// llmsText is /llms.txt: the short guide an AI tool reads first, then one line per method.
func llmsText(d *Docs) []byte {
	var b strings.Builder
	b.WriteString(`# Schulkern JSON API

> Every unary RPC of Schulkern is also a JSON call: POST /api/v1/{package.Service}/{Method}. A call runs as the person who owns the key, with her rights of that moment, and never with more. This file is generated from the proto comments and from the rules of authz.

## Access

- Send "Authorization: Bearer skt_..." with a personal API key (a person creates it under Konto > API-Zugang; it is shown once).
- The school switches the API on (off by default), for the staff only or for all roles. With it off every call is 403 api_disabled.
- This file, /api/v1/openapi.json and /api/v1/methods.json need a session or a key: without one the answer is 401. Nothing here is public.
- A key of the mode "read only" calls only the methods marked "read only"; every other is 403 read_only_key.
- The roles listed with a method are the most that may call it; a service can narrow them further (a coach only for her own coachees, a teacher only for her own offerings).
- Marked "browser only" is never done through a key (403 browser_only): the keys themselves, the live stream, sign-in methods and sessions, the school's API and sign-in settings, health data and payroll fields. Marked "step-up" asks for a second factor, which a key does not have (412 step_up_required): do it in the browser.

## Where to read

- /api/v1/openapi.json: OpenAPI 3.1 of every method, with request and response schemas, rights and example.
- /api/docs: the same for people, with search.
- /api/v1/methods.json: one entry per method: purpose, rights, fields, error codes and reasons, example, curl.

## How to work

1. Read first: call the methods marked "read only" (List..., Get...) to see what exists. Never guess an ID.
2. Dry run: a method that supports it answers what it would change without changing it; where there is none, test on a copy of the data.
3. Write: make one new key per intended change (KEY=$(uuidgen); on Windows Git Bash has uuidgen, PowerShell [guid]::NewGuid()), reuse it for retries of that change, and send a command (a request with an idempotency_key) with an Idempotency-Key header or the field; the same key never does a command twice, so a retry after a timeout is safe. A key that was already used returns the answer of the first call and changes nothing, even when the body differs: use a new key (a new UUID) for every new change. The curl examples start with KEY=$(uuidgen); echo "Idempotency-Key: $KEY" and send the key from $KEY: on a retry set KEY to the printed value, never run uuidgen again for the same change. An example of a command is a template: every placeholder in angle brackets must be replaced by a value you checked, copied as it stands it is refused. With another method, a key that was already used answers 400 idempotency_key.
4. Check: read again and compare with what you meant to do. Every command with a key shows in the audit trail as "über API: <name of the key>".

## Errors and warnings

- An error is JSON {code, reason, message, next_step, fields}; the HTTP status follows the code (INVALID_ARGUMENT 400, UNAUTHENTICATED 401, PERMISSION_DENIED 403, NOT_FOUND 404, ABORTED and ALREADY_EXISTS 409, FAILED_PRECONDITION 412, RESOURCE_EXHAUSTED 429, 413 for a body that is too large, 408 body_timeout for a body sent too slowly).
- reason is a plain key, optionally with a count (plan_confirmed, grid_in_use:3). A key that carries a field, a list or a name (reason:first_name, room_in_use:A1) and a sentence of a service come in message, with reason empty; read message then.
- A warning is no error: the response lists warnings[], and what the call did with it is in its description (some save the change as PENDING, some change nothing). Where the request has override_reason, staff who own the rule repeat the same call with a reason; where it has send_request, anyone else repeats it with send_request, which only sends a request to the owner of the rule and changes nothing yet. Read the warning to the person before you override.
- 404 NOT_FOUND no_such_method: the path names no method; 501 UNIMPLEMENTED: the method belongs to a feature that is switched off on this installation.
- 429 rate_limited carries retry_after (seconds). Limits: 20 calls a second per key (burst 40), 4 calls at once per key, a body of at most 512 KiB.

## Methods

`)
	svc := ""
	for _, m := range d.Methods {
		if m.Service != svc {
			svc = m.Service
			fmt.Fprintf(&b, "\n### %s\n\n", svc)
		}
		marks := marksOf(m.Rights)
		fmt.Fprintf(&b, "- %s %s%s: %s\n", m.Path, "", marks, oneLine(m.Summary))
	}
	return []byte(b.String())
}

func marksOf(r Rights) string {
	var marks []string
	if r.BrowserOnly {
		marks = append(marks, "browser only")
	} else {
		if r.ReadOnly {
			marks = append(marks, "read only")
		}
		if r.StepUp {
			if r.StepUpWhen == "roles" {
				marks = append(marks, "step-up when roles are given")
			} else {
				marks = append(marks, "step-up")
			}
		}
		switch {
		case len(r.Roles) == roleCount:
			marks = append(marks, "every role")
		case len(r.Roles) > 0:
			marks = append(marks, "roles "+strings.Join(r.Roles, ","))
		}
	}
	if len(marks) == 0 {
		return ""
	}
	return " [" + strings.Join(marks, "; ") + "]"
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if r := []rune(s); len(r) > 220 {
		s = string(r[:217]) + "..."
	}
	return s
}

// roleCount is how many roles there are: a method that every role passes reads "every role". main sets it from authz.
var roleCount = 10
