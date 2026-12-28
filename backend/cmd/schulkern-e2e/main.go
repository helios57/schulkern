//go:build e2e

// Command schulkern-e2e is the one sanctioned test build (ADR-11, AGENTS.md
// §6.1): the release wiring of internal/app plus a settable clock and a
// loopback control listener. It needs the build tag "e2e", is never copied
// into the image (gate in ci/gates.sh) and changes nothing about
// authentication.
//
// One process serves one test. It clones the fixture template into its own
// database, listens on free loopback ports, prints one JSON line when it is
// ready and drops its database when it is told to shut down:
//
//	{"url":"http://127.0.0.1:41873","control":"http://127.0.0.1:38211","token":"…","database":"schulkern_t_…","start":"2027-01-11T08:00:00+01:00","feedback_token":"…"}
//
// Environment: SCHULKERN_TEST_DB_URL (superuser DSN, see internal/testfx),
// SCHULKERN_ENV=development, optional SCHULKERN_E2E_NOW (RFC 3339 start time
// of the clock; default: testfx.FixtureStart; it stands still), optional
// SCHULKERN_E2E_ENV (production or test: the wiring of that environment, UJ-13.E4), optional
// SCHULKERN_DEMO=1 (a demo instance: the clone holds the demo seed, with the role addresses on
// SCHULKERN_DEMO_MAIL_DOMAIN when that is set; it is cloned from the demo template, which
// `schulkern-e2e demo-templates <domain>…` builds ahead of a run), optional SCHULKERN_E2E_FRESH=1 (a
// school before its first roster sync: students, guardians and classes are removed, fresh.go), optional
// SCHULKERN_E2E_HOST=localhost (the base URL names localhost: passkeys need a domain), optional
// SCHULKERN_E2E_WITHOUT_LAST_EPOCH=1 (the last epoch of the school year is removed, fresh.go), optional
// SCHULKERN_E2E_LOST_FIELD_KEY=1 (Leo's health data is sealed with a key the server does not have, health.go; UJ-06.E7; "given-up": and the operator gave it up; UJ-06.E62), optional
// SCHULKERN_E2E_PROFILE_DIR (CPU, heap and allocation profiles of the process
// are written there, ci/profile.sh), optional SCHULKERN_TEST_SMTP_ADDR (the
// shared Mailpit as host:port; without it sending mail fails). The mail
// settings of an installation (SMTP_HOST, SMTP_PORT, SMTP_FROM) are derived
// from it; the sender is testSender. SCHULKERN_FIELD_KEYS is a fresh random key
// of the process, or SCHULKERN_E2E_FIELD_KEYS, the key the journey run generated
// for all its servers (e2e/fixtures/global-setup.ts): no key is ever in the
// repository, and nothing in the fixture template is sealed with one.
//
// Sessions (AGENTS.md §6.8): optional SCHULKERN_E2E_SAVE_AS names the session
// template of a journey run (testfx.SessionTemplatePrefix). The setup project's
// server signs the staff personas in for real (sign-in link, second factor) and,
// after a clean shutdown, keeps its clone under that name instead of dropping it.
// Optional SCHULKERN_E2E_TEMPLATE names that session template: the server clones
// it instead of the fixture template, so a test starts with those sessions.
// SCHULKERN_E2E_BUILT=1 says that its server had the same features on, so their data is there.
//
// Control listener (bearer token from the ready line):
//
//	GET  /stats      connections, streams, subscribers, goroutines (without the control listener's own)
//	POST /clock      {"set":"2026-08-17T08:00:00+02:00"} or {"advance":"36h"}
//	POST /quiesce    returns when due jobs have run and the outbox is drained
//	POST /mail       {"from":"…","to":["…"],"subject":"…","text":"…"} sends through the test build's
//	                 mail transport, which tags every recipient with the database name (mail.go)
//	POST /oauth/identity  {"provider":"GOOGLE","sub":"…","email":"…","email_verified":true,"tenant":"tid-other"}
//	                 sets who signs in at the local Google or Microsoft from now on (oidctest)
//	POST /access-log/change  {"entry":2}  changes one byte of an entry of the access log as the owner of the schema (UJ-06.E2)
//	POST /school-year/release  releases the school year in preparation (until slice 11A.2d)
//	POST /shutdown   stops the server and drops the database
//	GET  /debug/pprof/…  the standard pprof endpoints (only in this build)
package main

import "github.com/helios57/schulkern/backend/cmd/schulkern-e2e/server"

func main() { server.Main() }
