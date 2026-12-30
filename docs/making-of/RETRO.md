# Retro Log

One entry per round ([WORKFLOW §4](../WORKFLOW.md)), newest first: facts, causes, measures. This file is history; the rules that follow from it stand in WORKFLOW and [AGENTS](../../AGENTS.md).

## 2026-12-30, after the forty-fifth train (pull request #594)

**Facts**

- Two fresh reviews found no blocker, and the CI run was green at the first try.
- The full local run had two red tests: a journey still expected the old text of an option, and a start of the program took over ten seconds while the threads of the running containers were halved.
- The bundle carried old rows over, and the merge waited for a changeover test, although the owner had said two days before that nothing has to be carried over.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Older rules that asked for the opposite stayed beside the decision of the owner, and the review briefs repeated them. | One rule in one place (AGENTS §9 *Migrations and old data*); a decision removes the rules it contradicts in the same change (WORKFLOW §3.39). |
| The limits of a test run were changed while it ran. | They are set before a run starts; a run whose limits changed is repeated. |

## 2026-12-30, after the forty-fourth train (pull request #590)

**Facts**

- The local gates and the CI run were green at the first try, and three fresh reviews found no blocker.
- The next bundle (the rest of #586) took four and a half hours to build: about three hours of waiting for commands and one and a half of work.
- The longest single wait was the rendering of design boards: 31 minutes, one after the other.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| The agent waited for runs instead of editing the next area. | Runs go to the background, and the full local run starts with the first review (WORKFLOW §3.37). |
| Every change of a page was drawn a second time as a board. | Boards only for pages that are not built yet (AGENTS §9). |

## 2026-12-30, after the forty-third train (pull request #589)

**Facts**

- Every finished CI run was green at the first try, 16 to 17 minutes.
- Four review rounds in a row found documents that still described what the bundle had removed.
- The first review found four blockers, all in rules that the bundle had kept and made smaller.
- The next bundle (#587) was first built as a guard in front of every call, over weeks and with several reviews. Then it turned out that nobody had ordered the function: it came from the first specification. It is a hint now.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Affected documents were searched by keywords. | A removal reads the touched sections from start to end before the first review, and compares the tests of what stays (WORKFLOW §3.36). |
| Nobody asked who had ordered a function before it was built and extended. | The brief names who ordered each part; what nobody ordered is not built, and a finding that would extend it is dropped (§3.31). |
| Each small bundle costs a full local run, a CI run and its reviews. | Larger bundles (§1.2). |

## 2026-12-29, after the forty-second train (pull request #588)

**Facts**

- The one CI run was green, and the demo took the new build without an empty database.
- After the first review, the later ones found only documents and comments that still named what had been removed.
- The first review of the next bundle (#586, epochs) found two people who believed something false: a child whose dropped lesson took place again, and a deputy who had been replaced.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| A state computed at reading forgets what people were told before. | What was told holds until somebody takes it back, or the same people are told (WORKFLOW §3.35). |

## 2026-12-29, after the forty-first train (pull request #585)

**Facts**

- The local gates and the CI run were green at the first try, 22 minutes in CI.
- The last fresh review found two defects in words, not in rules: the reminder of a trial showed an ID, and parents were told to ask the wrong person after the enrolment window.
- The first review of the next bundle found the same kind again: a child put on the waitlist by the office was reported as enrolled. The tests looked at the state only.
- The status document for the school still described a page that the bundle had removed.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Tests check that a notice exists, not what it says in each state. | The words are asserted for every recipient and state (WORKFLOW §3.33). |
| Removed parts were searched for by their names in the code. | Searched for by their names on the screen too (§3.34). |

## 2026-12-28, after the fortieth train (pull request #584)

**Facts**

- The first CI run was red twice: four packages were below 90 % coverage, and the new walk over every command died at its limit of ten minutes, although it took 122 seconds on the owner's machine.
- The last fresh review found that the answer of a command about chores gave a kept child away, in a table the walk did not move.
- The API comment of the same command still said that nobody is told.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| A red Go test hid the coverage part of the local run. | Coverage per changed package before the report, and read again after the fix (WORKFLOW §3.9). |
| A heavy test was measured on twelve threads only. | Measured with four threads, with its own entry in the recorded durations (§3.26). |
| A new table about children was unknown to the walk. | Whoever builds one moves it in the walk (§3.31); comments of changed RPCs are read again (§3.23). |

## 2026-12-28, retro, planning and optimization round (trains 34 to 38)

**Facts**

- Of the last five trains, two had a red CI run (34 and 37). The one of train 37 was a real defect: the answer to a first click reset a box while the second choice was being saved.
- A green CI run took 14 to 21 minutes. The slowest Go package took 541 seconds in CI; split in two, its larger part took 206 and 316 in two runs. `cmd/schulkern` took 352 and 246: the same package varies by a third from run to run.
- The second fresh review found a blocker the first had not found in trains 37 and 38. Both were of one kind: what a person must not know could be concluded from a command, a job or a calendar, while the pages were right.
- The full local run of train 38 was red after its Go tests, because a count in PLAN was not updated.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Reads leave out a kept child by themselves, commands and jobs do not. | The shared definitions leave her out (`people.Hers`, `duty.Hooks.StandsInFor`, `onsite.TeamAt`); a walk over every command compares what a restricted person gets before and after the child moves ([#566](https://github.com/helios57/schulkern/issues/566)). |
| A stale count is noticed only after the long gates. | `ci/steps.mjs check` runs first in a full local run and stops it when it is red, and the building agent runs it before its report. |
| Reviews of a rewritten area read what the first review had read. | The brief of the second review names what the first only read and did not try, and asks for probes there. |

## 2026-12-26, after the twenty-sixth train (pull requests #528 and #529)

**Facts**

- The full local run took 47 minutes. The CI run of the pull request took 17 minutes and was green at the first attempt; the run on `main` after it was red, and #529 fixed it.
- The notices about a deputy needed five rounds. An earlier full run had nine red tests with one cause, and a crash of the computer cost another one.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Each fix of the deputy's notices looked at one state and broke another. | The table of the states comes first, with a test that walks through it (WORKFLOW §3.19). |
| The new handle of the menu stood on no start list, although WORKFLOW §3.12 asks for it. | A static check reads what the frame loads on its own (`frontend/scripts/check-starts.mjs`), and `smoke/start` belongs to the area checks of the frame. |
| `bootstrap` locked a role of the whole server for one database only. | WORKFLOW §3.20. |
| Too many runs at once filled the memory of the computer. | A memory limit, and at most one small run beside the heavy one; what to do after a crash stands in WORKFLOW §3.21. |

## 2026-12-25, after the twenty-fifth train: lunch, school year and the form of the families (pull request #524)

**Facts**

- The full local run took 45 minutes and was green; the CI run of the same commit was red. One list took 2.4 to 2.9 seconds there, and a second run was red because a card stayed without its texts when the network went away.
- One full local run of 15 minutes was lost to a step that its journey did not name in the *Features* line.
- The second reviews of the three bundles ran in parallel, and the last one read only the commit with the fixes.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| The local template of the test database had statistics for some tables, the one of CI most likely none. The query cost an estimated 508,000, and PostgreSQL spent 895 of 916 ms on compiling it. | The full local run takes a fresh template (WORKFLOW §3.17). The next optimization round looks for every query above an estimated cost of 100,000 without statistics, and whether a gate can watch that. |
| Parts that load on their own asked once and never again. | `lazyCard` and `cardTexts` for all of them, a lint rule, and a question in WORKFLOW §3.15. |
| The cheap checks ran at the end of the long run. | `selftest` and the step check run first (WORKFLOW §3.16). |
| Go tests that ask for many people keep one connection silent for too long. | A new connection for each round (WORKFLOW §3.18). |

## 2026-12-25, after the diagnoses and the turn of the school year (pull request #500)

**Facts**

- Three reviews, two fix rounds, two CI runs: the first red, the second green in 16 minutes.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| The rule about who has left the school was spread over five features, so the reviews found the same cause at one place after another. | WORKFLOW §3.13: whoever moves a rule to one place searches every reader of the old source in the same round. |

## 2026-12-24, after the fast start and *Wer ist da* (pull requests #497 and #498)

**Facts**

- The idle memory of the server grew unnoticed over eight runs up to its limit.
- The Go tests are the longest part of the CI, 13 to 14 minutes. A run of `main` and one of a pull request at the same time wait up to 7 minutes for runners.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| The gate for the idle memory only says something once the limit is reached. | The number stands in the report of every bundle (WORKFLOW §3.14). |
| A test depended on the order of a map. | It was fixed at its source: what a test compares is sorted. |
| The Go tests grow with every feature. | The next optimization round measures them first (WORKFLOW §4). |

## 2026-12-24, optimization round (issue 495)

**Facts**

- A start page came in 14 or 15 waves of requests until its heading stood, 22 to 26 with what is loaded behind it; at 100 ms latency and 10 Mbit/s that took 1.9 to 2.4 seconds. On `main` a journey on the phone (`UJ-17.S81`) failed because of it: six people opened the app at once.
- CI from 22 December (run 51074909667, 12.6 minutes) to 24 December (run 51649016629, 22.7 minutes): the journeys went from 866 to 1,234 tests, and the 840 tests that both runs have took 11.5 % longer. The Go packages took 2,155 instead of 971 seconds, 2,587 instead of 1,741 tests.
- The longest job was `static`: 1,126 seconds instead of 560. Its self-test took 379 seconds instead of 181, more than half of it for thirty planted privacy violations, each of which read the whole repository again.
- The set-up before the first journey took 96 seconds instead of 39 in every one of the twelve parts, because each built the demo's school year twice. Nine spec files need it.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Every file of a start page was found only when the one before it had arrived. | The build lists the files of each start page and the browser loads them at once; a gate counts files and waves (`ci/start-files.mjs`), a browser test names what is missing. |
| Work that every job repeats grows with the repository. | The planted privacy violations are judged in a small tree; only one part builds the demo; the self-test and the image are a job of their own; the Go tests run in three parts; the recorded durations are of today. |
| Four tests of the demo's reset each made the same first reset. | They share it as a template. |

## 2026-12-24, after coaching, evaluations and module lists (pull request #496)

**Facts**

- Both CI runs were green, 22.7 and 26.4 minutes. The last review left four small points of one page.
- The run on `main` after the bundle before was red with a page that started slowly under load, and green when its part ran again.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| A question on a page that several answers can overtake was guarded by a flag. | The request whose answer waits is named (`coach-reports.page.ts`); three tests for quick answers. |
| CI had become slower by more than 20 %. | The optimization round above. |

## 2026-12-24, after absences, bus, care and pickup restrictions (pull request #487)

**Facts**

- Three CI runs, two of them red; four rounds of reviews, the first two in two parts each; three fix rounds.
- The bundle had 75,000 added lines, about 30,000 of them written by hand.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| The bundle was too large: every round of reviews found new places of the same kind. | The limit of 15,000 lines holds (WORKFLOW §1.2). |
| The question about a pickup restriction stood in many places by hand. | One way to ask again (`people.AskAgain`), a test over all commands, and a walk over all calls with nested requests. |
| A change of the live stream was tested with one journey alone; CI found two others. | WORKFLOW §3.11: whoever changes `core/events`, `command`, `session` or `authz` runs all specs with live steps before the push. |

## 2026-12-24, after the emergency list (pull request #474)

**Facts**

- The first CI run was green. The bundle had four reviews and two fix rounds.
- One of the reviews and one CI run were caused by rules added to the documents just before the last review: they contradicted AGENTS §9.
- The disk of the developer machine filled up and Docker stopped, so every run of both lanes at that time was lost. The shared Go build cache had 340 GB: 680,000 files of one day, and Go itself removes a file only after five days without use.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| Documentation of the waiting time joined a branch late. | It joins a branch before its first review, otherwise the next bundle (WORKFLOW §2). |
| Two lanes with race builds fill the build cache faster than Go empties it. | The gates remove once a day what nobody used for 48 hours (`ci/trim-go-cache.sh`, checked in `ci/selftest.sh`). |

## 2026-12-24, first retro and planning round (pull requests #365 to #474)

**Facts**

- The figures cover the 25 pull requests merged last, from the evening of 21 December to 24 December.
- Of the 17 numbered collective pull requests (`train/1` to `train/17`), 10 had a red first CI run.
- 19 commits ran twice, in the pull request and again on `main`. 4 of them were green first and red on `main`. The red journeys looked into on 24 December were real page races. So the second run stays.
- A green CI run took 11 to 19 minutes on 22 December and 16 to 24 minutes on 24 December.
- The largest pull request had 148,000 added lines, generated code included. The absences bundle has 75,000 and needed its first review in two parts.
- The first and second review of the emergency list and the first review of the absences bundle found the same kinds of defects: staff who may not know something about a child, stale clicks, text lost while saving, tests that could not see the leak.

**Causes and measures**

| Cause | Measure |
| :--- | :--- |
| The same kinds of defects are found only in the review. | The checklist before the first review, WORKFLOW §3. |
| Bundles followed the milestones, so several of them touched the same pages one after the other. | Bundles by shared code, PLAN §1b; leftovers of #105 travel with their area. |
| The CI suite grows faster than it is made faster. | An optimization round after the absences bundle: measure, then the largest causes. |
