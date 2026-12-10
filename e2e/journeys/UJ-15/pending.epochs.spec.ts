import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, enrolAll, noraAccepts, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { moduleId, myPlan, offer } from '../../fixtures/warnings';

// UJ-15.E14: a window held twice (slice 2B.4, feature epochs, board Planner). Nora holds Holzwerkstatt II
// and, as a pending enrolment, Robotik-Labor in Tue W4; she picks Töpfern there. The offerings are written
// through the domain services by the school admin (fixtures/planner.ts). The day is the journey's.

/** The cell of the planner at a weekday and window. */
const cell = (page: Page, day: number, window: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="${day}"][data-window="${window}"]`);

/** The choice of a cell by its exact title. */
const option = (page: Page, title: string) =>
  cell(page, 2, 4)
    .getByTestId('plan.option')
    .filter({ has: page.getByTestId('plan.option.title').getByText(title, { exact: true }) });

test.describe('UJ-15 pending enrolments in the planner', () => {
  test('Tue W4 shows both enrolments as double-booked; the new pick replaces neither and waits for a decision @UJ-15.E14', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world: Awaited<ReturnType<typeof searchWorld>>;
    let toepfern: string;
    try {
      world = await searchWorld(admin);
      toepfern = await offer(admin, await moduleId(admin, 'Töpfern'), 'Ruth Ammann', {
        epochId: world.epoch,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 4,
      });
    } finally {
      admin.close();
    }
    await noraAccepts(office, page, server, mail);
    // Holzwerkstatt II (limited: asked for) and Robotik-Labor, which waits for a decision because it clashes.
    await enrolAll(page, server, [world.offerings['holz']!, world.offerings['robotik']!]);
    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    const holz = option(page, 'Holzwerkstatt II');
    const robotik = option(page, 'Robotik-Labor');
    await expect(holz).toHaveAttribute('aria-checked', 'true');
    await expect(robotik).toHaveAttribute('aria-checked', 'true');
    await expect(holz.getByTestId('plan.option.doubled')).toHaveText('Zeitfenster doppelt belegt: Robotik-Labor');
    await expect(robotik.getByTestId('plan.option.doubled')).toHaveText('Zeitfenster doppelt belegt: Holzwerkstatt II');
    await expect(robotik.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');

    // The pick waits in the sheet with the warning; it replaces neither choice.
    await option(page, 'Töpfern').click();
    await expect(page.getByTestId('plan.sheet.warning')).toHaveText([
      'Zeitfenster schon belegt: Holzwerkstatt II (Di 13:30–15:45), Robotik-Labor (Di 13:30–14:30)',
    ]);
    await page.getByTestId('plan.sheet.note').fill('Ich möchte es zusätzlich ausprobieren.');
    await page.getByTestId('plan.sheet.confirm').click();
    const nowThree = option(page, 'Töpfern');
    await expect(nowThree).toHaveAttribute('aria-checked', 'true');
    await expect(nowThree.getByTestId('plan.option.chip')).toHaveText('Wartet auf Entscheid');
    await expect(holz).toHaveAttribute('aria-checked', 'true');
    await expect(robotik).toHaveAttribute('aria-checked', 'true');
    // Holzwerkstatt II is orange (Werken), Töpfern neutral.
    await expect(holz.getByTestId('plan.option.subject')).toHaveAttribute('data-colour', '2');
    await expect(nowThree.getByTestId('plan.option.subject')).not.toHaveAttribute('data-colour', /.+/);

    const own = await rawRpc(page.request, server.url);
    try {
      const plan = await myPlan(own);
      const added = plan.enrolments.find((e) => e.offeringId === toepfern)!;
      expect(added.status).toBe(1);
      expect(added.warnings).toEqual(['CLASH']);
      expect(added.studentNote).toBe('Ich möchte es zusätzlich ausprobieren.');
      expect(plan.enrolments).toHaveLength(3);
    } finally {
      own.close();
    }
    await shot('UJ-15.E14', 'Planner');
  });
});
