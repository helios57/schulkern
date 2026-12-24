import type { Locator, Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { gradeLabel, gradePick } from '../../fixtures/roster';
import { openGrid } from '../../fixtures/rules';
import { seed } from '../../fixtures/seed';
import { clickIfNarrow } from '../../fixtures/viewport';
import { studentIds } from '../../fixtures/week';

// UJ-13.S18, S19, S20: the public demo school can be tested at once (wish #217, boards TimeWindows, Planner and CoachPlans; REQ-TECH-QA-012,
// REQ-CUST-ACAD-039, -043, -054): the grid of the Oberstufe with *Auch sichtbar für* the 6. Klasse, coloured Arten in every grid,
// released offerings, and coaching settings and appointments. The demo-reset wrote all of it; the test writes nothing. The values
// come from the seed.

const { demoUpper, demoTypes, demoCoaching, demoAlsoGrade, demoGrids, demoSubjectColours, defaultName } = seed.grids;
const { karin, lukas, nora } = seed.people;
/** A child of the 6. Klasse at the site of the grid of the Oberstufe. */
const sixth = seed.roster.students.find((s) => s.name === 'Julia Widmer')!;
const DAYS = ['', 'Mo', 'Di', 'Mi', 'Do', 'Fr'];

const middle = demoGrids.find((g) => g.site === demoUpper.site && g.level === 'Mittelstufe')!;

/** The demo start page, signed in as the persona. */
async function pick(page: Page, persona: string, start: string): Promise<void> {
  await page.goto('/demo');
  await page.getByTestId(`auth.demo.pick-${persona}`).click();
  await expect(page).toHaveURL(start);
}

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

  test('Oberstufe Lernwil also for the 6. Klasse, coloured Arten in every grid, coloured subjects, coaching settings per grid @UJ-13.S18 @phone', async ({
    page,
    newPage,
    shot,
  }) => {
    await pick(page, karin.persona, '/overview');

    // Zeitfenster: the grid of the Oberstufe, its rule, its Arten, its two coaching windows and its own one over noon.
    await openGrid(page, demoUpper.name);
    await expect(page.getByTestId('tw.grid.scope')).toHaveText(
      `${demoUpper.site} · ${demoUpper.level} · auch ${gradeLabel(demoAlsoGrade)}`,
    );
    await expect(page.getByTestId('rules.row.title')).toHaveText(`${gradePick(demoAlsoGrade)} · ${demoUpper.site}`);
    await expect(page.getByTestId('rules.row.students')).toContainText(sixth.name);
    await expectArten(page);
    await expect(page.getByTestId('coaching.summary')).toHaveText(
      'Coaching-Termine: 3 Fenster wählbar · höchstens 1 pro Woche · Eltern werden benachrichtigt',
    );
    await shot('UJ-13.S18', 'TimeWindows');
    // A grid of the Mittelstufe: the same colours, coaching at any time. The default grid has the colours too.
    await openGrid(page, middle.name);
    await expectArten(page);
    await expect(page.getByTestId('coaching.summary')).toHaveText(
      'Coaching-Termine: alle Zeiten · ohne Höchstzahl · Eltern werden benachrichtigt',
    );
    await openGrid(page, defaultName);
    await expectArten(page);

    // Every subject has its own colour, and the bars of a year evaluation are drawn in them.
    await page.goto('/settings');
    const subjects = page.getByTestId('settings.subjects.item');
    await expect(subjects).toHaveCount(demoSubjectColours.length);
    for (const { subject, colour } of demoSubjectColours) {
      const one = subjects.filter({ has: page.getByText(subject, { exact: true }) });
      await expect(one.getByTestId('settings.subjects.item.colour')).toHaveValue(String(colour));
    }
    const visitor = await newPage();
    await pick(visitor, nora.persona, '/');
    await visitor.goto('/plan/report');
    await visitor.getByTestId('rp.view.year').click();
    const bars = visitor.getByTestId('ry.subject');
    await expect(bars.first()).toBeVisible();
    const drawn = await bars.evaluateAll((all) =>
      all.map((bar) => ({
        subject: bar.querySelector('[data-e2e="ry.subject.name"]')!.textContent!.trim(),
        colour: Number(bar.querySelector('.sk-bar')!.getAttribute('data-subject')),
      })),
    );
    expect(drawn.filter((d) => demoSubjectColours.some((c) => c.subject === d.subject)).length).toBeGreaterThan(1);
    for (const { subject, colour } of drawn)
      expect(colour, subject).toBe(demoSubjectColours.find((c) => c.subject === subject)?.colour ?? 0);
  });

  test('the planner of a child of the 6. Klasse holds the offerings of her grid and of the Oberstufe in the colours of the Arten @UJ-13.S19 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await pick(page, karin.persona, '/overview');
    // Her grid, with the offerings of the Oberstufe at their real times beside her own.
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
    await shot('UJ-13.S19', 'Planner');
  });

  test('Lukas Meier’s coachees: the ones without coaching are marked, Nora’s appointment stands on her plan @UJ-13.S20 @phone', async ({
    page,
    shot,
  }) => {
    await pick(page, lukas.persona, '/');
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
    await shot('UJ-13.S20', 'CoachPlans');
  });
});
