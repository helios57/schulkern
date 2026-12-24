# Retro Log

One entry per round ([WORKFLOW §4](../WORKFLOW.md)), newest first: facts, causes, measures. This file is history; the rules that follow from it stand in WORKFLOW and [AGENTS](../../AGENTS.md).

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
