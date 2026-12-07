# CLAUDE.md

All project rules live in **AGENTS.md** (shared by every agent) and are imported here:

@AGENTS.md

## Claude Code Session Rules

1. **Orient fast:** read AGENTS.md §0–§2, the Status section of [docs/PLAN.md](docs/PLAN.md) and [docs/DECISIONS.md](docs/DECISIONS.md), then only the docs the task needs (AGENTS.md §2).
2. **State scope first:** for implementation, list the `REQ-*` IDs and `UJ-*` steps you will cover and build the happy path end to end before edge cases.
3. **Apply AGENTS.md §7 both ways:** no subsystems the journeys don't need, and no stripping of safety invariants or reopening of ADRs without new facts.
4. **Decisions need facts:** when adding or changing an ADR, verify the facts against primary sources (release notes, Fedlex, SIX, Microsoft Learn), cite them, and mark anything unconfirmed as unverified. Edit the ADR in place; keep no superseded copies.
5. **Docs and code in lockstep:** if implementation shows a spec is wrong, fix the requirement, the journey and the matrix in the same change.
6. **Verify before claiming done:** run the relevant `go test`, Vitest and Playwright suites (for doc changes, the AGENTS.md §8 checks) and report the actual results.
7. **Boundaries:** `C:\workspace\lernja` is read-only; destructive DB commands only against `testdb` clones; push only when the user asks.
8. **Feedback loop:** fetch open items from the test instance with `GET /feedback/export` (token in the local environment as `SCHULKERN_FEEDBACK_TOKEN`; or use the file the owner provides). For each item, change the requirement/journey/matrix first (AGENTS.md §8), then the code, then close it with `POST /feedback/{id}/close?ref=<commit>`. Unclear items become open owner questions in PLAN Status, not guesses.
9. **No human steps:** never plan work that needs a human developer, reviewer or translator ([ADR-25](docs/DECISIONS.md)); automate it or let testers check it on the test build.
10. **Keep the rules current:** when the user states a rule for future sessions, add it to AGENTS.md §9 (project-wide) or here (Claude-specific) in the same session. Owner decisions go into the relevant ADR as dated facts.
11. **Keep the state current:** with no task given, take the next open step in PLAN Status. Update Status (phase, next step, accepted build, open questions) in the session's last commit.
12. **Review before acceptance:** before marking a phase ready for the users, run the automated code review and the security review on the phase diff, fix what they find, and record the result in PLAN Status.
13. **Roll-outs go through the manifests:** to put a build on the test instance, bump its image tag + digest in `deploy/k8s/overlays/test` and tell the hosting project (PLAN Status); never store host names or secrets in the repository. `overlays/production` changes only after the owner approved the accepted build ([ADR-25](docs/DECISIONS.md)).
