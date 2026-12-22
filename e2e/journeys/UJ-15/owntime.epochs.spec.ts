import type { Locator, Page } from '@playwright/test';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { createModule, moduleId, moveWindow, offer } from '../../fixtures/warnings';
import type { Server } from '../../fixtures/harness';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.E20, E22: offerings with their own start and end time in the plan (slice 2B.9, feature epochs,
// boards Planner, OfferingInfo and Browse). The Epoch 3 offerings of the journey are written through
// the domain services by the school admin; the day is 2026-12-01, when the Epoch 3 enrolment window is
// open. Thursday: W4 13:30-14:30, W5 14:45-15:45.

const DAY = '2026-12-01T09:00:00+01:00';

const cell = (page: Page, window: number) =>
  page.locator(`[data-e2e="plan.cell"][data-day="4"][data-window="${window}"]`);
const option = (c: Locator, title: string) =>
  c
    .getByTestId('plan.option')
    .filter({ has: c.page().getByTestId('plan.option.title').getByText(title, { exact: true }) });

/** Shows Thursday: below 900 px through its tab, from there the whole week is visible. */
async function showThursday(page: Page): Promise<void> {
  const tab = page.getByTestId('plan.day').nth(3);
  await clickIfNarrow(tab);
}

/** Writes the Epoch 3 offerings as the school admin and returns their IDs by title. */
async function world(
  admin: RawRpc,
  made: readonly ('Schulgarten' | 'Holzwerkstatt III' | 'Zeichnen' | 'Lauftreff')[],
): Promise<Record<string, string>> {
  // The enrolment window of Epoch 3 is open on the journey's day.
  const epochId = await moveWindow(admin, 3, '2026-11-30', '2026-12-11');
  const ids: Record<string, string> = {};
  for (const title of made) {
    switch (title) {
      case 'Schulgarten':
        await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 10);
        ids[title] = await offer(admin, await moduleId(admin, title), 'Simon Hunziker', {
          epochId,
          weekday: 4,
          firstWindow: 4,
          lastWindow: 4,
        });
        break;
      case 'Holzwerkstatt III':
        ids[title] = await offer(admin, await moduleId(admin, title), 'Lukas Meier', {
          epochId,
          weekday: 4,
          ownStart: '13:45',
          ownEnd: '15:15',
        });
        break;
      case 'Zeichnen':
        ids[title] = await offer(admin, await moduleId(admin, title), 'Ruth Ammann', {
          epochId,
          weekday: 4,
          ownStart: '14:30',
          ownEnd: '15:00',
        });
        break;
      case 'Lauftreff':
        await createModule(admin, title, '', ModuleKind.MODULE_KIND_GUIDED, 5);
        ids[title] = await offer(admin, await moduleId(admin, title), 'Lukas Meier', {
          epochId,
          weekday: 4,
          ownStart: '16:00',
          ownEnd: '16:45',
        });
        break;
    }
  }
  return ids;
}

async function setUp(
  fx: { page: Page; server: Server; mail: Parameters<typeof noraAccepts>[3]; newPage: () => Promise<Page> },
  made: Parameters<typeof world>[1],
): Promise<Record<string, string>> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const ids = await world(admin, made).finally(() => admin.close());
  await noraAccepts(office, page, server, mail);
  return ids;
}

test.describe('UJ-15 own time in the plan', () => {
  test('Holzwerkstatt III overlaps Schulgarten and warns with the real times; Zeichnen touches its end and is confirmed; the planner places it in W5 only @UJ-15.E20', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const ids = await setUp({ page, server, mail, newPage }, ['Schulgarten', 'Holzwerkstatt III', 'Zeichnen']);

    // Nora picks Schulgarten in Thu W4: no warning, no maximum, confirmed at once.
    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await showThursday(page);
    await option(cell(page, 4), 'Schulgarten').click();
    await expect(option(cell(page, 4), 'Schulgarten')).toHaveAttribute('aria-checked', 'true');

    // A planner pick of Holzwerkstatt III (13:45-15:15) in W5 overlaps it: the sheet warns first, nothing is saved.
    await option(cell(page, 5), 'Holzwerkstatt III').click();
    await expect(page.getByTestId('plan.sheet.warning')).toHaveText([
      'Zeitfenster schon belegt: Schulgarten (Do 13:30–14:30)',
    ]);
    await page.getByTestId('plan.sheet.cancel').click();
    await expect(option(cell(page, 5), 'Holzwerkstatt III')).toHaveAttribute('aria-checked', 'false');

    // Holzwerkstatt III (13:45-15:15) overlaps it: the page warns by the real times before the tap.
    await page.goto(`/plan/offerings/${ids['Holzwerkstatt III']}`);
    await expect(page.getByTestId('info.title')).toHaveText('Holzwerkstatt III');
    await expect(page.getByTestId('info.warning')).toHaveText([
      'Zeitfenster schon belegt: Schulgarten (Do 13:30–14:30)',
    ]);
    await shot('UJ-15.E20', 'OfferingInfo');
    await page.getByTestId('info.act').click();
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    await shot('UJ-15.E20', 'OfferingInfo');

    // Removed again.
    await page.getByTestId('info.remove').click();
    await expect(page.getByTestId('info.state')).toHaveCount(0);

    // Zeichnen (14:30-15:00) begins where Schulgarten ends: no warning, confirmed at once.
    await page.goto(`/plan/offerings/${ids['Zeichnen']}`);
    await expect(page.getByTestId('info.title')).toHaveText('Zeichnen');
    await expect(page.getByTestId('info.warnings')).toHaveCount(0);
    await expect(page.getByTestId('info.act')).toHaveText('Einschreiben');
    await page.getByTestId('info.act').click();
    await expect(page.getByTestId('info.status')).toBeVisible();

    // The planner shows it in W5 with its real times, not in W4.
    await page.getByTestId('info.toPlan').click();
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await showThursday(page);
    await expect(option(cell(page, 4), 'Zeichnen')).toHaveCount(0);
    const w5 = option(cell(page, 5), 'Zeichnen');
    await expect(w5).toHaveAttribute('aria-checked', 'true');
    await expect(w5.getByTestId('plan.option.meta')).toContainText('14:30–15:00');
    await expect(option(cell(page, 4), 'Schulgarten')).toHaveAttribute('aria-checked', 'true');
    await shot('UJ-15.E20', 'Planner');
  });

  test('Holzwerkstatt III is a choice in W4 and W5 with its real times, Lauftreff after the last window is in an extra one and the search list marks both @UJ-15.E22', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await setUp({ page, server, mail, newPage }, ['Holzwerkstatt III', 'Lauftreff']);

    await page.goto('/plan');
    await expect(page.getByTestId('plan.grid')).toBeVisible();
    await showThursday(page);
    for (const window of [4, 5]) {
      await expect(option(cell(page, window), 'Holzwerkstatt III').getByTestId('plan.option.meta')).toContainText(
        '13:45–15:15',
      );
      await expect(option(cell(page, window), 'Lauftreff')).toHaveCount(0);
    }
    const extra = page.locator('[data-e2e="plan.cell"][data-day="4"][data-window="extra"]');
    await expect(extra).toContainText('16:00–16:45');
    await expect(option(extra, 'Lauftreff')).toHaveAttribute('aria-checked', 'false');
    await expect(page.getByTestId('plan.day.count').nth(3)).toHaveText('0/5');
    await shot('UJ-15.E22', 'Planner');

    // The search list with the weekday filter lists both with their times and the mark.
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.count')).toBeVisible();
    await page.getByTestId('browse.chip.day').click();
    await page.getByTestId('browse.panel').getByRole('button', { name: 'Do', exact: true }).click();
    const card = (title: string) =>
      page
        .getByTestId('browse.card')
        .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });
    await expect(page.getByTestId('browse.card')).toHaveCount(2);
    await expect(card('Holzwerkstatt III').getByTestId('browse.card.when')).toHaveText('Do 13:45–15:15');
    await expect(card('Lauftreff').getByTestId('browse.card.when')).toHaveText('Do 16:00–16:45');
    await expect(card('Holzwerkstatt III').getByTestId('browse.card.own')).toHaveText('eigene Zeit');
    await expect(card('Lauftreff').getByTestId('browse.card.own')).toHaveText('eigene Zeit');
    await shot('UJ-15.E22', 'Browse');
  });
});
