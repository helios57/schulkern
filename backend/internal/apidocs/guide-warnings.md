An error is JSON `{ "code", "reason", "message", "next_step", "fields" }`; the HTTP status follows the code of gRPC. `reason` is a plain key, optionally with a count (`plan_confirmed`, `grid_in_use:3`). A key that carries a field, a list or a name (`reason:first_name`, `room_in_use:A1`, `no_coach:<name>`) and a sentence of a service come in `message` with `reason` empty (and `fields` empty): read `message` then, and the description of the call lists the keys it can answer.

| Status | `code` | What it means and what to do |
| :---: | :--- | :--- |
| 400 | `INVALID_ARGUMENT` | A field is wrong. Where the reason is a plain key (`idempotency_key`, `body`), `reason` and `fields` name it; otherwise read `message`. Correct it and call again. |
| 401 | `UNAUTHENTICATED` | No key, an unknown, expired or revoked key, or a locked account (a locked account's keys are revoked for good: ask the school admin to unlock the account, then create a new key). |
| 403 | `PERMISSION_DENIED` | `permission_denied`: the person may not do this. `api_disabled`: the school's setting does not allow her roles. `browser_only`: this action stays in the browser. `read_only_key`: the key only reads. |
| 404 | `NOT_FOUND` | No such ID, or the person may not see it; `no_such_method`: the path names no method. |
| 501 | `UNIMPLEMENTED` | The method belongs to a feature that is switched off on this installation. |
| 409 | `ALREADY_EXISTS`, `ABORTED` | It exists already, or another change came first: read again. |
| 412 | `FAILED_PRECONDITION` | A rule stops it, for example `plan_confirmed`, or `step_up_required`: do this in the browser, where Schulkern asks for the code (`next_step` says so). |
| 408 | `DEADLINE_EXCEEDED` | `body_timeout`: the body came too slowly (the whole call has 30 seconds). Send it again. |
| 413 | `RESOURCE_EXHAUSTED` | The body is over 512 KiB. |
| 429 | `RESOURCE_EXHAUSTED` | `rate_limited` (wait `retry_after` seconds, also in the header `Retry-After`) or `busy` (too many calls at once). |

**Warnings are no errors.** A response can hold `warnings[]` (for example `CLASH`, `RULE_GRADE`, `CAPACITY`): each says what is unusual, as in the browser (ADR-23). What a call did with a warning is in its description: some calls save the change as `PENDING`, some change nothing until the warning is overridden. Where the request has `override_reason`, staff who own the rule repeat the same call with a reason in words (it is stored and shown). Where it has `send_request`, anyone else repeats the call with it, which only sends a request to the owner of the rule and changes nothing yet. Read the warning to the person before you override it. Never override to make a script "pass".
