# CLAUDE.md

All project rules live in **AGENTS.md** (shared by every coding agent). It is imported here so Claude Code loads it automatically:

@AGENTS.md

## Claude Code Session Rules

1. **Orient fast.** Read AGENTS.md §0–§2 and [docs/DECISIONS.md](docs/DECISIONS.md). Do not read `docs/archive/` (774 KB); grep it only for a specific term.
2. **State scope before work.** For phase work, list the `REQ-*` IDs and `UJ-*` steps you will implement, check them against the matrix, and build the happy path end to end first.
3. **Apply the pragmatism rules (AGENTS.md §7) in both directions:** don't add subsystems the journeys don't need, and don't strip safety invariants or reopen decisions to look tidy.
4. **Docs and code in lockstep.** If implementation shows a requirement is wrong, fix the requirement, the journey and the matrix in the same change, and add a `D-xx` entry for trade-offs.
5. **Verify before claiming done.** Run the relevant `go test`, Vitest and Playwright suites (and, for doc changes, the four consistency checks in AGENTS.md §8), then report actual results.
6. **Boundaries:** `C:\workspace\lernja` is read-only; destructive DB commands only against `testdb` clones; push only when the user asks.
7. **Keep this file and AGENTS.md current.** When the user states a new working rule or preference that applies to future sessions, add it to AGENTS.md §9 (project-wide) or here (Claude-specific) in the same session.
