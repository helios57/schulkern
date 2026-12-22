import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { tileOf } from '../../fixtures/reports';
import { DEMO_DAUGHTER, seed } from '../../fixtures/seed';

// UJ-13.S8: the demo has the size of a real school (REQ-TECH-QA-011). The demo-reset wrote all of it on 2027-01-11: Epoch 3 runs, Epoch 4
// takes enrolments, Epochs 1 and 2 are over with their completion sheets and feedbacks. The test writes nothing.

const { karin, nora } = seed.people;

/** The demo start page, signed in as the persona. */
async function pick(page: Page, persona: string, start: string): Promise<void> {
  await page.goto('/demo');
  await page.getByTestId(`auth.demo.pick-${persona}`).click();
  await expect(page).toHaveURL(start);
}

/** The first number of a text. */
const number = async (page: Page, id: string): Promise<number> =>
  Number(/\d+/.exec((await page.getByTestId(id).first().textContent()) ?? '')?.[0]);

test.describe('UJ-13 the demo has the size of a real school', () => {
  test.use({ demo: true });

  test('Nora: several offerings in every window, the whole list without paging, Epoch 1 with figures; the school admin reads the enrolments and the statistics of the school @UJ-13.S8', async ({
    page,
    newPage,
    shot,
  }) => {
    await pick(page, nora.persona, '/');
    await page.goto('/plan');
    const windows = page.locator('[data-e2e="plan.cell"]:not([data-window="extra"])');
    await expect(windows).toHaveCount(25);
    await expect(page.getByTestId('plan.option').first()).toBeVisible();
    const options = await windows.evaluateAll((all) =>
      all.map((w) => w.querySelectorAll('[data-e2e="plan.option"]').length),
    );
    expect(options.filter((n) => n < 2)).toEqual([]);
    await shot('UJ-13.S8', 'Planner');

    await page.goto('/plan/search');
    await expect(page.getByTestId('browse.card').first()).toBeVisible();
    const found = await number(page, 'browse.count');
    expect(found).toBeGreaterThanOrEqual(60);
    expect(found).toBeLessThanOrEqual(80);
    await expect(page.getByTestId('browse.card')).toHaveCount(found);
    await shot('UJ-13.S8', 'Browse');

    const office = await newPage();
    await pick(office, karin.persona, '/overview');
    await office.goto('/modules/enrolments');
    await expect(office.getByTestId('enrolments.title')).toHaveText('Einschreibungen Epoche 4');
    expect(await office.getByTestId('enrolments.offering').count()).toBeGreaterThan(0);
    await shot('UJ-13.S8', 'Enrolments', office);

    // The statistics of the whole school for Epoch 2: every student with a login has a row with figures, every other child her feedbacks.
    await office.goto('/coachees/reports');
    await office.getByTestId('cr.scope.school').click();
    await office.getByTestId('cr.epoch.2').click();
    await expect(office.getByTestId('cr.period')).toContainText('Epoche 2');
    const older = seed.roster.students.filter((s) => s.grade! >= 9).length;
    const people = office.getByTestId('cr.person');
    await expect(people).toHaveCount(older);
    const enrolled = await people.getByTestId('cr.person.enrolled').allTextContents();
    expect(enrolled.filter((ws) => !(Number(ws.replace(',', '.')) >= 16))).toEqual([]);
    const written = office.getByTestId('cr.fb.row').getByTestId('cr.fb.written');
    await expect(written).toHaveCount(seed.roster.students.length + DEMO_DAUGHTER - older);
    const complete = (text: string) => {
      const [done, all] = (text.match(/\d+/g) ?? []).map(Number);
      return done === all && done! >= 3 && done! <= 5;
    };
    expect((await written.allTextContents()).filter((text) => !complete(text))).toEqual([]);
    await shot('UJ-13.S8', 'CoachReports', office);

    // Nora's own report of Epoch 1.
    await page.goto('/plan/report');
    await page.getByTestId('rp.epoch.1').click();
    await expect(page.getByTestId('rp.period')).toContainText('Epoche 1');
    await expect(page.getByTestId('rp.state')).toHaveText('Epoche abgeschlossen');
    await expect(tileOf(page, 'enrolled').getByTestId('rp.tile.value')).not.toHaveText('0');
    expect(await page.getByTestId('rp.row').count()).toBeGreaterThanOrEqual(9);
    await shot('UJ-13.S8', 'Reports');
  });
});
