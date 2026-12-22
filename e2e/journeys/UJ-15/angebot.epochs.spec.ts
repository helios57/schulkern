import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { cell, option, showDay } from '../../fixtures/behalf';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, noraWithHerPlan, searchWorld } from '../../fixtures/planner';
import { withRpc } from '../../fixtures/catalog';
import { rawRpc } from '../../fixtures/rpc';
import { createModule, epochOf, myPlan, offer } from '../../fixtures/warnings';

// UJ-15.S57: a module of the Modulform Angebot counts as a module and adds no weekly hours (wish #184, feature epochs, boards
// Browse and Planner; REQ-CUST-ACAD-007, -039). Nora (UP-03) holds the plan of UJ-02's fixture table; Tanzen stands in her free
// window, Mon W5.

test('Nora filters the Art Angebot, enrols in Tanzen, and her WS stay as they are @UJ-15.S57 @phone', async ({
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
  const world = await searchWorld(admin);
  const tanzen = await createModule(admin, 'Tanzen', '', ModuleKind.MODULE_KIND_OFFER, 0);
  const offering = await offer(admin, tanzen, 'Miriam Hofer', {
    epochId: (await epochOf(admin, 2)).id,
    weekday: 1,
    firstWindow: 5,
    lastWindow: 5,
  }).finally(() => admin.close());
  await noraWithHerPlan(office, page, server, mail, world);
  const plan = () => withRpc(page, server, (rpc) => myPlan(rpc));
  const before = await plan();

  await page.goto('/plan/search?free=0');
  await page.getByTestId('browse.chip.kind').click();
  const options = page.getByTestId('browse.panel.option');
  await expect(options.filter({ hasText: 'Angebot' })).toHaveCount(1);
  await options.filter({ hasText: 'Angebot' }).click();
  await expect(page.getByTestId('browse.card.title')).toHaveText(['Tanzen']);
  await expect(page.getByTestId('browse.card.kind')).toHaveText('Angebot');
  await expect(page.getByTestId('browse.card.ws')).toHaveText('ohne WS');
  const ws = await page.getByTestId('browse.ws').textContent();
  await page.getByTestId('browse.card.act').click();
  await expect(page.getByTestId('browse.card.state')).toBeVisible();
  await expect(page.getByTestId('browse.ws')).toHaveText(ws!);
  await shot('UJ-15.S57', 'Browse');
  const after = await plan();
  expect([after.totalTenths, after.moduleCount]).toEqual([before.totalTenths, before.moduleCount + 1]);

  // Its page names no hours and no target.
  await page.goto(`/plan/offerings/${offering}`);
  await expect(page.getByTestId('info.kv.ws')).toHaveText('ohne WS');
  await shot('UJ-15.S57', 'OfferingInfo');

  await page.goto('/plan');
  await showDay(page, 1);
  await expect(cell(page, 1, 5)).toBeVisible();
  const meta = option(page, 1, 5, 'Tanzen').getByTestId('plan.option.meta');
  await expect(meta).toHaveText('Angebot');
  await shot('UJ-15.S57', 'Planner');
});
