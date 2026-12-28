# Workflow: Bundles, Waiting Time and Rounds

How the work is planned and improved (owner, 2026-12-24: «nutze die Zeit während auf builds gewartet wird um die weitere entwicklung zu optimieren und planen, damit ähnliche themen zusammen angegangen werden und effizienter umgesetzt werden»). It adds to [AGENTS §10](../AGENTS.md), which holds the gates, reviews and the merge recipe; no rule here drops a gate or a review. The bundles stand in [PLAN §1b](PLAN.md), the results of the rounds in [the retro log](making-of/RETRO.md).

## 1. Bundles

1. **Group by what the code shares**, not by milestone: the same package, the same pages, the same tables or the same rule. One bundle is one branch.
2. **Size:** as many related issues, usually three to nine, as one agent can finish without losing the thread and one reviewer can read whole. A longer row of PLAN §1b is built as several bundles, cut when it starts. A bundle whose hand-written diff grows beyond about 15,000 added lines is cut before its first review, or its first review is split by area.
3. **One after the other:** one agent works at a time, and builds, fixes and reviews count alike (owner, 2026-12-26). The next bundle starts when the one before is merged. A bundle that has to change a few lines in many packages keeps them small and names them in its brief. The shared lists ([PLAN §1a](PLAN.md)) only get new lines, and each lane has its own migration range.
4. **Feedback of the head of the partner school goes first:** new items join the running plan at once. An item joins a bundle of its area that has not started, and that bundle moves to the front of its lane; otherwise the items form the next bundle. Either way they come before every other open slice ([AGENTS §9](../AGENTS.md)).
5. **Leftovers travel with their area:** when a bundle starts, its brief takes the open points of the leftovers issue ([#105](https://github.com/helios57/schulkern/issues/105)) that touch the same files. Points that lose data, leak something or show something wrong come first; there is no separate clean-up project.
6. **Shared parts first:** what several issues of a bundle need (a filter, a list, a PDF frame) is built once, as the first commit of the bundle.
7. **Finished bundles travel as a train** (owner, 2026-12-25): the main session collects them on one branch `train/N` with one full local gate run, one pull request and one CI run ([AGENTS §10](../AGENTS.md) *Trains*). A bundle that is not ready waits for the next train.

## 2. While a build, a gate run or a review is running

The main session takes the first item that has work. It starts no second agent and no heavy run.

1. Red `main`, then new feedback of the head of the partner school: answer in the ticket, place it in a bundle.
2. The brief of the next bundle of each lane: issues, acceptance criteria, files, decisions already made, points of #105, migration range. It is ready before the lane is free.
3. A round that is due (§4).
4. Board and issues: closed issues leave *In Arbeit* and *Pull Request*, the order of *Bereit* matches the bundles.

Documentation that comes out of this joins a branch before its first review, otherwise the next bundle: a rule added just before the last review costs one more review and one more CI run. It gets a pull request of its own only when no bundle is being built.

## 3. Checklist before the first review

Reviews kept finding the same kinds of defects. The building agent checks each point against its own diff and says so in its report; reviewers look here first. A finding that comes up in two bundles becomes a point here, or better a gate or a shared part that makes it impossible.

1. **Who must not see it:** staff who are parents of the child, and somebody a pickup restriction names. Check every way out: lists, answers of commands, error texts, tasks, notices, live events, exports, paper. For what somebody may know, a restriction that begins later counts from today on. A new kind of an existing record is closed by default for every call, file, export and API key that takes the same ID; a test walks through them.
2. **A reduced view is never stored or printed as the whole.**
3. **A sealed value that does not open** is neither empty nor overwritable: refuse with `unreadable`, and hide the edit.
4. **Commands name what the person saw:** a decision, a removal or a second report carries the version or a new ID of the row, so a stale click changes nothing newer.
5. **Pages with slow answers:** only the newest answer counts, what is typed while saving stays, a changed input gets a new idempotency key, leaving asks when something is unsaved. The new specs run once with random delays of 0–250 ms, and the delay is removed afterwards.
6. **Rights that change while a page is open:** the page follows or closes.
7. **Every page opens by its address,** on the phone too, with its styles and texts.
8. **Tests can fail:** each fix is undone once to see its test turn red. Walks over all calls send requests that are really carried out, nested fields included, and read error texts too.
9. **Coverage with a margin:** a changed package stays at 90.5 % or more, so timing in CI does not push it below the gate. The report of a bundle names the number of every changed package, also of one that only got a line.
10. **A new feature is complete:** topic of its notices, demo data, retention, rotation of its sealed columns, its place on the demo (`SCHULKERN_FEATURES`). A new topic, tab or menu entry stands in a list that a journey of another area reads: UJ-11.S10 (topics) and UJ-17.E129 (tabs under *Personen*) are changed and run with it.
11. **A change of the live stream reaches every page:** whoever changes `core/events`, `command`, `session` or `authz` runs all specs with live steps (a second person's `newPage()`) before the push, not only those of the own journey.
12. **A start page that loads something new is on the lists:** `frontend/scripts/starts.mjs` names it, so the page does not wait one more way to the server (FRONTEND-AND-UX §1). A static check reads what the frame and the start pages load on their own; for what a component inside them loads, every change of the frame or of a start page runs `e2e/smoke/start.spec.ts` in its area checks.
13. **A rule that moves to one place** takes every reader of the old source with it in the same round: search the tables, columns and functions that answered the question before, in Go and in SQL.
14. **The report of a bundle names the idle memory of the server** and the size of the first package, before and after, so that a slow growth is seen before a limit is reached. A new constructor, `With…`, `On…`, topic, renderer or nightly step goes into the `assembly.go` of its package, where there is one ([OVERVIEW](architecture/OVERVIEW.md), budget of the memory). CI measures about 1 MB more than the owner's machine: from 38 MB on there, the bundle lowers the memory before it reports.
15. **What happens when the network or the server goes away while this part loads?** It asks again with the connection (`core/lazy-card.ts`), and the test says so.
16. **Cheap checks before the long run:** `selftest` and the step check (the *Features* line names every new step) run first; each of them once cost a whole gate run. A bundle with a new migration or a stored file also runs `go test ./migrations` in `backend/`: its tests look at the whole repository (the retention of every table, the clean-up of every file).
17. **A query answers in time without statistics too:** what reads the whole school is tested like `schoolyear/plan_test.go` on tables that nobody has analysed. The full local run takes a template of the test database that was built fresh, because an old one has statistics that CI does not have. A changed `.proto` file runs the page of the API documentation too (`UJ-13.S14`, 320 px): it shows every new name and comment.
18. **A Go test that asks for many people one after the other** opens a new connection for each round: the server closes one that is silent for 40 seconds.
19. **A rule over people and days comes with the table of its states** before the first review, and with a test that walks through it: every state with every action, and the text each person reads. The states include who belongs to whom on which day, the gap between two school years, a next school year that is not released yet, and somebody who leaves. A fix of such a rule changes the table first. What holds now is computed by one function from everything that was said, by the time it was seen and not by the time it arrived, never kept up to date in several places. Where somebody outside was told something, the rule compares what was told last with what is true now, and a test walks every order of the steps against its own idea of the truth, because a hand-written table misses orders.
20. **What belongs to the whole PostgreSQL server** (roles, passwords) is locked and tested as such: an advisory lock holds for one database only, and test packages run side by side. A test never changes the password of a role that others use. They also include what the night deletes, each way a person is linked (by hand, import, release), and a value nobody entered: it is missing and is asked for, never derived from another one.
21. **After a crash of the computer** the compose projects are removed (`ci/clean.sh`; the test databases run without fsync), and the first run installs the frontend packages again.
22. **Nothing new in the first package:** a text goes into the dictionary of the page that shows it, never into `shell.json` unless the frame shows it without a click; a class goes into the sheet of its area, one that only the shell has into `menu.css`; a sheet or dialog comes with `lazyCard`, or with the part that needs it without a network (FRONTEND-AND-UX §1).
23. **A changed default is a change of the rule:** search the requirements, the journeys, the texts in four languages and the tests for the old number in the same round. A statement about the law says no more than its source.
24. **A changed example data set is loaded as the demo loads it:** a bundle that changes the example data runs the tests of `cmd/schulkern` (`demo-reset` with testers and with the mail domain) before it reports. The same search covers the data model, the changelog, the comments of the proto files and the head of the migration, whose text is fixed once it is merged.
25. **"Nothing there" is asserted on a page that has loaded:** `toHaveCount(0)` or `not.toContainText` right after `goto` is green before the list arrives. The test first waits for what the page shows when it has read its data (for the notices `openNotices` in `e2e/fixtures/decide.ts`).
26. **A stall or a test that dies at its limit is measured before it is explained:** the durations of the last runs show whether it grew, and a recording beside a full run (pressure, blocked processes and what they wait for) shows what stood still. After every merge the orchestrator reads the Go packages of the CI run: one above half of the time limit is made faster in the next bundle. The large packages of one CI part run at the same time and share its processors, so the same package can take twice as long beside another one: look first at what ran beside it (`GO_SHARDS` in `gates.yml`).
27. **The result of a run is read before the next step:** the pull request opens after the last line of the gate run says green, never in the same command that shows it.
28. **What is hidden is hidden at the door, and every door is listed:** a row that one group must not see yet is left out where the reader is known, never query by query, and who reads without a known account counts as the most restricted reader. The brief lists the ways out before the build: calls, files, calendar addresses, printed lists, jobs, emails and pushes. A comparison test with and without the row walks all of them.
29. **A new constraint meets old rows:** a migration that adds one has a test that puts rows it would refuse in place before it runs. The new version must start there.
30. **A field that saves at once keeps the last choice:** `[skSaved]` and `Turns` (FRONTEND-AND-UX §7). Its test chooses A, B, A with late answers and with a failed first one.
31. **A command sees every child:** a page reads through views that leave out whom a pickup restriction keeps from the reader, a command and a job do not. Whatever a command decides by facts about other children takes them from `people.Hers`, `duty.Hooks.StandsInFor` or `onsite.TeamAt`. The test compares, for every child, what the page offers with what the server allows, before and after the kept child moves. The walk of `UJ-10.E90` (`KeptCommands`) calls every command in two schools that differ in where that child is; a new command is in it without an entry, or stands in `neverCarriedOut` with the reason.
32. **The second review tries what the first one only read:** its brief names those parts and asks for probes there.

## 4. Rounds

Each round is short, uses facts (CI runs, review findings, issues) and ends with changed rules, issues or bundles. A round without a result writes nothing.

| Round | When | What happens | Result |
| :--- | :--- | :--- | :--- |
| **Retro** | after every merged bundle | Look at red CI runs, review findings, repeated work and waiting. Name at most three causes and one measure for each. | a point in §3, a gate, a shared part or an issue; a row in the retro log |
| **Planning** | after new feedback of the head of the partner school, and when a lane has less than one prepared bundle | Read the open issues, group them (§1), set the order. | PLAN §1b, the order of *Bereit*, the brief of the next bundle |
| **Optimization** | after every fifth merged bundle, and at once when the median CI run is 20 % slower than in the last row of the retro log | Measure first (`ci/profile.sh`, slowest specs, Go tests and jobs), then remove the largest causes. Never raise a timeout, never skip a gate. | a `technik` issue in a bundle, before and after numbers |
| **Enhancement** | when all slices of an area are on the demo | Walk the area on the demo as each role that uses it, on the phone and on the desktop: too many steps, unclear texts, missing ways back, things done twice. | small points join a bundle of the area, larger ones become `wunsch` issues; nothing is built from a round alone |

A rule that has not helped for five bundles is removed in a retro, so this file stays short.
