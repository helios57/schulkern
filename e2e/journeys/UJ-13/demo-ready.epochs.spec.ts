import type { Locator, Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { gradeLabel, gradePick } from '../../fixtures/roster';
import { openGrid } from '../../fixtures/rules';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { studentIds } from '../../fixtures/week';

// UJ-13.S18: the public demo school can be tested at once (wish #217, boards TimeWindows, Planner and CoachPlans; REQ-TECH-QA-012,
// REQ-CUST-ACAD-039, -043, -054): the grid of the Oberstufe with *Auch sichtbar für* the 6. Klasse, coloured Arten in every grid,
// released offerings, and coaching settings and appointments. The demo-reset wrote all of it; the test writes nothing. The values
// come from the seed.

const { demoUpper, demoTypes, demoCoaching, demoAlsoGrade, demoGrids, defaultName } = seed.grids;
const lukas = seed.people.lukas;
/** A child of the 6. Klasse at the site of the grid of the Oberstufe. */
const sixth = seed.roster.students.find((s) => s.name === 'Julia Widmer')!;
const DAYS = ['', 'Mo', 'Di', 'Mi', 'Do', 'Fr'];

/** The colours of the Arten of the open grid, each on its kind. */
async function expectArten(page: Page): Promise<void> {
  await expect(page.getByTestId('kinds.row')).toHaveCount(demoTypes.length);
  for (const t of demoTypes) {
    const row = page.locator(
      `[data-e2e="kinds.row"][data-kind="${ModuleKind[t.kind as keyof typeof ModuleKind] as number}"]`,
    );
    await expect(row.locator('[data-e2e="kinds.row.colour"][aria-pressed="true"]')).toHaveAttribute(
      'data-n',
      String(t.colour),
    );
  }
}

const row = (page: Page, name: string): Locator =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

test.describe('UJ-13 the demo school is ready to test', () => {
  test.use({ demo: true });

  test('Oberstufe Lernwil also for the 6. Klasse, coloured Arten in every grid, offerings of both grids in a child’s planner, coaching entered @UJ-13.S18 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await page.goto('/demo');
    await page.getByTestId('auth.demo.pick-UP-09').click();
    await expect(page).toHaveURL('/overview');

    // Zeitfenster: the grid of the Oberstufe, its rule, its Arten and its two coaching windows.
    await openGrid(page, demoUpper.name);
    await expect(page.getByTestId('tw.grid.scope')).toHaveText(
      `${demoUpper.site} · ${demoUpper.level} · auch ${gradeLabel(demoAlsoGrade)}`,
    );
    await expect(page.getByTestId('rules.row.title')).toHaveText(`${gradePick(demoAlsoGrade)} · ${demoUpper.site}`);
    await expect(page.getByTestId('rules.row.students')).toContainText(sixth.name);
    await expectArten(page);
    await expect(page.getByTestId('coaching.summary')).toHaveText(
      'Coaching-Termine: 2 Fenster wählbar · höchstens 1 pro Woche · Eltern werden benachrichtigt',
    );
    await shot('UJ-13.S18', 'TimeWindows');
    // A grid of the Mittelstufe: the same colours, coaching at any time. The default grid has the colours too.
    const middle = demoGrids.find((g) => g.site === demoUpper.site && g.level === 'Mittelstufe')!;
    await openGrid(page, middle.name);
    await expectArten(page);
    await expect(page.getByTestId('coaching.summary')).toHaveText(
      'Coaching-Termine: alle Zeiten · ohne Höchstzahl · Eltern werden benachrichtigt',
    );
    await openGrid(page, defaultName);
    await expectArten(page);

    // The planner of a child of the 6. Klasse: her grid, with the offerings of the Oberstufe at their real times beside her own.
    const id = (await withRpc(page, server, studentIds)).get(sixth.name)!;
    await page.goto(`/plan?student=${id}`);
    await expect(page.getByTestId('planner.grid')).toHaveText(`Zeitraster: ${middle.name}`);
    await clickIfNarrow(page.getByTestId('plan.day').nth(0));
    const monday = page.locator('[data-e2e="plan.cell"][data-day="1"]').getByTestId('plan.option');
    const [first] = demoUpper.monday;
    const upper = monday.filter({ hasText: `${first!.start}–${first!.end}` });
    await expect(upper.first()).toBeVisible();
    expect(await monday.count()).toBeGreaterThan(await upper.count());
    // Every subject on her Monday is drawn in the colour of the Art of its offering.
    const subjects = monday.getByTestId('plan.option.subject');
    await expect(subjects.first()).toBeVisible();
    const colours = await subjects.evaluateAll((all) => all.map((e) => Number(e.getAttribute('data-colour'))));
    expect(colours.filter((c) => !demoTypes.some((t) => t.colour === c))).toEqual([]);
    await shot('UJ-13.S18', 'Planner');

    // Rolle wechseln: Lukas Meier's coachees, the ones without coaching marked, and Nora's appointment on her plan.
    await page.goto('/demo');
    await page.getByTestId(`auth.demo.pick-${lukas.persona}`).click();
    await expect(page).toHaveURL('/');
    await page.goto('/coachees');
    const mine = demoCoaching.filter((c) => lukas.name.endsWith(` ${c.coach}`));
    const coached = mine.flatMap((c) => c.pupils.map((p) => p.name));
    const coachees = seed.roster.students.filter((s) => s.coach === lukas.name);
    await expect(page.getByTestId('coach.row')).toHaveCount(coachees.length);
    await expect(page.getByTestId('coach.row.nocoaching')).toHaveCount(coachees.length - coached.length);
    const [nora] = mine;
    await row(page, nora!.pupils[0]!.name).click();
    await expect(page.getByTestId('coaching.card').first()).toHaveText(
      `Coaching · ${lukas.name} · ${DAYS[nora!.weekday]} ${nora!.start}–${nora!.end} · ${nora!.note}`,
    );
    await expect(page.getByTestId('coaching.card.overlap')).toHaveCount(0);
    await shot('UJ-13.S18', 'CoachPlans');
  });
});
