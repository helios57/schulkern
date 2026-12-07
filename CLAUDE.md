# CLAUDE.md

All project rules live in **AGENTS.md** (shared by every coding agent). It is imported here so Claude Code loads it automatically:

@AGENTS.md

## Claude Code Specifics

- **Plan before building.** For any phase work from `docs/PLAN.md`, list the `REQ-*` IDs and `UJ-*` steps you are implementing before writing code, and check them against the traceability matrix.
- **Keep docs and code in lockstep.** If implementation reveals a missing or wrong requirement, update the requirement file, the journey and the matrix in the same change instead of silently diverging.
- **The `lernja` repository is read-only.** Read from `C:\workspace\lernja` to port code, and never edit it from this project.
- **Do not run destructive DB commands** against anything except `testdb` clones. Never point tests at a shared database.
- **Environment:** the developer machine is Windows 11 (PowerShell and Git Bash). Production and CI targets are Linux, so write POSIX shell for scripts that ship, and use forward slashes in docs.
- **Verify before claiming done:** run the relevant Go/Vitest/Playwright suites and report actual results. Coverage or leak gate failures are blockers, not warnings.
