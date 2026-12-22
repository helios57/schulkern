import { expect, test } from '../../fixtures';
import { become } from '../../fixtures/demo';
import { openEntry } from '../../fixtures/nav';
import { seed } from '../../fixtures/seed';

// UJ-02.E100 (#425, feature epochs, boards MyWeek, Planner and Browse; REQ-TECH-QA-012): on the demo another person signs in in the same tab,
// as the school tries it; the page of the person before is gone.

const { mirjam, nora } = seed.people;
const LEO = seed.roster.students.find((s) => s.name === 'Leo Keller')!;

test.describe('UJ-02 the family of the demo', () => {
  test.use({ demo: true });

  test('from the parent to Nora without loading the page: no choice of the children and nothing of Leo @UJ-02.E100', async ({
    page,
    shot,
  }) => {
    await page.goto('/demo');
    await become(page, mirjam.persona);
    await expect(page.getByTestId('week.child')).toHaveCount(2);
    await page.getByTestId('week.child').filter({ hasText: LEO.firstName }).click();
    await expect(page.getByTestId('week.title')).toContainText(LEO.firstName);
    await openEntry(page, 'plan');
    await expect(page.getByTestId('plan.child').filter({ hasText: LEO.firstName })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.card').first()).toBeVisible();

    await page.getByTestId('shell.demo.switch').click();
    await expect(page).toHaveURL('/demo');
    await become(page, nora.persona);
    await expect(page.getByTestId('week.title')).toBeVisible();
    await expect(page.getByTestId('week.grid')).toBeVisible();
    await expect(page.getByTestId('week.child')).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(LEO.firstName);
    await shot('UJ-02.E100', 'MyWeek');
    await openEntry(page, 'plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await expect(page.getByTestId('plan.child')).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(LEO.firstName);
    await shot('UJ-02.E100', 'Planner');
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.card').first()).toBeVisible();
    await expect(page.locator('body')).not.toContainText(LEO.firstName);
    await shot('UJ-02.E100', 'Browse');
  });
});
