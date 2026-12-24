# Making-of

Schulkern is built entirely by Claude Code ([ADR-25](../DECISIONS.md)). The owner writes short prompts, mostly decisions and corrections; users only look at designs and test builds. [PROMPTS.md](PROMPTS.md) is the record: every prompt of the owner, every brief the orchestrator gave a subagent and every commit, day by day. It is the source for the making-of video published with each release. [RETRO.md](RETRO.md) is the log of the retro and planning rounds.

## How it was built

- **One orchestrator, many subagents.** A single Claude Code session plans, splits the work and commits. It hands each piece to a subagent with a brief that names its goal, its files and what it must not touch; parallel agents work in their own git worktrees. Research agents verified the facts behind the [architecture decisions](../DECISIONS.md) before code existed.
- **Specification first.** Requirements, user journeys, personas and design boards came first and were reviewed several times by independent agents. Every table, RPC, screen and test traces to a requirement and a journey step ([matrix](../user-journeys/00-TRACEABILITY-MATRIX.md)).
- **Slices.** Implementation follows [PLAN.md](../PLAN.md): one slice is one to six journey steps, built end to end (migration, Go, proto, Angular, tagged tests) in one commit.
- **Review loop.** After every slice a fresh agent reviews the diff; another one fixes the findings; a new fresh agent reviews again, until a review finds nothing. The first slice took six rounds.
- **Gates.** `ci/gates.sh` runs the same checks locally and in CI: formatting, lint, Go tests with the race detector and coverage, the journey suite in real browsers, dependency, time and colour checks, a secret scan, a self-test that plants violations each gate must catch, and more ([AGENTS.md §10](../../AGENTS.md)).
- **Docker only.** Nothing is installed on the developer machine or the CI runner besides Docker and a POSIX shell; Go, Node, buf, Playwright, PostgreSQL and Mailpit run as pinned images.

## Working with the partner school

The head of the partner school (*Schulleitung*) takes part in the open: her wishes, bug reports and answers are GitHub issues, and she builds slices herself with her own coding agent and opens pull requests, which the owner reviews and merges (AGENTS.md §9). Agents write every issue, comment and pull-request text anonymised, with the personas only. Her prompts run in her own sessions and are not part of PROMPTS.md; the conversation lives on GitHub:

- [wishes](https://github.com/helios57/schulkern/issues?q=is%3Aissue+label%3Awunsch), [questions to the school](https://github.com/helios57/schulkern/issues?q=is%3Aissue+label%3Aschule) and [all decided questions](https://github.com/helios57/schulkern/issues?q=is%3Aissue+label%3Afrage+is%3Aclosed), each with the answer as a comment;
- the [merged pull requests](https://github.com/helios57/schulkern/pulls?q=is%3Apr+is%3Amerged), with the reviews;
- the [board](https://github.com/users/helios57/projects/2), which shows who builds which slice;
- the [CHANGELOG](../../CHANGELOG.md), which records each of her decisions with its date.

## Regenerating PROMPTS.md

PROMPTS.md is generated, never edited by hand, and regenerated in every session (before its last commit), so the record stays complete:

```sh
sh ci/making-of.sh ~/.claude/projects/<project folder> <denylist outside the repository>
```

`ci/making-of.sh` runs [`ci/making-of.mjs`](../../ci/making-of.mjs) (Node, standard library only) in the Node image pinned by `ci/toolchain/Dockerfile`, with the transcript folder mounted read-only and the commits from `git log`. It keeps the owner's prompts verbatim, abridges each subagent brief to its first paragraph and its scope, and drops system reminders, tool output, task notifications, pasted content and the automated five-minute check-ins (one count per day).

**Redaction.** The transcripts name things that never enter this repository: the partner school, its people and documents, private paths, addresses, host names and secrets. The denylist (one regular expression per line, kept outside the repository because it contains those terms) replaces each hit with «[entfernt]»; an entry that cannot be made safe is dropped whole. The script prints only counts. After generating, check that the denylist finds nothing in `docs/making-of/` and `README.md`, then read the file before committing it.
